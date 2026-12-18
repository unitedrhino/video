package h264enc

import (
	"math/rand"
	"testing"
)

func TestTask166ZeroQuantVector(t *testing.T) {
	rng := rand.New(rand.NewSource(6166))
	for _, count := range []int{4, 16} {
		for keepDC := range 2 {
			for sample := range 6000 {
				var blocks [16]quantT
				var thresholds [8]uint16
				for i := range thresholds {
					thresholds[i] = uint16(rng.Uint32())
				}
				want := 0
				for i := range count {
					for j := range blocks[i].dq {
						values := [4]int16{-32768, -1, 0, 32767}
						if sample%3 == 0 {
							blocks[i].dq[j] = values[rng.Intn(len(values))]
						} else {
							blocks[i].dq[j] = int16(rng.Uint32())
						}
					}
					if isZeroScalar(blocks[i].dq[:], keepDC, thresholds[:]) {
						want |= 1 << i
					}
				}
				if got, ok := tryZeroQuantBlocks(blocks[:count], count, thresholds[:], keepDC); ok && got != want {
					t.Fatalf("count=%d keepDC=%d trial=%d got=%04x want=%04x", count, keepDC, sample, got, want)
				}
			}
		}
	}
}
