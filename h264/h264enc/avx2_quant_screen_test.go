package h264enc

import (
	"math/rand"
	"testing"
)

func TestTask166QuantizeVector(t *testing.T) {
	rng := rand.New(rand.NewSource(166))
	for _, mode := range []int{qdqModeInter, qdqModeChroma, qdqModeIntra16, 2} {
		count := (mode >> 1) * (mode >> 1)
		for sample := 0; sample < 6000; sample++ {
			var base [16]quantT
			var qdat [qdatLen]uint16
			for i := range qdat {
				qdat[i] = uint16(rng.Uint32())
			}
			for i := range base {
				for j := range base[i].dq {
					base[i].dq[j] = int16(rng.Uint32())
					base[i].qv[j] = int16(rng.Uint32())
				}
				if sample%3 == 0 {
					clear(base[i].dq[1:])
				}
			}
			ref, got := base, base
			zmask := rng.Intn(1 << count)
			want := quantizeScalar(ref[:count], mode, qdat[:], zmask)
			result := quantize(got[:count], mode, qdat[:], zmask)
			if result != want || got != ref {
				t.Fatalf("mode=%d sample=%d zmask=%04x nonzero=%04x want=%04x arrays match=%t", mode, sample, zmask, result, want, got == ref)
			}
		}
	}
}
