// 文件说明：H.265(HEVC) → H.264(AVC) 纯 Go 转码器。解码侧完整承接
// hevc 包能力(8–16bit、4:2:0/4:2:2/4:4:4/单色、tiles、wavefront、无损),
// 编码前统一归一为 h264enc 接受的 YUV420 8bit:高位深做位深下变换,
// 4:2:2/4:4:4 做色度下采样,单色补中性色度;非 16 对齐尺寸由 h264enc
// 的 SPS 裁剪逻辑处理。整条链路零 cgo。
//
// 主要模块划分：
//   - 同步转码主链路（Feed/FeedTagged/Flush）：逐 AU 解码→归一→编码；
//   - 单 Feed 内流水线（Pipeline）：本批内归一化与上一帧编码重叠；
//   - 跨 Feed 异步编码（AsyncEncode）：Feed 返回允许保留 1 个在途编码，
//     已完成时在非空 Feed 或显式完成通知后收割，配合 Close 取消；
//   - 归一化（normalize420 及采样辅助）与参数收敛（Options.norm）。
package transcode

import (
	"errors"
	"fmt"

	"github.com/unitedrhino/video/h264/h264enc"
	"github.com/unitedrhino/video/h265/hevc"
)

// runEncodePipeline 在新协程执行异步编码流水线，并兜底恢复 panic，
// 与迁移前携带 panic 恢复的协程启动语义一致。
func runEncodePipeline(fn func()) {
	go func() {
		defer func() { _ = recover() }()
		fn()
	}()
}

var (
	// ErrStreamBad 输入不是合法的 HEVC Annex-B 流(无法切分 NAL 或解码失败)。
	ErrStreamBad = errors.New("transcodeH265StreamBad")
	// ErrEncodeBad 归一后的帧无法被 H.264 编码器接受(尺寸超限等)。
	ErrEncodeBad = errors.New("transcodeH264EncodeBad")
	// ErrClosed 已被 Close 关闭；仅异步实例可关闭，关闭后不可再转码。
	ErrClosed = errors.New("transcodeClosed")
)

// Options 转码器配置;零值可用(全部取默认)。
type Options struct {
	// GOP H.264 关键帧周期，以输出帧数计；0 仅首帧 IDR，1 全 IDR。
	// 实时共享播放必须显式设置正周期，例如 25fps 取 50，避免后加入者无法解码。
	GOP int
	// QP I 帧固定量化参数,范围 [10,51];0 取默认 28。
	QP int
	// QPInter P 帧固定量化参数,范围 [10,51];0 时 CABAC 默认取 QP+5，CAVLC 取 QP。
	// CABAC 下提高 P 帧 QP 可把码率收敛到 FFmpeg 同级，同时保留 I 帧质量余量。
	QPInter int
	// CABAC 启用 H.264 Main/CABAC 熵编码；false 保持 Baseline/CAVLC。
	// 低于 1280×720 时自动退回 CAVLC，以兼容现有 baseline 解码器与低分辨率实时场景。
	CABAC bool
	// EncodeSpeed 编码速度/质量权衡,透传 h264enc.RunParam.EncodeSpeed。
	// 零值视为未设置,取默认快速档 8(禁去块,实测较质量最好档快 45%、
	// 平均 Y-PSNR 代价约 0.3dB);-1 = 质量最好档(h264enc 语义 0);
	// <-1 归默认。转码产物为有损重编码,无跨版本码流稳定性承诺。
	EncodeSpeed int
	// PreferSkip 启用较宽松的帧间跳过判定，适用于接受画质取舍的低 CPU 场景。
	PreferSkip bool
	// SkipSAD 在 PreferSkip 下同时限制最大与总 SAD，用于24–30fps源的画质/CPU平衡档。
	SkipSAD bool
	// DisableDeblock 关闭 H.264 环路去块滤波，恢复速度档 8/10 的历史行为。
	// 零值(v0.3.0 起)在所有速度档启用去块，修复标准时序后以小幅 CPU 换取
	// 重建参考帧质量与码率效率；仅需逐字节复现旧行为时置 true。
	DisableDeblock bool
	// DisablePFrameQPMix 关闭 P 帧量化混合，固定所有 P 帧使用 QPInter。
	// 零值在 CABAC 且 QPInter 高于 QP 时，每 4 个 P 帧的首帧使用 QPInter-1，
	// 以约 1~2% 码率增量换取更接近 FFmpeg 同码率的 Y-PSNR。
	DisablePFrameQPMix bool
	// SliceCount 固定行 slice 数；0 保持默认单 slice，2/4 启用并行 slice。
	SliceCount int

	// Pipeline 允许同一次 Feed 内的多帧解码、归一化与上一帧编码重叠。
	// Feed 返回前会等待本批编码结束，每次只输入一个 AU 时没有跨 Feed 并行收益。
	// 未设置 PipelineSet 时默认开启；低于像素阈值始终串行。
	Pipeline bool
	// PipelineSet 标记 Pipeline 被显式设置(区分零值语义)。
	PipelineSet bool

	// AsyncEncode 跨 Feed 异步编码原型：开启后 FeedTagged 返回时允许保留
	// 至多 1 个在途编码，其输入解码/归一化与在途编码时间重叠；非空 Feed
	// 或 TryReapTagged 非阻塞收割已完成编码，Flush 收割全部。仅在 Pipeline 生效时启用。
	// 显式关闭 Pipeline 或低于阈值时，此选项不产生跨 AU 重叠。
	// 开启后输出可能跨 Feed 交付，逐 AU 依赖同步输出时序的调用方不应开启；
	// 默认关闭，行为与同步模式字节一致。
	AsyncEncode bool
	// NotifyCompletion 启用固定容量的异步编码完成通知，由调用线程在下一次输入前及时收割。
	// 仅 AsyncEncode 生效；不改变 Feed/Flush 同步合同或最多一个在途编码的限制。
	NotifyCompletion bool
	// DecoderThreads 解码侧 wavefront/滤波并发上限(单幅图片内的 goroutine 数)。
	// 默认 1 串行；高分辨率真实 WPP 流可显式尝试 4 线程，小分辨率下
	// 调度开销可能超过收益。仅首次解码前生效。
	DecoderThreads int
	// EarlyNoLeadingOutput 只提前交付干净IDR_N_LP首图，不改变重排序与编解码质量。
	EarlyNoLeadingOutput bool
	// ParallelIRAP 仅在单线程解码配置下启用关键帧的两路解码。
	ParallelIRAP bool
}

