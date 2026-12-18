package hevc

// 文件说明：宽 4 预测块收尾（combine）的 SIMD 挂钩声明与分发。
// 4:2:0 色度与 4 宽亮度 PU 的收尾在宽 8 路径之外会落到逐像素 Go 循环，
// 这里为宽恰为 4 的 8 位块提供向量化入口；内核不可用时保持原标量路径，
// 数值与 predUniGo/predBiGo 逐位一致（含加法饱和后的移位裁剪语义）。

var (
	// predUni4Hook 在 dst 为 8 位、宽恰为 4 时执行无加权单预测收尾，
	// 覆盖整块 h×4；src 行距为 4，dst 行距任意不小于 4。
	predUni4Hook func(dst []uint8, dstStride int, src []int16, srcStride, h, shift int)

	// predBi4Hook 在 dst 为 8 位、宽恰为 4 时执行无加权双预测收尾，
	// 覆盖整块 h×4；a/b 行距为 4，dst 行距任意不小于 4。
	predBi4Hook func(dst []uint8, dstStride int, a, b []int16, srcStride, h, shift int)
)
