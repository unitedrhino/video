//go:build amd64 && !noasm

// 文件说明：4x4 帧内模式选择 SAD 的 SSE2 内核(PSADBW 逐字节绝对差)。
// 仅 amd64 且未关闭汇编时参与构建;数值与纯 Go 版 pixSad4 逐位一致。

#include "textflag.h"

// Gfunc口径:func intra4x4SadPtrAsm(r *uint8, x0, x1, x2, x3 uint32) (ret int)
// ABI0 栈帧:指针 8 字节 + 四个 uint32 各 4 字节 + 返回值 int 8 字节,
// 形参偏移 0/8/12/16/20,返回值 24。
// r 指向 4x4 块首(行距 16),调用方保证每行前 4 字节可读。
// 实现:每行 4 字节 MOVD 载入后 PSHUFD $0 广播成 16 字节(4×dword),
// 预测 dword 同样广播;PSADBW 一次算出 16 字节差 = 4×行差(4 份重复)。
// 低 8 字节 lane 含 2 份行差,高 8 字节 lane 另 2 份(MOVQ 只取低 lane),
// 故最后右移 1 位还原真实总差;总差 ≤ 16*255=4080,移位前 ≤ 8160 无溢出。
TEXT ·intra4x4SadPtrAsm(SB), NOSPLIT, $0-32
	MOVQ r+0(FP), SI
	MOVL x0+8(FP), AX
	MOVL x1+12(FP), CX
	MOVL x2+16(FP), DX
	MOVL x3+20(FP), BX
	MOVD AX, X4
	MOVD CX, X5
	MOVD DX, X6
	MOVD BX, X7
	// dword 8 字节重复:PSHUFD $0 将低 dword 广播到全部 4 个 dword lane
	PSHUFD $0, X4, X4
	PSHUFD $0, X5, X5
	PSHUFD $0, X6, X6
	PSHUFD $0, X7, X7
	MOVD (SI), X0 // 行 0 前 4 像素
	MOVD 16(SI), X1
	MOVD 32(SI), X2
	MOVD 48(SI), X3
	PSHUFD $0, X0, X0 // 4 像素 dword 广播到 16 字节(4×4 像素)
	PSHUFD $0, X1, X1
	PSHUFD $0, X2, X2
	PSHUFD $0, X3, X3
	PSADBW X4, X0    // 16 字节差:全部 4 dword lane = 行差 → 总和 = 4×行差
	PSADBW X5, X1
	PSADBW X6, X2
	PSADBW X7, X3
	PADDQ X1, X0     // 低 lane 累加 = 4×总差,高 lane 恒 0
	PADDQ X2, X0
	PADDQ X3, X0
	MOVQ X0, AX
	SHRQ $1, AX      // 低 lane 只含低 8 字节(2 份 dword 差)= 2×总差,÷2 还原(与 pixSad4 一致)
	MOVQ AX, ret+24(FP)
	RET