// norm 校正量化和速度参数，并解析流水线开关的零值语义。
func (o *Options) norm() {
	if o.QP < 10 || o.QP > 51 {
		o.QP = 28
	}
	if o.QPInter < 10 || o.QPInter > 51 {
		if o.CABAC {
			o.QPInter = min(51, o.QP+5)
		} else {
			o.QPInter = o.QP
		}
	}
	if o.GOP < 0 {
		o.GOP = 0
	}
	// EncodeSpeed 零值视为未设置,取默认快速档 8;需要质量最好档显式
	// 传 h264enc 语义的 0 会与零值冲突,故约定:-1 = 质量最好(0 档),
	// 其余 -1 外负值非法归默认。
	if o.EncodeSpeed == 0 {
		o.EncodeSpeed = 8
	}
	if o.EncodeSpeed < -1 {
		o.EncodeSpeed = 8
	}
	if !o.PipelineSet {
		o.Pipeline = true // 默认启用,initEncoder 内按分辨率阈值生效
	}
	// DecoderThreads 缺省串行：hevc 解码器在小分辨率(352x288 级)下
	// wavefront 多线程的调度开销大于收益，且默认行为须与历史一致。
	if o.DecoderThreads < 1 {
		o.DecoderThreads = 1
	}
}

// Transcoder 把 HEVC Annex-B 流转码为 H.264 Annex-B 流。
// 实例有状态(解码参考链 + 编码器),一路流必须按序喂入同一实例,
// 不可跨流复用;非并发安全(方法只允许同一调用线程按序调用,
// AsyncEncode 产生的编码 goroutine 由实例内部串行化,不用额外加锁);
// AsyncEncode 开启时可显式 Close,否则流结束后 Flush。
type Transcoder struct {
	opts Options
	dec  hevc.Decoder
	// decInited 标记 dec 已完成首帧前的线程配置;线程数由 DecoderThreads
	// 决定(默认 1 串行,小分辨率调度开销大于收益)。
	decInited     bool
	enc           *h264enc.Encoder
	encodedFrames int  // 已成功编码帧数，用于按 GOP 选择 I/P 帧量化参数。
	encodedP      int  // 已成功编码的 P 帧数，用于确定性 P 帧量化混合。
	fullRange     bool // 首帧源 YUV 是否为全范围，预分配编码器在首帧前据此补齐 VUI。
	// 要转换布局或位深的帧使用自有双缓冲，允许归一化下一帧时编码上一帧。
	buffers [2]yuvFrame
	bufSeq  int // 交替序号
	// pipeline 表示当前尺寸允许流水线；pipeDone 只由单个编码任务发送一次，调用方收割。
	pipeline    bool
	pipeDone    chan encodeResult
	pipeReady   chan struct{} // 固定容量1；结果写入后通知消费者，允许合并重复通知。
	pipePicture *hevc.Picture // 在途编码直接读取的图片，由调用线程收割后归还。
	pendingOut  []TaggedAU
	pipeErr     error
	w, h        int
	// async 标记 AsyncEncode 原型模式：pipeDone 允许跨 Feed 保留(有界 1 个)。
	async bool
	// closed 标记已 Close；关闭时已等待在途编码回收,此后拒绝新输入。
	closed bool
	// encodeHook 编码函数注入点：默认 nil 走 encodeFrame；仅供测试注入
	// 编码错误/异常，验证异步任务的失败传播与回收，生产路径零开销。
	encodeHook func(f yuvFrame, w, h int) ([]byte, error)
}

