//go:build arm64 && !noasm

// 文件说明：ARM64 量化死区的位精确向量判定。
package h264enc

// is_zero 判断循环阈值内的系数是否全部可置零。
func is_zero(dat []int16, i0 int, thr []uint16) bool {
	if (i0 == 0 || i0 == 1) && len(dat) >= 16 && len(thr) >= 8 {
		return isZero16NEON(&dat[0], &thr[0], i0)
	}
	return isZeroScalar(dat, i0, thr)
}

// isZero16NEON 检查16个系数，skip为1时保留首个DC。
//
//go:noescape
func isZero16NEON(dat *int16, thr *uint16, skip int) bool

// tryZeroQuantBlocks 成组返回一级阈值下可置零的4×4块掩码。
func tryZeroQuantBlocks(q []quantT, blocks int, limit []uint16, keepDC int) (int, bool) {
	if blocks <= 0 || blocks > len(q) || len(limit) < 8 || (keepDC != 0 && keepDC != 1) {
		return 0, false
	}
	return zeroQuantBlocksNEON(&q[0], &limit[0], blocks, keepDC), true
}

// zeroQuantBlocksNEON 逐块检查系数死区，只返回掩码而不修改系数。
//
//go:noescape
func zeroQuantBlocksNEON(q *quantT, thr *uint16, blocks, keepDC int) (zero int)
