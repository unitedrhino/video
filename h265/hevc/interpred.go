// 文件说明：HEVC 帧间预测的亮度与色度插值及运动补偿内核选择。
package hevc

import "runtime"

// mcTapWidth4 标记滤波内核是否支持四列尾块。ARM64 NEON 每轮固定读写八列。
const mcTapWidth4 = runtime.GOARCH != "arm64"

// mcCopyWidthOK 仅允许整行能由当前架构的复制内核完整处理的宽度。
func mcCopyWidthOK(w int) bool {
	if runtime.GOARCH == "arm64" {
		return w%8 == 0
	}
	return w%4 == 0
}

// Table 8-11.
// lumaFilter16 is the same table at the width the kernels multiply in.
var lumaFilter16 = func() [4][8]int16 {
	var f [4][8]int16

	for i, row := range lumaFilter {
		for j, v := range row {
			f[i][j] = int16(v)
		}
	}

	return f
}()

var lumaFilter = [4][8]int32{
	{0, 0, 0, 64, 0, 0, 0, 0},
	{-1, 4, -10, 58, 17, -5, 1, 0},
	{-1, 4, -11, 40, 40, -11, 4, -1},
	{0, 1, -5, 17, 58, -10, 4, -1},
}

// Table 8-12.
// chromaFilter16 is the same table at the width the kernels multiply in.
var chromaFilter16 = func() [8][4]int16 {
	var f [8][4]int16

	for i, row := range chromaFilter {
		for j, v := range row {
			f[i][j] = int16(v)
		}
	}

	return f
}()

var chromaFilter = [8][4]int32{
	{0, 64, 0, 0},
	{-2, 58, 10, -2},
	{-4, 54, 16, -2},
	{-6, 46, 28, -4},
	{-4, 36, 36, -4},
	{-4, 28, 46, -6},
	{-2, 16, 54, -4},
	{-2, 10, 58, -2},
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}

	if v > hi {
		return hi
	}

	return v
}

