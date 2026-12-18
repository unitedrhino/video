# h264 — 纯 Go H.264 编解码器

零 cgo、零外部进程依赖的 H.264 编解码实现。

## 包结构

```
h264/
├── doc.go          包级文档
├── h264enc/        编码器(minih264 移植 + CABAC/slice 并行/汇编优化)
│   ├── bitwriter.go     比特流写器
│   ├── nal.go           NAL 封装(起始码/EPB/stop bit)
│   ├── tables.go        CAVLC/GOLOMB/量化/去块静态表
│   ├── transform.go     正/反变换与量化
│   ├── intra.go         帧内预测与模式决策
│   ├── me.go            运动估计(菱形搜索+分数插值)
│   ├── mbwrite.go       宏块写出(CAVLC)
│   ├── cabac.go Main/CABAC 熵编码（I/P 宏块语法）
│   ├── slice.go         宏块行/slice 编码
│   ├── slice_parallel.go 固定行 slice 并行
│   ├── deblock.go       去块滤波
│   ├── encoder.go       编码器核心
│   ├── encoderflow.go   帧级编码流水线
│   └── *_amd64 / *_arm64.go, *.s  汇编优化与通用回退
└── h264dec/        解码器(h264bsd Android 版逐行复刻)
    ├── doc.go           包文档(含典型用法)
    ├── types.go         全部结构体/枚举/常量
    ├── storage.go       解码器状态存储与 AU 边界检查
    ├── decoder.go       顶层状态机(NAL 分发/参数集激活/解码调度)
    ├── bytestream_nal.go 字节流提取与 NAL 头解析
    ├── sps.go           序列参数集
    ├── pps_slgmap.go    图像参数集与 slice group 映射
    ├── sliceheader.go   slice header 解析
    ├── cavlc_slicedata.go CAVLC 熵解码与 slice data 主循环
    ├── mblayer.go       宏块层解码
    ├── neighbour_poc_util_image.go 邻居/POC/工具/图像写入
    ├── intrapred.go     帧内预测
    ├── interpred_transform.go 帧间预测与变换
    ├── reconstruct.go   分数像素插值与块重建
    ├── dpb.go           解码图像缓冲区 DPB
    ├── deblocking.go    去块滤波
    └── ...
```

## 快速上手

### 编码(YUV420 → H.264 Annex-B)

```go
enc, err := h264enc.NewEncoder(h264enc.CreateParam{
	Width: 1920, Height: 1080, GOP: 50,
	SliceCount: 4, CABAC: true,
})
if err != nil {
	return err
}
// 每帧调用 EncodeFrame；yuv.Yuv 会被改写为重建帧（复用输入缓冲）
out, err := enc.EncodeFrame(
	h264enc.RunParam{QPMin: 26, QPMax: 31, EncodeSpeed: 6},
	h264enc.IoYuv{Yuv: [3][]byte{y, u, v}, Stride: [3]int{w, w / 2, w / 2}},
)
// out 为 H.264 Annex-B 裸流（SPS/PPS 在首帧内联）
```

### 解码(H.264 Annex-B → YUV420)

```go
storage := &h264dec.StorageT{}
h264dec.H264bsdInit(storage, 1) // 1 = 低延迟(禁用重排序)
// 逐 NAL 喂入；PIC_RDY 时从 storage.CurrImage[0].Data 取 YUV420
status, consumed := h264dec.H264bsdDecodeInternal(storage, nalData, picId)
if status == h264dec.H264BSD_PIC_RDY {
	yuv := storage.CurrImage[0].Data // YUV420 平面
}
```

## 能力范围

| 能力 | h264enc | h264dec |
|------|---------|---------|
| Baseline profile (66) | ✅ | ✅ |
| Main profile / CABAC | ✅（`CABAC: true`） | ❌ |
| CAVLC 熵编码/解码 | ✅ | ✅ |
| I 帧(IDR) | ✅ | ✅ |
| P 帧(16x16/16x8/8x16/8x8) | ✅ | ✅ |
| P_Skip | ✅ | ✅ |
| 帧内 4x4/16x16/色度 DC/平面 | ✅ | ✅ |
| 帧间分数 MV(1/4 像素) | ✅ | ✅ |
| 去块滤波 | ✅ | ✅ |
| 多 slice / 并行 slice | ✅（固定行 slice） | ❌ |
| SIMD | ✅（amd64/arm64，`-tags noasm` 回退） | ❌ |
| B 帧 / High profile / SVC | ❌ | ❌ |

## 验证状态

| 验证项 | 编码 | 解码 |
|--------|------|------|
| minih264 / h264bsd 参考实现 bit-exact 验收 | ✅（编码） | ✅（解码） |
| 并行 slice 确定性/边界/复用回归 | ✅ | - |
| FFmpeg 独立解码/重建逐像素对照 | ✅（工具可用时） | - |
| CABAC 黄金向量与状态复用 | ✅ | - |

## 来源与许可

- 编码器:[lieff/minih264](https://github.com/lieff/minih264) (CC0 公有领域)
- 解码器:[oneam/h264bsd](https://github.com/oneam/h264bsd) (Apache 2.0,
  源自 The Android Open Source Project 的 H.264 软解独立化版本)
