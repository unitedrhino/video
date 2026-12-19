// 文件说明：按 HEVC 规范执行亮度和色度去块滤波，并将行任务异常交回同步调用方。
package hevc

import "unsafe"

// Table 8-12.
var betaTable = [52]uint8{
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 20, 22, 24,
	26, 28, 30, 32, 34, 36, 38, 40, 42, 44, 46, 48, 50, 52, 54, 56,
	58, 60, 62, 64,
}

var tcTable = [54]uint8{
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 1, 1, 1, 1, 1, 1, 1, 1, 1, 2, 2, 2, 2, 3,
	3, 3, 3, 4, 4, 4, 5, 5, 6, 6, 7, 8, 9, 10, 11, 13,
	14, 16, 18, 20, 22, 24,
}

// blockInfo is what boundary strength derivation reads back after decoding.
type blockInfo struct {
	intra bool
	cbf   bool
	tuV   bool
	tuH   bool
	puV   bool
	puH   bool
}

func (d *ctuDecoder) blkIndex(x, y int) int {
	return (y>>2)*d.mvWidth + x>>2
}

// blocksIn is how many blocks of a region fall inside the picture, so the
// loops that walk one need no bound on each block.
func (d *ctuDecoder) blocksIn(x, y, w, h, log2 int) (int, int) {
	last := 1<<log2 - 1

	nw := min(x+w, int(d.s.picWidthInLumaSamples)) - x
	nh := min(y+h, int(d.s.picHeightInLumaSamples)) - y

	return max(nw+last, 0) >> log2, max(nh+last, 0) >> log2
}

func (d *ctuDecoder) markTU(x, y, w, h int, cbf bool) {
	nw, nh := d.blocksIn(x, y, w, h, 2)

	for j := range nh {
		row := d.blk[(y>>2+j)*d.mvWidth+x>>2:][:nw]

		if cbf {
			for i := range row {
				row[i].cbf = true
			}
		}

		// The edges of 8.7.2 are the first column and the first row of the
		// block, so only those carry a flag.
		if j == 0 {
			for i := range row {
				row[i].tuH = true
			}
		}

		row[0].tuV = true
	}
}

func (d *ctuDecoder) markPU(x, y, w, h int, intra bool) {
	nw, nh := d.blocksIn(x, y, w, h, 2)

	for j := range nh {
		row := d.blk[(y>>2+j)*d.mvWidth+x>>2:][:nw]

		// 新帧所有网格的 intra 默认 false，PU 按不相交的 CU 分割写入；
		// inter 只需设置本 PU 的边界，避免逐格重复清零。
		if intra {
			for i := range row {
				row[i].intra = true
			}
		}

		if j == 0 {
			for i := range row {
				row[i].puH = true
			}
		}

		row[0].puV = true
	}
}

// boundaryStrength is 8.7.2.4.
func (d *ctuDecoder) boundaryStrength(xP, yP, xQ, yQ int, vertical bool) int {
	qi := d.blkIndex(xQ, yQ)
	q := &d.blk[qi]

	tu := q.tuV
	pu := q.puV

	if !vertical {
		tu, pu = q.tuH, q.puH
	}

	// 8.7.2 filters transform and prediction block edges only, not every
	// edge on the eight-sample grid, and most of them are neither.
	if !tu && !pu {
		return 0
	}

	pi := d.blkIndex(xP, yP)
	p := &d.blk[pi]

	if p.intra || q.intra {
		return 2
	}

	if tu && (p.cbf || q.cbf) {
		return 1
	}

	pOwner, qOwner := d.mvOwner[pi], d.mvOwner[qi]
	if pOwner == 0 || qOwner == 0 {
		return 1
	}
	// 同一 PU 的引用 POC 和运动向量均相同；前面的 intra/CBF 判断仍必须执行。
	if pOwner == qOwner {
		return 0
	}
	pm, qm := &d.mvRecords[pOwner-1], &d.mvRecords[qOwner-1]
	if differentMotion(&pm.info, &qm.info, pm.refPoc, qm.refPoc) {
		return 1
	}

	return 0
}

func mvFar(a, b mv) bool {
	return absI32(int32(a.x)-int32(b.x)) >= 4 || absI32(int32(a.y)-int32(b.y)) >= 4
}