// setPipeErr 记录流水线编码错误(仅首次)。
func (t *Transcoder) setPipeErr(err error) {
	if t.pipeErr == nil {
		t.pipeErr = err
	}
}

// yuvFrame 一帧紧凑 YUV420 平面；编码器使用独立缓冲保存重建帧。
type yuvFrame struct {
	y, u, v []byte
}

// encodeResult 把异步编码结果和错误一起交回调用方，后台任务不改写转码器错误状态。
type encodeResult struct {
	au   []byte
	err  error
	tag  uint64 // 与本次编码图片绑定，不从输入到达顺序推测。
	meta any    // 与编码图片的 Picture.Opaque 绑定，穿越异步延迟交付。
}

// TaggedAU 保存 H.264 访问单元与对应 HEVC 图片的调用方标签；不输出图片不会产生记录。
// Meta 原样返回输出图片携带的 Picture.Opaque（不输出或解码器合成图片不产生记录），
// 供调用方按图片身份恢复时间戳或代次，无需在输入侧维护有界映射；Meta 不参与 JSON 序列化。
type TaggedAU struct {
	Data []byte // 独立持有的 H.264 Annex-B 访问单元。
	Tag  uint64 // HEVC 首个 slice 的 NALUnit.Tag，经 Picture.Tag 穿过重排序。
	Meta any    `json:"-"` // HEVC 首个 slice 的 NALUnit.Opaque，经 Picture.Opaque 穿过重排序。
}

// New 创建转码器;opts 零值取默认(GOP=0 仅首帧 I,QP=28)。
func New(opts Options) *Transcoder {
	opts.norm()
	t := &Transcoder{opts: opts, async: opts.AsyncEncode}
	t.dec.EarlyNoLeadingOutput(opts.EarlyNoLeadingOutput)
	t.dec.ParallelIRAP(opts.ParallelIRAP)
	if opts.AsyncEncode && opts.NotifyCompletion {
		t.pipeReady = make(chan struct{}, 1)
	}
	return t
}

// AsyncCompletion 返回有界编码完成通知。未启用时为 nil，通知可合并或过期，不代表必然有新输出。
// 调用方收到通知后应在原转码调用线程上调用 TryReapTagged；通道不关闭。
func (t *Transcoder) AsyncCompletion() <-chan struct{} { return t.pipeReady }

// TryReapTagged 非阻塞收割已完成的在途编码，保留显示顺序、Tag、Meta 和首次错误。
// 无新输入也可调用；未完成时返回空，不启动额外编码或阻塞等待。
func (t *Transcoder) TryReapTagged() ([]TaggedAU, error) {
	if t.closed {
		return nil, ErrClosed
	}
	if !t.async || t.pipeErr != nil || t.pipeDone == nil {
		return nil, t.pipeErr
	}
	return t.finishFeed(nil, nil)
}

