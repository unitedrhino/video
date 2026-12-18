package h264enc

import (
	"math/rand"
	"runtime"
	"testing"
)

// TestHpelAsmMatchesGo 验证水平/垂直半像素汇编行函数与纯 Go 滤波
// 数值完全一致(随机数据 + 全值域极值)。
func TestHpelAsmMatchesGo(t *testing.T) {
	if runtime.GOARCH != "amd64" {
		t.Skip("汇编路径仅 amd64")
	}
	rng := rand.New(rand.NewSource(7))
	const w = 16
	// 水平:行窗口 21 字节(前 2 + 16 + 后 3,与 pixel.go 的 rs-2..rs+w+3 一致)
	row := make([]uint8, w+5)
	got := make([]uint8, w)
	want := make([]uint8, w)
	for round := 0; round < 4; round++ {
		for i := range row {
			switch round {
			case 0:
				row[i] = uint8(rng.Intn(256))
			case 1:
				row[i] = 255
			case 2:
				row[i] = 0
			default:
				row[i] = uint8(i * 17)
			}
		}
		hpelHorRowAsm(&row[0], &got[0])
		for x := 0; x < w; x++ {
			want[x] = byteclip((hpelLpf(row, 2+x-2, 1) + 16) >> 5)
		}
		for x := 0; x < w; x++ {
			if got[x] != want[x] {
				t.Fatalf("hor[%d]: asm %d != go %d (round %d)", x, got[x], want[x], round)
			}
		}
	}
	// 垂直:6 行各 16 字节
	rows := make([]uint8, 6*w)
	for round := 0; round < 4; round++ {
		for i := range rows {
			switch round {
			case 0:
				rows[i] = uint8(rng.Intn(256))
			case 1:
				rows[i] = 255
			case 2:
				rows[i] = 0
			default:
				rows[i] = uint8(i * 13)
			}
		}
		var rp [6]*uint8
		for i := 0; i < 6; i++ {
			rp[i] = &rows[i*w]
		}
		hpelVerRowAsm(rp[0], rp[1], rp[2], rp[3], rp[4], rp[5], &got[0])
		for x := 0; x < w; x++ {
			want[x] = byteclip((int(rows[0*w+x]) - 5*int(rows[1*w+x]) + 20*int(rows[2*w+x]) +
				20*int(rows[3*w+x]) - 5*int(rows[4*w+x]) + int(rows[5*w+x]) + 16) >> 5)
		}
		for x := 0; x < w; x++ {
			if got[x] != want[x] {
				t.Fatalf("ver[%d]: asm %d != go %d (round %d)", x, got[x], want[x], round)
			}
		}
	}
}

// TestHpelRawRowMatchesGo 验证未舍入水平六抽头行的汇编与纯 Go 结果一致。
func TestHpelRawRowMatchesGo(t *testing.T) {
	rng := rand.New(rand.NewSource(17))
	row := make([]uint8, 21)
	got := make([]int16, 16)
	for round := 0; round < 4; round++ {
		for i := range row {
			switch round {
			case 0:
				row[i] = uint8(rng.Intn(256))
			case 1:
				row[i] = 255
			case 2:
				row[i] = 0
			default:
				row[i] = uint8(i * 17)
			}
		}
		hpelHorRowRawAsm(&row[0], &got[0])
		for x := range got {
			want := int16(int(row[x]) + int(row[x+5]) -
				5*(int(row[x+1])+int(row[x+4])) +
				20*(int(row[x+2])+int(row[x+3])))
			if got[x] != want {
				t.Fatalf("raw[%d]: got %d != Go %d (round %d)", x, got[x], want, round)
			}
		}
	}
}

// TestHpelLpfDiagMatchesGo 验证对角半像素整块插值与逐像素六抽头参考一致。
func TestHpelLpfDiagMatchesGo(t *testing.T) {
	rng := rand.New(rand.NewSource(23))
	const stride = 64
	const off = 32*stride + 32
	buf := make([]uint8, stride*64)
	coeff := [6]int{1, -5, 20, 20, -5, 1}
	blocks := []struct{ w, h int }{{16, 16}, {16, 8}, {8, 16}, {8, 8}, {4, 8}, {8, 4}}
	for round := 0; round < 4; round++ {
		for i := range buf {
			switch round {
			case 0:
				buf[i] = uint8(rng.Intn(256))
			case 1:
				buf[i] = 255
			case 2:
				buf[i] = 0
			default:
				buf[i] = uint8((i*73 + i/stride*19) % 256)
			}
		}
		for _, block := range blocks {
			got := make([]uint8, block.h*16)
			hpelLpfDiag(buf, off, stride, got, block.w, block.h)
			for y := 0; y < block.h; y++ {
				for x := 0; x < block.w; x++ {
					sum := 0
					for k, c := range coeff {
						r := off + (y+k-2)*stride + x - 2
						half := int(buf[r]) - 5*int(buf[r+1]) + 20*int(buf[r+2]) +
							20*int(buf[r+3]) - 5*int(buf[r+4]) + int(buf[r+5])
						sum += c * half
					}
					want := byteclip((sum + 512) >> 10)
					if got[y*16+x] != want {
						t.Fatalf("diag[%d,%d] size=%dx%d: got %d != Go %d (round %d)",
							x, y, block.w, block.h, got[y*16+x], want, round)
					}
				}
			}
		}
	}
}

