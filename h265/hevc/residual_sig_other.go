//go:build !amd64 || noasm

// 文件说明：非 amd64 或 noasm 构建的子块 sig_coeff_flag 解码 Go 实现。
package hevc

import "unsafe"

// decodeSigCoeffFlags 解码一个子块 start..0 的 sig_coeff_flag 位图。
func decodeSigCoeffFlags(c *cabac, ctxRow *[16]uint8, sigBits uint16, start int, inferSbDcSig bool) uint16 {
	if start < 0 {
		return sigBits
	}
	state0 := unsafe.Pointer(&c.state[0])
	low, crng := c.low, c.rng
	for k := start; k >= 0; k-- {
		if k == 0 && inferSbDcSig && sigBits&^1 == 0 {
			sigBits |= 1
			continue
		}
		sp := (*uint8)(unsafe.Add(state0, ctxRow[k]))
		s := *sp
		next := binNext[crng>>6&3][s]
		lps := next & 0xff
		rr := crng - lps
		mask := uint32(int32(rr<<(cabacBits+1)-low) >> 31)
		low -= rr << (cabacBits + 1) & mask
		crng = rr + (lps-rr)&mask
		*sp = uint8(next >> (8 + mask&7) & 0x7f)
		shift := renormShift[crng&511]
		crng <<= shift
		low <<= shift
		if low&cabacMask == 0 {
			c.low = low
			c.refillShifted()
			low = c.low
		}
		bin := uint32(int32(s)^int32(mask)) & 1
		sigBits |= uint16(bin) << uint(k)
	}
	c.low, c.rng = low, crng
	return sigBits
}
