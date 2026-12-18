package h264enc

// 文件说明：支持输入和参考各自行距的 skip 四象限 SAD。

// skipLumaSAD 比较两块 16×16 像素，按左上、右上、左下、右下写出四象限 SAD。
func skipLumaSAD(a []uint8, aStride int, b []uint8, bStride int, sad *[4]int) int {
	if trySkipLumaSAD(a, aStride, b, bStride, sad) {
		return sad[0] + sad[1] + sad[2] + sad[3]
	}
	sad[0] = sadBlock(a, aStride, b, bStride, 8, 8)
	sad[1] = sadBlock(a[8:], aStride, b[8:], bStride, 8, 8)
	a, b = a[8*aStride:], b[8*bStride:]
	sad[2] = sadBlock(a, aStride, b, bStride, 8, 8)
	sad[3] = sadBlock(a[8:], aStride, b[8:], bStride, 8, 8)
	return sad[0] + sad[1] + sad[2] + sad[3]
}
