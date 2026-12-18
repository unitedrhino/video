//go:build amd64 && !noasm

// 文件说明：sadBlock 的 amd64 汇编桥接(w==16 快速路径,PSADBW 实现)。
// 支持硬件 AVX2 时由包装函数分派到 VEX 双行展开内核,数值与 SSE2 路径一致。
package h264enc

import "golang.org/x/sys/cpu"

// sadBlockSSE2Asm 计算宽 16、高 h 的两块 8bit 像素 SAD(绝对差之和),
// a/b 为块首指针,aStride/bStride 为行距;数值与纯 Go 逐像素版一致。
// 为 SSE2 基线路径,在无 AVX 的主机或矮块上由 sadBlockAsm 直接调用。
//
//go:noescape
func sadBlockSSE2Asm(a *uint8, aStride uintptr, b *uint8, bStride uintptr, h int) int

// sadBlockH16Asm 宽 16 SAD 的 AVX(VEX 编码)双行展开路径:每次迭代
// 处理相邻两行并先按 16 位 lane 相加再宽化累加,奇数行由尾部单行处理,
// 结果与逐行 SSE2 版完全一致(PSADBW 每 lane 和 ≤ 8*255,不溢出)。
//
//go:noescape
func sadBlockH16Asm(a *uint8, aStride uintptr, b *uint8, bStride uintptr, h int) int

// sadBlock8Asm 计算宽 8、高 h 的两块 8bit 像素 SAD(绝对差之和)。
// a/b 为块首指针，aStride/bStride 为行距；数值与纯 Go 逐像素版一致。
// 在支持 AVX 且块高充足时走 sadBlock8HAsm 双行路径。
//
//go:noescape
func sadBlock8Asm(a *uint8, aStride uintptr, b *uint8, bStride uintptr, h int) int

// sadBlock8HAsm 宽 8 SAD 的 AVX 双行展开路径,语义同 sadBlockH16Asm。
//
//go:noescape
func sadBlock8HAsm(a *uint8, aStride uintptr, b *uint8, bStride uintptr, h int) int

// avxSadPath 缓存 CPU 的 AVX2 支持位,避免每个小块重复查询代价。
var avxSadPath = cpu.X86.HasAVX2

// sadBlockAsm 按块高与 CPU 能力分派宽 16 SAD:高 ≥ 8 且支持 AVX 时
// 走双行展开路径,其余保持原 SSE2 逐行路径;两路径数值完全一致。
func sadBlockAsm(a *uint8, aStride uintptr, b *uint8, bStride uintptr, h int) int {
	if h >= 8 && avxSadPath {
		return sadBlockH16Asm(a, aStride, b, bStride, h)
	}
	return sadBlockSSE2Asm(a, aStride, b, bStride, h)
}

// hpelHorRowRawAsm 计算 16 像素水平六抽头滤波的未舍入 int16 中间值。
// src 指向含滤波窗口的行窗口起点,dst 接收连续 16 个结果。
//
//go:noescape
func hpelHorRowRawAsm(src *uint8, dst *int16)

// hpelHorRowAsm 计算 16 像素水平半像素(6 抽头 [1,-5,20,20,-5,1],
// +16 右移 5,饱和截断);src 为含前置 2 像素的行窗口起点。
//
//go:noescape
func hpelHorRowAsm(src *uint8, dst *uint8)

// hpelVerRowAsm 计算 16 像素垂直半像素;r0..r5 为 -2..+3 行同列起点。
//
//go:noescape
func hpelVerRowAsm(r0, r1, r2, r3, r4, r5, dst *uint8)

// avgRowsAsm 对 rows 行块做 (a+b+1)>>1 逐字节平均(PAVGB);a/b 各自行距
// aStride/bStride,dst 行宽固定 16,语义与纯 Go 版一致。
//
//go:noescape
func avgRowsAsm(a, b, dst *uint8, rows int, aStride, bStride uintptr)

// hpelVerRowRawAsm 从 6 条 int16 未舍入水平滤波行计算 16 像素垂直六抽头
// 半像素结果:(+512)>>10 饱和截断后写入 dst;每个 r 参数指向对应 tap 行的 x=0。
//
//go:noescape
func hpelVerRowRawAsm(r0, r1, r2, r3, r4, r5 *int16, dst *uint8)

// AvgRowsAsmTest 临时导出供外部验证;勿在业务代码使用。
func AvgRowsAsmTest(a, b, dst *uint8, rows int, aStride, bStride uintptr) {
	avgRowsAsm(a, b, dst, rows, aStride, bStride)
}

// punpcklwdProbe 交织序探针(仅单测使用)。
func punpcklwdProbe(a, b, dst *int16)
