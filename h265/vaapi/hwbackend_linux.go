//go:build linux && (amd64 || arm64)

// 文件说明：以内部 hwva 纯 Go 引擎实现 VA-API HEVC 解码 → NV12 → H.264 Main 编码后端。
// 所有 Feed/Reap/Flush/Discard 由调用线程串行执行；解码显示顺序与同步编码由引擎内部处理，
// 本层维护有界的输入帧身份映射，仅在输出交付后释放对应身份，并把错误稳定收敛到首次故障。
package vaapi

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/unitedrhino/video/h265/hevc"
	"github.com/unitedrhino/video/h265/transcode"
	"github.com/unitedrhino/video/h265/vaapi/internal/hwva"
)

// hwMaxAccessUnitBytes 限制单个 HEVC 访问单元大小，避免异常输入占用无界内存。
const hwMaxAccessUnitBytes = 256 << 20

// hwFrameIdentity 把内部单调 PTS 与调用方标签/元数据绑定；引擎只接触整数 PTS。
type hwFrameIdentity struct {
	tag  uint64
	meta any
}

// hwBackend 是 VA-API 硬件转码的 backend 实现，持有一路 HEVC 解码器和 H.264 编码器。
type hwBackend struct {
	opts Options
	// ctx 用于引擎调用；Stream API 没有外部取消参数，生命周期由 Discard 关闭。
	ctx context.Context

	dec hwva.Decoder
	enc hwva.Encoder

	w, h     int
	prepared bool
	closed   bool
	flushed  bool
	firstErr error

	nextSeq int64
	ids     map[int64]hwFrameIdentity // 内部 PTS → 调用方身份
	tags    map[uint64]int64          // 在途 Tag → 内部 PTS，防止重复身份
}

// newBackend 创建惰性 VA-API 后端；上下文在首次 PrepareEncoder/FeedAU 时使用。
func newBackend(opts Options) backend {
	opts = opts.normalized()
	b := &hwBackend{
		opts: opts,
		ctx:  context.Background(),
		ids:  make(map[int64]hwFrameIdentity),
		tags: make(map[uint64]int64),
	}
	if (opts.Width == 0) != (opts.Height == 0) {
		b.firstErr = errors.New("vaapi: Width and Height must be set together")
	} else if opts.Width != 0 {
		if err := validateSize(opts.Width, opts.Height); err != nil {
			b.firstErr = err
		} else {
			b.w, b.h = opts.Width, opts.Height
		}
	}
	return b
}

// wrapOpenError 把引擎能力/设备缺失映射到公开 ErrUnsupported，便于调用方分类回退。
func wrapOpenError(op string, err error) error {
	if errors.Is(err, hwva.ErrUnsupported) {
		return fmt.Errorf("%w: %s: %v", ErrUnsupported, op, err)
	}
	return fmt.Errorf("vaapi: %s: %w", op, err)
}

// initEncoder 按固定尺寸创建 H.264 Main/CABAC 编码器并返回可诊断错误。
func (b *hwBackend) initEncoder(w, h int) error {
	if b.enc != nil {
		return nil
	}
	if err := validateSize(w, h); err != nil {
		return err
	}
	hint := hwva.H264
	if hwva.H264 != hint {
		return errors.New("vaapi: unexpected codec constant")
	}
	qp := b.opts.QP
	quality := float64(51-qp) / 45.0
	enc, err := hwva.NewEncoder(b.ctx, hwva.H264, w, h,
		hwva.WithProfile(hwva.ProfileMain),
		hwva.WithQuality(quality),
		hwva.WithKeyframeInterval(b.opts.GOP),
		hwva.WithFrameRate(30))
	if err != nil {
		return wrapOpenError(fmt.Sprintf("open H.264 encoder %dx%d", w, h), err)
	}
	b.enc = enc
	b.w, b.h = w, h
	b.prepared = true
	return nil
}

