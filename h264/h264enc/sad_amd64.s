//go:build amd64 && !noasm

// 文件说明：h264enc 像素级热点函数的 SSE2 快速路径。
// 仅 amd64 且未关闭汇编(-tags noasm)时参与构建;其余平台走
// pixel.go 纯 Go 实现,数值语义完全一致(gold 码流 bit-exact 验证)。

#include "textflag.h"

// func sadBlockAsm(a *uint8, aStride uintptr, b *uint8, bStride uintptr, h int) (ret int)
// 宽度恒 16(调用方保证),每行一次 16 字节加载,PSADBW 累加。
// 历史入口现名 sadBlockSSE2Asm,作为无 AVX 主机与矮块的基线路径。
TEXT ·sadBlockSSE2Asm(SB), NOSPLIT, $0-48
	MOVQ a+0(FP), SI
	MOVQ aStride+8(FP), DX
	MOVQ b+16(FP), DI
	MOVQ bStride+24(FP), CX
	MOVQ h+32(FP), R9
	PXOR X0, X0                       // 64-bit 双 lane 累加器
loop:
	MOVOU (SI), X1
	MOVOU (DI), X2
	PSADBW X2, X1                     // X1 = 每 lane 8 字节绝对差之和(≤2040)
	PADDQ X1, X0
	ADDQ DX, SI
	ADDQ CX, DI
	DECQ R9
	JNZ loop
	// 双 lane 分别提取后相加(部分和各 ≤ 16*255=4080,无 64-bit 溢出)
	MOVQ X0, AX                       // 低 lane
	PUNPCKHQDQ X0, X0                 // X0 = {hi, hi}
	MOVQ X0, CX                       // 高 lane
	ADDQ CX, AX
	MOVQ AX, ret+40(FP)
	RET

// func sadBlockH16Asm(a *uint8, aStride uintptr, b *uint8, bStride uintptr, h int) (ret int)
// 宽 16 的 AVX2 四行打包路径:相邻两行(各 16 字节)经 VINSERTI128 装入 YMM 低/高
// 128 位,a/b 两侧各一组后单次 VPSADBW 同时得两行 {左半和, 右半和}(每 lane
// ≤ 2040),VPADDQ 直接 64 位累加,循环每次推进 4 行(两组独立累加器)。
// 每累加器 lane 贡献次数 ≤ h/4,64 位无溢出,数值与逐行 SSE2 版完全一致;
// 尾行(0..3 行)按 2 行 + 1 行回退处理。
TEXT ·sadBlockH16Asm(SB), NOSPLIT, $0-48
	MOVQ a+0(FP), SI
	MOVQ aStride+8(FP), DX
	MOVQ b+16(FP), DI
	MOVQ bStride+24(FP), CX
	MOVQ h+32(FP), R9
	VPXOR Y0, Y0, Y0                  // 组 0(每 4 行前两行)累加器
	VPXOR Y1, Y1, Y1                  // 组 1(后两行)累加器
	VPXOR X6, X6, X6                  // 单行尾累加器
	MOVQ R9, R10
	SHRQ $2, R10                      // 完整 4 行组数
	JZ sad16_tail
	LEAQ (DX)(DX*1), R11              // R11 = 2×aStride
	LEAQ (CX)(CX*1), R12              // R12 = 2×bStride
sad16_pair:
	VMOVUPS (SI), X2
	VMOVUPS (SI)(DX*1), X3
	VINSERTI128 $1, X3, Y2, Y2        // Y2 = {a 行 r, a 行 r+1}
	VMOVUPS (DI), X4
	VMOVUPS (DI)(CX*1), X5
	VINSERTI128 $1, X5, Y4, Y4        // Y4 = {b 行 r, b 行 r+1}
	VPSADBW Y4, Y2, Y2                 // 每 lane = 半行绝对差和 ≤ 2040
	VPADDQ Y2, Y0, Y0
	LEAQ (SI)(R11*1), R13             // a 行 r+2
	LEAQ (DI)(R12*1), R14             // b 行 r+2
	VMOVUPS (R13), X2
	VMOVUPS (R13)(DX*1), X3
	VINSERTI128 $1, X3, Y2, Y2
	VMOVUPS (R14), X4
	VMOVUPS (R14)(CX*1), X5
	VINSERTI128 $1, X5, Y4, Y4
	VPSADBW Y4, Y2, Y2
	VPADDQ Y2, Y1, Y1
	LEAQ (SI)(R11*2), SI              // 前进 4 行
	LEAQ (DI)(R12*2), DI
	DECQ R10
	JNZ sad16_pair
	VPADDQ Y1, Y0, Y0
