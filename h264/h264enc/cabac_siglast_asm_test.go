package h264enc

import (
	"bytes"
	"math/rand"
	"testing"
)

func TestSigLastAsmMatchesLegacy(t *testing.T) {
	rng := rand.New(rand.NewSource(20261219))
	for iter := 0; iter < 50000; iter++ {
		count := 4
		if iter%3 != 0 {
			count = 15 + iter%2
		}
		last := rng.Intn(count)
		if rng.Intn(4) == 0 {
			last = count - 1
		}
		var sigMask uint16
		for i := 0; i <= last; i++ {
			p := 0.4
			if i == last {
				p = 1
			}
			if rng.Float64() < p {
				sigMask |= 1 << uint(i)
			}
		}
		if sigMask&(1<<uint(last)) == 0 {
			sigMask |= 1 << uint(last)
		}
		if iter%7 == 0 {
			sigMask = 0xffff >> uint(rng.Intn(16))
		}
		if iter%11 == 0 {
			sigMask = 1 << uint(last)
		}
		sigBase := rng.Intn(200)
		lastBase := rng.Intn(200)
		qp := rng.Intn(52)
		isI := iter%2 == 0
		var got, ref cabacEncoder
		got.Init(nil, isI, qp)
		ref.Init(nil, isI, qp)
		pre := 64
		if iter%5 == 0 {
			pre = rng.Intn(300)
		}
		for k := 0; k < pre; k++ {
			ctx := rng.Intn(460)
			bit := rng.Intn(100) < 30
			got.Decision(ctx, bit)
			ref.Decision(ctx, bit)
		}
		// sometimes leave outstanding via repeated 0xff-ish patterns
		if iter%13 == 0 {
			for k := 0; k < rng.Intn(5); k++ {
				got.outstanding++
				ref.outstanding++
			}
		}
		ref.writeSigLastBatchedLegacy(sigMask, last, count, sigBase, lastBase)
		got.writeSigLastBatched(sigMask, last, count, sigBase, lastBase)
		if !bytes.Equal(got.buf, ref.buf) || got.low != ref.low || got.rng != ref.rng || got.queue != ref.queue || got.outstanding != ref.outstanding || got.pos != ref.pos {
			t.Fatalf("iter %d mismatch sigMask=%#x last=%d count=%d bases=%d,%d got=% x ref=% x state low %d/%d rng %d/%d q %d/%d out %d/%d pos %d/%d",
				iter, sigMask, last, count, sigBase, lastBase, got.buf, ref.buf, got.low, ref.low, got.rng, ref.rng, got.queue, ref.queue, got.outstanding, ref.outstanding, got.pos, ref.pos)
		}
		for i := range got.state {
			if got.state[i] != ref.state[i] {
				t.Fatalf("iter %d state[%d] mismatch %d %d", iter, i, got.state[i], ref.state[i])
			}
		}
	}
}

func benchSigLast(b *testing.B, legacy bool) {
	masks := []uint16{0x9555, 0x1111, 0xffff, 0x8001, 0x5555}
	var c cabacEncoder
	c.Init(nil, false, 27)
	for i := 0; i < b.N; i++ {
		if len(c.buf) > 1<<20 {
			c.buf = c.buf[:0]
			c.pos = 0
		}
		m := masks[i%len(masks)]
		last := 15
		if i&1 == 0 {
			last = 9
			m &= 0x3ff
			m |= 1 << 9
		}
		if legacy {
			c.writeSigLastBatchedLegacy(m, last, 16, 134, 195)
		} else {
			c.writeSigLastBatched(m, last, 16, 134, 195)
		}
	}
}
func BenchmarkSigLastLegacy2(b *testing.B) { benchSigLast(b, true) }
func BenchmarkSigLastAsm2(b *testing.B)    { benchSigLast(b, false) }
