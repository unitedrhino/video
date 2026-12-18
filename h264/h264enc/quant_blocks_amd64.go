//go:build amd64 && !noasm

package h264enc

// 文件说明：使用 AVX2 处理一个宏块内的量化和反量化。

import (
	"unsafe"

	"golang.org/x/sys/cpu"
)

var _ [64]byte = [unsafe.Sizeof(quantT{})]byte{}
var _ [32]byte = [unsafe.Offsetof(quantT{}.dq)]byte{}
var _ [6]byte = [offsRndInter]byte{}

// tryQuantizeBlocks 处理 mode 中编码的块数和 DC 保留位；zmask 标记整块置零。
func tryQuantizeBlocks(q []quantT, mode int, qdat []uint16, zmask int) (int, bool) {
	n := mode >> 1
	blocks := n * n
	if !cpu.X86.HasAVX2 || blocks == 0 || blocks > len(q) || len(qdat) < 8 {
		return 0, false
	}
	return quantizeBlocksAVX2(&q[0], &qdat[0], blocks, mode&1, zmask), true
}

//go:noescape
func quantizeBlocksAVX2(q *quantT, qdat *uint16, blocks, keepDC, zmask int) (nonzero int)
