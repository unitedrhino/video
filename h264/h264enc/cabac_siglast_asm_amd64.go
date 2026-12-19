//go:build amd64 && !noasm

// 文件说明：writeSigLastBatched 的 amd64 汇编包装与缓冲预扩容。
// 汇编直接读写 cabacEncoder 字段（偏移由 TestCABACEncoderAsmLayout 约束），
// 避免每次残差块调用构造/回写参数结构体。
package h264enc

//go:noescape
func writeSigLastBatchedAsm(c *cabacEncoder, last, count, sigMask, sigBase, lastBase int)

// writeSigLastBatched 在预扩容缓冲内由汇编内核写出 sig/last 段。
func (c *cabacEncoder) writeSigLastBatched(sigMask uint16, last, count, sigBase, lastBase int) {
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
	writeSigLastBatchedAsm(c, last, count, int(sigMask), sigBase, lastBase)
}
