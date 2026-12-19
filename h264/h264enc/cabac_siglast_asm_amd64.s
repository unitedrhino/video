//go:build amd64 && !noasm

#include "textflag.h"

// func writeSigLastBatchedAsm(io *sigLastAsmIO)
TEXT ·writeSigLastBatchedAsm(SB), NOSPLIT, $16-8
	MOVQ io+0(FP), R10
	MOVQ 0(R10), SI
	MOVQ 8(R10), R8
	MOVQ R8, 0(SP)
	MOVQ 16(R10), R11
	ADDQ R11, R8
	MOVQ 24(R10), AX
	MOVQ 32(R10), BX
	MOVQ 40(R10), R13
	MOVQ 48(R10), R11
	MOVQ R11, 8(SP)
	MOVQ 56(R10), DI
	MOVQ 88(R10), R9
	ADDQ SI, R9
	MOVQ 96(R10), R15
	ADDQ SI, R15
	MOVQ 64(R10), R14
	ADDQ R9, R14
	LEAQ ·cabacDecisionRowFlat(SB), R11
	LEAQ ·cabacRenormPack(SB), R12
sigloop:
	CMPQ R9, R14
	JAE tail
	TESTQ $1, DI
	JZ zero_pos
	MOVBLZX (R9), DX
	MOVQ BX, SI
	SHRQ $6, SI
	ANDL $3, SI
	MOVL DX, R10
	SHLL $2, R10
	ORL SI, R10
	MOVL (R11)(R10*4), R10
	MOVL R10, SI
	ANDL $0xff, SI
	SUBQ SI, BX
	TESTQ $1, DX
	JNZ nz_sig1_mps
	ADDQ BX, AX
	MOVQ SI, BX
	JMP nz_sig1_st
nz_sig1_mps:
nz_sig1_st:
	SHRQ $16, R10
	MOVB R10, (R9)
	CMPQ BX, $256
	JGE nz_sig1_done
	MOVQ BX, SI
	ANDL $511, SI
	MOVL (R12)(SI*4), R10
	MOVQ R10, CX
	ANDL $7, CX
	SHRQ $3, R10
	MOVQ R10, BX
	SHLQ CL, AX
	ADDQ CX, R13
	CMPQ R13, $0
	JL nz_sig1_done
	MOVQ R13, CX
	ADDQ $10, CX
	MOVQ AX, SI
	SHRQ CL, SI
	ANDL $31, CX
	LEAQ ·cabacLowMask(SB), R10
	MOVQ (R10)(CX*8), R10
	ANDQ R10, AX
	SUBQ $8, R13
	MOVQ SI, DX
	ANDL $0xff, DX
	CMPQ DX, $0xff
	JNE nz_sig1_emit
	INCQ 8(SP)
	JMP nz_sig1_done
nz_sig1_emit:
	MOVQ SI, R10
	SHRQ $8, R10
	CMPQ R8, 0(SP)
	JE nz_sig1_noprev
	LEAQ -1(R8), DX
	ADDB R10, (DX)
nz_sig1_noprev:
	MOVQ 8(SP), CX
	TESTQ CX, CX
	JZ nz_sig1_noout
	DECQ R10
nz_sig1_flush:
	MOVB R10, (R8)
	INCQ R8
	DECQ CX
	JNZ nz_sig1_flush
nz_sig1_noout:
	MOVQ $0, 8(SP)
	MOVB SI, (R8)
	INCQ R8
nz_sig1_done:
	INCQ R9
	MOVBLZX (R15), DX
	MOVQ BX, SI
	SHRQ $6, SI
	ANDL $3, SI
	MOVL DX, R10
	SHLL $2, R10
	ORL SI, R10
	MOVL (R11)(R10*4), R10
	MOVL R10, SI
	ANDL $0xff, SI
	SUBQ SI, BX
	TESTQ $1, DX
	JZ nz_last0_mps
	ADDQ BX, AX
	MOVQ SI, BX
	JMP nz_last0_st