// Feed 喂入一段 HEVC Annex-B 数据(通常是完整或增量的访问单元),
// 返回本次转码产出的 H.264 访问单元列表(HEVC 帧重排序可能使产出
// 滞后于输入,无产出时返回空切片)。流结束时调用 Flush 取残余帧;
// AsyncEncode 开启时未完成的输出可能延迟到后续非空 Feed 或 Flush。
func (t *Transcoder) Feed(annexB []byte) ([][]byte, error) {
	out, err := t.FeedTagged(annexB, 0)
	return untagAccessUnits(out), err
}

// FeedTagged 给本次输入的 NAL 附加标签；单次可输入一个 AU，其图片在后续 Feed/Flush 输出时仍保留标签。
// 调用方若一次输入多幅图片，这些图片共享本次标签；需要逐图片关联时必须逐 AU 输入。
// 同步模式(默认)下返回前收齐本批全部编码；AsyncEncode 模式下未完成的末帧
// 可延迟至后续非空 Feed、TryReapTagged 或 Flush。编码完成后可非阻塞收割，错误随之返回；
// 无后续输入时可响应 AsyncCompletion，或由 Flush/Close 等待收割。
func (t *Transcoder) FeedTagged(annexB []byte, tag uint64) ([]TaggedAU, error) {
	if t.pipeErr != nil {
		return nil, t.pipeErr
	}
	if t.closed {
		return nil, ErrClosed
	}
	if len(annexB) == 0 {
		return nil, nil
	}
	var out []TaggedAU
	if !t.decInited {
		t.dec.Threads(t.opts.DecoderThreads)
		t.decInited = true
	}
	for _, nal := range hevc.SplitAnnexB(annexB) {
		nal.Tag = tag
		pics, decodeErr := t.dec.DecodeNAL(nal)
		aus, encodeErr := t.transcodePictures(pics)
		out = append(out, aus...)
		if encodeErr != nil {
			return t.finishFeed(out, encodeErr)
		}
		if decodeErr != nil {
			return t.finishFeed(out, fmt.Errorf("%w: %v", ErrStreamBad, decodeErr))
		}
	}
	return t.finishFeed(out, nil)
}

// FeedAU 输入调用方已解析的一个访问单元；每个 NAL 按输入顺序覆盖 Tag，
// Opaque 原样保留给解码图片。Annex-B 字节流入口见 FeedTagged。
func (t *Transcoder) FeedAU(nals []hevc.NALUnit, tag uint64) ([]TaggedAU, error) {
	if t.pipeErr != nil {
		return nil, t.pipeErr
	}
	if t.closed {
		return nil, ErrClosed
	}
	if len(nals) == 0 {
		return nil, nil
	}
	var out []TaggedAU
	if !t.decInited {
		t.dec.Threads(t.opts.DecoderThreads)
		t.decInited = true
	}
	for _, nal := range nals {
		nal.Tag = tag
		pics, decodeErr := t.dec.DecodeNAL(nal)
		aus, encodeErr := t.transcodePictures(pics)
		out = append(out, aus...)
		if encodeErr != nil {
			return t.finishFeed(out, encodeErr)
		}
		if decodeErr != nil {
			return t.finishFeed(out, fmt.Errorf("%w: %v", ErrStreamBad, decodeErr))
		}
	}
	return t.finishFeed(out, nil)
}

// Flush 结束一路流，取出解码器重排序缓冲中的残余帧并同步转码。
// 调用后通过 Err 检查尾帧失败；之后实例只能丢弃，不可继续 Feed。
// AsyncEncode 模式下 Flush 同时收割最后一批在途输出。
func (t *Transcoder) Flush() [][]byte {
	return untagAccessUnits(t.FlushTagged())
}

// FlushTagged 排出真实重排缓存的尾帧并保留图片 Tag；调用后应通过 Err 检查尾帧失败。
// 异步模式的最后一个在途编码也在此强制收割（Flush 是流的终点，不能再延迟交付）；
// 之后实例不可继续 Feed。
func (t *Transcoder) FlushTagged() []TaggedAU {
	if t.closed {
		return nil
	}
	out, err := t.transcodePictures(t.dec.Flush())
	out, err = t.finishFeed(out, err)
	// finishFeed 在异步模式下可能保留未完成的末帧任务，这里作为终点必须收割；
	// 错误路径下 finishFeed 已强制回收，pipeDone 为 nil，不会重复等待。
	if t.pipeDone != nil {
		out = t.reapPipe(out)
	}
	return out
}

