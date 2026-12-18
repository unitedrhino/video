//go:build linux && !android

// 本文件裁剪自 github.com/shibukawa/hwmediacodec v0.6.0（Apache-2.0，详见 h265/vaapi/NOTICE.md），
// import 路径已重写为本模块 internal/hwva 下；相对路径 hwmediacodec.go。
// hwva 包把 shibukawa/hwmediacodec v0.6.0 的 VA-API 能力裁剪为
// unitedrhino/video 的内部引擎：仅保留 Linux VA-API（libva）一个后端，
// 以 purego 运行时加载 libva.so，无 cgo，CGO_ENABLED=0 可编译。
// 支持 H.264/HEVC/AV1 的 VA-API 硬件解码（VLD，输出 NV12）与编码
// （EncSlice，Annex-B 输出），无设备或无 libva 时返回 ErrUnsupported。
//
// 本包与上游的差异：删除 nvidia/vpl/mediafoundation/videotoolbox/webcodecs
// 等其他后端及其注册逻辑，忽略 HWMEDIACODEC_BACKENDS 等环境变量，
// Probe/NewDecoder/NewEncoder 永远只走 VA-API。包名由 hwmediacodec 改为
// hwva，import 路径重写到本模块 internal 下。
//
// On Linux the VA-API backend opens the first usable DRM render node;
// set HWMEDIACODEC_VAAPI_DEVICE to a /dev/dri/renderD* path to choose a
// GPU. 其他上游环境变量（后端选择类）不再生效。
//
// # Decoding
//
//	dec, err := hwmediacodec.NewDecoder(ctx, hwmediacodec.H264)
//	...
//	r := annexb.NewReader(file, hwmediacodec.H264)
//	for {
//		au, err := r.Next()
//		if err == io.EOF { break }
//		if err := dec.Send(ctx, hwmediacodec.Packet{Data: au}); err != nil { ... }
//		for {
//			f, err := dec.Receive(ctx)
//			if errors.Is(err, hwmediacodec.ErrAgain) { break }
//			... use f ...
//			f.Release()
//		}
//	}
//	dec.Flush(ctx)
//	// Receive until io.EOF, then Close.
//
// # Encoding
//
//	enc, err := hwmediacodec.NewEncoder(ctx, hwmediacodec.H264, 1920, 1080,
//		hwmediacodec.WithFrameRate(30), hwmediacodec.WithBitrate(4_000_000))
//	...
//	for i, f := range frames { // *hwmediacodec.Frame in NV12
//		f.PTS = int64(i) * int64(hwmediacodec.DefaultTimeScale) / 30
//		if err := enc.Send(ctx, f); err != nil { ... }
//		for {
//			p, err := enc.Receive(ctx)
//			if errors.Is(err, hwmediacodec.ErrAgain) { break }
//			out.Write(p.Data) // Annex-B access unit
//		}
//	}
//	enc.Flush(ctx)
//	// Receive until io.EOF, then Close.
package hwva

import (
	"context"
	"errors"
	"fmt"
	"image"
	"math"

	"github.com/unitedrhino/video/h265/vaapi/internal/hwva/codec"
	"github.com/unitedrhino/video/h265/vaapi/internal/hwva/pixconv"
	"github.com/unitedrhino/video/h265/vaapi/internal/hwva/reorder"
	"github.com/unitedrhino/video/h265/vaapi/internal/hwva/vaapi"
)

// Re-exported core types. See the documentation on each in package codec.
type (
	Codec            = codec.Codec
	Direction        = codec.Direction
	PixelFormat      = codec.PixelFormat
	RateControl      = codec.RateControl
	Profile          = codec.Profile
	Capability       = codec.Capability
	Packet           = codec.Packet
	Frame            = codec.Frame
	Decoder          = codec.Decoder
	Encoder          = codec.Encoder
	DecoderOption    = codec.DecoderOption
	EncoderOption    = codec.EncoderOption
	Option           = codec.Option
	UnsupportedError = codec.UnsupportedError
	BackendError     = codec.BackendError
)

const (
	H264 = codec.H264
	HEVC = codec.HEVC
	AV1  = codec.AV1

	Decode = codec.Decode
	Encode = codec.Encode

	NV12   = codec.NV12
	RGBA   = codec.RGBA
	BGRA   = codec.BGRA
	Native = codec.Native

	VBR = codec.VBR
	CBR = codec.CBR

	ProfileDefault  = codec.ProfileDefault
	ProfileBaseline = codec.ProfileBaseline
	ProfileMain     = codec.ProfileMain
	ProfileHigh     = codec.ProfileHigh
)

