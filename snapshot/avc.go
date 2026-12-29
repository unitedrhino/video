// 文件说明：完整 AVC 访问单元的硬件截图入口。任意字节分块仍由 H264Decoder 处理。
package snapshot

import (
	"errors"
	"fmt"
	"image"
	"sync"

	"github.com/go-avkit/h264"
	"github.com/unitedrhino/video/h265/rkmpp"
	"github.com/unitedrhino/video/h265/vaapi"
)

// avcHardware 接收一次一个完整访问单元，按显示顺序输出 8 位 4:2:0 平面。
type avcHardware interface {
	Decode([]byte) ([]*image.YCbCr, error)
	Flush() ([]*image.YCbCr, error)
	Close() error
}

// H264AccessUnitDecoder 供 MP4、RTP 等已知帧边界的调用方使用。单路串行送帧，
// 结束时 Flush 后 Close。运行中硬解失败需由调用方从同步帧用 NewH264Decoder 重放。
type H264AccessUnitDecoder struct {
	mu     sync.Mutex   // 保护会话和选帧器，防止关闭与原生调用并发。
	hw     avcHardware  // 成功打开的硬件会话，关闭后清空。
	sw     *H264Decoder // 仅在没有硬解后端时使用原软件解码器。
	name   string       // 创建时选中的后端名。
	reason error        // 硬件初始化失败原因。
	opts   Options      // 输出尺寸与资源预算。
	filter func() bool  // 硬解输出的显示顺序筛选器。
	hasSPS bool         // 首个画面须携带通过预算检查的序列参数集。
}

// NewH264AccessUnitDecoder 依次尝试 RK3576 MPP、VA-API 和软件，调用方须 Close。
func NewH264AccessUnitDecoder(opts Options) *H264AccessUnitDecoder {
	d := &H264AccessUnitDecoder{opts: normalizeOptions(opts)}
	mpp, mppErr := rkmpp.NewH264Decoder()
	if mppErr == nil {
		d.hw, d.name = mpp, "rkmpp"
		return d
	}
	va, vaErr := vaapi.NewH264Decoder()
	if vaErr == nil {
		d.hw, d.name = va, "vaapi"
		return d
	}
	d.reason = errors.Join(mppErr, vaErr)
	d.sw = NewH264Decoder(opts)
	return d
}

// HardwareBackend 返回创建时选中的后端，空字符串表示纯 Go。
func (d *H264AccessUnitDecoder) HardwareBackend() string { return d.name }

// FallbackReason 返回创建时回退纯 Go 的原因，使用硬件时为 nil。
func (d *H264AccessUnitDecoder) FallbackReason() error { return d.reason }

// SetFrameFilter 设置显示顺序选帧器，nil 表示全部输出，回调不能重入同一解码器。
func (d *H264AccessUnitDecoder) SetFrameFilter(keep func() bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.filter = keep
	if d.sw != nil {
		d.sw.SetFrameFilter(keep)
	}
}

// Decode 接收一个完整 Annex-B 访问单元，允许多切片和延迟输出。
func (d *H264AccessUnitDecoder) Decode(au []byte) ([][]byte, error) {
	if d == nil || len(au) == 0 {
		return nil, ErrInvalid
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.sw != nil {
		return d.sw.Decode(au)
	}
	if d.hw == nil {
		return nil, ErrInvalid
	}
	// 先校验每次出现的 SPS，防止分辨率切换绕过宏块限制或硬件静默截断位深。
	if len(au) > 32<<20 {
		return nil, ErrLimit
	}
	// 按起始码遍历，避免大量小 NAL 引发与输入不成比例的切片分配。
	_, start, ok := findAnnexBStartCode(au, 0)
	if !ok {
		return nil, ErrInvalid
	}
	for count := 0; ok; count++ {
		if count >= 4096 {
			return nil, ErrLimit
		}
		end, next, more := findAnnexBStartCode(au, start)
		if !more {
			end = len(au)
		}
		nal := au[start:end]
		start, ok = next, more
		if len(nal) == 0 || nal[0]&0x80 != 0 {
			return nil, ErrInvalid
		}
		if h264.UnitType(nal[0]&31) != h264.UnitSPS {
			continue
		}
		sps, err := h264.ParseSPS(h264.Unit{Type: h264.UnitSPS, Payload: nal[1:]})
		if err != nil {
			return nil, err
		}
		if !sps.FrameMBSOnly || sps.ChromaFormat != 1 || sps.BitDepthLuma != 8 || sps.BitDepthChroma != 8 || sps.Width == 0 || sps.Height == 0 {
			return nil, ErrInvalid
		}
		if d.opts.MaxFrameMBs > 0 && uint64(sps.MBWidth)*uint64(sps.MBHeight) > uint64(d.opts.MaxFrameMBs) {
			return nil, ErrLimit
		}
		d.hasSPS = true
	}
	if !d.hasSPS {
		return nil, ErrInvalid
	}
	return d.encode(d.hw.Decode(au))
}

// Flush 排空最后的 B 帧和延迟画面，只在流结束时调用。
func (d *H264AccessUnitDecoder) Flush() ([][]byte, error) {
	if d == nil {
		return nil, ErrInvalid
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.sw != nil {
		return d.sw.Flush()
	}
	if d.hw == nil {
		return nil, ErrInvalid
	}
	return d.encode(d.hw.Flush())
}

// encode 对硬件回传的画面再检查一次实际大小，只编码选中的帧。
func (d *H264AccessUnitDecoder) encode(images []*image.YCbCr, err error) ([][]byte, error) {
	if err != nil {
		return nil, fmt.Errorf("snapshot: h264 %s: %w", d.name, err)
	}
	var out [][]byte
	for _, img := range images {
		if img == nil || img.Rect.Empty() {
			return nil, ErrInvalid
		}
		if d.opts.MaxFrameMBs > 0 && ((img.Rect.Dx()+15)/16)*((img.Rect.Dy()+15)/16) > d.opts.MaxFrameMBs {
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

// Close 释放硬件会话，重复关闭安全。
func (d *H264AccessUnitDecoder) Close() error {
	if d == nil {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.sw = nil
	if d.hw == nil {
		return nil
	}
	hw := d.hw
	d.hw = nil
	return hw.Close()
}
