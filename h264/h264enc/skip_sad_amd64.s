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
// 下半块第 2k+8/2k+9 行(相距 8 行),相邻两行各打包进 YMM 低/高 128 位后
// 单次 VPSADBW 同时得两行 {左半和, 右半和}(每 lane ≤ 2040),上下半块各用
// 独立 YMM 累加器 VPADDQ 直接累加(4 轮 × 2 行,每 lane ≤ 8*2040 无溢出);
// 收尾合并上下半累加器并提取右 lane 写出。输出顺序左上、右上、左下、右下
// 与原版一致。
TEXT ·skipLumaSADQuadAsm(SB), NOSPLIT, $0-40
	MOVQ a+0(FP), SI
	MOVQ b+8(FP), DI
	MOVQ aStride+16(FP), DX
	MOVQ bStride+24(FP), R8
	MOVQ sad+32(FP), BX
	VPXOR Y0, Y0, Y0                  // 上半块 {左, 右} × 两行打包
	VPXOR Y1, Y1, Y1                  // 下半块
	MOVQ $4, CX                       // 4 轮 × 每半块 2 行
	MOVQ DX, R10
	SHLQ $3, R10                      // R10 = 8×aStride(上→下行距)
	MOVQ R8, R11
	SHLQ $3, R11                      // R11 = 8×bStride
quad_loop:
	VMOVUPS (SI), X2                  // 上半块第 2k 行
	VMOVUPS (SI)(DX*1), X3            // 上半块第 2k+1 行
	VINSERTI128 $1, X3, Y2, Y2        // Y2 = {行 2k, 行 2k+1}
	VMOVUPS (DI), X4
	VMOVUPS (DI)(R8*1), X5
	VINSERTI128 $1, X5, Y4, Y4
	VPSADBW Y4, Y2, Y2                // {左半和, 右半和} × 2 行
	VPADDQ Y2, Y0, Y0
	LEAQ (SI)(R10*1), R12             // 下半块第 2k+8 行
	LEAQ (DI)(R11*1), R13
	VMOVUPS (R12), X2
	VMOVUPS (R12)(DX*1), X3           // 下半块第 2k+9 行
	VINSERTI128 $1, X3, Y2, Y2
	VMOVUPS (R13), X4
	VMOVUPS (R13)(R8*1), X5
	VINSERTI128 $1, X5, Y4, Y4
	VPSADBW Y4, Y2, Y2
	VPADDQ Y2, Y1, Y1
	ADDQ DX, SI                       // 净推进 2 行距(2k → 2k+2)
	ADDQ DX, SI
	ADDQ R8, DI
	ADDQ R8, DI
	DECQ CX
	JNZ quad_loop
	// Y0 低 128 = 上半偶数行 {左,右},高 128 = 上半奇数行 {左,右};
	// Y1 同构为下半。上下半 lane 语义不同,禁止跨 YMM 纵向相加;
	// 各自提取高/低 128 位水平合并奇偶行,还原四个象限独立值。
	VEXTRACTI128 $0, Y0, X3           // X3 = 上半偶数行 {左, 右}
	VEXTRACTI128 $1, Y0, X2           // X2 = 上半奇数行 {左, 右}
	PADDQ X2, X3                      // X3 = {左上, 右上}
	VEXTRACTI128 $0, Y1, X2           // X2 = 下半偶数行 {左, 右}
	MOVOU X3, X5                      // 右上 lane 暂存,防覆盖
	VEXTRACTI128 $1, Y1, X4           // X4 = 下半奇数行 {左, 右}
	PADDQ X4, X2                      // X2 = {左下, 右下}
	MOVQ X3, (BX)                     // sad[0]=左上
	MOVOU X5, X6
	PUNPCKHQDQ X6, X6                 // 右上 lane 移入低位
	MOVQ X6, 8(BX)                    // sad[1]=右上
	MOVQ X2, 16(BX)                   // sad[2]=左下
	MOVOU X2, X5
	PUNPCKHQDQ X5, X5
	MOVQ X5, 24(BX)                   // sad[3]=右下
	VZEROUPPER
	RET
