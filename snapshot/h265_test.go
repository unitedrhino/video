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
