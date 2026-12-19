//go:build amd64 && !noasm

// 实现要点：状态索引用 LEA 合并平移，状态更新直接写字节；MPS/LPS 选择
// 改为掩码算术（无分支，避免约四成不匹配导致的预测失败）；rng≥256 时
// 跳过重归一化查表与输出检查（进入每个 bin 前 queue<0）。
#include "textflag.h"

// func writeLevelsBatchedAsm(io *levelsAsmIO)
TEXT ·writeLevelsBatchedAsm(SB), NOSPLIT, $96-8
	MOVQ io+0(FP), R10
	MOVQ 0(R10), R15          // state base
	MOVQ 8(R10), R8           // buf base
	MOVQ R8, 0(SP)            // buf start
	MOVQ 16(R10), R11         // bufLen
	ADDQ R11, R8              // write cursor
	MOVQ 24(R10), AX          // low
	MOVQ 32(R10), BX          // rng
	MOVQ 40(R10), R13         // queue
	MOVQ 48(R10), R11
	MOVQ R11, 8(SP)           // outstanding
	MOVQ 56(R10), SI          // coeffs base
	MOVQ SI, 64(SP)           // coeffs start
	MOVQ 64(R10), R9          // coeffLen
	DECQ R9
	SHLQ $1, R9
	ADDQ SI, R9               // last coeff pointer
	MOVQ 72(R10), R11         // levelBase
	MOVQ R11, 72(SP)
	XORQ DI, DI               // node = 0
	LEAQ ·cabacDecisionRowFlat(SB), R14
	LEAQ ·cabacRenormPack(SB), R11

levels_loop:
	CMPQ R9, 64(SP)
	JLT finish
	MOVWQSX (R9), DX
	MOVQ DX, 24(SP)           // coeff(int64)
	MOVQ DX, R10
	SARQ $63, R10
	XORQ R10, DX
	SUBQ R10, DX              // value = abs(coeff)
	MOVQ DX, 16(SP)           // value
	LEAQ ·absLevel1Tab(SB), R10
	MOVQ (R10)(DI*8), R10
	ADDQ 72(SP), R10
	ADDQ R15, R10
	MOVQ R10, R12             // ctx0 pointer
	CMPQ DX, $1
	JLE value_one
	MOVBLZX (R12), DX
	MOVL BX, SI
	SHRL $6, SI
	ANDL $3, SI
	LEAL (SI)(DX*4), R10
	MOVL (R14)(R10*4), R10
	MOVBLZX R10, SI
	SUBQ SI, BX
	SHRQ $16, R10
	MOVB R10, (R12)
	ANDL $1, DX
	XORL $1, DX
	NEGQ DX
	MOVQ BX, R10
	ANDQ DX, R10
	ADDQ R10, AX
	SUBQ BX, SI
	ANDQ DX, SI
	ADDQ SI, BX
	CMPQ BX, $256
	JGE gt1_first_done
	MOVL BX, SI
	MOVL (R11)(SI*4), R10
	MOVQ R10, CX
	ANDL $7, CX
	SHRQ $3, R10
	MOVQ R10, BX
	SHLQ CL, AX
	ADDQ CX, R13
	CMPQ R13, $0
	JL gt1_first_done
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
	JNE gt1_first_out_emit
	INCQ 8(SP)
	JMP gt1_first_out_done
gt1_first_out_emit:
	MOVQ SI, R10
	SHRQ $8, R10
	CMPQ R8, 0(SP)
	JE gt1_first_out_noprev
	LEAQ -1(R8), DX
	ADDB R10, (DX)
gt1_first_out_noprev:
	MOVQ 8(SP), CX
	TESTQ CX, CX
	JZ gt1_first_out_noout
	DECQ R10
gt1_first_out_flush:
	MOVB R10, (R8)
	INCQ R8
	DECQ CX
	JNZ gt1_first_out_flush
gt1_first_out_noout:
	MOVQ $0, 8(SP)
	MOVB SI, (R8)
	INCQ R8
gt1_first_out_done:
gt1_first_done:
	LEAQ ·absLevelGT1Tab(SB), R10
	MOVQ (R10)(DI*8), R10
	ADDQ 72(SP), R10
	ADDQ R15, R10
	MOVQ R10, R12             // ctx1 pointer
	MOVQ 16(SP), R10
	CMPQ R10, $15
	JLE gt1_min_done
	MOVQ $15, R10
gt1_min_done:
	SUBQ $2, R10
	MOVQ R10, 32(SP)          // j counter
