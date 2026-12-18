package h264enc

import (
	"math/rand"
	"testing"
)

// TestSadBlockAsmMatchesGo 验证汇编快速路径与纯 Go 路径数值完全一致:
// 同一输入下 w=16 走 sadBlockAsm,与强制标量路径的结果逐项比对。
func TestSadBlockAsmMatchesGo(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	const stride = 32 + 16 // 行宽 16 + 余量
	a := make([]uint8, stride*20)
	b := make([]uint8, stride*20)
	for i := range a {
		a[i] = uint8(rng.Intn(256))
		b[i] = uint8(rng.Intn(256))
	}
	asm := sadBlockAsm(&a[0], stride, &b[0], stride, 16)
	// 纯 Go 逐像素复算(不经 sadBlock 的汇编分派)
	goSum := 0
	for r := 0; r < 16; r++ {
		for c := 0; c < 16; c++ {
			d := int(a[r*stride+c]) - int(b[r*stride+c])
			if d < 0 {
				d = -d
			}
			goSum += d
		}
	}
	if asm != goSum {
		t.Fatalf("SAD 汇编 %d != 纯 Go %d", asm, goSum)
	}
	// 奇数行距与非满行高度
	asm = sadBlockAsm(&a[3], 17, &b[5], 17, 9)
	goSum = 0
	for r := 0; r < 9; r++ {
		for c := 0; c < 16; c++ {
			d := int(a[3+r*17+c]) - int(b[5+r*17+c])
			if d < 0 {
				d = -d
			}
			goSum += d
		}
	}
	if asm != goSum {
		t.Fatalf("SAD 汇编(17 步距) %d != 纯 Go %d", asm, goSum)
	}
}

// TestSadWideAccumulation 验证宽化批次跨越半字累加溢出边界时仍保留完整像素和。
func TestSadWideAccumulation(t *testing.T) {
	rng := rand.New(rand.NewSource(166))
	for _, h := range []int{1, 7, 16, 127, 128, 129, 255, 256, 257} {
		a, b := make([]byte, 257*19+3), make([]byte, 257*23+5)
		for _, extreme := range []bool{false, true} {
			if extreme {
				for i := range a {
					a[i] = 255
				}
				clear(b)
			} else {
				rng.Read(a)
				rng.Read(b)
			}
			for _, width := range []int{8, 16} {
				want := 0
				for y := 0; y < h; y++ {
					for x := 0; x < width; x++ {
						d := int(a[3+y*19+x]) - int(b[5+y*23+x])
						if d < 0 {
							d = -d
						}
						want += d
					}
				}
				var got int
				if width == 8 {
					got = sadBlock8Asm(&a[3], 19, &b[5], 23, h)
				} else {
					got = sadBlockAsm(&a[3], 19, &b[5], 23, h)
				}
				if got != want {
					t.Fatalf("SAD %dx%d extreme=%t: got %d != Go %d", width, h, extreme, got, want)
				}
			}
		}
	}
}

// TestSadBlock8AsmMatchesGo 验证 8 宽汇编路径在随机像素、极值和不同行距下与标量结果一致。
func TestSadBlock8AsmMatchesGo(t *testing.T) {
	rng := rand.New(rand.NewSource(84))
	layouts := []struct{ aStride, bStride int }{{8, 9}, {13, 16}, {19, 11}}
	for _, layout := range layouts {
		a := make([]uint8, layout.aStride*16+10)
		b := make([]uint8, layout.bStride*16+10)
		for round := 0; round < 4; round++ {
			for i := range a {
				switch round {
				case 0:
					a[i] = uint8(rng.Intn(256))
				case 1:
					a[i] = 255
				case 2:
					a[i] = 0
				default:
					a[i] = uint8(i * 17)
				}
			}
			for i := range b {
				switch round {
				case 0:
					b[i] = uint8(rng.Intn(256))
				case 1:
					b[i] = 0
				case 2:
					b[i] = 255
				default:
					b[i] = uint8(i * 29)
				}
			}
			for h := 1; h <= 16; h++ {
				got := sadBlock8Asm(&a[1], uintptr(layout.aStride), &b[2], uintptr(layout.bStride), h)
				want := 0
				for y := 0; y < h; y++ {
					for x := 0; x < 8; x++ {
						d := int(a[1+y*layout.aStride+x]) - int(b[2+y*layout.bStride+x])
						if d < 0 {
							d = -d
						}
						want += d
					}
				}
				if got != want {
					t.Fatalf("SAD 8x%d stride=%d/%d round=%d: got %d != Go %d", h, layout.aStride, layout.bStride, round, got, want)
				}
			}
		}
	}
}
