//go:build amd64 && !noasm

// 文件说明：writeLevelsBatched 的 amd64 汇编包装与缓冲预扩容。
// 汇编直接读写 cabacEncoder 字段（偏移由 TestCABACEncoderAsmLayout 约束）。
package h264enc

import "unsafe"

//go:noescape
func writeLevelsBatchedAsm(c *cabacEncoder, coeffs *int16, coeffLen, levelBase int)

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
	writeLevelsBatchedAsm(c, unsafe.SliceData(coeffs), len(coeffs), levelBase)
}
