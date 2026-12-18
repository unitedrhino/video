//go:build arm64 && !noasm

// 文件说明：NEON整像素块复制，使用定宽连续向量加载、存储。
#include "textflag.h"

#define ROW_END(label) \
	ADD R2, R0; \
	ADD R3, R1; \
	SUB $1, R5; \
	CBNZ R5, label; \
	RET

TEXT ·copyIntegerRowsNEON(SB), NOSPLIT, $0-48
	MOVD dst+0(FP), R0
	MOVD src+8(FP), R1
	MOVD ds+16(FP), R2
	MOVD ss+24(FP), R3
	MOVD w+32(FP), R4
	MOVD h+40(FP), R5
	CMP $16, R4
	BEQ rows16
	BLT small
	CMP $32, R4
	BEQ rows32
rows64:
	VLD1 (R1), [V0.B16, V1.B16, V2.B16, V3.B16]
	VST1 [V0.B16, V1.B16, V2.B16, V3.B16], (R0)
	ROW_END(rows64)
rows32:
	VLD1 (R1), [V0.B16, V1.B16]
	VST1 [V0.B16, V1.B16], (R0)
	ROW_END(rows32)
rows16:
	VLD1 (R1), [V0.B16]
	VST1 [V0.B16], (R0)
	ROW_END(rows16)
small:
	CMP $8, R4
	BEQ rows8
rows4:
	MOVWU (R1), R6
	MOVW R6, (R0)
	ROW_END(rows4)
rows8:
	MOVD (R1), R6
	MOVD R6, (R0)
	ROW_END(rows8)
