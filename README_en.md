# video

<p align="center">
  <a href="README.md">简体中文</a> | <a href="README_en.md">English</a>
</p>

**Pure-Go H.264/H.265 video codecs and H.265→H.264 transcoding — no cgo, no external processes, with HEVC/H.264/HEIC support, RK3576 MPP hardware acceleration, and SIMD for amd64/arm64/riscv64.**

## What is video

`video` is the video codec and transcoding library used by the UnitedRhino IoT platform's media pipeline: pure-Go H.264 encoding/decoding, H.265/HEVC encoding/decoding, HEIC image encoding/decoding, streaming H.265→H.264 transcoding, and a Rockchip MPP hardware backend.

The code was extracted from UnitedRhino's `share/h264` and `share/h265` packages into a standalone module. It builds with `CGO_ENABLED=0` and can be embedded in edge gateways, media services, or any Go service without Python/FFmpeg encoding processes. The `avsvr` real-time H.265→H.264 compatibility transcoding and `imsvr` visual sampling paths in UnitedRhino IoT use this same implementation.

## Features

- **Pure-Go H.264 codecs**: encoder supports Baseline/CAVLC and optional Main/CABAC, I/P frames, fixed-row parallel slices, and amd64/arm64 assembly acceleration; decoder is a pure-Go port of h264bsd supporting Baseline/CAVLC I/P frames. Use `-tags noasm` for a pure-Go fallback.
- **Pure-Go H.265/HEVC**: decoder supports 8–16 bit, 4:2:0/4:2:2/4:4:4/monochrome, tiles, wavefronts, PCM, lossless, scaling lists, and range extensions (unsupported tools are rejected rather than decoded incorrectly); byte-exact on the JCT-VC HEVC v1 conformance suite. Encoder supports 8–12 bit intra-only IDR, deblocking, SAO, wavefronts, and PCM lossless.
- **H.265→H.264 streaming transcoder**: normalizes decoded pictures to YUV420 8-bit (bit-depth reduction, chroma downsampling, monochrome neutral chroma, non-16-aligned crop), with synchronous/tagged `FeedTagged`, intra-feed pipelining, cross-feed async encoding, completion notification, and discard/cancel.
- **HEIC codec**: decodes/encodes HEIC/HEIF stills (alpha, grids, thumbnails, Exif/XMP) on top of the same HEVC bitstream implementation.
- **RK3576 hardware transcode backend**: loads Rockchip MPP 1.3.9 on Linux ARM64 via PureGo, probes the SoC, library fingerprint, and real HEVC-decode/H.264-encode sessions, and supports tagged AUs; callers fall back to the pure-Go transcoder when hardware is unavailable.
- **SIMD and platforms**: `h265` ships amd64 (AVX2/AVX-512), arm64 (NEON), and riscv64 (RVV with `GORISCV64=rva23u64`) assembly; `h264enc` ships amd64/arm64 assembly optimization; everything falls back to pure Go with `-tags noasm`.
- **No cgo, no runtime process dependency**: product code never invokes FFmpeg or external encoder processes; `rkmpp` uses pure-Go dynamic binding to load the system MPP shared library and still needs no cgo.
- 🎵 **Audio/video pairing**: pair with [unitedrhino/audio](https://github.com/unitedrhino/audio), the pure-Go audio codec and streaming transcoding library (G.711/G.722/G.726/LPCM/Opus/AAC-LC/LATM, resampling and PTS), to build a complete pure-Go real-time audio/video stack for UnitedRhino.

## Packages

| Path | Responsibility |
|---|---|
| `h264/h264enc` | Pure-Go H.264 encoder: Baseline/CAVLC, Main/CABAC, I/P frames, fixed-row parallel slices, rate control, amd64/arm64 SIMD |
| `h264/h264dec` | Pure-Go H.264 decoder: Baseline/CAVLC I/P frames (h264bsd port) |
| `h265/hevc` | Pure-Go HEVC decoder and intra-only encoder, Annex-B/HVCC/parameter-set helpers, SIMD |
| `h265/heic` | Pure-Go HEIC/HEIF image and image-sequence decoder/encoder |
| `h265/transcode` | Pure-Go H.265→H.264 streaming transcoder (normalization, sync/pipelined/async encoding, Tag/Meta) |
| `h265/rkmpp` | Rockchip MPP 1.3.9 RK3576 hardware backend, ABI probe, and software-compatible stubs |

## Quick start

### HEVC decode and encode

```go
import "github.com/unitedrhino/video/h265/hevc"

// Decode an Annex-B stream.
var d hevc.Decoder
for _, nal := range hevc.SplitAnnexB(data) {
	pics, err := d.DecodeNAL(nal)
	if err != nil {
		return err
	}
	for _, p := range pics {
		// Use p.Y / p.Cb / p.Cr planes.
		p.Release()
	}
}

// Intra-only HEVC encode (each access unit is a self-contained IDR).
enc, err := hevc.NewEncoder(hevc.EncoderOptions{Width: 1920, Height: 1080, QP: 26})
if err != nil {
	return err
}
nals, err := enc.Encode(hevc.Frame{
	Y: y, Cb: cb, Cr: cr,
	StrideY: yStride, StrideC: cStride,
})
if err != nil {
	return err
}
stream := hevc.MarshalAnnexB(nals)
```

### HEIC images

```go
import "github.com/unitedrhino/video/h265/heic"

img, err := heic.Decode(r)
if err != nil {
	return err
}
if err := heic.Encode(w, img, heic.EncodeOptions{Quality: 60}); err != nil {
	return err
}
```

### H.264 encode and decode

```go
import (
	"github.com/unitedrhino/video/h264/h264dec"
	"github.com/unitedrhino/video/h264/h264enc"
)

enc, err := h264enc.NewEncoder(h264enc.CreateParam{
	Width: 1920, Height: 1080, GOP: 50, SliceCount: 4, CABAC: true,
})
if err != nil {
	return err
}
au, err := enc.EncodeFrame(
	h264enc.RunParam{QPMin: 26, QPMax: 31, EncodeSpeed: 6},
	h264enc.IoYuv{Yuv: [3][]byte{y, cb, cr}, Stride: [3]int{yStride, cStride, cStride}},
)
if err != nil {
	return err
}
_ = au // H.264 Annex-B access unit (SPS/PPS inline on keyframes)

// Low-latency continuous decode.
storage := &h264dec.StorageT{}
h264dec.H264bsdInit(storage, 1)
for pos < len(annexB) {
	status, consumed := h264dec.H264bsdDecodeInternal(storage, annexB[pos:], picID)
	if status == h264dec.H264BSD_PIC_RDY {
		yuv := storage.CurrImage[0].Data // YUV420 planes
		_ = yuv
	}
	pos += int(consumed)
}
```

### H.265→H.264 transcode

```go
import "github.com/unitedrhino/video/h265/transcode"

t := transcode.New(transcode.Options{
	GOP: 50, QP: 26, CABAC: true, SliceCount: 4,
	EncodeSpeed: 6,
})
defer t.Close()

out, err := t.Feed(annexBHEVC) // H.264 access units emitted for this input
if err != nil {
	return err
}
tail := t.Flush()
_ = out
_ = tail
if err := t.Err(); err != nil {
	return err
}
```

Use `FeedTagged`/`FeedAU`/`FlushTagged` for per-picture metadata. With `AsyncEncode`, at most one encode stays in flight and can be harvested non-blockingly through `TryReapTagged`/`AsyncCompletion`.

### RK3576 MPP hardware backend

```go
import "github.com/unitedrhino/video/h265/rkmpp"

info, err := rkmpp.Probe() // Linux arm64 + RK3576 + MPP 1.3.9 whitelist only
if err == nil {
	_ = info // SoC, library fingerprint, HEVC decode / H.264 encode sessions
}
```

Available only on Linux ARM64 with an RK3576 SoC (device tree or `RKMPP_SOC`), a probed `librockchip_mpp.so.1` fingerprint, and working decode/encode sessions. Other platforms return `rkmpp.ErrUnsupported`; callers fall back to `h265/transcode`. Hardware integration tests require `RKMPP_PROBE=1`/`RKMPP_ENCODER=1` on an authorized RK3576 device.

## Capability matrix

| Capability | `h264enc` | `h264dec` | `hevc` encode | `hevc` decode | `heic` | `transcode` | `rkmpp` |
|---|---|---|---|---|---|---|---|
| 8-bit YUV420 | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| High bit depth / 4:2:2 / 4:4:4 / mono | ➖ | ➖ | 8–12 bit ✅ | 8–16 bit ✅ | ✅ | normalized input | ➖ |
| I/P frames | ✅ | ✅ | IDR (intra) | ✅ | ➖ | I/P output | I/P output |
| CABAC | ✅ (Main, optional) | ❌ | ➖ | ✅ (decode) | ➖ | ✅ (720p+ optional) | hardware Main |
| B frames / High profile / SVC | ❌ | ❌ | ➖ | B-frame decode | ➖ | ❌ | ❌ |
| Parallel slices / threads | ✅ (fixed-row slices) | ❌ | row wavefront | tiles / wavefront | tile threads | ✅ | hardware session |
| SIMD assembly | amd64/arm64 | ❌ | amd64/arm64/riscv64 | amd64/arm64/riscv64 | partial | reuses codecs | ➖ |

> The `hevc` decoder rejects tools it does not support (for example cross-component prediction, RDPCM, and CABAC bypass alignment) instead of producing wrong output. See `h265/doc.go` and `h265/README-upstream.md` for the full scope.

## Verification and build

```bash
CGO_ENABLED=0 go test -p 4 ./... -count=1
CGO_ENABLED=0 go test -tags noasm -p 4 ./... -count=1

CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build ./...
CGO_ENABLED=0 GOOS=linux GOARCH=riscv64 go build ./...
```

- `h265/hevc/testdata` bundles the JCT-VC conformance suite and regression streams; `h265/heic/testdata` bundles HEIC fixtures. Tests need no network.
- Cross-checks against FFmpeg/dec265 run automatically when those tools are available and skip otherwise; `rkmpp` hardware tests are skipped by default.
- Deterministic streams, parallel-slice consistency, independent-decode round trips, Tag/Meta, and async harvesting are covered by regression tests.

## Known limitations

- **`h264dec`**: Baseline/CAVLC I/P only; no CABAC, B frames, Main/High, or SVC. Extreme fractional MVs at frame edges beyond the padding safety margin may differ by edge pixels.
- **`h264enc`**: I/P frames only; no B frames, High profile, or SVC. `CABAC` is the optional Main profile path.
- **`hevc` encoder**: intra-only IDR with no inter prediction; known upstream limitations for high-bit-depth/chroma combinations are documented in `h265/doc.go`.
- **`rkmpp`**: Linux ARM64 RK3576 + MPP 1.3.9 whitelist and 1080p HEVC→H.264 fixed-QP transcode only; no 4K, 10-bit, 4:2:2/4:4:4, or dynamic resolution. The system must provide `librockchip_mpp.so.1` and `/dev/mpp_service` (not bundled). Native library crashes or hangs are outside in-process recovery guarantees.
- **Pure-Go performance**: throughput depends on the target CPU and `Options`; benchmark on the target device and tune `CABAC`, `SliceCount`, `EncodeSpeed`, and `AsyncEncode` for real-time 1080p workloads.

## Dependencies and acknowledgements

- [ebitengine/purego](https://github.com/ebitengine/purego) (Apache-2.0) — pure-Go dynamic library binding for `rkmpp`
- [golang.org/x/sys](https://pkg.go.dev/golang.org/x/sys) (BSD-3-Clause) — CPU feature detection
- [gen2brain/h265](https://github.com/gen2brain/h265) (MIT) — upstream for `h265/hevc` and `h265/heic`; decoder ports from [rust_h265](https://github.com/roticv/rust_h265) and [oxideav-h265](https://github.com/OxideAV/oxideav-h265)
- [lieff/minih264](https://github.com/lieff/minih264) (CC0) — base for `h264/h264enc`
- [oneam/h264bsd](https://github.com/oneam/h264bsd) / AOSP (Apache-2.0) — base for `h264/h264dec`
- Rockchip MPP — runtime shared library for hardware transcoding (not bundled)

## License

Top-level code is licensed under [Apache-2.0](LICENSE). Subdirectories retain their upstream licenses and notices:

- `h265/`: [MIT](h265/LICENSE), retaining gen2brain/h265, rust_h265, oxideav-h265 and other upstream notices; see [h265/README-upstream.md](h265/README-upstream.md)
- `h264/`: decoder inherits AOSP/h264bsd [Apache-2.0](h264/LICENSE-APACHE-2.0.md); encoder inherits minih264 [CC0](h264/LICENSE-CC0)

> HEVC is covered by patents held by several pools and independent holders. This software implements a codec and grants no HEVC patent rights; evaluate patent licensing before distribution or use.

## Community

Join us in any of these ways:

- Issues / PRs: this repository
- ⭐ Star our IoT platform [unitedrhino/things](https://github.com/unitedrhino/things) — **UnitedRhino, the AI · IoT · SaaS foundation**: connect devices in minutes, debug them with your own AI (Skills / CLI), and combine device data with business tools to build AI applications, then grow them into customer-facing SaaS, industry apps and smart terminals. Free basic edition, private deployment supported. Website: [unitedrhino.com](https://www.unitedrhino.com/zh-CN)
- 🎵 Audio/video pairing: [unitedrhino/audio](https://github.com/unitedrhino/audio) — pure-Go audio codecs and streaming transcoding (G.711/G.722/G.726/LPCM/Opus/AAC-LC/LATM); see also [unitedrhino/docling](https://github.com/unitedrhino/docling) and [unitedrhino/go-cad](https://github.com/unitedrhino/go-cad)
- Follow our WeChat Official Account (云物通科技) for release updates and audio/video codec write-ups:

<p align="center">
  <img src="assets/wechat-official-account.jpg" alt="WeChat Official Account QR code" width="200"/>
</p>
