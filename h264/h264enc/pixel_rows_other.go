//go:build !arm64 || noasm

// 文件说明：其他架构和noasm沿用原始逐行及色度预测实现。
package h264enc

import "unsafe"

// copyWh 按 w×h 拷贝参考块到固定行宽 16 的预测缓冲。
// src 指向块首像素(调用方已用基址切片定位)。对应 C copy_wh(行 6521-6533)。
// 常见 4/8 宽、4/8 高组合展开逐行拷贝以消除循环分支；顺序仍自上而下，
// 保持重叠区间拷贝语义。
func copyWh(src []uint8, srcStride int, dst []uint8, w, h int) {
	dp := unsafe.Pointer(unsafe.SliceData(dst))
	sp := unsafe.Pointer(unsafe.SliceData(src))
	switch w {
	case 4:
		switch h {
		case 4:
			*(*[4]byte)(unsafe.Add(dp, 0*16)) = *(*[4]byte)(unsafe.Add(sp, 0*srcStride))
			*(*[4]byte)(unsafe.Add(dp, 1*16)) = *(*[4]byte)(unsafe.Add(sp, 1*srcStride))
			*(*[4]byte)(unsafe.Add(dp, 2*16)) = *(*[4]byte)(unsafe.Add(sp, 2*srcStride))
			*(*[4]byte)(unsafe.Add(dp, 3*16)) = *(*[4]byte)(unsafe.Add(sp, 3*srcStride))
			return
		case 8:
			*(*[4]byte)(unsafe.Add(dp, 0*16)) = *(*[4]byte)(unsafe.Add(sp, 0*srcStride))
			*(*[4]byte)(unsafe.Add(dp, 1*16)) = *(*[4]byte)(unsafe.Add(sp, 1*srcStride))
			*(*[4]byte)(unsafe.Add(dp, 2*16)) = *(*[4]byte)(unsafe.Add(sp, 2*srcStride))
			*(*[4]byte)(unsafe.Add(dp, 3*16)) = *(*[4]byte)(unsafe.Add(sp, 3*srcStride))
			*(*[4]byte)(unsafe.Add(dp, 4*16)) = *(*[4]byte)(unsafe.Add(sp, 4*srcStride))
			*(*[4]byte)(unsafe.Add(dp, 5*16)) = *(*[4]byte)(unsafe.Add(sp, 5*srcStride))
			*(*[4]byte)(unsafe.Add(dp, 6*16)) = *(*[4]byte)(unsafe.Add(sp, 6*srcStride))
			*(*[4]byte)(unsafe.Add(dp, 7*16)) = *(*[4]byte)(unsafe.Add(sp, 7*srcStride))
			return
		}
		for y := 0; y < h; y++ {
			*(*[4]byte)(unsafe.Add(dp, y*16)) = *(*[4]byte)(unsafe.Add(sp, y*srcStride))
		}
	case 8:
		switch h {
		case 4:
			*(*[8]byte)(unsafe.Add(dp, 0*16)) = *(*[8]byte)(unsafe.Add(sp, 0*srcStride))
			*(*[8]byte)(unsafe.Add(dp, 1*16)) = *(*[8]byte)(unsafe.Add(sp, 1*srcStride))
			*(*[8]byte)(unsafe.Add(dp, 2*16)) = *(*[8]byte)(unsafe.Add(sp, 2*srcStride))
			*(*[8]byte)(unsafe.Add(dp, 3*16)) = *(*[8]byte)(unsafe.Add(sp, 3*srcStride))
			return
		case 8:
			*(*[8]byte)(unsafe.Add(dp, 0*16)) = *(*[8]byte)(unsafe.Add(sp, 0*srcStride))
			*(*[8]byte)(unsafe.Add(dp, 1*16)) = *(*[8]byte)(unsafe.Add(sp, 1*srcStride))
			*(*[8]byte)(unsafe.Add(dp, 2*16)) = *(*[8]byte)(unsafe.Add(sp, 2*srcStride))
			*(*[8]byte)(unsafe.Add(dp, 3*16)) = *(*[8]byte)(unsafe.Add(sp, 3*srcStride))
			*(*[8]byte)(unsafe.Add(dp, 4*16)) = *(*[8]byte)(unsafe.Add(sp, 4*srcStride))
			*(*[8]byte)(unsafe.Add(dp, 5*16)) = *(*[8]byte)(unsafe.Add(sp, 5*srcStride))
			*(*[8]byte)(unsafe.Add(dp, 6*16)) = *(*[8]byte)(unsafe.Add(sp, 6*srcStride))
			*(*[8]byte)(unsafe.Add(dp, 7*16)) = *(*[8]byte)(unsafe.Add(sp, 7*srcStride))
			return
		}
		for y := 0; y < h; y++ {
			*(*[8]byte)(unsafe.Add(dp, y*16)) = *(*[8]byte)(unsafe.Add(sp, y*srcStride))
		}
	case 16:
		switch h {
		case 8:
			*(*[16]byte)(unsafe.Add(dp, 0*16)) = *(*[16]byte)(unsafe.Add(sp, 0*srcStride))
			*(*[16]byte)(unsafe.Add(dp, 1*16)) = *(*[16]byte)(unsafe.Add(sp, 1*srcStride))
			*(*[16]byte)(unsafe.Add(dp, 2*16)) = *(*[16]byte)(unsafe.Add(sp, 2*srcStride))
			*(*[16]byte)(unsafe.Add(dp, 3*16)) = *(*[16]byte)(unsafe.Add(sp, 3*srcStride))
			*(*[16]byte)(unsafe.Add(dp, 4*16)) = *(*[16]byte)(unsafe.Add(sp, 4*srcStride))
			*(*[16]byte)(unsafe.Add(dp, 5*16)) = *(*[16]byte)(unsafe.Add(sp, 5*srcStride))
			*(*[16]byte)(unsafe.Add(dp, 6*16)) = *(*[16]byte)(unsafe.Add(sp, 6*srcStride))
			*(*[16]byte)(unsafe.Add(dp, 7*16)) = *(*[16]byte)(unsafe.Add(sp, 7*srcStride))
			return
		case 16:
			for y := 0; y < 16; y++ {
				*(*[16]byte)(unsafe.Add(dp, y*16)) = *(*[16]byte)(unsafe.Add(sp, y*srcStride))
			}
			return
		}
		for y := 0; y < h; y++ {
			*(*[16]byte)(unsafe.Add(dp, y*16)) = *(*[16]byte)(unsafe.Add(sp, y*srcStride))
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
	if tryQpelChromaAVX2(src, srcStride, dst, wh, dxdy) {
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

// copy16x16 在任意行宽间拷贝 16×16 块。对应 C h264e_copy_16x16(行 6755-6773)。

// copy8x8S 在任意行宽间拷贝 8×8 块(带显式源行宽,色度参考回退用)。
// 对应 C h264e_copy_8x8_s(行 7572-7586,原位于 SVC 条件段,裁剪版保留)。

func copy8x8(d []uint8, dStride int, s []uint8) {
	dp := unsafe.Pointer(unsafe.SliceData(d))
	sp := unsafe.Pointer(unsafe.SliceData(s))
	*(*[8]byte)(unsafe.Add(dp, 0*dStride)) = *(*[8]byte)(unsafe.Add(sp, 0*16))
	*(*[8]byte)(unsafe.Add(dp, 1*dStride)) = *(*[8]byte)(unsafe.Add(sp, 1*16))
	*(*[8]byte)(unsafe.Add(dp, 2*dStride)) = *(*[8]byte)(unsafe.Add(sp, 2*16))
	*(*[8]byte)(unsafe.Add(dp, 3*dStride)) = *(*[8]byte)(unsafe.Add(sp, 3*16))
	*(*[8]byte)(unsafe.Add(dp, 4*dStride)) = *(*[8]byte)(unsafe.Add(sp, 4*16))
	*(*[8]byte)(unsafe.Add(dp, 5*dStride)) = *(*[8]byte)(unsafe.Add(sp, 5*16))
	*(*[8]byte)(unsafe.Add(dp, 6*dStride)) = *(*[8]byte)(unsafe.Add(sp, 6*16))
	*(*[8]byte)(unsafe.Add(dp, 7*dStride)) = *(*[8]byte)(unsafe.Add(sp, 7*16))
}

func copy16x16(d []uint8, dStride int, s []uint8, sStride int) {
	dp := unsafe.Pointer(unsafe.SliceData(d))
	sp := unsafe.Pointer(unsafe.SliceData(s))
	*(*[16]byte)(unsafe.Add(dp, 0*dStride)) = *(*[16]byte)(unsafe.Add(sp, 0*sStride))
	*(*[16]byte)(unsafe.Add(dp, 1*dStride)) = *(*[16]byte)(unsafe.Add(sp, 1*sStride))
	*(*[16]byte)(unsafe.Add(dp, 2*dStride)) = *(*[16]byte)(unsafe.Add(sp, 2*sStride))
	*(*[16]byte)(unsafe.Add(dp, 3*dStride)) = *(*[16]byte)(unsafe.Add(sp, 3*sStride))
	*(*[16]byte)(unsafe.Add(dp, 4*dStride)) = *(*[16]byte)(unsafe.Add(sp, 4*sStride))
	*(*[16]byte)(unsafe.Add(dp, 5*dStride)) = *(*[16]byte)(unsafe.Add(sp, 5*sStride))
	*(*[16]byte)(unsafe.Add(dp, 6*dStride)) = *(*[16]byte)(unsafe.Add(sp, 6*sStride))
	*(*[16]byte)(unsafe.Add(dp, 7*dStride)) = *(*[16]byte)(unsafe.Add(sp, 7*sStride))
	*(*[16]byte)(unsafe.Add(dp, 8*dStride)) = *(*[16]byte)(unsafe.Add(sp, 8*sStride))
	*(*[16]byte)(unsafe.Add(dp, 9*dStride)) = *(*[16]byte)(unsafe.Add(sp, 9*sStride))
	*(*[16]byte)(unsafe.Add(dp, 10*dStride)) = *(*[16]byte)(unsafe.Add(sp, 10*sStride))
	*(*[16]byte)(unsafe.Add(dp, 11*dStride)) = *(*[16]byte)(unsafe.Add(sp, 11*sStride))
	*(*[16]byte)(unsafe.Add(dp, 12*dStride)) = *(*[16]byte)(unsafe.Add(sp, 12*sStride))
	*(*[16]byte)(unsafe.Add(dp, 13*dStride)) = *(*[16]byte)(unsafe.Add(sp, 13*sStride))
	*(*[16]byte)(unsafe.Add(dp, 14*dStride)) = *(*[16]byte)(unsafe.Add(sp, 14*sStride))
	*(*[16]byte)(unsafe.Add(dp, 15*dStride)) = *(*[16]byte)(unsafe.Add(sp, 15*sStride))
}

func copy8x8S(d []uint8, dStride int, s []uint8, sStride int) {
	dp := unsafe.Pointer(unsafe.SliceData(d))
	sp := unsafe.Pointer(unsafe.SliceData(s))
	*(*[8]byte)(unsafe.Add(dp, 0*dStride)) = *(*[8]byte)(unsafe.Add(sp, 0*sStride))
	*(*[8]byte)(unsafe.Add(dp, 1*dStride)) = *(*[8]byte)(unsafe.Add(sp, 1*sStride))
	*(*[8]byte)(unsafe.Add(dp, 2*dStride)) = *(*[8]byte)(unsafe.Add(sp, 2*sStride))
	*(*[8]byte)(unsafe.Add(dp, 3*dStride)) = *(*[8]byte)(unsafe.Add(sp, 3*sStride))
	*(*[8]byte)(unsafe.Add(dp, 4*dStride)) = *(*[8]byte)(unsafe.Add(sp, 4*sStride))
	*(*[8]byte)(unsafe.Add(dp, 5*dStride)) = *(*[8]byte)(unsafe.Add(sp, 5*sStride))
	*(*[8]byte)(unsafe.Add(dp, 6*dStride)) = *(*[8]byte)(unsafe.Add(sp, 6*sStride))
	*(*[8]byte)(unsafe.Add(dp, 7*dStride)) = *(*[8]byte)(unsafe.Add(sp, 7*sStride))
}
