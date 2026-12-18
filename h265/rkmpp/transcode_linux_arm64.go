//go:build linux && arm64

// 文件说明：MPP 硬件转码状态机。输入仅复制进 MPP buffer，解码 NV12 帧经引用传递至编码器。
// 数据面采用 Rockchip 官方简单接口；队列满时先收割输出并以 1ms 有界退避重试，不设置输入 timeout。
// 生命周期顺序：创建会话→解码/编码配置→有界收割→EOS 排空→销毁会话→归还 buffer group。
package rkmpp

import (
	"errors"
	"fmt"
	"math"
	"runtime"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/unitedrhino/video/h265/hevc"
	"github.com/unitedrhino/video/h265/transcode"
)

const (
	mppNOK                int32 = -1
	mppErrTimeout         int32 = -8
	mppErrBufferFull      int32 = -1012
	mppSetOutputTimeout   int32 = 0x200007
	mppDecSetExtBufGroup  int32 = 0x310002
	mppDecInfoChangeReady int32 = 0x310003
	mppEncGetConfig       int32 = 0x320002
	mppEncSetConfig       int32 = 0x320001
	mppEncSetIDR          int32 = 0x320009
	mppEncSetHeaderMode   int32 = 0x328001
	mppEncHeaderEachIDR   int32 = 1
	mppPixelNV12          int32 = 0
	mppBufferDRMCachable  int32 = 3 | 0x00020000
	mppBufferInternal     int32 = 0
	mppTimeoutMillis      int64 = 10
	mppInFlightLimit            = 16
	mppDrainPollLimit           = 128
	mppMaxAccessUnitBytes       = 32 << 20
	mppMaxInputPoolBytes        = 256 << 20
)

// errMPPInputBusy 表示 MPP 输入队列暂时无位，调用方应收割输出后重试同一输入。
var errMPPInputBusy = errors.New("rkmpp: input queue busy")

// frameIdentity 把 MPP PTS 与调用方标签绑定；仅 Go 持有 Meta，MPP 只接触整数序号。
type frameIdentity struct {
	tag  uint64
	meta any
}

// pendingPacket 保留尚未被 MPP 输入队列接收的 AU 字节和 PTS，等待后续调用重试。
type pendingPacket struct {
	pts     int64
	inputID int64
	data    []byte
}

// nativeBackend 持有两个 MPP 会话、buffer groups 与有界 PTS 身份映射。
type nativeBackend struct {
	opts           Options
	lib            uintptr
	sym            mppSymbols
	dec            uintptr
	enc            uintptr
	decAPI, encAPI mppDataAPI
	frameGroup     uintptr
	encCfg         uintptr
	ids            map[int64]frameIdentity
	inputBuffers   map[int64]*byte // 按输入序号持有原生缓冲，解码完成或丢弃会话后归还。
	inputSizes     map[int64]uintptr
	inputSeqByPTS  map[int64]int64
	nextInputID    int64
	inputBytes     uintptr
	encFrames      map[int64]uintptr
	decFrames      map[int64]uintptr
	partial        map[int64][]byte
	pendingPackets []pendingPacket
	encPending     []int64
	eosFrameRef    uintptr
	nextPTS        int64
	nextEncodePTS  int64
	encodeIDs      map[int64]int64
	w, h           int
	frames         int
	flushed        bool
	closed         bool
	firstErr       error
}

// newBackend 建立惰性 MPP 实例；库句柄由实例保留且进程内不卸载。
// newBackend 创建经选项归一化的 ARM64 MPP 后端，并预留有界身份映射。
func newBackend(opts Options) backend {
	opts = opts.normalized()
	b := &nativeBackend{opts: opts, w: opts.Width, h: opts.Height, nextEncodePTS: 1, ids: make(map[int64]frameIdentity), inputBuffers: make(map[int64]*byte), inputSizes: make(map[int64]uintptr), inputSeqByPTS: make(map[int64]int64), encodeIDs: make(map[int64]int64), encFrames: make(map[int64]uintptr), decFrames: make(map[int64]uintptr), partial: make(map[int64][]byte)}
	if (opts.Width == 0) != (opts.Height == 0) {
		b.firstErr = errors.New("rkmpp: Width and Height must be set together")
	} else if opts.Width != 0 {
		b.firstErr = validateSize(opts.Width, opts.Height)
	}
	return b
}

