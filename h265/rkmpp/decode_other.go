//go:build !linux || !arm64

// 文件说明：非 Linux ARM64 平台的 MPP HEVC 解码占位实现。

package rkmpp

// newH265DecodeBackend 在非目标平台返回 ErrUnsupported。
func newH265DecodeBackend() (h265DecodeBackend, error) {
	return nil, ErrUnsupported
}

// newH264DecodeBackend 在非目标平台返回 ErrUnsupported。
func newH264DecodeBackend() (h264DecodeBackend, error) {
	return nil, ErrUnsupported
}
