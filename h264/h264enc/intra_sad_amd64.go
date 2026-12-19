//go:build amd64 && !noasm

// 文件说明：4x4 帧内模式选择 SAD 的 amd64 汇编桥接,供 intraPredictChoose4x4 热路径调用。
package h264enc

import "unsafe"

// intra4x4SadPtrAsm 计算原始块 r(4x4 块首指针,跨距 16)与预测行打包
// dword x0..x3 的 16 字节绝对差总和;由 intra_sad_amd64.s 的 SSE2
// PSADBW 内核实现,数值与 pixSad4 逐位一致。
//
//go:noescape
func intra4x4SadPtrAsm(r *uint8, x0, x1, x2, x3 uint32) int

// intra4x4SadAsm 计算原始块 blockin(4x4,跨距 16)与预测行打包 dword
// x0..x3 的 16 字节绝对差总和;数值与 pixSad4 逐位一致。
func intra4x4SadAsm(blockin []uint8, x0, x1, x2, x3 uint32) int {
	return intra4x4SadPtrAsm((*uint8)(unsafe.Pointer(unsafe.SliceData(blockin))), x0, x1, x2, x3)
}