// differentMotion is the motion part of 8.7.2.4, comparing the pictures each
// block recorded when it was decoded.
func differentMotion(p, q *mvInfo, pPoc, qPoc [2]int32) bool {
	// 单向预测直接比较有效参考列表，避免每条边界先压缩运动信息到临时数组。
	if p.pred[0] && p.pred[1] {
		if !q.pred[0] || !q.pred[1] {
			return true
		}
		if pPoc[0] == qPoc[0] && pPoc[1] == qPoc[1] {
			if pPoc[0] == pPoc[1] {
				return (mvFar(p.mv[0], q.mv[0]) || mvFar(p.mv[1], q.mv[1])) &&
					(mvFar(p.mv[0], q.mv[1]) || mvFar(p.mv[1], q.mv[0]))
			}
			return mvFar(p.mv[0], q.mv[0]) || mvFar(p.mv[1], q.mv[1])
		}
		if pPoc[0] == qPoc[1] && pPoc[1] == qPoc[0] {
			return mvFar(p.mv[0], q.mv[1]) || mvFar(p.mv[1], q.mv[0])
		}
		return true
	}
	if p.pred[0] {
		if q.pred[0] {
			return q.pred[1] || pPoc[0] != qPoc[0] || mvFar(p.mv[0], q.mv[0])
		}
		return !q.pred[1] || pPoc[0] != qPoc[1] || mvFar(p.mv[0], q.mv[1])
	}
	if !p.pred[1] {
		return q.pred[0] || q.pred[1]
	}
	if q.pred[0] {
		return q.pred[1] || pPoc[1] != qPoc[0] || mvFar(p.mv[1], q.mv[0])
	}
	return !q.pred[1] || pPoc[1] != qPoc[1] || mvFar(p.mv[1], q.mv[1])
}

// sliceAt is the slice header governing a coding tree block. The filtering
// parameters of 7.4.7.1 are per slice.
func (d *ctuDecoder) sliceAt(x, y int) *sliceHeader {
	if len(d.slices) == 1 {
		return d.slices[0]
	}
	rs := (y>>d.s.ctbLog2SizeY)*int(d.s.picWidthInCtbs) + x>>d.s.ctbLog2SizeY
	if rs < 0 || rs >= len(d.ctbSlice) || int(d.ctbSlice[rs]) >= len(d.slices) {
		return d.sh
	}

	return d.slices[d.ctbSlice[rs]]
}

// deblockCtx 保存单方向整幅图固定的去块参数，避免每条边界重复取平面、
// 求步长与掩码等逐边开销；deblock 每个方向构建一次。
type deblockCtx struct {
	luma8    []uint8
	luma16   []uint16
	stride   int
	step     int
	line     int
	deep     bool
	bitDepth int
	chromaOn bool
	// chromaMaskX/Y 为 8*subWidthC-1 与 8*subHeightC-1，模运算等价按位与。
	chromaMaskX, chromaMaskY int
	picW, picH               int
	ctb                      int
	mvWidth                  int
	minTbLog2                int
	minTbWidth               int
}

// deblock 依规范 8.7.2 先滤垂直边再滤水平边，独立行带可并行，失败时停止后续方向并返回错误。
func (d *ctuDecoder) deblock() error {
	w, h := int(d.s.picWidthInLumaSamples), int(d.s.picHeightInLumaSamples)

	deep := d.pic.deep()
	var luma8 []uint8
	var luma16 []uint16
	var stride int
	if deep {
		luma16, stride = d.pic.plane16(0)
	} else {
		luma8, stride = d.pic.plane8(0)
	}

	c := &deblockCtx{
		luma8: luma8, luma16: luma16, stride: stride, deep: deep,
		bitDepth:    d.pic.BitDepth,
		chromaOn:    d.s.chromaArrayType() != 0,
		chromaMaskX: 8*int(d.s.subWidthC) - 1,
		chromaMaskY: 8*int(d.s.subHeightC) - 1,
		picW:        w, picH: h,
		ctb:        1<<d.s.ctbLog2SizeY - 1,
		mvWidth:    d.mvWidth,
		minTbLog2:  d.minTbLog2,
		minTbWidth: d.minTbWidth,
	}

	for _, vertical := range []bool{true, false} {
		c.step, c.line = 1, c.stride
		if !vertical {
			c.step, c.line = c.stride, 1
		}
		if err := d.overRows((h+7)/8, func(r0, r1 int) {
			// 每个并行行带独占缓冲，避免转置内核导致每条边界分配。
			var scratch *[64]uint8
			if vertical && deblockStrongAsm != nil && deblockNormalAsm != nil && deblockTurnIn != nil {
				scratch = new([64]uint8)
			}
			hPic := int(d.s.picHeightInLumaSamples)
			for r := r0; r < r1; r++ {
				y := r * 8

				if !vertical && y == 0 {
					continue
				}

				for x := 0; x < w; x += 8 {
					if vertical && x == 0 {
						continue
					}

					// 两组 4x4 子块都不在 TU/PU 边界时边界强度恒为 0，
					// 在行循环内先行剪枝避免进入 deblockEdge 的调用与投影准备。
					qi := (y>>2)*d.mvWidth + x>>2
					if vertical {
						if !d.blk[qi].tuV && !d.blk[qi].puV {
							if y+4 >= hPic || (!d.blk[qi+d.mvWidth].tuV && !d.blk[qi+d.mvWidth].puV) {
								continue
							}
						}
					} else if !d.blk[qi].tuH && !d.blk[qi].puH {
						if x+4 >= w || (!d.blk[qi+1].tuH && !d.blk[qi+1].puH) {
							continue
						}
					}

					d.deblockEdgeCtx(c, x, y, vertical, scratch)
				}
			}
		}); err != nil {
			return err
		}
	}
	return nil
}

