// 文件说明：定义 VA-API 后端与纯 Go 回退共用的 Stream 接口、自动选择与公共配置。
// Probe 验证 libva/DRM 能力，NewAuto 在可用时选择硬件转码并支持失败回退纯 Go。
package vaapi

import (
	"errors"
	"fmt"

	"github.com/unitedrhino/video/h265/hevc"
	"github.com/unitedrhino/video/h265/transcode"
)

var (
	// ErrUnsupported 表示当前构建平台、VA 驱动能力或硬件配置不支持目标转码。
	ErrUnsupported = errors.New("vaapi: hardware transcode unsupported")
	// ErrClosed 表示实例已被 Discard 释放，重复 Discard 返回 nil。
	ErrClosed = errors.New("vaapi: transcoder closed")
	// ErrIdentity 表示输出丢失、重复或返回了未知的帧身份/标签。
	ErrIdentity = errors.New("vaapi: invalid frame identity")
)

// Options 控制硬件转码目标；零值让首个解码帧确定尺寸，并使用 GOP=60、QP=28、4Mbps。
// 字段与 rkmpp 保持一致；VA-API 当前使用固定 QP 模式，Bitrate 保留兼容。
type Options struct {
	// Width 为期望输出帧宽；零值时 PrepareEncoder 决定宽度。
	Width int
	// Height 为期望输出帧高；零值时 PrepareEncoder 决定高度。
	Height int
	// GOP 为输出帧关键帧间隔，零值取 60。
	GOP int
	// QP 为 I/P 帧量化参数，零值取 28。
	QP int
	// Bitrate 为目标码率，零值取 4Mbps；当前固定 QP 模式暂不使用该值。
	Bitrate int
}

// backend 是跨平台共享的硬件转码接口，由 Linux 实现和明确不支持的 stub 实现。
// 所有方法由 Transcoder 单线程串行调用，实现内部不必再加锁。
type backend interface {
	prepare(int, int) error
	feed([]hevc.NALUnit, uint64) ([]transcode.TaggedAU, error)
	reap() ([]transcode.TaggedAU, error)
	flush() []transcode.TaggedAU
	discard() error
	err() error
	completion() <-chan struct{}
}

// Stream 是 VA-API 硬件和纯 Go 软件共有的转码接口。一路流使用一个实例，所有调用须串行。
type Stream interface {
	// FeedAU 提交一个完整的 HEVC 访问单元，返回已就绪的 H.264 图片。
	// 每幅在途图片须使用唯一 tag，输出通过 Tag 和 Meta 关联原图。
	FeedAU(nals []hevc.NALUnit, tag uint64) ([]transcode.TaggedAU, error)
	// TryReapTagged 非阻塞取回已完成的输出及错误。
	TryReapTagged() ([]transcode.TaggedAU, error)
	// AsyncCompletion 返回异步编码完成通知，不提供通知的后端返回 nil。
	AsyncCompletion() <-chan struct{}
	// FlushTagged 在正常流结束时排出尾帧，之后须检查 Err。
	FlushTagged() []transcode.TaggedAU
	// Err 返回后端记录的转码错误。
	Err() error
	// Discard 丢弃未交付的输出并释放本路资源。
	Discard() error
}

// Probe 按需加载 libva/libva-drm 并扫描 DRM 设备，创建销毁 HEVC 解码和 H.264 编码会话；
// 失败时返回分类明确且脱敏的错误，结果在进程级缓存，与 rkmpp.Probe 语义一致。
func Probe() (Info, error) { return probe() }

// AutoTranscoder 保存本路选定的后端和选择软件转码的原因。
type AutoTranscoder struct {
	Stream               // 使用 *Transcoder 硬件转码或 *transcode.Transcoder 软件转码。
	FallbackReason error // 选用 VA-API 时为 nil，回退成功时保留探测或初始化错误。
}

// NewAuto 探测 VA-API 并按显示宽高预分配本路编解码器，失败时自动尝试纯 Go。
// 两个尺寸均为零时仅探测，实例延迟至输入时初始化。此时晚到的初始化错误与运行错误
// 一样交给调用方，从下个完整随机访问点重建参考链。仅在无法创建可用后端时返回错误。
// VA-API 使用 opts 的 GOP 和 QP（零值为 60 和 28），软件回退使用完整的 transcode.Options。
func NewAuto(opts transcode.Options, width, height int) (*AutoTranscoder, error) {
	if _, err := Probe(); err != nil {
		return softwareFallback(opts, width, height, err)
	}
	hw := New(Options{GOP: opts.GOP, QP: opts.QP})
	return prepareAuto(hw, opts, width, height)
}

// prepareAuto 尝试为本路分配硬件会话。进程级探测成功后也可能因设备繁忙或能力不足而失败。
func prepareAuto(hw *Transcoder, opts transcode.Options, width, height int) (*AutoTranscoder, error) {
	if width != 0 || height != 0 {
		if err := hw.PrepareEncoder(width, height); err != nil {
			// 先归还可能只创建了一半的会话，再分配软件缓冲。
			return softwareFallback(opts, width, height, errors.Join(err, hw.Discard()))
		}
	}
	return &AutoTranscoder{Stream: hw}, nil
}

// softwareFallback 保留硬件失败原因，软件预分配失败时直接返回软件错误。
func softwareFallback(opts transcode.Options, width, height int, reason error) (*AutoTranscoder, error) {
	sw := transcode.New(opts)
	if width != 0 || height != 0 {
		if err := sw.PrepareEncoder(width, height); err != nil {
			_ = sw.Discard()
			return nil, err
		}
	}
	return &AutoTranscoder{Stream: sw, FallbackReason: reason}, nil
}

// Transcoder 是单线程调用的 VA-API 转码实例；Feed、收割和关闭不得并发调用。
type Transcoder struct{ impl backend }

// New 创建 VA-API 转码器；动态库、设备和会话初始化延迟到 PrepareEncoder/首次 FeedAU。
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

// AsyncCompletion 返回非阻塞完成通知；本期实现不创建后台 goroutine，故为 nil。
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

// validateSize 校验 VA-API 可接受的正数、偶数 8bit 4:2:0 尺寸；上限与主流驱动保持一致。
func validateSize(w, h int) error {
	if w < 2 || h < 2 || w&1 != 0 || h&1 != 0 || w > 8192 || h > 8192 || w > (8192*8192)/h {
		return fmt.Errorf("vaapi: invalid YUV420 size %dx%d", w, h)
	}
	return nil
}
