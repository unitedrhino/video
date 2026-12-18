// 文件说明：为单路 HEVC→H.264 转码选择 RK3576 MPP 或纯 Go 后端。
// 仅在接收媒体数据前自动回退，避免把依赖旧参考帧的图片送给新解码器。
package rkmpp

import (
	"errors"

	"github.com/unitedrhino/video/h265/hevc"
	"github.com/unitedrhino/video/h265/transcode"
)

// Stream 是 MPP 和纯 Go 共有的转码接口。一路流使用一个实例，所有调用须串行。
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

// AutoTranscoder 保存本路选定的后端和选择软件转码的原因。
type AutoTranscoder struct {
	Stream               // 使用 *Transcoder 硬件转码或 *transcode.Transcoder 软件转码。
	FallbackReason error // 选用 MPP 时为 nil，回退成功时保留探测或初始化错误。
}

// NewAuto 探测 RK3576 MPP 并按显示宽高预分配本路编解码器，失败时自动尝试纯 Go。
// 两个尺寸均为零时仅探测，实例延迟至输入时初始化。此时晚到的初始化错误与运行错误
// 一样交给调用方，从下个完整随机访问点重建参考链。仅在无法创建可用后端时返回错误。
// MPP 使用 opts 的 GOP 和 QP（零值为 60 和 28），软件回退使用完整的 transcode.Options。
func NewAuto(opts transcode.Options, width, height int) (*AutoTranscoder, error) {
	if _, err := Probe(); err != nil {
		return softwareFallback(opts, width, height, err)
	}
	hw := New(Options{GOP: opts.GOP, QP: opts.QP})
	return prepareAuto(hw, opts, width, height)
}

// prepareAuto 尝试为本路分配硬件会话。进程级探测成功后也可能因设备繁忙而失败。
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