// prepare 按调用方指定尺寸创建解码器及编码器，禁止输入开始后重设尺寸。
func (b *nativeBackend) prepare(w, h int) error {
	if b.closed || b.flushed {
		return ErrClosed
	}
	if b.firstErr != nil {
		return b.firstErr
	}
	if b.nextPTS != 0 {
		return errors.New("rkmpp: PrepareEncoder must precede FeedAU")
	}
	if b.opts.Width != 0 && (w != b.opts.Width || h != b.opts.Height) {
		return fmt.Errorf("rkmpp: requested size %dx%d differs from configured %dx%d", w, h, b.opts.Width, b.opts.Height)
	}
	if err := validateSize(w, h); err != nil {
		return err
	}
	if b.w != 0 && (b.w != w || b.h != h) {
		return fmt.Errorf("rkmpp: encoder dimensions already fixed at %dx%d", b.w, b.h)
	}
	b.w, b.h = w, h
	if err := b.load(); err != nil {
		return b.fail(err)
	}
	if err := b.openEncoder(); err != nil {
		return b.fail(err)
	}
	if err := b.openDecoder(); err != nil {
		return b.fail(err)
	}
	return nil
}

// feed 将一个 Annex-B AU 复制进 MPP 自有缓冲，并以内部 PTS 记录调用方身份。
func (b *nativeBackend) feed(nals []hevc.NALUnit, tag uint64) ([]transcode.TaggedAU, error) {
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
	out, err := b.poll()
	if err != nil {
		return out, b.fail(err)
	}
	out, err = b.submitPendingPackets(out)
	if err != nil {
		return out, b.fail(err)
	}
	hasVCL := false
	for i := range nals {
		if nals[i].Type.IsVCL() {
			hasVCL = true
			break
		}
	}
	if hasVCL && len(b.ids) >= mppInFlightLimit {
		return out, fmt.Errorf("rkmpp: in-flight identity window full (%d)", mppInFlightLimit)
	}
	if len(b.pendingPackets) >= mppInFlightLimit {
		return out, fmt.Errorf("rkmpp: pending input window full (%d)", mppInFlightLimit)
	}
	data := hevc.MarshalAnnexB(nals)
	if len(data) == 0 {
		return out, errors.New("rkmpp: invalid empty HEVC access unit")
	}
	if len(data) > mppMaxAccessUnitBytes {
		return out, fmt.Errorf("rkmpp: HEVC access unit exceeds %d bytes", mppMaxAccessUnitBytes)
	}
	if b.inputBytes > mppMaxInputPoolBytes-uintptr(len(data)) {
		return out, errors.New("rkmpp: MPP input memory reached its limit")
	}
	pts := int64(tag)
	var meta any
	for i := range nals {
		if nals[i].Type.IsVCL() {
			meta = nals[i].Opaque
			break
		}
	}
	if hasVCL {
		if _, exists := b.ids[pts]; exists {
			return out, fmt.Errorf("%w: duplicate input PTS=%d", ErrIdentity, pts)
		}
		b.ids[pts] = frameIdentity{tag: tag, meta: meta}
	}
	b.nextInputID++
	b.inputSeqByPTS[pts] = b.nextInputID
	b.pendingPackets = append(b.pendingPackets, pendingPacket{pts: pts, inputID: b.nextInputID, data: data})
	out, err = b.submitPendingPackets(out)
	if err != nil {
		return out, b.fail(err)
	}
	more, err := b.poll()
	out = append(out, more...)
	if err != nil {
		return out, b.fail(err)
	}
	return out, nil
}

// reap 按有界 output timeout 收割解码帧和编码包，并重试 pending 输入。
func (b *nativeBackend) reap() ([]transcode.TaggedAU, error) {
	if b.closed {
		return nil, ErrClosed
	}
	if b.firstErr != nil {
		return nil, b.firstErr
	}
	if b.dec == 0 {
		return nil, nil
	}
	out, err := b.poll()
	if err != nil {
		return out, b.fail(err)
	}
	out, err = b.submitPendingPackets(out)
	if err != nil {
		return out, b.fail(err)
	}
	more, err := b.poll()
	out = append(out, more...)
	if err != nil {
		return out, b.fail(err)
	}
	return out, nil
}

