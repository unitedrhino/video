//go:build amd64 && !noasm

// 文件说明：16 像素宽半像素插值整块 AVX2 内核。六抽头 [1,-5,20,20,-5,1]
// 用 VPMOVZXBW 直接加载各行并扩展为 16 路 int16，一次 YMM 完成整行 16 像素；
// 对角路径先算 h+5 行未舍入水平结果，再按 32 位累加垂直合成并饱和成字节。

#include "textflag.h"

GLOBL hpelCoefM5D(SB), RODATA|NOPTR, $32
DATA hpelCoefM5D+0(SB)/4, $-5
DATA hpelCoefM5D+4(SB)/4, $-5
DATA hpelCoefM5D+8(SB)/4, $-5
DATA hpelCoefM5D+12(SB)/4, $-5
DATA hpelCoefM5D+16(SB)/4, $-5
DATA hpelCoefM5D+20(SB)/4, $-5
DATA hpelCoefM5D+24(SB)/4, $-5
DATA hpelCoefM5D+28(SB)/4, $-5

GLOBL hpelCoef20D(SB), RODATA|NOPTR, $32
DATA hpelCoef20D+0(SB)/4, $20
DATA hpelCoef20D+4(SB)/4, $20
DATA hpelCoef20D+8(SB)/4, $20
DATA hpelCoef20D+12(SB)/4, $20
DATA hpelCoef20D+16(SB)/4, $20
DATA hpelCoef20D+20(SB)/4, $20
DATA hpelCoef20D+24(SB)/4, $20
DATA hpelCoef20D+28(SB)/4, $20

GLOBL hpelRound512D(SB), RODATA|NOPTR, $32
DATA hpelRound512D+0(SB)/4, $512
DATA hpelRound512D+4(SB)/4, $512
DATA hpelRound512D+8(SB)/4, $512
DATA hpelRound512D+12(SB)/4, $512
DATA hpelRound512D+16(SB)/4, $512
DATA hpelRound512D+20(SB)/4, $512
DATA hpelRound512D+24(SB)/4, $512
DATA hpelRound512D+28(SB)/4, $512

// HPACK: Y1 为 16 个 int16 半像素结果，压缩为 16 字节饱和无符号输出写 (DI)。
#define HPACK \
	VEXTRACTI128 $1, Y1, X2; \
	VPACKUSWB X2, X1, X1; \
	VMOVDQU X1, (DI)

// func hpelHorBlock16Asm(src *uint8, stride int, dst *uint8, h int)
// src 指向首行含前置 2 像素的 21 字节窗口；每行写 16 像素，行距 stride/16。
TEXT ·hpelHorBlock16Asm(SB), NOSPLIT, $0-32
	MOVQ src+0(FP), SI
	MOVQ stride+8(FP), DX
	MOVQ dst+16(FP), DI
	MOVQ h+24(FP), R9
	MOVQ $hpelCoeffs(SB), AX
	VPBROADCASTW 0(AX), Y8
	VPBROADCASTW 16(AX), Y9
	VPBROADCASTW 32(AX), Y15
hpel_hor_row:
	VPMOVZXBW (SI), Y1
	VPMOVZXBW 1(SI), Y2
	VPMULLW Y8, Y2, Y2
	VPADDW Y2, Y1, Y1
	VPMOVZXBW 2(SI), Y2
	VPMULLW Y9, Y2, Y2
	VPADDW Y2, Y1, Y1
	VPMOVZXBW 3(SI), Y2
	VPMULLW Y9, Y2, Y2
	VPADDW Y2, Y1, Y1
	VPMOVZXBW 4(SI), Y2
	VPMULLW Y8, Y2, Y2
	VPADDW Y2, Y1, Y1
	VPMOVZXBW 5(SI), Y2
	VPADDW Y2, Y1, Y1
	VPADDW Y15, Y1, Y1
	VPSRAW $5, Y1, Y1
	HPACK
	ADDQ DX, SI
	ADDQ $16, DI
	DECQ R9
	JNZ hpel_hor_row
	VZEROUPPER
	RET

// func hpelVerBlock16Asm(src *uint8, stride int, dst *uint8, h int)
// src 指向输出首行上方第 2 行；六个输入行指针逐行推进。
TEXT ·hpelVerBlock16Asm(SB), NOSPLIT, $0-32
	MOVQ src+0(FP), SI
	MOVQ stride+8(FP), DX
	MOVQ dst+16(FP), DI
	MOVQ h+24(FP), R13
	MOVQ SI, R8
	ADDQ DX, R8
	MOVQ R8, R9
	ADDQ DX, R9
	MOVQ R9, R10
	ADDQ DX, R10
	MOVQ R10, R11
	ADDQ DX, R11
	MOVQ R11, R12
	ADDQ DX, R12
	MOVQ $hpelCoeffs(SB), AX
	VPBROADCASTW 0(AX), Y8
	VPBROADCASTW 16(AX), Y9
	VPBROADCASTW 32(AX), Y15
