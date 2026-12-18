//go:build amd64 && !noasm

// 文件说明：宽 4 combine 收尾内核入口。内核只用 SSE2（x86-64 基线指令集，
// 无需运行时 CPU 探测）；noasm 或非 amd64 构建由 mc_predw4_other.go 置空回退标量。
package hevc

func init() {
	predUni4Hook = func(dst []uint8, dstStride int, src []int16, srcStride, h, shift int) {
		predUni4SSE2(&dst[0], dstStride, &src[0], srcStride, h, shift)
	}

	predBi4Hook = func(dst []uint8, dstStride int, a, b []int16, srcStride, h, shift int) {
		predBi4SSE2(&dst[0], dstStride, &a[0], &b[0], srcStride, h, shift)
	}
}

// predUni4SSE2 对宽 4 的行执行 (src+off)>>shift 的无符号饱和收尾，逐行独立行距。
//
//go:noescape
func predUni4SSE2(dst *uint8, dstStride int, src *int16, srcStride, h, shift int)

// predBi4SSE2 对宽 4 的行执行 (a+b+off)>>shift 的无符号饱和收尾，逐行独立行距。
//
//go:noescape
func predBi4SSE2(dst *uint8, dstStride int, a, b *int16, srcStride, h, shift int)
