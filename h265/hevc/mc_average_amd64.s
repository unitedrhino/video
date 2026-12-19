//go:build amd64 && !noasm

// 文件说明：PAVGB 对两套无符号 8 位参考像素做带舍入平均。
#include "textflag.h"

TEXT ·averageIntegerPredictionRowsSSE2(SB), NOSPLIT, $0-64
	MOVQ dst+0(FP), DI
	MOVQ a+8(FP), SI
	MOVQ b+16(FP), BX
	MOVQ ds+24(FP), DX
	MOVQ as+32(FP), R8
	MOVQ bs+40(FP), R9
	MOVQ w+48(FP), R10
	MOVQ h+56(FP), R11
	CMPQ R10, $4
	JE width4
	CMPQ R10, $8
	JE width8
	CMPQ R10, $16
	JE width16
	CMPQ R10, $32
	JE width32
	CMPQ R10, $64
	JE width64
	JMP row
width4:
	MOVL 0(SI), X0
	MOVL 0(BX), X1
	PAVGB X1, X0
	MOVL X0, 0(DI)
	ADDQ DX, DI
	ADDQ R8, SI
	ADDQ R9, BX
	DECQ R11
	JNZ width4
	RET
width8:
	MOVQ 0(SI), X0
	MOVQ 0(BX), X1
	PAVGB X1, X0
	MOVQ X0, 0(DI)
	ADDQ DX, DI
	ADDQ R8, SI
	ADDQ R9, BX
	DECQ R11
	JNZ width8
	RET
width16:
	CMPQ R11, $2
	JL width16tail
width16pair:
	MOVOU 0(SI), X0
	MOVOU 0(BX), X1
	PAVGB X1, X0
	MOVOU X0, 0(DI)
	ADDQ DX, DI
	ADDQ R8, SI
	ADDQ R9, BX
	MOVOU 0(SI), X0
	MOVOU 0(BX), X1
	PAVGB X1, X0
	MOVOU X0, 0(DI)
	ADDQ DX, DI
	ADDQ R8, SI
	ADDQ R9, BX
	SUBQ $2, R11
	CMPQ R11, $2
	JGE width16pair
width16tail:
	TESTQ R11, R11
	JZ width16done
	MOVOU 0(SI), X0
	MOVOU 0(BX), X1
	PAVGB X1, X0
	MOVOU X0, 0(DI)
width16done:
	RET
width32:
	MOVOU 0(SI), X0
	MOVOU 0(BX), X1
	PAVGB X1, X0
	MOVOU X0, 0(DI)
	MOVOU 16(SI), X0
	MOVOU 16(BX), X1
	PAVGB X1, X0
	MOVOU X0, 16(DI)
	ADDQ DX, DI
	ADDQ R8, SI
	ADDQ R9, BX
	DECQ R11
	JNZ width32
	RET
width64:
	MOVOU 0(SI), X0
	MOVOU 0(BX), X1
	PAVGB X1, X0
	MOVOU X0, 0(DI)
	MOVOU 16(SI), X0
	MOVOU 16(BX), X1
	PAVGB X1, X0
	MOVOU X0, 16(DI)
	MOVOU 32(SI), X0
	MOVOU 32(BX), X1
	PAVGB X1, X0
	MOVOU X0, 32(DI)
	MOVOU 48(SI), X0
	MOVOU 48(BX), X1
	PAVGB X1, X0
	MOVOU X0, 48(DI)
	ADDQ DX, DI
	ADDQ R8, SI
	ADDQ R9, BX
	DECQ R11
	JNZ width64
	RET
row:
	XORQ AX, AX
	MOVQ R10, CX
wide:
	CMPQ CX, $16
	JLT tail8
	MOVOU (SI)(AX*1), X0
	MOVOU (BX)(AX*1), X1
	PAVGB X1, X0
	MOVOU X0, (DI)(AX*1)
	ADDQ $16, AX
	SUBQ $16, CX
	JMP wide
tail8:
	CMPQ CX, $8
	JLT tail4
	MOVQ (SI)(AX*1), X0
	MOVQ (BX)(AX*1), X1
	PAVGB X1, X0
	MOVQ X0, (DI)(AX*1)
	ADDQ $8, AX
	SUBQ $8, CX
tail4:
	TESTQ CX, CX
	JZ next
	MOVL (SI)(AX*1), X0
	MOVL (BX)(AX*1), X1
	PAVGB X1, X0
	MOVL X0, (DI)(AX*1)
next:
	ADDQ DX, DI
	ADDQ R8, SI
	ADDQ R9, BX
	DECQ R11
	JNZ row
	RET

// 宽32以单个256位向量读写每行，逐行顺序与SSE2一致。
TEXT ·averageIntegerPredictionRows32AVX2(SB), NOSPLIT, $0-56
    MOVQ dst+0(FP), DI
    MOVQ a+8(FP), SI
    MOVQ b+16(FP), BX
    MOVQ ds+24(FP), DX
    MOVQ as+32(FP), R8
    MOVQ bs+40(FP), R9
    MOVQ h+48(FP), R11
    CMPQ R11, $2
    JL avgtail
avgpair:
    VMOVDQU (SI), Y0
    VPAVGB (BX), Y0, Y0
    VMOVDQU Y0, (DI)
    ADDQ DX, DI
    ADDQ R8, SI
    ADDQ R9, BX
    VMOVDQU (SI), Y0
    VPAVGB (BX), Y0, Y0
    VMOVDQU Y0, (DI)
    ADDQ DX, DI
    ADDQ R8, SI
    ADDQ R9, BX
    SUBQ $2, R11
    CMPQ R11, $2
    JGE avgpair
avgtail:
    TESTQ R11, R11
    JZ avgdone
    VMOVDQU (SI), Y0
    VPAVGB (BX), Y0, Y0
    VMOVDQU Y0, (DI)
avgdone:
    VZEROUPPER
    RET

// 宽64以两个256位向量读写每行，顺序与SSE2一致。
TEXT ·averageIntegerPredictionRows64AVX2(SB), NOSPLIT, $0-56
    MOVQ dst+0(FP), DI
    MOVQ a+8(FP), SI
    MOVQ b+16(FP), BX
    MOVQ ds+24(FP), DX
    MOVQ as+32(FP), R8
    MOVQ bs+40(FP), R9
    MOVQ h+48(FP), R11
avg64_loop:
    VMOVDQU (SI), Y0
    VPAVGB (BX), Y0, Y0
    VMOVDQU Y0, (DI)
    VMOVDQU 32(SI), Y0
    VPAVGB 32(BX), Y0, Y0
    VMOVDQU Y0, 32(DI)
    ADDQ DX, DI
    ADDQ R8, SI
    ADDQ R9, BX
    DECQ R11
    JNZ avg64_loop
    VZEROUPPER
    RET
