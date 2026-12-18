package h264enc

import (
	"math/rand/v2"
	"testing"
)

// hadamar4_2dOrig 保存优化前的两遍 Hadamard 实现，仅用于逐元素差分。
func hadamar4_2dOrig(x []int16) {
	var tmp [16]int16
	s, sback := 1, 1
	src := x
	dst := tmp[:]
	p, out := 0, 0
	for {
		for cloop := 0; cloop < 4; cloop++ {
			a := int(src[p])
			p += 4
			b := int(src[p])
			p += 4
			c := int(src[p])
			p += 4
			d := int(src[p])
			p -= 11
			t := a + c
			c = a - c
			a = t
			t = b + d
			d = b - d
			b = t
			t = a + b
			b = a - b
			a = t
			t = c + d
			d = c - d
			c = t
			dst[out] = int16(a)
			out += s
			dst[out] = int16(c)
			out += s
			dst[out] = int16(d)
			out += s
			dst[out] = int16(b)
			out += sback
		}
		s = 5 - s
		sback = -11
		src, dst = dst, src
		out, p = 0, 0
		if s == 1 {
			break
		}
	}
}

// TestHadamard4Reference 对照原版逐字实现核对 hadamar4_2d。
func TestHadamard4Reference(t *testing.T) {
	r := rand.NewPCG(179, 1)
	for i := 0; i < 5000; i++ {
		var x [16]int16
		for j := range x {
			x[j] = int16(r.Uint64() & 0xffffffff)
		}
		got := x
		hadamar4_2d(got[:])
		want := x
		hadamar4_2dOrig(want[:])
		if got != want {
			t.Fatalf("i=%d got=%v want=%v", i, got, want)
		}
	}
}

// TestTransformResidual4x4Reference 盲参考逐元素核对 TransformResidual4x4。
func TestTransformResidual4x4Reference(t *testing.T) {
	r := rand.NewPCG(179, 2)
	for i := 0; i < 5000; i++ {
		var x [16]int16
		for j := range x {
			x[j] = int16(r.Uint64() & 0xffffffff)
		}
		got := x
		TransformResidual4x4(got[:])
		// 盲参考：与被测实现分离的两遍数组版本，第一遍同样按原实现的
		// 转置读序 pSrc[(i>>2)+k*4] 收集，中间量 int16 截断。
		var tmp [16]int16
		for i := 0; i < 16; i += 4 {
			d0, d1, d2, d3 := int(x[(i>>2)]), int(x[(i>>2)+4]), int(x[(i>>2)+8]), int(x[(i>>2)+12])
			e0 := d0 + d2
			e1 := d0 - d2
			e2 := (d1 >> 1) - d3
			e3 := d1 + (d3 >> 1)
			tmp[i+0] = int16(e0 + e3)
			tmp[i+1] = int16(e1 + e2)
			tmp[i+2] = int16(e1 - e2)
			tmp[i+3] = int16(e0 - e3)
		}
		var ref [16]int16
		for c := 0; c < 4; c++ {
			f0, f1, f2, f3 := int(tmp[c]), int(tmp[c+4]), int(tmp[c+8]), int(tmp[c+12])
			g0 := f0 + f2
			g1 := f0 - f2
			g2 := (f1 >> 1) - f3
			g3 := f1 + (f3 >> 1)
			ref[c+0] = int16((g0 + g3 + 32) >> 6)
			ref[c+4] = int16((g1 + g2 + 32) >> 6)
			ref[c+8] = int16((g1 - g2 + 32) >> 6)
			ref[c+12] = int16((g0 - g3 + 32) >> 6)
		}
		if got != ref {
			t.Fatalf("i=%d got=%v want=%v", i, got, ref)
		}
	}
}
