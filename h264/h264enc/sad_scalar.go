//go:build (!amd64 && !arm64) || noasm

// 文件说明：SAD 通用 Go 实现，兼容无汇编构建。
package h264enc

import "unsafe"

// sadBlockAsm 计算宽 16、高 h 的两块 8bit 像素 SAD(绝对差之和),
// 与 sad_amd64.s 的汇编实现数值一致。
func sadBlockAsm(a *uint8, aStride uintptr, b *uint8, bStride uintptr, h int) int {
	sad := 0
	for r := 0; r < h; r++ {
		ar := sadRow(a, aStride, r)
		br := sadRow(b, bStride, r)
		for c := range ar {
			d := int(ar[c]) - int(br[c])
			if d < 0 {
				d = -d
			}
			sad += d
		}
	}
	return sad
}

// sadBlock8Asm 计算 a/b 两块宽 8、高 h 的像素 SAD，aStride/bStride 为行距，返回绝对差总和；用于关闭汇编或非 amd64 构建兜底。
func sadBlock8Asm(a *uint8, aStride uintptr, b *uint8, bStride uintptr, h int) int {
	sad := 0
	for r := 0; r < h; r++ {
		ar := unsafe.Slice((*uint8)(unsafe.Add(unsafe.Pointer(a), uintptr(r)*aStride)), 8)
		br := unsafe.Slice((*uint8)(unsafe.Add(unsafe.Pointer(b), uintptr(r)*bStride)), 8)
		for c := range ar {
			d := int(ar[c]) - int(br[c])
			if d < 0 {
				d = -d
			}
			sad += d
		}
	}
	return sad
}