sad16_tail:
	ANDQ $3, R9
	JZ sad16_done
	CMPQ R9, $2
	JB sad16_tail1
	// 2 行尾:同构 YMM 单组
	VMOVUPS (SI), X2
	VMOVUPS (SI)(DX*1), X3
	VINSERTI128 $1, X3, Y2, Y2
	VMOVUPS (DI), X4
	VMOVUPS (DI)(CX*1), X5
	VINSERTI128 $1, X5, Y4, Y4
	VPSADBW Y4, Y2, Y2
	VPADDQ Y2, Y0, Y0
	ADDQ DX, SI
	ADDQ DX, SI                      // 2 行尾共消费 2 行
	ADDQ CX, DI
	ADDQ CX, DI
	SUBQ $2, R9
	JZ sad16_done
sad16_tail1:
	VMOVUPS (SI), X2
	VMOVUPS (DI), X4
	VPSADBW X4, X2, X2
	PADDQ X2, X6
sad16_done:
	VEXTRACTI128 $1, Y0, X2           // 高 128 = 组 1
	VEXTRACTI128 $0, Y0, X3           // 低 128 = 组 0
	PADDQ X2, X3
	PADDQ X6, X3
	MOVQ X3, AX
	PUNPCKHQDQ X3, X3
	MOVQ X3, CX
	ADDQ CX, AX
	MOVQ AX, ret+40(FP)
	VZEROUPPER
	RET

// func sadBlock8Asm(a *uint8, aStride uintptr, b *uint8, bStride uintptr, h int) (ret int)
// 宽 8 的 AVX2 四行打包路径:相邻两行(各 8 字节)经 VINSERTI128 装入 XMM
// 低/高半,单次 VPSADBW 同时得两行(每 lane ≤ 2040),VPADDQ 直接累加;
// 循环每次推进 4 行(两组独立 64 位累加器),64 位无溢出,数值与逐行版一致;
// 尾行(0..3 行)按 2 行 + 1 行回退处理。
TEXT ·sadBlock8Asm(SB), NOSPLIT, $0-48
	MOVQ a+0(FP), SI
	MOVQ aStride+8(FP), DX
	MOVQ b+16(FP), DI
	MOVQ bStride+24(FP), CX
	MOVQ h+32(FP), R9
	VPXOR Y0, Y0, Y0                  // 组 0(每 4 行前两行)累加器
	VPXOR Y1, Y1, Y1                  // 组 1(后两行)累加器
	VPXOR X6, X6, X6                  // 单行尾累加器
	MOVQ R9, R10
	SHRQ $2, R10                      // 完整 4 行组数
	JZ sad8_tail
	LEAQ (DX)(DX*1), R11              // R11 = 2×aStride
	LEAQ (CX)(CX*1), R12              // R12 = 2×bStride
sad8_pair:
	MOVQ (SI), X2
	MOVQ (SI)(DX*1), X3
	VINSERTI128 $1, X3, Y2, Y2        // XMM 每半各一行
	MOVQ (DI), X4
	MOVQ (DI)(CX*1), X5
	VINSERTI128 $1, X5, Y4, Y4
	VPSADBW Y4, Y2, Y2
	VPADDQ Y2, Y0, Y0
	LEAQ (SI)(R11*1), R13             // a 行 r+2
	LEAQ (DI)(R12*1), R14             // b 行 r+2
	MOVQ (R13), X2
	MOVQ (R13)(DX*1), X3
	VINSERTI128 $1, X3, Y2, Y2
	MOVQ (R14), X4
	MOVQ (R14)(CX*1), X5
	VINSERTI128 $1, X5, Y4, Y4
	VPSADBW Y4, Y2, Y2
	VPADDQ Y2, Y1, Y1
	LEAQ (SI)(R11*2), SI              // 前进 4 行
	LEAQ (DI)(R12*2), DI
	DECQ R10
	JNZ sad8_pair
	VPADDQ Y1, Y0, Y0
