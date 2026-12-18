# video

<p align="center">
  <a href="README.md">简体中文</a> | <a href="README_en.md">English</a>
</p>

**纯 Go 的 H.264/H.265 视频编解码与 H.265→H.264 转码库——零 cgo、零外部进程，支持 HEVC/H.264/HEIC、RK3576 MPP 硬件加速与 amd64/arm64/riscv64 SIMD。**

## video 是什么

`video` 汇集联犀物联网平台音视频链路使用的视频编解码与转码能力：纯 Go 的 H.264 编解码、H.265/HEVC 编解码、HEIC 图像编解码、H.265→H.264 流式转码，以及 Rockchip MPP 硬件转码后端。

本仓库由联犀 `share` 模块中的 `h264`、`h265` 迁出独立维护，代码保持纯 Go、`CGO_ENABLED=0` 可构建，可直接嵌入边缘网关、媒体服务与任意 Go 服务，无需 Python/FFmpeg 等外部编码进程。联犀物联网平台 `avsvr` 的实时 H.265→H.264 兼容转码与 `imsvr` 的视觉采样链路即使用同一套实现。

## 特色

- 🎞️ **纯 Go H.264 编解码**：编码器支持 Baseline/CAVLC 与可选 Main/CABAC、I/P 帧、固定行 slice 并行及 amd64/arm64 汇编加速；解码器完整移植 h264bsd Baseline/CAVLC I/P 解码。支持 `-tags noasm` 纯标量回退。
- 🎬 **纯 Go H.265/HEVC**：解码支持 8–16bit、4:2:0/4:2:2/4:4:4/单色、tiles、wavefront、PCM、无损、scaling lists 与 Range Extensions（明确拒绝的不支持工具会报错，不会静默解错）；JCT-VC HEVC v1 一致性套件逐字节对齐。编码器支持 8–12bit intra-only IDR、去块、SAO、wavefront 与 PCM 无损。
- 🔁 **H.265→H.264 流式转码**：解码后自动归一为 H.264 编码器接受的 YUV420 8bit（高位深下变换、4:2:2/4:4:4 下采样、单色补中性色度、非 16 对齐尺寸裁剪），支持同步/带标签 `FeedTagged`、流水线与跨 Feed 异步编码、完成通知和丢弃取消。
- 🖼️ **HEIC 编解码**：解码/编码 HEIC/HEIF 图像（含 alpha、grid、缩略图、Exif/XMP），与 `hevc` 共享 HEVC 码流实现。
- ⚡ **RK3576 自动硬件加速**。用 [`rkmpp.NewAuto`](h265/rkmpp/auto.go) 创建转码器，在 Linux ARM64 上自动识别 RK3576，验证 MPP 的 HEVC 解码与 H.264 编码会话。探测失败或按指定尺寸初始化失败时自动使用纯 Go。
- 🚀 **SIMD 与多平台**：`h265` 提供 amd64（AVX2/AVX-512）、arm64（NEON）、riscv64（RVV，`GORISCV64=rva23u64`）汇编；`h264enc` 提供 amd64/arm64 汇编优化；全部可用 `-tags noasm` 回退纯 Go。
- 🔒 **零 cgo、零运行时进程依赖**：产品代码不调用 FFmpeg/外部进程；`rkmpp` 通过纯 Go 动态绑定加载系统 MPP 共享库，仍无需 cgo。
- 🎵 **音视频联动**：配套纯 Go 音频编解码与流式转码库 [unitedrhino/audio](https://github.com/unitedrhino/audio)（G.711/G.722/G.726/LPCM/Opus/AAC-LC/LATM、重采样与 PTS），与本仓库视频能力共同组成联犀纯 Go 实时音视频底座。

## H.265 → H.264 性能实测与 FFmpeg 对比

**独立库复测**使用仓库自带的 720p 样本。在相同的 4 个逻辑 CPU 上各跑 4 轮，输出体积相差 0.86%。Go 和 FFmpeg/libx264 的实际耗时中位数分别为 3.856 秒和 2.654 秒，进程峰值内存中位数分别为 38.5 MiB 和 136.2 MiB。两边都解出了完整的 300 帧。

下表还列出联犀迁出前的 1080p30 文件测试。每行使用同一平台、同一输入。CPU 时间累计各线程用时，输出大小和亮度 PSNR 的差值均以 FFmpeg 为基准。

| 平台与帧数 | 转码路径 | 本库 CPU 时间 | FFmpeg CPU 时间 | 输出大小差 | Y-PSNR 差 |
|---|---|---:|---:|---:|---:|
| x86-64 KVM · 720p · 300 帧 | 独立库纯 Go，无 PGO | 6.412 秒 | 5.520 秒 | −0.86% | −0.333 dB |
| x86-64 KVM · 1080p · 18,000 帧 | 纯 Go Main/CABAC + PGO | 344.16 秒 | 351.09 秒 | +2.91% | −0.472 dB |
| RK3576 · 1080p · 300 帧 | 纯 Go Main/CABAC | 36.49 秒 | 46.33 秒 | +4.12% | +0.045 dB |
| RK3576 · 1080p · 300 帧 | MPP 硬件 | 2.216 秒 | 46.328 秒 | +44.36% | 未可靠测量 |

**10 分钟文件**的纯 Go 路径实际耗时 342.22 秒，CPU 时间比 FFmpeg 少约 2%。该次使用了 `avsvr` 的编码参数和 PGO 构建配置。**RK3576 硬件短测**实际耗时 3.971 秒，FFmpeg/libx264 为 7.244 秒，硬件输出更大，不能据此推断同画质性能。

[查看完整压测、独立库复测和复现步骤](PERFORMANCE.md) · [查看 RK3576 自动选择示例](#rk3576-自动硬件加速)

## 包结构

| 路径 | 职责 |
|---|---|
| `h264/h264enc` | 纯 Go H.264 编码器：Baseline/CAVLC、Main/CABAC、I/P 帧、固定行并行 slice、码控、amd64/arm64 SIMD |
| `h264/h264dec` | 纯 Go H.264 解码器：Baseline/CAVLC I/P 帧（h264bsd 移植） |
| `h265/hevc` | 纯 Go HEVC 解码器与 intra-only 编码器、Annex-B/HVCC/参数集工具、SIMD |
| `h265/heic` | 纯 Go HEIC/HEIF 图像与图像序列解码/编码 |
| `h265/transcode` | 纯 Go H.265→H.264 流式转码器（归一化、同步/流水线/异步编码、Tag/Meta） |
| `h265/rkmpp` | `NewAuto` 自动选用 RK3576 MPP 或纯 Go，`Probe` 单独探测，`New` 仅使用硬件 |

## 快速上手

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

这个示例使用 Baseline/CAVLC，编码结果可直接交给 `h264dec`。宽高有一项无法被 16 整除时（例如 1080 行），需要设置 `ConstInputFlag: 1`。接收端支持 Main 时可开启 `CABAC: true`。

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

需要逐帧关联输入时使用 `FeedTagged`/`FeedAU`/`FlushTagged`；开启 `AsyncEncode` 时可通过 `TryReapTagged`/`AsyncCompletion` 非阻塞收割，最长只保留一个在途编码。

### RK3576 自动硬件加速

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

## 能力矩阵

| 能力 | `h264enc` | `h264dec` | `hevc` 编码 | `hevc` 解码 | `heic` | `transcode` | `rkmpp` |
|---|---|---|---|---|---|---|---|
| 8bit YUV420 | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| 高位深 / 4:2:2 / 4:4:4 / 单色 | ➖ | ➖ | 8–12bit ✅ | 8–16bit ✅ | ✅ | 输入归一 | ➖ |
| I/P 帧 | ✅ | ✅ | IDR（intra） | ✅ | ➖ | 输出 I/P | 输出 I/P |
| CABAC | ✅（Main，可选） | ❌ | ➖ | ✅（解码） | ➖ | ✅（720p+ 可选） | 硬件 Main |
| B 帧 / High profile / SVC | ❌ | ❌ | ➖ | 解码支持 B 帧 | ➖ | ❌ | ❌ |
| 并行 slice / 线程 | ✅（固定行 slice） | ❌ | 行 wavefront | tiles / wavefront | tile 线程 | ✅ | 硬件会话 |
| SIMD 汇编 | amd64/arm64 | ❌ | amd64/arm64/riscv64 | amd64/arm64/riscv64 | 部分 | 复用编解码 | ➖ |

> `hevc` 解码对被明确列为不支持的工具（如 cross-component prediction、RDPCM、CABAC bypass alignment 等）返回错误而不是输出错误画面；完整范围见 `h265/doc.go` 与 `h265/README-upstream.md`。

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
- 与 FFmpeg/dec265 的交叉仲裁测试在工具可用时自动执行，缺失时跳过；`rkmpp` 硬件测试默认跳过。
- `h264enc`/`h265/transcode` 的码流确定性、并行 slice 一致性、独立解码回环、Tag/Meta 与异步收割均有回归覆盖。

## 已知限制

- **`h264dec`**：仅 Baseline/CAVLC、I/P 帧，不支持 CABAC、B 帧、Main/High、SVC；帧边缘极端分数 MV 超出安全余量时可能产生边缘像素差异。
- **`h264enc`**：仅 I/P 帧，不含 B 帧、High profile、SVC；`CABAC` 为 Main profile 可选路径。
- **`hevc` 编码器**：仅 intra-only IDR，不做帧间预测；高位深/色度组合的已知上游限制见 `h265/doc.go`。
- **`rkmpp`** 的硬件实测范围为 Linux ARM64、RK3576、MPP 1.3.9、1080p30、8-bit 4:2:0、固定 QP。系统须提供 MPP 共享库（如 `librockchip_mpp.so.1`）并允许访问 `/dev/mpp_service` 等设备节点。其他 RK 型号、4K、10-bit、4:2:2/4:4:4 和动态分辨率均不在支持范围内。原生库崩溃或永久阻塞无法在进程内自动恢复。
- **纯 Go 性能**：`h265/transcode` 的吞吐取决于目标 CPU 与 `Options`；实时 1080p 场景请按目标设备实测选择 `CABAC`/`SliceCount`/`EncodeSpeed`/`AsyncEncode` 等参数。

## 依赖与致谢

- [ebitengine/purego](https://github.com/ebitengine/purego)（Apache-2.0）— `rkmpp` 纯 Go 动态库绑定
- [golang.org/x/sys](https://pkg.go.dev/golang.org/x/sys)（BSD-3-Clause）— CPU 特性检测
- [gen2brain/h265](https://github.com/gen2brain/h265)（MIT）— `h265/hevc`、`h265/heic` 上游实现；解码器源自 [rust_h265](https://github.com/roticv/rust_h265) 与 [oxideav-h265](https://github.com/OxideAV/oxideav-h265) 的纯 Go 移植
- [lieff/minih264](https://github.com/lieff/minih264)（CC0）— `h264/h264enc` 基础实现
- [oneam/h264bsd](https://github.com/oneam/h264bsd) / AOSP（Apache-2.0）— `h264/h264dec` 基础实现
- Rockchip MPP — 硬件转码运行时动态库（不在本仓库分发）

## 许可

本仓库顶层代码采用 [Apache-2.0](LICENSE)。各子目录保留其上游许可与版权声明：

- `h265/`：[MIT](h265/LICENSE)，保留 gen2brain/h265、rust_h265、oxideav-h265 等上游版权声明，详见 [h265/README-upstream.md](h265/README-upstream.md)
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
