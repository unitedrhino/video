package hevc

// 文件说明：hevc-mc3 运动补偿热路径改造的随机差分测试。引用实现逐字转录
// 改造前 interpred.go 的标量循环与逐行 copy 语义，覆盖 8/10/12 位、奇偶
// 宽度、全部分数相位与画面内外位置，要求逐字节一致。

import (
	"bytes"
	"math/rand/v2"
	"testing"
)

// refMCLumaScalar 转录改造前 mcLuma 的纯 Go 标量回退：先按 8.5.3.3.3 做
// emulate 边界拷贝，再直接索引（等价于改造前闭包读 pad 的行为）。
func refMCLumaScalar(dst []int16, dstStride int, src []uint8, srcStride, picW, picH,
	x, y, xFrac, yFrac, w, h, bitDepth int, scratch []int32, pad []uint8,
) {
	shift1 := min(4, bitDepth-8)
	shift3 := max(2, 14-bitDepth)

	ox, ew := 0, w
	if xFrac != 0 {
		ox, ew = -3, w+7
	}

	oy, eh := 0, h
	if yFrac != 0 {
		oy, eh = -3, h+7
	}

	if x+ox < 0 || y+oy < 0 || x+ox+ew > picW || y+oy+eh > picH {
		emulate(pad, src, srcStride, picW, picH, x+ox, y+oy, ew, eh)

		src, srcStride = pad, ew
		x, y = -ox, -oy
	}

	at := func(px, py int) int32 {
		return int32(src[py*srcStride+px])
	}

	switch {
	case xFrac == 0 && yFrac == 0:
		for j := range h {
			for i := range w {
				dst[j*dstStride+i] = int16(at(x+i, y+j) << shift3)
			}
		}

	case yFrac == 0:
		f := &lumaFilter[xFrac]

		for j := range h {
			for i := range w {
				var v int32
				for k := range 8 {
					v += f[k] * at(x+i+k-3, y+j)
				}

				dst[j*dstStride+i] = int16(v >> shift1)
			}
		}

	case xFrac == 0:
		f := &lumaFilter[yFrac]

		for j := range h {
			for i := range w {
				var v int32
				for k := range 8 {
					v += f[k] * at(x+i, y+j+k-3)
				}

				dst[j*dstStride+i] = int16(v >> shift1)
			}
		}

	default:
		fx, fy := &lumaFilter[xFrac], &lumaFilter[yFrac]

		tmp := scratch[:(h+7)*w]

		for j := range h + 7 {
			for i := range w {
				var v int32
				for k := range 8 {
					v += fx[k] * at(x+i+k-3, y+j-3)
				}

				tmp[j*w+i] = v >> shift1
			}
		}

		for j := range h {
			for i := range w {
				var v int32
				for k := range 8 {
					v += fy[k] * tmp[(j+k)*w+i]
				}

				dst[j*dstStride+i] = int16(v >> 6)
			}
		}
	}
}

// refMCChromaScalar 转录改造前 mcChroma 的纯 Go 标量回退：先 emulate 再索引。
func refMCChromaScalar(dst []int16, dstStride int, src []uint8, srcStride, picW, picH,
	x, y, xFrac, yFrac, w, h, bitDepth int, scratch []int32, pad []uint8,
) {
	shift1 := min(4, bitDepth-8)
	shift3 := max(2, 14-bitDepth)

	ox, ew := 0, w
	if xFrac != 0 {
		ox, ew = -1, w+3
	}

	oy, eh := 0, h
	if yFrac != 0 {
		oy, eh = -1, h+3
	}

	if x+ox < 0 || y+oy < 0 || x+ox+ew > picW || y+oy+eh > picH {
		emulate(pad, src, srcStride, picW, picH, x+ox, y+oy, ew, eh)

		src, srcStride = pad, ew
		x, y = -ox, -oy
	}

	at := func(px, py int) int32 {
		return int32(src[py*srcStride+px])
	}

	switch {
	case xFrac == 0 && yFrac == 0:
		for j := range h {
			for i := range w {
				dst[j*dstStride+i] = int16(at(x+i, y+j) << shift3)
			}
		}

	case yFrac == 0:
		f := &chromaFilter[xFrac]

		for j := range h {
			for i := range w {
				var v int32
				for k := range 4 {
					v += f[k] * at(x+i+k-1, y+j)
				}

				dst[j*dstStride+i] = int16(v >> shift1)
			}
		}

	case xFrac == 0:
		f := &chromaFilter[yFrac]

		for j := range h {
			for i := range w {
				var v int32
				for k := range 4 {
					v += f[k] * at(x+i, y+j+k-1)
				}

				dst[j*dstStride+i] = int16(v >> shift1)
			}
		}

	default:
		fx, fy := &chromaFilter[xFrac], &chromaFilter[yFrac]

		tmp := scratch[:(h+3)*w]

		for j := range h + 3 {
			for i := range w {
				var v int32
				for k := range 4 {
					v += fx[k] * at(x+i+k-1, y+j-1)
				}

				tmp[j*w+i] = v >> shift1
			}
		}

		for j := range h {
			for i := range w {
				var v int32
				for k := range 4 {
					v += fy[k] * tmp[(j+k)*w+i]
				}

				dst[j*dstStride+i] = int16(v >> 6)
			}
		}
	}
}

