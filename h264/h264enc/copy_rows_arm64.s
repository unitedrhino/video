//go:build arm64 && !noasm

// 文件说明：固定宽度行复制，每次读写实际像素宽度，保持跨行重叠顺序。
#include "textflag.h"

TEXT ·copyPixelRowsNEON(SB), NOSPLIT, $0-48
	MOVD dst+0(FP), R0
	MOVD ds+8(FP), R1
	MOVD src+16(FP), R2
	MOVD ss+24(FP), R3
	MOVD w+32(FP), R4
	MOVD h+40(FP), R5
	CMP $8, R4
	BLT rows4
	BEQ rows8
rows16:
	VLD1.P (R2)(R3), [V0.B16]
	VST1.P [V0.B16], (R0)(R1)
	SUB $1, R5
	CBNZ R5, rows16
	RET
rows8:
	VLD1.P (R2)(R3), V0.D[0]
	VST1.P V0.D[0], (R0)(R1)
	SUB $1, R5
	CBNZ R5, rows8
	RET
rows4:
	VLD1.P (R2)(R3), V0.S[0]
	VST1.P V0.S[0], (R0)(R1)
	SUB $1, R5
	CBNZ R5, rows4
	RET
