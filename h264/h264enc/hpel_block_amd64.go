//go:build amd64 && !noasm

// 文件说明：16 像素宽半像素插值的整块 AVX2 快速路径与边界检查。
package h264enc

// hpelHorBlock 在整块 16 列窗口全部位于输入缓冲内时走整块水平滤波内核。
func hpelHorBlock(buf []uint8, off, stride int, dst []uint8, h int) bool {
	if !avxSadPath || h <= 0 || len(dst) < h*16 || off < 2 {
		return false
	}
	last := int64(off) + int64(h-1)*int64(stride)
	if last < 0 || last+19 > int64(len(buf)) {
		return false
	}
	hpelHorBlock16Asm(&buf[off-2], stride, &dst[0], h)
	return true
}

// hpelVerBlock 在整块 16 列窗口全部位于输入缓冲内时走整块垂直滤波内核。
func hpelVerBlock(buf []uint8, off, stride int, dst []uint8, h int) bool {
	if !avxSadPath || h <= 0 || len(dst) < h*16 {
		return false
	}
	w0 := off - 2*stride
	w1 := off + (h+3)*stride + 16
	if w0 < 0 || w1 > len(buf) || w1 < 0 {
		return false
	}
	hpelVerBlock16Asm(&buf[w0], stride, &dst[0], h)
	return true
}

// hpelDiagBlock 在整块 16 列对角窗口全部位于输入缓冲内时走整块对角内核。
func hpelDiagBlock(buf []uint8, off, stride int, dst []uint8, h int) bool {
	if !avxSadPath || h <= 0 || h > 16 || len(dst) < h*16 || stride < 0 {
		return false
	}
	start := off - 2*stride
	last := int64(off) + int64(h+2)*int64(stride)
	if start < 2 || last < 0 || last+19 > int64(len(buf)) {
		return false
	}
	var scratch [21 * 16]int16
	hpelDiagBlock16Asm(&buf[start-2], stride, &scratch[0], &dst[0], h)
	return true
}

//go:noescape
func hpelHorBlock16Asm(src *uint8, stride int, dst *uint8, h int)

//go:noescape
func hpelVerBlock16Asm(src *uint8, stride int, dst *uint8, h int)

//go:noescape
func hpelDiagBlock16Asm(src *uint8, stride int, scratch *int16, dst *uint8, h int)
