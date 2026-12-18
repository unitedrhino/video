//go:build amd64 && !noasm

#include "textflag.h"
#include "funcdata.h"

// func cabacDecisionAsm(c *cabacEncoder, ctx int, bit bool)
//
// cabacEncoder int 字段为 64 位：low=0 rng=8 queue=16 outstanding=24
// buf.ptr=32 buf.len=40 buf.cap=48 pos=56 start=64 state[460]=72。
TEXT ·cabacDecisionAsm(SB), NOSPLIT, $32-24
	NO_LOCAL_POINTERS
	MOVQ c+0(FP), R10
	MOVQ ctx+8(FP), R11
	MOVBLZX bit+16(FP), BX
	LEAQ 72(R10)(R11*1), R11
	MOVBLZX (R11), R15
	MOVQ 8(R10), R13
	MOVQ 0(R10), R12

	MOVQ R15, R8
	SHLL $2, R8
	MOVQ R13, DX
	SHRQ $6, DX
	ANDL $3, DX
	ORL  DX, R8
	ANDL $511, R8
	MOVQ $·cabacDecisionRowFlat(SB), R9
	MOVL (R9)(R8*4), AX
	MOVL AX, R9
	ANDL $0xff, R9
	SUBQ R9, R13

	MOVQ R15, R8
	ANDL $1, R8
	CMPQ BX, R8
	JE   mps_path
	ADDQ R13, R12
	MOVQ R9, R13
	JMP  state_path
mps_path:
state_path:
	TESTQ BX, BX
	JZ   state0
	SHRL $16, AX
	JMP  store_state
state0:
	SHRL $8, AX
store_state:
	MOVB AL, (R11)

	MOVQ R13, R8
	ANDL $511, R8
	MOVQ $·cabacRenormPack(SB), R9
	MOVL (R9)(R8*4), AX
	MOVL AX, DX
	ANDL $7, DX
	SHRQ $3, AX
	MOVQ AX, R13
	MOVL DX, CX
	SHLQ CL, R12

	MOVQ 16(R10), R8
	ADDQ DX, R8
	TESTQ R8, R8
	JGE  emit_path
	MOVQ R8, 16(R10)
	MOVQ R12, 0(R10)
	MOVQ R13, 8(R10)
	RET

emit_path:
	LEAQ 10(R8), CX
	MOVQ R12, DX
	MOVQ DX, AX
	SHRQ CL, AX
	MOVQ $1, R9
	SHLQ CL, R9
	DECQ R9
	ANDQ R9, DX
	MOVQ DX, 0(R10)
	MOVQ R13, 8(R10)
	SUBQ $8, R8
	MOVQ R8, 16(R10)

	MOVL AX, R9
	ANDL $0xff, R9
	CMPL R9, $0xff
	JNE  emit_ready
	INCQ 24(R10)
	RET

emit_ready:
	MOVQ 40(R10), R8
	MOVQ 24(R10), R9
	LEAQ 1(R8)(R9*1), DX
	CMPQ DX, 48(R10)
	JA   emit_fallback

	MOVQ 32(R10), DI
	MOVQ AX, DX
	SHRQ $8, DX
	TESTQ R8, R8
	JZ   no_prev
	LEAQ -1(DI)(R8*1), R11
	MOVBLZX (R11), SI
	ADDL DX, SI
	MOVB SI, (R11)
no_prev:
	SUBL $1, DX
	TESTQ R9, R9
	JZ   no_pending
pending_loop:
	MOVB DX, (DI)(R8*1)
	INCQ R8
	DECQ R9
	JNZ  pending_loop
no_pending:
	MOVB AX, (DI)(R8*1)
	INCQ R8
	MOVQ R8, 40(R10)
	MOVQ R8, 56(R10)
	MOVQ $0, 24(R10)
	RET

emit_fallback:
	MOVQ R10, 0(SP)
	MOVQ AX, 8(SP)
	CALL ·cabacEmitFallback(SB)
	RET
