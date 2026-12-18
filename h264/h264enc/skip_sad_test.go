// 文件说明：校验 SIMD 和通用 Go 的独立行距四象限 SAD。
package h264enc

import (
	"math/rand/v2"
	"testing"
)

// TestSkipLumaStridedSAD 覆盖非对齐、不同输入行距和最短有效切片。
func TestSkipLumaStridedSAD(t *testing.T) {
	rng := rand.New(rand.NewPCG(166, 1080))
	for _, as := range []int{16, 22, 48, 1920} {
		for _, bs := range []int{16, 33, 64, 1984} {
			for offset := range 16 {
				a := make([]uint8, offset+15*as+16)[offset:]
				b := make([]uint8, 15-offset+15*bs+16)[15-offset:]
				for i := range a {
					a[i] = uint8(rng.Uint32())
				}
				for i := range b {
					b[i] = uint8(rng.Uint32())
				}
				var got, want [4]int
				for y := range 16 {
					for x := range 16 {
						want[2*(y/8)+x/8] += absDiff(a[y*as+x], b[y*bs+x])
					}
				}
				if total := skipLumaSAD(a, as, b, bs, &got); got != want || total != want[0]+want[1]+want[2]+want[3] {
					t.Fatalf("stride %d,%d offset %d: have %v/%d, want %v", as, bs, offset, got, total, want)
				}
			}
		}
	}
}