// prepare 按调用方指定尺寸预分配编码器；必须在首次 FeedAU 前调用。
func (b *hwBackend) prepare(w, h int) error {
	if b.closed || b.flushed {
		return ErrClosed
	}
	if b.firstErr != nil {
		return b.firstErr
	}
	if b.nextSeq != 0 || b.dec != nil || b.prepared {
		if b.prepared && b.w == w && b.h == h {
			return nil
		}
		return errors.New("vaapi: PrepareEncoder must precede FeedAU")
	}
	if b.opts.Width != 0 && (w != b.opts.Width || h != b.opts.Height) {
		return fmt.Errorf("vaapi: requested size %dx%d differs from configured %dx%d", w, h, b.opts.Width, b.opts.Height)
	}
	if err := validateSize(w, h); err != nil {
		return err
	}
	if err := b.initEncoder(w, h); err != nil {
		return b.fail(err)
	}
	return nil
}

// openDecoder 在首次有效输入前创建 HEVC 解码器；参数集由输入码流携带。
func (b *hwBackend) openDecoder() error {
	if b.dec != nil {
		return nil
	}
	dec, err := hwva.NewDecoder(b.ctx, hwva.HEVC)
	if err != nil {
		return wrapOpenError("open HEVC decoder", err)
	}
	b.dec = dec
	return nil
}

// drainEncode 取回当前全部已编码访问单元并交付对应标签；无输出时返回 nil。
func (b *hwBackend) drainEncode() ([]transcode.TaggedAU, error) {
	var out []transcode.TaggedAU
	for {
		pkt, err := b.enc.Receive(b.ctx)
		if errors.Is(err, hwva.ErrAgain) || errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return out, fmt.Errorf("vaapi: encoder receive: %w", err)
		}
		id, ok := b.ids[pkt.PTS]
		if !ok {
			return out, fmt.Errorf("%w: encoder returned unknown PTS %d", ErrIdentity, pkt.PTS)
		}
		if len(pkt.Data) == 0 {
			return out, errors.New("vaapi: encoder returned empty access unit")
		}
		if err := verifyH264IDR(pkt.Data); err != nil {
			return out, fmt.Errorf("vaapi: invalid encoded output: %w", err)
		}
		out = append(out, transcode.TaggedAU{Data: pkt.Data, Tag: id.tag, Meta: id.meta})
		delete(b.ids, pkt.PTS)
		delete(b.tags, id.tag)
	}
}

// drainDecode 取回当前显示序解码帧，驱动编码器并收集编码输出；同时初始化惰性编码尺寸。
func (b *hwBackend) drainDecode() ([]transcode.TaggedAU, error) {
	var out []transcode.TaggedAU
	for {
		frame, err := b.dec.Receive(b.ctx)
		if errors.Is(err, hwva.ErrAgain) || errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return out, fmt.Errorf("vaapi: decoder receive: %w", err)
		}
		if _, ok := b.ids[frame.PTS]; !ok {
			frame.Release()
			return out, fmt.Errorf("%w: decoder returned unknown PTS %d", ErrIdentity, frame.PTS)
		}
		if !b.prepared {
			if b.opts.Width != 0 && (frame.Width != b.opts.Width || frame.Height != b.opts.Height) {
				frame.Release()
				return out, b.fail(fmt.Errorf("vaapi: decoded size %dx%d differs from configured %dx%d", frame.Width, frame.Height, b.opts.Width, b.opts.Height))
			}
			if err := b.initEncoder(frame.Width, frame.Height); err != nil {
				frame.Release()
				return out, b.fail(err)
			}
		}
		if frame.Width != b.w || frame.Height != b.h {
			frame.Release()
			return out, fmt.Errorf("vaapi: decoded size %dx%d differs from encoder %dx%d", frame.Width, frame.Height, b.w, b.h)
		}
		for {
			err = b.enc.Send(b.ctx, frame)
			if !errors.Is(err, hwva.ErrAgain) {
				break
			}
			more, drainErr := b.drainEncode()
			out = append(out, more...)
			if drainErr != nil {
				frame.Release()
				return out, drainErr
			}
		}
		frame.Release()
		if err != nil {
			return out, fmt.Errorf("vaapi: encoder send: %w", err)
		}
		more, err := b.drainEncode()
		out = append(out, more...)
		if err != nil {
			return out, err
		}
	}
}

