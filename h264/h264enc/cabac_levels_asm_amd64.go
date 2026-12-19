//go:build amd64 && !noasm

// 文件说明：writeLevelsBatched 的 amd64 汇编包装与缓冲预扩容。
package h264enc

import "unsafe"

//go:noescape
func writeLevelsBatchedAsm(io *levelsAsmIO)

// writeLevelsBatched 在预扩容缓冲内由汇编内核写出非零系数 level 段。
func (c *cabacEncoder) writeLevelsBatched(coeffs []int16, levelBase int) {
	if len(coeffs) == 0 {
		c.pos = len(c.buf)
		return
	}
	need := len(c.buf) + c.outstanding + 512
	if cap(c.buf) < need {
		newCap := need
		if doubled := cap(c.buf) * 2; doubled > newCap {
			newCap = doubled
		}
		nb := make([]byte, len(c.buf), newCap)
		copy(nb, c.buf)
		c.buf = nb
	}
	all := c.buf[:cap(c.buf)]
	io := levelsAsmIO{
		state:       &c.state[0],
		data:        unsafe.SliceData(all),
		bufLen:      int64(len(c.buf)),
		low:         int64(c.low),
		rng:         int64(c.rng),
		queue:       int64(c.queue),
		outstanding: int64(c.outstanding),
		coeffs:      unsafe.SliceData(coeffs),
		coeffLen:    int64(len(coeffs)),
		levelBase:   int64(levelBase),
	}
	writeLevelsBatchedAsm(&io)
	c.low = int(io.low)
	c.rng = int(io.rng)
	c.queue = int(io.queue)
	c.outstanding = int(io.outstanding)
	c.buf = all[:io.bufLen]
	c.pos = int(io.bufLen)
}
