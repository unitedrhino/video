package hevc

import "testing"

func TestTask166FillMVGrid(t *testing.T) {
	const stride = 19
	const height = 9
	size := stride * height
	m := mvInfo{mv: [2]mv{{-273, 181}, {75, -632}}, refIdx: [2]int8{1, 0}, pred: [2]bool{true, true}}
	poc := [2]int32{-462, 791}
	long := [2]bool{true, false}
	for _, rect := range [][4]int{{1, 1, 4, 2}, {2, 3, 8, 5}, {1, 2, 16, 4}, {7, 0, 16, 5}, {16, 7, 8, 6}, {2, 3, 8, 1}, {15, 7, 9, 8}} {
		d := ctuDecoder{
			s:       &sps{picWidthInLumaSamples: 4*stride - 1, picHeightInLumaSamples: 4*height - 1},
			mvWidth: stride, mvRecords: make([]colMotion, size), mvOwner: make([]uint32, size),
			refPOC: [2][]int32{{123, poc[0]}, {poc[1], -888}}, refLong: [2][]bool{{false, long[0]}, {long[1], true}},
		}
		x, y, w, h := rect[0], rect[1], rect[2], rect[3]
		d.setMV(x*4, y*4, w*4, h*4, m)
		for row := range height {
			for col := range stride {
				i := row*stride + col
				hit := row >= y && row < y+h && col >= x && col < x+w
				var wm mvInfo
				var wp [2]int32
				var wl [2]bool
				if hit {
					wm, wp, wl = m, poc, long
				}
				owner := d.mvOwner[i]
				var got colMotion
				if owner != 0 {
					got = d.mvRecords[owner-1]
				}
				if (owner != 0) != hit || got.info != wm || got.refPoc != wp || got.refLong != wl {
					t.Fatalf("rect=%v cell=%d,%d got=(%v,%v,%v,%v) want=(%v,%v,%v,%v)", rect, col, row, got.info, got.refPoc, got.refLong, owner != 0, wm, wp, wl, hit)
				}
				if hit && owner != uint32(y*stride+x+1) {
					t.Fatalf("unexpected owner %d", owner)
				}
			}
		}
	}
}