// feed 提交一个 HEVC 访问单元并同步收割全部已就绪输出。
func (b *hwBackend) feed(nals []hevc.NALUnit, tag uint64) ([]transcode.TaggedAU, error) {
	if b.closed || b.flushed {
		return nil, ErrClosed
	}
	if b.firstErr != nil {
		return nil, b.firstErr
	}
	if len(nals) == 0 {
		return nil, nil
	}
	if err := b.openDecoder(); err != nil {
		return nil, b.fail(err)
	}
	hasVCL := false
	var meta any
	for i := range nals {
		if nals[i].Type.IsVCL() {
			hasVCL = true
			meta = nals[i].Opaque
			break
		}
	}
	data := hevc.MarshalAnnexB(nals)
	if len(data) == 0 {
		return nil, errors.New("vaapi: invalid empty HEVC access unit")
	}
	if len(data) > hwMaxAccessUnitBytes {
		return nil, fmt.Errorf("vaapi: HEVC access unit exceeds %d bytes", hwMaxAccessUnitBytes)
	}
	b.nextSeq++
	pts := b.nextSeq
	if hasVCL {
		if _, exists := b.tags[tag]; exists {
			return nil, fmt.Errorf("%w: duplicate in-flight tag %d", ErrIdentity, tag)
		}
		b.ids[pts] = hwFrameIdentity{tag: tag, meta: meta}
		b.tags[tag] = pts
	}
	var out []transcode.TaggedAU
	for {
		err := b.dec.Send(b.ctx, hwva.Packet{Data: data, PTS: pts})
		if !errors.Is(err, hwva.ErrAgain) {
			if err != nil {
				return out, b.fail(fmt.Errorf("vaapi: decoder send: %w", err))
			}
			break
		}
		more, drainErr := b.drainDecode()
		out = append(out, more...)
		if drainErr != nil {
			return out, b.fail(drainErr)
		}
	}
	more, err := b.drainDecode()
	out = append(out, more...)
	if err != nil {
		return out, b.fail(err)
	}
	if !hasVCL {
		delete(b.ids, pts)
	}
	return out, nil
}

// reap 非阻塞收割输出；硬件路径每个 Feed 已同步收割，因此恒为空。
func (b *hwBackend) reap() ([]transcode.TaggedAU, error) {
	if b.closed {
		return nil, ErrClosed
	}
	if b.firstErr != nil {
		return nil, b.firstErr
	}
	return nil, nil
}

// flush 排空解码重排与编码器尾帧，并释放所有尚未交付的输出身份。
func (b *hwBackend) flush() []transcode.TaggedAU {
	if b.closed || b.flushed {
		return nil
	}
	b.flushed = true
	if b.firstErr != nil || b.dec == nil {
		return nil
	}
	var out []transcode.TaggedAU
	if err := b.dec.Flush(b.ctx); err != nil {
		b.fail(fmt.Errorf("vaapi: decoder flush: %w", err))
		return out
	}
	more, err := b.drainDecode()
	out = append(out, more...)
	if err != nil {
		b.fail(err)
		return out
	}
	if b.enc != nil {
		if err := b.enc.Flush(b.ctx); err != nil {
			b.fail(fmt.Errorf("vaapi: encoder flush: %w", err))
			return out
		}
		more, err = b.drainEncode()
		out = append(out, more...)
		if err != nil {
			b.fail(err)
			return out
		}
	}
	// 合法码流中所有输出已交付；若引擎丢弃不可显示帧，剩余身份一并清理。
	clear(b.ids)
	clear(b.tags)
	return out
}

// discard 关闭两端会话并释放身份映射；重复调用幂等。
func (b *hwBackend) discard() error {
	if b.closed {
		return nil
	}
	b.closed = true
	var errs []error
	if b.dec != nil {
		if err := b.dec.Close(); err != nil {
			errs = append(errs, fmt.Errorf("vaapi: close decoder: %w", err))
		}
		b.dec = nil
	}
	if b.enc != nil {
		if err := b.enc.Close(); err != nil {
			errs = append(errs, fmt.Errorf("vaapi: close encoder: %w", err))
		}
		b.enc = nil
	}
	clear(b.ids)
	clear(b.tags)
	return errors.Join(errs...)
}

// err 返回首次硬件会话错误。
func (b *hwBackend) err() error { return b.firstErr }

// completion 返回异步完成通知；同步 VA-API 后端不创建后台 goroutine。
func (b *hwBackend) completion() <-chan struct{} { return nil }

// fail 记录首个错误，后续调用保持原始故障原因。
func (b *hwBackend) fail(err error) error {
	if b.firstErr == nil {
		b.firstErr = err
	}
	return b.firstErr
}
