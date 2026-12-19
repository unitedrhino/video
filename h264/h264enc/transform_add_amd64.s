//go:build amd64 && !noasm

// 文件说明：H.264 重建残差叠加 SSE2 内核。每行先将 4 个 int16 残差钳到
// [-256,255]（避免 PADDW 16 位回绕且不改变饱和到 [0,255] 的最终结果），
// 再与零扩展的预测字节相加并用 PACKUSWB 饱和裁剪写回 4 字节；
// 与标量 min(max(dq+pred,0),255) 逐位一致。
#include "textflag.h"

TEXT ·transformAdd4x4(SB), NOSPLIT, $0-32
	MOVQ dst+0(FP), DI
	MOVQ dstStride+8(FP), DX
	MOVQ pred+16(FP), SI
	MOVQ dq+24(FP), R8
	PXOR X7, X7
	PCMPEQW X6, X6
	PSRLW $8, X6              // X6 = [255,255,...]
	MOVOA X6, X5
	PSLLW $8, X5              // X5 = [0xFF00...] = -256

	MOVQ (R8), X0
	PMINSW X6, X0
	PMAXSW X5, X0
	MOVD (SI), X1
	PUNPCKLBW X7, X1
	PADDW X0, X1
	PACKUSWB X7, X1
	MOVL X1, (DI)
	ADDQ DX, DI

	MOVQ 8(R8), X0
	PMINSW X6, X0
	PMAXSW X5, X0
	MOVD 16(SI), X1
	PUNPCKLBW X7, X1
	PADDW X0, X1
	PACKUSWB X7, X1
	MOVL X1, (DI)
	ADDQ DX, DI

	MOVQ 16(R8), X0
	PMINSW X6, X0
	PMAXSW X5, X0
	MOVD 32(SI), X1
	PUNPCKLBW X7, X1
	PADDW X0, X1
	PACKUSWB X7, X1
	MOVL X1, (DI)
	ADDQ DX, DI

	MOVQ 24(R8), X0
	PMINSW X6, X0
	PMAXSW X5, X0
	MOVD 48(SI), X1
	PUNPCKLBW X7, X1
	PADDW X0, X1
	PACKUSWB X7, X1
	MOVL X1, (DI)
	RET
