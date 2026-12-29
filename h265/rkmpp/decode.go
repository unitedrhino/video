// 文件说明：Rockchip MPP HEVC 与 H.264 单路硬件解码接口，输出按显示顺序的紧凑 8 位 4:2:0 图像。

package rkmpp

import (
	"image"

	"github.com/unitedrhino/video/h265/hevc"
)

// H265Decoder 是单线程使用的 MPP HEVC 解码实例；所有调用须串行。
// Decode 返回显示顺序的独立图像，调用方拥有图像内存，可随时用于 JPEG 等后处理。
type H265Decoder struct{ impl h265DecodeBackend }

// h265DecodeBackend 是平台相关实现与不支持占位共有的解码接口。
type h265DecodeBackend interface {
	decode([]hevc.NALUnit) ([]*image.YCbCr, error)
	flush() ([]*image.YCbCr, error)
	close() error
}

// NewH265Decoder 打开一个 MPP HEVC 解码会话；设备、库或会话不可用时返回错误。
func NewH265Decoder() (*H265Decoder, error) {
	impl, err := newH265DecodeBackend()
	if err != nil {
		return nil, err
	}
	return &H265Decoder{impl: impl}, nil
}

// Decode 提交一个完整 Annex-B HEVC 访问单元并返回当前已解码的图像。
// 参数集、参考帧与重排序状态由实例跨调用保存；输入为空时不产生输出。
func (d *H265Decoder) Decode(nals []hevc.NALUnit) ([]*image.YCbCr, error) {
	if d == nil || d.impl == nil {
		return nil, ErrUnsupported
	}
	return d.impl.decode(nals)
}

// Flush 排空解码器重排序缓冲并返回全部剩余图像；之后实例应关闭或从关键帧重新开始。
func (d *H265Decoder) Flush() ([]*image.YCbCr, error) {
	if d == nil || d.impl == nil {
		return nil, ErrUnsupported
	}
	return d.impl.flush()
}

// Close 释放 MPP 解码会话；重复调用幂等。
func (d *H265Decoder) Close() error {
	if d == nil || d.impl == nil {
		return nil
	}
	return d.impl.close()
}

// H264Decoder 是单线程使用的 MPP H.264 解码实例；所有调用须串行。
type H264Decoder struct{ impl h264DecodeBackend }

// h264DecodeBackend 是平台相关实现与不支持占位共有的解码接口。
type h264DecodeBackend interface {
	decodeAnnexB([]byte) ([]*image.YCbCr, error)
	flush() ([]*image.YCbCr, error)
	close() error
}

// NewH264Decoder 打开一个 MPP H.264 解码会话；设备、库或会话不可用时返回错误。
func NewH264Decoder() (*H264Decoder, error) {
	impl, err := newH264DecodeBackend()
	if err != nil {
		return nil, err
	}
	return &H264Decoder{impl: impl}, nil
}

// Decode 提交一个完整 Annex-B H.264 访问单元并返回当前已解码的图像。
func (d *H264Decoder) Decode(annexB []byte) ([]*image.YCbCr, error) {
	if d == nil || d.impl == nil {
		return nil, ErrUnsupported
	}
	return d.impl.decodeAnnexB(annexB)
}

// Flush 排空解码器重排序缓冲并返回全部剩余图像。
func (d *H264Decoder) Flush() ([]*image.YCbCr, error) {
	if d == nil || d.impl == nil {
		return nil, ErrUnsupported
	}
	return d.impl.flush()
}

// Close 释放 MPP 解码会话；重复调用幂等。
func (d *H264Decoder) Close() error {
	if d == nil || d.impl == nil {
		return nil
	}
	return d.impl.close()
}
