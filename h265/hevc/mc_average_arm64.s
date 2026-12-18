//go:build arm64 && !noasm

// 文件说明：URHADD 带舍入平均，完整16像素块及8像素尾部。
#include "textflag.h"

TEXT ·averageIntegerPredictionRowsNEON(SB), NOSPLIT, $0-64
	MOVD dst+0(FP), R0
	MOVD a+8(FP), R1
	MOVD b+16(FP), R2
	MOVD ds+24(FP), R3
	MOVD as+32(FP), R4
	MOVD bs+40(FP), R5
	MOVD w+48(FP), R6
	MOVD h+56(FP), R7
	CMP $8, R6
	BEQ rows8
	CMP $16, R6
	BEQ rows16
	CMP $32, R6
	BEQ rows32
rows:
	MOVD R0, R8
	MOVD R1, R9
	MOVD R2, R10
	MOVD R6, R11
cols:
	CMP $16, R11
	BLT tail
	VLD1.P 16(R9), [V0.B16]
	VLD1.P 16(R10), [V1.B16]
	WORD $0x6e211400 // URHADD V0.16B, V0.16B, V1.16B
	VST1.P [V0.B16], 16(R8)
	SUB $16, R11
	CBNZ R11, cols
	B next
 tail:
	VLD1 (R9), [V0.B8]
	VLD1 (R10), [V1.B8]
	WORD $0x2e211400 // URHADD V0.8B, V0.8B, V1.8B
	VST1 [V0.B8], (R8)
next:
	ADD R3, R0
	ADD R4, R1
	ADD R5, R2
	SUB $1, R7
	CBNZ R7, rows
	RET

rows16:
	VLD1.P (R1)(R4), [V0.B16]
	VLD1.P (R2)(R5), [V1.B16]
	WORD $0x6e211400
	VST1.P [V0.B16], (R0)(R3)
	SUB $1, R7
	CBNZ R7, rows16
	RET

rows32:
	VLD1.P (R1)(R4), [V0.B16, V1.B16]
	VLD1.P (R2)(R5), [V2.B16, V3.B16]
	WORD $0x6e221400 // URHADD V0.16B, V0.16B, V2.16B
	WORD $0x6e231421 // URHADD V1.16B, V1.16B, V3.16B
	VST1.P [V0.B16, V1.B16], (R0)(R3)
	SUB $1, R7
	CBNZ R7, rows32
	RET

rows8:
	VLD1.P (R1)(R4), [V0.B8]
	VLD1.P (R2)(R5), [V1.B8]
	WORD $0x2e211400 // URHADD V0.8B, V0.8B, V1.8B
	VST1.P [V0.B8], (R0)(R3)
	SUB $1, R7
	CBNZ R7, rows8
	RET
