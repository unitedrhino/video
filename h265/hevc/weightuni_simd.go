//go:build goexperiment.simd && go1.27 && amd64 && !noasm

// 文件说明：weighted prediction 的 SIMD 路径(GOEXPERIMENT=simd 构建时
// 启用,处理 8bit 输出)。逐元素标量乘用 DotProductPairs 与"系数偶位/
// 奇位隔位向量"配对实现(32 位乘积,规避 Int16 乘溢出),round/右移/
// offset/clip 全部在 dword 域完成;数值与 interpred.go 的纯 Go 泛型
// 路径完全一致(HpelWeightUniMatchesGo 对照测试覆盖)。
package hevc

import "simd/archsimd"

// weightUniRowSIMD8 处理一行:src 为该行 int16 输入(长度 w),
// dst 为该行 uint8 输出(长度 w);weight/log2Wd/offset/maxV 为标量。
func weightUniRowSIMD8(src []int16, dst []uint8, weight, log2Wd, offset, maxV int) {
	// 此实现会生成 AVX-512 指令；不支持时保留普通 amd64 CPU 的可用性。
	if !archsimd.X86.AVX512() {
		weightUniRowScalar8(src, dst, weight, log2Wd, offset, maxV)
		return
	}
	var ce, co [8]int16
	for i := 0; i < 8; i += 2 {
		ce[i], co[i+1] = int16(weight), int16(weight)
	}
	var rv, ov, zv, mv [4]int32
	var sv [4]uint32
	for i := 0; i < 4; i++ {
		rv[i] = int32(1) << uint(log2Wd-1)
		sv[i] = uint32(log2Wd)
		ov[i] = int32(offset)
		zv[i], mv[i] = 0, int32(maxV)
	}
	cev := archsimd.LoadInt16x8Array(&ce)
	cov := archsimd.LoadInt16x8Array(&co)
	round := archsimd.LoadInt32x4Array(&rv)
	shift := archsimd.LoadUint32x4Array(&sv)
	offs := archsimd.LoadInt32x4Array(&ov)
	zeros := archsimd.LoadInt32x4Array(&zv)
	maxs := archsimd.LoadInt32x4Array(&mv)

	w := len(src)
	x := 0
	for ; x+8 <= w; x += 8 {
		v := archsimd.LoadInt16x8Array((*[8]int16)(src[x : x+8]))
		// DotProductPairs 与隔位系数配对:偶/奇两组 dword 各含一半像素积
		e := v.DotProductPairs(cev)
		o := v.DotProductPairs(cov)
		e = e.Add(round).ShiftRight(shift).Add(offs).Max(zeros).Min(maxs)
		o = o.Add(round).ShiftRight(shift).Add(offs).Max(zeros).Min(maxs)
		ordered := e.SaturateToInt16().InterleaveLo(o.SaturateToInt16())
		var tmp [8]int16
		ordered.StoreArray(&tmp)
		for i := 0; i < 8; i++ {
			dst[x+i] = uint8(tmp[i])
		}
	}
	for ; x < w; x++ { // 尾部残段标量
		v := int32(src[x])
		v = ((v*int32(weight) + 1<<(log2Wd-1)) >> log2Wd) + int32(offset)
		if v < 0 {
			v = 0
		} else if v > int32(maxV) {
			v = int32(maxV)
		}
		dst[x] = uint8(v)
	}
}
