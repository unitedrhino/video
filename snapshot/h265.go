// 文件说明：H.265 Annex-B 截图解码器，按访问单元流式解析并输出 JPEG。

package snapshot

import (
	"errors"
	"fmt"
	"image"
	"sync"

	"github.com/unitedrhino/video/h265/hevc"
	"github.com/unitedrhino/video/h265/rkmpp"
	"github.com/unitedrhino/video/h265/vaapi"
)

// h265HardwareDecoder 是 MPP 与 VA-API 硬件 H.265 解码器共有的解码接口。
type h265HardwareDecoder interface {
	Decode([]hevc.NALUnit) ([]*image.YCbCr, error)
	Flush() ([]*image.YCbCr, error)
	Close() error
}

// H265Decoder 是持续消费 Annex-B H.265 码流的截图解码器。
// 同一实例必须按解码顺序接收同一路流；输入可跨调用拆分为任意字节块。
// 输出图像按显示顺序返回，解码出错后调用方应新建实例或调用 Reset。
type H265Decoder struct {
	mu           sync.Mutex          // 串行保护底层解码器和缓冲。
	decoder      hevc.Decoder        // video HEVC 纯 Go 解码器（未选中硬件时使用）。
	hardware     h265HardwareDecoder // MPP/VA-API 硬件解码器；非 nil 时优先使用。
	hardwareName string              // 当前硬件后端名称："rkmpp"、"vaapi" 或空。
	fallbackErr  error               // 硬件探测/创建失败原因；纯 Go 回退时保留。
	opts         Options             // 归一化后的输出选项。
	pending      []byte              // 尚未遇到下一个起始码的末尾 Annex-B 数据。
	closed       bool                // Close 之后拒绝继续解码。
	softwareOnly bool                // 显式选择的软件模式跨 Reset 保持。
	filter       func() bool         // 软硬件在相同的显示顺序上选择画面。
	au           hevcAccessUnit      // 硬解需要跨 Decode 调用保留尚未完整的访问单元。
}

// NewH265Decoder 创建 H.265 截图解码器，自动尝试 MPP/VA-API 硬件加速并回退纯 Go。
func NewH265Decoder(opts Options) *H265Decoder {
	opts = normalizeOptions(opts)
	d := &H265Decoder{opts: opts}
	d.initHardwareLocked()
	if d.hardware == nil {
		d.decoder = newHEVCDecoder(opts)
	}
	return d
}

// NewH265SoftwareDecoder 创建强制使用纯 Go 解码器的 H.265 截图解码器。
// 硬件解码不支持当前码流时，调用方可在新的随机访问帧处改用本构造函数。
func NewH265SoftwareDecoder(opts Options) *H265Decoder {
	opts = normalizeOptions(opts)
	return &H265Decoder{opts: opts, decoder: newHEVCDecoder(opts), softwareOnly: true}
}

// SetFrameFilter 设置连续解码的选帧函数。Decode 和 Flush 按显示顺序逐帧调用，
// 返回 false 时保留解码参考链并跳过 JPEG 编码。nil 表示全选，Reset 保留设置。
// 回调在解码锁内执行，不能调用同一解码器的方法。
func (d *H265Decoder) SetFrameFilter(keep func() bool) {
	d.mu.Lock()
	d.filter = keep
	d.mu.Unlock()
}

