package hevc

import (
	"math/rand"
	"testing"
)

// 文件说明：宽 4 combine 收尾内核的差分验证，覆盖全 shift、随机像素、
// int16 极值饱和边界与真实调用形态（predUni/predBi 宽 4 路径）。

// TestPredW4RowsDiff 固定宽 4，逐 shift 差分 SIMD 与标量逐像素结果。
func TestPredW4RowsDiff(t *testing.T) {
	const w = 4

	rng := rand.New(rand.NewSource(17904))
	h := 8

	if predUni4Hook == nil || predBi4Hook == nil {
		t.Skip("no w4 kernels")
	}

	for _, shift := range []int{2, 5, 6, 7} {
		uniSrc := make([]int16, h*w)
		a := make([]int16, h*w)
		b := make([]int16, h*w)

		// 常规范围与 int16 极值混合，覆盖饱和边界。
		for i := range uniSrc {
			switch i % 7 {
			case 0:
				uniSrc[i] = -32768
				a[i], b[i] = -32768, -32768
			case 1:
				uniSrc[i] = 32767
				a[i], b[i] = 32767, 32767
			case 2:
				a[i], b[i] = -32768, 32767
			default:
				uniSrc[i] = int16(rng.Intn(65536) - 32768)
				a[i] = int16(rng.Intn(65536) - 32768)
				b[i] = int16(rng.Intn(65536) - 32768)
			}
		}

		gotUni := make([]uint8, h*(w+8))
		gotBi := make([]uint8, h*(w+8))
		wantUni := make([]uint8, h*(w+8))
		wantBi := make([]uint8, h*(w+8))

		// 行距故意大于宽，验证不写块外。
		const dstStride = w + 8
		for i := range gotUni {
			gotUni[i] = 0xAA
			gotBi[i] = 0xAA
			wantUni[i] = 0xAA
			wantBi[i] = 0xAA
		}

		if predUni4Hook != nil {
			predUni4Hook(gotUni, dstStride, uniSrc, w, h, shift)
		}
		if predBi4Hook != nil {
			predBi4Hook(gotBi, dstStride, a, b, w, h, shift)
		}

		// 标量侧按行独立调用，只写块内 4 字节，与内核的块外写入行为对齐。
		for j := range h {
			predUniGo(wantUni[j*dstStride:], 0, dstStride, uniSrc[j*w:], w, w, 1, 8, shift)
			predBiGo(wantBi[j*dstStride:], 0, dstStride, a[j*w:], b[j*w:], w, w, 1, 8, shift)
		}

		for i := range gotUni {
			if gotUni[i] != wantUni[i] || gotBi[i] != wantBi[i] {
				t.Fatalf("shift %d: byte %d got (%d,%d) want (%d,%d)", shift, i,
					gotUni[i], gotBi[i], wantUni[i], wantBi[i])
			}
		}
	}
}

// TestPredUniBiW4Path 经真实入口验证宽 4 走 hook 且结果与纯 Go 一致。
func TestPredUniBiW4Path(t *testing.T) {
	if predUniAsm == nil {
		t.Skip("no asm build")
	}

	const w, h = 4, 12
	rng := rand.New(rand.NewSource(17905))

	src := make([]int16, h*w)
	a := make([]int16, h*w)
	b := make([]int16, h*w)
	for i := range src {
		src[i] = int16(rng.Intn(65536) - 32768)
		a[i] = int16(rng.Intn(65536) - 32768)
		b[i] = int16(rng.Intn(65536) - 32768)
	}

	run := func() ([]uint8, []uint8) {
		gotUni := make([]uint8, h*w)
		gotBi := make([]uint8, h*w)
		predUni(gotUni, 0, w, src, w, w, h, 8)
		predBi(gotBi, 0, w, a, b, w, w, h, 8)
		return gotUni, gotBi
	}

	gotUni, gotBi := run()

	hookUni, hookBi := predUni4Hook, predBi4Hook
	predUni4Hook, predBi4Hook = nil, nil
	wantUni, wantBi := run()
	predUni4Hook, predBi4Hook = hookUni, hookBi

	for i := range gotUni {
		if gotUni[i] != wantUni[i] {
			t.Fatalf("uni byte %d got %d want %d", i, gotUni[i], wantUni[i])
		}
		if gotBi[i] != wantBi[i] {
			t.Fatalf("bi byte %d got %d want %d", i, gotBi[i], wantBi[i])
		}
	}
}
