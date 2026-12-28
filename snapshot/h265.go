// 文件说明：H.265 Annex-B 截图解码器，按访问单元流式解析并输出 JPEG。

package snapshot

import (
	"fmt"
	"image"
	"sync"

	"github.com/unitedrhino/video/h265/hevc"
)

// H265Decoder 是持续消费 Annex-B H.265 码流的截图解码器。
// 同一实例必须按解码顺序接收同一路流；输入可跨调用拆分为任意字节块。
// 输出图像按显示顺序返回，解码出错后调用方应新建实例或调用 Reset。
type H265Decoder struct {
	mu      sync.Mutex   // 串行保护底层解码器和缓冲。
	decoder hevc.Decoder // video HEVC 纯 Go 解码器。
	opts    Options      // 归一化后的输出选项。
	pending []byte       // 尚未遇到下一个起始码的末尾 Annex-B 数据。
}

// NewH265Decoder 创建 H.265 截图解码器，并按 Options 设置帧尺寸上限。
func NewH265Decoder(opts Options) *H265Decoder {
	opts = normalizeOptions(opts)
	d := &H265Decoder{opts: opts}
	d.decoder = newHEVCDecoder(opts)
	return d
}

// Reset 丢弃当前参数集、参考帧、重排序缓冲和未完成 NAL，重新开始解码。
func (d *H265Decoder) Reset() {
	if d == nil {
		return
	}
	d.mu.Lock()
	d.decoder = newHEVCDecoder(d.opts)
	d.pending = nil
	d.mu.Unlock()
}

