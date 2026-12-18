// 文件说明：验证量化死区向量路径与标量路径对所有系数边界的语义一致。
package h264enc

import "testing"

// TestIsZeroMatchesScalar 验证随机阈值、系数和跳过首系数时的判断结果。
func TestIsZeroMatchesScalar(t *testing.T) {
	seed := uint32(91)
	next := func() uint32 {
		seed ^= seed << 13
		seed ^= seed >> 17
		seed ^= seed << 5
		return seed
	}
	for trial := 0; trial < 200000; trial++ {
		var values [16]int16
		var threshold [8]uint16
		for i := range values {
			values[i] = int16(next())
		}
		for i := range threshold {
			threshold[i] = uint16(next())
		}
		if trial%2 == 0 {
			for i := range values {
				values[i] = int16(int(next()%201) - 100)
			}
		}
		for _, start := range []int{0, 1, 2, 7, 15, 16} {
			want := isZeroScalar(values[:], start, threshold[:])
			if got := is_zero(values[:], start, threshold[:]); got != want {
				t.Fatalf("trial=%d start=%d got=%t want=%t values=%v threshold=%v", trial, start, got, want, values, threshold)
			}
		}
	}
}

// TestIsZeroBoundaries 验证有符号最小值与无符号阈值边界及每个系数位置。
func TestIsZeroBoundaries(t *testing.T) {
	for _, limit := range []uint16{0, 1, 32766, 32767, 32768, 65535} {
		for _, value := range []int16{-32768, -32767, -1, 0, 1, 32766, 32767} {
			for position := 0; position < 16; position++ {
				for _, start := range []int{0, 1} {
					var values [16]int16
					var threshold [8]uint16
					for i := range threshold {
						threshold[i] = limit
					}
					values[position] = value
					want := position < start || (int(value) >= -int(limit) && int(value) <= int(limit))
					if got := is_zero(values[:], start, threshold[:]); got != want {
						t.Fatalf("value=%d limit=%d position=%d start=%d got=%t want=%t", value, limit, position, start, got, want)
					}
				}
			}
		}
	}
}