// flush 向两端发送 EOS，并以 1ms 有界退避和 128 次上限排出尾包。
func (b *nativeBackend) flush() []transcode.TaggedAU {
	if b.closed || b.flushed {
		return nil
	}
	b.flushed = true
	if b.firstErr != nil {
		return nil
	}
	if b.dec == 0 {
		return nil
	}
	var out []transcode.TaggedAU
	for i := 0; len(b.pendingPackets) > 0 && i < mppDrainPollLimit; i++ {
		var err error
		out, err = b.poll()
		if err != nil {
			b.fail(err)
			return out
		}
		out, err = b.submitPendingPackets(out)
		if err != nil {
			b.fail(err)
			return out
		}
		if len(b.pendingPackets) > 0 {
			time.Sleep(time.Millisecond)
		}
	}
	if len(b.pendingPackets) != 0 {
		b.fail(errors.New("rkmpp: pending decoder input could not be queued before EOS"))
		return out
	}
	batch, err := b.sendDecoderEOS()
	out = append(out, batch...)
	if err != nil {
		b.fail(err)
		return out
	}
	if err = b.setOutputTimeout(b.decAPI, b.dec, mppTimeoutMillis); err != nil {
		b.fail(err)
		return out
	}
	for i := 0; i < mppDrainPollLimit; i++ {
		batch, decEOS, err := b.pollDecoder()
		out = append(out, batch...)
		if err != nil {
			b.fail(err)
			return out
		}
		if b.enc != 0 {
			more, pollErr := b.submitPendingEncoderFrames(out)
			out = more
			if pollErr != nil {
				b.fail(pollErr)
				return out
			}
		}
		if decEOS {
			break
		}
		if i == mppDrainPollLimit-1 {
			b.fail(errors.New("rkmpp: decoder EOS drain timed out"))
			return out
		}
		time.Sleep(time.Millisecond)
	}
	if b.enc != 0 {
		for i := 0; len(b.encPending) > 0 && i < mppDrainPollLimit; i++ {
			more, pollErr := b.poll()
			out = append(out, more...)
			if pollErr != nil {
				b.fail(pollErr)
				return out
			}
			if len(b.encPending) > 0 {
				time.Sleep(time.Millisecond)
			}
		}
		if len(b.encPending) != 0 {
			b.fail(errors.New("rkmpp: pending encoder frames could not be queued before EOS"))
			return out
		}
		batch, err := b.sendEncoderEOS()
		out = append(out, batch...)
		if err != nil {
			b.fail(err)
			return out
		}
		if err = b.setOutputTimeout(b.encAPI, b.enc, mppTimeoutMillis); err != nil {
			b.fail(err)
			return out
		}
		for i := 0; i < mppDrainPollLimit; i++ {
			batch, eos, err := b.pollPackets()
			out = append(out, batch...)
			if err != nil {
				b.fail(err)
				return out
			}
			if eos {
				break
			}
			if i == mppDrainPollLimit-1 {
				b.fail(errors.New("rkmpp: encoder EOS drain timed out"))
				return out
			}
			time.Sleep(time.Millisecond)
		}
	}
	b.releaseInputBuffers(math.MaxInt64)
	if len(b.ids) != 0 {
		b.fail(fmt.Errorf("%w: %d identities remain after EOS", ErrIdentity, len(b.ids)))
	}
	return out
}

// discard 丢弃未完成的身份映射，重置并释放会话与 buffer group，重复调用安全。
func (b *nativeBackend) discard() error {
	if b.closed {
		return nil
	}
	b.closed = true
	b.ids = nil
	b.inputSeqByPTS = nil
	b.encodeIDs = nil
	b.partial = nil
	b.pendingPackets = nil
	b.encPending = nil
	var errs []error
	if b.dec != 0 && b.decAPI.reset != nil {
		if r := b.decAPI.reset(b.dec); r != mppOK {
			errs = append(errs, fmt.Errorf("reset decoder: %d", r))
		}
	}
	if b.enc != 0 && b.encAPI.reset != nil {
		if r := b.encAPI.reset(b.enc); r != mppOK {
			errs = append(errs, fmt.Errorf("reset encoder: %d", r))
		}
	}
	if b.eosFrameRef != 0 {
		if r := b.sym.frameDeinit(&b.eosFrameRef); r < mppOK {
			errs = append(errs, fmt.Errorf("mpp_frame_deinit EOS: %d", r))
		}
		b.eosFrameRef = 0
	}
	for pts, frame := range b.encFrames {
		if r := b.sym.frameDeinit(&frame); r != mppOK {
			errs = append(errs, fmt.Errorf("mpp_frame_deinit PTS=%d: %d", pts, r))
		}
		delete(b.encFrames, pts)
	}
	for pts, frame := range b.decFrames {
		if r := b.sym.frameDeinit(&frame); r != mppOK {
			errs = append(errs, fmt.Errorf("mpp_frame_deinit decoder PTS=%d: %d", pts, r))
		}
		delete(b.decFrames, pts)
	}
	if b.encCfg != 0 {
		if r := b.sym.encCfgDeinit(b.encCfg); r != mppOK {
			errs = append(errs, fmt.Errorf("mpp_enc_cfg_deinit: %d", r))
		}
		b.encCfg = 0
	}
	if b.dec != 0 {
		if r := b.sym.destroy(b.dec); r != mppOK {
			errs = append(errs, fmt.Errorf("mpp_destroy decoder: %d", r))
		}
		b.dec = 0
	}
	if b.enc != 0 {
		if r := b.sym.destroy(b.enc); r != mppOK {
			errs = append(errs, fmt.Errorf("mpp_destroy encoder: %d", r))
		}
		b.enc = 0
	}
	if b.frameGroup != 0 {
		if r := b.sym.bufferGroupPut(b.frameGroup); r != mppOK {
			errs = append(errs, fmt.Errorf("mpp_buffer_group_put frames: %d", r))
		}
		b.frameGroup = 0
	}
	b.releaseInputBuffers(math.MaxInt64)
	return errors.Join(errs...)
}

// err 返回后端首次记录的解码、编码或 ABI 错误。
func (b *nativeBackend) err() error { return b.firstErr }

