//go:build arm64 && !noasm

// 文件说明：绝对值按无符号16位宽化乘法；负系数的互补舍入等价于量化绝对值再取负。
#include "textflag.h"

#define QUANT8 \
	WORD $0x4e60b801; \
	WORD $0x4e60a802; \
	WORD $0x2e70c023; \
	WORD $0x6e70c024; \
	WORD $0x2e711063; \
	WORD $0x6e711084; \
	WORD $0x0f108461; \
	WORD $0x4f108481; \
	WORD $0x6e221c21; \
	WORD $0x6e628421; \
	WORD $0x4e729c25

TEXT ·quantizeBlocksNEON(SB), NOSPLIT, $0-64
	MOVD q+0(FP), R0
	MOVD factor+8(FP), R1
	MOVD dequant+16(FP), R2
	MOVD round+24(FP), R3
	MOVD blocks+32(FP), R4
	MOVD keepDC+40(FP), R5
	MOVD zmask+48(FP), R6
	VLD1 (R1), [V16.H8]
	VLD1 (R2), [V18.H8]
	VDUP R3, V17.H8
	MOVD ZR, R7
block:
	LSL $1, R7
	TBNZ $0, R6, zero
	ADD $32, R0, R1
	ADD $16, R1, R2
	ADD $16, R0, R3
	MOVHU (R0), R8
	MOVHU (R1), R9
	VLD1 (R1), [V0.H8]
	QUANT8
	VST1 [V1.H8], (R0)
	VST1 [V5.H8], (R1)
	CBZ R5, firstMask
	MOVH R8, (R0)
	MOVH R9, (R1)
	VMOV ZR, V1.H[0]
firstMask:
	VORR V1.B16, V1.B16, V7.B16
	VLD1 (R2), [V0.H8]
	QUANT8
	VST1 [V1.H8], (R3)
	VST1 [V5.H8], (R2)
	VORR V1.B16, V7.B16, V7.B16
	WORD $0x6e70a8e6 // UMAXV H6, V7.8H
	VMOV V6.H[0], R8
	CBZ R8, next
	ORR $1, R7
	B next
zero:
	VEOR V0.B16, V0.B16, V0.B16
	VST1 [V0.B16], (R0)
	ADD $16, R0, R1
	VST1 [V0.B16], (R1)
next:
	ASR $1, R6
	ADD $64, R0
	SUB $1, R4
	CBNZ R4, block
	MOVD R7, nonzero+56(FP)
	RET
