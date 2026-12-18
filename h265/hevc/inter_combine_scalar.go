// 文件说明：HEVC 8 位加权单预测整块的可移植逐像素实现，供 SIMD 与
// 非 SIMD 构建共用；数值与 interpred.go 的 weightUni 一致。
package hevc

// weightUniBlockScalar8 处理 w×h 整块，逐像素加权、舍入、偏移并夹取。
func weightUniBlockScalar8(dst []uint8, dstStride int, src []int16, srcStride,
	w, h, weight, offset, log2Wd int,
) {
	round := int32(1) << uint(log2Wd-1)
	w32, off := int32(weight), int32(offset)

	if log2Wd >= 1 {
		for j := range h {
			s := src[j*srcStride : j*srcStride+w]
			d := dst[j*dstStride : j*dstStride+w]

			for x, t16 := range s {
				v := ((int32(t16)*w32 + round) >> uint(log2Wd)) + off
				if v < 0 {
					v = 0
				} else if v > 255 {
					v = 255
				}
				d[x] = uint8(v)
			}
		}

		return
	}

	// log2Wd 为 0 时原实现先乘加再右移的路径：直接乘加即可。
	for j := range h {
		s := src[j*srcStride : j*srcStride+w]
		d := dst[j*dstStride : j*dstStride+w]

		for x, t16 := range s {
			v := int32(t16)*w32 + off
			if v < 0 {
				v = 0
			} else if v > 255 {
				v = 255
			}
			d[x] = uint8(v)
		}
	}
}
