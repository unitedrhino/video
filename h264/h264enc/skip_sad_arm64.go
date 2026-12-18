//go:build arm64 && !noasm

// 文件说明：ARM64 NEON 四象限 skip SAD。
package h264enc

// trySkipLumaSAD 检查16×16块范围后一次计算四象限绝对差和。
func trySkipLumaSAD(a []uint8, aStride int, b []uint8, bStride int, sad *[4]int) bool {
	if sad == nil || aStride < 16 || bStride < 16 || len(a) < 16 || len(b) < 16 ||
		aStride > (len(a)-16)/15 || bStride > (len(b)-16)/15 {
		return false
	}
	skipLumaSADAsm(&a[0], &b[0], uintptr(aStride), uintptr(bStride), sad)
	return true
}

// skipLumaSADAsm 按左上、右上、左下、右下顺序写回四个8×8 SAD。
//
//go:noescape
func skipLumaSADAsm(a, b *uint8, aStride, bStride uintptr, sad *[4]int)

// skipLumaSADDirect 语义同 skipLumaSAD:计算四象限 SAD 并返回总和。
// ME 内部调用点(16x16 宏块、行距 ≥16)布局由本包静态保证,按象限直调
// NEON 内核 sadBlock8Asm,免通用包装的逐次标量 guard;结果与 skipLumaSAD 一致。
func skipLumaSADDirect(a []uint8, aStride int, b []uint8, bStride int, sad *[4]int) int {
	sad[0] = sadBlock8Asm(&a[0], uintptr(aStride), &b[0], uintptr(bStride), 8)
	sad[1] = sadBlock8Asm(&a[8], uintptr(aStride), &b[8], uintptr(bStride), 8)
	a = a[8*aStride:]
	b = b[8*bStride:]
	sad[2] = sadBlock8Asm(&a[0], uintptr(aStride), &b[0], uintptr(bStride), 8)
	sad[3] = sadBlock8Asm(&a[8], uintptr(aStride), &b[8], uintptr(bStride), 8)
	return int(sad[0]) + int(sad[1]) + int(sad[2]) + int(sad[3])
}
