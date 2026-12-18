//go:build amd64 && !noasm

#include "textflag.h"

// func predUni4SSE2(dst *uint8, dstStride int, src *int16, srcStride, h, shift int)
//
// predUniGo 的宽 4 版本。MOVQ 每行只装入 4 个 int16（高半部清零），
// PACKUSWB 打包低 4 字节，MOVL 恰好写 4 字节结果，不读写块外内存。
// off 以 PADDSW 有符号饱和加入：有效槽 off≤128 不溢出；极值溢出时
// 移位后仍被无符号打包裁剪到与标量 clip 相同的结果。
TEXT ·predUni4SSE2(SB), NOSPLIT, $0-48
	MOVQ dst+0(FP), DI
	MOVQ dstStride+8(FP), SI
	MOVQ src+16(FP), DX
	MOVQ srcStride+24(FP), CX
	MOVQ h+32(FP), R8
	MOVQ shift+40(FP), R9

	SHLQ $1, CX

	// X1 = broadcast(off)，X2 = shift；变位 SHLQ 只认 CL，先算再取 srcStride
	MOVQ R9, CX
	DECQ CX
	MOVQ $1, AX
	SHLQ CX, AX
	MOVQ AX, X1
	PSHUFLW $0, X1, X1
	MOVQ R9, X2
	MOVQ srcStride+24(FP), CX
	SHLQ $1, CX

rows:
	MOVQ    (DX), X0
	PADDSW  X1, X0
	PSRAW   X2, X0
	PACKUSWB X0, X0
	MOVL    X0, (DI)

	ADDQ SI, DI
	ADDQ CX, DX
	DECQ R8
	JNZ rows

	RET

// func predBi4SSE2(dst *uint8, dstStride int, a, b *int16, srcStride, h, shift int)
//
// predBiGo 的宽 4 版本。a+b 以 PADDSW 有符号饱和相加：仅两源同为极值的
// 溢出情形与标量 int32 和不同，但移位加偏置后仍被 PACKUSWB 裁剪到相同
// 的 0/255 输出，逐位一致。
TEXT ·predBi4SSE2(SB), NOSPLIT, $0-56
	MOVQ dst+0(FP), DI
	MOVQ dstStride+8(FP), SI
	MOVQ a+16(FP), DX
	MOVQ b+24(FP), BX
	MOVQ srcStride+32(FP), CX
	MOVQ h+40(FP), R8
	MOVQ shift+48(FP), R9

	SHLQ $1, CX

	MOVQ R9, CX
	DECQ CX
	MOVQ $1, AX
	SHLQ CX, AX
	MOVQ AX, X1
	PSHUFLW $0, X1, X1
	MOVQ R9, X2
	MOVQ srcStride+32(FP), CX
	SHLQ $1, CX

rows:
	MOVQ    (DX), X0
	MOVQ    (BX), X5
	PADDSW  X5, X0
	PADDSW  X1, X0
	PSRAW   X2, X0
	PACKUSWB X0, X0
	MOVL    X0, (DI)

	ADDQ SI, DI
	ADDQ CX, DX
	ADDQ CX, BX
	DECQ R8
	JNZ rows

	RET
