// 文件说明：对混合禁滤块、色度采样和多线程 SAO 行任务进行逐像素校验。
package hevc

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
)

// checkSAOBlocks 以逐像素 saoSample 为参考，检查 8 位或高位深图像的整平面结果。
func checkSAOBlocks[P pixel](t *testing.T, sw, sh, component, depth, log2, pattern, threads int) {
	t.Helper()
	const picSize = 64
	const ctbSize = 16
	const ctbWidth = picSize / ctbSize
	s := &sps{chromaFormatIDC: 1, subWidthC: sw, subHeightC: sh,
		ctbSizeY: ctbSize, ctbLog2SizeY: 4, picWidthInCtbs: ctbWidth, picHeightInCtbs: ctbWidth}
	d := &ctuDecoder{
		s: s, p: &pps{loopFilterAcrossTiles: true},
		pic:       &Picture{Width: picSize, Height: picSize, BitDepth: depth, BitDepthC: depth},
		minTbLog2: log2, minTbWidth: picSize >> log2,
		noFilter: make([]bool, (picSize>>log2)*(picSize>>log2)),
		sao:      make([][3]saoParams, ctbWidth*ctbWidth),
		ctbSlice: make([]int32, ctbWidth*ctbWidth), ctbSliceAddr: make([]int32, ctbWidth*ctbWidth),
		slices: []*sliceHeader{{saoLuma: true, saoChroma: true}}, threads: threads,
	}
	rng := rand.New(rand.NewPCG(uint64(sw*1000+sh*100+log2*10+pattern), uint64(depth*10+threads)))
	for i := range d.noFilter {
		switch pattern {
		case 0:
			d.noFilter[i] = false
		case 1:
			d.noFilter[i] = true
		case 2:
			d.noFilter[i] = i%2 == 0
		default:
			d.noFilter[i] = rng.IntN(4) == 0
		}
	}
	for i := range d.sao {
		// 覆盖禁用、Band 及四种 Edge 方向；由像素坐标决定邻居可用性。
		d.sao[i][component] = saoParams{typeIdx: i % 3, class: i % 4, band: rng.IntN(32),
			offset: [4]int32{-3, -1, 1, 3}}
	}
	w, h := picSize, picSize
	if component != 0 {
		w, h = w/sw, h/sh
	} else {
		sw, sh = 1, 1
	}
	stride := w + 7
	plane := make([]P, stride*h)
	maxVal := int32(1<<depth) - 1
	for i := range plane {
		plane[i] = P(rng.IntN(int(maxVal) + 1))
	}
	source := slices.Clone(plane)
	want := slices.Clone(plane)
	ctbW, ctbH := ctbSize/sw, ctbSize/sh
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			ctb := y/ctbH*ctbWidth + x/ctbW
			if !d.saoEnabled(ctb, component) {
				continue
			}
			p := &d.sao[ctb][component]
			a, b := eoOffsets[p.class][0], eoOffsets[p.class][1]
			saoSample(d, want, source, stride, x, y, w, h, sw, sh, p, a, b, depth-5, maxVal)
		}
	}
	if err := saoPlane(d, plane, stride, component, make([]P, len(plane)), slices.Contains(d.noFilter, true)); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(plane, want) {
		for i := range plane {
			if plane[i] != want[i] {
				t.Fatalf("采样=%d/%d 分量=%d 深度=%d 块=%d 禁滤=%d 线程=%d 坐标=%d,%d: got=%d want=%d",
					sw, sh, component, depth, log2, pattern, threads, i%stride, i/stride, plane[i], want[i])
			}
		}
	}
}

// TestSAOBlocksMatchScalar 覆盖单色、420/422/444、不同最小块尺寸和混合禁滤块。
func TestSAOBlocksMatchScalar(t *testing.T) {
	for _, sampling := range [][2]int{{1, 1}, {2, 1}, {2, 2}} {
		for component := 0; component < 3; component++ {
			for _, log2 := range []int{2, 3, 4} {
				for pattern := 0; pattern < 4; pattern++ {
					for _, threads := range []int{1, 4} {
						name := fmt.Sprintf("%dx%d/c%d/tb%d/p%d/threads%d", sampling[0], sampling[1], component, log2, pattern, threads)
						t.Run(name, func(t *testing.T) {
							checkSAOBlocks[uint8](t, sampling[0], sampling[1], component, 8, log2, pattern, threads)
							checkSAOBlocks[uint16](t, sampling[0], sampling[1], component, 10, log2, pattern, threads)
						})
					}
				}
			}
		}
	}
}
