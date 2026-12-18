//go:build arm64 && !noasm

// 文件说明：ARM64 预测块复制和色度插值入口。
package h264enc

// copyWh 按 w×h 拷贝参考块到固定行宽 16 的预测缓冲。
// src 指向块首像素(调用方已用基址切片定位)。对应 C copy_wh(行 6521-6533)。
func copyWh(src []uint8, srcStride int, dst []uint8, w, h int) {
	if tryCopyPixelRows(dst, 16, src, srcStride, w, h) {
		return
	}
	switch w {
	case 4:
		for y := 0; y < h; y++ {
			*(*[4]byte)(dst[y*16:]) = *(*[4]byte)(src[y*srcStride:])
		}
	case 8:
		for y := 0; y < h; y++ {
			*(*[8]byte)(dst[y*16:]) = *(*[8]byte)(src[y*srcStride:])
		}
	case 16:
		for y := 0; y < h; y++ {
			*(*[16]byte)(dst[y*16:]) = *(*[16]byte)(src[y*srcStride:])
		}
	default:
		for y := 0; y < h; y++ {
			copy(dst[y*16:y*16+w], src[y*srcStride:y*srcStride+w])
		}
	}
}

// qpelInterpolateChroma 色度 1/8 像素双线性插值:小数 MV 非 (0,0) 时按四邻
// 加权和(权重和 64,右移 6)插值;整数 MV 时整块拷贝。dst 行宽固定 16。
// 对应 C h264e_qpel_interpolate_chroma(行 6678-6705)。
func qpelInterpolateChroma(src []uint8, srcStride int, dst []uint8, wh Point, dxdy Point) {
	if tryChromaInterpolate(src, srcStride, dst, wh, dxdy) {
		return
	}
	// 单轴分数的另两项权重为零，约去公因子后仍保持相同的整数舍入。
	if dxdy.Y == 0 && dxdy.X != 0 {
		dx := int(dxdy.X)
		for y := 0; y < int(wh.Y); y++ {
			row := y * srcStride
			for x := 0; x < int(wh.X); x++ {
				dst[y*16+x] = uint8(((8-dx)*int(src[row+x]) + dx*int(src[row+x+1]) + 4) >> 3)
			}
		}
		return
	}
	if dxdy.X == 0 && dxdy.Y != 0 {
		dy := int(dxdy.Y)
		for y := 0; y < int(wh.Y); y++ {
			row := y * srcStride
			for x := 0; x < int(wh.X); x++ {
				dst[y*16+x] = uint8(((8-dy)*int(src[row+x]) + dy*int(src[row+srcStride+x]) + 4) >> 3)
			}
		}
		return
	}
	// C 以 dxdy.u32 非 0 判定,等价于任一分量非 0
	if dxdy.X != 0 || dxdy.Y != 0 {
		a := (8 - int(dxdy.X)) * (8 - int(dxdy.Y))
		b := int(dxdy.X) * (8 - int(dxdy.Y))
		c := (8 - int(dxdy.X)) * int(dxdy.Y)
		d := int(dxdy.X) * int(dxdy.Y)
		for y := 0; y < int(wh.Y); y++ {
			row := y * srcStride
			for x := 0; x < int(wh.X); x++ {
				dst[y*16+x] = uint8((a*int(src[row+x]) + b*int(src[row+x+1]) +
					c*int(src[row+srcStride+x]) + d*int(src[row+srcStride+x+1]) + 32) >> 6)
			}
		}
	} else {
		copyWh(src, srcStride, dst, int(wh.X), int(wh.Y))
	}
}

// copy8x8 从行宽 16 的缓冲拷贝 8×8 块到 dStride 行宽缓冲。
// 对应 C h264e_copy_8x8(行 6739-6753);C 按 2×int 搬运,纯拷贝语义下字节
// copy 等价。
func copy8x8(d []uint8, dStride int, s []uint8) {
	if tryCopyPixelRows(d, dStride, s, 16, 8, 8) {
		return
	}
	for y := 0; y < 8; y++ {
		copy(d[y*dStride:y*dStride+8], s[y*16:y*16+8])
	}
}

// copy16x16 在任意行宽间拷贝 16×16 块。对应 C h264e_copy_16x16(行 6755-6773)。
func copy16x16(d []uint8, dStride int, s []uint8, sStride int) {
	if tryCopyPixelRows(d, dStride, s, sStride, 16, 16) {
		return
	}
	for y := 0; y < 16; y++ {
		copy(d[y*dStride:y*dStride+16], s[y*sStride:y*sStride+16])
	}
}

// copy8x8S 在任意行宽间拷贝 8×8 块(带显式源行宽,色度参考回退用)。
// 对应 C h264e_copy_8x8_s(行 7572-7586,原位于 SVC 条件段,裁剪版保留)。
func copy8x8S(d []uint8, dStride int, s []uint8, sStride int) {
	if tryCopyPixelRows(d, dStride, s, sStride, 8, 8) {
		return
	}
	for y := 0; y < 8; y++ {
		copy(d[y*dStride:y*dStride+8], s[y*sStride:y*sStride+8])
	}
}