// HardwareBackend 返回当前选中的硬件后端名称；空字符串表示正在使用纯 Go 回退。
func (d *H265Decoder) HardwareBackend() string {
	if d == nil {
		return ""
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.hardwareName
}

// FallbackReason 返回未选中硬件的原因；使用硬件时返回 nil。
func (d *H265Decoder) FallbackReason() error {
	if d == nil {
		return ErrInvalid
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.fallbackErr
}

// initHardwareLocked 依次探测 RK3576 MPP 与 VA-API，选中第一个可用解码会话。
func (d *H265Decoder) initHardwareLocked() {
	var reasons []error
	if _, err := rkmpp.Probe(); err == nil {
		if hw, openErr := rkmpp.NewH265Decoder(); openErr == nil {
			d.hardware, d.hardwareName, d.fallbackErr = hw, "rkmpp", nil
			return
		} else {
			reasons = append(reasons, openErr)
		}
	} else {
		reasons = append(reasons, err)
	}
	if info, err := vaapi.Probe(); err == nil && info.HasHEVCDecode() {
		if hw, openErr := vaapi.NewH265Decoder(); openErr == nil {
			d.hardware, d.hardwareName, d.fallbackErr = hw, "vaapi", nil
			return
		} else {
			reasons = append(reasons, openErr)
		}
	} else if err != nil {
		reasons = append(reasons, err)
	} else {
		reasons = append(reasons, errors.New("snapshot: vaapi HEVC decode unavailable"))
	}
	d.hardware, d.hardwareName, d.fallbackErr = nil, "", errors.Join(reasons...)
}

// Reset 丢弃当前参数集、参考帧、重排序缓冲和未完成 NAL，重新开始解码。
func (d *H265Decoder) Reset() {
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.hardware != nil {
		_ = d.hardware.Close()
		d.hardware = nil
		d.hardwareName = ""
	}
	d.fallbackErr = nil
	d.pending = nil
	d.au = hevcAccessUnit{}
	d.closed = false
	if !d.softwareOnly {
		d.initHardwareLocked()
	}
	if d.hardware == nil {
		d.decoder = newHEVCDecoder(d.opts)
	}
}

// Close 释放当前实例持有的硬件解码会话；重复调用幂等。
func (d *H265Decoder) Close() error {
	if d == nil {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil
	}
	d.closed = true
	d.pending = nil
	d.au = hevcAccessUnit{}
	if d.hardware != nil {
		err := d.hardware.Close()
		d.hardware = nil
		return err
	}
	return nil
}

// Decode 送入一段 Annex-B 数据，返回当前已就绪的 JPEG（按显示顺序）。
// 末尾尚未出现下一个起始码的 NAL 会缓存到下一次调用或 Flush。
func (d *H265Decoder) Decode(annexB []byte) ([][]byte, error) {
	if d == nil || len(annexB) == 0 {
		return nil, ErrInvalid
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil, ErrInvalid
	}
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
	if d.closed {
		return nil, ErrInvalid
	}
	images, err := d.decodeNALs(takeTailNALs(d.pending))
	d.pending = nil
	if err != nil {
		return nil, err
	}
	var tail [][]byte
	if d.hardware != nil {
		last, sendErr := d.sendHardwareAU()
		if sendErr != nil {
			return nil, sendErr
		}
		images = append(images, last...)
		pics, flushErr := d.hardware.Flush()
		if flushErr != nil {
			return nil, fmt.Errorf("snapshot: h265 %s flush: %w", d.hardwareName, flushErr)
		}
		tail, err = d.encodeHardwareImages(pics)
	} else {
		tail, err = d.encodePictures(d.decoder.Flush())
	}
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
	hardware := d.HardwareBackend() != ""
	images, err := d.Decode(annexB)
	if err == nil {
		var tail [][]byte
		tail, err = d.Flush()
		images = append(images, tail...)
	}
	_ = d.Close()
	if err != nil && hardware {
		// 单帧截图可在硬件不支持的 profile/格式上直接回退纯 Go 重试同一访问单元。
		software := NewH265SoftwareDecoder(opts)
		images, err = software.Decode(annexB)
		if err == nil {
			var tail [][]byte
			tail, err = software.Flush()
			images = append(images, tail...)
		}
	}
	if err != nil {
		return nil, err
	}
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
	if d.hardware != nil {
		var images [][]byte
		for _, nal := range nals {
			if d.au.hasVCL && startsHEVCPicture(nal) {
				encoded, err := d.sendHardwareAU()
				if err != nil {
					return nil, err
				}
				images = append(images, encoded...)
			}
			if err := d.au.add(nal); err != nil {
				return nil, err
			}
		}
		return images, nil
	}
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

// hevcAccessUnit 缓存一个硬件解码访问单元，调用边界可能落在同一图像的两个切片之间。
type hevcAccessUnit struct {
	nals   []hevc.NALUnit // 包含前缀参数集、图像切片及后缀信息。
	hasVCL bool           // 已收到本图像的首个切片。
	size   int            // 累计 Annex-B 字节数，防止连续前缀或切片无限堆积。
}

// startsHEVCPicture 判断已有图像后的 NAL 是否属于下一个访问单元。
// 后缀 SEI、EOS、EOB 留在前一幅图像，非首切片不能单独提交。
func startsHEVCPicture(nal hevc.NALUnit) bool {
	switch nal.Type {
	case hevc.NALVPS, hevc.NALSPS, hevc.NALPPS, hevc.NALAUD, hevc.NALPrefixSEI:
		return true
	}
	return nal.Type.IsVCL() && len(nal.RBSP) > 0 && nal.RBSP[0]&0x80 != 0
}

// add 按码流顺序保留 NAL，拒绝缺失首切片的图像及超过硬件队列预算的输入。
func (a *hevcAccessUnit) add(nal hevc.NALUnit) error {
	// 两种后端共用较小的 MPP 单包上限，另行限制极多小 NAL 的元数据。
	const maxBytes, maxNALs = 32 << 20, 4096
	a.size += 6 + len(nal.RBSP) + len(nal.EPB)
	if a.size > maxBytes || len(a.nals) >= maxNALs {
		return ErrLimit
	}
	if nal.Type.IsVCL() {
		if len(nal.RBSP) == 0 || (!a.hasVCL && !startsHEVCPicture(nal)) {
			return ErrInvalid
		}
		a.hasVCL = true
	}
	a.nals = append(a.nals, nal)
	return nil
}

// sendHardwareAU 在下一幅图像到来或流结束时提交完整图像，单独的参数集不产生帧。
func (d *H265Decoder) sendHardwareAU() ([][]byte, error) {
	au := d.au
	d.au = hevcAccessUnit{}
	if !au.hasVCL {
		return nil, nil
	}
	pics, err := d.hardware.Decode(au.nals)
	if err != nil {
		return nil, fmt.Errorf("snapshot: h265 %s decode: %w", d.hardwareName, err)
	}
	return d.encodeHardwareImages(pics)
}

// encodeHardwareImages 校验硬件输出尺寸并按 Options 编码为 JPEG。
func (d *H265Decoder) encodeHardwareImages(images []*image.YCbCr) ([][]byte, error) {
	if len(images) == 0 {
		return nil, nil
	}
	out := make([][]byte, 0, len(images))
	for _, img := range images {
		if img == nil || img.Rect.Dx() <= 0 || img.Rect.Dy() <= 0 {
			return nil, ErrInvalid
		}
		if d.opts.MaxFrameMBs > 0 && img.Rect.Dx()*img.Rect.Dy() > d.opts.MaxFrameMBs*256 {
			return nil, ErrLimit
		}
		if d.filter != nil && !d.filter() {
			continue
		}
		encoded, err := encodeYCbCr(img, d.opts)
		if err != nil {
			return nil, err
		}
		out = append(out, encoded)
	}
	return out, nil
}

// encodePictures 将解码图片转换为紧凑 YCbCr420 后编码 JPEG，并始终释放解码器缓冲。
func (d *H265Decoder) encodePictures(pics []*hevc.Picture) ([][]byte, error) {
	if len(pics) == 0 {
		return nil, nil
	}
	out := make([][]byte, 0, len(pics))
	for index, pic := range pics {
		if d.filter != nil && !d.filter() {
			pic.Release()
			continue
		}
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

// HEVC Picture.ChromaFormat 存储 chroma_format_idc 数值；与 hevc.ChromaFormat 枚举不同。
const (
	hevcChromaMono = 0 // 单色，无 Cb/Cr 平面。
	hevcChroma420  = 1 // 4:2:0。
	hevcChroma422  = 2 // 4:2:2。
	hevcChroma444  = 3 // 4:4:4。
)

// pictureToYCbCr 把 HEVC 解码图片裁剪为显示区域并转换为紧凑 8 位 YCbCr420。
func pictureToYCbCr(pic *hevc.Picture) (*image.YCbCr, error) {
	if pic == nil || pic.CropW <= 0 || pic.CropH <= 0 {
		return nil, ErrInvalid
	}
	width, height := pic.CropW, pic.CropH
	if pic.CropX < 0 || pic.CropY < 0 || pic.CropX+width > pic.Width || pic.CropY+height > pic.Height {
		return nil, ErrInvalid
	}
	if pic.StrideY < pic.Width || (pic.ChromaFormat != hevcChromaMono && pic.StrideC < pic.WidthC) {
		return nil, ErrInvalid
	}
	// 常见 8 位 4:2:0：直接引用 Picture 平面，JPEG 编码同步完成后才 Release，无需复制。
	if pic.ChromaFormat == hevcChroma420 && pic.BitDepth <= 8 && pic.BitDepthC <= 8 &&
		pic.Y16 == nil && pic.Cb16 == nil && pic.Cr16 == nil && pic.CropX%2 == 0 && pic.CropY%2 == 0 {
		cwidth, cheight := (width+1)/2, (height+1)/2
		if pic.StrideC >= cwidth {
			yOff := pic.CropY*pic.StrideY + pic.CropX
			cOff := (pic.CropY/2)*pic.StrideC + pic.CropX/2
			if yOff >= 0 && cOff >= 0 &&
				yOff+(height-1)*pic.StrideY+width <= len(pic.Y) &&
				cOff+(cheight-1)*pic.StrideC+cwidth <= len(pic.Cb) &&
				cOff+(cheight-1)*pic.StrideC+cwidth <= len(pic.Cr) {
				return &image.YCbCr{
					Y:              pic.Y[yOff:],
					Cb:             pic.Cb[cOff:],
					Cr:             pic.Cr[cOff:],
					YStride:        pic.StrideY,
					CStride:        pic.StrideC,
					SubsampleRatio: image.YCbCrSubsampleRatio420,
					Rect:           image.Rect(0, 0, width, height),
				}, nil
			}
		}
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
	if pic.ChromaFormat == hevcChromaMono {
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