// Decode 送入一段 Annex-B 数据，返回当前已就绪的 JPEG（按显示顺序）。
// 末尾尚未出现下一个起始码的 NAL 会缓存到下一次调用或 Flush。
func (d *H265Decoder) Decode(annexB []byte) ([][]byte, error) {
	if d == nil || len(annexB) == 0 {
		return nil, ErrInvalid
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.pending = append(d.pending, annexB...)
	nals, rest := takeCompleteNALs(d.pending)
	d.pending = rest
	if len(nals) == 0 {
		return nil, nil
	}
	return d.decodeNALs(nals)
}

// Flush 处理末尾尚未完成的 NAL 并排空解码器重排序缓冲，返回全部剩余 JPEG。
func (d *H265Decoder) Flush() ([][]byte, error) {
	if d == nil {
		return nil, ErrInvalid
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	images, err := d.decodeNALs(takeTailNALs(d.pending))
	d.pending = nil
	if err != nil {
		return nil, err
	}
	tail, err := d.encodePictures(d.decoder.Flush())
	if err != nil {
		return nil, err
	}
	images = append(images, tail...)
	if len(images) == 0 {
		return nil, nil
	}
	return images, nil
}

// DecodeH265JPEG 一次性解码一个完整 Annex-B 关键帧访问单元并返回第一张 JPEG。
// 连续视频流应复用 H265Decoder 以保留参数集、参考帧和重排序状态。
func DecodeH265JPEG(annexB []byte, opts Options) ([]byte, error) {
	if len(annexB) == 0 {
		return nil, ErrInvalid
	}
	d := NewH265Decoder(opts)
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

// newHEVCDecoder 按 Options 构造 HEVC 解码器；MaxFrameMBs 按 256 像素换算帧尺寸上限。
func newHEVCDecoder(opts Options) hevc.Decoder {
	var decoder hevc.Decoder
	if opts.MaxFrameMBs > 0 {
		decoder.FrameSizeLimit(opts.MaxFrameMBs * 256)
	}
	return decoder
}

// decodeNALs 逐个 NAL 解码并把返回图像编码为 JPEG；对每幅 Picture 及时 Release。
func (d *H265Decoder) decodeNALs(nals []hevc.NALUnit) ([][]byte, error) {
	var images [][]byte
	for _, nal := range nals {
		pics, err := d.decoder.DecodeNAL(nal)
		encoded, encodeErr := d.encodePictures(pics)
		if encodeErr != nil {
			return nil, encodeErr
		}
		images = append(images, encoded...)
		if err != nil {
			return nil, fmt.Errorf("snapshot: h265 decode: %w", err)
		}
	}
	return images, nil
}

// encodePictures 将解码图片转换为紧凑 YCbCr420 后编码 JPEG，并始终释放解码器缓冲。
func (d *H265Decoder) encodePictures(pics []*hevc.Picture) ([][]byte, error) {
	if len(pics) == 0 {
		return nil, nil
	}
	out := make([][]byte, 0, len(pics))
	for index, pic := range pics {
		img, err := pictureToYCbCr(pic)
		if err != nil {
			for _, rest := range pics[index:] {
				rest.Release()
			}
			return nil, err
		}
		encoded, err := encodeYCbCr(img, d.opts)
		pic.Release()
		if err != nil {
			for _, rest := range pics[index+1:] {
				rest.Release()
			}
			return nil, err
		}
		out = append(out, encoded)
	}
	return out, nil
}

// takeCompleteNALs 从缓冲中切出以起始码开头且已有后续起始码的完整 NAL，保留末尾未完成 NAL。
func takeCompleteNALs(buf []byte) ([]hevc.NALUnit, []byte) {
	var nals []hevc.NALUnit
	for {
		scStart, _, ok := findAnnexBStartCode(buf, 0)
		if !ok {
			// 还没有起始码时保留原始数据，等待后续字节；找到起始码后丢弃前导垃圾。
			return nals, buf
		}
		if scStart > 0 {
			buf = buf[scStart:]
		}
		_, currentPayload, _ := findAnnexBStartCode(buf, 0)
		nextSC, _, found := findAnnexBStartCode(buf, currentPayload)
		if !found {
			return nals, buf
		}
		end := nextSC
		for end > currentPayload && buf[end-1] == 0 {
			end--
		}
		if nal, ok := hevc.ParseNAL(buf[currentPayload:end]); ok {
			nals = append(nals, nal)
		}
		buf = buf[nextSC:]
	}
}

// takeTailNALs 在 Flush 时解析末尾最后一个 NAL（其末尾不再有起始码）。
func takeTailNALs(buf []byte) []hevc.NALUnit {
	scStart, _, ok := findAnnexBStartCode(buf, 0)
	if !ok {
		return nil
	}
	buf = buf[scStart:]
	_, currentPayload, _ := findAnnexBStartCode(buf, 0)
	if currentPayload >= len(buf) {
		return nil
	}
	if nal, ok := hevc.ParseNAL(buf[currentPayload:]); ok {
		return []hevc.NALUnit{nal}
	}
	return nil
}

// findAnnexBStartCode 查找从 start 开始的下一个 3/4 字节 Annex-B 起始码。
func findAnnexBStartCode(data []byte, start int) (scStart, payload int, ok bool) {
	for i := start; i+2 < len(data); i++ {
		if data[i] != 0 || data[i+1] != 0 {
			continue
		}
		if data[i+2] == 1 {
			return i, i + 3, true
		}
		if i+3 < len(data) && data[i+2] == 0 && data[i+3] == 1 {
			return i, i + 4, true
		}
	}
	return 0, 0, false
}

// pictureToYCbCr 把 HEVC 解码图片裁剪为显示区域并转换为紧凑 8 位 YCbCr420。
func pictureToYCbCr(pic *hevc.Picture) (*image.YCbCr, error) {
	if pic == nil || pic.CropW <= 0 || pic.CropH <= 0 {
		return nil, ErrInvalid
	}
	width, height := pic.CropW, pic.CropH
	if pic.CropX < 0 || pic.CropY < 0 || pic.CropX+width > pic.Width || pic.CropY+height > pic.Height {
		return nil, ErrInvalid
	}
	if pic.StrideY < pic.Width || (pic.ChromaFormat != int(hevc.ChromaMono) && pic.StrideC < pic.WidthC) {
		return nil, ErrInvalid
	}
	y := make([]byte, width*height)
	for row := 0; row < height; row++ {
		srcRow := (pic.CropY + row) * pic.StrideY
		dstRow := row * width
		for col := 0; col < width; col++ {
			v, err := sample8(pic.Y, pic.Y16, srcRow+pic.CropX+col, pic.BitDepth)
			if err != nil {
				return nil, err
			}
			y[dstRow+col] = v
		}
	}
	cwidth, cheight := (width+1)/2, (height+1)/2
	cb := make([]byte, cwidth*cheight)
	cr := make([]byte, cwidth*cheight)
	if pic.ChromaFormat == int(hevc.ChromaMono) {
		for i := range cb {
			cb[i], cr[i] = 128, 128
		}
	} else {
		subW, subH, err := chromaSubsampling(pic.ChromaFormat)
		if err != nil {
			return nil, err
		}
		srcCW, srcCH := width/subW, height/subH
		if srcCW <= 0 || srcCH <= 0 {
			return nil, ErrInvalid
		}
		cropXC, cropYC := pic.CropX/subW, pic.CropY/subH
		for row := 0; row < cheight; row++ {
			sy := cropYC + row*srcCH/cheight
			if sy >= pic.HeightC {
				return nil, ErrInvalid
			}
			for col := 0; col < cwidth; col++ {
				sx := cropXC + col*srcCW/cwidth
				if sx >= pic.WidthC {
					return nil, ErrInvalid
				}
				cbIdx := sy*pic.StrideC + sx
				crIdx := sy*pic.StrideC + sx
				cbValue, err := sample8(pic.Cb, pic.Cb16, cbIdx, pic.BitDepthC)
				if err != nil {
					return nil, err
				}
				crValue, err := sample8(pic.Cr, pic.Cr16, crIdx, pic.BitDepthC)
				if err != nil {
					return nil, err
				}
				cb[row*cwidth+col] = cbValue
				cr[row*cwidth+col] = crValue
			}
		}
	}
	return &image.YCbCr{
		Y:              y,
		Cb:             cb,
		Cr:             cr,
		YStride:        width,
		CStride:        cwidth,
		SubsampleRatio: image.YCbCrSubsampleRatio420,
		Rect:           image.Rect(0, 0, width, height),
	}, nil
}

// sample8 从 8 位或 16 位平面读取一个样本并归一化为 8 位。
func sample8(plane8 []byte, plane16 []uint16, idx, bitDepth int) (uint8, error) {
	if idx < 0 {
		return 0, ErrInvalid
	}
	if plane16 != nil {
		if idx >= len(plane16) {
			return 0, ErrInvalid
		}
		if bitDepth > 8 {
			return uint8(plane16[idx] >> (bitDepth - 8)), nil
		}
		return uint8(plane16[idx]), nil
	}
	if idx >= len(plane8) {
		return 0, ErrInvalid
	}
	if bitDepth > 8 {
		return 0, ErrInvalid
	}
	return plane8[idx], nil
}

// chromaSubsampling 返回 chroma_format_idc 对应的 SubWidthC/SubHeightC。
func chromaSubsampling(format int) (int, int, error) {
	switch format {
	case 1:
		return 2, 2, nil
	case 2:
		return 2, 1, nil
	case 3:
		return 1, 1, nil
	default:
		return 0, 0, ErrInvalid
	}
}