// completion 返回异步完成通知；MPP 调用由调用线程同步串行执行。
func (b *nativeBackend) completion() <-chan struct{} { return nil }

// fail 保存并返回首次失败，避免后续错误覆盖原始故障。
func (b *nativeBackend) fail(err error) error {
	if b.firstErr == nil {
		b.firstErr = err
	}
	return b.firstErr
}

// openDecoder 加载 MPP 并创建 HEVC 解码上下文及 CPU 可读的输入缓冲组。
func (b *nativeBackend) openDecoder() error {
	if b.dec != 0 {
		return nil
	}
	if err := b.load(); err != nil {
		return err
	}
	if r := b.sym.check(mppCtxDec, mppCodingHEVC); r != mppOK {
		return fmt.Errorf("%w: HEVC decoder check=%d", ErrUnsupported, r)
	}
	var table *mppAPI
	if r := b.sym.create(&b.dec, &table); r != mppOK || b.dec == 0 {
		return fmt.Errorf("mpp_create decoder: %d", r)
	}
	api, err := apiFromTable(table)
	if err != nil {
		return err
	}
	b.decAPI = api
	if r := b.sym.init(b.dec, mppCtxDec, mppCodingHEVC); r != mppOK {
		return fmt.Errorf("mpp_init HEVC decoder: %d", r)
	}
	if err = b.setOutputTimeout(b.decAPI, b.dec, 0); err != nil {
		return err
	}
	return nil
}

// openEncoder 配置 H.264 Main、FIXQP、30fps、GOP、NV12 及每 IDR 参数集。
func (b *nativeBackend) openEncoder() error {
	if b.enc != 0 {
		return nil
	}
	if err := validateSize(b.w, b.h); err != nil {
		return err
	}
	if r := b.sym.check(mppCtxEnc, mppCodingAVC); r != mppOK {
		return fmt.Errorf("%w: H.264 encoder check=%d", ErrUnsupported, r)
	}
	var table *mppAPI
	if r := b.sym.create(&b.enc, &table); r != mppOK || b.enc == 0 {
		return fmt.Errorf("mpp_create encoder: %d", r)
	}
	api, err := apiFromTable(table)
	if err != nil {
		return err
	}
	b.encAPI = api
	if err = b.setOutputTimeout(b.encAPI, b.enc, 0); err != nil {
		return err
	}
	if r := b.sym.init(b.enc, mppCtxEnc, mppCodingAVC); r != mppOK {
		return fmt.Errorf("mpp_init H.264 encoder: %d", r)
	}
	if r := b.sym.encCfgInit(&b.encCfg); r != mppOK || b.encCfg == 0 {
		return fmt.Errorf("mpp_enc_cfg_init: %d", r)
	}
	if r := b.encAPI.control(b.enc, mppEncGetConfig, b.encCfg); r != mppOK {
		return fmt.Errorf("MPP_ENC_GET_CFG: %d", r)
	}
	for _, item := range []struct {
		name  string
		value int32
	}{
		{"prep:width", int32(b.w)}, {"prep:height", int32(b.h)}, {"prep:hor_stride", int32(align64(b.w))},
		{"prep:ver_stride", int32(align64(b.h))}, {"prep:format", mppPixelNV12},
		{"rc:fps_in_num", 30}, {"rc:fps_in_denom", 1},
		{"rc:fps_out_num", 30}, {"rc:fps_out_denom", 1},
		{"rc:gop", int32(b.opts.GOP)}, {"rc:mode", 2},
		{"rc:qp_init", int32(b.opts.QP)}, {"rc:qp_min", int32(b.opts.QP)}, {"rc:qp_max", int32(b.opts.QP)},
		{"h264:profile", 77},
	} {
		if err = b.setCfg(item.name, item.value); err != nil {
			return err
		}
	}
	if r := b.encAPI.control(b.enc, mppEncSetConfig, b.encCfg); r != mppOK {
		return fmt.Errorf("MPP_ENC_SET_CFG: %d", r)
	}
	mode := int32(mppEncHeaderEachIDR)
	if r := b.encAPI.control(b.enc, mppEncSetHeaderMode, uintptr(unsafe.Pointer(&mode))); r != mppOK {
		return fmt.Errorf("%w: H.264 per-IDR header mode rejected (%d)", ErrUnsupported, r)
	}
	return nil
}

// load 仅打开系统安装的 MPP SONAME 并缓存真实导出函数，不在进程中卸载库。
func (b *nativeBackend) load() error {
	if b.lib != 0 {
		return nil
	}
	if _, err := readSOC(); err != nil {
		return err
	}
	path, err := findLibrary()
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnsupported, err)
	}
	h, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return fmt.Errorf("%w: dlopen MPP failed", ErrUnsupported)
	}
	s, err := bindMPP(h)
	if err != nil {
		return err
	}
	b.lib, b.sym = h, s
	return nil
}

