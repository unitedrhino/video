// 文件说明：H.264 Annex-B 截图解码器与 JPEG 输出，支持连续解码和单帧关键帧解码。

package snapshot

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"math"
	"sync"

	avcdecoder "github.com/go-avkit/h264/decoder"
)

var (
	// ErrInvalid 表示输入为空或解码结果尺寸无效。
	ErrInvalid = errors.New("snapshot: invalid input")
	// ErrNoFrame 表示单帧截图未得到可输出的图像。
	ErrNoFrame = errors.New("snapshot: no decoded frame")
	// ErrLimit 表示 JPEG 字节数、硬件帧尺寸或硬件访问单元超出资源上限。
	ErrLimit = errors.New("snapshot: output limit exceeded")
)

// Options 控制截图缩放、JPEG 质量和资源上限；零值使用默认质量且不缩放、不限制字节数。
type Options struct {
	// Quality 是 JPEG 质量，范围 1 到 100；0 使用默认值 80，超出范围按默认值处理。
	Quality int
	// MaxWidth 是输出最大宽度，0 表示不限制；与 MaxHeight 一起保持画面宽高比。
	MaxWidth int
	// MaxHeight 是输出最大高度，0 表示不限制；与 MaxWidth 一起保持画面宽高比。
	MaxHeight int
	// MaxFrameMBs 是单帧 16x16 块数上限，0 表示不额外限制；H.264 直接限制宏块数，H.265 按 MaxFrameMBs*256 像素限制帧尺寸。
	MaxFrameMBs int
	// MaxBytes 是单张 JPEG 字节数上限，0 表示不限制；超限时返回 ErrLimit。
	MaxBytes int
}

// H264Decoder 是持续消费 Annex-B H.264 访问单元的截图解码器。
// 同一实例必须按解码顺序接收同一路流；解码出错后调用方应新建实例或调用 Reset。
type H264Decoder struct {
	mu      sync.Mutex          // 串行保护底层解码器，底层 decoder 不可并发访问。
	decoder *avcdecoder.Decoder // go-avkit 纯 Go H.264 解码器。
	opts    Options             // 归一化后的输出选项。
	filter  func() bool         // 在显示顺序确定后选择需要编码的画面。
}

// NewH264Decoder 创建 H.264 截图解码器，自动归一化默认质量。
func NewH264Decoder(opts Options) *H264Decoder {
	opts = normalizeOptions(opts)
	return &H264Decoder{decoder: avcdecoder.New(avcdecoder.Limits{MaxFrameMBs: opts.MaxFrameMBs}), opts: opts}
}

// SetFrameFilter 设置连续解码的选帧函数。Decode 和 Flush 按显示顺序逐帧调用，
// 返回 false 时保留解码参考链并跳过 JPEG 编码。nil 表示全选，Reset 保留设置。
// 回调在解码锁内执行，不能调用同一解码器的方法。
func (d *H264Decoder) SetFrameFilter(keep func() bool) {
	d.mu.Lock()
	d.filter = keep
	d.mu.Unlock()
}

// Reset 丢弃当前参考帧与重排序缓冲，重新开始一条解码会话。
func (d *H264Decoder) Reset() {
	if d == nil {
		return
	}
	d.mu.Lock()
	d.decoder = avcdecoder.New(avcdecoder.Limits{MaxFrameMBs: d.opts.MaxFrameMBs})
	d.mu.Unlock()
}

