//go:build linux && (amd64 || arm64)

// 文件说明：本期占位的 VA-API 硬件转码后端；探测完成后下一阶段在此接入真实转码流。
package vaapi

import (
	"fmt"

	"github.com/unitedrhino/video/h265/hevc"
	"github.com/unitedrhino/video/h265/transcode"
)

// notImplBackend 让本阶段 API 骨架保持可用：探测成功后 NewAuto 仍会因
// PrepareEncoder 返回明确的"未实现"错误而回退纯 Go，不产生假硬件输出。
type notImplBackend struct {
	opts    Options
	closed  bool
	errOnce error
}

// newBackend 创建占位后端；真实实现将在 probe 通过后替换本构造。
func newBackend(opts Options) backend {
	return &notImplBackend{opts: opts.normalized()}
}

// prepare 报告硬件转码流尚未实现；错误包装 ErrUnsupported 便于调用方分类回退。
func (b *notImplBackend) prepare(w, h int) error {
	if b.closed {
		return ErrClosed
	}
	if err := validateSize(w, h); err != nil {
		return err
	}
	b.errOnce = fmt.Errorf("%w: hardware transcode not implemented yet", ErrUnsupported)
	return b.errOnce
}

// feed 在占位后端拒绝提交访问单元。
func (b *notImplBackend) feed([]hevc.NALUnit, uint64) ([]transcode.TaggedAU, error) {
	return nil, b.notImplemented()
}

// reap 在占位后端返回当前错误。
func (b *notImplBackend) reap() ([]transcode.TaggedAU, error) { return nil, b.notImplemented() }

// flush 在占位后端没有可排空的输出。
func (b *notImplBackend) flush() []transcode.TaggedAU { return nil }

// discard 记录关闭状态；重复调用幂等。
func (b *notImplBackend) discard() error { b.closed = true; return nil }

// err 返回占位后端的未实现错误。
func (b *notImplBackend) err() error { return b.notImplemented() }

// completion 占位后端没有异步完成通知。
func (b *notImplBackend) completion() <-chan struct{} { return nil }

// notImplemented 统一返回未实现错误；未调用 prepare 时延迟构造。
func (b *notImplBackend) notImplemented() error {
	if b.errOnce == nil {
		b.errOnce = fmt.Errorf("%w: hardware transcode not implemented yet", ErrUnsupported)
	}
	return b.errOnce
}
