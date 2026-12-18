//go:build arm64 && !noasm

// 文件说明：ARM64 8位整像素参考块逐行复制；16位及非固定宽度保留Go路径。
package hevc

// copyIntegerPredictionRows 按原行距拷贝完整预测块，固定8位宽度用NEON减少逐行memmove开销。
func copyIntegerPredictionRows[P pixel](dst, src []P, dstStride, srcStride, w, h int) {
	if dst8, ok := any(dst).([]uint8); ok {
		if src8, ok := any(src).([]uint8); ok {
			const maxStride = int(^uint(0)>>1) / 64
			if (w == 4 || w == 8 || w == 16 || w == 32 || w == 64) && h > 0 && h <= 64 && dstStride >= w && srcStride >= w && dstStride <= maxStride && srcStride <= maxStride && len(dst8) >= (h-1)*dstStride+w && len(src8) >= (h-1)*srcStride+w {
				copyIntegerRowsNEON(&dst8[0], &src8[0], dstStride, srcStride, w, h)
				return
			}
		}
	}
	for row := range h {
		d, s := row*dstStride, row*srcStride
		copy(dst[d:d+w], src[s:s+w])
	}
}

// copyIntegerRowsNEON 精确复制每行像素，不读写块外字节。
//
//go:noescape
func copyIntegerRowsNEON(dst, src *uint8, ds, ss, w, h int)