gt1_unary_loop:
	MOVQ 32(SP), R10
	TESTQ R10, R10
	JLE gt1_unary_loop_end
	MOVBLZX (R12), DX
	MOVL BX, SI
	SHRL $6, SI
	ANDL $3, SI
	LEAL (SI)(DX*4), R10
	MOVL (R14)(R10*4), R10
	MOVBLZX R10, SI
	SUBQ SI, BX
	SHRQ $16, R10
	MOVB R10, (R12)
	ANDL $1, DX
	XORL $1, DX
	NEGQ DX
	MOVQ BX, R10
	ANDQ DX, R10
	ADDQ R10, AX
	SUBQ BX, SI
	ANDQ DX, SI
	ADDQ SI, BX
	CMPQ BX, $256
	JGE gt1_unary_done
	MOVL BX, SI
	MOVL (R11)(SI*4), R10
	MOVQ R10, CX
	ANDL $7, CX
	SHRQ $3, R10
	MOVQ R10, BX
	SHLQ CL, AX
	ADDQ CX, R13
	CMPQ R13, $0
	JL gt1_unary_done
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
	JNE gt1_unary_out_emit
	INCQ 8(SP)
	JMP gt1_unary_out_done
gt1_unary_out_emit:
	MOVQ SI, R10
	SHRQ $8, R10
	CMPQ R8, 0(SP)
	JE gt1_unary_out_noprev
	LEAQ -1(R8), DX
	ADDB R10, (DX)
gt1_unary_out_noprev:
	MOVQ 8(SP), CX
	TESTQ CX, CX
	JZ gt1_unary_out_noout
	DECQ R10
gt1_unary_out_flush:
	MOVB R10, (R8)
	INCQ R8
	DECQ CX
	JNZ gt1_unary_out_flush
gt1_unary_out_noout:
	MOVQ $0, 8(SP)
	MOVB SI, (R8)
	INCQ R8
gt1_unary_out_done:
gt1_unary_done:
	SUBQ $1, 32(SP)
	JMP gt1_unary_loop
gt1_unary_loop_end:
	MOVQ 16(SP), R10
	CMPQ R10, $15
	JGE gt1_bypass
	MOVBLZX (R12), DX
	MOVL BX, SI
	SHRL $6, SI
	ANDL $3, SI
	LEAL (SI)(DX*4), R10
	MOVL (R14)(R10*4), R10
	MOVBLZX R10, SI
	SUBQ SI, BX
	SHRQ $8, R10
	MOVB R10, (R12)
	ANDL $1, DX
	NEGQ DX
	MOVQ BX, R10
	ANDQ DX, R10
	ADDQ R10, AX
	SUBQ BX, SI
	ANDQ DX, SI
	ADDQ SI, BX
	CMPQ BX, $256
	JGE gt1_term_done
	MOVL BX, SI
	MOVL (R11)(SI*4), R10
	MOVQ R10, CX
	ANDL $7, CX
	SHRQ $3, R10
	MOVQ R10, BX
	SHLQ CL, AX
	ADDQ CX, R13
	CMPQ R13, $0
	JL gt1_term_done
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
	JNE gt1_term_out_emit
	INCQ 8(SP)
	JMP gt1_term_out_done
gt1_term_out_emit:
	MOVQ SI, R10
	SHRQ $8, R10
	CMPQ R8, 0(SP)
	JE gt1_term_out_noprev
	LEAQ -1(R8), DX
	ADDB R10, (DX)
gt1_term_out_noprev:
	MOVQ 8(SP), CX
	TESTQ CX, CX
	JZ gt1_term_out_noout
	DECQ R10
gt1_term_out_flush:
	MOVB R10, (R8)
	INCQ R8
	DECQ CX
	JNZ gt1_term_out_flush
gt1_term_out_noout:
	MOVQ $0, 8(SP)
	MOVB SI, (R8)
	INCQ R8
gt1_term_out_done:
gt1_term_done:
	JMP gt1_node
gt1_bypass:
	MOVQ 16(SP), R10
	SUBQ $15, R10
	ADDL $1, R10
	MOVL R10, R10
	MOVQ R10, 40(SP)          // v
	MOVL R10, DX
	BSRL DX, DX               // k = floor(log2(v))
	LEAQ ·cabacBypassLUT(SB), R10
	MOVL (R10)(DX*4), SI      // lut[k]
	MOVQ 40(SP), R10
	ADDL R10, SI              // x = lut[k] + v (uint32)
	MOVQ SI, 56(SP)           // x
	LEAQ 1(DX)(DX*1), DX      // k = 2*k + 1
	MOVQ DX, 48(SP)           // k
	DECQ DX
	ANDQ $7, DX
	INCQ DX
	MOVQ DX, 32(SP)           // i
bypass_loop:
	MOVQ 48(SP), DX
	MOVQ 32(SP), R10
	SUBQ R10, DX
	MOVQ DX, 48(SP)           // k -= i
	MOVQ R10, CX
	SHLQ CL, AX
	MOVQ 56(SP), SI
	MOVQ DX, CX
	SHRQ CL, SI
	ANDL $0xff, SI
	MOVL BX, R10
	IMULL SI, R10
	ADDQ R10, AX
	MOVQ R13, R10
	ADDQ 32(SP), R10          // q = queue + i
	CMPQ R10, $0
	JGE bypass_emit
	MOVQ R10, R13             // queue = q
	CMPQ 48(SP), $0
	JLE bypass_done
	MOVQ $8, 32(SP)
	JMP bypass_loop