// mcFixRunMCLuma 对一组尺寸、相位、位置与位深逐项比较 mcLuma 与引用实现。
func mcFixRunMCLuma(t *testing.T, ws, hs []int, depths []int) {
	t.Helper()

	r := rand.New(rand.NewPCG(77, 78))

	const picW, picH = 32, 32

	src := make([]uint8, picW*picH)
	for i := range src {
		src[i] = uint8(r.IntN(256))
	}

	for _, bitDepth := range depths {
		for _, w := range ws {
			for _, h := range hs {
				for xFrac := range 4 {
					for yFrac := range 4 {
						for _, xy := range [][2]int{
							{5, 5}, {0, 0}, {picW - w, picH - h}, {1, picH - 4}, {0, 2},
						} {
							got := make([]int16, w*h)
							want := make([]int16, w*h)

							mcLuma(got, w, src, picW, picW, picH,
								xy[0], xy[1], xFrac, yFrac, w, h, bitDepth,
								make([]int32, 40*64), make([]int16, 40*64), make([]uint8, 71*71))
							refMCLumaScalar(want, w, src, picW, picW, picH,
								xy[0], xy[1], xFrac, yFrac, w, h, bitDepth,
								make([]int32, 40*64), make([]uint8, 71*71))

							for i := range got {
								if got[i] != want[i] {
									t.Fatalf("bd=%d %dx%d frac=%d,%d at %v: [%d] = %d, want %d",
										bitDepth, w, h, xFrac, yFrac, xy, i, got[i], want[i])
								}
							}
						}
					}
				}
			}
		}
	}
}

// mcFixRunMCChroma 对色度插值逐项比较 mcChroma 与引用实现。
func mcFixRunMCChroma(t *testing.T, ws, hs []int, depths []int) {
	t.Helper()

	r := rand.New(rand.NewPCG(79, 80))

	const picW, picH = 32, 32

	src := make([]uint8, picW*picH)
	for i := range src {
		src[i] = uint8(r.IntN(256))
	}

	for _, bitDepth := range depths {
		for _, w := range ws {
			for _, h := range hs {
				for xFrac := range 4 {
					for yFrac := range 4 {
						for _, xy := range [][2]int{
							{4, 4}, {0, 0}, {picW - w, picH - h}, {1, picH - 3}, {2, 0},
						} {
							got := make([]int16, w*h)
							want := make([]int16, w*h)

							mcChroma(got, w, src, picW, picW, picH,
								xy[0], xy[1], xFrac, yFrac, w, h, bitDepth,
								make([]int32, 40*64), make([]int16, 40*64), make([]uint8, 40*40))
							refMCChromaScalar(want, w, src, picW, picW, picH,
								xy[0], xy[1], xFrac, yFrac, w, h, bitDepth,
								make([]int32, 40*64), make([]uint8, 40*40))

							for i := range got {
								if got[i] != want[i] {
									t.Fatalf("bd=%d %dx%d frac=%d,%d at %v: [%d] = %d, want %d",
										bitDepth, w, h, xFrac, yFrac, xy, i, got[i], want[i])
								}
							}
						}
					}
				}
			}
		}
	}
}

// TestMCFixMCLumaDifferential 覆盖亮度标量回退宽度（w 非 8 倍数走 Go 路径）
// 与恒等拷贝路径；w 为 8 倍数且 8 位时顺带核对汇编内核与引用一致。
func TestMCFixMCLumaDifferential(t *testing.T) {
	mcFixRunMCLuma(t, []int{4, 12, 16}, []int{4, 8, 12}, []int{8, 10, 12})
}

// TestMCFixMCChromaDifferential 覆盖色度插值，重点是 w=4 与 w=12 标量路径。
func TestMCFixMCChromaDifferential(t *testing.T) {
	mcFixRunMCChroma(t, []int{4, 8, 12}, []int{4, 8}, []int{8, 10, 12})
}

// TestMCFixCopyRowsDifferential 以随机行距与指针偏移核对整像素复制内核
// 与逐行 copy 语义逐字节一致，覆盖特化宽度与其余 SSE2 回退宽度。
func TestMCFixCopyRowsDifferential(t *testing.T) {
	r := rand.New(rand.NewPCG(81, 82))

	for _, w := range []int{1, 2, 3, 4, 5, 7, 8, 12, 16, 20, 24, 32, 40, 48, 64, 65} {
		for _, h := range []int{1, 2, 3, 7, 8, 16, 33, 64, 65} {
			for iter := 0; iter < 4; iter++ {
				ds, ss := w+r.IntN(70), w+r.IntN(70)
				preD, preS := r.IntN(16), r.IntN(16)

				a := make([]byte, preS+(h-1)*ss+w+64)
				b := make([]byte, preD+(h-1)*ds+w+64)
				for i := range a {
					a[i] = byte(r.IntN(256))
				}

				for i := range b {
					b[i] = byte(r.IntN(256))
				}

				want := bytes.Clone(b)
				for y := range h {
					copy(want[preD+y*ds:preD+y*ds+w], a[preS+y*ss:preS+y*ss+w])
				}

				copyIntegerPredictionRows(b[preD:], a[preS:], ds, ss, w, h)

				if !bytes.Equal(b, want) {
					t.Fatalf("w=%d h=%d ds=%d ss=%d", w, h, ds, ss)
				}
			}
		}
	}
}
