package hevc

// 文件说明：HEVC 整像素单向预测的参考块直拷路径。

// tryCopyIntegerPrediction 将参考块直拷为 (x, y) 处 w×h 的预测。需要插值、
// 加权或边界扩展时返回 false，且不写入任何平面。
func (d *ctuDecoder) tryCopyIntegerPrediction(x, y, w, h int, m *mvInfo) bool {
	if m.pred[0] == m.pred[1] || d.weighted() {
		return false
	}
	bd, bdc := d.pic.BitDepth, d.pic.BitDepthC
	// 超过 12 位时保留原路径，不改变其中 int16 中间值的行为。
	if bd < 8 || bd > 12 || bdc < 8 || bdc > 12 {
		return false
	}
	list := 0
	if m.pred[1] {
		list = 1
	}
	mv := m.mv[list]
	if (mv.x|mv.y)&3 != 0 {
		return false
	}
	refIndex := int(m.refIdx[list])
	if refIndex < 0 || refIndex >= len(d.refPics[list]) {
		return false
	}
	ref := d.refPics[list][refIndex]
	if ref == nil || ref == d.pic || ref.BitDepth != bd || ref.BitDepthC != bdc || ref.deep() != d.pic.deep() {
		return false
	}
	sx, sy := x+int(mv.x>>2), y+int(mv.y>>2)
	if sx < 0 || sy < 0 || sx+w > ref.Width || sy+h > ref.Height {
		return false
	}

	cx, cy, scx, scy, cw, ch := 0, 0, 0, 0, 0, 0
	if d.s.chromaArrayType() != 0 {
		sw, sh := d.s.subWidthC, d.s.subHeightC
		cw, ch = w/sw, h/sh
		if cw > 0 && ch > 0 {
			// 4:2:0 为绝对主流，色度位移与坐标折算直接移位，避免每 PU
			// 多次整数除法；其它子采样组合保留原除法语义。
			if sw == 2 && sh == 2 && x >= 0 && y >= 0 {
				if (mv.x|mv.y)&7 != 0 {
					return false
				}
				cx, cy = x>>1, y>>1
				scx, scy = cx+int(mv.x>>3), cy+int(mv.y>>3)
			} else {
				mvx, mvy := int(mv.x)*2/sw, int(mv.y)*2/sh
				if (mvx|mvy)&7 != 0 {
					return false
				}
				cx, cy = x/sw, y/sh
				scx, scy = cx+(mvx>>3), cy+(mvy>>3)
			}
			if scx < 0 || scy < 0 || scx+cw > ref.WidthC || scy+ch > ref.HeightC {
				return false
			}
		}
	}
	if d.pic.deep() {
		dst, dstStride := d.pic.plane16(0)
		src, srcStride := ref.plane16(0)
		copyIntegerPredictionRows(dst[y*dstStride+x:], src[sy*srcStride+sx:], dstStride, srcStride, w, h)
		if cw > 0 && ch > 0 {
			for plane := 1; plane <= 2; plane++ {
				dst, dstStride = d.pic.plane16(plane)
				src, srcStride = ref.plane16(plane)
				copyIntegerPredictionRows(dst[cy*dstStride+cx:], src[scy*srcStride+scx:], dstStride, srcStride, cw, ch)
			}
		}
		return true
	}
	dst, dstStride := d.pic.plane8(0)
	src, srcStride := ref.plane8(0)
	copyIntegerPredictionRows(dst[y*dstStride+x:], src[sy*srcStride+sx:], dstStride, srcStride, w, h)
	if cw > 0 && ch > 0 {
		for plane := 1; plane <= 2; plane++ {
			dst, dstStride = d.pic.plane8(plane)
			src, srcStride = ref.plane8(plane)
			copyIntegerPredictionRows(dst[cy*dstStride+cx:], src[scy*srcStride+scx:], dstStride, srcStride, cw, ch)
		}
	}
	return true
}
