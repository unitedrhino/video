// 文件说明：去块滤波计划直接读取与原始索引实现的位精确对照。
package hevc

import (
	"math/rand"
	"testing"
)

func task166ReferenceLumaPlan[P pixel](plane []P, base, line, step int, beta, tc int32) lumaPlan {
	at := func(l, i int) int32 {
		return int32(plane[base+l*line+i*step])
	}

	dp0 := absI32(at(0, -3) - 2*at(0, -2) + at(0, -1))
	dq0 := absI32(at(0, 2) - 2*at(0, 1) + at(0, 0))
	dp3 := absI32(at(3, -3) - 2*at(3, -2) + at(3, -1))
	dq3 := absI32(at(3, 2) - 2*at(3, 1) + at(3, 0))

	dp, dq := dp0+dp3, dq0+dq3
	if dp+dq >= beta {
		return lumaPlan{}
	}

	strong := func(l int, d2 int32) bool {
		return 2*d2 < beta>>2 &&
			absI32(at(l, -4)-at(l, -1))+absI32(at(l, 0)-at(l, 3)) < beta>>3 &&
			absI32(at(l, -1)-at(l, 0)) < (5*tc+1)>>1
	}

	if strong(0, dp0+dq0) && strong(3, dp3+dq3) {
		return lumaPlan{tc: tc, mode: lumaStrong}
	}

	pl := lumaPlan{tc: tc, mode: lumaNormal}

	if dp < (beta+beta>>1)>>3 {
		pl.nDp = 1
	}

	if dq < (beta+beta>>1)>>3 {
		pl.nDq = 1
	}

	return pl
}

func TestTask166DirectLumaPlan(t *testing.T) {
	r := rand.New(rand.NewSource(166))
	for _, step := range []int{1, 9, 32, 64, 128, 257} {
		line := 1
		if step == 1 {
			line = 64
		}
		base := 4 * step
		size := base + 3*line + 3*step + 1
		p8 := make([]uint8, size)
		p16 := make([]uint16, size)
		for j := 0; j < 12000; j++ {
			for i := range p8 {
				if j%3 == 0 {
					p8[i] = uint8(100 + r.Intn(8))
					p16[i] = uint16(300 + r.Intn(32))
				} else {
					p8[i] = uint8(r.Intn(256))
					p16[i] = uint16(r.Intn(1024))
				}
			}
			beta := int32(r.Intn(65))
			tc := int32(r.Intn(25))
			if a, b := deblockLumaPlan(p8, base, line, step, beta, tc), task166ReferenceLumaPlan(p8, base, line, step, beta, tc); a != b {
				t.Fatalf("uint8 step=%d iteration=%d got=%+v want=%+v", step, j, a, b)
			}
			if a, b := deblockLumaPlan(p16, base, line, step, beta*4, tc*4), task166ReferenceLumaPlan(p16, base, line, step, beta*4, tc*4); a != b {
				t.Fatalf("uint16 step=%d iteration=%d got=%+v want=%+v", step, j, a, b)
			}
		}
	}
}
