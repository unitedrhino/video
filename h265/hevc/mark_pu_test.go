// 文件说明：校验清零后非重叠预测块的边界及 intra 标志与旧逐格写法完全一致。
package hevc

import (
	"math/rand/v2"
	"testing"
)

// TestTask166MarkPUNonoverlap 模拟逐帧清零、不同合法分块和裁剪边缘的原标志写入。
func TestTask166MarkPUNonoverlap(t *testing.T) {
	const stride, height = 31, 25
	rng := rand.New(rand.NewPCG(166, 32))
	d := ctuDecoder{s: &sps{picWidthInLumaSamples: 4*stride - 1, picHeightInLumaSamples: 4*height - 1}, mvWidth: stride, blk: make([]blockInfo, stride*height)}
	for frame := range 16 {
		clear(d.blk)
		want := make([]blockInfo, len(d.blk))
		for i := range d.blk {
			d.blk[i] = blockInfo{cbf: rng.IntN(2) == 0, tuV: rng.IntN(2) == 0, tuH: rng.IntN(2) == 0}
			want[i] = d.blk[i]
		}
		for y := 0; y < height; y += 8 {
			for x := 0; x < stride; x += 8 {
				step := 8 >> uint((x/8+y/8+frame)%4)
				for yy := y; yy < min(y+8, height); yy += step {
					for xx := x; xx < min(x+8, stride); xx += step {
						intra := rng.IntN(3) == 0
						d.markPU(xx*4, yy*4, step*4, step*4, intra)
						for row := yy; row < min(yy+step, height); row++ {
							for col := xx; col < min(xx+step, stride); col++ {
								b := &want[row*stride+col]
								b.intra = intra
								if row == yy {
									b.puH = true
								}
								if col == xx {
									b.puV = true
								}
							}
						}
					}
				}
			}
		}
		for i, b := range want {
			if d.blk[i] != b {
				t.Fatalf("frame=%d cell=%d got=%+v want=%+v", frame, i, d.blk[i], b)
			}
		}
	}
}