nz_last0_mps:
nz_last0_st:
	SHRQ $8, R10
	MOVB R10, (R15)
	CMPQ BX, $256
	JGE nz_last0_done
	MOVQ BX, SI
	ANDL $511, SI
	MOVL (R12)(SI*4), R10
	MOVQ R10, CX
	ANDL $7, CX
	SHRQ $3, R10
	MOVQ R10, BX
	SHLQ CL, AX
	ADDQ CX, R13
	CMPQ R13, $0
	JL nz_last0_done
	MOVQ R13, CX
	ADDQ $10, CX
	MOVQ AX, SI
	SHRQ CL, SI
	ANDL $31, CX
	LEAQ ·cabacLowMask(SB), R10
	MOVQ (R10)(CX*8), R10
	ANDQ R10, AX
	SUBQ $8, R13
	MOVQ SI, DX
	ANDL $0xff, DX
	CMPQ DX, $0xff
	JNE nz_last0_emit
	INCQ 8(SP)
	JMP nz_last0_done
nz_last0_emit:
	MOVQ SI, R10
	SHRQ $8, R10
	CMPQ R8, 0(SP)
	JE nz_last0_noprev
	LEAQ -1(R8), DX
	ADDB R10, (DX)
nz_last0_noprev:
	MOVQ 8(SP), CX
	TESTQ CX, CX
	JZ nz_last0_noout
	DECQ R10
nz_last0_flush:
	MOVB R10, (R8)
	INCQ R8
	DECQ CX
	JNZ nz_last0_flush
nz_last0_noout:
	MOVQ $0, 8(SP)
	MOVB SI, (R8)
	INCQ R8
nz_last0_done:
	INCQ R15
	SHRQ $1, DI
	JMP sigloop

zero_pos:
	MOVBLZX (R9), DX
	MOVQ BX, SI
	SHRQ $6, SI
	ANDL $3, SI
	MOVL DX, R10
	SHLL $2, R10
	ORL SI, R10
	MOVL (R11)(R10*4), R10
	MOVL R10, SI
	ANDL $0xff, SI
	SUBQ SI, BX
	TESTQ $1, DX
	JZ z_sig0_mps
	ADDQ BX, AX
	MOVQ SI, BX
	JMP z_sig0_st
z_sig0_mps:
z_sig0_st:
	SHRQ $8, R10
	MOVB R10, (R9)
	CMPQ BX, $256
	JGE z_sig0_done
	MOVQ BX, SI
	ANDL $511, SI
	MOVL (R12)(SI*4), R10
	MOVQ R10, CX
	ANDL $7, CX
	SHRQ $3, R10
	MOVQ R10, BX
	SHLQ CL, AX
	ADDQ CX, R13
	CMPQ R13, $0
	JL z_sig0_done
	MOVQ R13, CX
	ADDQ $10, CX
	MOVQ AX, SI
	SHRQ CL, SI
	ANDL $31, CX
	LEAQ ·cabacLowMask(SB), R10
	MOVQ (R10)(CX*8), R10
	ANDQ R10, AX
	SUBQ $8, R13
	MOVQ SI, DX
	ANDL $0xff, DX
	CMPQ DX, $0xff
	JNE z_sig0_emit
	INCQ 8(SP)
	JMP z_sig0_done
z_sig0_emit:
	MOVQ SI, R10
	SHRQ $8, R10
	CMPQ R8, 0(SP)
	JE z_sig0_noprev
	LEAQ -1(R8), DX
	ADDB R10, (DX)
z_sig0_noprev:
	MOVQ 8(SP), CX
	TESTQ CX, CX
	JZ z_sig0_noout
	DECQ R10
z_sig0_flush:
	MOVB R10, (R8)
	INCQ R8
	DECQ CX
	JNZ z_sig0_flush
z_sig0_noout:
	MOVQ $0, 8(SP)
	MOVB SI, (R8)
	INCQ R8
z_sig0_done:
	INCQ R9
	INCQ R15
	SHRQ $1, DI
	JMP sigloop

tail:
	TESTQ $1, DI
	JZ tail_sig0
	MOVBLZX (R9), DX
	MOVQ BX, SI
	SHRQ $6, SI
	ANDL $3, SI
	MOVL DX, R10
	SHLL $2, R10
	ORL SI, R10
	MOVL (R11)(R10*4), R10
	MOVL R10, SI
	ANDL $0xff, SI
	SUBQ SI, BX
	TESTQ $1, DX
	JNZ tsig1_mps
	ADDQ BX, AX
	MOVQ SI, BX
	JMP tsig1_st
