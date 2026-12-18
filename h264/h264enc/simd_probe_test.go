//go:build goexperiment.simd && go1.27 && amd64 && !noasm

// 文件说明：simd 包(std simd/archsimd)与手写汇编的性能对照实验
// (回答"汇编是否必要");仅测试内使用,不进入业务路径。
package h264enc

import (
	"simd/archsimd"
	"testing"
	"unsafe"
)

// pRow16 取指针偏移处 16 字节的数组视图。
func pRow16(p *uint8, off uintptr) *[16]uint8 {
	return (*[16]uint8)(unsafe.Add(unsafe.Pointer(p), off))
}

// saddSum 双 lane 求和。
func saddSum(s archsimd.Uint64x2) uint64 {
	var o [2]uint64
	s.StoreArray(&o)
	return o[0] + o[1]
}

// simdSADBlock simd 包版 SAD:每行 SumOf8AbsDiff(即 PSADBW)。
func simdSADBlock(a, b *uint8, stride uintptr, h int) uint64 {
	var total uint64
	for y := 0; y < h; y++ {
		av := archsimd.LoadUint8x16Array(pRow16(a, uintptr(y)*stride))
		bv := archsimd.LoadUint8x16Array(pRow16(b, uintptr(y)*stride))
		total += saddSum(av.SumOf8AbsDiff(bv))
	}
	return total
}

// BenchmarkSadAsmVsSimd 手写汇编 vs simd 包 SAD 性能对照。
func BenchmarkSadAsmVsSimd(b *testing.B) {
	requireProbeSIMD(b)
	const stride = 32
	a := make([]uint8, stride*20+16)
	bb := make([]uint8, stride*20+16)
	for i := range a {
		a[i] = uint8(i * 7)
		bb[i] = uint8(255 - i*3)
	}
	b.Run("asm", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			_ = sadBlockAsm(&a[0], stride, &bb[0], stride, 16)
		}
	})
	b.Run("simd", func(b *testing.B) {
		var acc uint64
		for i := 0; i < b.N; i++ {
			acc += simdSADBlock(&a[0], &bb[0], stride, 16)
		}
		_ = acc
	})
}

// TestSimdSADCorrect 验证 simd 包 SAD 与汇编数值一致。
func TestSimdSADCorrect(t *testing.T) {
	requireProbeSIMD(t)
	const stride = 32
	a := make([]uint8, stride*20+16)
	bb := make([]uint8, stride*20+16)
	for i := range a {
		a[i] = uint8(i * 13)
		bb[i] = uint8(255 - i*5)
	}
	asm := sadBlockAsm(&a[0], stride, &bb[0], stride, 16)
	sim := simdSADBlock(&a[0], &bb[0], stride, 16)
	if uint64(asm) != sim {
		t.Fatalf("sad: asm %d != simd %d", asm, sim)
	}
}

// 实验系数只在硬件支持时初始化，避免不运行实验的测试进程也触发非法指令。
var (
	probeC1   archsimd.Int16x8
	probeC5n  archsimd.Int16x8
	probeC20  archsimd.Int16x8
	probeC16  archsimd.Int16x8
	probeC10  archsimd.Uint16x8
	probeZ16  archsimd.Int16x8
	probeM255 archsimd.Int16x8
)

// init 仅在可执行全部实验向量指令时构造系数。
func init() {
	if !archsimd.X86.AVX512() {
		return
	}
	probeC1 = archsimd.LoadInt16x8Array(&[8]int16{1, 1, 1, 1, 1, 1, 1, 1})
	probeC5n = archsimd.LoadInt16x8Array(&[8]int16{-5, -5, -5, -5, -5, -5, -5, -5})
	probeC20 = archsimd.LoadInt16x8Array(&[8]int16{20, 20, 20, 20, 20, 20, 20, 20})
	probeC16 = archsimd.LoadInt16x8Array(&[8]int16{16, 16, 16, 16, 16, 16, 16, 16})
	probeC10 = archsimd.LoadUint16x8Array(&[8]uint16{5, 5, 5, 5, 5, 5, 5, 5})
	probeZ16 = archsimd.LoadInt16x8Array(&[8]int16{})
	probeM255 = archsimd.LoadInt16x8Array(&[8]int16{255, 255, 255, 255, 255, 255, 255, 255})
}

// requireProbeSIMD 跳过当前处理器无法执行的实验和基准，其他测试照常运行。
func requireProbeSIMD(t testing.TB) {
	t.Helper()
	if !archsimd.X86.AVX512() {
		t.Skip("实验使用 AVX-512，当前 CPU 或系统未启用该特性")
	}
}

// w8 取行窗口内 8 像素的 int16 视图。
func w8(row *[21]uint8, off int) archsimd.Int16x8 {
	var t [8]int16
	for i := 0; i < 8; i++ {
		t[i] = int16(row[off+i])
	}
	return archsimd.LoadInt16x8Array(&t)
}

// simdHpelHor simd 包版水平半像素 8 像素段:
// Int16 域 6 抽头直列乘加(中间值 ≤255×52,均在 int16 内),
// +16 算术右移 5 位后经位重解释饱和转 u8(非负域,与 byteclip 一致)。
// 返回 8 字节经 dst 前 8 位。
func simdHpelHor(row *[21]uint8, dst *[16]uint8) {
	v := w8(row, 0).Mul(probeC1)
	v = v.Add(w8(row, 1).Mul(probeC5n))
	v = v.Add(w8(row, 2).Mul(probeC20))
	v = v.Add(w8(row, 3).Mul(probeC20))
	v = v.Sub(w8(row, 4).Mul(probeC5n).Neg())
	v = v.Add(w8(row, 5).Mul(probeC1))
	v = v.Add(probeC16)
	v = v.Max(probeZ16)
	v = v.ShiftRight(probeC10)
	v = v.Min(probeM255)
	ou := v.AsUint16x8().SaturateToUint8()
	var out [16]uint8
	ou.StoreArray(&out)
	copy(dst[:8], out[:8])
}

// BenchmarkHpelAsmVsSimd 手写汇编 vs simd 包水平半像素性能对照。
func BenchmarkHpelAsmVsSimd(b *testing.B) {
	requireProbeSIMD(b)
	var row [21]uint8
	for i := range row {
		row[i] = uint8(i * 11)
	}
	var dst [16]uint8
	b.Run("asm", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			hpelHorRowAsm(&row[0], &dst[0])
		}
	})
	b.Run("simd", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			simdHpelHor(&row, &dst)
		}
	})
}

// TestSimdHpelCorrect 验证 simd 包水平半像素与汇编数值一致。
func TestSimdHpelCorrect(t *testing.T) {
	requireProbeSIMD(t)
	var row [21]uint8
	for r := 0; r < 4; r++ {
		for i := range row {
			switch r {
			case 0:
				row[i] = uint8(i * 11)
			case 1:
				row[i] = 255
			case 2:
				row[i] = 0
			default:
				row[i] = uint8(17*i + 200)
			}
		}
		var got, want [16]uint8
		simdHpelHor(&row, &got)
		hpelHorRowAsm(&row[0], &want[0])
		for x := 0; x < 8; x++ {
			if got[x] != want[x] {
				t.Fatalf("hor[%d]: simd %d != asm %d (round %d)", x, got[x], want[x], r)
			}
		}
	}
}
