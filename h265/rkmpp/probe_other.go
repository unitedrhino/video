//go:build !linux || !arm64

// 文件说明：非 Linux ARM64 平台的 MPP 探测占位，保证其他架构无需厂商库即可构建。
package rkmpp

import "fmt"

// probe 在非目标平台明确返回不支持，不尝试加载其他架构的原生库。
func probe() (Info, error) {
	return Info{}, fmt.Errorf("%w: requires linux/arm64", ErrUnsupported)
}
