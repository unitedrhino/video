package hevc

// 文件说明：combineInto 的 8 位加权单预测整块入口。8 位且目标为 uint8 时
// 走 weightUniBlock8（按构建选择 SIMD 或标量实现），其余路径原样转发
// interpred.go 的泛型 weightUni，保证非目标路径行为不变。

// weightUniCombine 是 weightUni 的 combine 专用入口：8 位输出走整块实现，
// 避免逐行重复构造 SIMD 常量；其他位深与泛型目标维持原路径。
func weightUniCombine[P pixel](dst []P, dstOff, dstStride int, src []int16, srcStride,
	w, h, weight, offset, denom, bitDepth int, highPrecision bool,
) {
	if bitDepth == 8 {
		if d8, ok := any(dst).([]uint8); ok {
			weightUniBlock8(d8[dstOff:], dstStride, src, srcStride,
				w, h, weight, offset, denom, highPrecision)

			return
		}
	}

	weightUni(dst, dstOff, dstStride, src, srcStride,
		w, h, weight, offset, denom, bitDepth, highPrecision)
}
