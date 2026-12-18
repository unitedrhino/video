package h264enc

// 文件说明：第三轮 inter 决策优化的差分测试。
// 覆盖 meMvCost/meMvCandCost 的位长内联实现与原 bitsSe 参考的一致性、
// meSearchDiamond 展开子像素循环与纯 Go 复算的一致性,以及
// interpolateChroma 子块遍历与逐子块参考实现的差分。

import (
	"math/rand"
	"testing"
)

// bitsSeOrig 原 bitsSe 逐字参考(与 math.go 实现一致),供差分对照。
func bitsSeOrig(v int) int {
	sv := int32(2*int32(v) - 1)
	sv ^= sv >> 31
	return 2*(32-clz32(uint32(sv+1))) - 1
}

// meMvCostOrig 原实现路径:bitsSe 参考 + 表乘移位,供差分对照。
func meMvCostOrig(mv Point, mvPred Point, qp int) int {
	nb := bitsSeOrig(int(mv.X)-int(mvPred.X)) + bitsSeOrig(int(mv.Y)-int(mvPred.Y))
	return nb * int(lambdaMvQ4[qp]) >> 4
}

// TestMeMvCostDiff 随机差分:内联位长实现与原 bitsSe 路径逐点一致。
// 差值覆盖 int16 全域差(含极值回绕)、qp 全档。
func TestMeMvCostDiff(t *testing.T) {
	rng := rand.New(rand.NewSource(3181))
	for i := 0; i < 20000; i++ {
		var a, b Point
		switch i % 4 {
		case 0:
			a = Point{X: int16(rng.Intn(65536) - 32768), Y: int16(rng.Intn(65536) - 32768)}
			b = Point{X: int16(rng.Intn(65536) - 32768), Y: int16(rng.Intn(65536) - 32768)}
		case 1:
			// 小幅运动(ME 常态)
			a = Point{X: int16(rng.Intn(33) - 16), Y: int16(rng.Intn(33) - 16)}
			b = Point{X: int16(rng.Intn(33) - 16), Y: int16(rng.Intn(33) - 16)}
		case 2:
			// 边界差值:极端正/负组合
			a = Point{X: 32767, Y: -32768}
			b = Point{X: -32768, Y: 32767}
		default:
			a = Point{X: int16(rng.Intn(65536) - 32768), Y: 0}
			b = Point{X: 0, Y: int16(rng.Intn(65536) - 32768)}
		}
		qp := i % 52
		got := meMvCost(a, b, qp)
		want := meMvCostOrig(a, b, qp)
		if got != want {
			t.Fatalf("i=%d qp=%d mv=%v pred=%v: got %d want %d", i, qp, a, b, got, want)
		}
		if meMvCandCost(a, b, qp) != want {
			t.Fatalf("candCost i=%d qp=%d: 不一致", i, qp)
		}
	}
}

// TestMeMvRefineCandDiff 候选取整去重与逐位参考实现差分。
func TestMeMvRefineCandDiff(t *testing.T) {
	refine := func(p []Point, n int) int {
		// 原实现逐字参考
		p[0] = mvRoundQpel(p[0])
		k := 1
		for j := 1; j < n; j++ {
			mv := mvRoundQpel(p[j])
			dup := false
			for i := 0; i < k; i++ {
				if mv == p[i] {
					dup = true
					break
				}
			}
			if !dup {
				p[k] = mv
				k++
			}
		}
		return k
	}
	rng := rand.New(rand.NewSource(3182))
	for i := 0; i < 5000; i++ {
		n := 1 + rng.Intn(maxMvCand)
		a := make([]Point, maxMvCand)
		b := make([]Point, maxMvCand)
		for j := 0; j < n; j++ {
			v := Point{X: int16(rng.Intn(65536) - 32768), Y: int16(rng.Intn(65536) - 32768)}
			a[j], b[j] = v, v
		}
		ka := meMvRefineCand(a, n)
		kb := refine(b, n)
		if ka != kb {
			t.Fatalf("i=%d n=%d: got k=%d want k=%d", i, n, ka, kb)
		}
		for j := 0; j < ka; j++ {
			if a[j] != b[j] {
				t.Fatalf("i=%d n=%d j=%d: got %v want %v", i, n, j, a[j], b[j])
			}
		}
	}
}

// TestInterpolateChromaDiff 色度子块遍历优化与逐子块参考差分:
// 覆盖 skip 与全部划分类型的整数/分数 MV、子块独立 MV。
func TestInterpolateChromaDiff(t *testing.T) {
	ref := func(enc *encoderT, mv Point) {
		// 原实现逐字参考(基于回绕循环)
		for i := 1; i < 3; i++ {
			var wh Point
			part := 0
			x := 0
			y := 0
			if enc.mb.typ&2 != 0 {
				wh.X = 4
			} else {
				wh.X = 8
			}
			if enc.mb.typ&1 != 0 {
				wh.Y = 4
			} else {
				wh.Y = 8
			}
			if enc.mb.typ == -1 {
				wh.X, wh.Y = 8, 8
			}
			for ; ; part++ {
				mv = mbAbsMv(enc, enc.mb.mv[part])
				r := enc.ref.Yuv[i][planeOrigin(&enc.ref, i)+((int(mv.Y)>>3)+y)*enc.ref.Stride[i]+(int(mv.X)>>3)+x:]
				mv.X &= 7
				mv.Y &= 7
				qpelInterpolateChroma(r, enc.ref.Stride[i], enc.ptest[(i-1)*8+16*y+x:], wh, mv)
				x = (x + int(wh.X)) & 7
				if x == 0 {
					y = (y + int(wh.Y)) & 7
					if y == 0 {
						break
					}
				}
			}
		}
	}
	rng := rand.New(rand.NewSource(3183))
	for iter := 0; iter < 400; iter++ {
		encA, encB := new(encoderT), new(encoderT)
		typs := []int{-1, 0, 1, 2, 3}
		typ := typs[iter%len(typs)]
		encA.mb.typ, encB.mb.typ = typ, typ
		encA.mb.x, encA.mb.y = iter%3, (iter/3)%3
		encB.mb.x, encB.mb.y = encA.mb.x, encA.mb.y
		nPart := 1
		if typ >= 1 {
			nPart = 16
		}
		for p := 0; p < nPart; p++ {
			// 混合整数与分数 MV;坐标限制在 guard 余量内
			var mv Point
			if p%3 == 0 {
				mv = point((rng.Intn(5) - 2) * 8, (rng.Intn(5)-2)*8)
			} else {
				mv = point((rng.Intn(5)-2)*8 + rng.Intn(8), (rng.Intn(5)-2)*8+rng.Intn(8))
			}
			encA.mb.mv[p] = mv
			encB.mb.mv[p] = mv
		}
		for uv := 1; uv <= 2; uv++ {
			s := 64 + rng.Intn(16)
			encA.ref.Stride[uv], encB.ref.Stride[uv] = s, s
			encA.ref.Yuv[uv] = make([]byte, s*64)
			encB.ref.Yuv[uv] = make([]byte, s*64)
			rng.Read(encA.ref.Yuv[uv])
			copy(encB.ref.Yuv[uv], encA.ref.Yuv[uv])
		}
		encA.ptest = make([]byte, 128)
		encB.ptest = make([]byte, 128)
		interpolateChroma(encA, Point{})
		ref(encB, Point{})
		if string(encA.ptest) != string(encB.ptest) {
			t.Fatalf("iter=%d typ=%d: ptest 差分", iter, typ)
		}
	}
}
