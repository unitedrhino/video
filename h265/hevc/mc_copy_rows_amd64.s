//go:build amd64 && !noasm

#include "textflag.h"

// func copyIntegerRowsSSE2(dst, src *uint8, ds, ss, w, h int)
TEXT ·copyIntegerRowsSSE2(SB), NOSPLIT, $0-48
	MOVQ dst+0(FP), DI
	MOVQ src+8(FP), DX
	MOVQ ds+16(FP), SI
	MOVQ ss+24(FP), CX
	MOVQ w+32(FP), R8
	MOVQ h+40(FP), R9

rowsSSE2:
	MOVQ DI, R11
	MOVQ DX, R12
	MOVQ R8, R13

chunksSSE2:
	CMPQ R13, $16
	JL tailSSE2
	MOVOU (R12), X0
	MOVOU X0, (R11)
	ADDQ $16, R12
	ADDQ $16, R11
	SUBQ $16, R13
	JMP chunksSSE2

tailSSE2:
	CMPQ R13, $8
	JL tail4SSE2
	MOVQ (R12), X0
	MOVQ X0, (R11)
	ADDQ $8, R12
	ADDQ $8, R11
	SUBQ $8, R13

tail4SSE2:
	TESTQ R13, R13
	JZ nextSSE2
	MOVL (R12), AX
	MOVL AX, (R11)

nextSSE2:
	ADDQ SI, DI
	ADDQ CX, DX
	DECQ R9
	JNZ rowsSSE2
	RET

// func copyIntegerRowsAVX2(dst, src *uint8, ds, ss, w, h int)
TEXT ·copyIntegerRowsAVX2(SB), NOSPLIT, $0-48
	MOVQ dst+0(FP), DI
	MOVQ src+8(FP), DX
	MOVQ ds+16(FP), SI
	MOVQ ss+24(FP), CX
	MOVQ w+32(FP), R8
	MOVQ h+40(FP), R9

rowsAVX2:
	MOVQ DI, R11
	MOVQ DX, R12
	MOVQ R8, R13

chunksAVX2:
	CMPQ R13, $32
	JL tailAVX2
	VMOVDQU (R12), Y0
	VMOVDQU Y0, (R11)
	ADDQ $32, R12
	ADDQ $32, R11
	SUBQ $32, R13
	JMP chunksAVX2

tailAVX2:
	CMPQ R13, $16
	JL tail8AVX2
	MOVOU (R12), X0
	MOVOU X0, (R11)
	ADDQ $16, R12
	ADDQ $16, R11
	SUBQ $16, R13

tail8AVX2:
	CMPQ R13, $8
	JL tail4AVX2
	MOVQ (R12), X0
	MOVQ X0, (R11)
	ADDQ $8, R12
	ADDQ $8, R11
	SUBQ $8, R13

tail4AVX2:
	TESTQ R13, R13
	JZ nextAVX2
	MOVL (R12), AX
	MOVL AX, (R11)

nextAVX2:
	ADDQ SI, DI
	ADDQ CX, DX
	DECQ R9
	JNZ rowsAVX2
	VZEROUPPER
	RET
