//go:build amd64 && !noasm

#include "textflag.h"

DATA ·zeroQuantACMask+0(SB)/8, $0xffffffffffff0000
DATA ·zeroQuantACMask+8(SB)/8, $0xffffffffffffffff
DATA ·zeroQuantACMask+16(SB)/8, $0xffffffffffffffff
DATA ·zeroQuantACMask+24(SB)/8, $0xffffffffffffffff
GLOBL ·zeroQuantACMask(SB), RODATA|NOPTR, $32

// 二级 8×8 判定由原 Go 代码执行，这里只成组检查一级阈值。
TEXT ·zeroQuantBlocksAVX2(SB), NOSPLIT, $0-40
    MOVQ q+0(FP), AX
    MOVQ thr+8(FP), BX
    MOVQ blocks+16(FP), CX
    MOVQ keepDC+24(FP), DX
    XORQ SI, SI
    MOVQ $1, DI
    VBROADCASTI128 (BX), Y1
    VPCMPEQW Y2, Y2, Y2
    TESTQ DX, DX
    JZ block
    VMOVDQU ·zeroQuantACMask(SB), Y2
block:
    VPABSW 32(AX), Y3
    VPAND Y2, Y3, Y3
    // 把 -32768 的绝对值 32768 按无符号解释，阈值是 uint16。
    VPMINUW Y1, Y3, Y4
    VPCMPEQW Y3, Y4, Y4
    VPMOVMSKB Y4, R8
    CMPL R8, $-1
    JNE advance
    ORQ DI, SI
advance:
    SHLQ $1, DI
    ADDQ $64, AX
    DECQ CX
    JNZ block
    MOVQ SI, zero+32(FP)
    VZEROUPPER
    RET
