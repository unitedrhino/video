// 文件说明：验证 H.265 Annex-B 单帧截图、连续分块输入、缩放和字节上限。

package snapshot

import (
	"errors"
	"os"
	"testing"

	"github.com/unitedrhino/video/h265/hevc"
)

// solidHEVC 构造单色 8 位 4:2:0 HEVC 帧；U/V 固定为中性色，亮度用 yValue 控制。
func solidHEVC(width, height int, yValue uint8) hevc.Frame {
	y := make([]byte, width*height)
	for i := range y {
		y[i] = yValue
	}
	cb := make([]byte, width/2*height/2)
	cr := make([]byte, len(cb))
	for i := range cb {
		cb[i], cr[i] = 128, 128
	}
	return hevc.Frame{Y: y, Cb: cb, Cr: cr, StrideY: width, StrideC: width / 2}
}

// encodeHEVCFrame 用仓库 HEVC 编码器生成单个帧内 IDR 的 Annex-B 码流。
func encodeHEVCFrame(t *testing.T, width, height int, yValue uint8) []byte {
	t.Helper()
	enc, err := hevc.NewEncoder(hevc.EncoderOptions{Width: width, Height: height, QP: 26})
	if err != nil {
		t.Fatalf("创建 HEVC 编码器失败: %v", err)
	}
	nals, err := enc.Encode(solidHEVC(width, height, yValue))
	if err != nil {
		t.Fatalf("编码 HEVC 帧失败: %v", err)
	}
	return hevc.MarshalAnnexB(nals)
}

// TestDecodeH265JPEGKeyFrame 验证 H.265 单帧关键帧可生成 JPEG，并支持缩放和限制。
func TestDecodeH265JPEGKeyFrame(t *testing.T) {
	const width, height = 160, 96
	annexB := encodeHEVCFrame(t, width, height, 48)
	raw, err := DecodeH265JPEG(annexB, Options{Quality: 85})
	if err != nil {
		t.Fatalf("H.265 单帧截图失败: %v", err)
	}
	w, h, gray := decodeGray(t, raw)
	if w != width || h != height {
		t.Fatalf("截图尺寸=%dx%d，期望 %dx%d", w, h, width, height)
	}
	if gray >= 128 {
		t.Fatalf("深色帧解出灰度=%d，画面内容异常", gray)
	}
	scaled, err := DecodeH265JPEG(annexB, Options{Quality: 85, MaxWidth: 80, MaxHeight: 80})
	if err != nil {
		t.Fatalf("H.265 缩放截图失败: %v", err)
	}
	sw, sh, _ := decodeGray(t, scaled)
	if sw != 80 || sh != 48 {
		t.Fatalf("缩放尺寸=%dx%d，期望 80x48", sw, sh)
	}
	if _, err := DecodeH265JPEG(annexB, Options{MaxBytes: 16}); !errors.Is(err, ErrLimit) {
		t.Fatalf("超过 MaxBytes 应返回 ErrLimit，实际 err=%v", err)
	}
	if _, err := DecodeH265JPEG(nil, Options{}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("空输入应返回 ErrInvalid，实际 err=%v", err)
	}
	if _, err := DecodeH265JPEG([]byte{0, 0, 0, 1, 0x40, 0x01}, Options{}); err == nil {
		t.Fatal("损坏访问单元应返回错误")
	}
}

