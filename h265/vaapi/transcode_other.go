//go:build !linux || !(amd64 || arm64)

// 文件说明：非 Linux x86_64/arm64 平台的 VA-API 转码器占位，始终明确返回 unsupported。
package vaapi

import (
	"fmt"

	"github.com/unitedrhino/video/h265/hevc"
	"github.com/unitedrhino/video/h265/transcode"
)

// unsupportedBackend 让其他平台保持相同 API，同时拒绝误用硬件编码能力。
type unsupportedBackend struct{ closed bool }

// newBackend 为非目标平台创建 unsupported 实现。
func newBackend(Options) backend { return &unsupportedBackend{} }

// prepare 在非目标平台拒绝准备硬件 encoder。
func (b *unsupportedBackend) prepare(int, int) error { return ErrUnsupported }

// feed 在非目标平台拒绝提交 HEVC 访问单元。
func (b *unsupportedBackend) feed([]hevc.NALUnit, uint64) ([]transcode.TaggedAU, error) {
	return nil, ErrUnsupported
}

// reap 在非目标平台返回 unsupported。
func (b *unsupportedBackend) reap() ([]transcode.TaggedAU, error) { return nil, ErrUnsupported }

// flush 在非目标平台没有可排空的输出。
func (b *unsupportedBackend) flush() []transcode.TaggedAU { return nil }

// discard 记录关闭状态；重复调用仍成功。
func (b *unsupportedBackend) discard() error { b.closed = true; return nil }

// err 返回平台不支持原因。
func (b *unsupportedBackend) err() error {
	return fmt.Errorf("%w: requires linux/amd64 or linux/arm64", ErrUnsupported)
}

// completion 在不支持的平台没有异步完成通知。
func (b *unsupportedBackend) completion() <-chan struct{} { return nil }
