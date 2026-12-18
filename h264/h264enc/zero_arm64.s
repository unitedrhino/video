//go:build arm64 && !noasm

// 文件说明：NEON 死区判断。ABS 的-32768位模式作为无符号32768比较。
#include "textflag.h"
#include "go_asm.h"

#define ZERO_CHECK \
	WORD $0x4e60b800; \
	WORD $0x4e60b821; \
	WORD $0x6e623400; \
	WORD $0x6e623421
#define REDUCE_ZERO \
	VORR V1.B16, V0.B16, V0.B16; \
	WORD $0x6e70a803; \
	VMOV V3.H[0], R8

TEXT ·isZero16NEON(SB), NOSPLIT, $0-25
	MOVD dat+0(FP), R0
	MOVD thr+8(FP), R1
	MOVD skip+16(FP), R2
	VLD1 (R0), [V0.H8, V1.H8]
	VLD1 (R1), [V2.H8]
	ZERO_CHECK
	CBZ R2, reduce
	WORD $0x4e021fe0 // INS V0.H[0], WZR
reduce:
	REDUCE_ZERO
	MOVD $0, R9
	CBNZ R8, done
	MOVD $1, R9
done:
	MOVB R9, ret+24(FP)
	RET

TEXT ·zeroQuantBlocksNEON(SB), NOSPLIT, $0-40
	MOVD q+0(FP), R0
	MOVD thr+8(FP), R1
	MOVD blocks+16(FP), R2
	MOVD keepDC+24(FP), R3
	ADD $quantT_dq, R0
	VLD1 (R1), [V2.H8]
	MOVD ZR, R4
	MOVD $1, R5
loop:
	VLD1 (R0), [V0.H8, V1.H8]
	ZERO_CHECK
	CBZ R3, reduceBlock
	WORD $0x4e021fe0
reduceBlock:
	REDUCE_ZERO
	CBNZ R8, next
	ORR R5, R4
next:
	LSL $1, R5
	ADD $quantT__size, R0
	SUB $1, R2
	CBNZ R2, loop
	MOVD R4, zero+32(FP)
	RET
