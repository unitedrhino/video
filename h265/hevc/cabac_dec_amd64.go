//go:build amd64 && !noasm

package hevc

// cabacDecodeBinAsm 是 decodeBin 的 amd64 汇编实现，语义与 cabac_dec_other.go
// 的 Go 版本逐位一致（由差分测试与固定输出 SHA 守护）。
//
//go:noescape
func cabacDecodeBinAsm(c *cabac, ctx int) uint32

// decodeBin 解码一个常规 bin 并更新上下文状态；薄包装使调用点可直接内联到
// 汇编调用。
func (c *cabac) decodeBin(ctx int) uint32 {
	return cabacDecodeBinAsm(c, ctx)
}