// Decode 送入一段 Annex-B 数据并返回当前已就绪的 JPEG（按显示顺序）。
// 输入可包含参数集、完整访问单元或跨单元片段；可能返回空列表，表示图像仍被保留。
func (d *H264Decoder) Decode(annexB []byte) ([][]byte, error) {
	if d == nil || len(annexB) == 0 {
		return nil, ErrInvalid
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	frames, err := d.decoder.Decode(annexB)
	if err != nil {
		return nil, fmt.Errorf("snapshot: h264 decode: %w", err)
	}
	return d.encodeFrames(frames)
}

// Flush 排空解码器重排序缓冲，返回尚未输出的 JPEG。
func (d *H264Decoder) Flush() ([][]byte, error) {
	if d == nil {
		return nil, ErrInvalid
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	frames, err := d.decoder.Flush()
	if err != nil {
		return nil, fmt.Errorf("snapshot: h264 flush: %w", err)
	}
	return d.encodeFrames(frames)
}

// DecodeH264JPEG 一次性解码一个完整 Annex-B 关键帧访问单元，返回第一张 JPEG。
// 适用于单帧截图；连续视频流应复用 H264Decoder 以保留参考帧和参数集。
func DecodeH264JPEG(annexB []byte, opts Options) ([]byte, error) {
	if len(annexB) == 0 {
		return nil, ErrInvalid
	}
	d := NewH264AccessUnitDecoder(opts)
	defer d.Close()
	frame, err := singleH264(d, annexB)
	if err == nil || d.HardwareBackend() == "" || errors.Is(err, ErrLimit) {
		return frame, err
	}
	// 单帧输入可完整重放，硬件拒绝该码流时用原有软件解码器重试。
	return singleH264(NewH264Decoder(opts), annexB)
}

// singleH264 收齐单帧的解码及重排序输出，避免硬件延迟出图时误判为空。
func singleH264(d interface {
	Decode([]byte) ([][]byte, error)
	Flush() ([][]byte, error)
}, annexB []byte) ([]byte, error) {
	images, err := d.Decode(annexB)
	if err != nil {
		return nil, err
	}
	tail, err := d.Flush()
	if err != nil {
		return nil, err
	}
	images = append(images, tail...)
	if len(images) == 0 {
		return nil, ErrNoFrame
	}
	return images[0], nil
}

// normalizeOptions 归一化默认值并消除负数选项。
func normalizeOptions(opts Options) Options {
	if opts.Quality < 1 || opts.Quality > 100 {
		opts.Quality = 80
	}
	if opts.MaxWidth < 0 {
		opts.MaxWidth = 0
	}
	if opts.MaxHeight < 0 {
		opts.MaxHeight = 0
	}
	if opts.MaxFrameMBs < 0 {
		opts.MaxFrameMBs = 0
	}
	if opts.MaxBytes < 0 {
		opts.MaxBytes = 0
	}
	return opts
}

// encodeFrames 将解码器输出的帧逐张转换为 JPEG，任一张失败时返回错误。
func (d *H264Decoder) encodeFrames(frames []*avcdecoder.Frame) ([][]byte, error) {
	if len(frames) == 0 {
		return nil, nil
	}
	out := make([][]byte, 0, len(frames))
	for _, frame := range frames {
		if d.filter != nil && !d.filter() {
			continue
		}
		encoded, err := d.encodeFrame(frame)
		if err != nil {
			return nil, err
		}
		out = append(out, encoded)
	}
	return out, nil
}

// encodeFrame 把单幅 H.264 解码帧按输出选项编码为 JPEG。
func (d *H264Decoder) encodeFrame(frame *avcdecoder.Frame) ([]byte, error) {
	src, err := frameToYCbCr(frame)
	if err != nil {
		return nil, err
	}
	return encodeYCbCr(src, d.opts)
}

// encodeYCbCr 按输出选项缩放并编码一张 YCbCr420 图像为 JPEG。
func encodeYCbCr(src *image.YCbCr, opts Options) ([]byte, error) {
	width, height := fitSize(src.Rect.Dx(), src.Rect.Dy(), opts.MaxWidth, opts.MaxHeight)
	var img image.Image = src
	if width != src.Rect.Dx() || height != src.Rect.Dy() {
		img = downscaleNearestYCbCr(src, width, height)
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: opts.Quality}); err != nil {
		return nil, fmt.Errorf("snapshot: encode jpeg: %w", err)
	}
	if opts.MaxBytes > 0 && buf.Len() > opts.MaxBytes {
		return nil, ErrLimit
	}
	return buf.Bytes(), nil
}

// frameToYCbCr 把底层解码帧包装为 YCbCr 图像；编码在下一轮 Decode/Flush 之前同步完成，
// 因此无需复制像素，减少每帧分配与拷贝。
func frameToYCbCr(frame *avcdecoder.Frame) (*image.YCbCr, error) {
	if frame == nil || frame.Width <= 0 || frame.Height <= 0 {
		return nil, ErrInvalid
	}
	width, height := frame.Width, frame.Height
	cwidth, cheight := (width+1)/2, (height+1)/2
	if frame.StrideY < width || frame.StrideC < cwidth {
		return nil, ErrInvalid
	}
	if len(frame.Y) < (height-1)*frame.StrideY+width ||
		len(frame.Cb) < (cheight-1)*frame.StrideC+cwidth ||
		len(frame.Cr) < (cheight-1)*frame.StrideC+cwidth {
		return nil, ErrInvalid
	}
	return &image.YCbCr{
		Y:              frame.Y,
		Cb:             frame.Cb,
		Cr:             frame.Cr,
		YStride:        frame.StrideY,
		CStride:        frame.StrideC,
		SubsampleRatio: image.YCbCrSubsampleRatio420,
		Rect:           image.Rect(0, 0, width, height),
	}, nil
}

// fitSize 按 MaxWidth/MaxHeight 等比计算输出尺寸；未设置限制或无需缩小时返回原尺寸。
func fitSize(width, height, maxWidth, maxHeight int) (int, int) {
	if width <= 0 || height <= 0 || (maxWidth <= 0 && maxHeight <= 0) {
		return width, height
	}
	scale := 1.0
	if maxWidth > 0 && float64(width)*scale > float64(maxWidth) {
		scale = float64(maxWidth) / float64(width)
	}
	if maxHeight > 0 && float64(height)*scale > float64(maxHeight) {
		scale = float64(maxHeight) / float64(height)
	}
	if scale >= 1 {
		return width, height
	}
	outWidth := int(math.Floor(float64(width) * scale))
	outHeight := int(math.Floor(float64(height) * scale))
	if outWidth < 1 {
		outWidth = 1
	}
	if outHeight < 1 {
		outHeight = 1
	}
	if outWidth > maxWidth && maxWidth > 0 {
		outWidth = maxWidth
	}
	if outHeight > maxHeight && maxHeight > 0 {
		outHeight = maxHeight
	}
	return outWidth, outHeight
}

// downscaleNearestYCbCr 使用最近邻采样生成紧凑 YCbCr420 图像，保持亮度和色度平面一致。
func downscaleNearestYCbCr(src *image.YCbCr, dstWidth, dstHeight int) *image.YCbCr {
	dst := image.NewYCbCr(image.Rect(0, 0, dstWidth, dstHeight), image.YCbCrSubsampleRatio420)
	srcWidth, srcHeight := src.Rect.Dx(), src.Rect.Dy()
	srcCWidth, srcCHeight := (srcWidth+1)/2, (srcHeight+1)/2
	dstCWidth, dstCHeight := (dstWidth+1)/2, (dstHeight+1)/2
	for y := 0; y < dstHeight; y++ {
		sy := y * srcHeight / dstHeight
		for x := 0; x < dstWidth; x++ {
			sx := x * srcWidth / dstWidth
			dst.Y[y*dst.YStride+x] = src.Y[sy*src.YStride+sx]
		}
	}
	for y := 0; y < dstCHeight; y++ {
		sy := y * srcCHeight / dstCHeight
		for x := 0; x < dstCWidth; x++ {
			sx := x * srcCWidth / dstCWidth
			dst.Cb[y*dst.CStride+x] = src.Cb[sy*src.CStride+sx]
			dst.Cr[y*dst.CStride+x] = src.Cr[sy*src.CStride+sx]
		}
	}
	return dst
}
