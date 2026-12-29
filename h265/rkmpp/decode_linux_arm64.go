//go:build linux && arm64

// 文件说明：Linux ARM64 MPP HEVC/H.264 硬件解码实现，复用现有 MPP ABI 并将 NV12 帧复制为 YCbCr420。

package rkmpp

import (
	"errors"
	"fmt"
	"image"
	"time"
	"unsafe"

	"github.com/unitedrhino/video/h265/hevc"
)

// inputBuffer 记录一次已提交 MPP 解码的输入内存及其提交序号。
type inputBuffer struct {
	ptr *byte // malloc 分配并拷贝的 Annex-B 输入缓冲，收到对应解码输出后释放。
	seq int64 // 单调提交序号，用于按输出 PTS 释放之前所有输入。
}

// h265DecodeBackendLinux 保存解码会话、输入内存和状态；所有方法由调用方串行执行。
type h265DecodeBackendLinux struct {
	base    *nativeBackend        // 复用 MPP 符号绑定、解码会话和 buffer group 工具。
	inputs  map[int64]inputBuffer // 内部 PTS 到输入内存的映射。
	seq     int64                 // 已接受的输入提交序号。
	nextPTS int64                 // 下一次提交使用的内部 PTS。
	flushed bool                  // 已发送 EOS 并排空。
	closed  bool                  // 已释放原生会话。
}

// newH265DecodeBackend 加载并打开 MPP HEVC 解码会话；只在还没有编码器时初始化。
func newH265DecodeBackend() (h265DecodeBackend, error) {
	return newDecodeBackend(mppCodingHEVC)
}

// newH264DecodeBackend 创建 H.264 MPP 解码会话。
func newH264DecodeBackend() (h264DecodeBackend, error) {
	return newDecodeBackend(mppCodingAVC)
}

// newDecodeBackend 按编码格式创建共享 NV12 解码后端。
func newDecodeBackend(coding int32) (*h265DecodeBackendLinux, error) {
	base := &nativeBackend{}
	if err := base.openDecoderFor(coding); err != nil {
		if base.dec != 0 && base.decAPI.reset != nil {
			_ = base.decAPI.reset(base.dec)
		}
		if base.dec != 0 {
			_ = base.sym.destroy(base.dec)
		}
		return nil, err
	}
	return &h265DecodeBackendLinux{base: base, inputs: make(map[int64]inputBuffer)}, nil
}

