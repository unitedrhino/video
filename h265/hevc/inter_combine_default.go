//go:build !goexperiment.simd || !go1.27 || !amd64 || noasm

// 文件说明：weightUniBlock8 的纯 Go 兜底，数值与 SIMD 路径逐像素一致。
package hevc

// weightUniBlock8 标量实现：逐像素 (src·weight+round)>>log2Wd+offset
// 后夹到 [0,255]。
func weightUniBlock8(dst []uint8, dstStride int, src []int16, srcStride,
	w, h, weight, offset, denom int, highPrecision bool,
) {
	shift1 := max(2, 14-8)
	log2Wd := denom + shift1

	o := int32(offset)
	if !highPrecision {
		o <<= 8 - 8
	}

	weightUniBlockScalar8(dst, dstStride, src, srcStride, w, h,
		weight, int(o), log2Wd)
}
