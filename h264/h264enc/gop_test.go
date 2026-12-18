// 文件说明：验证关键帧周期及参数集重发，确保后加入观看者可从周期 IDR 解码。
package h264enc

import (
	"bytes"
	"fmt"
	"testing"
)

// TestGOPPeriodicIDR 验证 GOP 为零、全帧内和周期模式的实际 NAL 类型及每个 IDR 的参数集。
func TestGOPPeriodicIDR(t *testing.T) {
	for _, gop := range []int{0, 1, 3} {
		t.Run(fmt.Sprintf("gop%d", gop), func(t *testing.T) {
			enc, err := NewEncoder(CreateParam{Width: 32, Height: 32, GOP: gop, ConstInputFlag: 1})
			if err != nil {
				t.Fatal(err)
			}
			for frame := 0; frame < 8; frame++ {
				au, err := enc.EncodeFrame(RunParam{QPMin: 28, QPMax: 28, EncodeSpeed: 8}, IoYuv{
					Yuv:    [3][]byte{bytes.Repeat([]byte{80}, 32*32), bytes.Repeat([]byte{128}, 16*16), bytes.Repeat([]byte{128}, 16*16)},
					Stride: [3]int{32, 16, 16},
				})
				if err != nil {
					t.Fatal(err)
				}
				var idr, sps, pps bool
				for _, nal := range bytes.Split(au, []byte{0, 0, 1}) {
					if len(nal) == 0 {
						continue
					}
					switch nal[0] & 31 {
					case 5:
						idr = true
					case 7:
						sps = true
					case 8:
						pps = true
					}
				}
				wantIDR := frame == 0 || gop > 0 && frame%gop == 0
				if idr != wantIDR || wantIDR && (!sps || !pps) {
					t.Fatalf("帧 %d：IDR=%v SPS=%v PPS=%v，预期关键帧 %v", frame, idr, sps, pps, wantIDR)
				}
			}
		})
	}
}
