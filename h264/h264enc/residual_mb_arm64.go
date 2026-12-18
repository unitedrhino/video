//go:build arm64 && !noasm

// 文件说明：NEON 两个4×4残差块并行正变换。
package h264enc

// tryTransformMacroblock 验证16×16亮度输入覆盖范围后写入全部16个dq块。
func tryTransformMacroblock(inp, pred []uint8, stride int, q []quantT) bool {
	if len(inp) < 16 || stride < 16 || stride > (len(inp)-16)/15 || len(pred) < 256 || len(q) < 16 {
		return false
	}
	for row := 0; row < 4; row++ {
		fwdResidualPairNEON(&inp[row*4*stride], &pred[row*64], stride, &q[row*4])
		fwdResidualPairNEON(&inp[row*4*stride+8], &pred[row*64+8], stride, &q[row*4+2])
	}
	return true
}

// tryTransformChroma 验证8×8色度输入覆盖范围后写入四个dq块。
func tryTransformChroma(inp, pred []uint8, stride int, q []quantT) bool {
	if len(inp) < 8 || stride < 8 || stride > (len(inp)-8)/7 || len(pred) < 120 || len(q) < 4 {
		return false
	}
	fwdResidualPairNEON(&inp[0], &pred[0], stride, &q[0])
	fwdResidualPairNEON(&inp[4*stride], &pred[64], stride, &q[2])
	return true
}

// fwdResidualPairNEON 计算相邻两块4×4的转置系数，只写各dq区。
//
//go:noescape
func fwdResidualPairNEON(inp, pred *uint8, stride int, q *quantT)