// setCfg 通过 MPP 编码配置对象设置一个有符号 32 位键值。
func (b *nativeBackend) setCfg(key string, value int32) error {
	name, keep := nativeString(key)
	defer keep()
	if r := b.sym.encCfgSetS32(b.encCfg, name, value); r != mppOK {
		return fmt.Errorf("MPP encoder config %s rejected: %d", key, r)
	}
	return nil
}

// setOutputTimeout 设置有界输出等待；解码器不使用输入 timeout，避免官方简单接口原生阻塞。
func (b *nativeBackend) setOutputTimeout(api mppDataAPI, ctx uintptr, output int64) error {
	if r := api.control(ctx, mppSetOutputTimeout, uintptr(unsafe.Pointer(&output))); r != mppOK {
		return fmt.Errorf("set output timeout: %d", r)
	}
	return nil
}

// align64 将 MPP 编码预配置的 stride 向上对齐到 64 字节。
func align64(v int) int { return (v + 63) &^ 63 }

// getBufferGroup 按指定 MPP 内存类型申请内部缓冲组。
func (b *nativeBackend) getBufferGroup(group *uintptr, bufferType int32) int32 {
	tag, keepTag := nativeString("rkmpp")
	defer keepTag()
	caller, keepCaller := nativeString("rkmpp")
	defer keepCaller()
	return b.sym.bufferGroupGet(group, bufferType, mppBufferInternal, tag, caller)
}

// getBuffer 从指定组获取满足字节数的 MPP 自有缓冲。
func (b *nativeBackend) getBuffer(group uintptr, buf *uintptr, size uintptr) int32 {
	tag, keepTag := nativeString("rkmpp")
	defer keepTag()
	caller, keepCaller := nativeString("rkmpp")
	defer keepCaller()
	return b.sym.bufferGet(group, buf, size, tag, caller)
}

// putBuffer 归还一个 MPP buffer 引用。
func (b *nativeBackend) putBuffer(buf uintptr) int32 {
	caller, keepCaller := nativeString("rkmpp")
	defer keepCaller()
	return b.sym.bufferPut(buf, caller)
}

// bufferPointer 返回可由 CPU 访问的 MPP buffer 映射地址。
func (b *nativeBackend) bufferPointer(buf uintptr) *byte {
	caller, keepCaller := nativeString("rkmpp")
	defer keepCaller()
	return b.sym.bufferPtr(buf, caller)
}

// incBufferRef 为编码器帧保留一份解码帧 buffer 引用。
func (b *nativeBackend) incBufferRef(buf uintptr) int32 {
	caller, keepCaller := nativeString("rkmpp")
	defer keepCaller()
	return b.sym.bufferIncRef(buf, caller)
}

// submitPacket 复制 AU 至 libc 原生内存并提交，内存保留到对应解码输出后释放。
func (b *nativeBackend) submitPacket(inputID, pts int64, data []byte) error {
	ptr := b.sym.malloc(uintptr(len(data)))
	if ptr == nil {
		return errors.New("libc malloc for MPP input failed")
	}
	copy(unsafe.Slice(ptr, len(data)), data)
	var packet uintptr
	if r := b.sym.packetInit(&packet, ptr, uintptr(len(data))); r < mppOK || packet == 0 {
		b.sym.free(ptr)
		return fmt.Errorf("mpp_packet_init: %d", r)
	}
	b.sym.packetSetPTS(packet, pts)
	r := b.decAPI.decodePut(b.dec, packet)
	deinit := b.sym.packetDeinit(&packet)
	runtime.KeepAlive(data)
	if r < mppOK {
		b.sym.free(ptr)
		if r == mppNOK || r == mppErrTimeout || r == mppErrBufferFull {
			return fmt.Errorf("%w: decode_put_packet=%d (deinit=%d)", errMPPInputBusy, r, deinit)
		}
		return fmt.Errorf("decode_put_packet: %d (deinit=%d)", r, deinit)
	}
	b.inputBuffers[inputID] = ptr
	b.inputSizes[inputID] = uintptr(len(data))
	b.inputBytes += uintptr(len(data))
	if deinit < mppOK {
		return fmt.Errorf("mpp_packet_deinit input: %d", deinit)
	}
	return nil
}

// releaseInputBuffers 释放序号不超过 maxID 的原生输入。正常出图按 PTS 查到输入序号，
// EOS 和 Discard 则直接传入最大序号，避免清理时依赖已经失效的 PTS 映射。
func (b *nativeBackend) releaseInputBuffers(maxID int64) {
	for id, ptr := range b.inputBuffers {
		if id > maxID {
			continue
		}
		b.sym.free(ptr)
		b.inputBytes -= b.inputSizes[id]
		delete(b.inputSizes, id)
		delete(b.inputBuffers, id)
	}
	for pts, id := range b.inputSeqByPTS {
		if id <= maxID {
			delete(b.inputSeqByPTS, pts)
		}
	}
}

