//go:build arm64 && !noasm

// 文件说明：ARM64 色度双线性预测快速路径，保持原四邻整数舍入。
package h264enc

// tryChromaInterpolate 对合法4/8宽分数预测调用NEON，边缘不足时回退原Go路径。
func tryChromaInterpolate(src []uint8, stride int, dst []uint8, wh, phase Point) bool {
	w, h := int(wh.X), int(wh.Y)
	dx, dy := int(phase.X), int(phase.Y)
	if (w != 4 && w != 8) || (h != 4 && h != 8) || dx < 0 || dx > 7 || dy < 0 || dy > 7 || dx+dy == 0 || stride < w+1 || stride > (len(src)-w-1)/h || len(dst) < (h-1)*16+w {
		return false
	}
	chromaInterpolateNEON(&src[0], stride, &dst[0], w, h, (8-dx)*(8-dy), dx*(8-dy), (8-dx)*dy, dx*dy)
	return true
}

// chromaInterpolateNEON 使用和为64的非负权重，逐行写入固定行距16的色度预测块。
//
//go:noescape
func chromaInterpolateNEON(src *uint8, stride int, dst *uint8, w, h, a, b, c, d int)