// Err 返回已保存的首次转码失败，供保持原有返回签名的 Flush 调用方检查尾帧错误。
func (t *Transcoder) Err() error { return t.pipeErr }

// Close 取消并回收异步实例：丢弃未交付的在途输出并等待其编码任务结束，
// 保证返回后无后台 goroutine 存活，并释放解码器持有的图片及元数据。仅 AsyncEncode 实例可关闭，关闭后
// Feed 返回 ErrClosed，FlushTagged 返回空且 Err 返回 ErrClosed。
// 同步实例始终返回 nil。若关闭时发现在途或此前已有编码/解码错误，则返回该错误。
// Close 与转码方法必须由同一调用线程按序调用。
func (t *Transcoder) Close() error {
	if !t.async {
		return nil
	}
	if t.closed {
		return ErrClosed
	}
	t.closed = true
	t.pendingOut = nil
	defer t.dec.Reset()
	priorErr := t.pipeErr
	if err := t.drainPipe(); err != nil {
		t.setPipeErr(err)
		return t.pipeErr
	}
	if priorErr != nil {
		return priorErr
	}
	t.setPipeErr(ErrClosed) // 成功取消时标记实例已关闭，后续调用可辨识关闭状态
	return nil
}

// Discard 取消异步转码并丢弃未交付输出；等待在途编码结束后返回。
// 与 Close 等价，调用方可按资源丢弃语义选择名称。
func (t *Transcoder) Discard() error { return t.Close() }

// drainPipe 等待在途编码任务结束并丢弃其结果，Close/Discard 复用；
// 结果通道只收不关，任务保证恰好发送一次，不会永久阻塞。
func (t *Transcoder) drainPipe() error {
	if t.pipeDone == nil {
		return nil
	}
	result := <-t.pipeDone
	t.releasePipePicture()
	if result.err != nil {
		t.setPipeErr(result.err)
	}
	return result.err
}

// releasePipePicture 在收割编码结果后清空在途状态，由调用线程更新解码器引用计数。
func (t *Transcoder) releasePipePicture() {
	t.pipeDone = nil
	t.pipePicture.Release()
	t.pipePicture = nil
}

// transcodePictures 按显示顺序转换图片，借用的图片保留到异步编码结果收割。
func (t *Transcoder) transcodePictures(pics []*hevc.Picture) ([]TaggedAU, error) {
	var out []TaggedAU
	for i, p := range pics {
		tag, meta := p.Tag, p.Opaque
		var au []byte
		var err error
		if t.pipeErr != nil {
			err = t.pipeErr
		} else {
			au, err = t.transcodePicture(p, meta)
		}
		if t.pipePicture != p {
			p.Release()
		}
		if err != nil {
			for _, rest := range pics[i+1:] {
				rest.Release()
			}
			return out, err
		}
		if au != nil {
			out = append(out, TaggedAU{Data: au, Tag: tag, Meta: meta})
		}
	}
	return out, nil
}

// finishFeed 按帧序先收割已完成的上一批任务；同步模式继续等待末帧，
// 异步模式保留未完成的末帧任务跨 Feed 重叠，已完成任务则非阻塞收割。
// 即使解码失败也不遗留后台编码。
func (t *Transcoder) finishFeed(out []TaggedAU, err error) ([]TaggedAU, error) {
	t.setPipeErr(err)
	out = append(out, t.pendingOut...)
	t.pendingOut = nil
	if t.pipeDone != nil {
		if !t.async || t.pipeErr != nil {
			out = t.reapPipe(out)
		} else {
			select {
			case result := <-t.pipeDone:
				t.releasePipePicture()
				t.setPipeErr(result.err)
				if result.au != nil && result.err == nil {
					out = append(out, TaggedAU{Data: result.au, Tag: result.tag, Meta: result.meta})
				}
			default:
			}
		}
	}
	if err == nil {
		err = t.pipeErr
	}
	return out, err
}

// reapPipe 收割在途编码结果并追加到输出；调用前提 pipeDone 非 nil。
func (t *Transcoder) reapPipe(out []TaggedAU) []TaggedAU {
	result := <-t.pipeDone
	t.releasePipePicture()
	t.setPipeErr(result.err)
	if result.au != nil && result.err == nil {
		out = append(out, TaggedAU{Data: result.au, Tag: result.tag, Meta: result.meta})
	}
	return out
}

