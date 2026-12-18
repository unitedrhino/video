// 文件说明：使用独立逐格参照验证共享 PU 运动记录、边界强度及跨帧清理。
package hevc

import (
	"math/rand/v2"
	"testing"
)

// TestTask166MVOwnerGridReference 覆盖不相交 PU、不同尺寸边界、有效性和 collocated 采样。
func TestTask166MVOwnerGridReference(t *testing.T) {
	const stride, height = 33, 27
	const n = stride * height
	rng := rand.New(rand.NewPCG(166, 4))
	d := ctuDecoder{s: &sps{picWidthInLumaSamples: 4 * stride, picHeightInLumaSamples: 4 * height}, mvWidth: stride, mvRecords: make([]colMotion, n), mvOwner: make([]uint32, n), blk: make([]blockInfo, n), refPOC: [2][]int32{{-2, -4}, {2, 4}}, refLong: [2][]bool{{true, false}, {false, true}}}
	d.pic = &Picture{Width: 4 * stride, Height: 4 * height, ColW: (4*stride + 15) / 16, Col: make([]colMotion, ((4*stride+15)/16)*((4*height+15)/16))}
	for frame := range 8 {
		clear(d.mvOwner)
		clear(d.blk)
		clear(d.pic.Col)
		want := make([]colMotion, n)
		valid := make([]bool, n)
		for y := 0; y < height; y += 8 {
			for x := 0; x < stride; x += 8 {
				step := 8 >> uint((x/8+y/8+frame)%3)
				for yy := y; yy < min(y+8, height); yy += step {
					for xx := x; xx < min(x+8, stride); xx += step {
						w, h := min(step, stride-xx), min(step, height-yy)
						intra := rng.IntN(5) == 0
						m := mvInfo{mv: [2]mv{{int16(rng.Uint32()), int16(rng.Uint32())}, {int16(rng.Uint32()), int16(rng.Uint32())}}, refIdx: [2]int8{int8(rng.IntN(2)), int8(rng.IntN(2))}, pred: [2]bool{true, rng.IntN(2) == 0}}
						var record colMotion
						record.info = m
						for l := range 2 {
							if m.pred[l] {
								record.refPoc[l] = d.refPOC[l][m.refIdx[l]]
								record.refLong[l] = d.refLong[l][m.refIdx[l]]
							}
						}
						if !intra {
							d.setMV(xx*4, yy*4, w*4, h*4, m)
						}
						for r := yy; r < yy+h; r++ {
							for c := xx; c < xx+w; c++ {
								i := r*stride + c
								d.blk[i] = blockInfo{intra: intra, cbf: rng.IntN(2) == 0, tuV: rng.IntN(2) == 0, tuH: rng.IntN(2) == 0, puV: c == xx, puH: r == yy}
								if !intra {
									valid[i] = true
									want[i] = record
								}
							}
						}
					}
				}
			}
		}
		for i, v := range valid {
			owner := d.mvOwner[i]
			if (owner != 0) != v {
				t.Fatalf("frame=%d cell=%d validity", frame, i)
			}
			if v && d.mvRecords[owner-1] != want[i] {
				t.Fatalf("frame=%d cell=%d motion", frame, i)
			}
		}
		referenceBS := func(pi, qi int, vertical bool) int {
			p, q := d.blk[pi], d.blk[qi]
			tu, pu := q.tuV, q.puV
			if !vertical {
				tu, pu = q.tuH, q.puH
			}
			if !tu && !pu {
				return 0
			}
			if p.intra || q.intra {
				return 2
			}
			if tu && (p.cbf || q.cbf) {
				return 1
			}
			if !valid[pi] || !valid[qi] || differentMotion(&want[pi].info, &want[qi].info, want[pi].refPoc, want[qi].refPoc) {
				return 1
			}
			return 0
		}
		for y := 0; y < height; y++ {
			for x := 0; x < stride; x++ {
				i := y*stride + x
				if x > 0 {
					if got, expected := d.boundaryStrength(x*4-1, y*4, x*4, y*4, true), referenceBS(i-1, i, true); got != expected {
						t.Fatalf("vertical frame=%d %d,%d got=%d want=%d", frame, x, y, got, expected)
					}
				}
				if y > 0 {
					if got, expected := d.boundaryStrength(x*4, y*4-1, x*4, y*4, false), referenceBS(i-stride, i, false); got != expected {
						t.Fatalf("horizontal frame=%d %d,%d got=%d want=%d", frame, x, y, got, expected)
					}
				}
			}
		}
		d.storeColMotion()
		for y := 0; y < height; y += 4 {
			for x := 0; x < stride; x += 4 {
				i := y*stride + x
				expected := want[i]
				if !valid[i] {
					expected = colMotion{intra: true}
				}
				if got := d.pic.Col[d.pic.colIndex(x*4, y*4)]; got != expected {
					t.Fatalf("collocated frame=%d %d,%d got=%+v want=%+v", frame, x, y, got, expected)
				}
			}
		}
	}
}
