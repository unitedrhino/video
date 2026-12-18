//go:build goexperiment.simd && go1.27 && amd64 && !noasm

// 文件说明：combineInto 8 位加权单预测的整块 SIMD 实现。与逐行版本
// weightUniRowSIMD8 的差别在于向量常量只构造一次，循环按整块推进，
// 消除每行重复的常量装载与切片构造开销。数值逐像素一致：
// ((src*weight + 1<<(log2Wd-1)) >> log2Wd) + offset 后夹到 [0,255]。
package hevc

import "simd/archsimd"

// weightUniBlock8 处理 w×h 整块：src 为 int16 输入（行距 srcStride），
// dst 为 uint8 输出（行距 dstStride，已偏移到块首）。
func weightUniBlock8(dst []uint8, dstStride int, src []int16, srcStride,
	w, h, weight, offset, denom int, highPrecision bool,
) {
	shift1 := max(2, 14-8)
	log2Wd := denom + shift1

	o := int32(offset)
	if !highPrecision {
		o <<= 8 - 8
	}

	// 仅 AVX-512 且参数在安全范围时走向量整块路径；其余回退逐像素实现。
	if !archsimd.X86.AVX512() || log2Wd < 1 || log2Wd > 31 || w <= 0 || h <= 0 {
		weightUniBlockScalar8(dst, dstStride, src, srcStride, w, h,
			weight, int(o), log2Wd)

		return
	}
	if w < 8 {
		weightUniBlockScalar8(dst, dstStride, src, srcStride, w, h,
			weight, int(o), log2Wd)
		return
	}

	// 向量常量按块构造一次；16 宽段用 512 位，8 宽尾段用 256 位。
	var wv16 archsimd.Int32x16
	var rv16 archsimd.Int32x16
	var sv16 archsimd.Uint32x16
	var ov16 archsimd.Int32x16
	var zv16 archsimd.Int32x16
	var mv16 archsimd.Int32x16
	if w >= 16 {
		wv16 = archsimd.BroadcastInt32x16(int32(weight))
		rv16 = archsimd.BroadcastInt32x16(int32(1) << uint(log2Wd-1))
		sv16 = archsimd.BroadcastUint32x16(uint32(log2Wd))
		ov16 = archsimd.BroadcastInt32x16(o)
		zv16 = archsimd.BroadcastInt32x16(0)
		mv16 = archsimd.BroadcastInt32x16(255)
	}
	wv8 := archsimd.BroadcastInt32x8(int32(weight))
	rv8 := archsimd.BroadcastInt32x8(int32(1) << uint(log2Wd-1))
	sv8 := archsimd.BroadcastUint32x8(uint32(log2Wd))
	ov8 := archsimd.BroadcastInt32x8(o)
	zv8 := archsimd.BroadcastInt32x8(0)
	mv8 := archsimd.BroadcastInt32x8(255)

	round := int32(1) << uint(log2Wd-1)
	for j := 0; j < h; j++ {
		s := src[j*srcStride : j*srcStride+w]
		d := dst[j*dstStride : j*dstStride+w]
		x := 0
		for ; x+16 <= w; x += 16 {
			v := archsimd.LoadInt16x16Array((*[16]int16)(s[x : x+16])).ExtendToInt32()
			v = v.Mul(wv16).Add(rv16).ShiftRight(sv16).Add(ov16).Max(zv16).Min(mv16)
			v.AsUint32x16().SaturateToUint8().Store(d[x : x+16])
		}
		if x+8 <= w {
			v := archsimd.LoadInt16x8Array((*[8]int16)(s[x : x+8])).ExtendToInt32()
			v = v.Mul(wv8).Add(rv8).ShiftRight(sv8).Add(ov8).Max(zv8).Min(mv8)
			v.AsUint32x8().SaturateToUint8().StorePart(d[x : x+8])
			x += 8
		}
		for ; x < w; x++ {
			v := ((int32(s[x])*int32(weight) + round) >> uint(log2Wd)) + o
			if v < 0 {
				v = 0
			} else if v > 255 {
				v = 255
			}
			d[x] = uint8(v)
		}
	}
}
