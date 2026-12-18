// 文件说明：HEVC 8 位加权预测的可移植逐像素实现。
package hevc

// weightUniRowScalar8 根据权重、移位和偏移处理一行并限制到允许的像素范围。
func weightUniRowScalar8(src []int16, dst []uint8, weight, log2Wd, offset, maxV int) {
	round := int32(1) << uint(log2Wd-1)
	w32, off, mv := int32(weight), int32(offset), int32(maxV)
	for x := range src {
		v := ((int32(src[x])*w32 + round) >> uint(log2Wd)) + off
		if v < 0 {
			v = 0
		} else if v > mv {
			v = mv
		}
		dst[x] = uint8(v)
	}
}
