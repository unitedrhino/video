//go:build goexperiment.simd && go1.27 && amd64 && !noasm

// 文件说明：HEVC 8 位加权预测行处理的 AVX-512 Go SIMD 路径。
// 使用 Int32x16 一次处理 16 像素，范围与标量参考逐位一致；运行时检测
// AVX-512 特性，缺失时回退标量，非目标构建由 weightuni_default.go 兜底。
package hevc

import "simd/archsimd"

// weightUniRowSIMD8 处理一行：dst[i]=clip3(((src[i]*weight)+round)>>log2Wd+offset,0,maxV)。
// src 为 int16 中间像素，dst 为 uint8 输出；支持任意长度并保留尾部标量处理。
func weightUniRowSIMD8(src []int16, dst []uint8, weight, log2Wd, offset, maxV int) {
	// 仅 AVX-512 且参数落在安全范围时走向量路径；其余情形回退逐像素实现，
	// 避免移位/饱和在极端参数或旧 CPU 上产生差异。
	if !archsimd.X86.AVX512() || log2Wd < 1 || log2Wd > 31 || maxV < 0 || maxV > 255 {
		weightUniRowScalar8(src, dst, weight, log2Wd, offset, maxV)
		return
	}
	// 包级常量向量在循环外构造，热路径仅保留加载、乘加、移位、钳制与打包。
	wv := archsimd.BroadcastInt32x16(int32(weight))
	rv := archsimd.BroadcastInt32x16(int32(1) << uint(log2Wd-1))
	sv := archsimd.BroadcastUint32x16(uint32(log2Wd))
	ov := archsimd.BroadcastInt32x16(int32(offset))
	zv := archsimd.BroadcastInt32x16(0)
	mv := archsimd.BroadcastInt32x16(int32(maxV))

	n := len(src)
	x := 0
	for ; x+16 <= n; x += 16 {
		v := archsimd.LoadInt16x16Array((*[16]int16)(src[x : x+16])).ExtendToInt32()
		v = v.Mul(wv).Add(rv).ShiftRight(sv).Add(ov).Max(zv).Min(mv)
		// 输出已钳制在 [0,255]，转无符号后饱和收窄一次得到 16 个 uint8。
		v.AsUint32x16().SaturateToUint8().Store(dst[x : x+16])
	}
	if x < n {
		weightUniRowScalar8(src[x:], dst[x:], weight, log2Wd, offset, maxV)
	}
}
