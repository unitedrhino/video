// 文件说明：覆盖流水线输出时序、同步返回、错误传播及混合位深平面归一化的回归。
package transcode

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/unitedrhino/video/h265/hevc"
)

// TestPipelinePreservesOrder 验证同一真实码流的流水线与串行输出逐帧一致，Feed 返回时已收齐本批编码。
func TestPipelinePreservesOrder(t *testing.T) {
	stream, err := os.ReadFile(filepath.Join("..", "hevc", "testdata", "realworld_720p.h265"))
	if err != nil {
		t.Fatal(err)
	}
	serial := New(Options{GOP: 3, PipelineSet: true})
	want, err := serial.Feed(stream)
	if err != nil {
		t.Fatal(err)
	}
	want = append(want, serial.Flush()...)
	pipeline := New(Options{GOP: 3, Pipeline: true, PipelineSet: true})
	got, err := pipeline.Feed(stream)
	if err != nil {
		t.Fatal(err)
	}
	if pipeline.pipeDone != nil {
		t.Fatal("Feed 返回后仍有在途编码")
	}
	got = append(got, pipeline.Flush()...)
	if len(got) != len(want) || len(got) < 2 {
		t.Fatalf("流水线 %d 帧，串行 %d 帧", len(got), len(want))
	}
	for i := range want {
		if !bytes.Equal(got[i], want[i]) {
			t.Fatalf("流水线第 %d 帧与串行不一致，疑似输出乱序", i)
		}
	}
}

// TestFeedReportsLastPipelineError 验证最后一个编码任务的失败会在本次 Feed 返回给调用方。
func TestFeedReportsLastPipelineError(t *testing.T) {
	tr := New(Options{})
	tr.pipeDone = make(chan encodeResult, 1)
	tr.pipeDone <- encodeResult{err: ErrEncodeBad}
	_, err := tr.Feed(hevc.MarshalAnnexB([]hevc.NALUnit{{Type: hevc.NALAUD, RBSP: []byte{0x50}}}))
	if !errors.Is(err, ErrEncodeBad) {
		t.Fatalf("末帧编码失败应返回 ErrEncodeBad，得到 %v", err)
	}
	if _, err = tr.Feed(nil); !errors.Is(err, ErrEncodeBad) {
		t.Fatalf("后续调用应保留编码失败，得到 %v", err)
	}
}

// TestPipelinePerAUIsSynchronous 验证逐 AU 输入保持同步及原有输出时序，不延迟到下一次 Feed。
func TestPipelinePerAUIsSynchronous(t *testing.T) {
	stream, err := os.ReadFile(filepath.Join("..", "hevc", "testdata", "realworld_720p.h265"))
	if err != nil {
		t.Fatal(err)
	}
	serial := New(Options{GOP: 3, PipelineSet: true})
	want, err := serial.Feed(stream)
	if err != nil {
		t.Fatal(err)
	}
	want = append(want, serial.Flush()...)
	pipeline := New(Options{GOP: 3, Pipeline: true, PipelineSet: true})
	var got [][]byte
	var current []hevc.NALUnit
	hasPicture := false
	// feedAU 只提交完整访问单元，并检查返回前没有在途编码。
	feedAU := func() {
		t.Helper()
		out, err := pipeline.Feed(hevc.MarshalAnnexB(current))
		if err != nil {
			t.Fatal(err)
		}
		if pipeline.pipeDone != nil || len(pipeline.pendingOut) != 0 {
			t.Fatal("逐 AU Feed 返回时仍遗留在途任务或未交付输出")
		}
		got = append(got, out...)
		current = nil
		hasPicture = false
	}
	for _, nal := range hevc.SplitAnnexB(stream) {
		if nal.Type.IsVCL() && len(nal.RBSP) > 0 && nal.RBSP[0]&0x80 != 0 {
			if hasPicture {
				feedAU()
			}
			hasPicture = true
		}
		current = append(current, nal)
	}
	feedAU()
	got = append(got, pipeline.Flush()...)
	if len(got) != len(want) || len(got) == 0 {
		t.Fatalf("逐 AU %d 帧，串行 %d 帧", len(got), len(want))
	}
	for i := range want {
		if !bytes.Equal(got[i], want[i]) {
			t.Fatalf("逐 AU 第 %d 帧与串行不一致", i)
		}
	}
}

