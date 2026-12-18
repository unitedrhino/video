//go:build (!arm64 && !amd64) || noasm

// 文件说明：无专用汇编的架构保留原Go整像素块复制。
package hevc

// copyIntegerPredictionRows 按输入和输出行距拷贝尺寸为 w×h 的同位深块。
func copyIntegerPredictionRows[P pixel](dst, src []P, dstStride, srcStride, w, h int) {
	for row := range h {
		d, s := row*dstStride, row*srcStride
		copy(dst[d:d+w], src[s:s+w])
	}
}
