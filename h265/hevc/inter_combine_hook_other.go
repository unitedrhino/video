//go:build !amd64 || noasm

// 文件说明：非 amd64 或 noasm 构建下 weightUniBlock8 汇编挂钩保持为空，
// 加权单预测走既有标量路径，行为不变。
package hevc

// weightUniBlock8Hook 在非目标构建下保持 nil。
var weightUniBlock8Hook func(dst []uint8, dstStride int, src []int16, srcStride,
	w, h, weight, log2Wd, offset int,
)
