// 文件说明：整点双参考像素平均逐值及块外写入回归。
package hevc

import (
	"bytes"
	"math/rand"
	"testing"
)

// TestTask166AverageRows 验证奇偶行数、非定宽尾部与独立行距下全部像素及哨兵。
func TestTask166AverageRows(t *testing.T) {
	rng := rand.New(rand.NewSource(166))
	for _, w := range []int{1, 4, 8, 12, 15, 16, 17, 24, 31, 32, 33, 48, 64} {
		for _, h := range []int{1, 2, 3, 7, 8, 15, 16, 31, 32, 63, 64} {
			for range 16 {
				ds, as, bs := w+rng.Intn(65), w+rng.Intn(65), w+rng.Intn(65)
				a, b, got := make([]byte, (h-1)*as+w), make([]byte, (h-1)*bs+w), make([]byte, (h-1)*ds+w+13)
				rng.Read(a)
				rng.Read(b)
				rng.Read(got)
				want := bytes.Clone(got)
				for y := range h {
					for x := range w {
						want[y*ds+x] = byte((uint16(a[y*as+x]) + uint16(b[y*bs+x]) + 1) >> 1)
					}
				}
				averageIntegerPredictionRows(got, a, b, ds, as, bs, w, h)
				if !bytes.Equal(got, want) {
					t.Fatalf("w=%d h=%d ds=%d as=%d bs=%d", w, h, ds, as, bs)
				}
			}
		}
	}
}
