//go:build amd64 && !noasm

// 文件说明：SSE2 整点双向预测及 AVX2 整点双向预测内核入口。
package hevc

// averageIntegerPredictionRowsSIMD 校验三块行距及覆盖长度，成功时写入 w×h 个像素。
func averageIntegerPredictionRowsSIMD(dst, a, b []uint8, ds, as, bs, w, h int) bool {
	if w < 4 || w > 64 || w&3 != 0 || h < 1 || h > 64 || ds < w || as < w || bs < w ||
		ds > 1<<32 || as > 1<<32 || bs > 1<<32 ||
		len(dst) < (h-1)*ds+w || len(a) < (h-1)*as+w || len(b) < (h-1)*bs+w {
		return false
	}
	if hasAVX2 && w == 32 {
		averageIntegerPredictionRows32AVX2(&dst[0], &a[0], &b[0], ds, as, bs, h)
	} else if hasAVX2 && w == 64 {
		averageIntegerPredictionRows64AVX2(&dst[0], &a[0], &b[0], ds, as, bs, h)
	} else {
		averageIntegerPredictionRowsSSE2(&dst[0], &a[0], &b[0], ds, as, bs, w, h)
	}
	return true
}

// averageIntegerPredictionRowsSSE2 沿输入各自行距平均像素，w 为 4 的正倍数。
//
//go:noescape
func averageIntegerPredictionRowsSSE2(dst, a, b *uint8, ds, as, bs, w, h int)

// averageIntegerPredictionRows32AVX2 对宽32像素、独立行距的两块作带舍入平均。
//
//go:noescape
func averageIntegerPredictionRows32AVX2(dst, a, b *uint8, ds, as, bs, h int)

// averageIntegerPredictionRows64AVX2 对宽64像素、独立行距的两块作带舍入平均。
//
//go:noescape
func averageIntegerPredictionRows64AVX2(dst, a, b *uint8, ds, as, bs, h int)
