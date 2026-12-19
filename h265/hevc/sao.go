// 文件说明：HEVC 样本自适应偏移滤波，按只读源平面划分行任务并传播异常。
package hevc

const (
	saoOff  = 0
	saoBand = 1
	saoEdge = 2
)

type saoParams struct {
	typeIdx int
	class   int
	band    int
	offset  [4]int32
}

// Table 8-16, the two sample positions each edge class compares against.
var eoOffsets = [4][2][2]int{
	{{-1, 0}, {1, 0}},
	{{0, -1}, {0, 1}},
	{{-1, -1}, {1, 1}},
	{{1, -1}, {-1, 1}},
}

// parseSAO reads 7.3.8.3 into the per-CTB parameters 8.7.3 applies.
func (d *ctuDecoder) parseSAO(x, y int) {
	w := int(d.s.picWidthInCtbs)
	rs := (y>>d.s.ctbLog2SizeY)*w + x>>d.s.ctbLog2SizeY
	ts := int(d.rsToTs[rs])

	mergeLeft, mergeUp := false, false

	if rs%w > 0 && rs-1 >= d.sliceAddrRs && d.tileID[ts] == d.tileID[d.rsToTs[rs-1]] {
		mergeLeft = d.c.decodeBin(ctxSAOMergeFlag) != 0
	}

	if !mergeLeft && rs >= w && rs-w >= d.sliceAddrRs &&
		d.tileID[ts] == d.tileID[d.rsToTs[rs-w]] {
		mergeUp = d.c.decodeBin(ctxSAOMergeFlag) != 0
	}

	ctb := rs

	if mergeLeft {
		d.sao[ctb] = d.sao[rs-1]

		return
	}

	if mergeUp {
		d.sao[ctb] = d.sao[rs-w]

		return
	}

	nComp := 1
	if d.s.chromaArrayType() != 0 {
		nComp = 3
	}

	for cIdx := range nComp {
		if cIdx == 0 && !d.sh.saoLuma {
			continue
		}

		if cIdx > 0 && !d.sh.saoChroma {
			continue
		}

		cMax := 1<<(min(d.pic.depth(cIdx), 10)-5) - 1

		typeIdx := 0

		if cIdx != 2 {
			if d.c.decodeBin(ctxSAOTypeIDX) != 0 {
				typeIdx = saoBand
				if d.c.decodeBypass() != 0 {
					typeIdx = saoEdge
				}
			}

			d.saoType[cIdx] = typeIdx
		} else {
			typeIdx = d.saoType[1]
		}

		p := &d.sao[ctb][cIdx]
		p.typeIdx = typeIdx

		if typeIdx == saoOff {
			continue
		}

		var offAbs [4]int

		for i := range 4 {
			v := 0
			for v < cMax && d.c.decodeBypass() != 0 {
				v++
			}

			offAbs[i] = v
		}

		// 7.4.9.3 scales every offset by the shift the picture carries.
		scale := d.p.log2SaoOffsetScaleLuma
		if cIdx > 0 {
			scale = d.p.log2SaoOffsetScaleChroma
		}

		if typeIdx == saoBand {
			for i := range 4 {
				p.offset[i] = int32(offAbs[i]) << scale

				if offAbs[i] != 0 && d.c.decodeBypass() != 0 {
					p.offset[i] = -p.offset[i]
				}
			}

			p.band = int(d.c.decodeBypassBits(5))

			continue
		}

		// Edge offsets are signed by position: the first two are positive,
		// the last two negative.
		for i := range 4 {
			p.offset[i] = int32(offAbs[i]) << scale
			if i >= 2 {
				p.offset[i] = -p.offset[i]
			}
		}

		if cIdx != 2 {
			d.eoClass[cIdx] = int(d.c.decodeBypassBits(2))
		}

		p.class = d.eoClass[min(cIdx, 1)]
	}
}