// submitPendingPackets 按输入顺序提交 pending AU；队列持续满时保留剩余输入返回。
func (b *nativeBackend) submitPendingPackets(out []transcode.TaggedAU) ([]transcode.TaggedAU, error) {
	for len(b.pendingPackets) > 0 {
		p := b.pendingPackets[0]
		err := b.submitPacket(p.inputID, p.pts, p.data)
		if errors.Is(err, errMPPInputBusy) {
			more, pollErr := b.poll()
			out = append(out, more...)
			if pollErr != nil {
				return out, pollErr
			}
			time.Sleep(time.Millisecond)
			err = b.submitPacket(p.inputID, p.pts, p.data)
			if errors.Is(err, errMPPInputBusy) {
				return out, nil
			}
		}
		if err != nil {
			return out, err
		}
		b.pendingPackets[0] = pendingPacket{}
		b.pendingPackets = b.pendingPackets[1:]
	}
	return out, nil
}

// poll 有界处理 decoder frame、info_change 事件和 encoder packet。
func (b *nativeBackend) poll() ([]transcode.TaggedAU, error) {
	var out []transcode.TaggedAU
	batch, _, err := b.pollDecoder()
	out = append(out, batch...)
	if err != nil {
		return out, err
	}
	more, err := b.submitPendingEncoderFrames(out)
	if err != nil {
		return more, err
	}
	return more, nil
}

// pollDecoder 用官方 decode_get_frame 收割 frame；NOK/超时表示当前暂无输出。
func (b *nativeBackend) pollDecoder() ([]transcode.TaggedAU, bool, error) {
	var out []transcode.TaggedAU
	for i := 0; i < mppDrainPollLimit; i++ {
		var frame uintptr
		r := b.decAPI.decodeGet(b.dec, &frame)
		if r < mppOK {
			if r == mppNOK || r == mppErrTimeout {
				return out, false, nil
			}
			return out, false, fmt.Errorf("decode_get_frame: %d", r)
		}
		if frame == 0 {
			return out, false, nil
		}
		batch, eos, err := b.consumeFrame(frame)
		out = append(out, batch...)
		if err != nil {
			return out, eos, err
		}
		if eos {
			return out, true, nil
		}
	}
	return out, false, nil
}

// submitEncoderFrame 通过官方 encode_put_frame 提交已持有的 encoder frame。
func (b *nativeBackend) submitEncoderFrame(pts int64) error {
	frame, ok := b.encFrames[pts]
	if !ok {
		return fmt.Errorf("%w: pending encoder frame PTS=%d", ErrIdentity, pts)
	}
	r := b.encAPI.encodePut(b.enc, frame)
	if r < mppOK {
		if r == mppNOK || r == mppErrTimeout || r == mppErrBufferFull {
			return fmt.Errorf("%w: encode_put_frame=%d", errMPPInputBusy, r)
		}
		return fmt.Errorf("encode_put_frame: %d", r)
	}
	if r := b.sym.frameDeinit(&frame); r < mppOK {
		return fmt.Errorf("mpp_frame_deinit submitted PTS=%d: %d", pts, r)
	}
	delete(b.encFrames, pts)
	if decoderFrame, ok := b.decFrames[pts]; ok {
		if r := b.sym.frameDeinit(&decoderFrame); r < mppOK {
			return fmt.Errorf("mpp_frame_deinit decoder PTS=%d: %d", pts, r)
		}
		delete(b.decFrames, pts)
	}
	return nil
}

// submitPendingEncoderFrames 重试有界的 encoder frame 队列并收割已完成 packet。
func (b *nativeBackend) submitPendingEncoderFrames(out []transcode.TaggedAU) ([]transcode.TaggedAU, error) {
	for len(b.encPending) > 0 {
		pts := b.encPending[0]
		err := b.submitEncoderFrame(pts)
		if errors.Is(err, errMPPInputBusy) {
			more, _, pollErr := b.pollPackets()
			out = append(out, more...)
			if pollErr != nil {
				return out, pollErr
			}
			time.Sleep(time.Millisecond)
			err = b.submitEncoderFrame(pts)
			if errors.Is(err, errMPPInputBusy) {
				break
			}
		}
		if err != nil {
			return out, err
		}
		b.encPending[0] = 0
		b.encPending = b.encPending[1:]
	}
	if b.enc != 0 {
		more, _, err := b.pollPackets()
		out = append(out, more...)
		if err != nil {
			return out, err
		}
	}
	return out, nil
}

