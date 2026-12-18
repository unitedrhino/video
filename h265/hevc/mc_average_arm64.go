//go:build arm64 && !noasm

// 文件说明：NEON 整点双向预测平均，保留非定宽通用 Go 回退。
package hevc

// averageIntegerPredictionRowsSIMD 在输入覆盖完整且宽度为8的倍数时执行带舍入平均。
func averageIntegerPredictionRowsSIMD(dst, a, b []uint8, ds, as, bs, w, h int) bool {
	if w < 8 || w > 64 || w&7 != 0 || h < 1 || h > 64 || ds < w || as < w || bs < w ||
		ds > 1<<32 || as > 1<<32 || bs > 1<<32 ||
		len(dst) < (h-1)*ds+w || len(a) < (h-1)*as+w || len(b) < (h-1)*bs+w {
		return false
	}
	averageIntegerPredictionRowsNEON(&dst[0], &a[0], &b[0], ds, as, bs, w, h)
	return true
}

// averageIntegerPredictionRowsNEON 按各自行距平均w×h像素，仅写有效宽度。
//
//go:noescape
func averageIntegerPredictionRowsNEON(dst, a, b *uint8, ds, as, bs, w, h int)
