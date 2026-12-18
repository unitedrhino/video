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
- ⚡ **RK3576 硬件转码后端**：Linux ARM64 上通过 PureGo 动态加载 Rockchip MPP 1.3.9，自动探测 SoC、库指纹与真实 HEVC 解码/H.264 编码会话，支持按帧身份返回 Tagged AU；硬件不可用时由调用方回退到纯 Go 软件转码。
- 🚀 **SIMD 与多平台**：`h265` 提供 amd64（AVX2/AVX-512）、arm64（NEON）、riscv64（RVV，`GORISCV64=rva23u64`）汇编；`h264enc` 提供 amd64/arm64 汇编优化；全部可用 `-tags noasm` 回退纯 Go。
- 🔒 **零 cgo、零运行时进程依赖**：产品代码不调用 FFmpeg/外部进程；`rkmpp` 通过纯 Go 动态绑定加载系统 MPP 共享库，仍无需 cgo。
- 🎵 **音视频联动**：配套纯 Go 音频编解码与流式转码库 [unitedrhino/audio](https://github.com/unitedrhino/audio)（G.711/G.722/G.726/LPCM/Opus/AAC-LC/LATM、重采样与 PTS），与本仓库视频能力共同组成联犀纯 Go 实时音视频底座。

## 包结构

| 路径 | 职责 |
|---|---|
| `h264/h264enc` | 纯 Go H.264 编码器：Baseline/CAVLC、Main/CABAC、I/P 帧、固定行并行 slice、码控、amd64/arm64 SIMD |
| `h264/h264dec` | 纯 Go H.264 解码器：Baseline/CAVLC I/P 帧（h264bsd 移植） |
| `h265/hevc` | 纯 Go HEVC 解码器与 intra-only 编码器、Annex-B/HVCC/参数集工具、SIMD |
| `h265/heic` | 纯 Go HEIC/HEIF 图像与图像序列解码/编码 |
| `h265/transcode` | 纯 Go H.265→H.264 流式转码器（归一化、同步/流水线/异步编码、Tag/Meta） |
| `h265/rkmpp` | Rockchip MPP 1.3.9 RK3576 硬件转码后端、ABI 探针与软件兼容 stub |

## 快速上手

### H.265 解码与编码

```go
import (
	"github.com/unitedrhino/video/h265/hevc"
)

// 解码 Annex-B 码流
var d hevc.Decoder
for _, nal := range hevc.SplitAnnexB(data) {
	pics, err := d.DecodeNAL(nal)
	if err != nil {
		return err
	}
	for _, p := range pics {
		// 使用 p 的 Y/Cb/Cr 平面
		p.Release()
	}
}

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
_ = au // H.264 Annex-B 访问单元（SPS/PPS 随关键帧内联）

// 连续解码（低延迟）
storage := &h264dec.StorageT{}
h264dec.H264bsdInit(storage, 1)
for pos < len(annexB) {
	status, consumed := h264dec.H264bsdDecodeInternal(storage, annexB[pos:], picID)
	if status == h264dec.H264BSD_PIC_RDY {
		yuv := storage.CurrImage[0].Data // YUV420 平面
		_ = yuv
	}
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

### RK3576 MPP 硬件后端

```go
import "github.com/unitedrhino/video/h265/rkmpp"

info, err := rkmpp.Probe() // 仅 Linux arm64 + RK3576 + MPP 1.3.9 白名单环境可用
if err == nil {
	_ = info // 检查 SOC、库指纹与 HEVC 解码/H.264 编码会话结果
}
```

仅 Linux ARM64 且设备树（或 `RKMPP_SOC`）明确为 RK3576、加载的 `librockchip_mpp.so.1` 通过库指纹与真实双端会话探测时可用；其他平台或条件不满足时返回 `rkmpp.ErrUnsupported`，由调用方回退到 `h265/transcode` 纯 Go 转码。硬件集成测试需在授权设备上设置 `RKMPP_PROBE=1`/`RKMPP_ENCODER=1` 显式启用。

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
- **`rkmpp`**：仅支持 Linux ARM64 RK3576 + MPP 1.3.9 白名单与 1080p HEVC→H.264 固定 QP 转码；不含 4K、10bit、4:2:2/4:4:4、动态分辨率。系统需提供 `librockchip_mpp.so.1` 与 `/dev/mpp_service`，仓库不打包该动态库；原生动态库崩溃或永久阻塞不在 Go 进程内恢复承诺内。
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
