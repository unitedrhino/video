//go:build (!amd64 && !arm64) || noasm

package h264enc

// tryZeroQuantBlocks 在通用构建中保留原有逐块判定。
func tryZeroQuantBlocks(_ []quantT, _ int, _ []uint16, _ int) (int, bool) {
	return 0, false
}
