// 文件说明：固定宽度预测块拷贝的行距、边缘与重叠语义验证。
package h264enc

import (
	"bytes"
	"math/rand"
	"testing"
)

// TestTask166CopyRows 对各入口与逐行copy对照，保留块外字节及重叠时的原顺序。
func TestTask166CopyRows(t *testing.T) {
	rng := rand.New(rand.NewSource(166))
	for _, w := range []int{4, 8, 16} {
		for _, h := range []int{1, 4, 8, 16} {
			for _, ss := range []int{w, w + 1, 16, 37} {
				for _, ds := range []int{w, w + 3, 16, 39} {
					src := make([]byte, (h-1)*ss+w)
					got := make([]byte, (h-1)*ds+w+3)
					rng.Read(src)
					rng.Read(got)
					want := bytes.Clone(got)
					for y := 0; y < h; y++ {
						copy(want[y*ds:y*ds+w], src[y*ss:y*ss+w])
					}
					switch {
					case ds == 16:
						copyWh(src, ss, got, w, h)
					case w == 8 && h == 8 && ss == 16:
						copy8x8(got, ds, src)
					case w == 8 && h == 8:
						copy8x8S(got, ds, src, ss)
					case w == 16 && h == 16:
						copy16x16(got, ds, src, ss)
					default:
						continue
					}
					if !bytes.Equal(got, want) {
						t.Fatalf("copy %dx%d stride=%d/%d differs", w, h, ss, ds)
					}
				}
			}
		}
		for _, delta := range []int{1, 16, 18} {
			buf := make([]byte, 16*9+32)
			rng.Read(buf)
			want := bytes.Clone(buf)
			for y := 0; y < 8; y++ {
				copy(want[delta+y*16:delta+y*16+w], want[y*16:y*16+w])
			}
			copyWh(buf, 16, buf[delta:], w, 8)
			if !bytes.Equal(buf, want) {
				t.Fatalf("overlapping copy width=%d delta=%d", w, delta)
			}
		}
	}
}
