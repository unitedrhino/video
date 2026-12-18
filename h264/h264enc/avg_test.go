package h264enc

import (
	"math/rand"
	"runtime"
	"testing"
)

// TestAvgRowsAsmMatchesGo 验证 PAVGB 行平均与纯 Go (a+b+1)>>1 一致。
func TestAvgRowsAsmMatchesGo(t *testing.T) {
	if runtime.GOARCH != "amd64" {
		t.Skip("汇编路径仅 amd64")
	}
	rng := rand.New(rand.NewSource(3))
	const h, stride = 8, 24
	a := make([]uint8, stride*h+16)
	b := make([]uint8, stride*h+16)
	dst := make([]uint8, 16*h)
	for i := range a {
		a[i] = uint8(rng.Intn(256))
		b[i] = uint8(rng.Intn(256))
	}
	avgRowsAsm(&a[0], &b[0], &dst[0], h, stride, stride)
	for y := 0; y < h; y++ {
		for x := 0; x < 16; x++ {
			want := uint8((uint32(a[y*stride+x]) + uint32(b[y*stride+x]) + 1) >> 1)
			if dst[y*16+x] != want {
				t.Fatalf("avg[%d,%d]: asm %d != go %d", y, x, dst[y*16+x], want)
			}
		}
	}
	t.Log("avg asm OK")
}
