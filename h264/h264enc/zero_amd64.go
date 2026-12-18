//go:build amd64 && !noasm

// 文件说明：amd64 平台的量化死区判断，使用 SSE2 同时比较 16 个系数。
package h264enc

// is_zero 判断 dat 从 i0 起的系数是否都在阈值内，非法尺寸及其他起始位置沿用标量语义。
func is_zero(dat []int16, i0 int, thr []uint16) bool {
	if (i0 == 0 || i0 == 1) && len(dat) >= 16 && len(thr) >= 8 {
		t0, t1 := int(thr[i0]), int(thr[1])
		if uint32(int(dat[i0])+t0) > uint32(2*t0) || uint32(int(dat[1])+t1) > uint32(2*t1) {
			return false
		}
		return isZero16Asm(&dat[0], &thr[0], i0)
	}
	return isZeroScalar(dat, i0, thr)
}

// isZero16Asm 比较 16 个系数的绝对值和循环阈值，skip 为 1 时忽略首系数；指针仅在调用期间使用。
//
//go:noescape
func isZero16Asm(dat *int16, thr *uint16, skip int) bool
