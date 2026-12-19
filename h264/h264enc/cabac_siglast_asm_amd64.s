//go:build amd64 && !noasm

// 实现要点：状态索引用 LEA 合并平移，状态转移直接写行移位低位字节；
// MPS/LPS 选择用 TEST+LEA+CMOV 无分支完成（约四成 bin 与 MPS 不同，消除
// 预测失败；进入每个 bin 前 queue<0，rng≥256 时跳过重归一化查表与输出）。
#include "textflag.h"

// func writeSigLastBatchedAsm(c *cabacEncoder, last, count, sigMask, sigBase, lastBase int)
// cabacEncoder 偏移: low0 rng8 queue16 outstanding24 buf.ptr32 buf.len40
// buf.cap48 pos56 state72（由 TestCABACEncoderAsmLayout 固定）。
TEXT ·writeSigLastBatchedAsm(SB), NOSPLIT, $16-48
	MOVQ c+0(FP), R10
	LEAQ 72(R10), R15         // state base
	MOVQ 32(R10), R8          // buf.ptr
	MOVQ R8, 0(SP)            // buf start
	MOVQ 40(R10), R11         // buf.len
	ADDQ R11, R8              // write cursor
	MOVQ 0(R10), AX           // low
	MOVQ 8(R10), BX           // rng
	MOVQ 16(R10), R13         // queue
	MOVQ 24(R10), R11         // outstanding
	MOVQ R11, 8(SP)
	MOVQ sigMask+24(FP), DI
	MOVQ sigBase+32(FP), R9
	ADDQ R15, R9
	MOVQ lastBase+40(FP), R11
	ADDQ R15, R11
	MOVQ R11, R15             // lastPtr
	MOVQ last+8(FP), R14      // end = min(last, count-2)
	MOVQ count+16(FP), R11
	SUBQ $2, R11
	CMPQ R14, R11
	JLE sig_end_ok
	MOVQ R11, R14
sig_end_ok:
	ADDQ R9, R14              // endPtr
	LEAQ ·cabacDecisionRowFlat(SB), R11
	LEAQ ·cabacRenormPack(SB), R12
sigloop:
	CMPQ R9, R14
	JAE tail
	TESTQ $1, DI
	JZ zero_pos
	MOVBLZX (R9), DX
	MOVL BX, SI
	SHRL $6, SI
	ANDL $3, SI
	LEAL (SI)(DX*4), R10
	MOVL (R11)(R10*4), R10
	MOVBLZX R10, SI
	SUBQ SI, BX
	SHRQ $16, R10
	MOVB R10, (R9)
	TESTQ $1, DX
	LEAQ (AX)(BX*1), R10
	CMOVQEQ R10, AX
	CMOVQEQ SI, BX
	CMPQ BX, $256
	JGE nz_sig1_done
	MOVL BX, SI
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
	MOVBLZX SI, DX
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
	MOVL BX, SI
	SHRL $6, SI
	ANDL $3, SI
	LEAL (SI)(DX*4), R10
	MOVL (R11)(R10*4), R10
	MOVBLZX R10, SI
	SUBQ SI, BX
	SHRQ $8, R10
	MOVB R10, (R15)
	TESTQ $1, DX
	LEAQ (AX)(BX*1), R10
	CMOVQNE R10, AX
	CMOVQNE SI, BX
	CMPQ BX, $256
	JGE nz_last0_done
	MOVL BX, SI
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
	MOVBLZX SI, DX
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
	MOVL BX, SI
	SHRL $6, SI
	ANDL $3, SI
	LEAL (SI)(DX*4), R10
	MOVL (R11)(R10*4), R10
	MOVBLZX R10, SI
	SUBQ SI, BX
	SHRQ $8, R10
	MOVB R10, (R9)
	TESTQ $1, DX
	LEAQ (AX)(BX*1), R10
	CMOVQNE R10, AX
	CMOVQNE SI, BX
	CMPQ BX, $256
	JGE z_sig0_done
	MOVL BX, SI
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
	MOVBLZX SI, DX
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
	MOVL BX, SI
	SHRL $6, SI
	ANDL $3, SI
	LEAL (SI)(DX*4), R10
	MOVL (R11)(R10*4), R10
	MOVBLZX R10, SI
	SUBQ SI, BX
	SHRQ $16, R10
	MOVB R10, (R9)
	TESTQ $1, DX
	LEAQ (AX)(BX*1), R10
	CMOVQEQ R10, AX
	CMOVQEQ SI, BX
	CMPQ BX, $256
	JGE tsig1_done
	MOVL BX, SI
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
	MOVBLZX SI, DX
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
	MOVL BX, SI
	SHRL $6, SI
	ANDL $3, SI
	LEAL (SI)(DX*4), R10
	MOVL (R11)(R10*4), R10
	MOVBLZX R10, SI
	SUBQ SI, BX
	SHRQ $8, R10
	MOVB R10, (R9)
	TESTQ $1, DX
	LEAQ (AX)(BX*1), R10
	CMOVQNE R10, AX
	CMOVQNE SI, BX
	CMPQ BX, $256
	JGE tsig0_done
	MOVL BX, SI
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
	MOVBLZX SI, DX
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
	MOVQ last+8(FP), SI
	MOVQ count+16(FP), DX
	SUBQ $1, DX
	CMPQ SI, DX
	JGE tail_infer
	MOVBLZX (R15), DX
	MOVL BX, SI
	SHRL $6, SI
	ANDL $3, SI
	LEAL (SI)(DX*4), R10
	MOVL (R11)(R10*4), R10
	MOVBLZX R10, SI
	SUBQ SI, BX
	SHRQ $16, R10
	MOVB R10, (R15)
	TESTQ $1, DX
	LEAQ (AX)(BX*1), R10
	CMOVQEQ R10, AX
	CMOVQEQ SI, BX
	CMPQ BX, $256
	JGE tlast1_done
	MOVL BX, SI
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
	MOVBLZX SI, DX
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
	MOVL BX, SI
	SHRL $6, SI
	ANDL $3, SI
	LEAL (SI)(DX*4), R10
	MOVL (R11)(R10*4), R10
	MOVBLZX R10, SI
	SUBQ SI, BX
	SHRQ $8, R10
	MOVB R10, (R15)
	TESTQ $1, DX
	LEAQ (AX)(BX*1), R10
	CMOVQNE R10, AX
	CMOVQNE SI, BX
	CMPQ BX, $256
	JGE tlast0_done
	MOVL BX, SI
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
	MOVBLZX SI, DX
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
	MOVQ c+0(FP), R10
	MOVQ 0(SP), R11
	SUBQ R11, R8
	MOVQ R8, 40(R10)          // buf.len
	MOVQ R8, 56(R10)          // pos
	MOVQ AX, 0(R10)           // low
	MOVQ BX, 8(R10)           // rng
	MOVQ R13, 16(R10)         // queue
	MOVQ 8(SP), R11
	MOVQ R11, 24(R10)         // outstanding
	RET
