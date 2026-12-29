//go:build linux && (amd64 || arm64)

// 文件说明：Linux VA-API H.264 解码适配，复用共享硬件解码生命周期实现。

package vaapi

import (
	"context"
	"errors"
	"fmt"
	"image"

	"github.com/unitedrhino/video/h265/vaapi/internal/hwva"
)

// linuxH264DecodeBackend 为 H.264 保留 Annex-B 输入及 AU 大小校验。
type linuxH264DecodeBackend struct{ *linuxDecodeBackend }

// newH264DecodeBackend 创建 VA-API H.264 解码器。
func newH264DecodeBackend() (h264DecodeBackend, error) {
	ctx := context.Background()
	dec, err := hwva.NewDecoder(ctx, hwva.H264)
	if err != nil {
		return nil, wrapOpenError("open H.264 decoder", err)
	}
	return &linuxH264DecodeBackend{linuxDecodeBackend: &linuxDecodeBackend{ctx: ctx, dec: dec}}, nil
}

// decode 校验并提交一个完整 Annex-B H.264 访问单元。
func (b *linuxH264DecodeBackend) decode(data []byte) ([]*image.YCbCr, error) {
	if b.closed {
		return nil, ErrClosed
	}
	if b.firstErr != nil {
		return nil, b.firstErr
	}
	if len(data) == 0 {
		return nil, errors.New("vaapi: invalid empty H.264 access unit")
	}
	if len(data) > hwMaxAccessUnitBytes {
		return nil, fmt.Errorf("vaapi: H.264 access unit exceeds %d bytes", hwMaxAccessUnitBytes)
	}
	return b.submit(data)
}
