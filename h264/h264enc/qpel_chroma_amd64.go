//go:build amd64 && !noasm

// 文件说明：amd64 AVX2 色度分数像素插值，保持原四邻域整数权重与舍入。
package h264enc

import "golang.org/x/sys/cpu"

// tryQpelChromaAVX2 对固定4/8像素宽色度块执行双线性插值，成功时返回true。
func tryQpelChromaAVX2(src []uint8, srcStride int, dst []uint8, wh Point, dxdy Point) bool {
	if !cpu.X86.HasAVX2 {
		return false
	}
	w, h := int(wh.X), int(wh.Y)
	if (w != 4 && w != 8) || h < 1 || h > 8 || srcStride < w || len(dst) < (h-1)*16+w {
		return false
	}
	sy := srcStride
	need := h*srcStride + w + 1
	if need > len(src) {
		return false
	}
	a := (8 - int(dxdy.X)) * (8 - int(dxdy.Y))
	b := int(dxdy.X) * (8 - int(dxdy.Y))
	c := (8 - int(dxdy.X)) * int(dxdy.Y)
	d := int(dxdy.X) * int(dxdy.Y)
	qpelChromaAVX2(&src[0], &src[sy], &dst[0], srcStride, w, h, a, b, c, d)
	return true
}

// qpelChromaAVX2 按权重a/b/c/d混合srcX/srcY的相邻两行，dst行宽固定16。
//
//go:noescape
func qpelChromaAVX2(srcX, srcY, dst *uint8, srcStride, w, h, a, b, c, d int)
