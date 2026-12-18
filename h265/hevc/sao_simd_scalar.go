// 文件说明：SAO 8 位行处理的逐像素参考实现，供 SIMD 路径尾部残段、
// 非simd构建兜底及差分测试共用，语义与 sao.go 的泛型标量循环一致。
package hevc

// saoBandRowScalar8 是 Band 行的逐像素实现(未命中 band 写回源值)。
func saoBandRowScalar8(dst, src []uint8, band int, offset *[4]int32, shift int, maxV int32) {
	for i, s := range src {
		v := int32(s)

		if k := (int(v>>uint(shift)) - band) & 31; k < 4 {
			dst[i] = uint8(clip3(v+offset[k], 0, maxV))
		} else {
			dst[i] = s
		}
	}
}

// saoEdgeRowScalar8 是 Edge 行的逐像素实现(cat==0 写回源值)。
func saoEdgeRowScalar8(dst, src, na, nb []uint8, offset *[4]int32, maxV int32) {
	for i, s := range src {
		v := int32(s)

		cat := sign(v-int32(na[i])) + sign(v-int32(nb[i]))
		if cat == 0 {
			dst[i] = s

			continue
		}

		k := cat + 2
		if cat > 0 {
			k = cat + 1
		}

		dst[i] = uint8(clip3(v+offset[k], 0, maxV))
	}
}
