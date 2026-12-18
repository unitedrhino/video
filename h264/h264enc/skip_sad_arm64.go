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
