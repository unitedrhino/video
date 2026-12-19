//go:build amd64 && !noasm

// 文件说明：H.264 重建时 4x4 残差叠加的 SSE2 汇编声明。
package h264enc

// transformAdd4x4 将 dq 中的 4x4 逆变换残差按行叠加到 pred 的 4 字节行上，
// 结果按无符号饱和裁剪到 [0,255] 后写入 dst（行距 dstStride，pred 行距恒 16）。
func transformAdd4x4(dst *uint8, dstStride uintptr, pred *uint8, dq *[16]int16)