// deblockEdgeCtx 沿用原 deblockEdge 逻辑，参数由调用方按方向预取的 ctx 提供，
// 消除每条边重复的平面查找、步长与掩码计算。
func (d *ctuDecoder) deblockEdgeCtx(c *deblockCtx, x, y int, vertical bool, scratch *[64]uint8) {

	// The two sides share a coding tree block unless the edge sits on one of
	// its boundaries, and 8.7.2 only asks about tiles and slices when they do.
	across := x&c.ctb == 0
	if !vertical {
		across = y&c.ctb == 0
	}

	sl := d.sliceAt(x, y)
	if sl.deblockingDisabled {
		return
	}

	base := y*c.stride + x
	line, step := c.line, c.step
	picW, picH := c.picW, c.picH
	bitDepth := c.bitDepth
	chromaOn := c.chromaOn
	chromaMaskX, chromaMaskY := c.chromaMaskX, c.chromaMaskY

	var (
		plan     [2]lumaPlan
		noP, noQ [2]bool
		onC      [2]bool
		qpC      [2]int32
	)
	lumaAny, chromaAny := false, false

	for k := 0; k < 8; k += 4 {
		var px, py, qx, qy int

		if vertical {
			px, py = x-1, y+k
			qx, qy = x, y+k
		} else {
			px, py = x+k, y-1
			qx, qy = x+k, y
		}

		if qy >= picH || qx >= picW {
			continue
		}

		if across && !d.filterEdge(px, py, qx, qy) {
			continue
		}

		qi := (qy>>2)*c.mvWidth + qx>>2
		q := &d.blk[qi]
		tu, pu := q.tuV, q.puV
		if !vertical {
			tu, pu = q.tuH, q.puH
		}
		bs := 0
		if tu || pu {
			pi := (py>>2)*c.mvWidth + px>>2
			p := &d.blk[pi]
			switch {
			case p.intra || q.intra:
				bs = 2
			case tu && (p.cbf || q.cbf):
				bs = 1
			default:
				pOwner, qOwner := d.mvOwner[pi], d.mvOwner[qi]
				if pOwner == 0 || qOwner == 0 {
					bs = 1
				} else if pOwner != qOwner {
					pm, qm := &d.mvRecords[pOwner-1], &d.mvRecords[qOwner-1]
					if differentMotion(&pm.info, &qm.info, pm.refPoc, qm.refPoc) {
						bs = 1
					}
				}
			}
		}
		if bs == 0 {
			continue
		}

		// tbIndex 为 (y>>minTbLog2)*minTbWidth+x>>minTbLog2，内联消乘法开销。
		pt := (py>>c.minTbLog2)*c.minTbWidth + px>>c.minTbLog2
		qt := (qy>>c.minTbLog2)*c.minTbWidth + qx>>c.minTbLog2

		qp := (int32(d.qpY[pt]) + int32(d.qpY[qt]) + 1) >> 1

		// 8.7.2.5.3 leaves a side untouched when its coding unit bypassed the
		// transform, or is pulse code modulated with filtering turned off.
		noP[k>>2], noQ[k>>2] = d.noFilter[pt], d.noFilter[qt]

		if beta, tc := betaTc(qp, bs, sl, bitDepth); beta != 0 && tc != 0 {
			lumaAny = true
			if c.deep {
				plan[k>>2] = deblockLumaPlan(c.luma16, base+k*line, line, step, beta, tc)
			} else {
				plan[k>>2] = deblockLumaPlan8(c.luma8, base+k*line, line, step, beta, tc)
			}
		}

		if bs != 2 || !chromaOn {
			continue
		}

		// 8*subWidthC/subHeightC 为 8 或 16，模运算等价于按位与。
		if vertical {
			if x&chromaMaskX != 0 {
				continue
			}
		} else if y&chromaMaskY != 0 {
			continue
		}

		onC[k>>2], qpC[k>>2] = true, qp
		chromaAny = true
	}

	if chromaAny {
		d.deblockChromaEdge(x, y, vertical, sl, &onC, &qpC, &noP, &noQ)
	}
	if !lumaAny {
		return
	}

	if c.deep {
		deblockLumaEdge(c.luma16, base, line, step, plan, bitDepth, noP, noQ, scratch)
	} else {
		deblockLumaEdge(c.luma8, base, line, step, plan, bitDepth, noP, noQ, scratch)
	}
}

