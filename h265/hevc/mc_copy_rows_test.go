// 文件说明：固定宽整像素预测复制逐值回归及边界哨兵。
package hevc

import (
	"bytes"
	"math/rand"
	"testing"
)

// TestTask166CopyIntegerRows 验证每行真实宽度、不同步距与非向量尾部。
func TestTask166CopyIntegerRows(t *testing.T) {
	rng := rand.New(rand.NewSource(166))
	for _, w := range []int{1, 4, 8, 12, 16, 24, 32, 48, 64} {
		for _, h := range []int{1, 3, 8, 16, 32, 64} {
			for i := 0; i < 8; i++ {
				ds, ss := w+rng.Intn(65), w+rng.Intn(65)
				a := make([]byte, (h-1)*ss+w)
				b := make([]byte, (h-1)*ds+w+3)
				rng.Read(a)
				rng.Read(b)
				want := bytes.Clone(b)
				for y := 0; y < h; y++ {
					copy(want[y*ds:y*ds+w], a[y*ss:y*ss+w])
				}
				copyIntegerPredictionRows(b, a, ds, ss, w, h)
				if !bytes.Equal(b, want) {
					t.Fatalf("w=%d h=%d stride=%d/%d", w, h, ss, ds)
				}
			}
		}
	}
}
