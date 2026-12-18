//go:build (!amd64 && !arm64) || noasm

// 文件说明：非 SSE2 构建使用调用方的通用 Go 预测。
package hevc

// averageIntegerPredictionRowsSIMD 返回 false，不改写输出。
func averageIntegerPredictionRowsSIMD(_, _, _ []uint8, _, _, _, _, _ int) bool { return false }
