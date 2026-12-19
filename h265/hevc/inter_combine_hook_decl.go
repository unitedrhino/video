//go:build amd64 && !noasm

// 文件说明：weightUniBlock8 汇编挂钩声明（amd64）。inter_combine_hook_amd64.go
// 在运行时确认 AVX-512 后注册内核；未注册时加权单预测维持既有路径。
package hevc

// weightUniBlock8Hook 为空时加权单预测维持既有路径；注册后处理
// 8 位输出的整块加权收尾，参数与 weightUniBlockScalar8 一致。
var weightUniBlock8Hook func(dst []uint8, dstStride int, src []int16, srcStride,
	w, h, weight, log2Wd, offset int,
)
