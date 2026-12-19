//go:build amd64 && !noasm

#include "textflag.h"

// func weightUniBlock8AVX512(dst *uint8, dstStride int, src *int16, srcStride,
// w, h, weight, log2Wd, offset int)
//
// 8.5.3.3.4.3 的 8 位输出加权单预测整块内核：
// dst[i] = clip3(((src[i]*weight + 1<<(log2Wd-1)) >> log2Wd) + offset, 0, 255)。
// 数值语义与 weightUniBlockScalar8 逐位一致：int16 符号扩展后 32 位乘加、
// 舍入右移（算术移位）、加偏移、夹取 [0,255]。向量段夹取后按 dword 截断
// 打包即为精确字节；宽 16 以下走整数标量尾。每行独立行距，仅写有效宽度。
TEXT ·weightUniBlock8AVX512(SB), NOSPLIT, $16-72
	MOVQ dst+0(FP), DI
	MOVQ dstStride+8(FP), SI
	MOVQ src+16(FP), DX
	MOVQ srcStride+24(FP), CX
	MOVQ w+32(FP), R8  // R8：w 像素宽（恒定）
	MOVQ h+40(FP), R9  // R9：暂存 h，立即转存栈槽 0(SP)
	MOVQ weight+48(FP), R11
	MOVQ log2Wd+56(FP), R10
	MOVQ offset+64(FP), R12

	MOVQ R9, 0(SP) // 行计数存栈，rows 每圈取出递减

	// round = 1 << (log2Wd-1)，先算移位再占用 CX。
	MOVQ R10, CX
	DECQ CX             // CX = log2Wd-1
	MOVQ $1, AX
	SHLQ CL, AX
	MOVQ AX, BX // BX = round，供标量尾使用

	// R10 保持 log2Wd 原值：向量段（X4）与标量尾（MOVL R10,CX）均右移 log2Wd。
	MOVQ R10, X4 // 移位计数（低 8 位供 VPSRAD）

	MOVQ srcStride+24(FP), R9 // 重新加载 srcStride（CX 已被移位占用）
	SHLQ $1, R9 // R9 = src 行距字节数（int16 两字节，恒定）

	VPBROADCASTD R11, Z2 // weight
	VPBROADCASTD AX, Z3 // round
	VPBROADCASTD R12, Z5 // offset
	VPXORD Z6, Z6, Z6    // 0（夹取下限）
	MOVQ $255, AX
	VPBROADCASTD AX, Z7 // 255（夹取上限）

rows:
	MOVQ DI, R13
	MOVQ DX, R14
	MOVQ R8, R15 // 行内像素宽度

wide32:
	CMPQ R15, $32
	JLT half32

	// 32 像素 = 64 字节，分两个 16 路 zmm 完成。
	VPMOVSXWD (R14), Z0 // 低 16 个 int16 符号扩展
	VPMULLD   Z2, Z0, Z0
	VPADDD    Z3, Z0, Z0
	VPSRAD    X4, Z0, Z0
	VPADDD    Z5, Z0, Z0
	VPMAXSD   Z6, Z0, Z0
	VPMINSD   Z7, Z0, Z0
	VPMOVSDW  Z0, Y1   // 夹取结果每 dword 低 16 位打包（[0,255] 无饱和触发）
	VPMOVUSWB Y1, X1   // 字饱和到字节
	VMOVDQU   X1, (R13)

	VPMOVSXWD 32(R14), Z0 // 高 16 个 int16
	VPMULLD   Z2, Z0, Z0
	VPADDD    Z3, Z0, Z0
	VPSRAD    X4, Z0, Z0
	VPADDD    Z5, Z0, Z0
	VPMAXSD   Z6, Z0, Z0
	VPMINSD   Z7, Z0, Z0
	VPMOVSDW  Z0, Y1
	VPMOVUSWB Y1, X1
	VMOVDQU   X1, 16(R13)

	ADDQ $64, R14
	ADDQ $32, R13
	SUBQ $32, R15
	JMP  wide32

half32:
	CMPQ R15, $16
	JLT  tail

	// 16 像素 = 32 字节；zmm 单指令完成 16 路 dword 乘加。
	VPMOVSXWD (R14), Z0
	VPMULLD   Z2, Z0, Z0
	VPADDD    Z3, Z0, Z0
	VPSRAD    X4, Z0, Z0
	VPADDD    Z5, Z0, Z0
	VPMAXSD   Z6, Z0, Z0
	VPMINSD   Z7, Z0, Z0
	VPMOVSDW  Z0, Y1 // 夹取结果打包 16 个 int16
	VPMOVUSWB Y1, X1 // 字饱和到字节（16 字节）
	VMOVDQU   X1, (R13)

	ADDQ $32, R14
	ADDQ $16, R13
	SUBQ $16, R15

tail:
	TESTQ R15, R15
	JZ    next

	// 不足 16 像素的标量尾：纯整数运算，语义与 Go 实现一致。
scalar_tail:
	MOVWQSX (R14), AX // int16 符号扩展
	IMULL   R11, AX   // ×weight
	ADDL    BX, AX    // +round
	MOVL    R10, CX   // CL = log2Wd（暂占 CX，行距已在 R9）
	SARL    CL, AX    // 算术右移 log2Wd
	ADDL    R12, AX  // +offset
	TESTL   AX, AX
	JNS     le255
	XORL    AX, AX    // 负值钳 0
	JMP     store
le255:
	CMPL AX, $255
	JLE  store
	MOVL $255, AX
store:
	MOVB AL, (R13)

	ADDQ $2, R14
	ADDQ $1, R13
	DECQ R15
	JNZ  scalar_tail

next:
	ADDQ SI, DI
	ADDQ R9, DX // DX 推进一行 src（字节）
	MOVQ 0(SP), AX
	DECQ AX
	MOVQ AX, 0(SP)
	JNZ  rows

	VZEROUPPER
	RET
