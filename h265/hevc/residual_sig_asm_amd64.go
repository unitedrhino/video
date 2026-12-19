//go:build amd64 && !noasm

// 文件说明：子块 sig_coeff_flag 解码循环的 amd64 汇编包装。
package hevc

import "unsafe"

// sigFlagAsmIO 为 sig_coeff_flag 汇编循环的参数/状态块；字段顺序即偏移。
type sigFlagAsmIO struct {
	state   *uint8
	ctxRow  *uint8
	data    *uint8
	dataLen int64
	pos     int64
	low     int64
	rng     int64
	sigBits int64
	bitMask int64
	infer   int64
}

//go:noescape
func decodeSigCoeffFlagsAsm(io *sigFlagAsmIO)

// decodeSigCoeffFlags 解码一个子块 start..0 的 sig_coeff_flag 位图。
func decodeSigCoeffFlags(c *cabac, ctxRow *[16]uint8, sigBits uint16, start int, inferSbDcSig bool) uint16 {
	if start < 0 {
		return sigBits
	}
	infer := int64(0)
	if inferSbDcSig {
		infer = 1
	}
	io := sigFlagAsmIO{
		state:   &c.state[0],
		ctxRow:  (*uint8)(unsafe.Add(unsafe.Pointer(ctxRow), uintptr(start))),
		data:    unsafe.SliceData(c.data),
		dataLen: int64(len(c.data)),
		pos:     int64(c.pos),
		low:     int64(c.low),
		rng:     int64(c.rng),
		sigBits: int64(sigBits),
		bitMask: int64(1) << uint(start),
		infer:   infer,
	}
	decodeSigCoeffFlagsAsm(&io)
	c.pos = int(io.pos)
	c.low = uint32(io.low)
	c.rng = uint32(io.rng)
	return uint16(io.sigBits)
}
