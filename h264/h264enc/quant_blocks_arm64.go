//go:build arm64 && !noasm

// 文件说明：ARM64 NEON 宏块量化及反量化，保留Go标量的符号舍入和DC规则。
package h264enc

import "unsafe"

var _ [64]byte = [unsafe.Sizeof(quantT{})]byte{}
var _ [32]byte = [unsafe.Offsetof(quantT{}.dq)]byte{}

// tryQuantizeBlocks 对连续4×4块的系数执行位精确量化和反量化。
func tryQuantizeBlocks(q []quantT, mode int, qdat []uint16, zmask int) (int, bool) {
	n := mode >> 1
	blocks := n * n
	if blocks <= 0 || blocks > len(q) || len(qdat) < 8 {
		return 0, false
	}
	factor := [8]uint16{qdat[0], qdat[2], qdat[0], qdat[2], qdat[2], qdat[4], qdat[2], qdat[4]}
	dequant := [8]uint16{qdat[1], qdat[3], qdat[1], qdat[3], qdat[3], qdat[5], qdat[3], qdat[5]}
	return quantizeBlocksNEON(&q[0], &factor, &dequant, int(qdat[offsRndInter]), blocks, mode&1, zmask), true
}

// quantizeBlocksNEON 保持非零块位序及zmask命中时的原dq值。
//
//go:noescape
func quantizeBlocksNEON(q *quantT, factor, dequant *[8]uint16, round, blocks, keepDC, zmask int) (nonzero int)