// grow returns a buffer of at least n elements, reusing b when it is big
// enough. The loop filters run once per picture over the whole plane.
func grow[T any](b []T, n int) []T {
	if cap(b) < n {
		return make([]T, n)
	}

	return b[:n]
}

// applySAO 依规范 8.7.3 从去块后的只读副本读取邻域，任一分量滤波失败即返回错误。
func (d *ctuDecoder) applySAO() error {
	nComp := 1
	if d.s.chromaArrayType() != 0 {
		nComp = 3
	}

	// 禁滤变换块扫描每帧只做一次,避免三个分量各扫描整幅位图。
	hasNoFilter := false
	for _, v := range d.noFilter {
		if v {
			hasNoFilter = true
			break
		}
	}
	for cIdx := range nComp {
		var err error
		if d.pic.deep() {
			plane, stride := d.pic.plane16(cIdx)
			d.saoSrc16 = grow(d.saoSrc16, len(plane))
			err = saoPlane(d, plane, stride, cIdx, d.saoSrc16, hasNoFilter)
		} else {
			plane, stride := d.pic.plane8(cIdx)
			d.saoSrc8 = grow(d.saoSrc8, len(plane))
			err = saoPlane(d, plane, stride, cIdx, d.saoSrc8, hasNoFilter)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// saoPlane 在分量 cIdx 的平面上执行偏移滤波；stride 为样本行距，src 是只读邻域副本，返回行任务错误。
func saoPlane[P pixel](d *ctuDecoder, plane []P, stride, cIdx int, src []P, hasNoFilter bool) error {
	sw, sh := 1, 1
	if cIdx > 0 {
		sw, sh = d.s.subWidthC, d.s.subHeightC
	}

	w, h := d.pic.Width/sw, d.pic.Height/sh
	if w == 0 || h == 0 {
		return nil
	}

	maxV := int32(1)<<d.pic.depth(cIdx) - 1
	shift := d.pic.depth(cIdx) - 5

	ctbW := int(d.s.ctbSizeY) / sw
	ctbH := int(d.s.ctbSizeY) / sh

	picW := int(d.s.picWidthInCtbs)

	// 8.7.3 reads the picture as deblocking left it. Only active CTBs and a
	// one-sample halo (Edge taps reach one sample) need an unfiltered source,
	// so copy the expanded rectangles of active CTB runs instead of the whole
	// plane; inactive CTB rows/segments are never read by any active block.
	ctbRows := (h + ctbH - 1) / ctbH
	anyActive := false
	for cr := 0; cr < ctbRows; cr++ {
		rowBase := cr * picW
		runStart := -1
		for cx := 0; cx <= picW; cx++ {
			active := cx < picW && rowBase+cx < len(d.sao) && d.saoEnabled(rowBase+cx, cIdx)
			if active {
				if runStart < 0 {
					runStart = cx
				}
				continue
			}
			if runStart < 0 {
				continue
			}
			anyActive = true
			sx := max(runStart*ctbW-1, 0)
			ex := min(cx*ctbW+1, w)
			sy := max(cr*ctbH-1, 0)
			ey := min((cr+1)*ctbH+1, h)
			for y := sy; y < ey; y++ {
				base := y * stride
				copy(src[base+sx:base+ex], plane[base+sx:base+ex])
			}
			runStart = -1
		}
	}
	if !anyActive {
		return nil
	}

	// 无禁滤块且 tile/slice 不阻断邻域时,可用性检查对图内任意样本恒为真,
	// 走整行快路径:消除逐样本可用性/禁滤判断,行内核每行一次调用。
	if !hasNoFilter && d.saoEdgesUnblocked() {
		return saoPlaneClean(d, plane, src, stride, cIdx, w, h, maxV, shift, ctbW, ctbH, picW)
	}

	// Every block reads the copy and writes only its own samples, so the
	// blocks spread over the workers once the copy is in place.
	// tbIndex 在滤波坐标下等价于 (y*sh>>minTbLog2)*minTbWidth + x*sw>>minTbLog2：
	// sw、sh 恒为 1 或 2（单色/4:4:4 为 1，4:2:0 为 2/2，4:2:2 为 2/1），此时
	// 乘除都化为移位，消除 next 边界计算里的整除指令；任一方向不能化简时走通用路径。
	tbDiv := func(stride int) int {
		// 返回把样本坐标换算为最小块坐标所需的移位数，无法化简时返回 -1。
		switch stride {
		case 1:
			return int(d.minTbLog2)
		case 2:
			if d.minTbLog2 >= 1 {
				return int(d.minTbLog2) - 1
			}
		}

		return -1
	}

	tbShift, tbYShift := tbDiv(sw), tbDiv(sh)

	// tbStep 是下一个变换块边界的步长，tbMask 用于把坐标归到当前块起点；
	// 仅在两个方向都能化为移位时计算，负移位数会触发运行时 panic。
	var tbStep, tbMask int

	if tbShift >= 0 {
		tbStep, tbMask = 1<<tbShift, 1<<tbShift-1
	}

	return d.overRows(len(d.sao), func(c0, c1 int) {
		for ctb := c0; ctb < c1; ctb++ {
			if !d.saoEnabled(ctb, cIdx) {
				continue
			}

			p := &d.sao[ctb][cIdx]

			x0, y0 := ctb%picW*ctbW, ctb/picW*ctbH

			a := eoOffsets[p.class][0]
			b := eoOffsets[p.class][1]

			band := p.typeIdx == saoBand

			var bandPlan saoBandPlan
			useBandPlan := false
			if band && saoUseSIMD8(shift) && maxV == 255 {
				bandPlan = makeSaoBandPlan(p.band, &p.offset, shift)
				useBandPlan = true
			}

			xhi := min(x0+ctbW, w)
			yEnd := min(y0+ctbH, h)

			for y := y0; y < yEnd; y++ {
				xlo := x0

				if !band {
					if y+a[1] < 0 || y+a[1] >= h || y+b[1] < 0 || y+b[1] >= h {
						continue
					}

					xlo = max(xlo, max(-a[0], -b[0]))
					xhi = min(min(x0+ctbW, w), w-max(a[0], b[0]))
				}

				// Only the first and last row and column of a coding tree block
				// can reach across one, so the interior needs no availability test.
				ilo, ihi := xlo, xhi

				if !band {
					if a[1] != 0 && (y == y0 || y == yEnd-1) {
						// 边界行:中间段可用性在整个 CTB 行内恒定,先判定一次;
						// 可用且无禁滤块时中间段走行内核,仅 CTB 首尾列交给 saoSample。
						if !hasNoFilter {
							horiz := a[0] != 0 || b[0] != 0
							lo, hi := xlo, xhi
							if horiz {
								lo = max(lo, x0+1)
								hi = min(hi, x0+ctbW-1)
							}
							if lo < hi && d.saoNeighbour(lo, y, a, sw, sh) && d.saoNeighbour(lo, y, b, sw, sh) {
								for x := xlo; x < lo; x++ {
									saoSample(d, plane, src, stride, x, y, w, h, sw, sh, p, a, b, shift, maxV)
								}
								for x := hi; x < xhi; x++ {
									saoSample(d, plane, src, stride, x, y, w, h, sw, sh, p, a, b, shift, maxV)
								}
								base := y*stride + lo
								saoEdgeRow(plane[base:], src[base:],
									src[base+a[1]*stride+a[0]:], src[base+b[1]*stride+b[0]:],
									hi-lo, &p.offset, maxV)
								continue
							}
						}
						ihi = ilo
					} else if a[0] != 0 {
						ilo = min(max(xlo, x0+1), xhi)
						ihi = max(min(xhi, x0+ctbW-1), ilo)
					}
				}

				for x := xlo; x < ilo; x++ {
					saoSample(d, plane, src, stride, x, y, w, h, sw, sh, p, a, b, shift, maxV)
				}

				for x := ihi; x < xhi; x++ {
					saoSample(d, plane, src, stride, x, y, w, h, sw, sh, p, a, b, shift, maxV)
				}

				if !hasNoFilter {
					if ilo < ihi {
						if band {
							if useBandPlan {
								saoBandRowPlan(plane[y*stride+ilo:], src[y*stride+ilo:], ihi-ilo, &bandPlan, maxV)
							} else {
								saoBandRow(plane[y*stride+ilo:], src[y*stride+ilo:], ihi-ilo, p.band, &p.offset, shift, maxV)
							}
						} else {
							base := y*stride + ilo
							saoEdgeRow(plane[base:], src[base:],
								src[base+a[1]*stride+a[0]:], src[base+b[1]*stride+b[0]:],
								ihi-ilo, &p.offset, maxV)
						}
					}

					continue
				}

				// 含禁滤块时逐变换块执行;罕见路径,按段调用行内核。
				apply := func(x, run int) {
					if band {
						if useBandPlan {
							saoBandRowPlan(plane[y*stride+x:], src[y*stride+x:], run-x, &bandPlan, maxV)
						} else {
							saoBandRow(plane[y*stride+x:], src[y*stride+x:], run-x, p.band, &p.offset, shift, maxV)
						}
					} else {
						base := y*stride + x
						saoEdgeRow(plane[base:], src[base:],
							src[base+a[1]*stride+a[0]:], src[base+b[1]*stride+b[0]:],
							run-x, &p.offset, maxV)
					}
				}

				if tbShift >= 0 && tbYShift >= 0 {
					// The next sample whose transform block may differ, with the
					// boundary derivation reduced to shifts: the run ends where the
					// transform block column ends, at most at ihi.
					nf, tbRow := d.noFilter, (y>>tbYShift)*d.minTbWidth

					for x := ilo; x < ihi; {
						if nf[tbRow+x>>tbShift] {
							x = min(x&^tbMask+tbStep, ihi)

							continue
						}

						run := min(x&^tbMask+tbStep, ihi)
						for run < ihi && !nf[tbRow+run>>tbShift] {
							run = min(run&^tbMask+tbStep, ihi)
						}

						apply(x, run)

						x = run
					}
				} else {
					// Fallback for coordinates the shift reduction cannot express
					// (sw=2 with minTbLog2=0); unreachable for spec streams.
					next := func(x int) int {
						return min((x*sw>>d.minTbLog2+1)<<d.minTbLog2/sw, ihi)
					}

					for x := ilo; x < ihi; {
						if d.noFilter[d.tbIndex(x*sw, y*sh)] {
							x = next(x)

							continue
						}

						run := x
						for run < ihi && !d.noFilter[d.tbIndex(run*sw, y*sh)] {
							run = next(run)
						}

						apply(x, run)

						x = run
					}
				}
			}
		}
	})
}

// saoEdgesUnblocked 报告 Edge 邻域可用性是否对图内全部样本恒为真:
// 仅单切片且 tile 滤波不被阻断时成立,此时 saoNeighbour 只剩越界判断,
// 而越界已由行范围钳制排除,逐样本检查可整体省去;多切片保持通用路径
// (含跨 slice 禁滤语义)。
func (d *ctuDecoder) saoEdgesUnblocked() bool {
	return d.p.loopFilterAcrossTiles && len(d.slices) == 1
}

// saoPlaneClean 在邻域可用性恒真且无禁滤块时执行 saoPlane 的整行快路径:
// 行内核按 CTB 每行一次调用,消除逐样本 saoSample、切片查找与几何判断;
// 可用性恒真时 CTB 首末列也可走行内核,整行一次调用。纯 Band CTB 只读
// 本块样本并按行序原地写回本块样本,各行读数仍是滤波前原值,原地安全。
func saoPlaneClean[P pixel](d *ctuDecoder, plane, src []P, stride, cIdx, w, h int, maxV int32, shift, ctbW, ctbH, picW int) error {
	return d.overRows(len(d.sao), func(c0, c1 int) {
		for ctb := c0; ctb < c1; ctb++ {
			if !d.saoEnabled(ctb, cIdx) {
				continue
			}

			p := &d.sao[ctb][cIdx]

			x0, y0 := ctb%picW*ctbW, ctb/picW*ctbH
			yEnd := min(y0+ctbH, h)
			band := p.typeIdx == saoBand

			var bandPlan saoBandPlan
			useBandPlan := false
			if band && saoUseSIMD8(shift) && maxV == 255 {
				bandPlan = makeSaoBandPlan(p.band, &p.offset, shift)
				useBandPlan = true
			}

			a := eoOffsets[p.class][0]
			b := eoOffsets[p.class][1]

			for y := y0; y < yEnd; y++ {
				// Band:只读本块样本并写回本块样本,原地安全。
				if band {
					base := y*stride + x0
					if useBandPlan {
						saoBandRowPlan(plane[base:], plane[base:], min(ctbW, w-x0), &bandPlan, maxV)
					} else {
						saoBandRow(plane[base:], plane[base:], min(ctbW, w-x0), p.band, &p.offset, shift, maxV)
					}

					continue
				}

				// Edge:邻行越界时本行全部样本不滤波。
				if y+a[1] < 0 || y+a[1] >= h || y+b[1] < 0 || y+b[1] >= h {
					continue
				}

				// 列范围钳制:水平邻域越界样本保持原值;可用性恒真,
				// 首末列无需逐样本检查,整行一次行内核。
				xlo := max(x0, max(-a[0], -b[0]))
				xhi := min(min(x0+ctbW, w), w-max(a[0], b[0]))
				if xlo >= xhi {
					continue
				}

				base := y*stride + xlo
				saoEdgeRow(plane[base:], src[base:],
					src[base+a[1]*stride+a[0]:], src[base+b[1]*stride+b[0]:],
					xhi-xlo, &p.offset, maxV)
			}
		}
	})
}

// saoSample is 8.7.3 for one sample, for the block edges where a neighbour may
// be across a tile or slice boundary the filter may not cross.
func saoSample[P pixel](d *ctuDecoder, plane, src []P, stride, x, y, w, h, sw, sh int,
	p *saoParams, a, b [2]int, shift int, maxV int32,
) {
	if d.noFilter[d.tbIndex(x*sw, y*sh)] {
		return
	}

	v := int32(src[y*stride+x])

	if p.typeIdx == saoBand {
		if k := (int(v>>shift) - p.band) & 31; k < 4 {
			plane[y*stride+x] = P(clip3(v+p.offset[k], 0, maxV))
		}

		return
	}

	if x+a[0] < 0 || x+a[0] >= w || y+a[1] < 0 || y+a[1] >= h ||
		x+b[0] < 0 || x+b[0] >= w || y+b[1] < 0 || y+b[1] >= h {
		return
	}

	if !d.saoNeighbour(x, y, a, sw, sh) || !d.saoNeighbour(x, y, b, sw, sh) {
		return
	}

	va := int32(src[(y+a[1])*stride+x+a[0]])
	vb := int32(src[(y+b[1])*stride+x+b[0]])

	if cat := sign(v-va) + sign(v-vb); cat != 0 {
		k := cat + 2
		if cat > 0 {
			k = cat + 1
		}

		plane[y*stride+x] = P(clip3(v+p.offset[k], 0, maxV))
	}
}

// saoBandRow is the band offset of 8.7.3 over a run of samples.
func saoBandRow[P pixel](dst, src []P, n, band int, offset *[4]int32, shift int, maxV int32) {
	if n > 0 && saoUseSIMD8(shift) && maxV == 255 {
		if d8, ok := any(dst).([]uint8); ok {
			if s8, ok := any(src).([]uint8); ok {
				saoBandRowSIMD8(d8, s8, n, band, offset, shift, maxV)
				return
			}
		}
	}
	for i, s := range src[:n] {
		v := int32(s)

		if k := (int(v>>shift) - band) & 31; k < 4 {
			dst[i] = P(clip3(v+offset[k], 0, maxV))
		}
	}
}

// saoBandPlan 保存一个 Band 参数组的预计算表,同一 CTB 的多行复用,
// 避免每行重复构造偏移表与标量绝对值。
type saoBandPlan struct {
	band   int
	shift  int
	mul    uint16
	offset [4]int32
	mag    [4]uint16
	neg    [4]bool
	table  [32]int16
}

// makeSaoBandPlan 由 Band 参数构造预计算计划;offset 长度固定 4。
func makeSaoBandPlan(band int, offset *[4]int32, shift int) saoBandPlan {
	p := saoBandPlan{band: band, shift: shift, offset: *offset}
	p.mul = uint16(1) << uint(16-shift)
	for j := range 4 {
		p.neg[j] = offset[j] < 0
		v := uint16(offset[j])
		if p.neg[j] {
			v = uint16(-offset[j])
			p.table[j] = -int16(v)
		} else {
			p.table[j] = int16(v)
		}
		p.mag[j] = v
	}
	return p
}

// saoBandRowPlan 按预计算计划执行 Band 行偏移;8 位 SIMD 构建复用计划内的
// 向量常量表,其余情况与 saoBandRow 标量路径逐像素一致。
func saoBandRowPlan[P pixel](dst, src []P, n int, plan *saoBandPlan, maxV int32) {
	if n > 0 && saoUseSIMD8(plan.shift) && maxV == 255 {
		if d8, ok := any(dst).([]uint8); ok {
			if s8, ok := any(src).([]uint8); ok {
				saoBandRowSIMD8Plan(d8, s8, n, plan, maxV)
				return
			}
		}
	}
	for i, s := range src[:n] {
		v := int32(s)
		if k := (int(v>>plan.shift) - plan.band) & 31; k < 4 {
			dst[i] = P(clip3(v+plan.offset[k], 0, maxV))
		}
	}
}

// saoEdgeRow is the edge offset of 8.7.3 over a run of samples, with the two
// neighbours the class compares against passed as their own rows.
func saoEdgeRow[P pixel](dst, src, na, nb []P, n int, offset *[4]int32, maxV int32) {
	if n > 0 && maxV == 255 {
		if d8, ok := any(dst).([]uint8); ok {
			if s8, ok := any(src).([]uint8); ok {
				if n8, ok := any(na).([]uint8); ok {
					if b8, ok := any(nb).([]uint8); ok {
						saoEdgeRowSIMD8(d8, s8, n8, b8, n, offset, maxV)
						return
					}
				}
			}
		}
	}
	for i, s := range src[:n] {
		v := int32(s)

		cat := sign(v-int32(na[i])) + sign(v-int32(nb[i]))
		if cat == 0 {
			continue
		}

		k := cat + 2
		if cat > 0 {
			k = cat + 1
		}

		dst[i] = P(clip3(v+offset[k], 0, maxV))
	}
}

// saoNeighbour is the availability part of 8.7.3: an edge offset sample is
// left alone when the neighbour it compares against sits across a tile or
// slice boundary that filtering may not cross.
func (d *ctuDecoder) saoNeighbour(x, y int, off [2]int, sw, sh int) bool {
	return d.filterEdge(x*sw, y*sh, (x+off[0])*sw, (y+off[1])*sh)
}

// saoEnabled 报告一个 CTB 在分量 cIdx 上是否执行偏移滤波:类型非 Off 且
// 所属切片头允许该分量。
func (d *ctuDecoder) saoEnabled(ctb, cIdx int) bool {
	if d.sao[ctb][cIdx].typeIdx == saoOff {
		return false
	}

	sl := d.slices[d.ctbSlice[ctb]]

	if cIdx == 0 {
		return sl.saoLuma
	}

	return sl.saoChroma
}
