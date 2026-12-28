// 文件说明：验证 H.264 Annex-B 单帧截图、连续帧解码、缩放和输出字节上限。

package snapshot

import (
	"bytes"
	"errors"
	"image/color"
	"image/jpeg"
	"testing"

	"github.com/unitedrhino/video/h264/h264enc"
)

// solidYUV 构造单色 YUV420 帧；U/V 固定为中性色，亮度用 yValue 控制。
func solidYUV(width, height int, yValue uint8) h264enc.IoYuv {
	y := make([]byte, width*height)
	for i := range y {
		y[i] = yValue
	}
	uv := make([]byte, width/2*height/2)
	for i := range uv {
		uv[i] = 128
	}
	return h264enc.IoYuv{
		Yuv:    [3][]byte{y, uv, append([]byte(nil), uv...)},
		Stride: [3]int{width, width / 2, width / 2},
	}
}

// encodeFrame 使用 H.264 编码器将一帧 YUV 转为 Annex-B；GOP=0 时仅首帧为 IDR。
func encodeFrame(t *testing.T, enc *h264enc.Encoder, frame h264enc.IoYuv) []byte {
	t.Helper()
	out, err := enc.EncodeFrame(h264enc.RunParam{QPMin: 28, QPMax: 28}, frame)
	if err != nil {
		t.Fatalf("编码 H.264 帧失败: %v", err)
	}
	return append([]byte(nil), out...)
}

// decodeGray 解码 JPEG 并取中心像素的灰度值，用于确认画面内容大致符合输入亮度。
func decodeGray(t *testing.T, raw []byte) (int, int, int) {
	t.Helper()
	img, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("解码 JPEG 失败: %v", err)
	}
	bounds := img.Bounds()
	gray := color.GrayModel.Convert(img.At(bounds.Dx()/2, bounds.Dy()/2)).(color.Gray)
	return bounds.Dx(), bounds.Dy(), int(gray.Y)
}

// TestDecodeH264JPEGKeyFrame 验证单帧关键帧可解码为 JPEG，支持按边界等比缩放和字节上限。
func TestDecodeH264JPEGKeyFrame(t *testing.T) {
	const width, height = 160, 96
	enc, err := h264enc.NewEncoder(h264enc.CreateParam{Width: width, Height: height, GOP: 0})
	if err != nil {
		t.Fatalf("创建编码器失败: %v", err)
	}
	annexB := encodeFrame(t, enc, solidYUV(width, height, 48))

	raw, err := DecodeH264JPEG(annexB, Options{Quality: 85})
	if err != nil {
		t.Fatalf("单帧截图失败: %v", err)
	}
	w, h, gray := decodeGray(t, raw)
	if w != width || h != height {
		t.Fatalf("截图尺寸=%dx%d，期望 %dx%d", w, h, width, height)
	}
	if gray >= 128 {
		t.Fatalf("深色帧解出灰度=%d，画面内容异常", gray)
	}

	scaled, err := DecodeH264JPEG(annexB, Options{Quality: 85, MaxWidth: 80, MaxHeight: 80})
	if err != nil {
		t.Fatalf("缩放截图失败: %v", err)
	}
	sw, sh, _ := decodeGray(t, scaled)
	if sw != 80 || sh != 48 {
		t.Fatalf("缩放尺寸=%dx%d，期望 80x48", sw, sh)
	}

	if _, err := DecodeH264JPEG(annexB, Options{MaxBytes: 16}); !errors.Is(err, ErrLimit) {
		t.Fatalf("超过 MaxBytes 应返回 ErrLimit，实际 err=%v", err)
	}
	if _, err := DecodeH264JPEG(nil, Options{}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("空输入应返回 ErrInvalid，实际 err=%v", err)
	}
	if _, err := DecodeH264JPEG([]byte{0, 0, 0, 1, 0x65}, Options{}); err == nil {
		t.Fatal("损坏访问单元应返回错误")
	}
}

