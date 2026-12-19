//go:build !amd64 || noasm

// 文件说明：非 amd64 或 noasm 构建关闭整块半像素内核，保留逐行实现。
package h264enc

// hpelHorBlock 在非 amd64 或 noasm 构建返回 false，使用逐行实现。
func hpelHorBlock(buf []uint8, off, stride int, dst []uint8, h int) bool { return false }

// hpelVerBlock 在非 amd64 或 noasm 构建返回 false，使用逐行实现。
func hpelVerBlock(buf []uint8, off, stride int, dst []uint8, h int) bool { return false }

// hpelDiagBlock 在非 amd64 或 noasm 构建返回 false，使用逐行实现。
func hpelDiagBlock(buf []uint8, off, stride int, dst []uint8, h int) bool { return false }
