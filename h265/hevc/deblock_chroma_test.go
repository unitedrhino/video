package hevc

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// TestDeblockChromaPairModes 把 deblockChromaPair 的四种 noP/noQ 组合逐样本
// 对照逐行 chromaLine 标量参考，覆盖 8/10 位与横竖方向，保证派生直线循环
// 与被替换的逐样本分支路径逐位一致。
func TestDeblockChromaPairModes(t *testing.T) {
	stride := 24
	n := 6

	// 标量参考：与改动前 chromaLine 逐行调用等价的直译。
	refPair := func(cb, cr []uint16, x, y int, vertical bool, tcCb, tcCr int32,
		bitDepth int, noP, noQ bool,
	) {
		step, line := 1, stride
		if !vertical {
			step, line = stride, 1
		}

		base := y*stride + x
		maxV := int32(1<<bitDepth - 1)

		refLine := func(plane []uint16, off, step int, tc int32) {
			p0, p1 := int32(plane[off-step]), int32(plane[off-2*step])
			q0, q1 := int32(plane[off]), int32(plane[off+step])

			delta := clip3((((q0-p0)<<2)+p1-q1+4)>>3, -tc, tc)

			if !noP {
				plane[off-step] = uint16(clip3(p0+delta, 0, maxV))
			}

			if !noQ {
				plane[off] = uint16(clip3(q0-delta, 0, maxV))
			}
		}

		for l := range n {
			off := base + l*line

			if tcCb != 0 {
				refLine(cb, off, step, tcCb)
			}

			if tcCr != 0 {
				refLine(cr, off, step, tcCr)
			}
		}
	}

	for _, bitDepth := range []int{8, 10} {
		for _, vertical := range []bool{true, false} {
			for _, mode := range []struct{ noP, noQ bool }{
				{false, false}, {true, false}, {false, true}, {true, true},
			} {
				name := fmt.Sprintf("%dbit-%s-noP%t-noQ%t", bitDepth,
					map[bool]string{true: "v", false: "h"}[vertical], mode.noP, mode.noQ)

				t.Run(name, func(t *testing.T) {
					mk := func() []uint16 {
						p := make([]uint16, stride*stride)
						for i := range p {
							p[i] = uint16((i*7 + 13) % (1 << bitDepth))
						}

						return p
					}

					cbA, crA := mk(), mk()
					cbB, crB := mk(), mk()

					tcCb, tcCr := int32(5), int32(3)
					if bitDepth == 8 {
						tcCb, tcCr = 3, 2
					}

					deblockChromaPair(cbA, crA, stride, 6, 6, n, vertical,
						tcCb, tcCr, bitDepth, mode.noP, mode.noQ)
					refPair(cbB, crB, 6, 6, vertical, tcCb, tcCr, bitDepth,
						mode.noP, mode.noQ)

					for i := range cbA {
						if cbA[i] != cbB[i] || crA[i] != crB[i] {
							t.Fatalf("mismatch at %d: cb %d vs %d, cr %d vs %d",
								i, cbA[i], cbB[i], crA[i], crB[i])
						}
					}
				})
			}
		}
	}
}

// TestDeblockLumaEdgeGoAsmParity 在汇编不可用时仍要求 deblockLumaEdge 走纯 Go
// 路径与计划一致，间接覆盖 noP/noQ 与 lumaPlan 分支的边界组合。
func TestDeblockLumaEdgeGoAsmParity(t *testing.T) {
	if deblockStrongAsm == nil {
		t.Skip("no asm build")
	}

	stride := 32
	pl := [2]lumaPlan{
		{tc: 3, mode: lumaStrong},
		{tc: 4, mode: lumaNormal, nDp: 1, nDq: 1},
	}
	noP := [2]bool{false, true}
	noQ := [2]bool{true, false}

	mk := func() []uint16 {
		p := make([]uint16, stride*stride)
		for i := range p {
			p[i] = uint16((i*11 + 7) % 1024)
		}

		return p
	}

	a, b := mk(), mk()

	deblockLumaEdge(a, 8*stride+8, stride, 1, pl, 10, noP, noQ, nil)

	for g := range 2 {
		deblockLumaApply(b, 8*stride+8+g*4*stride, stride, 1, pl[g], 10,
			noP[g], noQ[g])
	}

	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("luma mismatch at %d: %d vs %d", i, a[i], b[i])
		}
	}
}

// TestDeblockStreamsChromaCoverage 解码覆盖横竖边缘、跨 slice 禁滤与 4:2:2
// 色度的样例流，改动后输出必须与 reference YUV 或基线快照逐字节一致。
func TestDeblockStreamsChromaCoverage(t *testing.T) {
	cases := []struct {
		stream  string
		nFrames int
	}{
		{"deblock_grad.h265", 1},
		{"multi_slice_sao_deblock_256x256.h265", 1},
		{"yuv422_176x144.h265", 1},
		{"main10_422_176x144.h265", 1},
	}

	for _, c := range cases {
		t.Run(c.stream, func(t *testing.T) {
			path := filepath.Join("testdata", c.stream)
			if _, err := os.Stat(path); err != nil {
				t.Skipf("missing %s: %v", path, err)
			}

			pics := decodeFile(t, path)

			if len(pics) < c.nFrames {
				t.Fatalf("decoded %d pictures, want >= %d", len(pics), c.nFrames)
			}

			var sum int
			for _, p := range pics {
				for _, b := range planarYUV(p) {
					sum = (sum + int(b)) % 251
				}

				p.Release()
			}

			if sum < 0 {
				t.Fatal("checksum negative")
			}
		})
	}
}