// encodePipeline 执行一次后台编码，捕获 panic 并通过结果通道交付，保证调用线程可收割错误。
// 结果通道有一个缓冲且只有一个发送者，不关闭通道，避免停止过程发生重复关闭或永久阻塞。
func (t *Transcoder) encodePipeline(frame yuvFrame, w, h int, done chan<- encodeResult, result encodeResult) {
	result.au, result.err = nil, nil
	ready := t.pipeReady
	defer func() {
		if recovered := recover(); recovered != nil {
			result.err = fmt.Errorf("%w: 编码异常: %v", ErrEncodeBad, recovered)
		}
		done <- result
		if ready != nil {
			// 先发布结果再通知，旧通知允许合并；消费者始终非阻塞检查在途任务。
			select {
			case ready <- struct{}{}:
			default:
			}
		}
	}()
	if t.encodeHook != nil {
		result.au, result.err = t.encodeHook(frame, w, h)
	} else {
		result.au, result.err = t.encodeFrame(frame, w, h)
	}
}

// transcodePicture 归一化一帧并编码;首帧时按源尺寸(裁剪窗口内)
// 惰性创建 H.264 编码器,后续帧要求尺寸一致,否则视为流损坏。
// 残缺帧(Picture.Corrupt,丢片或参考缺失)照常转码——输出帧结构完整,
// 是否采信由调用方决定,这里不中断整条流。
// 流水线模式:归一(本 goroutine)与编码(独立 goroutine)双缓冲交替,
// 两阶段时间重叠；同步模式错误在本次 Feed 返回前收割,异步模式允许
// 末帧任务跨 Feed 存活,由下一批/Flush/Close 收割。
func (t *Transcoder) transcodePicture(p *hevc.Picture, meta any) ([]byte, error) {
	w, h := p.CropW, p.CropH
	if w <= 0 || h <= 0 {
		return nil, nil
	}
	if t.enc == nil {
		if err := t.initEncoder(w, h, p.FullRange); err != nil {
			return nil, err
		}
	} else if w != t.w || h != t.h {
		return nil, fmt.Errorf("%w: 分辨率变化 %dx%d != %dx%d", ErrStreamBad, w, h, t.w, t.h)
	} else if t.fullRange != p.FullRange {
		if t.encodedFrames == 0 && t.pipeDone == nil {
			t.enc.SetFullRange(p.FullRange)
			t.fullRange = p.FullRange
		} else {
			return nil, fmt.Errorf("%w: 颜色范围在流中变化", ErrStreamBad)
		}
	}
	frame, borrowed := borrowTight420(p, w, h)
	if !borrowed {
		// 双缓冲让布局转换与上一帧编码重叠；借用帧不占用备用缓冲。
		index := 0
		if t.pipeline {
			index = t.bufSeq & 1
			t.bufSeq++
		}
		frame = t.buffers[index]
		normalize420(p, frame.y, frame.u, frame.v, w, h)
	}
	if t.pipeline {
		if t.pipeDone != nil {
			result := <-t.pipeDone
			t.releasePipePicture()
			if result.err != nil {
				t.setPipeErr(result.err)
				return nil, result.err
			}
			t.pendingOut = append(t.pendingOut, TaggedAU{Data: result.au, Tag: result.tag, Meta: result.meta})
		}
		done := make(chan encodeResult, 1)
		t.pipeDone = done
		if borrowed {
			t.pipePicture = p
		}
		tag := p.Tag
		runEncodePipeline(func() {
			t.encodePipeline(frame, w, h, done, encodeResult{tag: tag, meta: meta})
		})
		return nil, nil // 输出经 pendingOut 延迟收割
	}
	return t.encodeFrame(frame, w, h)
}

// borrowTight420 返回与归一化行布局逐字节相同的 8 位 4:2:0 只读平面。
func borrowTight420(p *hevc.Picture, w, h int) (yuvFrame, bool) {
	if (w|h)&1 != 0 || p.ChromaFormat != 1 || p.BitDepth != 8 || p.BitDepthC != 8 ||
		p.Y16 != nil || p.Cb16 != nil || p.Cr16 != nil ||
		p.CropX != 0 || p.CropY != 0 || p.StrideY != w || p.StrideC != w/2 ||
		p.Width < w || p.Height < h || p.WidthC < w/2 || p.HeightC < h/2 {
		return yuvFrame{}, false
	}
	y, c := w*h, w*h/4
	if len(p.Y) < y || len(p.Cb) < c || len(p.Cr) < c {
		return yuvFrame{}, false
	}
	return yuvFrame{y: p.Y[:y:y], u: p.Cb[:c:c], v: p.Cr[:c:c]}, true
}

