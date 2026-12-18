//go:build !amd64 || noasm

// 文件说明：无amd64 AVX2内核时保留标量色度插值。
package h264enc

// tryQpelChromaAVX2 在非支持架构固定返回false。
func tryQpelChromaAVX2(src []uint8, srcStride int, dst []uint8, wh Point, dxdy Point) bool {
	return false
}
