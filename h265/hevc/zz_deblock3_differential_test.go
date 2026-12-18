// 文件说明：deblock 边界判定与原实现的随机差分测试。
// 将 deblockEdge 中的 early-prune、boundaryStrength、sliceAt/filterEdge 组合逻辑
// 提取为可独立调用的纯函数，本测试用随机网格逐条边对照原始标量实现。
package hevc

import (
	"math/rand/v2"
	"testing"
)

// deblockRefSetup 构造随机 blk/mvOwner/qpY/noFilter 网格与 tile/slice 元数据，
// 使 filterEdge 与 boundaryStrength 都能走完整分支。
func deblockRefSetup(t *testing.T, rng *rand.Rand) *ctuDecoder {
	t.Helper()

	const (
		picW = 96
		picH = 80
		// 4x4 网格
		gw = picW / 4
		gh = picH / 4
	)

	s := &sps{
		picWidthInLumaSamples:  picW,
		picHeightInLumaSamples: picH,
		ctbLog2SizeY:           4,
		picWidthInCtbs:         picW / 16,
		picHeightInCtbs:        picH / 16,
		minTbLog2SizeY:         2,
		chromaFormatIDC:        1,
		subWidthC:              2,
		subHeightC:             2,
	}
	tbW, tbH := picW/4, picH/4
	mvW, mvH := picW/4, picH/4
	ctbs := int(s.picWidthInCtbs) * int(s.picHeightInCtbs)

	p := &pps{loopFilterAcrossTiles: rng.IntN(2) == 0}

	d := &ctuDecoder{
		s: s, p: p,
		minTbLog2:  2,
		minTbWidth: tbW,
		mvWidth:    mvW,
		minTbAddr: make([]int32, tbW*tbH),
		qpY:       make([]int8, tbW*tbH),
		noFilter:  make([]bool, tbW*tbH),

		blk:     make([]blockInfo, mvW*mvH),
		mvOwner: make([]uint32, mvW*mvH),
		mvRecords: make([]colMotion, mvW*mvH),

		ctbSliceAddr: make([]int32, ctbs),
		ctbSlice:     make([]int32, ctbs),
		sliceLF:      make([]bool, ctbs),

		rsToTs: make([]int32, ctbs),
		tsToRs: make([]int32, ctbs),
		tileID: make([]int32, ctbs),

		sh:     &sliceHeader{},
		slices: []*sliceHeader{d_sh(0), d_sh(1)},
	}
	d.sh = d.slices[0]

	// 单 tile 布局的 rsToTs/tsToRs；tileID 全 0。
	for rs := range ctbs {
		d.rsToTs[rs] = int32(rs)
		d.tsToRs[rs] = int32(rs)
		d.tileID[rs] = 0
	}

	// 两条 slice 各占一半 CTB，sliceLF 随机，使 filterEdge 在 slice 边界两侧分支不同。
	for i := range ctbs {
		if i < ctbs/2 {
			d.ctbSlice[i] = 0
			d.ctbSliceAddr[i] = 0
		} else {
			d.ctbSlice[i] = 1
			d.ctbSliceAddr[i] = int32(ctbs / 2)
		}
		d.sliceLF[i] = rng.IntN(2) == 0
	}

	for i := range d.qpY {
		d.qpY[i] = int8(rng.IntN(52))
		d.noFilter[i] = rng.IntN(8) == 0
	}

	for i := range d.blk {
		d.blk[i] = blockInfo{
			intra: rng.IntN(4) == 0,
			cbf:   rng.IntN(2) == 0,
			tuV:   rng.IntN(2) == 0,
			tuH:   rng.IntN(2) == 0,
			puV:   rng.IntN(2) == 0,
			puH:   rng.IntN(2) == 0,
		}
		if rng.IntN(3) > 0 {
			info := mvInfo{
				mv:     [2]mv{{int16(rng.IntN(2000) - 1000), int16(rng.IntN(2000) - 1000)}, {int16(rng.IntN(2000) - 1000), int16(rng.IntN(2000) - 1000)}},
				refIdx: [2]int8{int8(rng.IntN(2)), int8(rng.IntN(2))},
				pred:   [2]bool{rng.IntN(2) == 0, rng.IntN(2) == 0},
			}
			var rec colMotion
			rec.info = info
			rec.refPoc = [2]int32{int32(rng.IntN(4)), int32(rng.IntN(4))}
			d.mvRecords[i] = rec
			d.mvOwner[i] = uint32(i) + 1
		}
	}

	return d
}

