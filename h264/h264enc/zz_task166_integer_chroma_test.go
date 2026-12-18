// 文件说明：整色度像素skip直接参考与原暂存预测的随机、边缘和行距对照。
package h264enc

import (
	"math/rand"
	"testing"
)

// TestTask166IntegerChromaSkipReference 验证参考偏移、阈值判定及重建块像素与原预测相同。
func TestTask166IntegerChromaSkipReference(t *testing.T) {
	rng := rand.New(rand.NewSource(166))
	for j := 0; j < 5000; j++ {
		enc := new(encoderT)
		enc.mb.x = j % 4
		enc.mb.y = (j / 4) % 4
		enc.mb.typ = -1
		enc.ptest = make([]byte, 128)
		mv := point((j%9-1)*8, ((j/9)%9-1)*8)
		enc.mb.mv[0] = mvSub(mv, point(enc.mb.x*64, enc.mb.y*64))
		for uv := 1; uv <= 2; uv++ {
			is, rs := 32+rng.Intn(8), 56+rng.Intn(16)
			enc.inp.Stride[uv] = is
			enc.ref.Stride[uv] = rs
			enc.inp.Yuv[uv] = make([]byte, is*32)
			enc.ref.Yuv[uv] = make([]byte, rs*56)
			rng.Read(enc.inp.Yuv[uv])
			rng.Read(enc.ref.Yuv[uv])
		}
		interpolateChroma(enc, mv)
		sads := [2]int{}
		for uv := 1; uv <= 2; uv++ {
			sads[uv-1] = sadMbUnlaignWh(mbInputChroma(enc, uv), enc.inp.Stride[uv], enc.ptest[(uv-1)*8:], Point{X: 8, Y: 8})
		}
		threshold := max(sads[0], sads[1]) + j%3 - 1
		offs, ok := integerChromaSkipReference(enc, mv, threshold)
		want := sads[0] < threshold && sads[1] < threshold
		if ok != want {
			t.Fatalf("iteration=%d got=%t want=%t sads=%v threshold=%d", j, ok, want, sads, threshold)
		}
		if ok {
			for uv := 1; uv <= 2; uv++ {
				rs := enc.ref.Stride[uv]
				out := make([]byte, 8*11)
				copy8x8S(out, 11, enc.ref.Yuv[uv][offs[uv-1]:], rs)
				for y := 0; y < 8; y++ {
					for x := 0; x < 8; x++ {
						if out[y*11+x] != enc.ptest[(uv-1)*8+y*16+x] {
							t.Fatalf("iteration=%d plane=%d pos=%d,%d", j, uv, x, y)
						}
					}
				}
			}
		}
	}
}