tsig1_mps:
tsig1_st:
	SHRQ $16, R10
	MOVB R10, (R9)
	CMPQ BX, $256
	JGE tsig1_done
	MOVQ BX, SI
	ANDL $511, SI
	MOVL (R12)(SI*4), R10
	MOVQ R10, CX
	ANDL $7, CX
	SHRQ $3, R10
	MOVQ R10, BX
	SHLQ CL, AX
	ADDQ CX, R13
	CMPQ R13, $0
	JL tsig1_done
	MOVQ R13, CX
	ADDQ $10, CX
	MOVQ AX, SI
	SHRQ CL, SI
	ANDL $31, CX
	LEAQ ·cabacLowMask(SB), R10
	MOVQ (R10)(CX*8), R10
	ANDQ R10, AX
	SUBQ $8, R13
	MOVQ SI, DX
	ANDL $0xff, DX
	CMPQ DX, $0xff
	JNE tsig1_emit
	INCQ 8(SP)
	JMP tsig1_done
tsig1_emit:
	MOVQ SI, R10
	SHRQ $8, R10
	CMPQ R8, 0(SP)
	JE tsig1_noprev
	LEAQ -1(R8), DX
	ADDB R10, (DX)
tsig1_noprev:
	MOVQ 8(SP), CX
	TESTQ CX, CX
	JZ tsig1_noout
	DECQ R10
tsig1_flush:
	MOVB R10, (R8)
	INCQ R8
	DECQ CX
	JNZ tsig1_flush
tsig1_noout:
	MOVQ $0, 8(SP)
	MOVB SI, (R8)
	INCQ R8
tsig1_done:
	JMP tail_last
tail_sig0:
	MOVBLZX (R9), DX
	MOVQ BX, SI
	SHRQ $6, SI
	ANDL $3, SI
	MOVL DX, R10
	SHLL $2, R10
	ORL SI, R10
	MOVL (R11)(R10*4), R10
	MOVL R10, SI
	ANDL $0xff, SI
	SUBQ SI, BX
	TESTQ $1, DX
	JZ tsig0_mps
	ADDQ BX, AX
	MOVQ SI, BX
	JMP tsig0_st
tsig0_mps:
tsig0_st:
	SHRQ $8, R10
	MOVB R10, (R9)
	CMPQ BX, $256
	JGE tsig0_done
	MOVQ BX, SI
	ANDL $511, SI
	MOVL (R12)(SI*4), R10
	MOVQ R10, CX
	ANDL $7, CX
	SHRQ $3, R10
	MOVQ R10, BX
	SHLQ CL, AX
	ADDQ CX, R13
	CMPQ R13, $0
	JL tsig0_done
	MOVQ R13, CX
	ADDQ $10, CX
	MOVQ AX, SI
	SHRQ CL, SI
	ANDL $31, CX
	LEAQ ·cabacLowMask(SB), R10
	MOVQ (R10)(CX*8), R10
	ANDQ R10, AX
	SUBQ $8, R13
	MOVQ SI, DX
	ANDL $0xff, DX
	CMPQ DX, $0xff
	JNE tsig0_emit
	INCQ 8(SP)
	JMP tsig0_done
tsig0_emit:
	MOVQ SI, R10
	SHRQ $8, R10
	CMPQ R8, 0(SP)
	JE tsig0_noprev
	LEAQ -1(R8), DX
	ADDB R10, (DX)
tsig0_noprev:
	MOVQ 8(SP), CX
	TESTQ CX, CX
	JZ tsig0_noout
	DECQ R10
tsig0_flush:
	MOVB R10, (R8)
	INCQ R8
	DECQ CX
	JNZ tsig0_flush
tsig0_noout:
	MOVQ $0, 8(SP)
	MOVB SI, (R8)
	INCQ R8
tsig0_done:
tail_last:
	MOVQ io+0(FP), R10
	MOVQ 72(R10), SI
	MOVQ 80(R10), DX
	SUBQ $1, DX
	CMPQ SI, DX
	JGE tail_infer
	MOVBLZX (R15), DX
	MOVQ BX, SI
	SHRQ $6, SI
	ANDL $3, SI
	MOVL DX, R10
	SHLL $2, R10
	ORL SI, R10
	MOVL (R11)(R10*4), R10
	MOVL R10, SI
	ANDL $0xff, SI
	SUBQ SI, BX
	TESTQ $1, DX
	JNZ tlast1_mps
	ADDQ BX, AX
	MOVQ SI, BX
	JMP tlast1_st