// mcLuma is the luma sample interpolation of 8.5.3.3.3.1. It writes the
// 14-bit intermediate the weighted prediction process consumes.
func mcLuma[P pixel](dst []int16, dstStride int, src []P, srcStride, picW, picH,
	x, y, xFrac, yFrac, w, h, bitDepth int, scratch []int32, tmp16 []int16, pad []P,
) {
	shift1 := min(4, bitDepth-8)
	shift2 := 6
	shift3 := max(2, 14-bitDepth)

	// The eight-tap support reaches three samples back and four forward. When
	// it leaves the picture the region is copied out once with the edge
	// clamping of 8.5.3.3.3, so the filters below index the source directly.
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

	// 仅在汇编能够整行处理时使用，四列尾块在八列内核上走标量路径。
	asm := mcTapAsm
	if bitDepth != 8 || w%4 != 0 || (!mcTapWidth4 && w%8 != 0) {
		asm = nil
	}

	p8, _ := any(src).([]uint8)
	if p8 == nil {
		asm = nil
	}

	// 行基指针直接索引的标量回退：w 非 4 倍数或非 8 位时执行。
	switch {
	case xFrac == 0 && yFrac == 0:
		if p8 != nil && mcCopyWidthOK(w) && mcCopyAsm != nil {
			mcCopyAsm(dst, dstStride, p8[y*srcStride+x:], srcStride, w, h, shift3)

			return
		}

		for j := range h {
			row := src[(y+j)*srcStride+x:]
			out := dst[j*dstStride : j*dstStride+w]

			for i := range out {
				out[i] = int16(int32(row[i]) << shift3)
			}
		}

	case yFrac == 0:
		if asm != nil {
			asm(dst, dstStride, p8[y*srcStride+x-3:], srcStride, 1, w, h,
				lumaFilter16[xFrac][:])

			return
		}

		f := &lumaFilter[xFrac]
		f0, f1, f2, f3, f4, f5, f6, f7 := f[0], f[1], f[2], f[3], f[4], f[5], f[6], f[7]

		for j := range h {
			row := src[(y+j)*srcStride+x-3:]
			out := dst[j*dstStride : j*dstStride+w]

			for i := range out {
				p := row[i:]
				v := f0*int32(p[0]) + f1*int32(p[1]) + f2*int32(p[2]) + f3*int32(p[3]) +
					f4*int32(p[4]) + f5*int32(p[5]) + f6*int32(p[6]) + f7*int32(p[7])

				out[i] = int16(v >> shift1)
			}
		}

	case xFrac == 0:
		if asm != nil {
			asm(dst, dstStride, p8[(y-3)*srcStride+x:], srcStride, srcStride, w, h,
				lumaFilter16[yFrac][:])

			return
		}

		f := &lumaFilter[yFrac]
		f0, f1, f2, f3, f4, f5, f6, f7 := f[0], f[1], f[2], f[3], f[4], f[5], f[6], f[7]

		for j := range h {
			out := dst[j*dstStride : j*dstStride+w]
			r0 := src[(y+j-3)*srcStride+x:]
			r1 := src[(y+j-2)*srcStride+x:]
			r2 := src[(y+j-1)*srcStride+x:]
			r3 := src[(y+j+0)*srcStride+x:]
			r4 := src[(y+j+1)*srcStride+x:]
			r5 := src[(y+j+2)*srcStride+x:]
			r6 := src[(y+j+3)*srcStride+x:]
			r7 := src[(y+j+4)*srcStride+x:]

			for i := range out {
				v := f0*int32(r0[i]) + f1*int32(r1[i]) + f2*int32(r2[i]) + f3*int32(r3[i]) +
					f4*int32(r4[i]) + f5*int32(r5[i]) + f6*int32(r6[i]) + f7*int32(r7[i])

				out[i] = int16(v >> shift1)
			}
		}

	default:
		if asm != nil && mcTapV16Asm != nil {
			t := tmp16[:(h+7)*w]

			asm(t, w, p8[(y-3)*srcStride+x-3:], srcStride, 1, w, h+7,
				lumaFilter16[xFrac][:])
			mcTapV16Asm(dst, dstStride, t, w, w, h, shift2, lumaFilter16[yFrac][:])

			return
		}

		fx, fy := &lumaFilter[xFrac], &lumaFilter[yFrac]
		fx0, fx1, fx2, fx3, fx4, fx5, fx6, fx7 := fx[0], fx[1], fx[2], fx[3], fx[4], fx[5], fx[6], fx[7]
		fy0, fy1, fy2, fy3, fy4, fy5, fy6, fy7 := fy[0], fy[1], fy[2], fy[3], fy[4], fy[5], fy[6], fy[7]

		tmp := scratch[:(h+7)*w]

		for j := range h + 7 {
			row := src[(y+j-3)*srcStride+x-3:]
			out := tmp[j*w : j*w+w]

			for i := range out {
				p := row[i:]
				v := fx0*int32(p[0]) + fx1*int32(p[1]) + fx2*int32(p[2]) + fx3*int32(p[3]) +
					fx4*int32(p[4]) + fx5*int32(p[5]) + fx6*int32(p[6]) + fx7*int32(p[7])

				out[i] = v >> shift1
			}
		}

		for j := range h {
			out := dst[j*dstStride : j*dstStride+w]
			t0 := tmp[(j+0)*w:]
			t1 := tmp[(j+1)*w:]
			t2 := tmp[(j+2)*w:]
			t3 := tmp[(j+3)*w:]
			t4 := tmp[(j+4)*w:]
			t5 := tmp[(j+5)*w:]
			t6 := tmp[(j+6)*w:]
			t7 := tmp[(j+7)*w:]

			for i := range out {
				v := fy0*int32(t0[i]) + fy1*int32(t1[i]) + fy2*int32(t2[i]) + fy3*int32(t3[i]) +
					fy4*int32(t4[i]) + fy5*int32(t5[i]) + fy6*int32(t6[i]) + fy7*int32(t7[i])

				out[i] = int16(v >> shift2)
			}
		}
	}
}

