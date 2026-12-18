//go:build amd64 && !noasm

// 文件说明：SSE2 同时比较跳过候选的四象限。
package h264enc

// trySkipLumaSAD 仅当两块各自都有 16 行、每行至少 16 个像素可读时走汇编。
func trySkipLumaSAD(a []uint8, aStride int, b []uint8, bStride int, sad *[4]int) bool {
	if sad == nil || aStride < 16 || bStride < 16 || len(a) < 16 || len(b) < 16 ||
		aStride > (len(a)-16)/15 || bStride > (len(b)-16)/15 {
		return false
	}
	skipLumaSADAsmAvx(&a[0], &b[0], uintptr(aStride), uintptr(bStride), sad)
	return true
}

// skipLumaSADAsm 按各自行距比较两块 16×16 像素，输出顺序为从上到下、从左到右。
// SSE2 基线实现:上下两个 8×8 象限各一轮循环累加。
//
//go:noescape
func skipLumaSADAsm(a, b *uint8, aStride, bStride uintptr, sad *[4]int)

// skipLumaSADQuadAsm 四象限单遍路径:四个 8×8 象限在双累加器中同步展开,
// 一次遍历完成;数值与逐象限版一致(每累加器 ≤ 16*2040,64 位不溢出)。
//
//go:noescape
func skipLumaSADQuadAsm(a, b *uint8, aStride, bStride uintptr, sad *[4]int)

// skipLumaSADAsmAvx 支持 AVX 时选择单遍四累加器路径,减少一半循环开销。
func skipLumaSADAsmAvx(a, b *uint8, aStride, bStride uintptr, sad *[4]int) {
	if avxSadPath {
		skipLumaSADQuadAsm(a, b, aStride, bStride, sad)
		return
	}
	skipLumaSADAsm(a, b, aStride, bStride, sad)
}

// skipLumaSADDirect 在两块各含 ≥16 行、每行 ≥16 像素且行距 ≥16 的缓冲上
// 计算四象限 SAD(ME 内部调用点为 16x16 宏块,布局由本包静态保证)。
// 与通用包装 skipLumaSAD 的差别仅在省去逐次标量 guard:ME 的输入/参考
// 缓冲按宏块对齐分配,guard 恒成立;结果与 skipLumaSAD 完全一致。
// 输出顺序为左上、右上、左下、右下;返回四象限总和。
// 函数体保持可内联(ME 每宏块 1 次的热点),AVX 分派就地展开。
func skipLumaSADDirect(a []uint8, aStride int, b []uint8, bStride int, sad *[4]int) int {
	if avxSadPath {
		skipLumaSADQuadAsm(&a[0], &b[0], uintptr(aStride), uintptr(bStride), sad)
	} else {
		skipLumaSADAsm(&a[0], &b[0], uintptr(aStride), uintptr(bStride), sad)
	}
	return int(sad[0]) + int(sad[1]) + int(sad[2]) + int(sad[3])
}
