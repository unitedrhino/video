//go:build (!amd64 && !arm64) || noasm

// 文件说明：关闭汇编或非 amd64 平台的量化死区标量判断。
package h264enc

// is_zero 判断 dat 从 i0 起的系数是否都落在循环阈值内。
func is_zero(dat []int16, i0 int, thr []uint16) bool {
	return isZeroScalar(dat, i0, thr)
}