sad8_tail:
	ANDQ $3, R9
	JZ sad8_done
	CMPQ R9, $2
	JB sad8_tail1
	// 2 行尾:XMM 单组
	MOVQ (SI), X2
	MOVQ (SI)(DX*1), X3
	VINSERTI128 $1, X3, Y2, Y2
	MOVQ (DI), X4
	MOVQ (DI)(CX*1), X5
	VINSERTI128 $1, X5, Y4, Y4
	VPSADBW Y4, Y2, Y2
	VPADDQ Y2, Y0, Y0
	ADDQ DX, SI
	ADDQ DX, SI                      // 2 行尾共消费 2 行
	ADDQ CX, DI
	ADDQ CX, DI
	SUBQ $2, R9
	JZ sad8_done
sad8_tail1:
	MOVQ (SI), X2
	MOVQ (DI), X4
	VPSADBW X4, X2, X2
	PADDQ X2, X6
sad8_done:
	VEXTRACTI128 $1, Y0, X2           // 高 128 = 组 1
	VEXTRACTI128 $0, Y0, X3           // 低 128 = 组 0
	PADDQ X2, X3
	PADDQ X6, X3
	MOVQ X3, ret+40(FP)
	VZEROUPPER
	RET

// func sadBlockHAsm 已并入 sadBlock8Asm 的 YMM 四行打包实现,原双行入口移除。

// 半像素滤波系数:8×16-bit 广播 -5、20 与舍入 16(补码)
GLOBL hpelCoeffs(SB), RODATA|NOPTR, $64
DATA hpelCoeffs+0(SB)/2, $-5
DATA hpelCoeffs+2(SB)/2, $-5
DATA hpelCoeffs+4(SB)/2, $-5
DATA hpelCoeffs+6(SB)/2, $-5
DATA hpelCoeffs+8(SB)/2, $-5
DATA hpelCoeffs+10(SB)/2, $-5
DATA hpelCoeffs+12(SB)/2, $-5
DATA hpelCoeffs+14(SB)/2, $-5
DATA hpelCoeffs+16(SB)/2, $20
DATA hpelCoeffs+18(SB)/2, $20
DATA hpelCoeffs+20(SB)/2, $20
DATA hpelCoeffs+22(SB)/2, $20
DATA hpelCoeffs+24(SB)/2, $20
DATA hpelCoeffs+26(SB)/2, $20
DATA hpelCoeffs+28(SB)/2, $20
DATA hpelCoeffs+30(SB)/2, $20
DATA hpelCoeffs+32(SB)/2, $16
DATA hpelCoeffs+34(SB)/2, $16
DATA hpelCoeffs+36(SB)/2, $16
DATA hpelCoeffs+38(SB)/2, $16
DATA hpelCoeffs+40(SB)/2, $16
DATA hpelCoeffs+42(SB)/2, $16
DATA hpelCoeffs+44(SB)/2, $16
DATA hpelCoeffs+46(SB)/2, $16
DATA hpelCoeffs+48(SB)/2, $0x00ff
DATA hpelCoeffs+50(SB)/2, $0x00ff
DATA hpelCoeffs+52(SB)/2, $0x00ff
DATA hpelCoeffs+54(SB)/2, $0x00ff
DATA hpelCoeffs+56(SB)/2, $0x00ff
DATA hpelCoeffs+58(SB)/2, $0x00ff
DATA hpelCoeffs+60(SB)/2, $0x00ff
DATA hpelCoeffs+62(SB)/2, $0x00ff

// HP6LOW 对 X1..X6(8-bit 16 字节)低 8 字节做 6 抽头滤波,16-bit 结果存 X10。
// 数值 = 1*a -5*b +20*c +20*d -5*e +1*f;X0 为全零,X8=-5,X9=20,X11 复用。
// 各 tap 乘加立即累加,系数为 16-bit 补码,乘法取模 2^16 与真值加法一致
//(真值范围 ±255*52=±13260,在 16 位补码表示内)。
#define HP6LOW \
	MOVOU X1, X10;  PUNPCKLBW X0, X10; \
	MOVOU X2, X11;  PUNPCKLBW X0, X11; PMULLW X8, X11; PADDW X11, X10; \
	MOVOU X3, X11;  PUNPCKLBW X0, X11; PMULLW X9, X11; PADDW X11, X10; \
	MOVOU X4, X11;  PUNPCKLBW X0, X11; PMULLW X9, X11; PADDW X11, X10; \
	MOVOU X5, X11;  PUNPCKLBW X0, X11; PMULLW X8, X11; PADDW X11, X10; \
	MOVOU X6, X11;  PUNPCKLBW X0, X11; PADDW X11, X10

