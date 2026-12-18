//go:build amd64 && !noasm

// 文件说明：SSE2 同时比较跳过候选的四象限。
package h264enc

// trySkipLumaSAD 仅当两块各自都有 16 行、每行至少 16 个像素可读时走汇编。
func trySkipLumaSAD(a []uint8, aStride int, b []uint8, bStride int, sad *[4]int) bool {
	if sad == nil || aStride < 16 || bStride < 16 || len(a) < 16 || len(b) < 16 ||
		aStride > (len(a)-16)/15 || bStride > (len(b)-16)/15 {
		return false
	}
	skipLumaSADAsm(&a[0], &b[0], uintptr(aStride), uintptr(bStride), sad)
	return true
}

// skipLumaSADAsm 按各自行距比较两块 16×16 像素，输出顺序为从上到下、从左到右。
//
//go:noescape
func skipLumaSADAsm(a, b *uint8, aStride, bStride uintptr, sad *[4]int)
