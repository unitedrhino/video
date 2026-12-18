// 文件说明：AVX2 多行打包 SAD 内核与 SSE2/纯 Go 路径的随机极值差分。
package h264enc

import (
	"math/rand"
	"testing"
)

// TestSadPackedExtremes 覆盖奇偶高度、极端行距差、奇偶行距与 0/255 极值:
// 宽 8/16 的打包路径与逐像素参考在每组参数下必须逐位一致。
func TestSadPackedExtremes(t *testing.T) {
	rng := rand.New(rand.NewSource(2026018))
	heights := []int{1, 2, 3, 4, 5, 7, 8, 9, 15, 16, 17, 31, 32, 33, 63, 64}
	strides := []int{16, 17, 18, 23, 32, 64, 4096, 4097, 8192}
	for _, h := range heights {
		for _, aStride := range strides {
			for _, bStride := range strides {
				// 大行距下限制行数避免内存放大;块宽 16 + 少量列余量
				rows := h
				if aStride >= 4096 || bStride >= 4096 {
					if rows > 8 {
						continue
					}
				}
				guardA := aStride*(rows-1) + 16 + 8
				guardB := bStride*(rows-1) + 16 + 8
				a := make([]uint8, guardA+7)
				b := make([]uint8, guardB+7)
				mode := rng.Intn(4)
				for i := range a {
					switch mode {
					case 0:
						a[i] = uint8(rng.Intn(256))
					case 1:
						a[i] = 255
					case 2:
						a[i] = uint8(i * 13)
					default:
						a[i] = uint8(rng.Intn(3)) * 255
					}
				}
				for i := range b {
					switch mode {
					case 0:
						b[i] = uint8(rng.Intn(256))
					case 1:
						b[i] = 0
					case 2:
						b[i] = uint8(i * 29)
					default:
						b[i] = uint8(rng.Intn(2)) * 255
					}
				}
				offA := rng.Intn(8)
				offB := rng.Intn(8)
				for _, width := range []int{8, 16} {
					var got int
					if width == 8 {
						got = sadBlock8Asm(&a[offA], uintptr(aStride), &b[offB], uintptr(bStride), h)
					} else {
						got = sadBlockAsm(&a[offA], uintptr(aStride), &b[offB], uintptr(bStride), h)
					}
					want := 0
					for y := 0; y < h; y++ {
						for x := 0; x < width; x++ {
							d := int(a[offA+y*aStride+x]) - int(b[offB+y*bStride+x])
							if d < 0 {
								d = -d
							}
							want += d
						}
					}
					if got != want {
						t.Fatalf("SAD w=%d h=%d stride=%d/%d off=%d/%d mode=%d: got %d != want %d",
							width, h, aStride, bStride, offA, offB, mode, got, want)
					}
				}
			}
		}
	}
}

// TestSkipLumaPackedQuadrants 覆盖四象限打包内核的随机极值、行距组合与
// 输出顺序(左上/右上/左下/右下),并与逐像素参考比对。
func TestSkipLumaPackedQuadrants(t *testing.T) {
	rng := rand.New(rand.NewSource(31415926))
	strides := []int{16, 24, 48, 1024, 2049, 4096}
	for _, aStride := range strides {
		for _, bStride := range strides {
			for round := 0; round < 3; round++ {
				a := make([]uint8, aStride*16+64)
				b := make([]uint8, bStride*16+64)
				fill := func(buf []uint8, r int) {
					for i := range buf {
						switch r {
						case 0:
							buf[i] = uint8(rng.Intn(256))
						case 1:
							buf[i] = uint8(rng.Intn(2)) * 255
						default:
							buf[i] = uint8(i * 17)
						}
					}
				}
				fill(a, round)
				fill(b, round)
				offA := rng.Intn(32)
				offB := rng.Intn(32)
				var got, want [4]int
				total := skipLumaSAD(a[offA:], aStride, b[offB:], bStride, &got)
				for y := 0; y < 16; y++ {
					for x := 0; x < 16; x++ {
						d := int(a[offA+y*aStride+x]) - int(b[offB+y*bStride+x])
						if d < 0 {
							d = -d
						}
						want[2*(y/8)+x/8] += d
					}
				}
				if got != want || total != want[0]+want[1]+want[2]+want[3] {
					t.Fatalf("四象限 stride=%d/%d round=%d: got %v (total %d) want %v", aStride, bStride, round, got, total, want)
				}
			}
		}
	}
}
