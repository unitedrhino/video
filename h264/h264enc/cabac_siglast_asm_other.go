//go:build !amd64 || noasm

// 文件说明：非 amd64 或 noasm 构建保留批处理 Go 实现。
package h264enc

// writeSigLastBatched 在非 amd64/noasm 构建走原 Go 实现。
func (c *cabacEncoder) writeSigLastBatched(sigMask uint16, last, count, sigBase, lastBase int) {
	c.writeSigLastBatchedLegacy(sigMask, last, count, sigBase, lastBase)
}
