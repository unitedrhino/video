//go:build amd64 && !noasm

// 文件说明：沿 4×4 网格实际行距写入同一预测块记录索引。
#include "textflag.h"

TEXT ·fillMVOwnersSSE2(SB), NOSPLIT, $0-36
	MOVQ first+0(FP), DI
	MOVQ stride+8(FP), R8
	SHLQ $2, R8
	MOVQ rows+16(FP), R9
	MOVQ cols+24(FP), R10
	MOVL owner+32(FP), AX
	MOVD AX, X0
	PSHUFD $0, X0, X0
	CMPQ R10, $8
	JNE row
width8:
	MOVOU X0, (DI)
	MOVOU X0, 16(DI)
	ADDQ R8, DI
	DECQ R9
	JNZ width8
	RET
row:
	MOVQ DI, SI
	MOVQ R10, CX
col:
	MOVOU X0, (SI)
	ADDQ $16, SI
	SUBQ $4, CX
	JNZ col
	ADDQ R8, DI
	DECQ R9
	JNZ row
	RET