// mcChroma is the chroma sample interpolation of 8.5.3.3.3.2.
func mcChroma[P pixel](dst []int16, dstStride int, src []P, srcStride, picW, picH,
	x, y, xFrac, yFrac, w, h, bitDepth int, scratch []int32, tmp16 []int16, pad []P,
) {
	shift1 := min(4, bitDepth-8)
	shift2 := 6
	shift3 := max(2, 14-bitDepth)

	// The four-tap support reaches one sample back and two forward.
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

	p8, _ := any(src).([]uint8)

	asm := mcTapAsm
	if bitDepth != 8 || w%4 != 0 || (!mcTapWidth4 && w%8 != 0) || p8 == nil {
		asm = nil
	}

	switch {
	case xFrac == 0 && yFrac == 0:
		if p8 != nil && mcCopyWidthOK(w) && bitDepth == 8 && mcCopyAsm != nil {
			mcCopyAsm(dst, dstStride, p8[y*srcStride+x:], srcStride, w, h, shift3)

			return
		}

		for j := range h {
			for i := range w {
				dst[j*dstStride+i] = int16(at(x+i, y+j) << shift3)
			}
		}

	case yFrac == 0:
		if asm != nil {
			asm(dst, dstStride, p8[y*srcStride+x-1:], srcStride, 1, w, h,
				chromaFilter16[xFrac][:])

			return
		}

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
		if asm != nil {
			asm(dst, dstStride, p8[(y-1)*srcStride+x:], srcStride, srcStride, w, h,
				chromaFilter16[yFrac][:])

			return
		}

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
		if asm != nil && mcTapV16Asm != nil {
			t := tmp16[:(h+3)*w]

			asm(t, w, p8[(y-1)*srcStride+x-1:], srcStride, 1, w, h+3,
				chromaFilter16[xFrac][:])
			mcTapV16Asm(dst, dstStride, t, w, w, h, shift2, chromaFilter16[yFrac][:])

			return
		}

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

				dst[j*dstStride+i] = int16(v >> shift2)
			}
		}
	}
}

// emulate copies a region out of a reference picture, repeating the edge
// samples where it falls outside, so a filter reading it needs no bounds
// check.
func emulate[P pixel](dst []P, src []P, srcStride, picW, picH, x, y, w, h int) {
	for j := range h {
		sy := clampInt(y+j, 0, picH-1)
		row := src[sy*srcStride:]
		out := dst[j*w : j*w+w]

		// The inside part is a copy; only the overhang repeats.
		lo := clampInt(-x, 0, w)
		hi := clampInt(picW-x, 0, w)

		for i := range lo {
			out[i] = row[0]
		}

		if hi > lo {
			copy(out[lo:hi], row[x+lo:x+hi])
		}

		for i := hi; i < w; i++ {
			out[i] = row[picW-1]
		}
	}
}

// predUni is the default uni-prediction of 8.5.3.3.4.2.
func predUni[P pixel](dst []P, dstOff, dstStride int, src []int16, srcStride, w, h, bitDepth int) {
	shift := max(2, 14-bitDepth)

	if k := predUniAsm; k != nil && bitDepth == 8 {
		if p, ok := any(dst).([]uint8); ok {
			// 宽恰为 4 时宽 8 内核无能为力，走专用的每行 4 像素内核。
			if w == 4 {
				if predUni4Hook != nil {
					predUni4Hook(p[dstOff:], dstStride, src, srcStride, h, shift)

					return
				}
			} else if n := w &^ 7; n != 0 {
				k(p[dstOff:], dstStride, src, srcStride, n, h, shift)

				if n == w {
					return
				}

				dstOff += n
				src = src[n:]
				w -= n
			}
		}
	}

	predUniGo(dst, dstOff, dstStride, src, srcStride, w, h, bitDepth, shift)
}

func predUniGo[P pixel](dst []P, dstOff, dstStride int, src []int16, srcStride, w, h, bitDepth, shift int) {
	off := int32(1) << (shift - 1)
	maxV := int32(1)<<bitDepth - 1

	for j := range h {
		for i := range w {
			v := (int32(src[j*srcStride+i]) + off) >> shift
			dst[dstOff+j*dstStride+i] = P(clip3(v, 0, maxV))
		}
	}
}

