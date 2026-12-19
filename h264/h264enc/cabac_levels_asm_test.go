package h264enc

import (
	"bytes"
	"math/rand"
	"testing"
)

func TestLevelsAsmMatchesLegacy(t *testing.T) {
	rng := rand.New(rand.NewSource(20261220))
	for iter := 0; iter < 30000; iter++ {
		n := 1 + rng.Intn(16)
		coeffs := make([]int16, n)
		for i := range coeffs {
			switch iter % 5 {
			case 0:
				v := 1 + rng.Intn(15)
				if rng.Intn(2) == 0 {
					v = -v
				}
				coeffs[i] = int16(v)
			case 1:
				vals := []int16{-32768, -512, -16, -15, -2, -1, 1, 2, 14, 15, 16, 511, 32767}
				coeffs[i] = vals[rng.Intn(len(vals))]
			default:
				v := 1 + rng.Intn(40)
				if rng.Intn(2) == 0 {
					v = -v
				}
				coeffs[i] = int16(v)
			}
		}
		levelBase := 200 + rng.Intn(60)
		qp := rng.Intn(52)
		isI := iter%2 == 0
		var got, ref cabacEncoder
		got.Init(nil, isI, qp)
		ref.Init(nil, isI, qp)
		pre := 64
		if iter%5 == 0 {
			pre = rng.Intn(200)
		}
		for k := 0; k < pre; k++ {
			ctx := rng.Intn(460)
			bit := rng.Intn(100) < 35
			got.Decision(ctx, bit)
			ref.Decision(ctx, bit)
		}
		ref.writeLevelsBatchedLegacy(coeffs, levelBase)
		got.writeLevelsBatched(coeffs, levelBase)
		if !bytes.Equal(got.buf, ref.buf) || got.low != ref.low || got.rng != ref.rng || got.queue != ref.queue || got.outstanding != ref.outstanding || got.pos != ref.pos {
			t.Fatalf("iter %d mismatch coeffs=%v base=%d got=% x ref=% x low %d/%d rng %d/%d q %d/%d out %d/%d pos %d/%d",
				iter, coeffs, levelBase, got.buf, ref.buf, got.low, ref.low, got.rng, ref.rng, got.queue, ref.queue, got.outstanding, ref.outstanding, got.pos, ref.pos)
		}
		for i := range got.state {
			if got.state[i] != ref.state[i] {
				t.Fatalf("iter %d state[%d] mismatch %d %d", iter, i, got.state[i], ref.state[i])
			}
		}
	}
}