// deblockChromaEdge is 8.7.2.5.5 over one edge, both groups sharing a call.
func (d *ctuDecoder) deblockChromaEdge(x, y int, vertical bool, sl *sliceHeader,
	on *[2]bool, qp *[2]int32, noP, noQ *[2]bool,
) {
	if !on[0] && !on[1] {
		return
	}

	sw, sh := d.s.subWidthC, d.s.subHeightC

	// The four-sample luma segment spans 4/subHeightC chroma rows on a
	// vertical edge, and 4/subWidthC columns on a horizontal one.
	n := 4 / sh
	if !vertical {
		n = 4 / sw
	}

	both := on[0] && on[1] && qp[0] == qp[1] && noP[0] == noP[1] && noQ[0] == noQ[1]

	deep := d.pic.deep()
	cb8, cs := d.pic.plane8(1)
	cr8, _ := d.pic.plane8(2)
	cb16, cs16 := d.pic.plane16(1)
	cr16, _ := d.pic.plane16(2)

	if deep {
		cs = cs16
	}

	for g := range 2 {
		if !on[g] {
			continue
		}

		cx, cy := x, y+4*g
		if !vertical {
			cx, cy = x+4*g, y
		}

		lines := n
		if both {
			if g != 0 {
				continue
			}

			lines = 2 * n
		}

		_, tcCb := betaTc(chromaQP(clip3(qp[g]+d.p.cbQPOffset, 0, 57), d.s.chromaArrayType()),
			2, sl, d.pic.BitDepthC)
		_, tcCr := betaTc(chromaQP(clip3(qp[g]+d.p.crQPOffset, 0, 57), d.s.chromaArrayType()),
			2, sl, d.pic.BitDepthC)

		if tcCb == 0 && tcCr == 0 {
			continue
		}

		if deep {
			deblockChromaPair(cb16, cr16, cs, cx/sw, cy/sh, lines, vertical,
				tcCb, tcCr, d.pic.BitDepthC, noP[g], noQ[g])
		} else {
			deblockChromaPair(cb8, cr8, cs, cx/sw, cy/sh, lines, vertical,
				tcCb, tcCr, d.pic.BitDepthC, noP[g], noQ[g])
		}
	}
}

func betaTc(qp int32, bs int, sh *sliceHeader, bitDepth int) (int32, int32) {
	qb := clip3(qp+int32(sh.betaOffsetDiv2)*2, 0, 51)
	beta := int32(betaTable[qb]) * (1 << (bitDepth - 8))

	qt := clip3(qp+2*int32(bs-1)+int32(sh.tcOffsetDiv2)*2, 0, 53)
	tc := int32(tcTable[qt]) * (1 << (bitDepth - 8))

	return beta, tc
}

// lumaPlan is what 8.7.2.5.3 decides for one group of four lines.
type lumaPlan struct {
	tc       int32
	mode     uint8
	nDp, nDq uint8
}

const (
	lumaNone = iota
	lumaStrong
	lumaNormal
)

