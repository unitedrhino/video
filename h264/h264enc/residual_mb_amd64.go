//go:build amd64 && !noasm

// 文件说明：在启动时支持 AVX2 的主机上批量处理 16×16 亮度残差。
package h264enc

import "golang.org/x/sys/cpu"

// tryTransformMacroblock 在输入和预测覆盖完整宏块时执行 AVX2 正变换。
func tryTransformMacroblock(inp, pred []uint8, stride int, q []quantT) bool {
	if !cpu.X86.HasAVX2 || len(inp) < 16 || stride < 16 || stride > (len(inp)-16)/15 || len(pred) < 256 || len(q) < 16 {
		return false
	}
	fwdResidualMacroblockAVX2(&inp[0], &pred[0], stride, &q[0])
	return true
}

// fwdResidualMacroblockAVX2 将 16 个 4×4 残差块写到 q 的 dq 区。
//
//go:noescape
func fwdResidualMacroblockAVX2(inp, pred *uint8, stride int, q *quantT)

func tryTransformChroma(inp, pred []uint8, stride int, q []quantT) bool {
	if !cpu.X86.HasAVX2 || len(inp) < 8 || stride < 8 || stride > (len(inp)-8)/7 || len(pred) < 120 || len(q) < 4 {
		return false
	}
	fwdResidualChromaAVX2(&inp[0], &pred[0], stride, &q[0])
	return true
}

//go:noescape
func fwdResidualChromaAVX2(inp, pred *uint8, stride int, q *quantT)
