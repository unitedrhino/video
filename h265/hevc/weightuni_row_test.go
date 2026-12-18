// 文件说明：验证加权预测向量行的取整、饱和、尾部和输出边界。
package hevc

import (
	"math/rand/v2"
	"testing"
)

// TestWeightUniRowMatchesScalar 使用不同尺寸、符号和量化参数验证 8 位加权预测。
func TestWeightUniRowMatchesScalar(t *testing.T) {
	rng := rand.New(rand.NewPCG(20261218, 179))
	for round := 0; round < 6000; round++ {
		width := 1 + rng.IntN(65)
		weight := rng.IntN(511) - 255
		shift := 1 + rng.IntN(14)
		offset := rng.IntN(511) - 255
		src := make([]int16, width)
		dst := make([]byte, width+8)
		for i := range src {
			src[i] = int16(rng.Uint32())
		}
		for i := range dst {
			dst[i] = 0xa5
		}
		weightUniRowSIMD8(src, dst[:width], weight, shift, offset, 255)
		for i, sample := range src {
			want := ((int32(sample)*int32(weight) + 1<<uint(shift-1)) >> uint(shift)) + int32(offset)
			if want < 0 {
				want = 0
			} else if want > 255 {
				want = 255
			}
			if dst[i] != uint8(want) {
				t.Fatalf("轮次=%d 宽度=%d 像素=%d 权重=%d shift=%d offset=%d: got=%d want=%d", round, width, i, weight, shift, offset, dst[i], want)
			}
		}
		for i := width; i < len(dst); i++ {
			if dst[i] != 0xa5 {
				t.Fatalf("轮次=%d 宽度=%d：越界写入索引 %d", round, width, i)
			}
		}
	}
}