// HP6HIGH 同上,处理高 8 字节。
#define HP6HIGH \
	MOVOU X1, X10;  PUNPCKHBW X0, X10; \
	MOVOU X2, X11;  PUNPCKHBW X0, X11; PMULLW X8, X11; PADDW X11, X10; \
	MOVOU X3, X11;  PUNPCKHBW X0, X11; PMULLW X9, X11; PADDW X11, X10; \
	MOVOU X4, X11;  PUNPCKHBW X0, X11; PMULLW X9, X11; PADDW X11, X10; \
	MOVOU X5, X11;  PUNPCKHBW X0, X11; PMULLW X8, X11; PADDW X11, X10; \
	MOVOU X6, X11;  PUNPCKHBW X0, X11; PADDW X11, X10

// HPSHIFT: X10 += 舍入;X10 >>= 5(结果留在 X10;低批完成后需
// 单独 MOVOU X10, X12 保存,防止高批计算覆盖)。
#define HPSHIFT \
	PADDW X15, X10; \
	PSRAW $5, X10

// func hpelHorRowAsm(src *uint8, dst *uint8)
// src 指向行窗口起点 buf[rs-2](含前 2 像素与后 2 像素余量),
// 输出 16 像素水平半像素值(+16 右移 5、PACKUSWB 饱和即 byteclip)。
TEXT ·hpelHorRowAsm(SB), NOSPLIT, $0-16
	MOVQ src+0(FP), SI
	MOVQ dst+8(FP), DI
	MOVQ $hpelCoeffs(SB), AX
	MOVOU (AX), X8                     // -5
	MOVOU 16(AX), X9                   // 20
	MOVOU 32(AX), X15                  // 16
	PXOR X0, X0                        // 零扩展源
	MOVOU (SI), X1
	MOVOU 1(SI), X2
	MOVOU 2(SI), X3
	MOVOU 3(SI), X4
	MOVOU 4(SI), X5
	MOVOU 5(SI), X6
	HP6LOW
	HPSHIFT
	MOVOU X10, X12                     // 保存低批(高批复用 X10)
	HP6HIGH
	HPSHIFT
	PACKUSWB X10, X12                  // Intel dst=X12 = {sat(X12)低批, sat(X10)高批}
	MOVOU X12, (DI)
	RET

// func hpelHorRowRawAsm(src *uint8, dst *int16)
// src 指向 21 字节窗口,输出 16 个未舍入且未裁剪的六抽头结果。
TEXT ·hpelHorRowRawAsm(SB), NOSPLIT, $0-16
	MOVQ src+0(FP), SI
	MOVQ dst+8(FP), DI
	MOVQ $hpelCoeffs(SB), AX
	MOVOU (AX), X8
	MOVOU 16(AX), X9
	PXOR X0, X0
	MOVOU (SI), X1
	MOVOU 1(SI), X2
	MOVOU 2(SI), X3
	MOVOU 3(SI), X4
	MOVOU 4(SI), X5
	MOVOU 5(SI), X6
	HP6LOW
	MOVOU X10, (DI)
	HP6HIGH
	MOVOU X10, 16(DI)
	RET

// func hpelVerRowAsm(r0, r1, r2, r3, r4, r5, dst *uint8)
// r0..r5 为块首上方 -2..+3 行的同列起点指针,输出 16 像素垂直半像素值。
TEXT ·hpelVerRowAsm(SB), NOSPLIT, $0-56
	MOVQ r0+0(FP), SI
	MOVQ r1+8(FP), DX
	MOVQ r2+16(FP), CX
	MOVQ r3+24(FP), BX
	MOVQ r4+32(FP), R10
	MOVQ r5+40(FP), R8
	MOVQ dst+48(FP), DI
	MOVQ $hpelCoeffs(SB), AX
	MOVOU (AX), X8
	MOVOU 16(AX), X9
	MOVOU 32(AX), X15
	PXOR X0, X0
	MOVOU (SI), X1
	MOVOU (DX), X2
	MOVOU (CX), X3
	MOVOU (BX), X4
	MOVOU (R10), X5
	MOVOU (R8), X6
	HP6LOW
	HPSHIFT
	MOVOU X10, X12
	HP6HIGH
	HPSHIFT
	PACKUSWB X10, X12
	MOVOU X12, (DI)
	RET

