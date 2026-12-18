//go:build amd64 && !noasm

#include "textflag.h"

// func cabacDecodeBinAsm(c *cabac, ctx int) uint32
//
// H.264/HEVC CABAC 常规 bin 解码热路径。cabac 字段偏移：
// low=0 rng=4 data.ptr=8 data.len=16 pos=32 state[179]=40。
TEXT ·cabacDecodeBinAsm(SB), NOSPLIT, $0-20
	MOVQ c+0(FP), R10
	MOVQ ctx+8(FP), R11
	LEAQ 40(R10)(R11*1), R11
	MOVBLZX (R11), R12
	MOVL 4(R10), R9
	MOVL 0(R10), R13

	MOVL R9, DX
	SHRL $6, DX
	ANDL $3, DX
	SHLL $10, DX
	MOVL R12, R8
	SHLL $2, R8
	ADDL R8, DX
	MOVQ $·binNext(SB), R8
	MOVL (R8)(DX*1), AX
	MOVL AX, BX
	ANDL $0xff, BX
	SUBL BX, R9

	MOVL R9, DX
	SHLL $17, DX
	SUBL R13, DX
	SARL $31, DX
	MOVL R9, R8
	SHLL $17, R8
	ANDL DX, R8
	SUBL R8, R13
	SUBL R9, BX
	ANDL DX, BX
	ADDL BX, R9

	MOVL DX, R8
	ANDL $7, R8
	ADDL $8, R8
	MOVL R8, CX
	MOVL AX, R8
	SHRL CL, R8
	ANDL $0x7f, R8
	MOVB R8, (R11)

	ANDL $1, DX
	XORL DX, R12
	ANDL $1, R12

	MOVL R9, R8
	ANDL $511, R8
	MOVQ $·renormShift(SB), R15
	MOVBLZX (R15)(R8*1), CX
	MOVQ $·renormVal(SB), R15
	MOVWLZX (R15)(R8*2), R9
	MOVL R9, 4(R10)
	SHLL CL, R13

	TESTL $0xffff, R13
	JNZ finished
	TESTL R13, R13
	JNZ tz_nonzero
	MOVL $16, R8
	JMP have_i
tz_nonzero:
	BSFL R13, R8
	SUBL $16, R8
have_i:
	MOVQ 8(R10), DI
	MOVQ 16(R10), R15
	MOVQ 32(R10), SI
	LEAQ 1(SI), AX
	CMPQ AX, R15
	JAE slow_read
	MOVBLZX (DI)(SI*1), BX
	MOVBLZX 1(DI)(SI*1), R9
	JMP got_bytes
slow_read:
	XORL BX, BX
	CMPQ SI, R15
	JAE no_b0
	MOVBLZX (DI)(SI*1), BX
no_b0:
	XORL R9, R9
	CMPQ AX, R15
	JAE no_b1
	MOVBLZX 1(DI)(SI*1), R9
no_b1:
got_bytes:
	SHLL $9, BX
	SHLL $1, R9
	ADDL R9, BX
	SUBL $65535, BX
	ADDL $2, SI
	MOVQ SI, 32(R10)
	MOVL R8, CX
	SHLL CL, BX
	ADDL BX, R13
finished:
	MOVL R13, 0(R10)
	MOVL R12, ret+16(FP)
	RET