var (
	ErrUnsupported = codec.ErrUnsupported
	ErrAgain       = codec.ErrAgain
	ErrClosed      = codec.ErrClosed
	ErrInvalidData = codec.ErrInvalidData
)

// RGBAFrame wraps img as an encoder input frame without copying: the frame
// shares the image's pixels, which must stay untouched until Encoder.Send
// has returned. Open the encoder with WithInputFormat(RGBA). The opposite
// direction is Frame.RGBAImage.
func RGBAFrame(img *image.RGBA, pts int64) *Frame { return codec.RGBAFrame(img, pts) }

// DefaultTimeScale is the PTS unit used when WithTimeScale is not given.
const DefaultTimeScale int32 = 90000

// backends 返回本引擎可用的后端列表。hwva 只保留 VA-API 一个后端，
// 不读取 HWMEDIACODEC_BACKENDS 等环境变量，顺序恒定。
func backends() []codec.Backend {
	return []codec.Backend{vaapi.Backend{}}
}

// Probe reports every codec/direction pair the registered backends can serve
// on this machine. It returns an empty (non-nil)
// slice, not an error, when nothing is present.
func Probe(ctx context.Context) ([]Capability, error) {
	out := []Capability{}
	for _, b := range backends() {
		caps, err := b.Probe(ctx)
		if err != nil {
			return out, fmt.Errorf("hwmediacodec: probe %s: %w", b.Name(), err)
		}
		out = append(out, caps...)
	}
	return out, nil
}

// NewDecoder opens a hardware decoder for c on the first backend that
// supports it. The error matches ErrUnsupported (and is an *UnsupportedError)
// when no backend can serve the request.
//
// Frames come back in display order: pictures are reordered by their
// picture order count, derived from the slice headers in Go, and held back
// no longer than the stream's reorder bound (num_reorder_frames in the SPS
// or, for H.264 streams without that VUI field, the DPB size of the level).
// WithDecodeOrder turns the reordering off.
func NewDecoder(ctx context.Context, c Codec, opts ...DecoderOption) (Decoder, error) {
	cfg := codec.DecoderConfig{Codec: c, OutputFormat: NV12, TimeScale: DefaultTimeScale, DisplayOrder: true}
	for _, o := range opts {
		o.ApplyDecoder(&cfg)
	}
	if !codec.IsVideo(c) {
		return nil, &UnsupportedError{Codec: c, Direction: Decode, Reason: "not a video codec (audio is github.com/shibukawa/hwmediacodec/audiocodec's)"}
	}
	if cfg.TimeScale <= 0 {
		return nil, fmt.Errorf("hwmediacodec: time scale must be positive, got %d", cfg.TimeScale)
	}
	return newDecoder(ctx, backends(), cfg)
}

// newDecoder opens the decoder on the first candidate that supports cfg. A
// backend that rejects packed RGB output is asked again for NV12 and, when
// it accepts, gets the conversion in Go behind it.
func newDecoder(ctx context.Context, candidates []codec.Backend, cfg codec.DecoderConfig) (Decoder, error) {
	rgb := cfg.OutputFormat == RGBA || cfg.OutputFormat == BGRA
	var unsupported error
	for _, b := range candidates {
		d, err := b.NewDecoder(ctx, cfg)
		convert := false
		if rgb && errors.Is(err, ErrUnsupported) {
			nv12 := cfg
			nv12.OutputFormat = NV12
			d, err = b.NewDecoder(ctx, nv12)
			convert = err == nil
		}
		if err == nil {
			if cfg.DisplayOrder {
				if o, ok := d.(codec.DisplayOrderer); !ok || !o.OutputsDisplayOrder() {
					d = reorder.Wrap(d, cfg.Codec)
				}
			}
			if convert {
				// Outermost, so that only frames that leave are converted.
				d = pixconv.WrapDecoder(d, cfg.Codec, cfg.OutputFormat)
			}
			return d, nil
		}
		if errors.Is(err, ErrUnsupported) {
			unsupported = err
			continue
		}
		return nil, err
	}
	if unsupported != nil {
		return nil, unsupported
	}
	return nil, &UnsupportedError{Codec: cfg.Codec, Direction: Decode, Reason: "no backend is available on this platform"}
}

