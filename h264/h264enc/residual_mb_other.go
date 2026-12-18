//go:build (!amd64 && !arm64) || noasm

// 文件说明：非 AVX2 构建维持原逐块正变换。
package h264enc

// tryTransformMacroblock 返回 false，调用方按 4×4 块进行纯 Go 变换。
func tryTransformMacroblock(_, _ []uint8, _ int, _ []quantT) bool { return false }

func tryTransformChroma(_, _ []uint8, _ int, _ []quantT) bool { return false }
