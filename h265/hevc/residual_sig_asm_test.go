package hevc

import (
	"math/rand"
	"testing"
	"unsafe"
)

func sigFlagsLegacyTest(c *cabac, ctxRow *[16]uint8, sigBits uint16, start int, infer bool) uint16 {
	if start < 0 {
		return sigBits
	}
	state0 := unsafe.Pointer(&c.state[0])
	low, crng := c.low, c.rng
	for k := start; k >= 0; k-- {
		if k == 0 && infer && sigBits&^1 == 0 {
			sigBits |= 1
			continue
		}
		sp := (*uint8)(unsafe.Add(state0, ctxRow[k]))
		s := *sp
		next := binNext[crng>>6&3][s]
		lps := next & 0xff
		rr := crng - lps
		mask := uint32(int32(rr<<(cabacBits+1)-low) >> 31)
		low -= rr << (cabacBits + 1) & mask
		crng = rr + (lps-rr)&mask
		*sp = uint8(next >> (8 + mask&7) & 0x7f)
		shift := renormShift[crng&511]
		crng <<= shift
		low <<= shift
		if low&cabacMask == 0 {
			c.low = low
			c.refillShifted()
			low = c.low
		}
		bin := uint32(int32(s)^int32(mask)) & 1
		sigBits |= uint16(bin) << uint(k)
	}
	c.low, c.rng = low, crng
	return sigBits
}

// TestSigFlagsAsmDiff 对 sig_coeff_flag 汇编内核与 Go 参考做随机差分。
func TestSigFlagsAsmDiff(t *testing.T) {
	rng := rand.New(rand.NewSource(20261219))
	for iter := 0; iter < 100000; iter++ {
		n := rng.Intn(40)
		if iter%5 == 0 {
			n = 0
		}
		data := make([]byte, n)
		for i := range data {
			data[i] = byte(rng.Intn(256))
		}
		var got, ref cabac
		if err := got.init(data, 0); err != nil {
			got.low = uint32(rng.Intn(1 << 24))
			got.rng = 2 + uint32(rng.Intn(510))
			got.pos = 0
		}
		ref = got
		got.initContexts(27, sliceB, true)
		ref.initContexts(27, sliceB, true)
		var row [16]uint8
		for i := range row {
			row[i] = uint8(rng.Intn(nContexts))
		}
		start := rng.Intn(16)
		if rng.Intn(8) == 0 {
			start = -1
		}
		sig := uint16(rng.Intn(65536))
		infer := rng.Intn(2) == 0
		want := sigFlagsLegacyTest(&ref, &row, sig, start, infer)
		gotSig := decodeSigCoeffFlags(&got, &row, sig, start, infer)
		if gotSig != want || got.low != ref.low || got.rng != ref.rng || got.pos != ref.pos {
			t.Fatalf("iter %d n=%d start=%d infer=%v sig=%#x: got sig=%#x low=%d rng=%d pos=%d want sig=%#x low=%d rng=%d pos=%d",
				iter, n, start, infer, sig, gotSig, got.low, got.rng, got.pos, want, ref.low, ref.rng, ref.pos)
		}
		for i := range got.state {
			if got.state[i] != ref.state[i] {
				t.Fatalf("iter %d state[%d] got %d want %d", iter, i, got.state[i], ref.state[i])
			}
		}
	}
}
