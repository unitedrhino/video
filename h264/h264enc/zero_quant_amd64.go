//go:build amd64 && !noasm

package h264enc

import "golang.org/x/sys/cpu"

// tryZeroQuantBlocks 返回一级阈值下系数可整体置零的 4×4 块掩码。
func tryZeroQuantBlocks(q []quantT, blocks int, limit []uint16, keepDC int) (int, bool) {
	if !cpu.X86.HasAVX2 || blocks <= 0 || blocks > len(q) || len(limit) < 8 {
		return 0, false
	}
	return zeroQuantBlocksAVX2(&q[0], &limit[0], blocks, keepDC), true
}

//go:noescape
func zeroQuantBlocksAVX2(q *quantT, thr *uint16, blocks, keepDC int) (zero int)
