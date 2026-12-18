package hevc

import (
	"fmt"
	"testing"
)

func TestIntegerBidirectionalPrediction(t *testing.T) {
	for _, n := range []int{4, 5, 8, 12, 16, 24, 28, 32, 48, 52, 64} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			s := &sps{bitDepthLuma: 8, bitDepthChroma: 8, picWidthInLumaSamples: 80,
				picHeightInLumaSamples: 40, chromaFormatIDC: 1, subWidthC: 2, subHeightC: 2}
			a, b, dst := newPicture(nil, s), newPicture(nil, s), newPicture(nil, s)
			d := ctuDecoder{s: s, p: &pps{}, sh: &sliceHeader{sliceType: sliceB}, pic: dst}
			d.refPics = [2][]*Picture{{a}, {b}}
			m := mvInfo{pred: [2]bool{true, true}, mv: [2]mv{{x: 8, y: -8}, {x: -8, y: 16}}}
			for i, pic := range []*Picture{a, b} {
				for j := range 3 {
					p, _ := pic.plane8(j)
					for k := range p {
						p[k] = uint8(k*(17+4*i) + i*7 + j*79)
					}
				}
			}
			bad := m
			bad.mv[0].x = 4
			if d.tryAverageIntegerPrediction(8, 8, n, 8, &bad) || d.tryAverageIntegerPrediction(0, 0, n, 8, &m) {
				t.Fatal("fractional or out-of-picture reference used a direct average")
			}
			d.p.weightedBipred = true
			if d.tryAverageIntegerPrediction(8, 8, n, 8, &m) {
				t.Fatal("weighted references used a direct average")
			}
			d.p.weightedBipred = false
			if !d.tryAverageIntegerPrediction(8, 8, n, 8, &m) {
				t.Fatal("valid references did not use the direct average")
			}
			for j := range 3 {
				scale := 1
				if j != 0 {
					scale = 2
				}
				p, stride := dst.plane8(j)
				ap, _ := a.plane8(j)
				bp, _ := b.plane8(j)
				for k, got := range p {
					x, y := k%stride, k/stride
					var want uint8
					if x >= 8/scale && x < (8+n)/scale && y >= 8/scale && y < 16/scale {
						av := ap[(y-2/scale)*stride+x+2/scale]
						bv := bp[(y+4/scale)*stride+x-2/scale]
						want = uint8(((int(av) << 6) + (int(bv) << 6) + 64) >> 7)
					}
					if got != want {
						t.Fatalf("plane=%d %d,%d got=%d want=%d", j, x, y, got, want)
					}
				}
			}
		})
	}
}