// TestH265DecoderChunkedContinuous 验证 H.265 解码器支持跨调用任意字节分块并保持显示顺序。
func TestH265DecoderChunkedContinuous(t *testing.T) {
	const width, height = 160, 96
	dark := encodeHEVCFrame(t, width, height, 40)
	bright := encodeHEVCFrame(t, width, height, 210)
	stream := append(append([]byte(nil), dark...), bright...)
	decoder := NewH265Decoder(Options{Quality: 85})
	var images [][]byte
	for offset := 0; offset < len(stream); offset += 7 {
		end := min(offset+7, len(stream))
		batch, err := decoder.Decode(stream[offset:end])
		if err != nil {
			t.Fatalf("分块 H.265 解码失败 offset=%d: %v", offset, err)
		}
		images = append(images, batch...)
	}
	tail, err := decoder.Flush()
	if err != nil {
		t.Fatalf("分块 H.265 Flush 失败: %v", err)
	}
	images = append(images, tail...)
	if len(images) != 2 {
		t.Fatalf("连续解码输出=%d 张，期望 2 张", len(images))
	}
	firstGray := func(raw []byte) int {
		w, h, gray := decodeGray(t, raw)
		if w != width || h != height {
			t.Fatalf("尺寸=%dx%d，期望 %dx%d", w, h, width, height)
		}
		return gray
	}
	if firstGray(images[0])+60 >= firstGray(images[1]) {
		t.Fatalf("连续帧亮度未按要求变化: first=%d second=%d", firstGray(images[0]), firstGray(images[1]))
	}

	decoder.Reset()
	again, err := decoder.Decode(dark)
	if err != nil {
		t.Fatalf("Reset 后解码失败: %v", err)
	}
	tail, err = decoder.Flush()
	if err != nil {
		t.Fatalf("Reset 后排空失败: %v", err)
	}
	if len(again)+len(tail) != 1 {
		t.Fatalf("Reset 后输出=%d 张，期望 1 张", len(again)+len(tail))
	}
}

// TestH265DecoderBackendInfo 验证后端信息与回退原因保持一致。
func TestH265DecoderBackendInfo(t *testing.T) {
	software := NewH265SoftwareDecoder(Options{})
	if software.HardwareBackend() != "" || software.FallbackReason() != nil {
		t.Fatal("强制软件解码器不应报告硬件后端或回退原因")
	}
	_ = software.Close()
	decoder := NewH265Decoder(Options{})
	defer func() { _ = decoder.Close() }()
	name := decoder.HardwareBackend()
	reason := decoder.FallbackReason()
	if name == "" {
		if reason == nil {
			t.Fatal("纯 Go 回退时 FallbackReason 不应为空")
		}
		return
	}
	if name != "rkmpp" && name != "vaapi" {
		t.Fatalf("未知硬件后端: %q", name)
	}
	if reason != nil {
		t.Fatalf("选中硬件后端 %q 时不应保留回退原因: %v", name, reason)
	}
}

// TestDecodeH265ChromaAndDepth 验证单色、4:2:2、4:4:4 和 10 位输入转换不崩溃且输出尺寸正确。
func TestDecodeH265ChromaAndDepth(t *testing.T) {
	const width, height = 64, 64
	t.Run("mono", func(t *testing.T) {
		enc, err := hevc.NewEncoder(hevc.EncoderOptions{Width: width, Height: height, QP: 26, Chroma: hevc.ChromaMono})
		if err != nil {
			t.Fatal(err)
		}
		y := make([]byte, width*height)
		for i := range y {
			y[i] = 180
		}
		nals, err := enc.Encode(hevc.Frame{Y: y, StrideY: width})
		if err != nil {
			t.Fatal(err)
		}
		raw, err := DecodeH265JPEG(hevc.MarshalAnnexB(nals), Options{})
		if err != nil {
			t.Fatal(err)
		}
		w, h, _ := decodeGray(t, raw)
		if w != width || h != height {
			t.Fatalf("尺寸=%dx%d", w, h)
		}
	})
	for _, chroma := range []hevc.ChromaFormat{hevc.Chroma422, hevc.Chroma444} {
		name := map[hevc.ChromaFormat]string{hevc.Chroma422: "4:2:2", hevc.Chroma444: "4:4:4"}[chroma]
		t.Run(name, func(t *testing.T) {
			enc, err := hevc.NewEncoder(hevc.EncoderOptions{Width: width, Height: height, QP: 26, Chroma: chroma})
			if err != nil {
				t.Fatal(err)
			}
			y := make([]byte, width*height)
			for i := range y {
				y[i] = 128
			}
			sw, sh := 2, 1
			if chroma == hevc.Chroma444 {
				sw, sh = 1, 1
			}
			cw, ch := width/sw, height/sh
			cb := make([]byte, cw*ch)
			cr := make([]byte, cw*ch)
			for i := range cb {
				cb[i], cr[i] = 200, 50
			}
			nals, err := enc.Encode(hevc.Frame{Y: y, Cb: cb, Cr: cr, StrideY: width, StrideC: cw})
			if err != nil {
				t.Fatal(err)
			}
			raw, err := DecodeH265JPEG(hevc.MarshalAnnexB(nals), Options{})
			if err != nil {
				t.Fatal(err)
			}
			w, h, _ := decodeGray(t, raw)
			if w != width || h != height {
				t.Fatalf("尺寸=%dx%d", w, h)
			}
		})
	}
	t.Run("10bit420", func(t *testing.T) {
		enc, err := hevc.NewEncoder(hevc.EncoderOptions{Width: width, Height: height, QP: 26, BitDepth: 10})
		if err != nil {
			t.Fatal(err)
		}
		y16 := make([]uint16, width*height)
		for i := range y16 {
			y16[i] = 160
		}
		c16 := make([]uint16, width/2*height/2)
		for i := range c16 {
			c16[i] = 512
		}
		nals, err := enc.Encode(hevc.Frame{Y16: y16, Cb16: c16, Cr16: append([]uint16(nil), c16...), StrideY: width, StrideC: width / 2})
		if err != nil {
			t.Fatal(err)
		}
		raw, err := DecodeH265JPEG(hevc.MarshalAnnexB(nals), Options{})
		if err != nil {
			t.Fatal(err)
		}
		w, h, _ := decodeGray(t, raw)
		if w != width || h != height {
			t.Fatalf("尺寸=%dx%d", w, h)
		}
	})
}

