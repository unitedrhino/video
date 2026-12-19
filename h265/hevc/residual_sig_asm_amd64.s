//go:build amd64 && !noasm

// 文件说明：子块 sig_coeff_flag 解码循环手写 amd64 汇编。热状态
// low/rng/sigBits/位掩码/上下文指针/表基址驻留寄存器，内联重归一化与
// refillShifted；与扰动前的 Go 循环逐 bin 等价。

#include "textflag.h"

// func decodeSigCoeffFlagsAsm(io *sigFlagAsmIO)
// io 偏移: state0 ctxRow8 data16 dataLen24 pos32 low40 rng48
//          sigBits56 bitMask64 infer72
TEXT ·decodeSigCoeffFlagsAsm(SB), NOSPLIT, $32-8
	MOVQ io+0(FP), R10
	MOVQ 0(R10), R12          // state base
	MOVQ 8(R10), R14          // ctxRow start
	MOVQ 16(R10), R11
	MOVQ R11, 8(SP)           // data ptr
	MOVQ 24(R10), R11
	MOVQ R11, 0(SP)           // dataLen
	MOVQ 32(R10), R11
	MOVQ R11, 16(SP)          // pos
	MOVQ 40(R10), AX          // low
	MOVQ 48(R10), BX          // rng
	MOVQ 56(R10), DI          // sigBits
	MOVQ 64(R10), R13         // bitMask
	MOVQ 72(R10), R11
	MOVQ R11, 24(SP)          // infer
	LEAQ ·binNext(SB), R10

sigflag_loop:
	CMPQ R13, $1
	JNE sigflag_decode
	CMPQ 24(SP), $0
	JE sigflag_decode
	TESTW $0xfffe, DI
	JNE sigflag_decode
	ORQ $1, DI                // DC 推断: sig_coeff_flag[0]=1 不编码
	JMP sigflag_next

sigflag_decode:
	MOVBLZX (R14), CX         // 上下文字节偏移
	ADDQ R12, CX
	MOVBLZX (CX), DX          // s
	MOVL BX, SI
	SHRL $6, SI
	ANDL $3, SI
	SHLL $8, SI
	ADDQ DX, SI
	MOVL (R10)(SI*4), R15     // next
	MOVBLZX R15, R11          // lps
	SUBL R11, BX              // rr = rng - lps
	MOVL BX, R8
	SHLL $17, R8
	SUBL AX, R8
	SARL $31, R8              // mask
	MOVL BX, R9
	SHLL $17, R9
	ANDL R8, R9
	SUBL R9, AX               // low -= (rr<<17)&mask
	SUBL BX, R11              // lps-rr
	ANDL R8, R11
	ADDL BX, R11
	MOVL R11, BX              // rng = rr + ((lps-rr)&mask)
	// sigBits |= bin << k（bin=(s^mask)&1，用位掩码无分支更新）
	MOVL DX, SI
	XORL R8, SI
	ANDL $1, SI
	NEGQ SI
	ANDQ R13, SI
	ORQ SI, DI
	// state = next >> (8 + mask&7) & 0x7f；CX 为状态字节指针，先挪到 R9
	MOVQ CX, R9
	ANDL $7, R8
	ADDL $8, R8
	MOVQ R8, CX
	SHRQ CL, R15
	ANDL $0x7f, R15
	MOVB R15, (R9)
	// renormShift[rng&511]
	MOVL BX, SI
	ANDL $511, SI
	LEAQ ·renormShift(SB), R11
	MOVBLZX (R11)(SI*1), CX
	SHLL CL, BX
	SHLL CL, AX
	TESTW AX, AX
	JNE sigflag_next
	// refillShifted
	MOVL AX, DX
	BTSQ $32, DX
	BSFQ DX, CX
	SUBQ $16, CX              // i
	MOVQ 16(SP), R11          // pos
	MOVQ 0(SP), R9            // dataLen
	MOVQ 8(SP), R8            // data ptr
	LEAQ 1(R11), DX
	CMPQ DX, R9
	JGE sigflag_tail
	MOVBLZX (R8)(R11*1), DX
	SHLL $9, DX
	MOVBLZX 1(R8)(R11*1), SI
	JMP sigflag_have
sigflag_tail:
	XORL DX, DX
	CMPQ R11, R9
	JGE sigflag_t0
	MOVBLZX (R8)(R11*1), DX
sigflag_t0:
	SHLL $9, DX
	LEAQ 1(R11), SI
	CMPQ SI, R9
	JGE sigflag_t1
	MOVBLZX 1(R8)(R11*1), SI
	JMP sigflag_have
sigflag_t1:
	XORL SI, SI
sigflag_have:
	LEAL (DX)(SI*2), DX
	SUBL $65535, DX
	SHLL CL, DX
	ADDL DX, AX
	ADDQ $2, R11
	MOVQ R11, 16(SP)

sigflag_next:
	DECQ R14
	SHRQ $1, R13
	JNE sigflag_loop

	MOVQ io+0(FP), R10
	MOVQ AX, 40(R10)
	MOVQ BX, 48(R10)
	MOVQ DI, 56(R10)
	MOVQ 16(SP), R11
	MOVQ R11, 32(R10)
	RET
