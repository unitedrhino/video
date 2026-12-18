//go:build amd64 && !noasm

#include "textflag.h"

// 按 idx2quant 取每个系数的量化、反量化乘子，八系数模式重复两次。
DATA ·quantMulOrder+0(SB)/8, $0x0504010005040100
DATA ·quantMulOrder+8(SB)/8, $0x0908050409080504
GLOBL ·quantMulOrder(SB), RODATA|NOPTR, $16
DATA ·dequantMulOrder+0(SB)/8, $0x0706030207060302
DATA ·dequantMulOrder+8(SB)/8, $0x0b0a07060b0a0706
GLOBL ·dequantMulOrder(SB), RODATA|NOPTR, $16
DATA ·quantACMask+0(SB)/8, $0xffffffffffff0000
DATA ·quantACMask+8(SB)/8, $0xffffffffffffffff
DATA ·quantACMask+16(SB)/8, $0xffffffffffffffff
DATA ·quantACMask+24(SB)/8, $0xffffffffffffffff
GLOBL ·quantACMask(SB), RODATA|NOPTR, $32

TEXT ·quantizeBlocksAVX2(SB), NOSPLIT, $0-48
    MOVQ q+0(FP), AX
    MOVQ qdat+8(FP), BX
    MOVQ blocks+16(FP), CX
    MOVQ keepDC+24(FP), DX
    MOVQ zmask+32(FP), DI
    XORQ SI, SI
    VPXOR Y0, Y0, Y0
    VPCMPEQW Y7, Y7, Y7
    VBROADCASTI128 (BX), Y14
    VBROADCASTI128 ·quantMulOrder(SB), Y13
    VPSHUFB Y13, Y14, Y1
    VBROADCASTI128 ·dequantMulOrder(SB), Y13
    VPSHUFB Y13, Y14, Y2
    VPBROADCASTW 12(BX), Y8
    VMOVDQU ·quantACMask(SB), Y9

block:
    SHLQ $1, SI
    TESTQ $1, DI
    JZ coefficients
    VMOVDQU Y0, (AX)
    JMP advance

coefficients:
    VMOVDQU 32(AX), Y3
    VPMULHUW Y1, Y3, Y4
    VPMULLW Y1, Y3, Y5
    VPSRAW $15, Y3, Y6
    // 无符号乘积的高位减去负系数的乘数，得到有符号高位。
    VPAND Y1, Y6, Y10
    VPSUBW Y10, Y4, Y4
    // 负系数使用 0xffff-round。饱和和截断的和不同时，低位产生进位。
    VPXOR Y8, Y6, Y10
    VPADDW Y10, Y5, Y11
    VPADDUSW Y10, Y5, Y12
    VPCMPEQW Y11, Y12, Y12
    VPXOR Y7, Y12, Y12
    VPSRLW $15, Y12, Y12
    VPADDW Y12, Y4, Y4
    TESTQ DX, DX
    JZ store
    MOVWLZX (AX), R8
    MOVWLZX 32(AX), R9
    VPAND Y9, Y4, Y4
store:
    VPMULLW Y2, Y4, Y5
    VMOVDQU Y4, 0(AX)
    VMOVDQU Y5, 32(AX)
    VPTEST Y4, Y4
    JZ restore
    ORQ $1, SI
restore:
    TESTQ DX, DX
    JZ advance
    MOVW R8, (AX)
    MOVW R9, 32(AX)
advance:
    SHRQ $1, DI
    ADDQ $64, AX
    DECQ CX
    JNZ block
    MOVQ SI, nonzero+40(FP)
    VZEROUPPER
    RET