// predBi is the default bi-prediction of 8.5.3.3.4.2.
func predBi[P pixel](dst []P, dstOff, dstStride int, a, b []int16, srcStride, w, h, bitDepth int) {
	shift := max(2, 14-bitDepth) + 1

	if k := predBiAsm; k != nil && bitDepth == 8 {
		if p, ok := any(dst).([]uint8); ok {
			// 宽恰为 4 时宽 8 内核无能为力，走专用的每行 4 像素内核。
			if w == 4 {
				if predBi4Hook != nil {
					predBi4Hook(p[dstOff:], dstStride, a, b, srcStride, h, shift)

					return
				}
			} else if n := w &^ 7; n != 0 {
				k(p[dstOff:], dstStride, a, b, srcStride, n, h, shift)

				if n == w {
					return
				}

				dstOff += n
				a, b = a[n:], b[n:]
				w -= n
			}
		}
	}

	predBiGo(dst, dstOff, dstStride, a, b, srcStride, w, h, bitDepth, shift)
}

func predBiGo[P pixel](dst []P, dstOff, dstStride int, a, b []int16, srcStride, w, h,
	bitDepth, shift int,
) {
	off := int32(1) << (shift - 1)
	maxV := int32(1)<<bitDepth - 1

	for j := range h {
		for i := range w {
			v := (int32(a[j*srcStride+i]) + int32(b[j*srcStride+i]) + off) >> shift
			dst[dstOff+j*dstStride+i] = P(clip3(v, 0, maxV))
		}
	}
}

// weightUni is the explicit weighted uni-prediction of 8.5.3.3.4.3.
func weightUni[P pixel](dst []P, dstOff, dstStride int, src []int16, srcStride,
	w, h, weight, offset, denom, bitDepth int, highPrecision bool,
) {
	shift1 := max(2, 14-bitDepth)
	log2Wd := denom + shift1
	maxV := int32(1)<<bitDepth - 1

	o := int32(offset)
	if !highPrecision {
		o <<= bitDepth - 8
	}

	// 8bit 输出时走 SIMD 行处理(GOEXPERIMENT=simd 构建;其余构建下
	// weightUniRowSIMD8 为纯 Go 兜底,数值一致)
	if bitDepth == 8 {
		if d8, ok := any(dst).([]uint8); ok {
			for j := range h {
				sr := src[j*srcStride : j*srcStride+w]
				dd := d8[dstOff+j*dstStride : dstOff+j*dstStride+w]
				weightUniRowSIMD8(sr, dd, weight, log2Wd, int(o), int(maxV))
			}
			return
		}
	}

	for j := range h {
		for i := range w {
			v := int32(src[j*srcStride+i])

			if log2Wd >= 1 {
				v = ((v*int32(weight) + 1<<(log2Wd-1)) >> log2Wd) + o
			} else {
				v = v*int32(weight) + o
			}

			dst[dstOff+j*dstStride+i] = P(clip3(v, 0, maxV))
		}
	}
}

// weightBi is the explicit weighted bi-prediction of 8.5.3.3.4.3.
func weightBi[P pixel](dst []P, dstOff, dstStride int, a, b []int16, srcStride,
	w, h, w0, w1, o0, o1, denom, bitDepth int, highPrecision bool,
) {
	shift1 := max(2, 14-bitDepth)
	log2Wd := denom + shift1
	maxV := int32(1)<<bitDepth - 1

	oa, ob := int32(o0), int32(o1)
	if !highPrecision {
		oa <<= bitDepth - 8
		ob <<= bitDepth - 8
	}

	for j := range h {
		for i := range w {
			v := int32(a[j*srcStride+i])*int32(w0) + int32(b[j*srcStride+i])*int32(w1) +
				(oa+ob+1)<<log2Wd

			dst[dstOff+j*dstStride+i] = P(clip3(v>>(log2Wd+1), 0, maxV))
		}
	}
}
