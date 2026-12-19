//go:build !amd64 || noasm

// 文件说明：非 amd64 或关闭汇编构建的 4x4 残差叠加标量实现。
package h264enc

import "unsafe"

// transformAdd4x4 将 dq 中的 4x4 逆变换残差按行叠加到 pred（行距 16）上，
// 结果裁剪到 [0,255] 后写入 dst（行距 dstStride）；与汇编实现语义一致。
func transformAdd4x4(dst *uint8, dstStride uintptr, pred *uint8, dq *[16]int16) {
	for j := uintptr(0); j < 4; j++ {
		orow := unsafe.Add(unsafe.Pointer(dst), j*dstStride)
		prow := unsafe.Add(unsafe.Pointer(pred), j*16)
		for k := uintptr(0); k < 4; k++ {
			v := int(dq[j*4+k]) + int(*(*uint8)(unsafe.Add(prow, k)))
			*(*uint8)(unsafe.Add(orow, k)) = uint8(min(max(v, 0), 255))
		}
	}
}
