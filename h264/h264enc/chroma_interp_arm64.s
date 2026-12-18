//go:build arm64 && !noasm

// 文件说明：NEON 色度四邻加权和与带舍入窄化，4宽路径仅读写4像素。
#include "textflag.h"

#define CHROMA_FILTER \
	WORD $0x2e30c004; \
	WORD $0x2e318024; \
	WORD $0x2e328044; \
	WORD $0x2e338064; \
	WORD $0x0f0a8c84

TEXT ·chromaInterpolateNEON(SB), NOSPLIT, $0-72
	MOVD src+0(FP), R0
	MOVD stride+8(FP), R1
	MOVD dst+16(FP), R2
	MOVD w+24(FP), R3
	MOVD h+32(FP), R4
	MOVD a+40(FP), R6
	VDUP R6, V16.B8
	MOVD b+48(FP), R6
	VDUP R6, V17.B8
	MOVD c+56(FP), R6
	VDUP R6, V18.B8
	MOVD d+64(FP), R6
	VDUP R6, V19.B8
	ADD R1, R0, R5
	CMP $4, R3
	BEQ rows4
rows8:
	FMOVD (R0), F0
	FMOVD 1(R0), F1
	FMOVD (R5), F2
	FMOVD 1(R5), F3
	CHROMA_FILTER
	FMOVD F4, (R2)
	MOVD R5, R0
	ADD R1, R5
	ADD $16, R2
	SUB $1, R4
	CBNZ R4, rows8
	RET
rows4:
	FMOVS (R0), F0
	FMOVS 1(R0), F1
	FMOVS (R5), F2
	FMOVS 1(R5), F3
	CHROMA_FILTER
	FMOVS F4, (R2)
	MOVD R5, R0
	ADD R1, R5
	ADD $16, R2
	SUB $1, R4
	CBNZ R4, rows4
	RET
