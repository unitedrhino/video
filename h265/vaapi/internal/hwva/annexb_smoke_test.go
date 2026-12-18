//go:build linux && !android

// 本文件裁剪自 github.com/shibukawa/hwmediacodec v0.6.0（Apache-2.0，详见 h265/vaapi/NOTICE.md），
// import 路径已重写为本模块 internal/hwva 下；相对路径 annexb_smoke_test.go。
// annexb_smoke_test.go 验证裁剪后的 Annex-B 解析能力：Split 切分 NAL、
// 参数集/关键帧识别、Reader 访问单元聚合，覆盖 H264 与 HEVC。
package hwva

import (
	"bytes"
	"testing"

	"github.com/unitedrhino/video/h265/vaapi/internal/hwva/mediaformat"
	"github.com/unitedrhino/video/h265/vaapi/internal/hwva/mediaformat/annexb"
)

// 构造带 3 字节起始码的 Annex-B 流。
func annexbStream(nals ...[]byte) []byte {
	var buf bytes.Buffer
	sc := []byte{0, 0, 1}
	for _, n := range nals {
		buf.Write(sc)
		buf.Write(n)
	}
	return buf.Bytes()
}

// TestAnnexBSplitH264 验证 H.264 NAL 切分与类型判断。
func TestAnnexBSplitH264(t *testing.T) {
	// 0x67=SPS(7) 0x68=PPS(8) 0x65=IDR(5)
	nalSPS := []byte{0x67, 0x01, 0x02, 0x03}
	nalPPS := []byte{0x68, 0x04}
	nalIDR := []byte{0x65, 0x05, 0x06}
	nals := annexb.Split(annexbStream(nalSPS, nalPPS, nalIDR))
	if len(nals) != 3 {
		t.Fatalf("Split 得到 %d 个 NAL，期望 3", len(nals))
	}
	if annexb.NALUnitType(mediaformat.H264, nals[0]) != 7 ||
		annexb.NALUnitType(mediaformat.H264, nals[1]) != 8 ||
		annexb.NALUnitType(mediaformat.H264, nals[2]) != 5 {
		t.Fatalf("NAL 类型解析错误: %d %d %d",
			annexb.NALUnitType(mediaformat.H264, nals[0]),
			annexb.NALUnitType(mediaformat.H264, nals[1]),
			annexb.NALUnitType(mediaformat.H264, nals[2]))
	}
	if !annexb.IsParameterSet(mediaformat.H264, annexb.NALUnitType(mediaformat.H264, nals[0])) ||
		!annexb.IsKeyframe(mediaformat.H264, annexb.NALUnitType(mediaformat.H264, nals[2])) {
		t.Fatalf("参数集/关键帧判断错误")
	}
}

// TestAnnexBReaderHEVC 验证 HEVC 访问单元 Reader 聚合输出为合法 Annex-B。
func TestAnnexBReaderHEVC(t *testing.T) {
	// H265 NAL 类型在 (b>>1)&0x3f：VCL 前导 0x26(类型1) 与参数集 0x40(VPS)/0x42(SPS)/0x44(PPS)
	stream := annexbStream(
		[]byte{0x40, 0x01}, // VPS
		[]byte{0x42, 0x01}, // SPS
		[]byte{0x44, 0x01}, // PPS
		[]byte{0x26, 0x01, 0x02}, // IDR_W_RADL slice
		[]byte{0x26, 0x03, 0x04}, // 同一访问单元的第二个切片
	)
	r := annexb.NewReader(bytes.NewReader(stream), mediaformat.HEVC)
	au, err := r.Next()
	if err != nil {
		t.Fatalf("Reader.Next 失败: %v", err)
	}
	nals := annexb.Split(au)
	if len(nals) != 5 {
		t.Fatalf("访问单元应聚合 5 个 NAL，得到 %d", len(nals))
	}
	if !bytes.HasPrefix(au, []byte{0, 0, 0, 1}) {
		t.Fatalf("访问单元输出应为 4 字节起始码的 Annex-B")
	}
}
