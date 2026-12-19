//go:build amd64 && !noasm

// 文件说明：writeSigLastBatched 的 amd64 汇编包装与缓冲预扩容。
package h264enc

import "unsafe"

//go:noescape
func writeSigLastBatchedAsm(io *sigLastAsmIO)

// writeSigLastBatched 在预扩容缓冲内由汇编内核写出 sig/last 段。
func (c *cabacEncoder) writeSigLastBatched(sigMask uint16, last, count, sigBase, lastBase int) {
	end := last
	if end > count-2 {
		end = count - 2
	}
	need := len(c.buf) + c.outstanding + 64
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
	io := sigLastAsmIO{
		state:       &c.state[0],
		data:        unsafe.SliceData(all),
		bufLen:      int64(len(c.buf)),
		low:         int64(c.low),
		rng:         int64(c.rng),
		queue:       int64(c.queue),
		outstanding: int64(c.outstanding),
		sigMask:     int64(sigMask),
		end:         int64(end),
		last:        int64(last),
		count:       int64(count),
		sigBase:     int64(sigBase),
		lastBase:    int64(lastBase),
	}
	writeSigLastBatchedAsm(&io)
	c.low = int(io.low)
	c.rng = int(io.rng)
	c.queue = int(io.queue)
	c.outstanding = int(io.outstanding)
	c.buf = all[:io.bufLen]
	c.pos = int(io.bufLen)
}
