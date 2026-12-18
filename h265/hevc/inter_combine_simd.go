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

	// 此实现会生成 AVX-512 指令；不支持时保留普通 amd64 CPU 的可用性。
	if !archsimd.X86.AVX512() || log2Wd < 1 || log2Wd > 30 {
		weightUniBlockScalar8(dst, dstStride, src, srcStride, w, h,
			weight, int(o), log2Wd)

		return
	}

	// DotProductPairs 每 dword 相邻两元素乘积相加：系数取隔位 w/0 与 0/w，
	// 使偶 dword 与奇 dword 分别得到单个像素的乘积，与标量公式一致。
	var cw, cz [16]int16
	for i := 0; i < 16; i += 2 {
		cw[i], cw[i+1] = int16(weight), 0
		cz[i], cz[i+1] = 0, int16(weight)
	}
	weightRowsLo := archsimd.LoadInt16x16Array(&cw)
	weightRowsHi := archsimd.LoadInt16x16Array(&cz)

	var rv, ov, zv, mv [16]int32
	var sv [16]uint32
	for i := 0; i < 16; i++ {
		rv[i] = int32(1) << uint(log2Wd-1)
		sv[i] = uint32(log2Wd)
		ov[i] = o
		zv[i], mv[i] = 0, 255
	}
	round := archsimd.LoadInt32x16Array(&rv)
	shift := archsimd.LoadUint32x16Array(&sv)
	offs := archsimd.LoadInt32x16Array(&ov)
	zeros := archsimd.LoadInt32x16Array(&zv)
	maxs := archsimd.LoadInt32x16Array(&mv)
	rLo, sLo, oLo := round.GetLo(), shift.GetLo(), offs.GetLo()
	zLo, mLo := zeros.GetLo(), maxs.GetLo()

	n := w &^ 15

	for j := range h {
		s := src[j*srcStride:]
		d := dst[j*dstStride:]

		x := 0
		for ; x+16 <= n; x += 16 {
			v := archsimd.LoadInt16x16(s[x : x+16 : x+16])
			// DotProductPairs 与隔位系数配对：e 得偶位像素、o16 得奇位像素，
			// 交错后即原像素顺序。
			pe := v.DotProductPairs(weightRowsLo).Add(rLo).ShiftRight(sLo).
				Add(oLo).Max(zLo).Min(mLo).SaturateToInt16()
			po := v.DotProductPairs(weightRowsHi).Add(rLo).ShiftRight(sLo).
				Add(oLo).Max(zLo).Min(mLo).SaturateToInt16()
			// VPMOVUSWB 只填返回向量的低 8 字节，落到临时缓冲后拼 16 字节。
			var b [16]uint8
			pe.InterleaveLo(po).ToBits().SaturateToUint8().StoreArray((*[16]uint8)(b[:16]))
			hi := pe.InterleaveHi(po).ToBits().SaturateToUint8()
			var hb [16]uint8
			hi.StoreArray((*[16]uint8)(hb[:]))
			copy(b[8:16], hb[:8])
			copy(d[x:x+16], b[:16])
		}

		for ; x < w; x++ { // 尾部残段标量，与原实现公式一致
			t := int32(s[x])
			t = ((t*int32(weight) + int32(1)<<uint(log2Wd-1)) >> uint(log2Wd)) + o
			if t < 0 {
				t = 0
			} else if t > 255 {
				t = 255
			}
			d[x] = uint8(t)
		}
	}
}
