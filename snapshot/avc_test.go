// 文件说明：验证完整 AVC 访问单元的显示顺序选帧、关闭及宏块检查。
package snapshot

import (
	"errors"
	"testing"

	"github.com/unitedrhino/video/h264/h264enc"
)

// TestH264AccessUnitDecoder 在无硬件环境也需保留跨帧参考，选中第二帧并拒绝关闭后的输入。
func TestH264AccessUnitDecoder(t *testing.T) {
	const w, h = 160, 96
	enc, err := h264enc.NewEncoder(h264enc.CreateParam{Width: w, Height: h})
	if err != nil {
		t.Fatal(err)
	}
	key := encodeFrame(t, enc, solidYUV(w, h, 40))
	pred := encodeFrame(t, enc, solidYUV(w, h, 210))
	d := NewH264AccessUnitDecoder(Options{MaxFrameMBs: 60})
	defer d.Close()
	if (d.HardwareBackend() == "") != (d.FallbackReason() != nil) {
		t.Fatal("后端状态与回退原因不一致")
	}
	seen := 0
	d.SetFrameFilter(func() bool { seen++; return seen == 2 })
	var images [][]byte
	for _, au := range [][]byte{key, pred} {
		batch, err := d.Decode(au)
		if err != nil {
			t.Fatal(err)
		}
		images = append(images, batch...)
	}
	tail, err := d.Flush()
	if err != nil {
		t.Fatal(err)
	}
	images = append(images, tail...)
	if seen != 2 || len(images) != 1 {
		t.Fatalf("seen=%d selected=%d", seen, len(images))
	}
	if _, _, gray := decodeGray(t, images[0]); gray < 150 {
		t.Fatalf("gray=%d", gray)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Decode(key); !errors.Is(err, ErrInvalid) {
		t.Fatalf("关闭后收到 %v", err)
	}
	if _, err := DecodeH264JPEG(key, Options{MaxFrameMBs: 59}); err == nil {
		t.Fatal("未拒绝超预算画面")
	}
}