// 对角半像素垂直核的系数:每对输入交错后供 PMADDWD 使用。
GLOBL hpelDiagPairA(SB), RODATA|NOPTR, $16
DATA hpelDiagPairA+0(SB)/2, $1
DATA hpelDiagPairA+2(SB)/2, $-5
DATA hpelDiagPairA+4(SB)/2, $1
DATA hpelDiagPairA+6(SB)/2, $-5
DATA hpelDiagPairA+8(SB)/2, $1
DATA hpelDiagPairA+10(SB)/2, $-5
DATA hpelDiagPairA+12(SB)/2, $1
DATA hpelDiagPairA+14(SB)/2, $-5

GLOBL hpelDiagPairB(SB), RODATA|NOPTR, $16
DATA hpelDiagPairB+0(SB)/2, $20
DATA hpelDiagPairB+2(SB)/2, $20
DATA hpelDiagPairB+4(SB)/2, $20
DATA hpelDiagPairB+6(SB)/2, $20
DATA hpelDiagPairB+8(SB)/2, $20
DATA hpelDiagPairB+10(SB)/2, $20
DATA hpelDiagPairB+12(SB)/2, $20
DATA hpelDiagPairB+14(SB)/2, $20

GLOBL hpelDiagPairC(SB), RODATA|NOPTR, $16
DATA hpelDiagPairC+0(SB)/2, $-5
DATA hpelDiagPairC+2(SB)/2, $1
DATA hpelDiagPairC+4(SB)/2, $-5
DATA hpelDiagPairC+6(SB)/2, $1
DATA hpelDiagPairC+8(SB)/2, $-5
DATA hpelDiagPairC+10(SB)/2, $1
DATA hpelDiagPairC+12(SB)/2, $-5
DATA hpelDiagPairC+14(SB)/2, $1

GLOBL hpelDiagRound(SB), RODATA|NOPTR, $16
DATA hpelDiagRound+0(SB)/4, $512
DATA hpelDiagRound+4(SB)/4, $512
DATA hpelDiagRound+8(SB)/4, $512
DATA hpelDiagRound+12(SB)/4, $512

// func hpelVerRowRawAsm(r0, r1, r2, r3, r4, r5 *int16, dst *uint8)
// 6 条水平未舍入行做垂直六抽头,结果 (+512)>>10 后裁剪到字节。
// 循环两次各处理 8 像素:交错相邻行后 PMADDWD 成对乘加,保留 32 位中间值,
// 最终有符号饱和打包后写 8 字节;16 位水平结果最大绝对值 13260,乘加不溢出。
TEXT ·hpelVerRowRawAsm(SB), NOSPLIT, $0-56
	MOVQ r0+0(FP), SI
	MOVQ r1+8(FP), DX
	MOVQ r2+16(FP), CX
	MOVQ r3+24(FP), BX
	MOVQ r4+32(FP), R10
	MOVQ r5+40(FP), R8
	MOVQ dst+48(FP), DI
	MOVQ $hpelDiagPairA(SB), AX
	MOVOU (AX), X5
	MOVQ $hpelDiagPairB(SB), AX
	MOVOU (AX), X6
	MOVQ $hpelDiagPairC(SB), AX
	MOVOU (AX), X7
	MOVQ $hpelDiagRound(SB), AX
	MOVOU (AX), X3
	MOVQ $2, R9
