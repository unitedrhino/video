//go:build !goexperiment.simd || !go1.27 || !amd64 || noasm

// 文件说明：对角半像素 8 像素段(垂直 6 抽头 32 位乘加)的纯 Go 实现。
// SIMD 化的三条路径均已验证并否决(2026-10-24,详见设计方案第 7 节):
// Go 汇编器缺 PMADDWD 助记符(BYTE 手写编码可行但经 capstone 逐条校验
// 仍需极高风险维护);go1.27 GOEXPERIMENT=simd 的 DotProductPairs 已跑通
// 且码流 bit-exact,但 midway 可扩展类型层的每段调用开销使 8 像素小段
// 反而慢约 15%;GOAMD64 自动向量化对该分支结构无效。待 simd 包转正并
// 消除 midway 开销后可重启(实现已归档于任务记录)。
package h264enc

// diagRow8 纯 Go 实现对角半像素 8 像素段:s0..s5 为中间面 6 行
// 各取 8 像素的切片,输出 8 像素饱和字节到 dst。
func diagRow8(s0, s1, s2, s3, s4, s5 []int16, dst []uint8) {
	for x := 0; x < 8; x++ {
		half := int(s0[x]) - 5*int(s1[x]) + 20*int(s2[x]) +
			20*int(s3[x]) - 5*int(s4[x]) + int(s5[x])
		dst[x] = byteclip((half + 512) >> 10)
	}
}
