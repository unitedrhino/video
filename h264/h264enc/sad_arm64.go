//go:build arm64 && !noasm

// 文件说明：ARM64 NEON 像素绝对差内核。
package h264enc

// sadBlockAsm 计算宽16、高h的像素绝对差和，支持不同行距。
//
//go:noescape
func sadBlockAsm(a *uint8, aStride uintptr, b *uint8, bStride uintptr, h int) int

// sadBlock8Asm 计算宽8、高h的像素绝对差和，支持不同行距。
//
//go:noescape
func sadBlock8Asm(a *uint8, aStride uintptr, b *uint8, bStride uintptr, h int) int
