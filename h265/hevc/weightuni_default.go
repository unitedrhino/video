//go:build !goexperiment.simd || !go1.27 || !amd64 || noasm

// 文件说明：weighted prediction 行处理的纯 Go 兜底(weightuni_simd.go
// 的非 simd 构建对应实现),数值完全一致。
package hevc

// weightUniRowSIMD8 纯 Go 兜底:逐像素 (src·weight+round)>>shift+offset
// 后饱和到 [0, maxV],与 simd 路径数值一致。
func weightUniRowSIMD8(src []int16, dst []uint8, weight, log2Wd, offset, maxV int) {
	round := int32(1) << uint(log2Wd-1)
	w32, off, mv := int32(weight), int32(offset), int32(maxV)
	for x := range src {
		v := ((int32(src[x])*w32 + round) >> uint(log2Wd)) + off
		if v < 0 {
			v = 0
		} else if v > mv {
			v = mv
		}
		dst[x] = uint8(v)
	}
}
