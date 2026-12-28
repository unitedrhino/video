# video

<p align="center">
  <a href="README.md">简体中文</a> | <a href="README_en.md">English</a>
</p>

**A pure-Go video library for real-time H.265 → H.264 transcoding, H.264 and H.265 encoding and decoding, H.264-to-JPEG snapshots, HEIC images, and hardware acceleration via RK3576 MPP or Linux VA-API.**

`video` started in the UnitedRhino IoT platform's `share` module. You can embed it in a Go service or edge gateway, build with `CGO_ENABLED=0`, and run without an FFmpeg process. The library uses no cgo. Hardware acceleration requires the system Rockchip MPP or libva shared library and access to the device nodes.

[Feature guide](#feature-guide) · [Quick start](#quick-start) · [Automatic hardware acceleration](#automatic-hardware-acceleration) · [FFmpeg benchmarks](PERFORMANCE.md) · [Capability matrix](#capability-matrix)

## Feature guide

If a camera sends H.265 and the player only accepts H.264, use `transcode.New` for software transcoding. Choose `rkmpp.NewAuto` to let the same program prefer MPP hardware on RK3576 devices, or `vaapi.NewAuto` to prefer VA-API hardware on x86_64/ARM64 Linux. If you only need pictures for analysis, use the decoder directly.

| Task | Input → output | Go API | What to expect |
|---|---|---|---|
| Support H.264 players | H.265 Annex-B → H.264 Annex-B | [`transcode.New`](h265/transcode) + `Feed` | Accepts HEVC with B frames and emits I/P frames. Call `Flush` at end of stream |
| Track frame timestamps | One HEVC picture and tag → H.264 frame with the original tag | [`FeedTagged` / `FeedAU`](h265/transcode/transcode.go) | Submit one picture per call. Use `Tag` to look up its timestamp after reordering |
| Accelerate transcoding on RK3576 | H.265 → MPP decode and encode → H.264 | [`rkmpp.NewAuto`](h265/rkmpp/auto.go) | Linux ARM64. Falls back to pure Go if probing or preallocation at known dimensions fails. Callers handle runtime errors |
| Accelerate transcoding on VA-API devices | H.265 → VA-API decode and encode → H.264 | [`vaapi.NewAuto`](h265/vaapi/vaapi.go) | Linux x86_64/ARM64. Probes HEVC Main VLD decode and H.264 Main encode sessions, and falls back to pure Go when unavailable |
| Extract H.264 pictures | H.264 Annex-B → 8-bit YUV420 | [`h264dec.H264bsdDecodeInternal`](h264/h264dec) | Baseline/CAVLC I/P frames only. Main/CABAC inputs are unsupported |
| Generate a JPEG snapshot from an H.264 keyframe | H.264 Annex-B → JPEG | [`snapshot.DecodeH264JPEG`](snapshot/h264.go) / [`snapshot.NewH264Decoder`](snapshot/h264.go) | Baseline/Main/High progressive 8-bit 4:2:0. Supports fitting within maximum width and height and a JPEG byte limit. Reuse `H264Decoder` for continuous streams |
| Generate a JPEG snapshot from an H.265 keyframe | H.265 Annex-B → JPEG | [`snapshot.DecodeH265JPEG`](snapshot/h265.go) / [`snapshot.NewH265Decoder`](snapshot/h265.go) | Prefers RK3576 MPP or VA-API hardware HEVC decoding and falls back to pure Go; pure Go accepts 8–16-bit and 4:2:0/4:2:2/4:4:4/monochrome input and converts to 8-bit 4:2:0. Supports fitting within maximum width and height and a JPEG byte limit. Reuse `H265Decoder` for continuous streams |
| Encode raw pictures as H.264 | 8-bit YUV420 → H.264 Annex-B | [`h264enc.NewEncoder`](h264/h264enc) + `EncodeFrame` | Baseline/CAVLC by default, optional Main/CABAC. Outputs I/P frames |
| Extract H.265 pictures | HEVC NAL units → `hevc.Picture` values in display order | [`hevc.Decoder.DecodeNAL`](h265/hevc/decoder.go) | Accepts 8–16-bit input. Call `Flush` at end of stream to drain reordered pictures |
| Encode independent H.265 pictures | `hevc.Frame` → HEVC NAL units | [`hevc.NewEncoder`](h265/hevc/encoder.go) + `Encode` | Intra-only. Every picture is a self-contained IDR frame |
| Convert H.265 framing | Start codes or length prefixes → NAL units → Annex-B | [`SplitAnnexB` / `SplitHVCC` / `MarshalAnnexB`](h265/hevc/nal.go) | No re-encoding. Supply the length prefix size in bytes |
| Read HEIC images or sequences | HEIC → Go image or sequence with frame durations | [`heic.Decode` / `DecodeAll`](h265/heic/heic.go) | `Decode` returns the first frame. Read dimensions, embedded thumbnails, or Exif/XMP separately |
| Save a HEIC image | `image.Image` → one HEIC still | [`heic.Encode`](h265/heic/encode.go) | Supports alpha, grids, quality settings, and Exif/XMP. Writes still images only |

### How UnitedRhino uses video

- For **camera previews**, `avsvr` transcodes for clients that need H.264. If a hardware backend fails at runtime, the service releases the old instance and restarts software transcoding at the next complete random access point with parameter sets.
- For **video call or camera snapshots**, call `snapshot` to decode complete H.264 Annex-B access units directly to JPEG (one frame or a continuous stream) for visual analysis or device display.

**Annex-B** denotes a video elementary stream with start codes between NAL units. For RTSP or MP4 input, the application first extracts video data from RTP packets or the container. It also handles output muxing and audio/video sync. Pair this library with [unitedrhino/audio](https://github.com/unitedrhino/audio) for audio codecs, resampling, and audio timestamps.

## H.265 → H.264 benchmarks vs FFmpeg

**v0.3.0 four-round re-measurement** on the same x86-64 KVM host (Xeon Gold 6240R, four pinned logical CPUs) compares Go against single-process, single-thread FFmpeg 7.1.6 libx264 (`veryfast`/`zerolatency`, CRF 23.5 for four-way and 720p, calibrated CRF 27.5 for real long footage). Go was built with Go 1.27.5, `GOEXPERIMENT=simd`, `GOAMD64=v1`, `CGO_ENABLED=0`, `-pgo=off`, `GOMAXPROCS=4`, with no FFmpeg/libx264/vendor dynamic library calls.

| Scenario | Go CPU / FFmpeg | Go wall / FFmpeg | Go PSS / FFmpeg | Output size Δ | Y-PSNR Δ |
|---|---:|---:|---:|---:|---:|
| Four-way 1080p30, 300-frame synthetic clips | 1.025× (43.11 s / 42.07 s) | 1.022× (10.94 s / 10.71 s) | 0.638× (199.8 / 313.1 MiB) | +2.35% | −0.349 dB |
| Single-stream 720p, 300 frames | 1.007× (4.50 s / 4.46 s) | 0.616× (2.77 s / 4.49 s) | 0.439× (30.5 / 69.6 MiB) | −1.05% | −0.395 dB |
| Single-stream 1080p30, 18,000-frame real footage | 0.934× (478.02 s / 511.89 s) | 0.629× (323.40 s / 513.76 s) | 0.895× (85.5 / 95.5 MiB) | −0.64% | +0.028 dB |

All four-way and long-film outputs independently decode as H.264 Main, 1920×1080, yuv420p with complete frame counts, and every Go round is byte-identical. The 720p and 18,000-frame paths use the streaming `examples/transcode` example so neither input nor output is buffered whole in memory. The 600-second real-time RTSP file-source test through isolated ZLM also passed all four rounds: Go CPU was 0.985× FFmpeg, median wall 603.12 s (≤ source duration ×1.05), peak PSS 0.795×, with all 18,000 frames received and independently decoded without errors each round (the source is a file, not a real camera). Per-round ranges, PSNR logs, VA-API hardware evidence and reproduction steps are in [PERFORMANCE.md](PERFORMANCE.md).

**Historical baseline (v0.2.0)**: before extraction, standalone 720p ×300 used 6.412 s CPU / 3.856 s wall / 39,398 KiB RSS for Go and 5.520 s / 2.654 s / 139,490 KiB for FFmpeg/libx264 CRF 23.5; four-way 1080p30 used 70.55 s CPU / 23.10 s wall / 212.4 MiB PSS for Go and 44.65 s / 13.36 s / 320.6 MiB for FFmpeg libraries. Against that baseline, v0.3.0 four-way CPU is about 38.9% lower and wall time about 52.6% lower. Historical RK3576 MPP runs and older records remain in PERFORMANCE.md.

[Results, standalone measurements and reproduction steps](PERFORMANCE.md) · [Automatic hardware acceleration](#automatic-hardware-acceleration)

## Quick start

With Go 1.27.4 or later, install the [package you need](#capability-matrix) in your own project. Run `go get github.com/unitedrhino/video/h265/transcode@v0.3.0` for pure-Go transcoding, `go get github.com/unitedrhino/video/h265/rkmpp@v0.3.0` for RK3576 hardware selection, or `go get github.com/unitedrhino/video/h265/vaapi@v0.3.0` for VA-API hardware selection. Import the packages in your code, then run `go mod tidy`.

To try transcoding, run this [short file example](examples/transcode/main.go) from the repository root. It streams stdin along NAL boundaries, writes each H.264 access unit immediately, and produces a 1280×720 elementary stream using pure Go without buffering the whole input or output.

```bash
out=$(mktemp -d)
CGO_ENABLED=0 go run ./examples/transcode < h265/hevc/testdata/realworld_720p.h265 > "$out/sample.h264"
echo "$out/sample.h264"
```

**Did the last frame make it through?** The test pattern has 10 frames numbered 0 through 9 in the top left corner. The example feeds the short sample as a chunk, producing 9 frames before EOF and the last frame from `Flush`. The number of buffered frames varies by stream. After writing all results, use a decoder that supports H.264 Main or run this optional `ffprobe` check. Expect `h264,Main,1280,720,10`.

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

#### v0.3.0 default changes and compatibility

From v0.3.0 the default `Options` produce a **different bitstream** than v0.2.0; identical parameters no longer reproduce the old bytes:

- **Loop deblocking is on by default**. `Options.Deblock bool` became `DisableDeblock bool`: the zero value enables fixed-timing H.264 in-loop deblocking at every speed preset, improving reconstructed reference quality and rate efficiency. Set `DisableDeblock: true` to restore the v0.2.0 behavior of speed presets 8/10.
- **P-frame QP mixing is on by default**. When `CABAC` is on and `QPInter` is higher than `QP`, the first of every four P frames uses `QPInter-1`, trading roughly 1–2% more bits for luma PSNR closer to FFmpeg at the same size. Set `DisablePFrameQPMix: true` to use `QPInter` for every P frame.
- **The direct `h264enc` API is unchanged**: `RunParam.Deblock` keeps its existing bool semantics (explicitly enable deblocking).

Quality comparison against FFmpeg/libx264 (output size and luma PSNR): 1080p testsrc2 ×300 frames 10,173,757 B/47.170 dB (FFmpeg 9,939,679 B/47.520 dB, +2.35%/−0.349 dB); 720p ×300 frames 4,979,379 B/45.898 dB (5,031,982 B/46.292 dB, −1.05%/−0.395 dB); real footage 1,800 frames 11,015,030 B/47.336 dB (FFmpeg 11,110,029 B/47.316 dB, −0.86%/+0.020 dB); full 18,000 frames 110,580,915 B/47.347 dB (111,293,735 B/47.319 dB, −0.64%/+0.028 dB). Output size differences stay within ±5% and luma PSNR within 0.5 dB.

### Automatic hardware acceleration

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

### VA-API automatic hardware acceleration (v0.3.0)

On Linux x86_64/ARM64, `vaapi.NewAuto` selects hardware or software through standard VA-API (libva + DRM render nodes). The API mirrors `rkmpp` (`Probe`/`New`/`NewAuto`/`Transcoder`/`Stream`/`FallbackReason`) and likewise uses no cgo:

```go
import (
	"log"

	"github.com/unitedrhino/video/h265/transcode"
	"github.com/unitedrhino/video/h265/vaapi"
)

tc, err := vaapi.NewAuto(transcode.Options{GOP: 60, QP: 28, CABAC: true}, 1920, 1080)
if err != nil {
	return err
}
defer tc.Discard()
if tc.FallbackReason != nil {
	log.Printf("Using pure Go because VA-API is unavailable (%v)", tc.FallbackReason)
}
```

- **Selection rules**. Linux amd64/arm64 probes VA-API first. RK platforms (such as RK3576) ship no VA-API driver and should use [`rkmpp`](#automatic-hardware-acceleration); calling `vaapi.NewAuto` there fails the probe and falls back to pure Go, never producing fake hardware output. Non-Linux platforms build as stubs that return `ErrUnsupported`, and `NewAuto` uses software directly.
- **Snapshot hardware decoding**. `snapshot.NewH265Decoder` probes RK3576 MPP and then VA-API for an HEVC decoding session during initialization, uses hardware when available, and falls back to pure Go otherwise. `HardwareBackend()` reports `rkmpp`, `vaapi`, or empty, and `FallbackReason()` reports the reason. `NewH265SoftwareDecoder` forces pure Go. The one-shot `DecodeH265JPEG` retries with pure Go if hardware decoding fails. `rkmpp.NewH265Decoder`/`vaapi.NewH265Decoder` also expose direct single-session hardware decoders returning `[]*image.YCbCr` (8-bit 4:2:0).
- **Probe and fallback**. `vaapi.Probe()` scans DRM devices (set `VAAPI_DRM_DEVICE` to pin one), loads `libva.so.2`/`libva-drm.so.2`, checks the HEVC Main VLD decode and H.264 Main encode entry points, and creates and destroys a real session. Probe, device-busy, or initialization failures fall back to pure Go with the reason in `FallbackReason`. Hardware uses the `Options` GOP and fixed QP; software uses the full `transcode.Options`.
- **Verified scope**. Hardware was verified on AMD Renoir (VCN 2.0) with libva 2.23/mesa radeonsi: a 1080p 300-frame hardware transcode produced 8,600,573 B at Y-PSNR 46.652 dB, decoding independently as Main profile (see [PERFORMANCE.md](PERFORMANCE.md)). Intel iHD drivers, 4K, 10-bit, mid-stream resolution changes, and long multi-stream runs are untested.

## Capability matrix

Prefix each path with `github.com/unitedrhino/video/` when importing a package. See [known limitations](#known-limitations) for the tested hardware configurations.

| Package path | Supported formats and operations | Settings and behavior |
|---|---|---|
| [`h264/h264enc`](h264/h264enc) | 8-bit YUV420, Baseline/CAVLC or Main/CABAC | Supports rate control and fixed-row slices. Set `SliceCount` to `2` or `4` for parallel encoding. A positive `GOP` gives viewers joining a live stream periodic IDR frames |
| [`h264/h264dec`](h264/h264dec) | Baseline/CAVLC I/P frames to 8-bit YUV420 | Reuse `StorageT` for one stream. To retain a picture, copy its pixels before decoding the next one |
| [`snapshot`](snapshot) | H.264 Annex-B (Baseline/Main/High, 8-bit 4:2:0, progressive) or H.265 Annex-B (8–16-bit, 4:2:0/4:2:2/4:4:4/monochrome) → JPEG | `DecodeH264JPEG`/`DecodeH265JPEG` for a single keyframe snapshot; `H264Decoder`/`H265Decoder` for continuous decoding in display order. H.265 prefers MPP/VA-API hardware decoding automatically (`HardwareBackend()`/`FallbackReason()` report the choice). `Options` controls JPEG quality, maximum width/height, per-frame block limit, and byte limit |
| [`h265/hevc`](h265/hevc) decode | 8–16 bits, 4:2:0, 4:2:2, 4:4:4, or monochrome. Supports B frames, PCM, lossless coding, scaling lists, and selected range extensions | Supports tiles and wavefront parallelism. Consume pictures in display order, then call `Picture.Release` |
| [`h265/hevc`](h265/hevc) encode | 8–12 bits, intra-only IDR, deblocking, SAO, wavefront parallelism, and lossless PCM | Supply `Y16`, `Cb16`, and `Cr16` planes above 8 bits. `Lossless` ignores `QP` |
| [`h265/heic`](h265/heic) | HEVC-coded HEIF images and sequences, alpha, grid tiles, and color information | `DecodeConfig` reads dimensions and color model only. `DecodeThumbnail` reads an embedded thumbnail. Still image encoding supports 8–12 bits |
| [`h265/transcode`](h265/transcode) | Converts high-bit-depth, 4:2:2, 4:4:4, or monochrome input to 8-bit YUV420 before H.264 encoding | Supports pipelining and asynchronous encoding. Outputs Main when `CABAC` is enabled and the pixel count is at least 1280×720. Otherwise it outputs Baseline. Since v0.3.0 deblocking and P-frame QP mixing are on by default; disable with `DisableDeblock`/`DisablePFrameQPMix` |
| [`h265/rkmpp`](h265/rkmpp) | RK3576 MPP hardware HEVC decoding (`H265Decoder` outputs YCbCr420) and H.264 Main encoding | `Probe` checks availability, `New` requests hardware only, and `NewAuto` selects a backend; `NewH265Decoder` exposes a single-stream hardware decoder. Hardware transcoding uses `GOP` and a fixed `QP` |
| [`h265/vaapi`](h265/vaapi) | Linux VA-API hardware HEVC Main decoding (`H265Decoder` outputs YCbCr420) and H.264 Main encoding through purego, no cgo | `Probe` checks availability, `New` requests hardware only, and `NewAuto` selects a backend with software fallback; `NewH265Decoder` exposes a single-stream hardware decoder. Hardware transcoding uses `GOP` and a fixed `QP`; Linux amd64/arm64 only |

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
- Cross-checks against FFmpeg/dec265 run automatically when those tools are available and skip otherwise; `rkmpp` and `vaapi` hardware tests are skipped by default.
- Deterministic streams, parallel-slice consistency, independent-decode round trips, Tag/Meta, and async harvesting are covered by regression tests.
- Benchmarks nominally use the Go 1.27.5 toolchain (the library `go.mod` is go1.27.4); builds and tests always run with `CGO_ENABLED=0`.

## Known limitations

- **`h264dec`**: Baseline/CAVLC I/P only; no CABAC, B frames, Main/High, or SVC. Extreme fractional MVs at frame edges beyond the padding safety margin may differ by edge pixels.
- **`snapshot`**: H.264 decoding supports progressive 8-bit 4:2:0 Baseline/Main/High only; field/MBAFF, 10-bit, and other chroma formats return errors. H.265 pure Go uses `h265/hevc`, supporting 8–16-bit and multiple chroma formats, but samples above 8 bits are shifted down and non-4:2:0 chroma is converted to 4:2:0 with nearest sampling. H.265 hardware decoding only accepts 8-bit 4:2:0 streams supported by the backend and returns errors otherwise (one-shot snapshots retry in pure Go; streaming callers must switch to `NewH265SoftwareDecoder` or restart from a new keyframe). It does not convert input color ranges, uses nearest-neighbor downscaling, does not parse RTP or containers, and does not match FFmpeg's broad tolerance for corrupt streams.
- **`h264enc`**: I/P frames only; no B frames, High profile, or SVC. `CABAC` is the optional Main profile path.
- **`hevc` encoder**: intra-only IDR with no inter prediction; known upstream limitations for high-bit-depth/chroma combinations are documented in `h265/doc.go`.
- **`rkmpp`** hardware testing covers Linux ARM64, RK3576, MPP 1.3.9, 1080p30, 8-bit 4:2:0 and fixed QP. The host must supply the MPP shared library (such as `librockchip_mpp.so.1`) and access to device nodes including `/dev/mpp_service`. Other RK models, 4K, 10-bit, 4:2:2/4:4:4 and dynamic resolution are outside the supported scope. Native crashes or permanent hangs cannot trigger an in-process fallback.
- **`vaapi`** hardware testing covers Linux x86_64, AMD Renoir (VCN 2.0), libva 2.23, 1080p30, 8-bit 4:2:0, HEVC Main VLD + H.264 Main EncSlice, fixed QP. The host must supply `libva.so.2`/`libva-drm.so.2` and access to a DRM render node. Intel iHD drivers, 4K, 10-bit, Main10, mid-stream resolution changes and long multi-stream runs are untested. Non-Linux platforms build as stubs that report no support.
- **Pure-Go performance**: throughput depends on the target CPU and `Options`; benchmark on the target device and tune `CABAC`, `SliceCount`, `EncodeSpeed`, and `AsyncEncode` for real-time 1080p workloads. The v0.3.0 default deblocking costs a small CPU increment; see [PERFORMANCE.md](PERFORMANCE.md).

## Dependencies and acknowledgements

- [ebitengine/purego](https://github.com/ebitengine/purego) (Apache-2.0) — pure-Go dynamic library binding for `rkmpp` and `vaapi`
- [golang.org/x/sys](https://pkg.go.dev/golang.org/x/sys) (BSD-3-Clause) — CPU feature detection
- [gen2brain/h265](https://github.com/gen2brain/h265) (MIT) — upstream for `h265/hevc` and `h265/heic`; decoder ports from [rust_h265](https://github.com/roticv/rust_h265) and [oxideav-h265](https://github.com/OxideAV/oxideav-h265)
- [lieff/minih264](https://github.com/lieff/minih264) (CC0) — base for `h264/h264enc`
- [oneam/h264bsd](https://github.com/oneam/h264bsd) / AOSP (Apache-2.0) — base for `h264/h264dec`
- [go-avkit/h264](https://github.com/go-avkit/h264) (BSD-3-Clause; decoder derived from [oops1/go.264](https://github.com/oops1/go.264) v1.12.0 under BSD-2-Clause) and its dependencies [go-avkit/bitstream](https://github.com/go-avkit/bitstream), [go-videodsp/kernels](https://github.com/go-videodsp/kernels) (BSD-3-Clause) — H.264 decoding for `snapshot`
- [shibukawa/hwmediacodec](https://github.com/shibukawa/hwmediacodec) (Apache-2.0, trimmed sources, see [NOTICE](h265/vaapi/NOTICE.md)) — base for the `h265/vaapi` engine
- Rockchip MPP, libva/libva-drm — runtime shared libraries for hardware transcoding (not bundled)

## License

Top-level code is licensed under [Apache-2.0](LICENSE). Subdirectories retain their upstream licenses and notices:

- `h265/`: [MIT](h265/LICENSE), retaining gen2brain/h265, rust_h265, oxideav-h265 and other upstream notices; see [h265/README-upstream.md](h265/README-upstream.md). `h265/vaapi/internal/hwva` is trimmed from [hwmediacodec](https://github.com/shibukawa/hwmediacodec) under [Apache-2.0](h265/vaapi/LICENSE-hwmediacodec) with its own [NOTICE](h265/vaapi/NOTICE.md)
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
