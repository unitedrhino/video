package h264enc

import (
	"math/rand"
	"testing"
)

// TestTransformAdd4x4MatchesScalar 对随机/极端残差与预测值逐字节比对内核输出。
func TestTransformAdd4x4MatchesScalar(t *testing.T) {
	rng := rand.New(rand.NewSource(12345))
	for iter := 0; iter < 5000; iter++ {
		var dq [16]int16
		for i := range dq {
			switch iter % 4 {
			case 0:
				dq[i] = int16(rng.Intn(65536) - 32768)
			case 1:
				vals := []int16{-32768, -32767, -257, -256, -255, -1, 0, 1, 254, 255, 256, 32767}
				dq[i] = vals[rng.Intn(len(vals))]
			default:
				dq[i] = int16(rng.Intn(1023) - 511)
			}
		}
		var pred [64]uint8
		for i := range pred {
			pred[i] = uint8(rng.Intn(256))
		}
		const stride = 20
		gbuf := make([]uint8, 4*stride)
		wbuf := make([]uint8, 4*stride)
		for i := range gbuf {
			gbuf[i] = 0x5A
			wbuf[i] = 0x5A
		}
		transformAdd4x4(&gbuf[0], stride, &pred[0], &dq)
		for j := 0; j < 4; j++ {
			for k := 0; k < 4; k++ {
				v := int(dq[j*4+k]) + int(pred[j*16+k])
				wbuf[j*stride+k] = uint8(min(max(v, 0), 255))
			}
		}
		for i := range gbuf {
			if gbuf[i] != wbuf[i] {
				t.Fatalf("iter=%d byte %d got=%d want=%d dq=%v predrow=%v", iter, i, gbuf[i], wbuf[i], dq, pred[:16])
			}
		}
	}
}