hpel_ver_row:
	VPMOVZXBW (SI), Y1
	VPMOVZXBW (R8), Y2
	VPMULLW Y8, Y2, Y2
	VPADDW Y2, Y1, Y1
	VPMOVZXBW (R9), Y2
	VPMULLW Y9, Y2, Y2
	VPADDW Y2, Y1, Y1
	VPMOVZXBW (R10), Y2
	VPMULLW Y9, Y2, Y2
	VPADDW Y2, Y1, Y1
	VPMOVZXBW (R11), Y2
	VPMULLW Y8, Y2, Y2
	VPADDW Y2, Y1, Y1
	VPMOVZXBW (R12), Y2
	VPADDW Y2, Y1, Y1
	VPADDW Y15, Y1, Y1
	VPSRAW $5, Y1, Y1
	HPACK
	ADDQ DX, SI
	ADDQ DX, R8
	ADDQ DX, R9
	ADDQ DX, R10
	ADDQ DX, R11
	ADDQ DX, R12
	ADDQ $16, DI
	DECQ R13
	JNZ hpel_ver_row
	VZEROUPPER
	RET

// func hpelDiagBlock16Asm(src *uint8, stride int, scratch *int16, dst *uint8, h int)
// 先算 h+5 行未舍入水平结果写入 scratch（行距 16 个 int16），
// 再对每输出行取 6 行做垂直六抽头，(+512)>>10 后饱和写 16 字节。
TEXT ·hpelDiagBlock16Asm(SB), NOSPLIT, $0-40
	MOVQ src+0(FP), SI
	MOVQ stride+8(FP), DX
	MOVQ scratch+16(FP), R14
	MOVQ dst+24(FP), DI
	MOVQ h+32(FP), R13
	MOVQ $hpelCoeffs(SB), AX
	VPBROADCASTW 0(AX), Y8
	VPBROADCASTW 16(AX), Y9
	LEAQ 5(R13), R9                    // 水平行数 h+5
	MOVQ R14, R10                      // scratch 写指针
hpel_diag_hraw:
	VPMOVZXBW (SI), Y1
	VPMOVZXBW 1(SI), Y2
	VPMULLW Y8, Y2, Y2
	VPADDW Y2, Y1, Y1
	VPMOVZXBW 2(SI), Y2
	VPMULLW Y9, Y2, Y2
	VPADDW Y2, Y1, Y1
	VPMOVZXBW 3(SI), Y2
	VPMULLW Y9, Y2, Y2
	VPADDW Y2, Y1, Y1
	VPMOVZXBW 4(SI), Y2
	VPMULLW Y8, Y2, Y2
	VPADDW Y2, Y1, Y1
	VPMOVZXBW 5(SI), Y2
	VPADDW Y2, Y1, Y1
	VMOVDQU Y1, (R10)
	ADDQ DX, SI
	ADDQ $32, R10
	DECQ R9
	JNZ hpel_diag_hraw

	MOVQ $hpelCoefM5D(SB), AX
	VMOVDQU (AX), Y8
	MOVQ $hpelCoef20D(SB), AX
	VMOVDQU (AX), Y9
	MOVQ $hpelRound512D(SB), AX
	VMOVDQU (AX), Y15
	MOVQ R14, R10                      // 当前输出行 scratch 基址
hpel_diag_vrow:
	// 低 8 像素：6 行扩展为 int32 后乘加。
	VPMOVSXWD 0(R10), Y1
	VPMOVSXWD 32(R10), Y2
	VPMULLD Y8, Y2, Y2
	VPADDD Y2, Y1, Y1
	VPMOVSXWD 64(R10), Y2
	VPMULLD Y9, Y2, Y2
	VPADDD Y2, Y1, Y1
	VPMOVSXWD 96(R10), Y2
	VPMULLD Y9, Y2, Y2
	VPADDD Y2, Y1, Y1
	VPMOVSXWD 128(R10), Y2
	VPMULLD Y8, Y2, Y2
	VPADDD Y2, Y1, Y1
	VPMOVSXWD 160(R10), Y2
	VPADDD Y2, Y1, Y1
	VPADDD Y15, Y1, Y1
	VPSRAD $10, Y1, Y1
	// 高 8 像素。
	VPMOVSXWD 16(R10), Y2
	VPMOVSXWD 48(R10), Y3
	VPMULLD Y8, Y3, Y3
	VPADDD Y3, Y2, Y2
	VPMOVSXWD 80(R10), Y3
	VPMULLD Y9, Y3, Y3
	VPADDD Y3, Y2, Y2
	VPMOVSXWD 112(R10), Y3
	VPMULLD Y9, Y3, Y3
	VPADDD Y3, Y2, Y2
	VPMOVSXWD 144(R10), Y3
	VPMULLD Y8, Y3, Y3
	VPADDD Y3, Y2, Y2
	VPMOVSXWD 176(R10), Y3
	VPADDD Y3, Y2, Y2
	VPADDD Y15, Y2, Y2
	VPSRAD $10, Y2, Y2
	// 两个 8×int32 结果打包为 16 字节有符号饱和字节输出。
	VEXTRACTI128 $1, Y1, X3
	VPACKSSDW X3, X1, X3               // 低 8 像素的 8 个 int16
	VEXTRACTI128 $1, Y2, X4
	VPACKSSDW X4, X2, X4               // 高 8 像素的 8 个 int16
	VPACKUSWB X4, X3, X3
	VMOVDQU X3, (DI)
	ADDQ $32, R10
	ADDQ $16, DI
	DECQ R13
	JNZ hpel_diag_vrow
	VZEROUPPER
	RET