// deblockLumaPlan8 是 8 位平面专用的 8.7.2.5.3 判定：以基址指针消除逐样本
// 切片边界检查（调用方已保证索引落在平面内），数值与泛型路径一致。
func deblockLumaPlan8(plane []uint8, base, line, step int, beta, tc int32) lumaPlan {
	ptr := unsafe.Add(unsafe.Pointer(unsafe.SliceData(plane)), base)
	load := func(off int) int32 { return int32(*(*uint8)(unsafe.Add(ptr, off))) }
	p00, q00 := load(-step), load(0)
	b3 := 3 * line
	p30, q30 := load(b3-step), load(b3)
	dp0 := absI32(load(-3*step) - 2*load(-2*step) + p00)
	dq0 := absI32(load(2*step) - 2*load(step) + q00)
	dp3 := absI32(load(b3-3*step) - 2*load(b3-2*step) + p30)
	dq3 := absI32(load(b3+2*step) - 2*load(b3+step) + q30)
	dp, dq := dp0+dp3, dq0+dq3
	if dp+dq >= beta {
		return lumaPlan{}
	}
	if 2*(dp0+dq0) < beta>>2 &&
		absI32(load(-4*step)-p00)+absI32(q00-load(3*step)) < beta>>3 &&
		absI32(p00-q00) < (5*tc+1)>>1 &&
		2*(dp3+dq3) < beta>>2 &&
		absI32(load(b3-4*step)-p30)+absI32(q30-load(b3+3*step)) < beta>>3 &&
		absI32(p30-q30) < (5*tc+1)>>1 {
		return lumaPlan{tc: tc, mode: lumaStrong}
	}

	pl := lumaPlan{tc: tc, mode: lumaNormal}
	if dp < (beta+beta>>1)>>3 {
		pl.nDp = 1
	}
	if dq < (beta+beta>>1)>>3 {
		pl.nDq = 1
	}
	return pl
}

// deblockLumaPlan is 8.7.2.5.3 over the outer two lines of a group.
func deblockLumaPlan[P pixel](plane []P, base, line, step int, beta, tc int32) lumaPlan {
	// 每组只检查首尾两条线；直接读取相邻像素避免重复的闭包索引计算。
	b3 := base + 3*line
	p00, q00 := int32(plane[base-step]), int32(plane[base])
	p30, q30 := int32(plane[b3-step]), int32(plane[b3])
	dp0 := absI32(int32(plane[base-3*step]) - 2*int32(plane[base-2*step]) + p00)
	dq0 := absI32(int32(plane[base+2*step]) - 2*int32(plane[base+step]) + q00)
	dp3 := absI32(int32(plane[b3-3*step]) - 2*int32(plane[b3-2*step]) + p30)
	dq3 := absI32(int32(plane[b3+2*step]) - 2*int32(plane[b3+step]) + q30)
	dp, dq := dp0+dp3, dq0+dq3
	if dp+dq >= beta {
		return lumaPlan{}
	}
	if 2*(dp0+dq0) < beta>>2 &&
		absI32(int32(plane[base-4*step])-p00)+absI32(q00-int32(plane[base+3*step])) < beta>>3 &&
		absI32(p00-q00) < (5*tc+1)>>1 &&
		2*(dp3+dq3) < beta>>2 &&
		absI32(int32(plane[b3-4*step])-p30)+absI32(q30-int32(plane[b3+3*step])) < beta>>3 &&
		absI32(p30-q30) < (5*tc+1)>>1 {
		return lumaPlan{tc: tc, mode: lumaStrong}
	}

	pl := lumaPlan{tc: tc, mode: lumaNormal}

	if dp < (beta+beta>>1)>>3 {
		pl.nDp = 1
	}

	if dq < (beta+beta>>1)>>3 {
		pl.nDq = 1
	}

	return pl
}

