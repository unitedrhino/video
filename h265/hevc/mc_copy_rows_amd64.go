//go:build amd64 && !noasm

// 文件说明：amd64 8位整像素参考块逐行复制；16位及非固定宽度保留Go路径。
package hevc

// copyIntegerPredictionRows 按原行距拷贝完整预测块，固定8位宽度用SSE2/AVX2减少逐行memmove开销。
func copyIntegerPredictionRows[P pixel](dst, src []P, dstStride, srcStride, w, h int) {
	if dst8, ok := any(dst).([]uint8); ok {
		if src8, ok := any(src).([]uint8); ok {
			if w >= 4 && w <= 64 && w&3 == 0 && h > 0 && h <= 64 && dstStride >= w && srcStride >= w &&
				len(dst8) >= (h-1)*dstStride+w && len(src8) >= (h-1)*srcStride+w {
				if w >= 32 && hasAVX2 {
					copyIntegerRowsAVX2(&dst8[0], &src8[0], dstStride, srcStride, w, h)
				} else {
					copyIntegerRowsSSE2(&dst8[0], &src8[0], dstStride, srcStride, w, h)
				}
				return
			}
		}
	}
	for row := range h {
		d, s := row*dstStride, row*srcStride
		copy(dst[d:d+w], src[s:s+w])
	}
}

// copyIntegerRowsSSE2 精确复制每行像素，不读写块外字节。
//
//go:noescape
func copyIntegerRowsSSE2(dst, src *uint8, ds, ss, w, h int)

// copyIntegerRowsAVX2 对宽32/64块使用AVX2，尾部使用SSE2宽度。
//
//go:noescape
func copyIntegerRowsAVX2(dst, src *uint8, ds, ss, w, h int)
