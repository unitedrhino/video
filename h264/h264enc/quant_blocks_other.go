//go:build (!amd64 && !arm64) || noasm

package h264enc

// tryQuantizeBlocks 保留不依赖指令集的 Go 量化路径。
func tryQuantizeBlocks(_ []quantT, _ int, _ []uint16, _ int) (int, bool) {
	return 0, false
}
