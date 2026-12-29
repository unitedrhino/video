// 文件说明：VA-API H.264 单路硬件解码接口，接收完整 Annex-B 访问单元并输出 YCbCr420 图像。

package vaapi

import "image"

// H264Decoder 是单线程使用的 VA-API H.264 解码实例；所有调用须串行。
type H264Decoder struct{ impl h264DecodeBackend }

// h264DecodeBackend 是平台相关实现与不支持占位共有的解码接口。
type h264DecodeBackend interface {
	decode([]byte) ([]*image.YCbCr, error)
	flush() ([]*image.YCbCr, error)
	close() error
}

// NewH264Decoder 打开一个 VA-API H.264 解码会话；设备、驱动或库不可用时返回错误。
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
	return d.impl.decode(annexB)
}

// Flush 排空解码器重排序缓冲并返回全部剩余图像。
func (d *H264Decoder) Flush() ([]*image.YCbCr, error) {
	if d == nil || d.impl == nil {
		return nil, ErrUnsupported
	}
	return d.impl.flush()
}

// Close 释放 VA-API 解码会话；重复调用幂等。
func (d *H264Decoder) Close() error {
	if d == nil || d.impl == nil {
		return nil
	}
	return d.impl.close()
}
