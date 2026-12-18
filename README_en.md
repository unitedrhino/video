# video

<p align="center">
  <a href="README.md">简体中文</a> | <a href="README_en.md">English</a>
</p>

**A pure-Go video library for real-time H.265 → H.264 transcoding, H.264 and H.265 encoding and decoding, HEIC images, and RK3576 hardware acceleration.**

`video` started in the UnitedRhino IoT platform's `share` module. You can embed it in a Go service or edge gateway, build with `CGO_ENABLED=0`, and run without an FFmpeg process. Hardware acceleration requires the system Rockchip MPP shared library and access to the device nodes.

[Feature guide](#feature-guide) · [Quick start](#quick-start) · [RK3576 acceleration](#automatic-rk3576-acceleration) · [FFmpeg benchmarks](PERFORMANCE.md) · [Capability matrix](#capability-matrix)

## Feature guide

If a camera sends H.265 and the player only accepts H.264, use `transcode.New` for software transcoding. Choose `rkmpp.NewAuto` to let the same program prefer hardware on RK3576 devices. If you only need pictures for analysis, use the decoder directly.

| Task | Input → output | Go API | What to expect |
|---|---|---|---|
| Support H.264 players | H.265 Annex-B → H.264 Annex-B | [`transcode.New`](h265/transcode) + `Feed` | Accepts HEVC with B frames and emits I/P frames. Call `Flush` at end of stream |
| Track frame timestamps | One HEVC picture and tag → H.264 frame with the original tag | [`FeedTagged` / `FeedAU`](h265/transcode/transcode.go) | Submit one picture per call. Use `Tag` to look up its timestamp after reordering |
| Accelerate transcoding on RK3576 | H.265 → MPP decode and encode → H.264 | [`rkmpp.NewAuto`](h265/rkmpp/auto.go) | Linux ARM64. Falls back to pure Go if probing or preallocation at known dimensions fails. Callers handle runtime errors |
| Extract H.264 pictures | H.264 Annex-B → 8-bit YUV420 | [`h264dec.H264bsdDecodeInternal`](h264/h264dec) | Baseline/CAVLC I/P frames only. Main/CABAC inputs are unsupported |
| Encode raw pictures as H.264 | 8-bit YUV420 → H.264 Annex-B | [`h264enc.NewEncoder`](h264/h264enc) + `EncodeFrame` | Baseline/CAVLC by default, optional Main/CABAC. Outputs I/P frames |
| Extract H.265 pictures | HEVC NAL units → `hevc.Picture` values in display order | [`hevc.Decoder.DecodeNAL`](h265/hevc/decoder.go) | Accepts 8–16-bit input. Call `Flush` at end of stream to drain reordered pictures |
| Encode independent H.265 pictures | `hevc.Frame` → HEVC NAL units | [`hevc.NewEncoder`](h265/hevc/encoder.go) + `Encode` | Intra-only. Every picture is a self-contained IDR frame |
| Convert H.265 framing | Start codes or length prefixes → NAL units → Annex-B | [`SplitAnnexB` / `SplitHVCC` / `MarshalAnnexB`](h265/hevc/nal.go) | No re-encoding. Supply the length prefix size in bytes |
| Read HEIC images or sequences | HEIC → Go image or sequence with frame durations | [`heic.Decode` / `DecodeAll`](h265/heic/heic.go) | `Decode` returns the first frame. Read dimensions, embedded thumbnails, or Exif/XMP separately |
| Save a HEIC image | `image.Image` → one HEIC still | [`heic.Encode`](h265/heic/encode.go) | Supports alpha, grids, quality settings, and Exif/XMP. Writes still images only |

### How UnitedRhino uses video

- For **camera previews**, `avsvr` transcodes for clients that need H.264. If MPP fails at runtime, the service releases the old instance and restarts software transcoding at the next complete random access point with parameter sets.
- For **video call snapshots**, `imsvr` uses `h264dec` to decode compatible H.264 frames to YUV420. The service then resizes the pictures and encodes JPEGs for visual analysis.

**Annex-B** denotes a video elementary stream with start codes between NAL units. For RTSP or MP4 input, the application first extracts video data from RTP packets or the container. It also handles output muxing and audio/video sync. Pair this library with [unitedrhino/audio](https://github.com/unitedrhino/audio) for audio codecs, resampling, and audio timestamps.

## H.265 → H.264 benchmarks vs FFmpeg

**Standalone test** with the bundled 720p clip on four logical CPUs, four runs per encoder. The outputs differed in size by 0.86%. Median wall time was 3.856 s for Go and 2.654 s for FFmpeg/libx264. Median peak RSS was 38.5 MiB and 136.2 MiB, respectively. Both outputs decoded to all 300 frames.

The **[four-stream 1080p30 benchmark](benchmarks/1080p/)** includes direct calls to FFmpeg libraries. Four independent pipelines processed the same ten-second synthetic clip on four logical CPUs. In the two single-process runs, Go and FFmpeg/libx264 took a median 23.10 s and 13.36 s respectively. Median sampled peak PSS was 212.4 MiB for Go and 320.6 MiB for FFmpeg. Go output was 0.76% larger with 0.76 dB lower luma PSNR. All four configurations took longer than ten seconds. PSS apportions shared pages, so keep these results separate from the single-stream 720p peak RSS figures.

The table also includes 1080p30 file tests from before the library was extracted. Each row compares the same input on the same platform. CPU time sums work across threads. Size and luma PSNR deltas use FFmpeg as the reference.

| Platform and frames | Video path | Library CPU time | FFmpeg CPU time | Output size Δ | Y-PSNR Δ |
|---|---|---:|---:|---:|---:|
| x86-64 KVM · 720p · 300 | Standalone pure Go, PGO off | 6.412 s | 5.520 s | −0.86% | −0.333 dB |
| x86-64 KVM · 1080p · 18,000 | Pure Go Main/CABAC + PGO | 344.16 s | 351.09 s | +2.91% | −0.472 dB |
| RK3576 · 1080p · 300 | Pure Go Main/CABAC | 36.49 s | 46.33 s | +4.12% | +0.045 dB |
| RK3576 · 1080p · 300 | MPP hardware | 2.216 s | 46.328 s | +44.36% | Unreliable pairing |

**The ten-minute file** took 342.22 s of wall time in pure Go, with about 2% less CPU time than FFmpeg. The build used the `avsvr` encoding settings and a profile for Go's profile-guided optimization (PGO). **The short RK3576 hardware run** took 3.971 s of wall time versus 7.244 s for FFmpeg/libx264. The larger hardware output and unmatched quality limit this comparison.

[Results, standalone measurements and reproduction steps](PERFORMANCE.md) · [Automatic RK3576 acceleration](#automatic-rk3576-acceleration)

## Quick start

With Go 1.25 or later, install the [package you need](#capability-matrix) in your own project. Run `go get github.com/unitedrhino/video/h265/transcode@v0.2.0` for pure-Go transcoding or `go get github.com/unitedrhino/video/h265/rkmpp@v0.2.0` for automatic hardware selection. Import the packages in your code, then run `go mod tidy`.

To try transcoding, run this [short file example](examples/transcode/main.go) from the repository root. It reads the bundled 10-frame clip into memory and writes a 1280×720 H.264 elementary stream using pure Go.

```bash
out=$(mktemp -d)
CGO_ENABLED=0 go run ./examples/transcode < h265/hevc/testdata/realworld_720p.h265 > "$out/sample.h264"
echo "$out/sample.h264"
```

**Did the last frame make it through?** The test pattern has 10 frames numbered 0 through 9 in the top left corner. With the example settings, one `Feed` call takes the entire clip and returns 9 frames. At end of stream, `Flush` returns the last frame. The number of buffered frames varies by stream. After writing both batches, use a decoder that supports H.264 Main or run this optional `ffprobe` check. Expect `h264,Main,1280,720,10`.

```bash
ffprobe -v error -select_streams v:0 -count_frames \
  -show_entries stream=codec_name,profile,width,height,nb_read_frames \
  -of csv=p=0 "$out/sample.h264"
```

### HEVC decode and encode

```go
import "github.com/unitedrhino/video/h265/hevc"

// Consume pictures in display order before releasing their planes.
consume := func(pics []*hevc.Picture) {
	for _, p := range pics {
		// Read p.Y, p.Cb and p.Cr here.
		p.Release()
	}
}
var d hevc.Decoder
for _, nal := range hevc.SplitAnnexB(data) {
	pics, err := d.DecodeNAL(nal)
	if err != nil {
		return err
	}
	consume(pics)
}
consume(d.Flush()) // Drain reordered pictures once at the end of the stream.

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

This example uses Baseline/CAVLC so that `h264dec` can decode the output. Both dimensions must be even. If either is not a multiple of 16, as with 1080 lines, set `ConstInputFlag` to `1`. Use `CABAC: true` only with a decoder that supports Main profile. `EncodeFrame` reuses its output buffer, so copy any bytes you need to keep before encoding the next frame.

```go
import (
	"fmt"

	"github.com/unitedrhino/video/h264/h264dec"
	"github.com/unitedrhino/video/h264/h264enc"
)

enc, err := h264enc.NewEncoder(h264enc.CreateParam{
	Width: 1920, Height: 1080, GOP: 50, ConstInputFlag: 1,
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

// Keep the decoder state across access units from the same stream.
var storage h264dec.StorageT
h264dec.H264bsdInit(&storage, 1)
var picID uint32
for pos := 0; pos < len(au); {
	status, consumed := h264dec.H264bsdDecodeInternal(&storage, au[pos:], picID)
	switch status {
	case h264dec.H264BSD_PIC_RDY:
		yuv := storage.CurrImage[0].Data // Read or copy before decoding the next picture.
		_ = yuv
		picID++
	case h264dec.H264BSD_HDRS_RDY, h264dec.H264BSD_RDY:
	default:
		return fmt.Errorf("H.264 decode failed at byte %d (status %d)", pos, status)
	}
	// A zero count after HDRS_RDY or PIC_RDY means to resubmit the same NAL.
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

For live video, use one instance per stream and submit data serially. An access unit (AU) typically groups the NAL units that make up one picture.

- To **track timestamps**, use `FeedTagged` for Annex-B bytes or `FeedAU` for parsed NAL units. Give each picture a unique `Tag`. Multiple pictures in one `FeedTagged` call share the same tag. With `FeedAU`, you can also set `Opaque` on the first slice and retrieve it in the output's `Meta` field.
- Streams with B frames may need more input before a picture is ready. For **asynchronous encoding**, `AsyncEncode` keeps at most one encode in flight. Enable `NotifyCompletion` to receive `AsyncCompletion` notifications, then call `TryReapTagged` to retrieve available results.
- **At end of stream**, call `FlushTagged` to drain the remaining tagged frames, then check `Err`. Create a new instance for the next stream.

### Automatic RK3576 acceleration

Starting with `v0.2.0`, `rkmpp.NewAuto` selects hardware or software for each stream. Pass the actual display dimensions to open the sessions before the first frame. `transcode.New` always uses pure Go. `rkmpp.New` always requests hardware.

```go
import (
	"log"

	"github.com/unitedrhino/video/h265/hevc"
	"github.com/unitedrhino/video/h265/rkmpp"
	"github.com/unitedrhino/video/h265/transcode"
)

// One complete HEVC access unit per element. Start with VPS/SPS/PPS and a 1080p keyframe.
func convert(aus [][]hevc.NALUnit, emit func([]transcode.TaggedAU) error) error {
	tc, err := rkmpp.NewAuto(transcode.Options{GOP: 60, QP: 28, CABAC: true}, 1920, 1080)
	if err != nil {
		return err
	}
	defer tc.Discard()
	if tc.FallbackReason != nil {
		log.Printf("Using pure Go because MPP is unavailable (%v)", tc.FallbackReason)
	}
	for i, au := range aus {
		out, err := tc.FeedAU(au, uint64(i+1))
		if err != nil {
			return err
		}
		if err := emit(out); err != nil {
			return err
		}
	}
	tail := tc.FlushTagged()
	if err := tc.Err(); err != nil {
		return err
	}
	return emit(tail)
}
```

- **Detection**. On Linux ARM64 the probe reads `/proc/device-tree/model`. Set `RKMPP_SOC=RK3576` only in a container on a confirmed RK3576 with no access to the device tree. Library, API and session checks still run. Other platforms and models use software.
- **Diagnostics**. `tc.FallbackReason == nil` indicates MPP selection. `rkmpp.Probe()` reports the SoC, library path and SHA-256. The process caches its first probe result. The hash is diagnostic only. MPP uses GOP and a fixed QP. The software backend uses the full `transcode.Options`.
- **Output and recovery**. Use a unique tag per in-flight picture. Output may be delayed or empty. Setting both dimensions to `0` defers initialization until input arrives. Callers handle errors from deferred initialization and subsequent processing. A live service can discard the failed instance and restart with `transcode.New` at the next complete random access point with parameter sets. UnitedRhino's `avsvr` worker handles this recovery.

## Capability matrix

Prefix each path with `github.com/unitedrhino/video/` when importing a package. See [known limitations](#known-limitations) for the tested hardware configurations.

| Package path | Supported formats and operations | Settings and behavior |
|---|---|---|
| [`h264/h264enc`](h264/h264enc) | 8-bit YUV420, Baseline/CAVLC or Main/CABAC | Supports rate control and fixed-row slices. Set `SliceCount` to `2` or `4` for parallel encoding. A positive `GOP` gives viewers joining a live stream periodic IDR frames |
| [`h264/h264dec`](h264/h264dec) | Baseline/CAVLC I/P frames to 8-bit YUV420 | Reuse `StorageT` for one stream. To retain a picture, copy its pixels before decoding the next one |
| [`h265/hevc`](h265/hevc) decode | 8–16 bits, 4:2:0, 4:2:2, 4:4:4, or monochrome. Supports B frames, PCM, lossless coding, scaling lists, and selected range extensions | Supports tiles and wavefront parallelism. Consume pictures in display order, then call `Picture.Release` |
| [`h265/hevc`](h265/hevc) encode | 8–12 bits, intra-only IDR, deblocking, SAO, wavefront parallelism, and lossless PCM | Supply `Y16`, `Cb16`, and `Cr16` planes above 8 bits. `Lossless` ignores `QP` |
| [`h265/heic`](h265/heic) | HEVC-coded HEIF images and sequences, alpha, grid tiles, and color information | `DecodeConfig` reads dimensions and color model only. `DecodeThumbnail` reads an embedded thumbnail. Still image encoding supports 8–12 bits |
| [`h265/transcode`](h265/transcode) | Converts high-bit-depth, 4:2:2, 4:4:4, or monochrome input to 8-bit YUV420 before H.264 encoding | Supports pipelining and asynchronous encoding. Outputs Main when `CABAC` is enabled and the pixel count is at least 1280×720. Otherwise it outputs Baseline |
| [`h265/rkmpp`](h265/rkmpp) | RK3576 MPP hardware HEVC decoding and H.264 Main encoding | `Probe` checks availability, `New` requests hardware only, and `NewAuto` selects a backend. Hardware uses `GOP` and a fixed `QP` |

**SIMD acceleration** is available in `h264enc` on amd64 and arm64, and in `hevc` on amd64 (AVX2/AVX-512), arm64 (NEON), and riscv64 (RVV with `GORISCV64=rva23u64`). Build with `-tags noasm` for scalar implementations.

The **HEVC decoder** matches the JCT-VC HEVC v1 conformance suite byte for byte. It returns errors for unsupported tools such as cross-component prediction, RDPCM, and CABAC bypass alignment. See the [package notes](h265/doc.go) and [upstream documentation](h265/README-upstream.md).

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
- **`rkmpp`** hardware testing covers Linux ARM64, RK3576, MPP 1.3.9, 1080p30, 8-bit 4:2:0 and fixed QP. The host must supply the MPP shared library (such as `librockchip_mpp.so.1`) and access to device nodes including `/dev/mpp_service`. Other RK models, 4K, 10-bit, 4:2:2/4:4:4 and dynamic resolution are outside the supported scope. Native crashes or permanent hangs cannot trigger an in-process fallback.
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
