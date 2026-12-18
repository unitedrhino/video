package hevc

import (
	"math/rand"
	"testing"
)

// TestWeightUniCombineMatchesGo 随机差分：整块入口 weightUniCombine 与
// 原 weightUni 在 8 位/各宽高/两种 stride 上逐像素一致。
func TestWeightUniCombineMatchesGo(t *testing.T) {
	r := rand.New(rand.NewSource(179))

	widths := []int{1, 2, 3, 4, 5, 7, 8, 12, 15, 16, 17, 24, 32, 33, 64}
	heights := []int{1, 2, 3, 4, 8, 16, 32}

	for _, w := range widths {
		for _, h := range heights {
			for _, highPrecision := range []bool{false, true} {
				srcStride := w + 1 + r.Intn(8)
				dstStride := w + 1 + r.Intn(8)

				src := make([]int16, srcStride*(h+1))
				for i := range src {
					// 覆盖 int16 全域，含可能令中间值超界的极端样本。
					src[i] = int16(r.Intn(65536) - 32768)
				}

				dstA := make([]uint8, dstStride*(h+2))
				dstB := make([]uint8, dstStride*(h+2))
				for i := range dstA {
					dstA[i] = uint8(r.Intn(256))
					dstB[i] = dstA[i]
				}

				offA := dstStride + r.Intn(4)
				offB := offA

				denom := r.Intn(8)
				weight := 1 + r.Intn(512)
				offset := r.Intn(1<<10) - 512

				weightUniCombine(dstA, offA, dstStride, src, srcStride, w, h,
					weight, offset, denom, 8, highPrecision)
				weightUni(dstB, offB, dstStride, src, srcStride, w, h,
					weight, offset, denom, 8, highPrecision)

				for j := range h {
					for i := range w {
						a := dstA[offA+j*dstStride+i]
						b := dstB[offB+j*dstStride+i]
						if a != b {
							t.Fatalf("w=%d h=%d hp=%v denom=%d (%d,%d): got %d want %d",
								w, h, highPrecision, denom, i, j, a, b)
						}
					}
				}
			}
		}
	}
}

// TestWeightUniCombineExtreme 验证极端权重与偏移下 SIMD 与标量回退一致。
func TestWeightUniCombineExtreme(t *testing.T) {
	if !wideKernels() {
		t.Skip("无 AVX-512，整块内核走标量回退")
	}

	r := rand.New(rand.NewSource(180))

	for _, denom := range []int{0, 1, 2, 5, 7, 8} {
		w, h := 16, 4
		srcStride := w + 3
		dstStride := w + 2

		src := make([]int16, srcStride*(h+1))
		for i := range src {
			src[i] = int16(r.Intn(65536) - 32768)
		}

		dstA := make([]uint8, dstStride*(h+1))
		dstB := make([]uint8, dstStride*(h+1))

		weightUniBlock8(dstA[dstStride:], dstStride, src, srcStride, w, h,
			-30000, 40000, denom, true)
		for j := range h {
			for i := range w {
				v := int32(src[j*srcStride+i])

				log2Wd := denom + max(2, 14-8)
				o := int32(40000)

				if log2Wd >= 1 {
					v = ((v*(-30000) + 1<<(log2Wd-1)) >> log2Wd) + o
				} else {
					v = v*(-30000) + o
				}

				if v < 0 {
					v = 0
				} else if v > 255 {
					v = 255
				}

				if dstA[dstStride+j*dstStride+i] != uint8(v) {
					t.Fatalf("denom=%d (%d,%d): got %d want %d", denom, i, j,
						dstA[dstStride+j*dstStride+i], v)
				}
			}
		}

		_ = dstB
	}
}