// TestDecodeH264JPEGMainCABAC 验证 Main profile 的 CABAC 码流也能生成正确尺寸 JPEG。
func TestDecodeH264JPEGMainCABAC(t *testing.T) {
	const width, height = 160, 96
	enc, err := h264enc.NewEncoder(h264enc.CreateParam{Width: width, Height: height, GOP: 0, CABAC: true})
	if err != nil {
		t.Fatalf("创建 CABAC 编码器失败: %v", err)
	}
	annexB := encodeFrame(t, enc, solidYUV(width, height, 180))
	raw, err := DecodeH264JPEG(annexB, Options{})
	if err != nil {
		t.Fatalf("Main/CABAC 截图失败: %v", err)
	}
	w, h, gray := decodeGray(t, raw)
	if w != width || h != height {
		t.Fatalf("截图尺寸=%dx%d，期望 %dx%d", w, h, width, height)
	}
	if gray <= 128 {
		t.Fatalf("亮色帧解出灰度=%d，画面内容异常", gray)
	}
}

// TestH264DecoderContinuous 验证连续送入 IDR/P 访问单元时按顺序返回两张 JPEG，并可 Reset 后重新解码。
func TestH264DecoderContinuous(t *testing.T) {
	const width, height = 160, 96
	enc, err := h264enc.NewEncoder(h264enc.CreateParam{Width: width, Height: height, GOP: 0})
	if err != nil {
		t.Fatalf("创建编码器失败: %v", err)
	}
	idr := encodeFrame(t, enc, solidYUV(width, height, 40))
	pFrame := encodeFrame(t, enc, solidYUV(width, height, 210))

	decoder := NewH264Decoder(Options{Quality: 85})
	var images [][]byte
	appendImages := func(batch [][]byte, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("连续解码失败: %v", err)
		}
		images = append(images, batch...)
	}
	first, err := decoder.Decode(idr)
	appendImages(first, err)
	second, err := decoder.Decode(pFrame)
	appendImages(second, err)
	tail, err := decoder.Flush()
	appendImages(tail, err)
	if len(images) != 2 {
		t.Fatalf("连续解码输出=%d 张，期望 2 张", len(images))
	}
	for i, raw := range images {
		w, h, _ := decodeGray(t, raw)
		if w != width || h != height {
			t.Fatalf("第 %d 张尺寸=%dx%d，期望 %dx%d", i, w, h, width, height)
		}
	}
	firstGray := func(raw []byte) int { _, _, g := decodeGray(t, raw); return g }
	if firstGray(images[0])+60 >= firstGray(images[1]) {
		t.Fatalf("连续帧亮度未按要求变化: first=%d second=%d", firstGray(images[0]), firstGray(images[1]))
	}

	decoder.Reset()
	again, err := decoder.Decode(idr)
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

// TestFitSize 验证按边界等比缩放的计算结果。
func TestFitSize(t *testing.T) {
	cases := []struct {
		name                  string
		width, height         int
		maxWidth, maxHeight   int
		wantWidth, wantHeight int
	}{
		{"不限制", 1920, 1080, 0, 0, 1920, 1080},
		{"宽高同时限制", 1920, 1080, 640, 480, 640, 360},
		{"竖向画面按高度限制", 1080, 1920, 640, 480, 270, 480},
		{"仅限制宽度", 160, 96, 100, 0, 100, 60},
		{"仅限制高度且原图更高", 160, 96, 0, 48, 80, 48},
		{"无需放大", 160, 96, 320, 240, 160, 96},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w, h := fitSize(tc.width, tc.height, tc.maxWidth, tc.maxHeight)
			if w != tc.wantWidth || h != tc.wantHeight {
				t.Fatalf("fitSize=%dx%d，期望 %dx%d", w, h, tc.wantWidth, tc.wantHeight)
			}
		})
	}
}
