//go:build !amd64 || noasm

// 文件说明：4x4 帧内模式选择 SAD 的通用 Go 实现(非 amd64 或 -tags noasm 构建),
// 与 amd64 汇编版数值逐位一致。
package h264enc

// intra4x4SadAsm 计算原始块 blockin(4x4,跨距 16)与预测行打包 dword
// x0..x3 的 16 字节绝对差总和;兜底走逐字节 pixSad4。
func intra4x4SadAsm(blockin []uint8, x0, x1, x2, x3 uint32) int {
	return pixSad4(intraLd32(blockin, 0), intraLd32(blockin, 16),
		intraLd32(blockin, 32), intraLd32(blockin, 48), x0, x1, x2, x3)
}