// consumeFrame 处理 info_change/EOS/格式错误，并将 NV12 encoder frame 放入有界重试队列。
func (b *nativeBackend) consumeFrame(frame uintptr) ([]transcode.TaggedAU, bool, error) {
	keepFrame := false
	defer func() {
		if !keepFrame {
			_ = b.sym.frameDeinit(&frame)
		}
	}()
	b.releaseInputBuffers(b.inputSeqByPTS[b.sym.frameGetPTS(frame)])
	if b.sym.frameGetInfoChange(frame) != 0 {
		w, h := int(b.sym.frameGetWidth(frame)), int(b.sym.frameGetHeight(frame))
		if err := validateSize(w, h); err != nil {
			return nil, false, err
		}
		if b.w == 0 {
			b.w, b.h = w, h
		}
		if b.w != w || b.h != h {
			return nil, false, fmt.Errorf("rkmpp: decoded size changed to %dx%d (expected %dx%d)", w, h, b.w, b.h)
		}
		if r := b.getBufferGroup(&b.frameGroup, mppBufferDRMCachable); r != mppOK {
			return nil, false, fmt.Errorf("mpp_buffer_group_get frames: %d", r)
		}
		if r := b.decAPI.control(b.dec, mppDecSetExtBufGroup, b.frameGroup); r != mppOK {
			return nil, false, fmt.Errorf("MPP_DEC_SET_EXT_BUF_GROUP: %d", r)
		}
		if r := b.decAPI.control(b.dec, mppDecInfoChangeReady, 0); r != mppOK {
			return nil, false, fmt.Errorf("MPP_DEC_SET_INFO_CHANGE_READY: %d", r)
		}
		return nil, false, nil
	}
	if e := b.sym.frameGetError(frame); e != 0 {
		return nil, false, fmt.Errorf("rkmpp: decoder frame error 0x%x", e)
	}
	eos := b.sym.frameGetEOS(frame) != 0
	buf := b.sym.frameGetBuffer(frame)
	if buf == 0 {
		return nil, eos, nil
	}
	fmtCode := b.sym.frameGetFormat(frame) & 0x000fffff
	if fmtCode != mppPixelNV12 {
		return nil, eos, fmt.Errorf("%w: decoder returned non-NV12 format %#x", ErrUnsupported, fmtCode)
	}
	w, h := int(b.sym.frameGetWidth(frame)), int(b.sym.frameGetHeight(frame))
	hs, vs := int(b.sym.frameGetHStride(frame)), int(b.sym.frameGetVStride(frame))
	if w != b.w || h != b.h || hs < w || vs < h || hs&1 != 0 {
		return nil, eos, fmt.Errorf("rkmpp: invalid decoded frame geometry %dx%d stride=%dx%d", w, h, hs, vs)
	}
	pts := b.sym.frameGetPTS(frame)
	if _, ok := b.ids[pts]; !ok {
		return nil, eos, fmt.Errorf("%w: decoder frame PTS=%d", ErrIdentity, pts)
	}
	if _, ok := b.encFrames[pts]; ok {
		return nil, eos, fmt.Errorf("%w: duplicate decoder frame PTS=%d", ErrIdentity, pts)
	}
	if b.enc == 0 {
		if err := b.openEncoder(); err != nil {
			return nil, eos, err
		}
	}
	if b.frames == 0 {
		if err := b.setCfg("prep:hor_stride", int32(hs)); err != nil {
			return nil, eos, err
		}
		if err := b.setCfg("prep:ver_stride", int32(vs)); err != nil {
			return nil, eos, err
		}
		if r := b.encAPI.control(b.enc, mppEncSetConfig, b.encCfg); r != mppOK {
			return nil, eos, fmt.Errorf("MPP_ENC_SET_CFG with decoded stride: %d", r)
		}
	}
	var encFrame uintptr
	if r := b.sym.frameInit(&encFrame); r != mppOK || encFrame == 0 {
		return nil, eos, fmt.Errorf("mpp_frame_init encoder: %d", r)
	}
	defer func() {
		if encFrame != 0 {
			_ = b.sym.frameDeinit(&encFrame)
		}
	}()
	b.sym.frameSetWidth(encFrame, uint32(w))
	b.sym.frameSetHeight(encFrame, uint32(h))
	b.sym.frameSetHStride(encFrame, uint32(hs))
	b.sym.frameSetVStride(encFrame, uint32(vs))
	b.sym.frameSetFormat(encFrame, mppPixelNV12)
	encodePTS := b.nextEncodePTS
	b.nextEncodePTS++
	b.encodeIDs[encodePTS] = pts
	b.sym.frameSetPTS(encFrame, encodePTS)
	b.sym.frameSetBuffer(encFrame, buf)
	b.encFrames[pts] = encFrame
	b.decFrames[pts] = frame
	keepFrame = true
	encFrame = 0
	b.frames++
	if err := b.submitEncoderFrame(pts); err != nil {
		if errors.Is(err, errMPPInputBusy) {
			b.encPending = append(b.encPending, pts)
			return nil, eos, nil
		}
		return nil, eos, err
	}
	out, _, err := b.pollPackets()
	return out, eos, err
}