// deblockLumaApply is 8.7.2.5.7 over the four lines its plan was taken from.
func deblockLumaApply[P pixel](plane []P, base, line, step int, pl lumaPlan,
	bitDepth int, noP, noQ bool,
) {
	tc := pl.tc

	at := func(l, i int) int32 {
		return int32(plane[base+l*line+i*step])
	}

	set := func(l, i int, v int32) {
		if (i < 0 && noP) || (i >= 0 && noQ) {
			return
		}

		plane[base+l*line+i*step] = P(clip3(v, 0, 1<<bitDepth-1))
	}

	if pl.mode == lumaStrong {
		c := 2 * tc

		for l := range 4 {
			p0, p1, p2, p3 := at(l, -1), at(l, -2), at(l, -3), at(l, -4)
			q0, q1, q2, q3 := at(l, 0), at(l, 1), at(l, 2), at(l, 3)

			set(l, -1, clip3((p2+2*p1+2*p0+2*q0+q1+4)>>3, p0-c, p0+c))
			set(l, -2, clip3((p2+p1+p0+q0+2)>>2, p1-c, p1+c))
			set(l, -3, clip3((2*p3+3*p2+p1+p0+q0+4)>>3, p2-c, p2+c))
			set(l, 0, clip3((p1+2*p0+2*q0+2*q1+q2+4)>>3, q0-c, q0+c))
			set(l, 1, clip3((p0+q0+q1+q2+2)>>2, q1-c, q1+c))
			set(l, 2, clip3((p0+q0+q1+3*q2+2*q3+4)>>3, q2-c, q2+c))
		}

		return
	}

	for l := range 4 {
		p0, p1, p2 := at(l, -1), at(l, -2), at(l, -3)
		q0, q1, q2 := at(l, 0), at(l, 1), at(l, 2)

		delta := (9*(q0-p0) - 3*(q1-p1) + 8) >> 4
		if absI32(delta) >= tc*10 {
			continue
		}

		delta = clip3(delta, -tc, tc)

		set(l, -1, p0+delta)
		set(l, 0, q0-delta)

		if pl.nDp != 0 {
			set(l, -2, p1+clip3(((p2+p0+1)>>1-p1+delta)>>1, -(tc>>1), tc>>1))
		}

		if pl.nDq != 0 {
			set(l, 1, q1+clip3(((q2+q0+1)>>1-q1-delta)>>1, -(tc>>1), tc>>1))
		}
	}
}

// deblockLumaEdge 对单条亮度边界滤波；scratch 为当前行带独占的可选转置缓冲。
func deblockLumaEdge[P pixel](plane []P, base, line, step int, pl [2]lumaPlan,
	bitDepth int, noP, noQ [2]bool, scratch *[64]uint8,
) {
	if pl[0].mode == lumaNone && pl[1].mode == lumaNone {
		return
	}

	if bitDepth == 8 {
		if p8, ok := any(plane).([]uint8); ok {
			mode, ok := lumaBoth(&pl, &noP, &noQ)
			if ok {
				flags := int32(0)
				if noP[0] {
					flags |= 1
				}

				if noQ[0] {
					flags |= 2
				}

				if deblockLuma8(p8, base, line, step, mode, pl, flags, scratch) {
					return
				}
			}
		}
	}

	for g := range 2 {
		if pl[g].mode == lumaNone {
			continue
		}

		deblockLumaApply(plane, base+g*4*line, line, step, pl[g], bitDepth, noP[g], noQ[g])
	}
}

// lumaBoth gives a group without a filter the other's, at a tc of zero.
func lumaBoth(pl *[2]lumaPlan, noP, noQ *[2]bool) (uint8, bool) {
	a, b := 0, 1
	if pl[0].mode == lumaNone {
		a, b = 1, 0
	}

	if pl[b].mode == lumaNone {
		pl[b].mode = pl[a].mode
		noP[b], noQ[b] = noP[a], noQ[a]
	}

	return pl[0].mode, pl[0].mode == pl[1].mode && noP[0] == noP[1] && noQ[0] == noQ[1]
}

// deblockLuma8 使用可选转置缓冲调用八位像素内核，无法处理时返回 false。
func deblockLuma8(p []uint8, base, line, step int, mode uint8, pl [2]lumaPlan, flags int32, scratch *[64]uint8) bool {
	strong, normal := deblockStrongAsm, deblockNormalAsm
	if strong == nil || normal == nil {
		return false
	}

	nd := int32(pl[0].nDp) | int32(pl[0].nDq)<<1 |
		int32(pl[1].nDp)<<2 | int32(pl[1].nDq)<<3

	if step != 1 {
		q := p[base-4*step:]

		if mode == lumaStrong {
			strong(q, step, pl[0].tc, pl[1].tc, flags)
		} else {
			normal(q, step, pl[0].tc, pl[1].tc, nd, flags)
		}

		return true
	}

	if deblockTurnIn == nil || scratch == nil {
		return false
	}

	clear(scratch[:])
	buf := scratch[:]

	deblockTurnIn(buf, p[base-4:], line)

	if mode == lumaStrong {
		strong(buf[:], 8, pl[0].tc, pl[1].tc, flags)
	} else {
		normal(buf[:], 8, pl[0].tc, pl[1].tc, nd, flags)
	}

	deblockTurnOut(p[base-4:], line, buf[:])

	return true
}