tlast1_mps:
tlast1_st:
	SHRQ $16, R10
	MOVB R10, (R15)
	CMPQ BX, $256
	JGE tlast1_done
	MOVQ BX, SI
	ANDL $511, SI
	MOVL (R12)(SI*4), R10
	MOVQ R10, CX
	ANDL $7, CX
	SHRQ $3, R10
	MOVQ R10, BX
	SHLQ CL, AX
	ADDQ CX, R13
	CMPQ R13, $0
	JL tlast1_done
	MOVQ R13, CX
	ADDQ $10, CX
	MOVQ AX, SI
	SHRQ CL, SI
	ANDL $31, CX
	LEAQ ·cabacLowMask(SB), R10
	MOVQ (R10)(CX*8), R10
	ANDQ R10, AX
	SUBQ $8, R13
	MOVQ SI, DX
	ANDL $0xff, DX
	CMPQ DX, $0xff
	JNE tlast1_emit
	INCQ 8(SP)
	JMP tlast1_done
tlast1_emit:
	MOVQ SI, R10
	SHRQ $8, R10
	CMPQ R8, 0(SP)
	JE tlast1_noprev
	LEAQ -1(R8), DX
	ADDB R10, (DX)
tlast1_noprev:
	MOVQ 8(SP), CX
	TESTQ CX, CX
	JZ tlast1_noout
	DECQ R10
tlast1_flush:
	MOVB R10, (R8)
	INCQ R8
	DECQ CX
	JNZ tlast1_flush
tlast1_noout:
	MOVQ $0, 8(SP)
	MOVB SI, (R8)
	INCQ R8
tlast1_done:
	JMP finish
tail_infer:
	TESTQ $1, DI
	JZ finish
	MOVBLZX (R15), DX
	MOVQ BX, SI
	SHRQ $6, SI
	ANDL $3, SI
	MOVL DX, R10
	SHLL $2, R10
	ORL SI, R10
	MOVL (R11)(R10*4), R10
	MOVL R10, SI
	ANDL $0xff, SI
	SUBQ SI, BX
	TESTQ $1, DX
	JZ tlast0_mps
	ADDQ BX, AX
	MOVQ SI, BX
	JMP tlast0_st
tlast0_mps:
tlast0_st:
	SHRQ $8, R10
	MOVB R10, (R15)
	CMPQ BX, $256
	JGE tlast0_done
	MOVQ BX, SI
	ANDL $511, SI
	MOVL (R12)(SI*4), R10
	MOVQ R10, CX
	ANDL $7, CX
	SHRQ $3, R10
	MOVQ R10, BX
	SHLQ CL, AX
	ADDQ CX, R13
	CMPQ R13, $0
	JL tlast0_done
	MOVQ R13, CX
	ADDQ $10, CX
	MOVQ AX, SI
	SHRQ CL, SI
	ANDL $31, CX
	LEAQ ·cabacLowMask(SB), R10
	MOVQ (R10)(CX*8), R10
	ANDQ R10, AX
	SUBQ $8, R13
	MOVQ SI, DX
	ANDL $0xff, DX
	CMPQ DX, $0xff
	JNE tlast0_emit
	INCQ 8(SP)
	JMP tlast0_done
tlast0_emit:
	MOVQ SI, R10
	SHRQ $8, R10
	CMPQ R8, 0(SP)
	JE tlast0_noprev
	LEAQ -1(R8), DX
	ADDB R10, (DX)
tlast0_noprev:
	MOVQ 8(SP), CX
	TESTQ CX, CX
	JZ tlast0_noout
	DECQ R10
tlast0_flush:
	MOVB R10, (R8)
	INCQ R8
	DECQ CX
	JNZ tlast0_flush
tlast0_noout:
	MOVQ $0, 8(SP)
	MOVB SI, (R8)
	INCQ R8
tlast0_done:

finish:
	MOVQ io+0(FP), R10
	MOVQ 0(SP), R11
	SUBQ R11, R8
	MOVQ R8, 16(R10)
	MOVQ AX, 24(R10)
	MOVQ BX, 32(R10)
	MOVQ R13, 40(R10)
	MOVQ 8(SP), R11
	MOVQ R11, 48(R10)
	RET
