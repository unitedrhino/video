//go:build !linux || !(amd64 || arm64)

// 文件说明：非 Linux x86_64/arm64 平台的 VA-API H.264 解码占位实现。

package vaapi

// newH264DecodeBackend 在非目标平台返回 ErrUnsupported。
func newH264DecodeBackend() (h264DecodeBackend, error) {
	return nil, ErrUnsupported
}