// NewEncoder opens a hardware encoder for c at the given picture size on the
// first backend that supports it. The error matches ErrUnsupported (and is an
// *UnsupportedError) when no backend can serve the request, including when a
// requested control (profile, rate control mode) is not available.
//
// Without options the encoder uses the backend's default rate control, no
// B-frames and the backend's keyframe placement. Set WithFrameRate so that
// rate control knows the frame rate, and give every frame an increasing PTS.
func NewEncoder(ctx context.Context, c Codec, width, height int, opts ...EncoderOption) (Encoder, error) {
	cfg := codec.EncoderConfig{
		Codec:       c,
		Width:       width,
		Height:      height,
		InputFormat: NV12,
		TimeScale:   DefaultTimeScale,
		RateControl: VBR,
	}
	for _, o := range opts {
		o.ApplyEncoder(&cfg)
	}
	switch {
	case !codec.IsVideo(c):
		return nil, &UnsupportedError{Codec: c, Direction: Encode, Reason: "not a video codec (audio is github.com/shibukawa/hwmediacodec/audiocodec's)"}
	case width <= 0 || height <= 0:
		return nil, fmt.Errorf("hwmediacodec: picture size must be positive, got %dx%d", width, height)
	case width > math.MaxInt32 || height > math.MaxInt32 || cfg.InputFormat.PlaneCount() > 0 && cfg.InputFormat.FrameSize(width, height) == 0:
		return nil, fmt.Errorf("hwmediacodec: picture size cannot be represented by the backend, got %dx%d", width, height)
	case cfg.TimeScale <= 0:
		return nil, fmt.Errorf("hwmediacodec: time scale must be positive, got %d", cfg.TimeScale)
	case cfg.FrameRate < 0 || math.IsNaN(cfg.FrameRate) || math.IsInf(cfg.FrameRate, 0) || cfg.FrameRate > math.MaxInt32 || cfg.FrameRate > 0 && float64(cfg.TimeScale)/cfg.FrameRate >= math.MaxInt64:
		return nil, fmt.Errorf("hwmediacodec: frame rate is out of range, got %g", cfg.FrameRate)
	case cfg.Bitrate < 0 || cfg.Bitrate > math.MaxInt32:
		return nil, fmt.Errorf("hwmediacodec: bitrate is out of range, got %d", cfg.Bitrate)
	case cfg.Quality < 0 || cfg.Quality > 1 || math.IsNaN(cfg.Quality):
		return nil, fmt.Errorf("hwmediacodec: quality must be within [0, 1], got %g", cfg.Quality)
	case cfg.Quality > 0 && cfg.Bitrate > 0:
		return nil, errors.New("hwmediacodec: WithQuality and WithBitrate are mutually exclusive")
	case cfg.KeyframeInterval < 0 || cfg.KeyframeInterval > math.MaxInt32:
		return nil, fmt.Errorf("hwmediacodec: keyframe interval is out of range, got %d", cfg.KeyframeInterval)
	case cfg.RateControl != VBR && cfg.RateControl != CBR:
		return nil, fmt.Errorf("hwmediacodec: unknown rate control %s", cfg.RateControl)
	}
	return newEncoder(ctx, backends(), cfg)
}

// newEncoder opens the encoder on the first candidate that supports cfg. A
// backend that rejects packed RGB input is asked again for NV12 and, when it
// accepts, gets the conversion in Go in front of it.
func newEncoder(ctx context.Context, candidates []codec.Backend, cfg codec.EncoderConfig) (Encoder, error) {
	rgb := cfg.InputFormat == RGBA || cfg.InputFormat == BGRA
	var unsupported error
	for _, b := range candidates {
		e, err := b.NewEncoder(ctx, cfg)
		if rgb && errors.Is(err, ErrUnsupported) {
			nv12 := cfg
			nv12.InputFormat = NV12
			nv12.BT709 = true
			if e, err = b.NewEncoder(ctx, nv12); err == nil {
				return pixconv.WrapEncoder(e, cfg.InputFormat, cfg.Width, cfg.Height), nil
			}
		}
		if err == nil {
			return e, nil
		}
		if errors.Is(err, ErrUnsupported) {
			unsupported = err
			continue
		}
		return nil, err
	}
	if unsupported != nil {
		return nil, unsupported
	}
	return nil, &UnsupportedError{Codec: cfg.Codec, Direction: Encode, Reason: "no backend is available on this platform"}
}

type decoderOption func(*codec.DecoderConfig)

func (f decoderOption) ApplyDecoder(c *codec.DecoderConfig) { f(c) }

type encoderOption func(*codec.EncoderConfig)

func (f encoderOption) ApplyEncoder(c *codec.EncoderConfig) { f(c) }

// sharedOption is an option both constructors accept.
type sharedOption struct {
	dec func(*codec.DecoderConfig)
	enc func(*codec.EncoderConfig)
}

func (o sharedOption) ApplyDecoder(c *codec.DecoderConfig) { o.dec(c) }
func (o sharedOption) ApplyEncoder(c *codec.EncoderConfig) { o.enc(c) }

