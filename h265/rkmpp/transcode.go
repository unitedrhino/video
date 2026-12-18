// 文件说明：公开 Rockchip MPP HEVC 到 H.264 转码接口，并将平台 ABI 细节封装在后端实现中。
package rkmpp

import (
	"errors"
	"fmt"

	"github.com/unitedrhino/video/h265/hevc"
	"github.com/unitedrhino/video/h265/transcode"
)

var (
	// ErrUnsupported 表示当前构建平台或已确认的 MPP 配置不支持目标转码。
	ErrUnsupported = errors.New("rkmpp: hardware transcode unsupported")
	// ErrClosed 表示实例已被 Discard 释放。
	ErrClosed = errors.New("rkmpp: transcoder closed")
	// ErrIdentity 表示 MPP 丢失、重复或返回了未知的帧身份。
	ErrIdentity = errors.New("rkmpp: invalid frame identity")
)

// Options 控制硬件转码目标；零值让首个解码帧确定尺寸，并使用 GOP=60、QP=28、4Mbps。
type Options struct {
	// Width 为期望输出帧宽；零值时 PrepareEncoder 决定宽度。
	Width int
	// Height 为期望输出帧高；零值时 PrepareEncoder 决定高度。
	Height int
	// GOP 为输出帧关键帧间隔，零值取 60。
	GOP int
	// QP 为 FIXQP 的 I/P 帧量化参数，零值取 28。
	QP int
	// Bitrate 为目标码率，零值取 4Mbps；当前固定 QP 模式暂不使用该值。
	Bitrate int
}

// backend 是跨平台共享转码接口，由 ARM64 实现和明确不支持的 stub 实现。
type backend interface {
	prepare(int, int) error
	feed([]hevc.NALUnit, uint64) ([]transcode.TaggedAU, error)
	reap() ([]transcode.TaggedAU, error)
	flush() []transcode.TaggedAU
	discard() error
	err() error
	completion() <-chan struct{}
}

// Transcoder 是单线程调用的 MPP 转码实例；Feed、收割和关闭不得并发调用。
type Transcoder struct{ impl backend }

// New 创建 MPP 转码器；动态库或设备初始化延迟到 PrepareEncoder/首次 FeedAU。
func New(opts Options) *Transcoder {
	return &Transcoder{impl: newBackend(opts)}
}

// PrepareEncoder 在解码前按预期尺寸初始化 H.264 编码器。
func (t *Transcoder) PrepareEncoder(w, h int) error { return t.impl.prepare(w, h) }

// FeedAU 输入一个 HEVC 访问单元，Tag 经解码重排和编码延迟后随输出返回。
func (t *Transcoder) FeedAU(nals []hevc.NALUnit, tag uint64) ([]transcode.TaggedAU, error) {
	return t.impl.feed(nals, tag)
}

// TryReapTagged 非阻塞收割当前已完成的输出访问单元。
func (t *Transcoder) TryReapTagged() ([]transcode.TaggedAU, error) { return t.impl.reap() }

// FlushTagged 发送 EOS 并有界排空所有可用输出。
func (t *Transcoder) FlushTagged() []transcode.TaggedAU { return t.impl.flush() }

// AsyncCompletion 返回非阻塞完成通知；当前 MPP 实现不创建后台 goroutine，故为 nil。
func (t *Transcoder) AsyncCompletion() <-chan struct{} { return t.impl.completion() }

// Err 返回实例首次遇到的错误。
func (t *Transcoder) Err() error { return t.impl.err() }

// Discard 丢弃在途数据并释放解码、编码会话，重复调用幂等。
func (t *Transcoder) Discard() error { return t.impl.discard() }

// normalized 校正硬件配置并保留调用方指定的帧尺寸。
func (o Options) normalized() Options {
	if o.GOP <= 0 {
		o.GOP = 60
	}
	if o.QP < 10 || o.QP > 51 {
		o.QP = 28
	}
	if o.Bitrate <= 0 {
		o.Bitrate = 4_000_000
	}
	return o
}

// validateSize 校验 MPP 可接受的正数、偶数 8bit 4:2:0 尺寸。
func validateSize(w, h int) error {
	if w < 2 || h < 2 || w&1 != 0 || h&1 != 0 || w > 8192 || h > 8192 || w > (8192*8192)/h {
		return fmt.Errorf("rkmpp: invalid YUV420 size %dx%d", w, h)
	}
	return nil
}