// TestHpelDiagMatchesGo 验证 diagRow8(当前构建下的 SIMD 或纯 Go 路径)
// 与标量 6 抽头滤波数值完全一致(随机 + 极值 + 符号域)。
func TestHpelDiagMatchesGo(t *testing.T) {
	const w = 8
	rng := rand.New(rand.NewSource(11))
	var rows [6][]int16
	for r := range rows {
		rows[r] = make([]int16, w)
	}
	got := make([]uint8, w)
	want := make([]uint8, w)
	for round := 0; round < 5; round++ {
		for r := range rows {
			for i := range rows[r] {
				switch round {
				case 0:
					rows[r][i] = int16(rng.Intn(65536) - 32768)
				case 1:
					rows[r][i] = 13260
				case 2:
					rows[r][i] = -13260
				case 3:
					rows[r][i] = int16(i*1333 - 5000)
				default:
					rows[r][i] = 0
				}
			}
		}
		diagRow8(rows[0], rows[1], rows[2], rows[3], rows[4], rows[5], got)
		for x := 0; x < w; x++ {
			half := int(rows[0][x]) - 5*int(rows[1][x]) + 20*int(rows[2][x]) +
				20*int(rows[3][x]) - 5*int(rows[4][x]) + int(rows[5][x])
			want[x] = byteclip((half + 512) >> 10)
		}
		for x := 0; x < w; x++ {
			if got[x] != want[x] {
				t.Fatalf("diag[%d]: asm %d != go %d (round %d half=%d)", x, got[x], want[x], round,
					int(rows[0][x])-5*int(rows[1][x])+20*int(rows[2][x])+20*int(rows[3][x])-5*int(rows[4][x])+int(rows[5][x]))
			}
		}
	}
}

// TestChromaInterpolationPhases 验证色度各相位与四邻加权公式一致，且不覆盖目标块外的像素。
func TestChromaInterpolationPhases(t *testing.T) {
	rng := rand.New(rand.NewSource(166))
	for _, stride := range []int{9, 16, 37} {
		for _, width := range []int{4, 8} {
			for _, height := range []int{1, 2, 3, 4, 5, 6, 7, 8} {
				for dy := 0; dy < 8; dy++ {
					for dx := 0; dx < 8; dx++ {
						for trial := 0; trial < 50; trial++ {
							// 最后一行只保留右邻像素，避免向量路径依赖行尾填充。
							src := make([]byte, height*stride+width+1)
							for i := range src {
								switch trial {
								case 0:
									src[i] = 0
								case 1:
									src[i] = 255
								default:
									src[i] = byte(rng.Intn(256))
								}
							}
							got, want := make([]byte, 16*height), make([]byte, 16*height)
							for i := range got {
								got[i], want[i] = 0x5a, 0x5a
							}
							for y := 0; y < height; y++ {
								for x := 0; x < width; x++ {
									a, b := (8-dx)*(8-dy), dx*(8-dy)
									c, d := (8-dx)*dy, dx*dy
									want[y*16+x] = byte((a*int(src[y*stride+x]) + b*int(src[y*stride+x+1]) + c*int(src[(y+1)*stride+x]) + d*int(src[(y+1)*stride+x+1]) + 32) >> 6)
								}
							}
							qpelInterpolateChroma(src, stride, got, Point{X: int16(width), Y: int16(height)}, Point{X: int16(dx), Y: int16(dy)})
							for i := range got {
								if got[i] != want[i] {
									t.Fatalf("stride=%d size=%dx%d phase=%d,%d trial=%d offset=%d got=%d want=%d", stride, width, height, dx, dy, trial, i, got[i], want[i])
								}
							}
						}
					}
				}
			}
		}
	}
}
