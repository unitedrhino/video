package hevc

// 文件说明：双参考整点预测直接舍入平均，不分配固定点中间块。

// tryAverageIntegerPrediction 仅在两套参考的所有平面均可整点、非加权、
// 无边界扩展地读取时生成 (x,y) 的 w×h 预测，否则不写目标。
func (d *ctuDecoder) tryAverageIntegerPrediction(x, y, w, h int, m *mvInfo) bool {
	if d.pic.BitDepth != 8 || d.pic.BitDepthC != 8 || d.pic.deep() || d.weighted() || !m.pred[0] || !m.pred[1] {
		return false
	}
	cx, cy, cw, ch := 0, 0, 0, 0
	sw, sh := d.s.subWidthC, d.s.subHeightC
	if d.s.chromaArrayType() != 0 {
		cx, cy, cw, ch = x/sw, y/sh, w/sw, h/sh
	}
	var refs [2]*Picture
	var lx, ly, ux, uy [2]int
	for i := range refs {
		idx := int(m.refIdx[i])
		mv := m.mv[i]
		if (mv.x|mv.y)&3 != 0 || idx < 0 || idx >= len(d.refPics[i]) {
			return false
		}
		ref := d.refPics[i][idx]
		if ref == nil || ref == d.pic || ref.BitDepth != 8 || ref.BitDepthC != 8 || ref.deep() {
			return false
		}
		lx[i], ly[i] = x+int(mv.x>>2), y+int(mv.y>>2)
		if lx[i] < 0 || ly[i] < 0 || lx[i]+w > ref.Width || ly[i]+h > ref.Height {
			return false
		}
		if cw > 0 && ch > 0 {
			fx, fy := int(mv.x)*2/sw, int(mv.y)*2/sh
			if (fx|fy)&7 != 0 {
				return false
			}
			ux[i], uy[i] = cx+(fx>>3), cy+(fy>>3)
			if ux[i] < 0 || uy[i] < 0 || ux[i]+cw > ref.WidthC || uy[i]+ch > ref.HeightC {
				return false
			}
		}
		refs[i] = ref
	}

	dst, ds := d.pic.plane8(0)
	a, as := refs[0].plane8(0)
	b, bs := refs[1].plane8(0)
	averageIntegerPredictionRows(dst[y*ds+x:], a[ly[0]*as+lx[0]:], b[ly[1]*bs+lx[1]:], ds, as, bs, w, h)
	if cw > 0 && ch > 0 {
		for plane := 1; plane <= 2; plane++ {
			dst, ds = d.pic.plane8(plane)
			a, as = refs[0].plane8(plane)
			b, bs = refs[1].plane8(plane)
			averageIntegerPredictionRows(dst[cy*ds+cx:], a[uy[0]*as+ux[0]:], b[uy[1]*bs+ux[1]:], ds, as, bs, cw, ch)
		}
	}
	return true
}

// averageIntegerPredictionRows 对各自独立行距的像素块作舍入平均。
func averageIntegerPredictionRows(dst, a, b []uint8, ds, as, bs, w, h int) {
	if n := w &^ 3; n != 0 && averageIntegerPredictionRowsSIMD(dst, a, b, ds, as, bs, n, h) {
		if n == w {
			return
		}
		dst, a, b = dst[n:], a[n:], b[n:]
		w -= n
	}
	for y := range h {
		d, p, q := y*ds, y*as, y*bs
		dRow, aRow, bRow := dst[d:d+w], a[p:p+w], b[q:q+w]
		for x := range dRow {
			dRow[x] = uint8((uint16(aRow[x]) + uint16(bRow[x]) + 1) >> 1)
		}
	}
}
