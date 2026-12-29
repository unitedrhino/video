//go:build linux && (amd64 || arm64)

// 文件说明：Linux VA-API HEVC 解码适配及共享硬件解码生命周期实现。

package vaapi

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io"

	"github.com/unitedrhino/video/h265/hevc"
	"github.com/unitedrhino/video/h265/vaapi/internal/hwva"
)

const hwDecodeLoopLimit = 4096 // 防止异常输出队列造成无界同步收割循环。

// linuxDecodeBackend 保存共享的 VA-API 解码会话和生命周期状态。
type linuxDecodeBackend struct {
	ctx      context.Context // 引擎调用上下文，生命周期由 Close 控制。
	dec      hwva.Decoder    // 单路 AVC 或 HEVC 硬件解码器。
	nextPTS  int64           // 每次提交访问单元递增的内部时间戳。
	closed   bool            // Close 之后拒绝继续提交。
	firstErr error           // 首次不可恢复错误，保持原始故障分类。
}

// linuxH265DecodeBackend 为 HEVC 保留独立的访问单元组装逻辑。
type linuxH265DecodeBackend struct{ *linuxDecodeBackend }

// newH265DecodeBackend 创建 VA-API HEVC 解码器。
func newH265DecodeBackend() (h265DecodeBackend, error) {
	ctx := context.Background()
	dec, err := hwva.NewDecoder(ctx, hwva.HEVC)
	if err != nil {
		return nil, wrapOpenError("open HEVC decoder", err)
	}
	return &linuxH265DecodeBackend{linuxDecodeBackend: &linuxDecodeBackend{ctx: ctx, dec: dec}}, nil
}

// decode 校验并提交一个完整 HEVC 访问单元。
func (b *linuxH265DecodeBackend) decode(nals []hevc.NALUnit) ([]*image.YCbCr, error) {
	if b.closed {
		return nil, ErrClosed
	}
	if b.firstErr != nil {
		return nil, b.firstErr
	}
	if len(nals) == 0 {
		return nil, nil
	}
	data := hevc.MarshalAnnexB(nals)
	if len(data) == 0 {
		return nil, errors.New("vaapi: invalid empty HEVC access unit")
	}
	if len(data) > hwMaxAccessUnitBytes {
		return nil, fmt.Errorf("vaapi: HEVC access unit exceeds %d bytes", hwMaxAccessUnitBytes)
	}
	return b.submit(data)
}

// submit 提交已完成格式校验的访问单元，并收割当前显示顺序输出。
func (b *linuxDecodeBackend) submit(data []byte) ([]*image.YCbCr, error) {
	b.nextPTS++
	packet := hwva.Packet{Data: data, PTS: b.nextPTS}
	var images []*image.YCbCr
	for i := 0; ; i++ {
		if i >= hwDecodeLoopLimit {
			return images, b.fail(errors.New("vaapi: decoder send loop limit exceeded"))
		}
		err := b.dec.Send(b.ctx, packet)
		if !errors.Is(err, hwva.ErrAgain) {
			if err != nil {
				return images, b.fail(fmt.Errorf("vaapi: decoder send: %w", err))
			}
			break
		}
		batch, drainErr := b.drain()
		images = append(images, batch...)
		if drainErr != nil {
			return images, b.fail(drainErr)
		}
	}
	batch, err := b.drain()
	images = append(images, batch...)
	if err != nil {
		return images, b.fail(err)
	}
	return images, nil
}

// flush 排空解码器重排序缓冲中已解码的图像。
func (b *linuxDecodeBackend) flush() ([]*image.YCbCr, error) {
	if b.closed {
		return nil, ErrClosed
	}
	if b.firstErr != nil {
		return nil, b.firstErr
	}
	if err := b.dec.Flush(b.ctx); err != nil {
		return nil, b.fail(fmt.Errorf("vaapi: decoder flush: %w", err))
	}
	images, err := b.drain()
	if err != nil {
		return nil, b.fail(err)
	}
	return images, nil
}

// close 关闭解码会话并忽略重复调用。
func (b *linuxDecodeBackend) close() error {
	if b.closed {
		return nil
	}
	b.closed = true
	if b.dec != nil {
		return b.dec.Close()
	}
	return nil
}

// drain 取回当前所有解码帧并转换为独立 YCbCr420 图像，及时释放底层帧。
func (b *linuxDecodeBackend) drain() ([]*image.YCbCr, error) {
	var out []*image.YCbCr
	for i := 0; ; i++ {
		if i >= hwDecodeLoopLimit {
			return out, errors.New("vaapi: decoder receive loop limit exceeded")
		}
		frame, err := b.dec.Receive(b.ctx)
		if errors.Is(err, hwva.ErrAgain) || errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return out, fmt.Errorf("vaapi: decoder receive: %w", err)
		}
		img, convErr := nv12ToYCbCr(frame)
		frame.Release()
		if convErr != nil {
			return out, convErr
		}
		out = append(out, img)
	}
}

// fail 记录并返回首次错误，避免后续调用覆盖原始故障。
func (b *linuxDecodeBackend) fail(err error) error {
	if b.firstErr == nil {
		b.firstErr = err
	}
	return b.firstErr
}

// nv12ToYCbCr 将 VA-API 解码帧的 NV12 平面复制为紧凑 8 位 4:2:0 图像。
func nv12ToYCbCr(frame *hwva.Frame) (*image.YCbCr, error) {
	if err := frame.Validate(); err != nil {
		return nil, fmt.Errorf("vaapi: invalid decoded frame: %w", err)
	}
	if frame.Format != hwva.NV12 {
		return nil, fmt.Errorf("vaapi: decoder returned %s instead of NV12", frame.Format)
	}
	width, height := frame.Width, frame.Height
	if width <= 0 || height <= 0 || width > 16384 || height > 16384 {
		return nil, errors.New("vaapi: invalid decoded frame dimensions")
	}
	yStride, uvStride := frame.Strides[0], frame.Strides[1]
	yPlane, uvPlane := frame.Planes[0], frame.Planes[1]
	if yStride < width || uvStride < (width+1)/2*2 {
		return nil, errors.New("vaapi: invalid decoded frame strides")
	}
	y := make([]byte, width*height)
	for row := 0; row < height; row++ {
		copy(y[row*width:(row+1)*width], yPlane[row*yStride:row*yStride+width])
	}
	cwidth, cheight := (width+1)/2, (height+1)/2
	cb := make([]byte, cwidth*cheight)
	cr := make([]byte, cwidth*cheight)
	for row := 0; row < cheight; row++ {
		line := uvPlane[row*uvStride : row*uvStride+cwidth*2]
		for col := 0; col < cwidth; col++ {
			cb[row*cwidth+col] = line[2*col]
			cr[row*cwidth+col] = line[2*col+1]
		}
	}
	return &image.YCbCr{
		Y: y, Cb: cb, Cr: cr,
		YStride: width, CStride: cwidth,
		SubsampleRatio: image.YCbCrSubsampleRatio420,
		Rect:           image.Rect(0, 0, width, height),
	}, nil
}
