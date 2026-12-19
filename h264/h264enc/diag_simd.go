//go:build goexperiment.simd && go1.27 && amd64 && !noasm

// 文件说明：对角半像素 8 像素段的 SIMD 路径(实验)。工具链 go1.27+
// 且 GOEXPERIMENT=simd 时参与编译;系数向量包级构建一次,clip 在向量
// 域完成,消除每段常数重建与逐像素分支。与 diag.go 纯 Go 路径数值
// 一致(HpelDiagMatchesGo 双构建覆盖)。
package h264enc

import "simd/archsimd"

// useAVX512 控制运行时是否派发 AVX-512 路径：512 位指令在 Cascade Lake
// 等服务器 CPU 上会触发持续降频，整段转码用 AVX2/标量反而更快；保留
// archsimd 分支供测试显式打开。
var useAVX512 = false

// 系数向量只在运行环境支持这些指令时初始化，避免旧 CPU 在导入包时崩溃。
var (
	diagC15   archsimd.Int16x8
	diagC2020 archsimd.Int16x8
	diagCm51  archsimd.Int16x8
	diagShift archsimd.Uint32x4
	diagRound archsimd.Int32x4
	diagZero  archsimd.Int16x8
	diagC255  archsimd.Int16x8
)

// init 在支持 AVX-512 的 CPU 上准备对角半像素滤波的常量向量。
func init() {
	if !useAVX512 || !archsimd.X86.AVX512() {
		return
	}
	diagC15 = archsimd.LoadInt16x8Array(&[8]int16{1, -5, 1, -5, 1, -5, 1, -5})
	diagC2020 = archsimd.LoadInt16x8Array(&[8]int16{20, 20, 20, 20, 20, 20, 20, 20})
	diagCm51 = archsimd.LoadInt16x8Array(&[8]int16{-5, 1, -5, 1, -5, 1, -5, 1})
	diagShift = archsimd.LoadUint32x4Array(&[4]uint32{10, 10, 10, 10})
	diagRound = archsimd.LoadInt32x4Array(&[4]int32{512, 512, 512, 512})
	diagZero = archsimd.LoadInt16x8Array(&[8]int16{})
	diagC255 = archsimd.LoadInt16x8Array(&[8]int16{255, 255, 255, 255, 255, 255, 255, 255})
}

// diagRow8 对角半像素 8 像素段:s0..s5 为中间面 6 行各 8 像素的切片,
// 输出 8 像素饱和字节到 dst。
func diagRow8(s0, s1, s2, s3, s4, s5 []int16, dst []uint8) {
	// 数值路径包含 AVX-512 指令，不满足特性时使用相同数值的标量实现。
	if !useAVX512 || !archsimd.X86.AVX512() {
		diagRow8Scalar(s0, s1, s2, s3, s4, s5, dst)
		return
	}
	r0 := archsimd.LoadInt16x8Array((*[8]int16)(s0[0:8]))
	r1 := archsimd.LoadInt16x8Array((*[8]int16)(s1[0:8]))
	r2 := archsimd.LoadInt16x8Array((*[8]int16)(s2[0:8]))
	r3 := archsimd.LoadInt16x8Array((*[8]int16)(s3[0:8]))
	r4 := archsimd.LoadInt16x8Array((*[8]int16)(s4[0:8]))
	r5 := archsimd.LoadInt16x8Array((*[8]int16)(s5[0:8]))

	lo := r0.InterleaveLo(r1).DotProductPairs(diagC15).
		Add(r2.InterleaveLo(r3).DotProductPairs(diagC2020)).
		Add(r4.InterleaveLo(r5).DotProductPairs(diagCm51))
	hi := r0.InterleaveHi(r1).DotProductPairs(diagC15).
		Add(r2.InterleaveHi(r3).DotProductPairs(diagC2020)).
		Add(r4.InterleaveHi(r5).DotProductPairs(diagCm51))

	lo32 := lo.Add(diagRound).ShiftRight(diagShift) // Int32x4
	hi32 := hi.Add(diagRound).ShiftRight(diagShift)
	packed := lo32.SaturateToInt16Concat(hi32) // Int16x8 = {sat(lo), sat(hi)}
	// 向量域 byteclip [0,255]
	clipped := packed.Max(diagZero).Min(diagC255)
	var out [8]int16
	clipped.StoreArray(&out)
	dst[0] = uint8(out[0])
	dst[1] = uint8(out[1])
	dst[2] = uint8(out[2])
	dst[3] = uint8(out[3])
	dst[4] = uint8(out[4])
	dst[5] = uint8(out[5])
	dst[6] = uint8(out[6])
	dst[7] = uint8(out[7])
}