// deblockChromaPair is 8.7.2.5.5 over both components at once.
func deblockChromaPair[P pixel](cb, cr []P, stride, x, y, n int, vertical bool,
	tcCb, tcCr int32, bitDepth int, noP, noQ bool,
) {
	step, line := 1, stride
	if !vertical {
		step, line = stride, 1
	}

	base := y*stride + x
	maxV := int32(1<<bitDepth - 1)

	// noP/noQ 是整条边的固定属性，按四个组合各形成一条无逐行分支的直线
	// 循环；两侧都被 bypass 禁滤时不产生任何写回，直接返回。cb 与 cr 仍按
	// 先后顺序逐行处理，保证写回顺序与逐行调用完全一致。
	switch {
	case !noP && !noQ:
		for l := range n {
			off := base + l*line

			if tcCb != 0 {
				chromaBoth(cb, off, step, tcCb, maxV)
			}

			if tcCr != 0 {
				chromaBoth(cr, off, step, tcCr, maxV)
			}
		}

	case noP && noQ:
		return

	case noP:
		for l := range n {
			off := base + l*line

			if tcCb != 0 {
				chromaQOnly(cb, off, step, tcCb, maxV)
			}

			if tcCr != 0 {
				chromaQOnly(cr, off, step, tcCr, maxV)
			}
		}

	default:
		for l := range n {
			off := base + l*line

			if tcCb != 0 {
				chromaPOnly(cb, off, step, tcCb, maxV)
			}

			if tcCr != 0 {
				chromaPOnly(cr, off, step, tcCr, maxV)
			}
		}
	}
}

// chromaBoth 在两侧都允许写回时同时更新 p0 与 q0，避免逐样本检查 noFilter。
func chromaBoth[P pixel](plane []P, off, step int, tc, maxV int32) {
	p0, p1 := int32(plane[off-step]), int32(plane[off-2*step])
	q0, q1 := int32(plane[off]), int32(plane[off+step])

	delta := clip3((((q0-p0)<<2)+p1-q1+4)>>3, -tc, tc)

	plane[off-step] = P(clip3(p0+delta, 0, maxV))
	plane[off] = P(clip3(q0-delta, 0, maxV))
}

// chromaPOnly 仅 p 侧允许写回时只更新 p0。
func chromaPOnly[P pixel](plane []P, off, step int, tc, maxV int32) {
	p0, p1 := int32(plane[off-step]), int32(plane[off-2*step])
	q0, q1 := int32(plane[off]), int32(plane[off+step])

	delta := clip3((((q0-p0)<<2)+p1-q1+4)>>3, -tc, tc)
	plane[off-step] = P(clip3(p0+delta, 0, maxV))
}

// chromaQOnly 仅 q 侧允许写回时只更新 q0。
func chromaQOnly[P pixel](plane []P, off, step int, tc, maxV int32) {
	p0, p1 := int32(plane[off-step]), int32(plane[off-2*step])
	q0, q1 := int32(plane[off]), int32(plane[off+step])

	delta := clip3((((q0-p0)<<2)+p1-q1+4)>>3, -tc, tc)
	plane[off] = P(clip3(q0-delta, 0, maxV))
}

// filterEdge is the filterEdgeFlag derivation of 8.7.2, which suppresses
// filtering across a tile or slice boundary the parameter sets close off.
func (d *ctuDecoder) filterEdge(xP, yP, xQ, yQ int) bool {
	w := int(d.s.picWidthInCtbs)

	pRs := (yP>>d.s.ctbLog2SizeY)*w + xP>>d.s.ctbLog2SizeY
	qRs := (yQ>>d.s.ctbLog2SizeY)*w + xQ>>d.s.ctbLog2SizeY

	if pRs == qRs {
		return true
	}

	if !d.p.loopFilterAcrossTiles && d.tileID[d.rsToTs[pRs]] != d.tileID[d.rsToTs[qRs]] {
		return false
	}

	if d.ctbSliceAddr[pRs] != d.ctbSliceAddr[qRs] {
		if !d.sliceLF[d.ctbSliceAddr[qRs]] {
			return false
		}
	}

	return true
}
