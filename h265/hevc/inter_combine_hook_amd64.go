//go:build amd64 && !noasm

// 文件说明：weightUniBlock8 的 AVX-512 汇编内核声明与挂钩注册。
// 内核要求运行时检测到 AVX-512（hasAVX512，ICL 基线集），缺失或参数
// 不安全时保持既有纯 Go/Go SIMD 路径，数值逐像素一致。
package hevc

func init() {
	// 仅在运行时确认 AVX-512 可用时注册汇编内核，避免旧机器误入。
	if hasAVX512 {
		weightUniBlock8Hook = func(dst []uint8, dstStride int, src []int16, srcStride,
			w, h, weight, log2Wd, offset int,
		) {
			weightUniBlock8AVX512(&dst[0], dstStride, &src[0], srcStride,
				w, h, weight, log2Wd, offset)
		}
	}
}

// weightUniBlock8AVX512 处理整块 8 位加权单预测：dst 行距 dstStride，
// src 行距 srcStride；语义与 weightUniBlockScalar8 逐位一致。
//
//go:noescape
func weightUniBlock8AVX512(dst *uint8, dstStride int, src *int16, srcStride,
	w, h, weight, log2Wd, offset int,
)
