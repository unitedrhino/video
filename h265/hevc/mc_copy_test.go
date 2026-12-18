package hevc

import (
	"fmt"
	"testing"
)

// 文件说明：验证整像素直拷的位深、列表选择和回退条件。

// TestIntegerPredictionCopy 检查参考块选择、预测区域和原预测路径的回退条件。
func TestIntegerPredictionCopy(t *testing.T) {
	for _, depth := range []uint8{8, 10, 12, 14} {
		for _, list := range []int{0, 1} {
			t.Run(fmt.Sprintf("depth%d-list%d", depth, list), func(t *testing.T) {
				s := &sps{bitDepthLuma: depth, bitDepthChroma: depth, picWidthInLumaSamples: 32,
					picHeightInLumaSamples: 24, chromaFormatIDC: 1, subWidthC: 2, subHeightC: 2}
				ref, dst := newPicture(nil, s), newPicture(nil, s)
				d := ctuDecoder{s: s, p: &pps{}, sh: &sliceHeader{sliceType: sliceP}, pic: dst}
				d.refPics[list] = []*Picture{ref}
				m := mvInfo{}
				m.pred[list], m.mv[list] = true, mv{x: 8, y: -8}
				for plane := 0; plane < 3; plane++ {
					if depth > 8 {
						refPlane, _ := ref.plane16(plane)
						for i := range refPlane {
							refPlane[i] = uint16((17*i + 31*plane + 1) & ((1 << depth) - 1))
						}
					} else {
						refPlane, _ := ref.plane8(plane)
						for i := range refPlane {
							refPlane[i] = uint8(17*i + 31*plane)
						}
					}
				}
				if depth > 12 {
					if d.tryCopyIntegerPrediction(8, 8, 12, 8, &m) {
						t.Fatal("unsupported bit depth used integer copy")
					}
					return
				}
				bad := m
				bad.mv[list].x = 4
				if d.tryCopyIntegerPrediction(8, 8, 12, 8, &bad) {
					t.Fatal("fractional chroma displacement used integer copy")
				}
				if d.tryCopyIntegerPrediction(8, 0, 12, 8, &m) {
					t.Fatal("out-of-picture source used integer copy")
				}
				d.p.weightedPred = true
				if d.tryCopyIntegerPrediction(8, 8, 12, 8, &m) {
					t.Fatal("weighted prediction used integer copy")
				}
				d.p.weightedPred = false
				if !d.tryCopyIntegerPrediction(8, 8, 12, 8, &m) {
					t.Fatal("in-picture integer displacement was not copied")
				}
				for plane := 0; plane < 3; plane++ {
					scale := 1
					if plane != 0 {
						scale = 2
					}
					if depth > 8 {
						got, stride := dst.plane16(plane)
						in, _ := ref.plane16(plane)
						checkIntegerPredictionPixels(t, got, in, stride, scale)
					} else {
						got, stride := dst.plane8(plane)
						in, _ := ref.plane8(plane)
						checkIntegerPredictionPixels(t, got, in, stride, scale)
					}
				}
			})
		}
	}
}

// checkIntegerPredictionPixels 同时校验所选参考区域与应保持不变的块外像素。
func checkIntegerPredictionPixels[P pixel](t *testing.T, dst, src []P, stride, scale int) {
	t.Helper()
	for i, got := range dst {
		x, y := i%stride, i/stride
		var want P
		if x >= 8/scale && x < 20/scale && y >= 8/scale && y < 16/scale {
			want = src[(y-2/scale)*stride+x+2/scale]
		}
		if got != want {
			t.Fatalf("pixel %d,%d = %d, want %d", x, y, got, want)
		}
	}
}
