//go:build amd64 && !noasm

// 文件说明：以 PSADBW 一次计算 H.264 宏块的四个独立 8×8 SAD。
#include "textflag.h"

// skipLumaSADAsm 按左上、右上、左下、右下顺序写出 4 个累加值。
TEXT ·skipLumaSADAsm(SB), NOSPLIT, $0-40
	MOVQ a+0(FP), SI
	MOVQ b+8(FP), DI
	MOVQ aStride+16(FP), DX
	MOVQ bStride+24(FP), R8
	MOVQ sad+32(FP), BX
	PXOR X0, X0
	MOVQ $8, CX
upper:
	MOVOU (SI), X1
	MOVOU (DI), X2
	PSADBW X2, X1
	PADDQ X1, X0
	ADDQ DX, SI
	ADDQ R8, DI
	DECQ CX
	JNZ upper
	MOVOU X0, (BX)
	PXOR X0, X0
	MOVQ $8, CX
lower:
	MOVOU (SI), X1
	MOVOU (DI), X2
	PSADBW X2, X1
	PADDQ X1, X0
	ADDQ DX, SI
	ADDQ R8, DI
	DECQ CX
	JNZ lower
	MOVOU X0, 16(BX)
	RET

// skipLumaSADQuadAsm 单遍处理四个 8×8 象限:每轮读上半块第 2k/2k+1 行与
// 下半块第 2k+8/2k+9 行(相距 8 行),PSADBW 得 {左半和, 右半和} 双 lane。
// 奇偶行分别累进独立累加器,直接 PADDQ 不做 16 位合并(每 lane ≤ 8*2040
// 无溢出),省去逐轮 PADDW 与 PUNPCKHQDQ,提高 PSADBW 链的并行度;
// 收尾把奇偶累加器合并。输出顺序左上、右上、左下、右下与原版一致。
TEXT ·skipLumaSADQuadAsm(SB), NOSPLIT, $0-40
	MOVQ a+0(FP), SI
	MOVQ b+8(FP), DI
	MOVQ aStride+16(FP), DX
	MOVQ bStride+24(FP), R8
	MOVQ sad+32(FP), BX
	MOVQ DX, R14
	ADDQ DX, R14                      // 2×aStride
	MOVQ R8, R15
	ADDQ R8, R15                      // 2×bStride
	PXOR X0, X0                       // 上半偶数行 {左, 右}
	PXOR X1, X1                       // 上半奇数行
	PXOR X3, X3                       // 下半偶数行
	PXOR X4, X4                       // 下半奇数行
	MOVQ $4, CX                       // 4 轮 × 每半块 2 行
	MOVQ DX, R10
	SHLQ $3, R10                      // R10 = 8×aStride(上→下行距)
	MOVQ R8, R11
	SHLQ $3, R11                      // R11 = 8×bStride
quad_loop:
	MOVOU (SI), X5                    // 上半块第 2k 行
	VPSADBW (DI), X5, X5              // VEX 源内存无需对齐，得 {左8和, 右8和}
	PADDQ X5, X0
	MOVOU (SI)(DX*1), X5              // 上半块第 2k+1 行
	VPSADBW (DI)(R8*1), X5, X5
	PADDQ X5, X1
	LEAQ (SI)(R10*1), R12             // 下半块第 2k+8 行
	LEAQ (DI)(R11*1), R13
	MOVOU (R12), X5
	VPSADBW (R13), X5, X5
	PADDQ X5, X3
	MOVOU (R12)(DX*1), X5             // 下半块第 2k+9 行
	VPSADBW (R13)(R8*1), X5, X5
	PADDQ X5, X4
	ADDQ R14, SI                      // 净推进 2 行距(2k → 2k+2)
	ADDQ R15, DI
	DECQ CX
	JNZ quad_loop
	PADDQ X1, X0                      // 合并上半奇偶:{左上, 右上}
	PADDQ X4, X3                      // 合并下半奇偶:{左下, 右下}
	MOVQ X0, (BX)                     // sad[0]=左上
	MOVOU X0, X5
	PUNPCKHQDQ X5, X5                 // 右上 lane 移入低位
	MOVQ X5, 8(BX)                    // sad[1]=右上
	MOVQ X3, 16(BX)                   // sad[2]=左下
	MOVOU X3, X5
	PUNPCKHQDQ X5, X5
	MOVQ X5, 24(BX)                   // sad[3]=右下
	RET
