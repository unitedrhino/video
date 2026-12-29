# video

<p align="center">
  <a href="README.md">简体中文</a> | <a href="README_en.md">English</a>
</p>

**纯 Go 视频库，支持 H.265 → H.264 实时转码、H.264 与 H.265 编解码、H.264 转 JPEG 截图、HEIC 图像处理，以及 RK3576 MPP 与 Linux VA-API 硬件加速。**

`video` 从联犀物联网平台的 `share` 模块独立出来，可以直接嵌入 Go 服务或边缘网关。支持 `CGO_ENABLED=0` 构建，全程无 cgo、无需启动 FFmpeg 进程。启用硬件加速时由系统提供 Rockchip MPP 或 libva 共享库和设备访问权限。

[功能说明](#功能说明) · [快速上手](#快速上手) · [自动硬件加速](#自动硬件加速) · [FFmpeg 性能对照](PERFORMANCE.md) · [能力矩阵](#能力矩阵)

## 功能说明

如果摄像头输出 H.265、播放端只支持 H.264，用 `transcode.New` 做软件转码。希望同一程序在 RK3576 上优先使用 MPP 硬件，选 `rkmpp.NewAuto`；在 x86_64/ARM64 Linux 上优先使用 VA-API 硬件，选 `vaapi.NewAuto`。如果只需要取画面做分析，直接解码即可。

| 使用场景 | 输入 → 输出 | Go 调用入口 | 使用要点 |
|---|---|---|---|
| 兼容 H.264 播放端 | H.265 Annex-B → H.264 Annex-B | [`transcode.New`](h265/transcode) + `Feed` | 可接收含 B 帧的 HEVC，输出 I/P 帧。结束时用 `Flush` 取回尾帧 |
| 关联每帧的时间戳 | 一幅 HEVC 图像及标签 → 带原标签的 H.264 帧 | [`FeedTagged` / `FeedAU`](h265/transcode/transcode.go) | 一次提交一幅图像。帧重排序后，调用方按 `Tag` 找回时间戳 |
| 在 RK3576 上加速转码 | H.265 → MPP 硬解、硬编 → H.264 | [`rkmpp.NewAuto`](h265/rkmpp/auto.go) | Linux ARM64。探测或按已知宽高预分配失败时回退纯 Go，运行中错误由调用方处理 |
| 在 VA-API 设备上加速转码 | H.265 → VA-API 硬解、硬编 → H.264 | [`vaapi.NewAuto`](h265/vaapi/vaapi.go) | Linux x86_64/ARM64。探测 HEVC Main VLD 解码与 H.264 Main 编码会话，失败时回退纯 Go |
| 从 H.264 取画面 | H.264 Annex-B → 8 位 YUV420 | [`h264dec.H264bsdDecodeInternal`](h264/h264dec) | 仅支持 Baseline/CAVLC 的 I/P 帧，无法解码 Main/CABAC |
| 从 H.264 关键帧生成 JPEG 截图 | H.264 Annex-B → JPEG | [`snapshot.DecodeH264JPEG`](snapshot/h264.go) / [`snapshot.NewH264Decoder`](snapshot/h264.go) | 支持 Baseline/Main/High、8 位 4:2:0、逐行。单帧和 [`NewH264AccessUnitDecoder`](snapshot/avc.go) 自动尝试 MPP 与 VA-API，任意分块输入使用纯 Go `NewH264Decoder` |
| 从 H.265 关键帧生成 JPEG 截图 | H.265 Annex-B → JPEG | [`snapshot.DecodeH265JPEG`](snapshot/h265.go) / [`snapshot.NewH265Decoder`](snapshot/h265.go) | 自动优先 RK3576 MPP / VA-API 硬件 HEVC 解码，失败回退纯 Go；纯 Go 支持 8–16 位及 4:2:0/4:2:2/4:4:4/单色输入并转为 8 位 4:2:0。可按最大宽高等比缩放并限制 JPEG 字节数；连续流复用 `H265Decoder` |
| 把原始画面编码为 H.264 | 8 位 YUV420 → H.264 Annex-B | [`h264enc.NewEncoder`](h264/h264enc) + `EncodeFrame` | 默认 Baseline/CAVLC，可选 Main/CABAC。输出 I/P 帧 |
| 从 H.265 取画面 | HEVC NAL 单元 → 按显示顺序排列的 `hevc.Picture` | [`hevc.Decoder.DecodeNAL`](h265/hevc/decoder.go) | 支持 8–16 位输入。流结束时用 `Flush` 排出重排序缓冲中的画面 |
| 生成可独立解码的 H.265 帧 | `hevc.Frame` → HEVC NAL 单元 | [`hevc.NewEncoder`](h265/hevc/encoder.go) + `Encode` | 仅做帧内编码，每幅图像都是独立的 IDR 帧 |
| 转换 H.265 码流格式 | 起始码或长度前缀 → NAL 单元 → Annex-B | [`SplitAnnexB` / `SplitHVCC` / `MarshalAnnexB`](h265/hevc/nal.go) | 无需重编码。长度前缀的字节数由调用方提供 |
| 读取 HEIC 图片或序列 | HEIC → Go 图像或带帧时长的图像序列 | [`heic.Decode` / `DecodeAll`](h265/heic/heic.go) | `Decode` 只取首帧。可单独读取尺寸、已有缩略图和 Exif/XMP |
| 保存 HEIC 图片 | `image.Image` → 单张 HEIC | [`heic.Encode`](h265/heic/encode.go) | 支持透明通道、分块、质量设置和写入 Exif/XMP。仅编码静态图片 |

### 联犀中的用法

- **预览摄像头画面**时，`avsvr` 为需要 H.264 的客户端转码。若硬件后端在运行中报错，服务释放旧实例，从下一个带参数集的完整随机访问帧开始软件转码。
- **从视频通话或摄像头画面抽帧**时，可直接调用 `snapshot` 把 H.264 或 H.265 Annex-B 解码为 JPEG。录像低帧率采样可用 `SetFrameFilter` 按显示顺序选择输出帧。回调返回 `false` 时跳过 JPEG 编码，解码器继续维护参考帧。`Flush` 排空的尾帧也经过筛选。

表中的 **Annex-B** 是用起始码分隔 NAL 单元的视频裸流。处理 RTSP 或 MP4 输入时，应用需先从 RTP 包或容器中提取视频数据，再交给编解码器。应用负责输出封装和音视频同步，音频编解码、重采样和时间戳处理可搭配 [unitedrhino/audio](https://github.com/unitedrhino/audio)。

## H.265 → H.264 性能实测与 FFmpeg 对比

**v0.3.0 四轮复测**在同一台 x86-64 KVM（Xeon Gold 6240R，任务固定 4 个逻辑 CPU）上用同轮交替中位对比 FFmpeg 7.1.6 单进程单线程 libx264（`veryfast`/`zerolatency`，四路与 720p CRF 23.5，长片真实素材校准 CRF 27.5）。Go 为 Go 1.27.5、`GOEXPERIMENT=simd`、`GOAMD64=v1`、`CGO_ENABLED=0`、`-pgo=off`、`GOMAXPROCS=4`，无 FFmpeg/libx264/厂商动态库调用。

| 场景 | Go CPU / FFmpeg | Go wall / FFmpeg | Go PSS / FFmpeg | 输出大小差 | Y-PSNR 差 |
|---|---:|---:|---:|---:|---:|
| 四路 1080p30，300 帧合成片 | 1.025×（43.11 s / 42.07 s） | 1.022×（10.94 s / 10.71 s） | 0.638×（199.8 / 313.1 MiB） | +2.35% | −0.349 dB |
| 单路 720p，300 帧 | 1.007×（4.50 s / 4.46 s） | 0.616×（2.77 s / 4.49 s） | 0.439×（30.5 / 69.6 MiB） | −1.05% | −0.395 dB |
| 单路 1080p30，18,000 帧真实素材 | 0.934×（478.02 s / 511.89 s） | 0.629×（323.40 s / 513.76 s） | 0.895×（85.5 / 95.5 MiB） | −0.64% | +0.028 dB |

四路与长片输出均独立解码为 H.264 Main、1920×1080、yuv420p，帧数完整且 Go 各轮输出逐字节一致。单路 720p 与 18,000 帧长片使用流式 `examples/transcode`，不会把整段输入和全部输出缓存在内存。实时 RTSP 600 秒文件源经隔离 ZLM 四轮同样达标：Go CPU 为 FFmpeg 的 0.985×、wall 中位 603.12 s（≤源时长×1.05）、峰值 PSS 为 0.795×，四轮各收齐 18,000 帧并独立解码无错误（源为文件而非真实摄像头）。四轮逐项范围、PSNR 日志、VA-API 硬件实测与复现步骤见 [PERFORMANCE.md](PERFORMANCE.md)。

**历史基线（v0.2.0）**：迁出前独立库 720p 300 帧为 Go 6.412 秒 CPU / 3.856 秒 wall / 39,398 KiB RSS，FFmpeg/libx264 CRF 23.5 为 5.520 秒 / 2.654 秒 / 139,490 KiB；四路 1080p30 为 Go 70.55 秒 CPU / 23.10 秒 wall / 212.4 MiB PSS，FFmpeg 调库 44.65 秒 / 13.36 秒 / 320.6 MiB。v0.3.0 四路 CPU 相对该基线降低约 38.9%，实际耗时降低约 52.6%。历史 RK3576 MPP 短测与编号记录保留在 PERFORMANCE.md。

[查看完整压测、独立库复测和复现步骤](PERFORMANCE.md) · [查看自动硬件选择示例](#自动硬件加速)

## 快速上手

使用 Go 1.27.4 或更高版本，在自己的项目里按[包路径](#能力矩阵)安装。纯 Go 转码用 `go get github.com/unitedrhino/video/h265/transcode@v0.3.0`，自动选择硬件用 `go get github.com/unitedrhino/video/h265/rkmpp@v0.3.0` 或 `go get github.com/unitedrhino/video/h265/vaapi@v0.3.0`。在代码中导入所需的包后，运行 `go mod tidy`。

想先看转码结果，可以在本仓库根目录运行下面的[短文件示例](examples/transcode/main.go)。它用纯 Go 按 NAL 边界流式读取输入并即时写出 1280×720 的 H.264 裸流，长文件也不会在内存中累积整段输入或输出。

```bash
out=$(mktemp -d)
CGO_ENABLED=0 go run ./examples/transcode < h265/hevc/testdata/realworld_720p.h265 > "$out/sample.h264"
echo "$out/sample.h264"
```

**怎样确认最后一帧也转出来了？** 这段测试图有 10 帧，左上角的帧号从 0 到 9。示例按分块边界 `Feed`，短样本会在流结束时先返回 9 帧，随后 `Flush` 再返回 1 帧。其他码流的尾帧数量可能不同。写出全部结果后，用支持 H.264 Main 的解码器查看，或用可选的 `ffprobe` 核对。下面的命令应输出 `h264,Main,1280,720,10`。

```bash
ffprobe -v error -select_streams v:0 -count_frames \
  -show_entries stream=codec_name,profile,width,height,nb_read_frames \
  -of csv=p=0 "$out/sample.h264"
```

### H.265 解码与编码

```go
import (
	"github.com/unitedrhino/video/h265/hevc"
)

// 按显示顺序使用图像，处理完再释放各平面。
consume := func(pics []*hevc.Picture) {
	for _, p := range pics {
		// 在这里读取 p.Y、p.Cb、p.Cr。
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
consume(d.Flush()) // 仅在码流结束时排出重排序缓冲中的尾帧。

// intra-only HEVC 编码（每个访问单元为独立 IDR）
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

### HEIC 图像编解码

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

### H.264 编码与解码

这个示例使用 Baseline/CAVLC，编码结果可直接交给 `h264dec`。宽和高都必须是偶数。任一尺寸无法被 16 整除时（例如 1080 行），需要设置 `ConstInputFlag: 1`。接收端支持 Main 时可开启 `CABAC: true`。`EncodeFrame` 复用输出缓冲区，需保留码流时请在编码下一帧前复制。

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

// 同一路流连续解码时，复用 storage 和 picID。
var storage h264dec.StorageT
h264dec.H264bsdInit(&storage, 1)
var picID uint32
for pos := 0; pos < len(au); {
	status, consumed := h264dec.H264bsdDecodeInternal(&storage, au[pos:], picID)
	switch status {
	case h264dec.H264BSD_PIC_RDY:
		yuv := storage.CurrImage[0].Data // 在解码下一幅图之前读取或复制。
		_ = yuv
		picID++
	case h264dec.H264BSD_HDRS_RDY, h264dec.H264BSD_RDY:
	default:
		return fmt.Errorf("H.264 解码在字节 %d 处失败，状态码 %d", pos, status)
	}
	// HDRS_RDY 或 PIC_RDY 返回 0 字节时，需要重新提交当前 NAL。
	pos += int(consumed)
}
```

### H.265→H.264 转码

```go
import "github.com/unitedrhino/video/h265/transcode"

t := transcode.New(transcode.Options{
	GOP: 50, QP: 26, CABAC: true, SliceCount: 4,
	EncodeSpeed: 6,
})
defer t.Close()

out, err := t.Feed(annexBHEVC) // 返回本次产出的 H.264 访问单元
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

直播时每路流使用一个实例，按顺序提交数据。一个访问单元（AU）通常包含组成一幅图像的多个 NAL 单元。

- 要**逐帧关联时间戳**，用 `FeedTagged` 提交 Annex-B 字节，或用 `FeedAU` 提交已拆分的 NAL 单元。每幅图像使用唯一的 `Tag`。一次 `FeedTagged` 提交多幅图像会共享同一标签。`FeedAU` 还可通过首个切片的 `Opaque` 传入自定义信息，在输出的 `Meta` 中取回。
- 含 B 帧的码流可能要等到后续输入才有画面。启用**异步编码** `AsyncEncode` 时，最多有一幅图像正在编码。开启 `NotifyCompletion` 后，可在 `AsyncCompletion` 通知到达时调用 `TryReapTagged` 取回结果。
- **流结束时**，用 `FlushTagged` 取回带标签的尾帧，再检查 `Err`。排空后如需处理新流，请创建新实例。

#### v0.3.0 默认行为变化与兼容性

从 v0.3.0 起，`Options` 的默认输出码流与 v0.2.0 **不同**，升级后用相同参数编码的产物不能逐字节复现旧版本：

- **环路去块默认开启**。`Options.Deblock bool` 改为 `DisableDeblock bool`：零值在所有速度档启用修复时序后的 H.264 环路去块滤波，提升重建参考帧质量与码率效率；置 `DisableDeblock: true` 可恢复 v0.2.0 速度档 8/10 不去块的历史行为。
- **P 帧量化混合默认开启**。`CABAC` 且 `QPInter` 高于 `QP` 时，每 4 个 P 帧的首帧使用 `QPInter-1` 编码，以约 1~2% 码率增量换取更接近 FFmpeg 同码率的画质；置 `DisablePFrameQPMix: true` 可固定所有 P 帧使用 `QPInter`。
- **直接调用 `h264enc` 的接口不变**：`RunParam.Deblock` 仍为原有 bool 语义（显式启用去块）。

画质对照（与 FFmpeg/libx264 比较输出大小与亮度 PSNR）：1080p testsrc2×300 帧 10,173,757 B/47.170 dB（FFmpeg 9,939,679 B/47.520 dB，+2.35%/−0.349 dB）；720p×300 帧 4,979,379 B/45.898 dB（5,031,982 B/46.292 dB，−1.05%/−0.395 dB）；真实素材 1,800 帧 11,015,030 B/47.336 dB（FFmpeg 11,110,029 B/47.316 dB，−0.86%/+0.020 dB）；完整 18,000 帧 110,580,915 B/47.347 dB（111,293,735 B/47.319 dB，−0.64%/+0.028 dB）。输出大小差均在 ±5% 内、PSNR 差均在 0.5 dB 内。

### 自动硬件加速

从 `v0.2.0` 起，用 `rkmpp.NewAuto` 即可自动选择硬件或软件。传入流的实际显示宽高，让转码器在接收首帧前验证本路会话。`transcode.New` 始终使用纯 Go，`rkmpp.New` 始终请求硬件。

```go
import (
	"log"

	"github.com/unitedrhino/video/h265/hevc"
	"github.com/unitedrhino/video/h265/rkmpp"
	"github.com/unitedrhino/video/h265/transcode"
)

// 输入为一段 1080p HEVC，每个元素是一个完整访问单元，首个关键帧带 VPS/SPS/PPS。
func convert(aus [][]hevc.NALUnit, emit func([]transcode.TaggedAU) error) error {
	tc, err := rkmpp.NewAuto(transcode.Options{GOP: 60, QP: 28, CABAC: true}, 1920, 1080)
	if err != nil {
		return err
	}
	defer tc.Discard()
	if tc.FallbackReason != nil {
		log.Printf("使用纯 Go，MPP 不可用的原因为 %v", tc.FallbackReason)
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

- **识别设备**。Linux ARM64 默认读取 `/proc/device-tree/model`。仅在已确认是 RK3576 且容器无法读取设备树时才需设置 `RKMPP_SOC=RK3576`。这项声明不会跳过动态库、接口或真实编解码会话检查。其他型号和平台走软件。
- **诊断选择**。`tc.FallbackReason == nil` 表示选中了 MPP。`rkmpp.Probe()` 可单独查询型号、动态库路径和 SHA-256。进程缓存首次探测结果，指纹仅供诊断。MPP 使用 GOP 和固定 QP，软件路径使用完整的 `transcode.Options`。
- **交付与恢复**。每幅在途图片使用唯一标签，输出可能延迟或为空。宽高均为 `0` 时，初始化延迟到输入阶段。此时出现的初始化错误及运行中错误由调用方处理。直播服务应释放旧实例，从下一个带参数集的完整随机访问帧用 `transcode.New` 恢复。联犀 `avsvr` 已在 Worker 内处理这一过程。

### VA-API 自动硬件加速（v0.3.0）

`vaapi.NewAuto` 在 Linux x86_64/ARM64 上通过标准 VA-API（libva + DRM render node）自动选择硬件或软件，接口形态与 `rkmpp` 一致（`Probe`/`New`/`NewAuto`/`Transcoder`/`Stream`/`FallbackReason`），同样无 cgo：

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
	log.Printf("使用纯 Go，VA-API 不可用的原因为 %v", tc.FallbackReason)
}
```

- **H.264 截图硬解**。`snapshot.DecodeH264JPEG` 可直接传入带 SPS、PPS 的完整关键帧，硬件失败时重试软件。已完成 RTP 组帧或 MP4 解封装的连续流可使用 `d := snapshot.NewH264AccessUnitDecoder(opts)`，每次 `Decode` 传入一个完整 Annex-B 访问单元，允许一帧多个切片。用 `HardwareBackend()` 和 `FallbackReason()` 查看选择结果。硬件可能延迟出图，结束时调用 `Flush()` 排空，始终调用 `Close()` 释放会话。如果硬解中途报错，使用 `snapshot.NewH264Decoder(opts)` 从带参数集的关键帧重新解码。任意分块和每帧都需立即排空的实时输入可直接用这个软件构造函数。硬解加速视频解码，缩放和 JPEG 编码在 CPU 执行。
- **H.265 截图硬解**。`snapshot.NewH265Decoder` 会在初始化时依次探测 RK3576 MPP 与 VA-API 的 HEVC 解码会话，选中后直接输出 JPEG；两者均不可用或创建失败时回退纯 Go。可用 `HardwareBackend()` 查看后端名称（`rkmpp`/`vaapi`/空）、`FallbackReason()` 查看回退原因；`NewH265SoftwareDecoder` 可强制纯 Go。单帧 `DecodeH265JPEG` 在硬件解码失败时会用纯 Go 重试同一访问单元。`rkmpp.NewH265Decoder`/`vaapi.NewH265Decoder` 也提供直接输出 `[]*image.YCbCr`（8 位 4:2:0）的单路硬件解码接口。
- **默认选择规则**。x86_64/ARM64 Linux 优先探测 VA-API；RK 平台（如 RK3576）没有 VA-API 驱动，应使用 [`rkmpp`](#自动硬件加速)——即使误调 `vaapi.NewAuto`，探测也会失败并回退纯 Go，不会产生假硬件输出。非 Linux 平台为明确返回 `ErrUnsupported` 的 stub，`NewAuto` 直接走软件。
- **探测与回退**。`vaapi.Probe()` 扫描 DRM 设备（可用 `VAAPI_DRM_DEVICE` 显式指定）、加载 `libva.so.2`/`libva-drm.so.2`、查询 HEVC Main VLD 解码与 H.264 Main 编码入口，并真实创建销毁一次会话。探测失败、设备繁忙或初始化失败都会回退纯 Go，`FallbackReason` 保留原因。硬件路径使用 `Options` 的 GOP 和固定 QP，软件路径使用完整 `transcode.Options`。
- **已验证范围**。真机验证为 AMD Renoir（VCN 2.0）+ libva 2.23/mesa radeonsi 的 1080p 300 帧硬件转码，输出 8,600,573 B、Y-PSNR 46.652 dB，Main profile 300 帧独立解码通过（数据见 [PERFORMANCE.md](PERFORMANCE.md)）。Intel iHD 驱动、4K、10-bit、动态分辨率中途变更等场景未实测。

## 能力矩阵

导入路径以 `github.com/unitedrhino/video/` 开头。下表列出各包的格式支持和关键参数，硬件实测范围见[已知限制](#已知限制)。

| 包路径 | 格式与处理能力 | 关键参数与行为 |
|---|---|---|
| [`h264/h264enc`](h264/h264enc) | 8 位 YUV420，Baseline/CAVLC 或 Main/CABAC | 支持码率控制和固定行分片。`SliceCount` 设为 `2` 或 `4` 可并行编码。直播建议设置正数 `GOP`，以便中途加入的客户端等到下一帧 IDR |
| [`h264/h264dec`](h264/h264dec) | Baseline/CAVLC 的 I/P 帧，输出 8 位 YUV420 | 同一路流复用 `StorageT`。需保留画面时，在解码下一幅图像前复制像素数据 |
| [`snapshot`](snapshot) | H.264 Annex-B（Baseline/Main/High、8 位 4:2:0、逐行）或 H.265 Annex-B（8–16 位、4:2:0/4:2:2/4:4:4/单色）→ JPEG | `DecodeH264JPEG`/`DecodeH265JPEG` 单帧关键帧截图；`H264Decoder`/`H265Decoder` 连续解码并输出显示顺序 JPEG，H.264 完整访问单元使用 `NewH264AccessUnitDecoder`，与 H.265 一样自动优先 MPP/VA-API 硬件解码（`HardwareBackend()`/`FallbackReason()` 可诊断）。`Options` 控制 JPEG 质量、最大宽高、单帧块数上限和字节上限 |
| [`h265/hevc`](h265/hevc) 解码 | 8–16 位，4:2:0、4:2:2、4:4:4 或单色。支持 B 帧、PCM、无损、缩放列表和部分范围扩展 | 支持 tiles 和波前并行。按显示顺序使用图像，读完后调用 `Picture.Release` |
| [`h265/hevc`](h265/hevc) 编码 | 8–12 位，帧内 IDR，支持去块滤波、SAO、波前并行和 PCM 无损 | 高于 8 位时使用 `Y16`、`Cb16`、`Cr16` 平面。启用 `Lossless` 时忽略 `QP` |
| [`h265/heic`](h265/heic) | HEVC 编码的 HEIF 图片和序列，支持透明通道、网格分块和色彩信息 | `DecodeConfig` 仅读尺寸和颜色模型，`DecodeThumbnail` 读取内嵌缩略图。静态图片编码支持 8–12 位 |
| [`h265/transcode`](h265/transcode) | 将高位深、4:2:2、4:4:4 或单色输入转为 8 位 YUV420，再编码为 H.264 | 可选流水线和异步编码。开启 `CABAC` 且画面像素数达到 1280×720 时输出 Main，否则输出 Baseline。v0.3.0 起默认开启去块与 P 帧量化混合，可用 `DisableDeblock`/`DisablePFrameQPMix` 关闭 |
| [`h265/rkmpp`](h265/rkmpp) | RK3576 MPP 硬解 HEVC（`H265Decoder` 输出 YCbCr420）、硬编 H.264 Main | `Probe` 检查可用性，`New` 固定硬件，`NewAuto` 自动选择；`NewH265Decoder` 提供单路硬件解码。硬件转码使用 `GOP` 和固定 `QP` |
| [`h265/vaapi`](h265/vaapi) | Linux VA-API 硬解 HEVC Main（`H265Decoder` 输出 YCbCr420）、硬编 H.264 Main，purego 无 cgo | `Probe` 检查可用性，`New` 固定硬件，`NewAuto` 自动选择并回退软件；`NewH265Decoder` 提供单路硬件解码。硬件转码使用 `GOP` 和固定 `QP`；仅 Linux amd64/arm64 |

**SIMD 加速**覆盖 `h264enc` 的 amd64 和 arm64 路径，以及 `hevc` 的 amd64（AVX2/AVX-512，含 SAO 与运动补偿）、arm64（NEON）和 riscv64（RVV，`GORISCV64=rva23u64`）路径。使用 `-tags noasm` 可切换到标量实现。

**HEVC 解码器**通过了 JCT-VC HEVC v1 一致性套件的逐字节比对。遇到不支持的跨分量预测、RDPCM 或 CABAC 旁路对齐等工具时会返回错误。详见[包说明](h265/doc.go)和[上游文档](h265/README-upstream.md)。

## 验证与构建

```bash
# 默认构建（含可用汇编路径）
CGO_ENABLED=0 go test -p 4 ./... -count=1

# 纯 Go 标量回退
CGO_ENABLED=0 go test -tags noasm -p 4 ./... -count=1

# 交叉编译
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build ./...
CGO_ENABLED=0 GOOS=linux GOARCH=riscv64 go build ./...
```

- `h265/hevc/testdata` 内置 JCT-VC 一致性套件与回归流，`h265/heic/testdata` 内置 HEIC 解码素材；测试不依赖外网。
- 与 FFmpeg/dec265 的交叉仲裁测试在工具可用时自动执行，缺失时跳过；`rkmpp` 与 `vaapi` 硬件测试默认跳过。
- `h264enc`/`h265/transcode` 的码流确定性、并行 slice 一致性、独立解码回环、Tag/Meta 与异步收割均有回归覆盖。
- 基准测试标称使用 Go 1.27.5 工具链（库 `go.mod` 为 go1.27.4）；构建与测试全程 `CGO_ENABLED=0`。

## 已知限制

- **`h264dec`**：仅 Baseline/CAVLC、I/P 帧，不支持 CABAC、B 帧、Main/High、SVC；帧边缘极端分数 MV 超出安全余量时可能产生边缘像素差异。
- **`snapshot`**：H.264 解码仅支持 8 位 4:2:0 逐行、Baseline/Main/High，场编码/MBAFF、10 位和其他色度格式会返回错误；H.265 纯 Go 通过 `h265/hevc` 支持 8–16 位及多种色度，高于 8 位右移截为 8 位，非 4:2:0 按最近邻转换为 4:2:0；H.265 硬件解码仅支持对应后端可解的 8 位 4:2:0 码流，不兼容时会返回错误（单帧入口自动回退纯 Go，连续入口需调用方改用 `NewH265SoftwareDecoder` 或从新关键帧重建）。不做输入色彩范围转换，等比缩小使用最近邻采样；不解析 RTP/容器，也不具备 FFmpeg 对异常流的广泛容错能力。
- **`h264enc`**：仅 I/P 帧，不含 B 帧、High profile、SVC；`CABAC` 为 Main profile 可选路径。
- **`hevc` 编码器**：仅 intra-only IDR，不做帧间预测；高位深/色度组合的已知上游限制见 `h265/doc.go`。
- **`rkmpp`** 的硬件实测范围为 Linux ARM64、RK3576、MPP 1.3.9、1080p30、8-bit 4:2:0、固定 QP。系统须提供 MPP 共享库（如 `librockchip_mpp.so.1`）并允许访问 `/dev/mpp_service` 等设备节点。其他 RK 型号、4K、10-bit、4:2:2/4:4:4 和动态分辨率均不在支持范围内。原生库崩溃或永久阻塞无法在进程内自动恢复。
- **`vaapi`** 的硬件实测范围为 Linux x86_64、AMD Renoir（VCN 2.0）、libva 2.23、1080p30、8-bit 4:2:0、HEVC Main VLD + H.264 Main EncSlice、固定 QP。系统须提供 `libva.so.2`/`libva-drm.so.2` 和 DRM render node 访问权限。Intel iHD 驱动、4K、10-bit、Main10、动态分辨率中途变更与长时间多路并发未实测。非 Linux 平台构建通过 stub 明确不支持。
- **纯 Go 性能**：`h265/transcode` 的吞吐取决于目标 CPU 与 `Options`；实时 1080p 场景请按目标设备实测选择 `CABAC`/`SliceCount`/`EncodeSpeed`/`AsyncEncode` 等参数。v0.3.0 默认去块会带来小幅 CPU 增量，实测见 [PERFORMANCE.md](PERFORMANCE.md)。

## 依赖与致谢

- [ebitengine/purego](https://github.com/ebitengine/purego)（Apache-2.0）— `rkmpp`、`vaapi` 纯 Go 动态库绑定
- [golang.org/x/sys](https://pkg.go.dev/golang.org/x/sys)（BSD-3-Clause）— CPU 特性检测
- [gen2brain/h265](https://github.com/gen2brain/h265)（MIT）— `h265/hevc`、`h265/heic` 上游实现；解码器源自 [rust_h265](https://github.com/roticv/rust_h265) 与 [oxideav-h265](https://github.com/OxideAV/oxideav-h265) 的纯 Go 移植
- [lieff/minih264](https://github.com/lieff/minih264)（CC0）— `h264/h264enc` 基础实现
- [oneam/h264bsd](https://github.com/oneam/h264bsd) / AOSP（Apache-2.0）— `h264/h264dec` 基础实现
- [go-avkit/h264](https://github.com/go-avkit/h264)（BSD-3-Clause；解码核心来自 [oops1/go.264](https://github.com/oops1/go.264) v1.12.0，BSD-2-Clause）及其依赖 [go-avkit/bitstream](https://github.com/go-avkit/bitstream)、[go-videodsp/kernels](https://github.com/go-videodsp/kernels)（BSD-3-Clause）— `snapshot` H.264 解码
- [shibukawa/hwmediacodec](https://github.com/shibukawa/hwmediacodec)（Apache-2.0，源码裁剪，见 [NOTICE](h265/vaapi/NOTICE.md)）— `h265/vaapi` VA-API 引擎基础
- Rockchip MPP、libva/libva-drm — 硬件转码运行时动态库（不在本仓库分发）

## 许可

本仓库顶层代码采用 [Apache-2.0](LICENSE)。各子目录保留其上游许可与版权声明：

- `h265/`：[MIT](h265/LICENSE)，保留 gen2brain/h265、rust_h265、oxideav-h265 等上游版权声明，详见 [h265/README-upstream.md](h265/README-upstream.md)。`h265/vaapi/internal/hwva` 裁剪自 [hwmediacodec](https://github.com/shibukawa/hwmediacodec)（[Apache-2.0](h265/vaapi/LICENSE-hwmediacodec)，含独立 [NOTICE](h265/vaapi/NOTICE.md)）
- `h264/`：解码器继承 AOSP/h264bsd [Apache-2.0](h264/LICENSE-APACHE-2.0.md)，编码器继承 minih264 [CC0](h264/LICENSE-CC0)

> HEVC 受多项专利池及独立权利人专利保护。本软件仅提供编解码实现，不授予任何 HEVC 专利许可；分发或使用前请自行评估所需的专利许可。

## 社区与共建

欢迎通过任意方式参与共建：

- 提 Issue / PR：本仓库
- ⭐ 欢迎 Star 我们的物联网平台 [unitedrhino/things](https://github.com/unitedrhino/things)——联犀，**AI · 物联网 · SaaS 开发底座**：快速接入设备，用你熟悉的 AI（Skills / CLI）接入与调试设备，结合设备数据与业务工具构建自己的 AI 应用，再扩展为面向客户的 SaaS、行业应用与智能终端；基础版永久免费，支持私有部署。官网：[unitedrhino.com](https://www.unitedrhino.com/zh-CN)
- 🎵 音视频联动：配套音频库 [unitedrhino/audio](https://github.com/unitedrhino/audio)——纯 Go 音频编解码与流式转码（G.711/G.722/G.726/LPCM/Opus/AAC-LC/LATM）；同组织还有文档解析 [unitedrhino/docling](https://github.com/unitedrhino/docling) 与 CAD 解析 [unitedrhino/go-cad](https://github.com/unitedrhino/go-cad)
- 扫码关注公众号「云物通科技」，获取版本更新与音视频编解码实践分享，一起共建：

<p align="center">
  <img src="assets/wechat-official-account.jpg" alt="微信公众号二维码" width="200"/>
</p>