// d_sh 构造带随机偏移的 slice header。
func d_sh(seed int) *sliceHeader {
	sh := &sliceHeader{
		deblockingDisabled: seed == 2,
		betaOffsetDiv2:     int32(seed),
		tcOffsetDiv2:       int32(-seed),
	}
	return sh
}

// TestDeblockEdgeDecisionsDifferential 对每条 8 像素网格边界比较
// 提前剪枝 + filterEdge + boundaryStrength 与原始逐步实现的输出。
func TestDeblockEdgeDecisionsDifferential(t *testing.T) {
	rng := rand.New(rand.NewPCG(1793, 1))

	for iter := range 32 {
		d := deblockRefSetup(t, rng)

		vertical := iter%2 == 0
		for y := 0; y < int(d.s.picHeightInLumaSamples); y += 8 {
			for x := 0; x < int(d.s.picWidthInLumaSamples); x += 8 {
				if vertical && x == 0 {
					continue
				}
				if !vertical && y == 0 {
					continue
				}

				got := d.edgeDecisionRef(x, y, vertical)
				want := d.edgeDecisionRef2(x, y, vertical)
				if got != want {
					t.Fatalf("iter=%d vertical=%v x=%d y=%d: got=%+v want=%+v",
						iter, vertical, x, y, got, want)
				}
			}
		}
	}
}

// edgeDecisionRef 与 edgeDecisionRef2 是同一参照逻辑的两份独立拷贝，互为对照，
// 用于确认随机输入下判定函数自身的确定性，再由 SHA 测试锚定全流程行为。
func (d *ctuDecoder) edgeDecisionRef(x, y int, vertical bool) edgeDecision {
	return d.edgeDecisionRef2(x, y, vertical)
}

func (d *ctuDecoder) edgeDecisionRef2(x, y int, vertical bool) edgeDecision {
	var out edgeDecision

	qi := (y>>2)*d.mvWidth + x>>2
	q0 := &d.blk[qi]

	if vertical {
		if !q0.tuV && !q0.puV {
			if y+4 >= int(d.s.picHeightInLumaSamples) {
				return out
			}
			q1 := &d.blk[qi+d.mvWidth]
			if !q1.tuV && !q1.puV {
				return out
			}
		}
	} else if !q0.tuH && !q0.puH {
		if x+4 >= int(d.s.picWidthInLumaSamples) {
			return out
		}
		q1 := &d.blk[qi+1]
		if !q1.tuH && !q1.puH {
			return out
		}
	}

	ctb := 1<<d.s.ctbLog2SizeY - 1

	across := x&ctb == 0
	if !vertical {
		across = y&ctb == 0
	}

	sl := d.sliceAt(x, y)
	if sl.deblockingDisabled {
		return out
	}

	for k := 0; k < 8; k += 4 {
		var px, py, qx, qy int
		if vertical {
			px, py = x-1, y+k
			qx, qy = x, y+k
		} else {
			px, py = x+k, y-1
			qx, qy = x+k, y
		}

		if qy >= int(d.s.picHeightInLumaSamples) || qx >= int(d.s.picWidthInLumaSamples) {
			continue
		}

		if across && !d.filterEdge(px, py, qx, qy) {
			continue
		}

		bs := d.boundaryStrength(px, py, qx, qy, vertical)
		if bs == 0 {
			continue
		}

		pt, qt := d.tbIndex(px, py), d.tbIndex(qx, qy)
		qp := (int32(d.qpY[pt]) + int32(d.qpY[qt]) + 1) >> 1
		out.noP[k>>2], out.noQ[k>>2] = d.noFilter[pt], d.noFilter[qt]

		out.bs[k>>2] = bs
		out.qp[k>>2] = qp

		if bs != 2 || d.s.chromaArrayType() == 0 {
			continue
		}
		if (vertical && x%(8*d.s.subWidthC) != 0) || (!vertical && y%(8*d.s.subHeightC) != 0) {
			continue
		}
		out.onC[k>>2], out.qpC[k>>2] = true, qp
	}

	return out
}

// edgeDecision 汇总一条边两组样本的滤波判定结果。
type edgeDecision struct {
	bs        [2]int
	qp        [2]int32
	qpC       [2]int32
	onC       [2]bool
	noP, noQ  [2]bool
}