bypass_emit:
	MOVQ R10, CX
	ADDQ $10, CX
	MOVQ AX, SI
	SHRQ CL, SI               // out
	ANDL $31, CX
	LEAQ ·cabacLowMask(SB), R12
	MOVQ (R12)(CX*8), R12
	ANDQ R12, AX
	SUBQ $8, R10
	MOVQ R10, R13             // queue = q - 8
	MOVBLZX SI, DX
	CMPQ DX, $0xff
	JNE bypass_out_emit
	INCQ 8(SP)
	JMP bypass_out_done
bypass_out_emit:
	MOVQ SI, R10
	SHRQ $8, R10
	CMPQ R8, 0(SP)
	JE bypass_out_noprev
	LEAQ -1(R8), DX
	ADDB R10, (DX)
bypass_out_noprev:
	MOVQ 8(SP), CX
	TESTQ CX, CX
	JZ bypass_out_noout
	DECQ R10
bypass_out_flush:
	MOVB R10, (R8)
	INCQ R8
	DECQ CX
	JNZ bypass_out_flush
bypass_out_noout:
	MOVQ $0, 8(SP)
	MOVB SI, (R8)
	INCQ R8
bypass_out_done:
	CMPQ 48(SP), $0
	JLE bypass_done
	MOVQ $8, 32(SP)
	JMP bypass_loop
bypass_done:
	JMP gt1_node
value_one:
	MOVBLZX (R12), DX
	MOVL BX, SI
	SHRL $6, SI
	ANDL $3, SI
	LEAL (SI)(DX*4), R10
	MOVL (R14)(R10*4), R10
	MOVBLZX R10, SI
	SUBQ SI, BX
	SHRQ $8, R10
	MOVB R10, (R12)
	ANDL $1, DX
	NEGQ DX
	MOVQ BX, R10
	ANDQ DX, R10
	ADDQ R10, AX
	SUBQ BX, SI
	ANDQ DX, SI
	ADDQ SI, BX
	CMPQ BX, $256
	JGE v1_dec_done
	MOVL BX, SI
	MOVL (R11)(SI*4), R10
	MOVQ R10, CX
	ANDL $7, CX
	SHRQ $3, R10
	MOVQ R10, BX
	SHLQ CL, AX
	ADDQ CX, R13
	CMPQ R13, $0
	JL v1_dec_done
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
	JNE v1_dec_out_emit
	INCQ 8(SP)
	JMP v1_dec_out_done
v1_dec_out_emit:
	MOVQ SI, R10
	SHRQ $8, R10
	CMPQ R8, 0(SP)
	JE v1_dec_out_noprev
	LEAQ -1(R8), DX
	ADDB R10, (DX)
v1_dec_out_noprev:
	MOVQ 8(SP), CX
	TESTQ CX, CX
	JZ v1_dec_out_noout
	DECQ R10
v1_dec_out_flush:
	MOVB R10, (R8)
	INCQ R8
	DECQ CX
	JNZ v1_dec_out_flush
v1_dec_out_noout:
	MOVQ $0, 8(SP)
	MOVB SI, (R8)
	INCQ R8
v1_dec_out_done:
v1_dec_done:
	LEAQ ·transitionOneTab(SB), R10
	MOVQ (R10)(DI*8), DI
	JMP sign_part
gt1_node:
	LEAQ ·transitionGT1Tab(SB), R10
	MOVQ (R10)(DI*8), DI
sign_part:
	SHLQ $1, AX
	MOVQ 24(SP), DX
	TESTQ DX, DX
	JNS sign_pos
	ADDQ BX, AX
sign_pos:
	ADDQ $1, R13              // queue++
	CMPQ R13, $0
	JL sign_done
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
	JNE sign_out_emit
	INCQ 8(SP)
	JMP sign_out_done
sign_out_emit:
	MOVQ SI, R10
	SHRQ $8, R10
	CMPQ R8, 0(SP)
	JE sign_out_noprev
	LEAQ -1(R8), DX
	ADDB R10, (DX)
sign_out_noprev:
	MOVQ 8(SP), CX
	TESTQ CX, CX
	JZ sign_out_noout
	DECQ R10
sign_out_flush:
	MOVB R10, (R8)
	INCQ R8
	DECQ CX
	JNZ sign_out_flush
sign_out_noout:
	MOVQ $0, 8(SP)
	MOVB SI, (R8)
	INCQ R8
sign_out_done:
sign_done:
	SUBQ $2, R9
	JMP levels_loop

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