// TestPipelinePanicReturnsError 验证后台编码异常仍会交付错误，不杀进程、不使接收方永久等待。
func TestPipelinePanicReturnsError(t *testing.T) {
	tr := New(Options{})
	done := make(chan encodeResult, 1)
	go tr.encodePipeline(yuvFrame{}, 32, 32, done, encodeResult{})
	select {
	case result := <-done:
		if !errors.Is(result.err, ErrEncodeBad) {
			t.Fatalf("编码异常应返回 ErrEncodeBad，得到 %v", result.err)
		}
	case <-time.After(time.Second):
		t.Fatal("编码异常后结果通道永久等待")
	}
}

// TestFeedDrainsPipelineOnDecodeError 验证输入失败时仍按序返回已完成结果并回收后台任务。
func TestFeedDrainsPipelineOnDecodeError(t *testing.T) {
	tr := New(Options{})
	tr.pendingOut = []TaggedAU{{Data: []byte{1}}}
	tr.pipeDone = make(chan encodeResult, 1)
	tr.pipeDone <- encodeResult{au: []byte{2}}
	out, err := tr.Feed([]byte{0, 0, 1, 0x42, 0x01})
	if !errors.Is(err, ErrStreamBad) || tr.pipeDone != nil {
		t.Fatalf("解码失败未回收流水线：%v", err)
	}
	if len(out) != 2 || !bytes.Equal(out[0], []byte{1}) || !bytes.Equal(out[1], []byte{2}) {
		t.Fatalf("解码失败前的输出丢失或乱序：%v", out)
	}
}

// TestFlushRetainsPipelineError 验证不改变 Flush 签名的前提下，尾帧错误可通过 Err 获取。
func TestFlushRetainsPipelineError(t *testing.T) {
	tr := New(Options{})
	tr.pipeDone = make(chan encodeResult, 1)
	tr.pipeDone <- encodeResult{err: ErrEncodeBad}
	tr.Flush()
	if !errors.Is(tr.Err(), ErrEncodeBad) || tr.pipeDone != nil {
		t.Fatalf("Flush 没有保存尾帧错误或回收任务：%v", tr.Err())
	}
}

// TestNormalizeMixedDepth 验证亮度和色度位深不同时，仍按共同的 16 位平面存储读取。
func TestNormalizeMixedDepth(t *testing.T) {
	for _, depths := range [][2]int{{8, 10}, {10, 8}} {
		t.Run(fmt.Sprintf("y%d_c%d", depths[0], depths[1]), func(t *testing.T) {
			defer func() {
				if err := recover(); err != nil {
					t.Errorf("合法混合位深不应崩溃：%v", err)
				}
			}()
			p := &hevc.Picture{
				Width: 2, Height: 2, CropW: 2, CropH: 2, ChromaFormat: 1,
				BitDepth: depths[0], BitDepthC: depths[1], StrideY: 2, StrideC: 1,
				Y16:  []uint16{64 << (depths[0] - 8), 64 << (depths[0] - 8), 64 << (depths[0] - 8), 64 << (depths[0] - 8)},
				Cb16: []uint16{96 << (depths[1] - 8)}, Cr16: []uint16{160 << (depths[1] - 8)},
			}
			y, u, v := make([]byte, 4), make([]byte, 1), make([]byte, 1)
			normalize420(p, y, u, v, 2, 2)
			if !bytes.Equal(y, []byte{64, 64, 64, 64}) || u[0] != 96 || v[0] != 160 {
				t.Fatalf("混合位深归一化错误：Y=%v U=%v V=%v", y, u, v)
			}
		})
	}
}
