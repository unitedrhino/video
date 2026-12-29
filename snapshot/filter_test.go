// 文件说明：验证按显示顺序选帧不会破坏参考链及排空尾帧。
package snapshot

import (
	"testing"

	"github.com/unitedrhino/video/h264/h264enc"
)

// TestFrameFilter 跳过首张暗图的编码，检查后续亮图仍能正确解码。
func TestFrameFilter(t *testing.T) {
	const w, h = 160, 96
	enc, err := h264enc.NewEncoder(h264enc.CreateParam{Width: w, Height: h})
	if err != nil {
		t.Fatal(err)
	}
	hevc := NewH265SoftwareDecoder(Options{})
	defer hevc.Close()
	for _, tc := range []struct {
		decoder interface {
			SetFrameFilter(func() bool)
			Decode([]byte) ([][]byte, error)
			Flush() ([][]byte, error)
		}
		stream []byte
	}{
		{NewH264Decoder(Options{}), append(encodeFrame(t, enc, solidYUV(w, h, 40)), encodeFrame(t, enc, solidYUV(w, h, 210))...)},
		{hevc, append(encodeHEVCFrame(t, w, h, 40), encodeHEVCFrame(t, w, h, 210)...)},
	} {
		seen := 0
		tc.decoder.SetFrameFilter(func() bool { seen++; return seen == 2 })
		images, err := tc.decoder.Decode(tc.stream)
		if err != nil {
			t.Fatal(err)
		}
		tail, err := tc.decoder.Flush()
		if err != nil {
			t.Fatal(err)
		}
		images = append(images, tail...)
		if seen != 2 || len(images) != 1 {
			t.Fatalf("%T seen=%d selected=%d", tc.decoder, seen, len(images))
		}
		if _, _, gray := decodeGray(t, images[0]); gray < 150 {
			t.Fatalf("%T gray=%d", tc.decoder, gray)
		}
	}
}
