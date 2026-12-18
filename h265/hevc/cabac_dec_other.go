//go:build !amd64 || noasm

package hevc

import "unsafe"

func (c *cabac) decodeBin(ctx int) uint32 {
	// 调用方上下文恒位于 [0,nContexts-1]；按字节地址访问消除每 bin 两次边界检查。
	sp := (*uint8)(unsafe.Add(unsafe.Pointer(&c.state[0]), ctx))
	s := *sp
	next := binNext[c.rng>>6&3][s]

	// 拆包：LPS 区间与两条转移路径的新状态一次查表全部拿到。
	lps := next & 0xff
	c.rng -= lps

	mask := uint32(int32(c.rng<<(cabacBits+1)-c.low) >> 31)

	c.low -= c.rng << (cabacBits + 1) & mask
	c.rng += (lps - c.rng) & mask

	// mask 全 1 走 LPS 路径（bits 15-21），全 0 走 MPS 路径（bits 8-14）：
	// mask∈{0,~0} 时 mask&7∈{0,7}，一次变长移位即完成状态选择。
	*sp = uint8(next >> (8 + mask&7) & 0x7f)

	idx := c.rng & 511
	shift := renormShift[idx]
	c.rng = uint32(renormVal[idx])
	c.low <<= shift

	if c.low&cabacMask == 0 {
		c.refillShifted()
	}

	return uint32(int32(s)^int32(mask)) & 1
}