// pollPackets 用官方 encode_get_packet 复制编码包；普通模式一包即完整 AU，低延迟分包模式等待 EOI。
func (b *nativeBackend) pollPackets() ([]transcode.TaggedAU, bool, error) {
	var out []transcode.TaggedAU
	for i := 0; i < mppDrainPollLimit; i++ {
		var packet uintptr
		r := b.encAPI.encodeGet(b.enc, &packet)
		if r < mppOK {
			if r == mppNOK || r == mppErrTimeout {
				return out, false, nil
			}
			return out, false, fmt.Errorf("encode_get_packet: %d", r)
		}
		if packet == 0 {
			return out, false, nil
		}
		if b.sym.packetGetEOS(packet) != 0 {
			if r := b.sym.packetDeinit(&packet); r < mppOK {
				return out, true, fmt.Errorf("mpp_packet_deinit EOS: %d", r)
			}
			return out, true, nil
		}
		encodePTS := b.sym.packetGetPTS(packet)
		decoderPTS, ok := b.encodeIDs[encodePTS]
		if !ok {
			_ = b.sym.packetDeinit(&packet)
			return out, false, fmt.Errorf("%w: encoder packet PTS=%d", ErrIdentity, encodePTS)
		}
		id, ok := b.ids[decoderPTS]
		if !ok {
			_ = b.sym.packetDeinit(&packet)
			return out, false, fmt.Errorf("%w: encoder identity PTS=%d", ErrIdentity, decoderPTS)
		}
		ptr, size := b.sym.packetPos(packet), int(b.sym.packetLength(packet))
		if ptr != nil && size > 0 {
			b.partial[encodePTS] = append(b.partial[encodePTS], unsafe.Slice(ptr, size)...)
		}
		eoi := b.sym.packetIsEOI(packet) != 0 || b.sym.packetIsPartition(packet) == 0
		if r := b.sym.packetDeinit(&packet); r < mppOK {
			return out, false, fmt.Errorf("mpp_packet_deinit output: %d", r)
		}
		if eoi {
			data := b.partial[encodePTS]
			delete(b.partial, encodePTS)
			delete(b.encodeIDs, encodePTS)
			delete(b.ids, decoderPTS)
			if err := verifyH264IDR(data); err != nil {
				return out, false, err
			}
			out = append(out, transcode.TaggedAU{Data: append([]byte(nil), data...), Tag: id.tag, Meta: id.meta})
		}
	}
	return out, false, nil
}

// sendDecoderEOS 用官方 decode_put_packet 提交 EOS；队列满时先收割再重试。
func (b *nativeBackend) sendDecoderEOS() ([]transcode.TaggedAU, error) {
	var packet uintptr
	if r := b.sym.packetInit(&packet, nil, 0); r < mppOK || packet == 0 {
		return nil, fmt.Errorf("MPP EOS packet init unavailable: %d", r)
	}
	if r := b.sym.packetSetEOS(packet); r < mppOK {
		_ = b.sym.packetDeinit(&packet)
		return nil, fmt.Errorf("mpp_packet_set_eos: %d", r)
	}
	defer func() { _ = b.sym.packetDeinit(&packet) }()
	var out []transcode.TaggedAU
	for i := 0; i < mppDrainPollLimit; i++ {
		r := b.decAPI.decodePut(b.dec, packet)
		if r >= mppOK {
			return out, nil
		}
		if r != mppNOK && r != mppErrTimeout && r != mppErrBufferFull {
			return out, fmt.Errorf("decode_put_packet EOS: %d", r)
		}
		batch, _, err := b.pollDecoder()
		out = append(out, batch...)
		if err != nil {
			return out, err
		}
		if b.enc != 0 {
			more, err := b.submitPendingEncoderFrames(out)
			out = more
			if err != nil {
				return out, err
			}
		}
		time.Sleep(time.Millisecond)
	}
	return out, errors.New("rkmpp: decoder input EOS timed out")
}

// sendEncoderEOS 用官方 encode_put_frame 提交 EOS；队列满时先收割再重试。
func (b *nativeBackend) sendEncoderEOS() ([]transcode.TaggedAU, error) {
	if b.eosFrameRef == 0 {
		var frame uintptr
		if r := b.sym.frameInit(&frame); r < mppOK || frame == 0 {
			return nil, fmt.Errorf("mpp_frame_init EOS: %d", r)
		}
		b.sym.frameSetEOS(frame, 1)
		b.eosFrameRef = frame
	}
	var out []transcode.TaggedAU
	for i := 0; i < mppDrainPollLimit; i++ {
		r := b.encAPI.encodePut(b.enc, b.eosFrameRef)
		if r >= mppOK {
			return out, nil
		}
		if r != mppNOK && r != mppErrTimeout && r != mppErrBufferFull {
			return out, fmt.Errorf("encode_put_frame EOS: %d", r)
		}
		batch, _, err := b.pollPackets()
		out = append(out, batch...)
		if err != nil {
			return out, err
		}
		time.Sleep(time.Millisecond)
	}
	return out, errors.New("rkmpp: encoder input EOS timed out")
}
