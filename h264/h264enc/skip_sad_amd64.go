//go:build amd64 && !noasm

// 文件说明：同时比较跳过候选的四象限(AVX2 YMM 打包,保留 SSE2 基线路径)。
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

// skipLumaSADQuadAsm 四象限单遍 AVX2 路径:上下半块各用独立 YMM 累加器,
// 相邻两行打包后单次 VPSADBW 同时处理,一次遍历完成四个 8×8 象限;
// 数值与逐象限版一致(每累加器 lane ≤ 8*2040,64 位不溢出)。
//
//go:noescape
func skipLumaSADQuadAsm(a, b *uint8, aStride, bStride uintptr, sad *[4]int)

// skipLumaSADAsmAvx 支持 AVX2 时选择单遍 YMM 打包路径,减少循环开销。
func skipLumaSADAsmAvx(a, b *uint8, aStride, bStride uintptr, sad *[4]int) {
	if avxSadPath {
		skipLumaSADQuadAsm(a, b, aStride, bStride, sad)
		return
	}
	skipLumaSADAsm(a, b, aStride, bStride, sad)
}
