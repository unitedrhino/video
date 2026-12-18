// 文件说明：校验宏块批处理和成组重建与标量实现一致。
package h264enc

import (
	"math/rand/v2"
	"testing"
)

// TestResidualMacroblockMatchesScalar 校验独立行距、非对齐输入及零残差系数。
func TestResidualMacroblockMatchesScalar(t *testing.T) {
	r := rand.New(rand.NewPCG(166, 16))
	for _, stride := range []int{16, 19, 37, 1920} {
		for i := range 256 {
			inp := make([]byte, i%16+15*stride+16)[i%16:]
			pred := make([]byte, 15-i%16+256)[15-i%16:]
			for k := range inp {
				inp[k] = uint8(r.Uint32())
			}
			for k := range pred {
				switch i % 4 {
				case 0:
					pred[k] = 255
				case 1:
					pred[k] = inp[k/16*stride+k%16]
				default:
					pred[k] = uint8(r.Uint32())
				}
			}
			var got, want [16]quantT
			for k := range got {
				got[k].qv[0] = 123
				want[k].qv[0] = 123
				row, col := k/4, k%4
				FwdTransformResidual4x42(inp[row*4*stride+col*4:], pred[row*64+col*4:], stride, want[k].dq[:])
			}
			transform(inp, pred, stride, qdqModeInter, got[:])
			if got != want {
				for k := range got {
					if got[k] != want[k] {
						t.Fatalf("stride=%d i=%d block=%d: got %v want %v", stride, i, k, got[k], want[k])
					}
				}
			}
		}
	}
}

// TestGroupedReconstructionMatchesScalar 校验残差掩码对重建像素的影响。
func TestGroupedReconstructionMatchesScalar(t *testing.T) {
	r := rand.New(rand.NewPCG(166, 17))
	for _, side := range []int{1, 2, 4} {
		for _, stride := range []int{16, 25, 1920} {
			for _, mask := range []int32{0, 0x0000ffff, -1, -0x21540000, 0x000f0000, 0x0f000000, 0x21000000, int32(r.Uint32())} {
				var gotQ [16]quantT
				for i := range gotQ {
					for j := range gotQ[i].dq {
						gotQ[i].dq[j] = int16(r.Uint32())
					}
				}
				wantQ := gotQ
				var pred [256]byte
				for i := range pred {
					pred[i] = uint8(r.Uint32())
				}
				got, want := make([]byte, stride*side*4), make([]byte, stride*side*4)
				for i := range got {
					got[i], want[i] = 91, 91
				}
				transform_add(got, stride, pred[:], gotQ[:], side, mask)
				transformAddBefore(want, stride, pred[:], wantQ[:], side, mask)
				if string(got) != string(want) || gotQ != wantQ {
					t.Fatalf("side=%d stride=%d mask=%#x: different pixels or coefficients", side, stride, mask)
				}
			}
		}
	}
}

// transformAddBefore 逐 4×4 块重建，是没有行带快路径的数值对照。
func transformAddBefore(out []uint8, outStride int, pred []uint8, q []quantT, side int, mask int32) {
	qi := 0
	for row := 0; row < side; row++ {
		for col := 0; col < side; col++ {
			if mask >= 0 {
				// 拷贝 4x4
				for j := 0; j < 4; j++ {
					o := (row*4+j)*outStride + col*4
					p := (row*4+j)*16 + col*4
					outRow, predRow := out[o:][:4], pred[p:][:4]
					outRow[0] = predRow[0]
					outRow[1] = predRow[1]
					outRow[2] = predRow[2]
					outRow[3] = predRow[3]
				}
			} else {
				TransformResidual4x4(q[qi].dq[:])
				for j := 0; j < 4; j++ {
					for i := 0; i < 4; i++ {
						v := int(q[qi].dq[j*4+i]) + int(pred[row*4*16+col*4+j*16+i])
						if v > 255 {
							v = 255
						} else if v < 0 {
							v = 0
						}
						out[row*4*outStride+col*4+j*outStride+i] = uint8(v)
					}
				}
			}
			mask <<= 1
			qi++
		}
	}
}

func TestChromaResidualCandidate(t *testing.T) {
	r := rand.New(rand.NewPCG(166, 88))
	for _, stride := range []int{8, 9, 16, 37, 960} {
		for i := range 2048 {
			inp := make([]byte, i%16+7*stride+8)[i%16:]
			pred := make([]byte, 15-i%16+120)[15-i%16:]
			for k := range inp {
				inp[k] = uint8(r.Uint32())
			}
			for k := range pred {
				pred[k] = uint8(r.Uint32())
			}
			if i%3 == 0 {
				for y := 0; y < 8; y++ {
					copy(pred[y*16:y*16+8], inp[y*stride:y*stride+8])
				}
			}
			var got, want [5]quantT
			for k := range got {
				got[k].qv[0] = 123
				got[k].dq[0] = 45
			}
			want = got
			for k := 0; k < 4; k++ {
				y, x := k/2, k%2
				FwdTransformResidual4x42(inp[y*4*stride+x*4:], pred[y*64+x*4:], stride, want[k].dq[:])
			}
			transform(inp, pred, stride, qdqModeChroma, got[:])
			if got != want {
				t.Fatalf("stride=%d i=%d got=%v want=%v", stride, i, got, want)
			}
		}
	}
}
func BenchmarkChromaResidualCandidate(b *testing.B) {
	var inp [8 * 19]byte
	var pred [120]byte
	var q [4]quantT
	for i := range inp {
		inp[i] = uint8(i * 159)
	}
	for i := range pred {
		pred[i] = uint8(i * 117)
	}
	b.Run("scalar", func(b *testing.B) {
		for b.Loop() {
			for k := 0; k < 4; k++ {
				y, x := k/2, k%2
				FwdTransformResidual4x42(inp[y*4*19+x*4:], pred[y*64+x*4:], 19, q[k].dq[:])
			}
		}
	})
	b.Run("candidate", func(b *testing.B) {
		for b.Loop() {
			transform(inp[:], pred[:], 19, qdqModeChroma, q[:])
		}
	})
}
