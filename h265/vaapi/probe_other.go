//go:build !linux || !(amd64 || arm64)

// 文件说明：非 Linux x86_64/arm64 平台的 VA-API 占位，保证其他平台无需 libva 即可构建。
package vaapi

import "fmt"

// probe 在非目标平台明确返回不支持，不尝试加载其他架构的原生库。
func probe() (Info, error) {
	return Info{}, fmt.Errorf("%w: requires linux/amd64 or linux/arm64", ErrUnsupported)
}

// HasHEVCDecode 与 HasH264Encode 在 probe.go 中定义，占位平台返回零值 Info 时自然为 false。