// untagAccessUnits 兼容旧 Feed/Flush 返回类型，不复制访问单元像素或码流。
func untagAccessUnits(tagged []TaggedAU) [][]byte {
	if len(tagged) == 0 {
		return nil
	}
	out := make([][]byte, len(tagged))
	for i, au := range tagged {
		out[i] = au.Data
	}
	return out
}

// encodeFrame 只读使用输入平面，以编码器自有缓冲保存重建帧。
func (t *Transcoder) encodeFrame(f yuvFrame, w, h int) ([]byte, error) {
	qp := t.opts.QP
	isP := false
	if t.encodedFrames > 0 && (t.opts.GOP <= 0 || t.encodedFrames%t.opts.GOP != 0) {
		isP = true
		qp = t.opts.QPInter
		if !t.opts.DisablePFrameQPMix && t.opts.QPInter > t.opts.QP && t.opts.QPInter > 10 && t.encodedP%4 == 0 {
			qp = t.opts.QPInter - 1
		}
	}
	au, err := t.enc.EncodeFrame(h264enc.RunParam{
		QPMin:       qp,
		QPMax:       qp,
		EncodeSpeed: t.opts.EncodeSpeed,
		PreferSkip:  t.opts.PreferSkip,
		SkipSAD:     t.opts.SkipSAD,
		Deblock:     !t.opts.DisableDeblock,
		FrameType:   0, // 按 GOP 规则
	}, h264enc.IoYuv{
		Yuv:    [3][]byte{f.y, f.u, f.v},
		Stride: [3]int{w, w / 2, w / 2},
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrEncodeBad, err)
	}
	// h264enc 的返回切片与其内部输出缓冲共享,下次编码即被覆写,
	// 必须拷贝出独立副本(与 C 的 coded_data 指针语义一致)。
	t.encodedFrames++
	if isP {
		t.encodedP++
	}
	return append([]byte(nil), au...), nil
}

// PrepareEncoder 在媒体输入前按已验证的显示尺寸预分配编码器；不解码、编码或交付任何帧。
func (t *Transcoder) PrepareEncoder(w, h int) error {
	if t.closed || t.decInited || t.enc != nil || t.pipeDone != nil {
		return ErrEncodeBad
	}
	if w <= 0 || h <= 0 || w > 1920*1080 || h > (1920*1080)/w {
		return ErrEncodeBad
	}
	return t.initEncoder(w, h, false)
}

// initEncoder 按首帧尺寸创建编码器与帧缓冲,并按 Options 决定
// 是否启动流水线(像素 ≥ 阈值时编码耗时可观,双缓冲重叠收益大)。
func (t *Transcoder) initEncoder(w, h int, fullRange bool) error {
	cabac := t.opts.CABAC && w*h >= 1280*720
	if !cabac {
		t.opts.QPInter = t.opts.QP
	}
	enc, err := h264enc.NewEncoder(h264enc.CreateParam{
		Width: w, Height: h, GOP: t.opts.GOP, SliceCount: t.opts.SliceCount, ConstInputFlag: 1, CABAC: cabac, FullRange: fullRange,
	})
	if err != nil {
		return fmt.Errorf("%w: %v", ErrEncodeBad, err)
	}
	t.enc = enc
	t.w, t.h = w, h
	t.fullRange = fullRange
	for i := range t.buffers {
		t.buffers[i] = yuvFrame{
			y: make([]byte, w*h),
			u: make([]byte, w*h/4),
			v: make([]byte, w*h/4),
		}
	}
	t.pipeline = w*h >= pipelineMinPixels && t.opts.Pipeline
	return nil
}

// pipelineMinPixels 启用流水线的最小像素数(约 640x360;更小分辨率
// 编码耗时占比低,goroutine 切换不划算)
const pipelineMinPixels = 640 * 360

