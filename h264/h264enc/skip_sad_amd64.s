//go:build amd64 && !noasm

// 文件说明：以 PSADBW 一次计算 H.264 宏块的四个独立 8×8 SAD。
#include "textflag.h"

// skipLumaSADAsm 按左上、右上、左下、右下顺序写出 4 个累加值。
TEXT ·skipLumaSADAsm(SB), NOSPLIT, $0-40
	MOVQ a+0(FP), SI
	MOVQ b+8(FP), DI
	MOVQ aStride+16(FP), DX
	MOVQ bStride+24(FP), R8
	MOVQ sad+32(FP), BX
	PXOR X0, X0
	MOVQ $8, CX
upper:
	MOVOU (SI), X1
	MOVOU (DI), X2
	PSADBW X2, X1
	PADDQ X1, X0
	ADDQ DX, SI
	ADDQ R8, DI
	DECQ CX
	JNZ upper
	MOVOU X0, (BX)
	PXOR X0, X0
	MOVQ $8, CX
lower:
	MOVOU (SI), X1
	MOVOU (DI), X2
	PSADBW X2, X1
	PADDQ X1, X0
	ADDQ DX, SI
	ADDQ R8, DI
	DECQ CX
	JNZ lower
	MOVOU X0, 16(BX)
	RET
