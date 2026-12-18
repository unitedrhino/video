//go:build arm64 && !noasm

// 文件说明：ARM64 固定宽度预测块拷贝，保留各行独立行距。
package h264enc

// tryCopyPixelRows 在输入输出覆盖全部有效像素时拷贝4/8/16宽预测块。
func tryCopyPixelRows(dst []uint8, ds int, src []uint8, ss, w, h int) bool {
	const maxStride = int(^uint(0)>>1) / 16
	if (w != 4 && w != 8 && w != 16) || h < 2 || h > 16 || ds < w || ss < w || ds > maxStride || ss > maxStride || len(dst) < (h-1)*ds+w || len(src) < (h-1)*ss+w {
		return false
	}
	copyPixelRowsNEON(&dst[0], ds, &src[0], ss, w, h)
	return true
}

// copyPixelRowsNEON 逐行读写精确宽度，不触碰块外像素。
//
//go:noescape
func copyPixelRowsNEON(dst *uint8, ds int, src *uint8, ss, w, h int)
