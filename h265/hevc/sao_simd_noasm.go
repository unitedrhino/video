//go:build !goexperiment.simd || !go1.27 || !amd64 || noasm

// 文件说明：SAO 8 位行 SIMD 内核的非 simd 构建兜底,直接复用逐像素
// 标量参考实现,数值与 sao_simd.go 的 AVX2 路径完全一致。
package hevc

// saoUseSIMD8 非 simd 构建恒为 false,行调度回到泛型标量循环。
func saoUseSIMD8(shift int) bool {
	return false
}

// saoPlaneRows8 非 simd 构建不提供 8 位行视图。
func saoPlaneRows8[P pixel](plane, src []P, shift int, maxV int32) ([]uint8, []uint8, bool) {
	return nil, nil, false
}

// saoEdgeRows8 非 simd 构建不提供 8 位行视图。
func saoEdgeRows8[P pixel](dst, src, na, nb []P, maxV int32) ([]uint8, []uint8, []uint8, []uint8, bool) {
	return nil, nil, nil, nil, false
}

// saoBandRowSIMD8 标量兜底。
func saoBandRowSIMD8(dst, src []uint8, n, band int, offset *[4]int32, shift int, maxV int32) {
	saoBandRowScalar8(dst, src[:n], band, offset, shift, maxV)
}

// saoEdgeRowSIMD8 标量兜底。
func saoEdgeRowSIMD8(dst, src, na, nb []uint8, n int, offset *[4]int32, maxV int32) {
	saoEdgeRowScalar8(dst, src[:n], na[:n], nb[:n], offset, maxV)
}

// saoBandRowSIMD8Plan 标量兜底。
func saoBandRowSIMD8Plan(dst, src []uint8, n int, plan *saoBandPlan, maxV int32) {
	saoBandRowScalar8(dst, src[:n], plan.band, &plan.offset, plan.shift, maxV)
}