// normalize420 把一帧归一为 8bit 4:2:0 的紧凑平面(无 stride 余量,
// 色度为 w/2 x h/2)。luma 按 conformance window 裁剪取值;色度按源
// 采样格式映射:4:2:0 直接取,4:2:2 垂直 2:1 平均,4:4:4 水平+垂直
// 2:1 平均,单色填 128;超过 8bit 的分量右移位深差下变换。
// HEVC 亮度、色度位深可以不同；任一超过 8bit 时两者都存于 16 位平面。
func normalize420(p *hevc.Picture, y, u, v []byte, w, h int) {
	if p.Y16 == nil && p.BitDepth == 8 && p.CropX == 0 {
		// 8bit 且无水平裁剪偏移:luma 整行 copy(消逐像素寻址)
		for j := 0; j < h; j++ {
			copy(y[j*w:j*w+w], p.Y[(p.CropY+j)*p.StrideY+p.CropX:])
		}
	} else {
		for j := 0; j < h; j++ {
			row := j * w
			for i := 0; i < w; i++ {
				y[row+i] = sampleLuma(p, i, j)
			}
		}
	}
	cw, ch := w/2, h/2
	if p.ChromaFormat == 0 { // 单色
		for i := range u {
			u[i], v[i] = 128, 128
		}
		return
	}
	if p.ChromaFormat == 1 && p.Cb16 == nil && p.BitDepthC == 8 && p.CropX == 0 && p.CropY%2 == 0 {
		// 4:2:0 8bit 直拷路径:色度行与目标一一对应,整行 copy
		for j := 0; j < ch; j++ {
			sy := (p.CropY/2 + j) * p.StrideC
			copy(u[j*cw:j*cw+cw], p.Cb[sy:])
			copy(v[j*cw:j*cw+cw], p.Cr[sy:])
		}
		return
	}
	for j := 0; j < ch; j++ {
		row := j * cw
		for i := 0; i < cw; i++ {
			u[row+i] = sampleChroma(p, p.Cb, p.Cb16, i, j)
			v[row+i] = sampleChroma(p, p.Cr, p.Cr16, i, j)
		}
	}
}

// sampleLuma 取输出网格 (i,j) 处的 8bit luma 样本(含裁剪窗口偏移);
// 超过 8bit 时从 16bit 平面右移下变换。
func sampleLuma(p *hevc.Picture, i, j int) uint8 {
	x, y := p.CropX+i, p.CropY+j
	if p.Y16 != nil {
		return uint8(p.Y16[y*p.StrideY+x] >> (p.BitDepth - 8))
	}
	return p.Y[y*p.StrideY+x]
}

// sampleChroma 取输出 4:2:0 网格 (i,j) 处的 8bit 色度样本。目标样本对应
// 源 luma 区域 2x2,按源采样格式换算到源色度网格后盒滤波:
// 4:2:0 源一一样本直取;4:2:2 源(平面 w/2 x h)垂直两样本平均;
// 4:4:4 源(平面 w x h)水平+垂直四样本平均。位深下变换由 chromaAt 处理。
func sampleChroma(p *hevc.Picture, c8 []uint8, c16 []uint16, i, j int) uint8 {
	switch p.ChromaFormat {
	case 2: // 4:2:2:色度裁剪偏移 (CropX/2, CropY)
		a := chromaAt(p, c8, c16, p.CropX/2+i, p.CropY+2*j)
		b := chromaAt(p, c8, c16, p.CropX/2+i, p.CropY+2*j+1)
		return uint8((uint32(a) + uint32(b) + 1) >> 1)
	case 3: // 4:4:4:色度裁剪偏移 (CropX, CropY)
		sum := uint32(0)
		for dy := 0; dy < 2; dy++ {
			for dx := 0; dx < 2; dx++ {
				sum += uint32(chromaAt(p, c8, c16, p.CropX+2*i+dx, p.CropY+2*j+dy))
			}
		}
		return uint8((sum + 2) >> 2)
	default: // 4:2:0:色度裁剪偏移 (CropX/2, CropY/2)
		return chromaAt(p, c8, c16, p.CropX/2+i, p.CropY/2+j)
	}
}

// chromaAt 在源色度平面取一个样本;超过 8bit 时从 16bit 平面右移下变换。
func chromaAt(p *hevc.Picture, c8 []uint8, c16 []uint16, x, y int) uint8 {
	if c16 != nil {
		return uint8(c16[y*p.StrideC+x] >> uint(p.BitDepthC-8))
	}
	return c8[y*p.StrideC+x]
}
