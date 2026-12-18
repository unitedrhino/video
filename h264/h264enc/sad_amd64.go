//go:build amd64 && !noasm

// 文件说明：sadBlock 的 amd64 汇编桥接(w==16 快速路径,PSADBW 实现)。
package h264enc

// sadBlockAsm 计算宽 16、高 h 的两块 8bit 像素 SAD(绝对差之和),
// a/b 为块首指针,aStride/bStride 为行距;数值与纯 Go 逐像素版一致。
//
//go:noescape
func sadBlockAsm(a *uint8, aStride uintptr, b *uint8, bStride uintptr, h int) int

// sadBlock8Asm 计算宽 8、高 h 的两块 8bit 像素 SAD(绝对差之和)。
// a/b 为块首指针，aStride/bStride 为行距；数值与纯 Go 逐像素版一致。
//
//go:noescape
func sadBlock8Asm(a *uint8, aStride uintptr, b *uint8, bStride uintptr, h int) int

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