// WithSoftwareFallback lets a backend use the operating system's software
// codec when no hardware engine exists for the codec. By default the request
// is rejected with ErrUnsupported instead.
func WithSoftwareFallback() Option {
	return sharedOption{
		dec: func(c *codec.DecoderConfig) { c.AllowSoftware = true },
		enc: func(c *codec.EncoderConfig) { c.AllowSoftware = true },
	}
}

// WithTimeScale sets the number of PTS units per second. The default is
// 90000 (DefaultTimeScale).
func WithTimeScale(unitsPerSecond int32) Option {
	return sharedOption{
		dec: func(c *codec.DecoderConfig) { c.TimeScale = unitsPerSecond },
		enc: func(c *codec.EncoderConfig) { c.TimeScale = unitsPerSecond },
	}
}

// WithOutputFormat requests a pixel format for decoded frames: NV12 (the
// default), RGBA or BGRA, or Native for frames that stay with the decoder
// (see Native; browsers only, ErrUnsupported elsewhere). RGBA and BGRA frames have one plane with rows of
// exactly 4*Width bytes, ready for ebiten.Image.WritePixels or image.RGBA.
// The backend converts where it can; for a backend that returns NV12 only
// the frames are converted in Go, with the colour matrix and range the
// stream declares (for a stream that declares none, BT.709 for pictures
// larger than 704x576 and BT.601 otherwise).
func WithOutputFormat(f PixelFormat) DecoderOption {
	return decoderOption(func(c *codec.DecoderConfig) { c.OutputFormat = f })
}

// WithDecodeOrder makes Receive return frames in decode order, as the
// backend produces them, instead of display order. It avoids the latency of
// the reorder buffer for streams without B-frames whose headers do not say
// so, and is what a transcoder that preserves timestamps wants.
func WithDecodeOrder() DecoderOption {
	return decoderOption(func(c *codec.DecoderConfig) { c.DisplayOrder = false })
}

// WithInputFormat sets the pixel format of frames given to Encoder.Send:
// NV12 (the default), RGBA or BGRA. The alpha byte of RGBA and BGRA input
// is ignored. A backend whose encoder takes NV12 only gets RGBA and BGRA
// frames converted in Go (BT.709, video range) and declares that matrix in
// the stream where the encoder lets it.
func WithInputFormat(f PixelFormat) EncoderOption {
	return encoderOption(func(c *codec.EncoderConfig) { c.InputFormat = f })
}

// WithFrameRate tells the encoder the expected frame rate. It sets the
// duration of every frame and lets rate control plan for the rate.
func WithFrameRate(fps float64) EncoderOption {
	return encoderOption(func(c *codec.EncoderConfig) { c.FrameRate = fps })
}

// WithBitrate sets the target bitrate in bits per second. The rate control
// mode is VBR unless WithRateControl(CBR) is also given.
func WithBitrate(bitsPerSecond int) EncoderOption {
	return encoderOption(func(c *codec.EncoderConfig) { c.Bitrate = bitsPerSecond })
}

// WithRateControl selects VBR (default) or CBR for the bitrate given with
// WithBitrate. Backends that cannot do CBR
// report ErrUnsupported.
func WithRateControl(rc RateControl) EncoderOption {
	return encoderOption(func(c *codec.EncoderConfig) { c.RateControl = rc })
}

// WithQuality requests constant-quality coding with q in (0, 1] (higher is
// better) instead of a bitrate target. It cannot be combined with
// WithBitrate. Backends without a quality mode report ErrUnsupported.
func WithQuality(q float64) EncoderOption {
	return encoderOption(func(c *codec.EncoderConfig) { c.Quality = q })
}

// WithKeyframeInterval makes every n-th frame a keyframe, counted from the
// first frame and from every Flush. The encoder may insert extra keyframes.
// 0 (the default) leaves keyframe placement to the backend.
func WithKeyframeInterval(frames int) EncoderOption {
	return encoderOption(func(c *codec.EncoderConfig) { c.KeyframeInterval = frames })
}

// WithBFrames allows the encoder to use B-frames. Packets then arrive in
// decode order with DTS lagging PTS. B-frames are off by default.
func WithBFrames() EncoderOption {
	return encoderOption(func(c *codec.EncoderConfig) { c.BFrames = true })
}

// WithLowLatency configures the encoder for live streaming: real-time rate
// control, no frame reordering and the backend's low-latency mode where it
// has one. WithKeyframeInterval and Frame.ForceKeyframe keep working.
func WithLowLatency() EncoderOption {
	return encoderOption(func(c *codec.EncoderConfig) { c.LowLatency = true })
}

// WithProfile selects the coding profile. Combinations the codec does not
// define (ProfileBaseline or ProfileHigh with HEVC) report ErrUnsupported.
func WithProfile(p Profile) EncoderOption {
	return encoderOption(func(c *codec.EncoderConfig) { c.Profile = p })
}
