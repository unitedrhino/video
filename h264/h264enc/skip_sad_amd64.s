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
// 下半块第 2k+8/2k+9 行(相距 8 行),PSADBW 得 {左半和, 右半和} 双 lane;
// 低 lane 累加左象限、高 lane 提取后累加右象限;行指针每轮推进 2 行距。
// 输出顺序左上、右上、左下、右下与原版一致;数值与逐象限两轮循环一致。
TEXT ·skipLumaSADQuadAsm(SB), NOSPLIT, $0-40
	MOVQ a+0(FP), SI
	MOVQ b+8(FP), DI
	MOVQ aStride+16(FP), DX
	MOVQ bStride+24(FP), R8
	MOVQ sad+32(FP), BX
	PXOR X0, X0                       // 上半:{左象限和, 右象限和}
	PXOR X3, X3                       // 下半同上
	PXOR X4, X4                       // 右上累加
	PXOR X5, X5                       // 右下累加
	MOVQ $4, CX                       // 4 轮 × 每轮每半块 2 行
	MOVQ DX, R10
	SHLQ $3, R10                      // R10 = 8×aStride(上→下行距)
	MOVQ R8, R11
	SHLQ $3, R11                      // R11 = 8×bStride
quad_loop:
	MOVOU (SI), X1                    // 上半块第 2k 行
	MOVOU (DI), X2
	PSADBW X2, X1                     // {左8和, 右8和}
	MOVOU (SI)(DX*1), X6              // 上半块第 2k+1 行
	MOVOU (DI)(R8*1), X7
	PSADBW X7, X6
	PADDW X6, X1                      // 两行合并(16 位 lane,≤ 4080 不溢出)
	PADDQ X1, X0                      // 左上低 lane 累加
	MOVOU X1, X9
	PUNPCKHQDQ X9, X9                 // 提取右上 lane
	PADDQ X9, X4
	MOVQ R10, R12
	ADDQ SI, R12                      // R12 = 下半块第 2k+8 行
	MOVOU (R12), X1
	MOVOU (DI)(R11*1), X2
	PSADBW X2, X1
	MOVQ R12, AX
	ADDQ DX, AX                       // AX = 下半块第 2k+9 行
	MOVOU (AX), X6
	MOVQ R11, R13
	ADDQ DI, R13                      // R13 = 下半块 B 侧 2k+8 行
	MOVQ R13, AX
	ADDQ R8, AX
	MOVOU (AX), X7                    // 下半块第 2k+9 行 B
	PSADBW X7, X6
	PADDW X6, X1
	PADDQ X1, X3                      // 左下低 lane 累加
	MOVOU X1, X9
	PUNPCKHQDQ X9, X9
	PADDQ X9, X5
	ADDQ DX, SI                       // 净推进 2 行距(2k → 2k+2)
	ADDQ DX, SI
	ADDQ R8, DI
	ADDQ R8, DI
	DECQ CX
	JNZ quad_loop
	MOVQ X0, (BX)                     // sad[0]=左上
	MOVQ X4, 8(BX)                    // sad[1]=右上
	MOVQ X3, 16(BX)                   // sad[2]=左下
	MOVQ X5, 24(BX)                   // sad[3]=右下
	RET