// TestGroupHEVCAccessUnits 验证多帧 NAL 流按参数集和首 slice 标志拆分为独立访问单元。
func TestGroupHEVCAccessUnits(t *testing.T) {
	// 两个最小访问单元：VPS/SPS/PPS + 首 slice，随后同帧第二 slice 与下一帧首 slice。
	firstSlice := hevc.NALUnit{Type: hevc.NALIdrWRadl, RBSP: []byte{0x80}}
	secondSlice := hevc.NALUnit{Type: hevc.NALIdrWRadl, RBSP: []byte{0x00}}
	secondFrame := hevc.NALUnit{Type: hevc.NALTrailR, RBSP: []byte{0x80}}
	nals := []hevc.NALUnit{
		{Type: hevc.NALVPS}, {Type: hevc.NALSPS}, {Type: hevc.NALPPS},
		firstSlice, secondSlice,
		secondFrame,
	}
	groups := groupHEVCAccessUnits(nals)
	if len(groups) != 2 {
		t.Fatalf("访问单元=%d，期望 2", len(groups))
	}
	if len(groups[0]) != 5 || len(groups[1]) != 1 {
		t.Fatalf("分组大小=%d/%d，期望 5/1", len(groups[0]), len(groups[1]))
	}
}

// TestDecodeH265RealWorldStream 验证带 B 帧的真实 720p H.265 码流可连续输出 JPEG。
func TestDecodeH265RealWorldStream(t *testing.T) {
	data, err := os.ReadFile("../h265/hevc/testdata/realworld_720p.h265")
	if err != nil {
		t.Fatalf("读取真实 H.265 素材失败: %v", err)
	}
	decoder := NewH265Decoder(Options{Quality: 80})
	images, err := decoder.Decode(data)
	if err != nil {
		t.Fatalf("真实 H.265 解码失败: %v", err)
	}
	tail, err := decoder.Flush()
	if err != nil {
		t.Fatalf("真实 H.265 Flush 失败: %v", err)
	}
	images = append(images, tail...)
	if len(images) != 10 {
		t.Fatalf("真实 H.265 素材输出=%d 张，期望 10 张", len(images))
	}
	cfgW, cfgH, _ := decodeGray(t, images[0])
	if cfgW != 1280 || cfgH != 720 {
		t.Fatalf("真实 H.265 截图尺寸=%dx%d，期望 1280x720", cfgW, cfgH)
	}
}
