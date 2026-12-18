//go:build !goexperiment.simd || !go1.27 || !amd64 || noasm

// 文件说明：weighted prediction 行处理的纯 Go 兜底(weightuni_simd.go
// 的非 simd 构建对应实现),数值完全一致。
package hevc

// weightUniRowSIMD8 纯 Go 兜底:逐像素 (src·weight+round)>>shift+offset
// 后饱和到 [0, maxV],与 simd 路径数值一致。
func weightUniRowSIMD8(src []int16, dst []uint8, weight, log2Wd, offset, maxV int) {
	weightUniRowScalar8(src, dst, weight, log2Wd, offset, maxV)
}
