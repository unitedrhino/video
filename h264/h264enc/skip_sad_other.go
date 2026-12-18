//go:build (!amd64 && !arm64) || noasm

// 文件说明：无 SSE2 时由调用方使用通用 Go 实现。
package h264enc

// trySkipLumaSAD 返回 false 以选择通用路径。
func trySkipLumaSAD(_ []uint8, _ int, _ []uint8, _ int, _ *[4]int) bool { return false }

// skipLumaSADDirect 语义同 skipLumaSAD:计算四象限 SAD 并返回总和。
// 非 amd64 汇编构建没有专用内核,退回通用包装(含 trySkipLumaSAD 兜底)。
func skipLumaSADDirect(a []uint8, aStride int, b []uint8, bStride int, sad *[4]int) int {
	return skipLumaSAD(a, aStride, b, bStride, sad)
}