// openDecoderFor 按编码格式初始化 MPP 解码会话，不改变转码器的 HEVC 初始化路径。
func (b *nativeBackend) openDecoderFor(coding int32) error {
	if b.dec != 0 {
		return nil
	}
	if err := b.load(); err != nil {
		return err
	}
	if r := b.sym.check(mppCtxDec, coding); r != mppOK {
		return fmt.Errorf("%w: decoder check coding=%d: %d", ErrUnsupported, coding, r)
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
	if r := b.sym.init(b.dec, mppCtxDec, coding); r != mppOK {
		return fmt.Errorf("mpp_init decoder coding=%d: %d", coding, r)
	}
	return b.setOutputTimeout(b.decAPI, b.dec, 0)
}

// decode 提交一个 HEVC 访问单元并同步收割当前全部显示顺序输出。
func (b *h265DecodeBackendLinux) decode(nals []hevc.NALUnit) ([]*image.YCbCr, error) {
	if len(nals) == 0 {
		return b.decodeData(nil, "HEVC")
	}
	return b.decodeData(hevc.MarshalAnnexB(nals), "HEVC")
}

// decodeAnnexB 提交一个完整 Annex-B H.264 访问单元。
func (b *h265DecodeBackendLinux) decodeAnnexB(data []byte) ([]*image.YCbCr, error) {
	if len(data) > mppMaxAccessUnitBytes {
		return nil, fmt.Errorf("rkmpp: H.264 access unit exceeds %d bytes", mppMaxAccessUnitBytes)
	}
	if len(data) != 0 {
		nals := splitH264NAL(data)
		if len(nals) == 0 || (len(data) < 3 || data[0] != 0 || data[1] != 0 || (data[2] != 1 && (len(data) < 4 || data[2] != 0 || data[3] != 1))) {
			return nil, errors.New("rkmpp: invalid H.264 Annex-B access unit")
		}
		for _, nal := range nals {
			if nal[0]&0x80 != 0 || nal[0]&0x1f == 0 {
				return nil, errors.New("rkmpp: invalid H.264 NAL header")
			}
		}
	}
	return b.decodeData(data, "H.264")
}

// decodeData 提交一个 Annex-B 访问单元并同步收割当前全部显示顺序输出。
func (b *h265DecodeBackendLinux) decodeData(data []byte, codec string) ([]*image.YCbCr, error) {
	if b.closed || b.flushed {
		return nil, ErrClosed
	}
	if b.base.firstErr != nil {
		return nil, b.base.firstErr
	}
	if len(data) == 0 {
		return nil, nil
	}
	if len(data) > mppMaxAccessUnitBytes {
		return nil, fmt.Errorf("rkmpp: %s access unit exceeds %d bytes", codec, mppMaxAccessUnitBytes)
	}
	ptr := b.base.sym.malloc(uintptr(len(data)))
	if ptr == nil {
		return nil, errors.New("rkmpp: libc malloc for decoder input failed")
	}
	copy(unsafe.Slice(ptr, len(data)), data)
	var packet uintptr
	if r := b.base.sym.packetInit(&packet, ptr, uintptr(len(data))); r < mppOK || packet == 0 {
		b.base.sym.free(ptr)
		return nil, fmt.Errorf("rkmpp: mpp_packet_init: %d", r)
	}
	defer func() { _ = b.base.sym.packetDeinit(&packet) }()
	b.nextPTS++
	pts := b.nextPTS
	b.base.sym.packetSetPTS(packet, pts)

	var images []*image.YCbCr
	accepted := false
	for i := 0; i < mppDrainPollLimit; i++ {
		r := b.base.decAPI.decodePut(b.base.dec, packet)
		if r >= mppOK {
			accepted = true
			break
		}
		if r != mppNOK && r != mppErrTimeout && r != mppErrBufferFull {
			b.base.sym.free(ptr)
			return images, b.fail(fmt.Errorf("rkmpp: decode_put_packet: %d", r))
		}
		batch, _, err := b.pollDecode()
		images = append(images, batch...)
		if err != nil {
			b.base.sym.free(ptr)
			return images, b.fail(err)
		}
		time.Sleep(time.Millisecond)
	}
	if !accepted {
		b.base.sym.free(ptr)
		return images, b.fail(errors.New("rkmpp: decoder input queue busy"))
	}
	b.seq++
	b.inputs[pts] = inputBuffer{ptr: ptr, seq: b.seq}
	more, _, err := b.pollDecode()
	images = append(images, more...)
	if err != nil {
		return images, b.fail(err)
	}
	return images, nil
}

// flush 向 MPP 发送 EOS 并排空输出帧，最后释放全部输入内存。
func (b *h265DecodeBackendLinux) flush() ([]*image.YCbCr, error) {
	if b.closed {
		return nil, ErrClosed
	}
	if b.flushed {
		return nil, nil
	}
	if b.base.firstErr != nil {
		return nil, b.base.firstErr
	}
	b.flushed = true
	var packet uintptr
	if r := b.base.sym.packetInit(&packet, nil, 0); r < mppOK || packet == 0 {
		return nil, b.fail(fmt.Errorf("rkmpp: EOS packet init: %d", r))
	}
	if r := b.base.sym.packetSetEOS(packet); r < mppOK {
		_ = b.base.sym.packetDeinit(&packet)
		return nil, b.fail(fmt.Errorf("rkmpp: mpp_packet_set_eos: %d", r))
	}
	defer func() { _ = b.base.sym.packetDeinit(&packet) }()

	var images []*image.YCbCr
	accepted := false
	for i := 0; i < mppDrainPollLimit; i++ {
		r := b.base.decAPI.decodePut(b.base.dec, packet)
		if r >= mppOK {
			accepted = true
			break
		}
		if r != mppNOK && r != mppErrTimeout && r != mppErrBufferFull {
			return images, b.fail(fmt.Errorf("rkmpp: decode_put_packet EOS: %d", r))
		}
		batch, _, err := b.pollDecode()
		images = append(images, batch...)
		if err != nil {
			return images, b.fail(err)
		}
		time.Sleep(time.Millisecond)
	}
	if !accepted {
		return images, b.fail(errors.New("rkmpp: decoder input EOS timed out"))
	}
	if err := b.base.setOutputTimeout(b.base.decAPI, b.base.dec, mppTimeoutMillis); err != nil {
		return images, b.fail(err)
	}
	eos := false
	for i := 0; i < mppDrainPollLimit; i++ {
		batch, done, err := b.pollDecode()
		images = append(images, batch...)
		if err != nil {
			return images, b.fail(err)
		}
		if done {
			eos = true
			break
		}
		time.Sleep(time.Millisecond)
	}
	if !eos {
		return images, b.fail(errors.New("rkmpp: decoder EOS drain timed out"))
	}
	b.releaseAllInputs()
	return images, nil
}

// close 释放 MPP 解码会话和所有输入内存；重复调用幂等。
func (b *h265DecodeBackendLinux) close() error {
	if b.closed {
		return nil
	}
	b.closed = true
	var errs []error
	if b.base.dec != 0 && b.base.decAPI.reset != nil {
		if r := b.base.decAPI.reset(b.base.dec); r != mppOK {
			errs = append(errs, fmt.Errorf("reset decoder: %d", r))
		}
	}
	if b.base.dec != 0 {
		if r := b.base.sym.destroy(b.base.dec); r != mppOK {
			errs = append(errs, fmt.Errorf("mpp_destroy decoder: %d", r))
		}
		b.base.dec = 0
	}
	if b.base.frameGroup != 0 {
		if r := b.base.sym.bufferGroupPut(b.base.frameGroup); r != mppOK {
			errs = append(errs, fmt.Errorf("mpp_buffer_group_put decoder frames: %d", r))
		}
		b.base.frameGroup = 0
	}
	b.releaseAllInputs()
	return errors.Join(errs...)
}

// releaseAllInputs 释放所有仍持有的输入内存并清空映射。
func (b *h265DecodeBackendLinux) releaseAllInputs() {
	for pts, input := range b.inputs {
		b.base.sym.free(input.ptr)
		delete(b.inputs, pts)
	}
}

// releaseThrough 释放提交序号不超过 seq 的所有输入内存。
func (b *h265DecodeBackendLinux) releaseThrough(seq int64) {
	for pts, input := range b.inputs {
		if input.seq <= seq {
			b.base.sym.free(input.ptr)
			delete(b.inputs, pts)
		}
	}
}

// pollDecode 有界收割当前全部解码帧，返回图像与是否收到 EOS 标记。
func (b *h265DecodeBackendLinux) pollDecode() ([]*image.YCbCr, bool, error) {
	var out []*image.YCbCr
	for i := 0; i < mppDrainPollLimit; i++ {
		var frame uintptr
		r := b.base.decAPI.decodeGet(b.base.dec, &frame)
		if r < mppOK {
			if r == mppNOK || r == mppErrTimeout {
				return out, false, nil
			}
			return out, false, fmt.Errorf("rkmpp: decode_get_frame: %d", r)
		}
		if frame == 0 {
			return out, false, nil
		}
		img, eos, err := b.consumeFrame(frame)
		if err != nil {
			return out, eos, err
		}
		if img != nil {
			out = append(out, img)
		}
		if eos {
			return out, true, nil
		}
	}
	return out, false, nil
}

// consumeFrame 处理信息变化、错误和 EOS，将 NV12 解码帧复制为独立 YCbCr420 图像。
func (b *h265DecodeBackendLinux) consumeFrame(frame uintptr) (*image.YCbCr, bool, error) {
	defer func() { _ = b.base.sym.frameDeinit(&frame) }()
	if b.base.sym.frameGetInfoChange(frame) != 0 {
		width, height := int(b.base.sym.frameGetWidth(frame)), int(b.base.sym.frameGetHeight(frame))
		if err := validateSize(width, height); err != nil {
			return nil, false, err
		}
		if b.base.w == 0 {
			b.base.w, b.base.h = width, height
		}
		if b.base.w != width || b.base.h != height {
			return nil, false, fmt.Errorf("rkmpp: decoded size changed to %dx%d (expected %dx%d)", width, height, b.base.w, b.base.h)
		}
		if r := b.base.getBufferGroup(&b.base.frameGroup, mppBufferDRMCachable); r != mppOK {
			return nil, false, fmt.Errorf("rkmpp: mpp_buffer_group_get frames: %d", r)
		}
		if r := b.base.decAPI.control(b.base.dec, mppDecSetExtBufGroup, b.base.frameGroup); r != mppOK {
			return nil, false, fmt.Errorf("rkmpp: MPP_DEC_SET_EXT_BUF_GROUP: %d", r)
		}
		if r := b.base.decAPI.control(b.base.dec, mppDecInfoChangeReady, 0); r != mppOK {
			return nil, false, fmt.Errorf("rkmpp: MPP_DEC_SET_INFO_CHANGE_READY: %d", r)
		}
		return nil, false, nil
	}
	if frameErr := b.base.sym.frameGetError(frame); frameErr != 0 {
		return nil, false, fmt.Errorf("rkmpp: decoder frame error 0x%x", frameErr)
	}
	eos := b.base.sym.frameGetEOS(frame) != 0
	buf := b.base.sym.frameGetBuffer(frame)
	if buf == 0 {
		return nil, eos, nil
	}
	formatCode := b.base.sym.frameGetFormat(frame) & 0x000fffff
	if formatCode != mppPixelNV12 {
		return nil, eos, fmt.Errorf("%w: decoder returned non-NV12 format %#x", ErrUnsupported, formatCode)
	}
	width, height := int(b.base.sym.frameGetWidth(frame)), int(b.base.sym.frameGetHeight(frame))
	horStride, verStride := int(b.base.sym.frameGetHStride(frame)), int(b.base.sym.frameGetVStride(frame))
	if err := validateSize(width, height); err != nil {
		return nil, eos, err
	}
	if horStride < width || horStride&1 != 0 || verStride < height {
		return nil, eos, fmt.Errorf("rkmpp: invalid decoded frame geometry %dx%d stride=%dx%d", width, height, horStride, verStride)
	}
	if b.base.w == 0 {
		b.base.w, b.base.h = width, height
	}
	if b.base.w != width || b.base.h != height {
		return nil, eos, fmt.Errorf("rkmpp: decoded size %dx%d differs from %dx%d", width, height, b.base.w, b.base.h)
	}
	total := horStride * verStride * 3 / 2
	if bufSize := int(b.base.sym.frameGetBufSize(frame)); bufSize > 0 && bufSize < total {
		return nil, eos, errors.New("rkmpp: decoded frame buffer smaller than NV12 layout")
	}
	ptr := b.base.bufferPointer(buf)
	if ptr == nil {
		return nil, eos, errors.New("rkmpp: decoded frame buffer is not CPU accessible")
	}
	raw := unsafe.Slice(ptr, total)
	y := make([]byte, width*height)
	for row := 0; row < height; row++ {
		copy(y[row*width:(row+1)*width], raw[row*horStride:row*horStride+width])
	}
	cwidth, cheight := (width+1)/2, (height+1)/2
	uvBase := horStride * verStride
	if uvBase+(cheight-1)*horStride+cwidth*2 > total {
		return nil, eos, errors.New("rkmpp: decoded chroma plane exceeds buffer")
	}
	cb := make([]byte, cwidth*cheight)
	cr := make([]byte, cwidth*cheight)
	for row := 0; row < cheight; row++ {
		line := raw[uvBase+row*horStride : uvBase+row*horStride+cwidth*2]
		for col := 0; col < cwidth; col++ {
			cb[row*cwidth+col] = line[2*col]
			cr[row*cwidth+col] = line[2*col+1]
		}
	}
	pts := b.base.sym.frameGetPTS(frame)
	if input, ok := b.inputs[pts]; ok {
		b.releaseThrough(input.seq)
	}
	return &image.YCbCr{
		Y:              y,
		Cb:             cb,
		Cr:             cr,
		YStride:        width,
		CStride:        cwidth,
		SubsampleRatio: image.YCbCrSubsampleRatio420,
		Rect:           image.Rect(0, 0, width, height),
	}, eos, nil
}

// fail 记录并返回首次错误，避免后续调用覆盖原始故障。
func (b *h265DecodeBackendLinux) fail(err error) error {
	if b.base.firstErr == nil {
		b.base.firstErr = err
	}
	return b.base.firstErr
}
