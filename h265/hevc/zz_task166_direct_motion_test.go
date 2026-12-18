// 文件说明：对照原参考列表压缩算法验证运动边界快速比较。
package hevc

import (
	"math/rand"
	"testing"
)

func task166ReferenceDifferentMotion(p, q *mvInfo, pPoc, qPoc [2]int32) bool {
	var (
		pp, qp [2]int32
		pv, qv [2]mv
		np, nq int
	)

	for l := range 2 {
		if p.pred[l] {
			pp[np], pv[np] = pPoc[l], p.mv[l]
			np++
		}

		if q.pred[l] {
			qp[nq], qv[nq] = qPoc[l], q.mv[l]
			nq++
		}
	}

	if np != nq {
		return true
	}

	if np == 1 {
		return pp[0] != qp[0] || mvFar(pv[0], qv[0])
	}

	if np == 0 {
		return false
	}

	if pp[0] == qp[0] && pp[1] == qp[1] {
		if pp[0] == pp[1] {
			return (mvFar(pv[0], qv[0]) || mvFar(pv[1], qv[1])) &&
				(mvFar(pv[0], qv[1]) || mvFar(pv[1], qv[0]))
		}

		return mvFar(pv[0], qv[0]) || mvFar(pv[1], qv[1])
	}

	if pp[0] == qp[1] && pp[1] == qp[0] {
		return mvFar(pv[0], qv[1]) || mvFar(pv[1], qv[0])
	}

	return true
}

// TestTask166DirectDifferentMotion 覆盖所有预测列表组合、参考帧重合与运动向量阈值。
func TestTask166DirectDifferentMotion(t *testing.T) {
	r := rand.New(rand.NewSource(166))
	for pm := 0; pm < 4; pm++ {
		for qm := 0; qm < 4; qm++ {
			for i := 0; i < 20000; i++ {
				p := mvInfo{pred: [2]bool{pm&1 != 0, pm&2 != 0}}
				q := mvInfo{pred: [2]bool{qm&1 != 0, qm&2 != 0}}
				pp, qp := [2]int32{int32(r.Intn(3)), int32(r.Intn(3))}, [2]int32{int32(r.Intn(3)), int32(r.Intn(3))}
				for l := range 2 {
					p.mv[l] = mv{int16(r.Intn(65536) - 32768), int16(r.Intn(65536) - 32768)}
					q.mv[l] = mv{int16(int(p.mv[l].x) + r.Intn(11) - 5), int16(int(p.mv[l].y) + r.Intn(11) - 5)}
				}
				if i%3 == 0 {
					q.mv[0], q.mv[1] = q.mv[1], q.mv[0]
				}
				if got, want := differentMotion(&p, &q, pp, qp), task166ReferenceDifferentMotion(&p, &q, pp, qp); got != want {
					t.Fatalf("p=%+v q=%+v pp=%v qp=%v got=%v want=%v", p, q, pp, qp, got, want)
				}
			}
		}
	}
}