hpel_diag_half:
	// 低 4 像素:偶数 lane 交错并按 1,-5 系数合并。
	MOVOU (SI), X1
	MOVOU (DX), X2
	BYTE $0x66; BYTE $0x0f; BYTE $0x61; BYTE $0xca
	BYTE $0x66; BYTE $0x0f; BYTE $0xf5; BYTE $0xcd
	MOVOU X1, X0
	MOVOU (CX), X1
	MOVOU (BX), X2
	BYTE $0x66; BYTE $0x0f; BYTE $0x61; BYTE $0xca
	BYTE $0x66; BYTE $0x0f; BYTE $0xf5; BYTE $0xce
	PADDD X1, X0
	MOVOU (R10), X1
	MOVOU (R8), X2
	BYTE $0x66; BYTE $0x0f; BYTE $0x61; BYTE $0xca
	BYTE $0x66; BYTE $0x0f; BYTE $0xf5; BYTE $0xcf
	PADDD X1, X0
	// 高 4 像素:奇数 lane 使用同一组系数。
	MOVOU (SI), X1
	MOVOU (DX), X2
	BYTE $0x66; BYTE $0x0f; BYTE $0x69; BYTE $0xca
	BYTE $0x66; BYTE $0x0f; BYTE $0xf5; BYTE $0xcd
	MOVOU X1, X4
	MOVOU (CX), X1
	MOVOU (BX), X2
	BYTE $0x66; BYTE $0x0f; BYTE $0x69; BYTE $0xca
	BYTE $0x66; BYTE $0x0f; BYTE $0xf5; BYTE $0xce
	PADDD X1, X4
	MOVOU (R10), X1
	MOVOU (R8), X2
	BYTE $0x66; BYTE $0x0f; BYTE $0x69; BYTE $0xca
	BYTE $0x66; BYTE $0x0f; BYTE $0xf5; BYTE $0xcf
	PADDD X1, X4
	PADDD X3, X0
	PADDD X3, X4
	BYTE $0x66; BYTE $0x0f; BYTE $0x72; BYTE $0xe0; BYTE $0x0a
	BYTE $0x66; BYTE $0x0f; BYTE $0x72; BYTE $0xe4; BYTE $0x0a
	BYTE $0x66; BYTE $0x0f; BYTE $0x6b; BYTE $0xc4
	BYTE $0x66; BYTE $0x0f; BYTE $0x67; BYTE $0xc0
	MOVQ X0, (DI)
	ADDQ $16, SI
	ADDQ $16, DX
	ADDQ $16, CX
	ADDQ $16, BX
	ADDQ $16, R10
	ADDQ $16, R8
	ADDQ $8, DI
	DECQ R9
	JNZ hpel_diag_half
	RET

// func avgRowsAsm(a, b, dst *uint8, rows int, aStride, bStride uintptr)
// 对 rows 行、每行 16 字节的两个块做 (a+b+1)>>1 逐字节平均写入 dst
//(dst 行宽固定 16,与 qpelAverageWhAlign/average16x16Unalign 布局一致);
// PAVGB 即该语义的单指令形式,数值与纯 Go 版一致。
TEXT ·avgRowsAsm(SB), NOSPLIT, $0-48
	MOVQ a+0(FP), SI
	MOVQ b+8(FP), DI
	MOVQ dst+16(FP), DX
	MOVQ rows+24(FP), R9
	MOVQ aStride+32(FP), R10
	MOVQ bStride+40(FP), R11
avg_loop:
	MOVOU (SI), X0
	MOVOU (DI), X1
	PAVGB X1, X0                       // X0 = (X0+X1+1)>>1 逐字节;不用内存形式
	                                   //(Go 汇编器对 PAVGB 内存操作数生成残缺 disp32 编码)
	MOVOU X0, (DX)
	ADDQ R10, SI
	ADDQ R11, DI
	ADDQ $16, DX
	DECQ R9
	JNZ avg_loop
	RET

// 死区比较将无符号绝对值和阈值映射到有符号区间，避免 -32768 溢出误判。
GLOBL zeroSignBias(SB), RODATA|NOPTR, $16
DATA zeroSignBias+0(SB)/8, $0x8000800080008000
DATA zeroSignBias+8(SB)/8, $0x8000800080008000

// func isZero16Asm(dat *int16, thr *uint16, skip int) bool
// 循环复用 8 个阈值比较 16 个系数；skip 为 1 时忽略第一个系数。
TEXT ·isZero16Asm(SB), NOSPLIT, $0-25
	MOVQ dat+0(FP), SI
	MOVQ thr+8(FP), DI
	MOVQ skip+16(FP), CX
	MOVOU zeroSignBias(SB), X7
	MOVOU (DI), X1
	PXOR X7, X1
	MOVOU (SI), X0
	MOVOU X0, X2
	PSRAW $15, X2
	PXOR X2, X0
	PSUBW X2, X0
	PXOR X7, X0
	PCMPGTW X1, X0
	PMOVMSKB X0, AX
	MOVOU 16(SI), X0
	MOVOU X0, X2
	PSRAW $15, X2
	PXOR X2, X0
	PSUBW X2, X0
	PXOR X7, X0
	PCMPGTW X1, X0
	PMOVMSKB X0, DX
	TESTQ CX, CX
	JZ zero_compare
	ANDQ $-4, AX
zero_compare:
	ORQ DX, AX
	SETEQ ret+24(FP)
	RET
