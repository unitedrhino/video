//go:build (!amd64 && !arm64) || noasm

// 文件说明：无 SSE2 时由调用方使用通用 Go 实现。
package h264enc

// trySkipLumaSAD 返回 false 以选择通用路径。
func trySkipLumaSAD(_ []uint8, _ int, _ []uint8, _ int, _ *[4]int) bool { return false }
