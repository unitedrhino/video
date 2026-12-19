# H.265 → H.264 转码实测与 FFmpeg 对比

[中文首页](README.md) · [English overview](README_en.md) · [Go 示例](examples/transcode/main.go) · [自动硬件选择](README.md#自动硬件加速)

独立库有两组可复测的文件实验。四路 1080p 使用直接调库和逐路命令行作对照，单路 720p 使用仓库附带的短片。后文单列迁出前联犀 `avsvr` 的长文件、RTSP 和 RK3576 实机记录。各组的素材、编码参数、内存口径和构建选项不同，请在同一组内比较。**v0.2.0 及更早的数字一律标注 "v0.2.0 / Historical"，仅作优化前基线；v0.3.0 的当前口径见 [v0.3.0 复测](#v030-复测--v030-re-measurement)。**

**Reading the tables**. The four-stream 1080p and single-stream 720p tests use the standalone library. The long-file, RTSP and RK3576 measurements predate extraction. CPU is total user plus system time across threads. Wall is elapsed time. PSS apportions shared pages across processes. RSS includes shared pages in each process. Y-PSNR compares the decoded output against the decoded HEVC input, one frame at a time. A dash indicates an unavailable or unreliable measurement. Anything from v0.2.0 or earlier is marked "v0.2.0 / Historical" and serves as the pre-optimization baseline only.

## 四路 1080p30 · FFmpeg CLI vs in-process libraries（v0.2.0 / Historical）

[复测程序与步骤](benchmarks/1080p/) · [四轮原始记录](benchmarks/1080p/measured/results.csv) · [码流核对和波动范围](benchmarks/1080p/measured/summary.md)

每路独立转同一段 10 秒的 `testsrc2` 动态图案，300 帧 H.265 输入，300 帧 H.264 Main 输出。四路合计 1,200 帧，共用 4 个逻辑 CPU。每组跑 4 轮，取各指标中位数。每隔约 50 ms 对任务组内的进程合计一次 PSS，取每轮采样峰值。时间包括启动与文件读写。

| 四路并发 | 进程数 | CPU (s) | Wall (s) | Peak PSS (MiB) | Bytes/stream | Y-PSNR (dB) |
|---|---:|---:|---:|---:|---:|---:|
| FFmpeg CLI | 4 | 46.58 | 12.15 | 566.1 | 9,939,679 | 47.520 |
| libavformat + libavcodec | 4 | 45.50 | 13.44 | 344.0 | 9,939,679 | 47.520 |
| libavformat + libavcodec | 1 | 44.65 | 13.36 | 320.6 | 9,939,679 | 47.520 |
| Go `transcode` v0.2.0 | 1 | 70.55 | 23.10 | 212.4 | 10,014,925 | 46.757 |

前三组都用 FFmpeg 7.1.6 和 libx264，输出逐字节相同。比较进程数请看中间两行，同一份程序从四进程改为单进程四线程，峰值 PSS 低约 6.8%，耗时差小于轮间波动。最后两行比较两套单进程实现，Go 的峰值 PSS 低约 33.7%，耗时多约 72.9%，输出大约 0.76%，亮度 PSNR 低约 0.76 dB。实际差异也受编码参数、缓冲管理和文件读写方式影响。最后一行的 Go 数字是 v0.2.0 的历史基线；v0.3.0 同机同口径复测见下文。

All four configurations exceeded the ten-second input duration. These short synthetic file tests include startup and I/O. Measure sustained throughput and latency separately on the target camera streams. The two middle rows use the same C program. The last two rows compare single-process implementations with different rate control at similar output sizes.

## 1. 独立库复测 · 720p, 300 frames（v0.2.0 / Historical）

Linux x86-64 KVM，Intel Xeon Gold 6240R，Go 1.25.4，`CGO_ENABLED=0`，PGO 关闭，FFmpeg 7.1.6 软件解码并使用 libx264 编码。两边固定在相同的 4 个逻辑 CPU 上，Go 设 `GOMAXPROCS=4`。每组交替运行 4 次，分别取 CPU、实际耗时和进程峰值内存的中位数。计时包括程序启动、读入、解码、编码、排空和写出裸流，不含编译和画质检查。

输入为 [realworld_720p.h265](h265/hevc/testdata/realworld_720p.h265) 原样串联 30 次，共 6,768,540 字节。原片只有 10 帧，重复片段包含频繁的随机访问点，适合核对实现，不能代表连续监控长流。输入和两种编码输出均通过独立解码，分辨率为 1280×720，均为 300 帧。

### 接近码率 · Matched output size

| 编码器 | CPU (s) | Wall (s) | Peak RSS (KiB) | Bytes | kb/s @ 30 fps | Y-PSNR (dB) |
|---|---:|---:|---:|---:|---:|---:|
| Go `transcode` | 6.412 | 3.856 | 39,398 | 4,907,335 | 3,925.9 | 45.622299 |
| FFmpeg/libx264 CRF 23.5 | 5.520 | 2.654 | 139,490 | 4,949,674 | 3,959.7 | 45.955718 |

以 FFmpeg 为基准，Go 的 CPU 时间多约 16.2%，实际耗时多约 45.3%，峰值内存少约 71.8%，输出小 0.86%，亮度 PSNR 低 0.333 dB。两边采用不同的码率控制策略。Go 使用固定 I/P QP 20/27，FFmpeg 使用 CRF。固定 Go 参数后，在 0.5 步长的 CRF 候选中按输出大小选取 23.5。相邻的 CRF 23 和 24 分别输出 5,160,355 和 4,618,398 字节。

| 轮次 | Go CPU (s) | Go wall (s) | FFmpeg CPU (s) | FFmpeg wall (s) |
|---:|---:|---:|---:|---:|
| 1 | 6.403 | 3.843 | 5.297 | 3.501 |
| 2 | 6.609 | 4.583 | 5.883 | 2.789 |
| 3 | 6.293 | 3.741 | 5.388 | 2.519 |
| 4 | 6.420 | 3.868 | 5.652 | 2.430 |

### 初始参数 · CRF 28

| 编码器 | CPU (s) | Wall (s) | Peak RSS (KiB) | Bytes | Y-PSNR (dB) |
|---|---:|---:|---:|---:|---:|
| Go `transcode` | 6.240 | 3.782 | 35,564 | 4,907,335 | 45.622299 |
| FFmpeg/libx264 CRF 28 | 5.364 | 2.372 | 136,100 | 3,059,997 | 42.651058 |

这组 Go 的文件大 60.37%，亮度 PSNR 也高约 2.97 dB。单看耗时容易忽略这一差异，因此补测了上面的接近码率组。

### 本地复现 · Reproduce on Linux

在仓库根目录用 Bash 执行，准备 Go、`taskset`、FFmpeg（含 libx264）和 ffprobe。示例按 NAL 边界分块读取并即时写出，短片和长文件均可使用。`0-3` 可替换成当前机器允许的任意四个逻辑 CPU。把 `crf` 改为 `28` 可复测初始参数组。

```bash
set -euo pipefail
out=$(mktemp -d)
cpus=0-3
crf=23.5
for i in {1..30}; do
  cat h265/hevc/testdata/realworld_720p.h265
done > "$out/input.h265"
CGO_ENABLED=0 go build -p 4 -pgo=off -o "$out/transcode" ./examples/transcode

# real 为实际耗时，user 与 sys 相加为 CPU 时间。每轮覆盖同一对输出文件。
for round in {1..4}; do
  time GOMAXPROCS=4 taskset -c "$cpus" "$out/transcode" < "$out/input.h265" > "$out/go.h264"
  time taskset -c "$cpus" ffmpeg -v error -nostdin -y -i "$out/input.h265" \
    -c:v libx264 -preset veryfast -tune zerolatency -crf "$crf" -g 60 -bf 0 \
    -f h264 -an -sn -dn "$out/ffmpeg.h264"
done
wc -c "$out/input.h265" "$out/"*.h264
for f in "$out/input.h265" "$out/"*.h264; do
  ffprobe -v error -count_frames -select_streams v:0 \
    -show_entries stream=codec_name,width,height,nb_read_frames -of csv "$f"
done

# 先核对三个文件帧数相同，再按帧序号重建统一时间基，读取 PSNR y。
for path in go ffmpeg; do
  ffmpeg -nostdin -hide_banner -xerror -i "$out/$path.h264" -i "$out/input.h265" \
    -filter_complex "[0:v]settb=1/30,setpts=N[result];[1:v]settb=1/30,setpts=N[ref];[result][ref]psnr=stats_file=$out/$path.log" \
    -f null -
  wc -l "$out/$path.log"
done
```

每份 PSNR 日志应有 300 行。表中的计时由 `wait4` 读取 `ru_utime + ru_stime`，峰值内存来自 Linux 的 `ru_maxrss`。上面的 Bash `time` 便于快速核对时间，若安装了 GNU time，可用 `/usr/bin/time -v` 包裹 `taskset` 读取峰值内存。Go 参数为 `GOP=60`、`QP=20`、`QPInter=27`、`EncodeSpeed=8`、`SliceCount=4`，开启 `CABAC`、`PreferSkip` 和 `SkipSAD`。复测的两份 H.264 文件与上述示例的输出逐字节一致。

## 2. 联犀 1080p30 长文件与 RTSP · v0.2.0 / Historical results

2026 年 12 月联犀转码性能记录（TASK-173）。同一组 x86-64 KVM 实验中，`avsvr` 对 24–30 fps 的候选配置使用速度档 8、I/P QP 20/27、Main/CABAC、`PreferSkip`、`SkipSAD` 和采样生成的 `default.pgo`。以下为迁出前实测，独立库的零值选项和上面的短片示例不会自动应用该服务的 PGO 配置。

| 10 分钟文件，18,000 帧 | CPU (s) | Wall (s) | Peak RSS (KiB) | Bytes | Y-PSNR (dB) |
|---|---:|---:|---:|---:|---:|
| Go + PGO | 344.16 | 342.22 | 82,816 | 122,076,778 | 46.816280 |
| FFmpeg/libx264 | 351.09 | — | — | 118,628,144 | 47.287799 |

两边均有 18,000 帧。Go 的 CPU 时间少 1.97%，输出大 2.91%，亮度 PSNR 低 0.471519 dB。完整文件场次没有保留 FFmpeg 的全部命令行参数，无法按这一行精确复跑。`veryfast` 等其他场次的参数仅适用于各自的记录。

**实时 RTSP** 的同传输对照中，Go 实际运行 599.09 秒，CPU 时间 387.88 秒，FFmpeg CPU 时间 550.71 秒。Go 输出 17,997 帧，独立解码无错误。源时间戳不单调导致少 3 帧，因此没有通过严格的 18,000 帧验收。该场次包含网络收发与实时等待，不与上表合并。

## 3. RK3576 实机 · v0.2.0 / Historical hardware tests

联犀 2026 年 12 月的 RK3576 短测。MPP 1.3.9 负责 HEVC 硬件解码和 H.264 硬件编码，FFmpeg 对照使用软件解码与 libx264。CPU 时间不含硬件编解码单元的工作量，不能当作整机功耗或同画质加速比。

### 300 帧三方筛查（TASK-172）

同一段 1920×1080、30 fps、无音频的文件，GOP 60、QP 28。MPP 使用 Main 和 FIXQP，Go 使用当时的 Baseline 路径并关闭 PGO，FFmpeg 使用 Main、`-preset veryfast -qp 28`。

| 转码路径 | CPU (s) | Wall (s) | Peak RSS (MiB) | Bytes |
|---|---:|---:|---:|---:|
| Rockchip MPP | 2.216 | 3.971 | 66.1 | 1,469,623 |
| Go Baseline | 45.449 | 45.097 | 79.8 | 1,943,880 |
| FFmpeg/libx264 | 46.328 | 7.244 | 438.4 | 1,018,043 |

相对 FFmpeg，MPP 的 CPU 时间少 95.2%，实际耗时少 45.2%，输出大 44.36%。早期画质计算的时间基不一致，存在帧配对错误，因此省略这组三方 PSNR。仍需在接近码率和画质下验证硬件表现。

### 300 帧软件对照（TASK-173）

后续测试使用 Main/CABAC，修正时间基后按帧序号配对。两路均可独立解码出 300 帧。该场次没有重测 MPP 的 PSNR。

| 转码路径 | CPU (s) | Bytes | Y-PSNR (dB) |
|---|---:|---:|---:|
| Go Main/CABAC | 36.49 | 1,059,968 | 44.561 |
| FFmpeg/libx264 veryfast | 46.33 | 1,018,043 | 44.516 |

### 验证自动选择 · Check acceleration on an RK3576

历史 `avsvr` 候选在 RK3576 上记录到 `mpp(auto)` 并连续播放约 145 秒。以下命令用于在目标板上重新验证独立库。需要 Linux ARM64、受支持的 MPP 系统库及相应设备权限。只在实际为 RK3576 且容器读不到设备树时使用 `RKMPP_SOC=RK3576`。`Probe()` 记录 SHA-256 供诊断，并检查接口和实际会话。

```bash
out=$(mktemp -d)
RKMPP_PROBE=1 RKMPP_ENCODER=1 CGO_ENABLED=0 go test -p 4 -v -count=1 \
  -run '^(TestProbeIntegration|TestEncoderSyntheticIntegration)$' ./h265/rkmpp
RKMPP_INPUT="$PWD/h265/hevc/testdata/1080p.h265" RKMPP_FRAMES=10 \
  RKMPP_OUTPUT="$out/rk.h264" CGO_ENABLED=0 go test -p 4 -v -count=1 \
  -run '^TestTranscoderFileIntegration$' ./h265/rkmpp
ffprobe -v error -count_frames -show_entries stream=codec_name,width,height,nb_read_frames \
  -of csv "$out/rk.h264"
```

文件测试调用 `rkmpp.NewAuto`，选中软件会明确失败。成功时应看到 H.264、1920×1080、10 帧。可替换成单 slice、1080p30 的 HEVC Annex-B 文件并调整帧数。此命令验证选路与出图，10 帧样本不能代替长时间、多路并发或运行中硬件故障测试。

`NewAuto` 在已知尺寸的初始化阶段自动回退。输入开始后若硬件失败，调用方应丢弃旧会话，等待下一个携带完整参数集的随机访问点建立软件解码参考链。详见[接口示例](README.md#自动硬件加速)和 [English example](README_en.md#automatic-hardware-acceleration)。

## v0.3.0 复测 · v0.3.0 re-measurement

**口径与状态**。数据为 v0.3.0 发布候选在同一台 x86-64 KVM（Intel Xeon Gold 6240R，32 逻辑 CPU；任务绑定逻辑 CPU 18,19,20,21）上的四轮交替中位数，并列出范围。Go 使用 Go 1.27.5、`GOEXPERIMENT=simd`、`GOAMD64=v1`、`CGO_ENABLED=0`、`GOWORK=off GOPROXY=off`、`-pgo=off`、`GOMAXPROCS=4`；FFmpeg 对照为 7.1.6 单进程单线程 libx264 `veryfast`/`zerolatency`（四路与 720p 用 CRF 23.5，长真实素材按同码率校准到 CRF 27.5）。CPU 为各线程用户态+内核态时间，wall 含启动/读入/排空，内存为采样 `/proc/<pid>/smaps_rollup` 峰值 PSS。四路与长片输出均做独立解码与逐帧 Y-PSNR 复核。

### 四路 1080p30（每路同段 10 秒 testsrc2、300 帧，共用 4 个逻辑 CPU，4 轮）

| 方案 | CPU (s) | Wall (s) | Peak PSS (MiB) | Bytes/stream | Y-PSNR (dB) |
|---|---:|---:|---:|---:|---:|
| FFmpeg 7.1.6 单进程调库 | 42.07（41.39–42.55） | 10.71（10.62–10.88） | 313.1 | 9,939,679 | 47.5196 |
| Go `transcode` v0.3.0 | 43.11（42.56–44.37） | 10.94（10.77–11.29） | 199.8 | 10,173,757 | 47.1705 |

Go 相对同轮 FFmpeg：CPU **1.0247×**、wall **1.0215×**、PSS **0.6383×**；输出体积 **+2.35%**、亮度 PSNR **−0.349 dB**。Go 四轮输出逐字节一致，SHA-256 `3ab241dbf1685c7685f64c0834944c1c4498f6d59fae5a80aa6549a530e8ac0d`；FFmpeg 输出 SHA-256 `141409ac792d44a4fe6abf5338b3c03e071bf1ca5228db0028a8a3b5e4b7d797`。两者独立解码均为 H.264 Main、1920×1080、yuv420p、300 帧，I/P 结构一致。相对于 v0.2.0 历史基线（70.55 s CPU / 23.10 s wall / 212.4 MiB），v0.3.0 四路 CPU 降低约 38.9%、wall 降低约 52.6%、PSS 降低约 5.9%；默认去块与 P 帧量化混合的画质收益已包含在上表。

### 单路 720p（300 帧，4 轮）

| 方案 | CPU (s) | Wall (s) | Peak PSS (MiB) | Bytes | Y-PSNR (dB) |
|---|---:|---:|---:|---:|---:|
| FFmpeg 7.1.6 单进程调库 CRF 23.5 | 4.46（4.40–4.54） | 4.49（4.41–4.56） | 69.6 | 5,031,982 | 46.2924 |
| Go `examples/transcode` v0.3.0 | 4.50（4.34–4.66） | 2.77（2.66–2.85） | 30.5 | 4,979,379 | 45.8976 |

Go 相对 FFmpeg：CPU **1.0072×**、wall **0.6161×**、PSS **0.4386×**；输出体积 **−1.05%**、亮度 PSNR **−0.395 dB**。Go 四轮逐字节一致，SHA-256 `84fbdb689a8139a1434b5d0231cd3db6a707b9c055355a2b5afe6647bcc510ed`；FFmpeg `b754d6aa98212955ec9ae8437615090f0f231c3fe60e1a0be80421e762787903`。两者独立解码均为 H.264 Main、1280×720、300 帧。示例按 NAL 边界流式读写，短样本与历史整段读入输出逐字节一致。

### 单路 1080p30 长片（真实素材；1,800 帧与 18,000 帧，FFmpeg CRF 27.5，4 轮）

真实素材源为 18,000 帧 1080p HEVC 文件（SHA-256 `cc24ce4a0c63f7b4c0f52e5d3091d31ddffe14cedc4adcf3183a044e04558df8`），1,800 帧为其前 1,800 帧样本（SHA-256 `1802cd6a702f5500dacaf8f25f05353d9c682c747b96fc9caf1aae6aa04b6951`）。输入无 AUD，使用 `examples/transcode` 按 NAL 边界流式提交并即时写出，避免整段输入/输出占用内存。

| 长片场次 | 方案 | CPU (s) | Wall (s) | Peak PSS (MiB) | Bytes | Y-PSNR (dB) |
|---|---|---:|---:|---:|---:|---:|
| 1,800 帧 | FFmpeg 调库 CRF 27.5 | 50.99（50.20–51.91） | 51.10（50.32–52.25） | 94.6 | 11,110,029 | 47.3165 |
| 1,800 帧 | Go `examples/transcode` | 49.07（48.31–49.23） | 32.81（32.44–33.11） | 51.5 | 11,015,030 | 47.3364 |
| 18,000 帧 | FFmpeg 调库 CRF 27.5 | 511.89（509.29–519.57） | 513.76（510.29–525.83） | 95.5 | 111,293,735 | 47.3190 |
| 18,000 帧 | Go `examples/transcode` | 478.02（455.84–562.31） | 323.40（308.85–373.84） | 85.5 | 110,580,915 | 47.3469 |

1,800 帧：Go/FFmpeg CPU **0.9623×**、wall **0.6420×**、PSS **0.5439×**，体积 **−0.86%**、Y-PSNR **+0.020 dB**。18,000 帧：Go CPU **0.9338×**、wall **0.6295×**、PSS **0.8948×**，体积 **−0.64%**、Y-PSNR **+0.028 dB**。Go 1,800 帧与 18,000 帧四轮输出分别逐字节一致，SHA-256 `0479066ae429625a0e7a1147dfaa51622d8e534d3ab5f70dc064ca1b3420aad7`、`ccb57139f622a14aeabcfd907f68cbe42f51e125900a7315d90869cee2a5abfb`；FFmpeg 分别 `64d66061f9a5d8fa66c92f7ac8c66a5b334566b2a24e47582b4b8913dfa5343f`、`26b0811f815fc888568b0788fa99acdfd7af7e66f888c805aff273d906e6cab7`。输出均独立解码 1,800/18,000 帧、H.264 Main、1920×1080 yuv420p。

### RTSP 1080p30 600 秒（文件源经隔离 ZLM，4 轮交替）

输入为 18,000 帧 1080p30 HEVC 文件（SHA-256 `cc24ce4a0c63f7b4c0f52e5d3091d31ddffe14cedc4adcf3183a044e04558df8`），经隔离 ZLM 容器发布为 RTSP/TCP 流；为覆盖启动相位将文件重复两份（36,000 帧），**源是文件而非真实摄像头**。Go 侧运行主仓 avsvr 真实 Worker（生产默认 SliceCount=4、AsyncEncode=true、DecoderThreads=1、GOP60、300ms 队列，24–30fps 策略 QP20/27 与联合 SAD），从 ZLM 拉流转码后发布到独立 RTSP 接收端并重组写出 Annex-B；FFmpeg 7.1.6 单线程 CLI 从同一 ZLM 源读取并用 libx264 `veryfast`/`zerolatency`/CRF27.5/Main/GOP60 编码。ZLM、发布源和接收端绑定非测量 CPU，转码进程固定 CPU 18,19,20,21；四轮按 Go→FFmpeg / FFmpeg→Go 交替执行。

| 方案 | Wall (s) | CPU (s) | Peak PSS (MiB) | 帧数与独立解码 |
|---|---:|---:|---:|---|
| FFmpeg 7.1.6 单线程 CLI | 600.28（600.26–600.36） | 614.32（614.00–616.84） | 158.5（158.4–160.5） | 4×18,000 帧，H.264 Main，全轮无错误 |
| avsvr 真实 Worker（Go v0.3.0） | 603.12（602.09–604.68） | 604.93（594.20–620.23） | 126.1（122.1–138.2） | 4×18,000 帧，H.264 Main，全轮无错误 |

Go 相对 FFmpeg：CPU 中位 **0.9847×**（≤1.05）、PSS 中位 **0.7953×**（≤1.00）；Go wall 中位 603.12 秒 ≤ 源时长 600 秒×1.05=630 秒（为源时长的 1.0052×）。八轮独立 `ffprobe` 均确认 H.264 Main、1920×1080、yuv420p、18,000 帧，全量解码退出码 0。Go 输出体积 110,486,051–110,607,156 B（中位 110,579,393），FFmpeg 114,763,020–115,017,293 B（中位 114,763,020），中位差 −3.64%；实时接入点随启动相位落在不同随机访问帧，逐轮输出内容偏移不同，因此 RTSP 行按合同验收帧数与独立解码，不要求跨轮逐字节一致。证据在优化工作树 `reports/rtsp179/` 与 `reports/final-report.md`。

### v0.3.0 码流兼容性、开关与回滚

- **默认码流变化**。升级到 v0.3.0 后，相同 `Options` 的输出与 v0.2.0 不同：所有速度档默认启用修复时序后的 H.264 环路去块（`Options.Deblock bool` 改名 `DisableDeblock bool`）；CABAC 且 `QPInter>QP` 时每 4 个 P 帧首帧用 `QPInter-1`（`DisablePFrameQPMix: true` 关闭）。
- **逐字节回滚**。需要复现 v0.2.0 码流时置 `DisableDeblock: true` 与 `DisablePFrameQPMix: true`。直接调用 `h264enc` 的 `RunParam.Deblock` 原有 bool 语义不变。
- **画质依据**。新默认值在三类素材上的大小差与 PSNR 差见上表与 [README](README.md#v030-默认行为变化与兼容性)；与 FFmpeg 的差值全部收在 ±5% / 0.5 dB 内。
- **安全边界**。v0.3.0 同时包含 H.264 CAVLC/畸形 SPS 解码边界防护（短系数缓冲与非法画面尺寸返回错误而非越界/除零/OOM）。

### 复现

复现命令沿用 [benchmarks/1080p](benchmarks/1080p/) 与仓库现有示例，无需新脚本：

```bash
# 四路 1080p30 基准（Go 侧构建命令，完整步骤含 FFmpeg 对照见 benchmarks/1080p/README.md）
GOWORK=off GOEXPERIMENT=simd GOAMD64=v1 CGO_ENABLED=0 \
  go build -p 4 -pgo=off -o gobench gobench.go   # 在 benchmarks/1080p 目录内执行

# 常规验证（库 go.mod 仍为 go1.25.0；基准标称工具链 GOTOOLCHAIN=go1.27.5）
CGO_ENABLED=0 go test -p 4 ./h264/... ./h265/... -count=1
CGO_ENABLED=0 go vet ./h264/... ./h265/...
CGO_ENABLED=0 GOEXPERIMENT=nosimd GOOS=linux GOARCH=arm64 go build ./...
CGO_ENABLED=0 go test -tags noasm -p 4 ./h264/... ./h265/... -count=1
```

单路 720p 与长片的复现命令与「本地复现 · Reproduce on Linux」相同（示例已改为按 NAL 边界流式读写，输出逐字节不变）。`-tags noasm` 可复测标量回退。CPU/wall 用 `wait4` 读取 `ru_utime+ru_stime`，PSS 每 20 ms 采样 `/proc/<pid>/smaps_rollup`。

## 4. VA-API 硬件转码实测 · v0.3.0

`h265/vaapi` 通过标准 VA-API（libva + DRM render node，purego 绑定、无 cgo）实现 HEVC Main VLD 硬解 + H.264 Main EncSlice 硬编。自动选择规则：Linux amd64/arm64 优先 VA-API，探测或初始化失败回退纯 Go 并保留 `FallbackReason`；RK3576 等 RK 平台没有 VA-API 驱动，走 [`rkmpp`](#3-rk3576-实机--v020--historical-hardware-tests)，即使误调 `vaapi.NewAuto` 也只会回退软件；非 Linux 平台构建为明确 `ErrUnsupported` 的 stub。

**真机证据**（AMD Ryzen 7 4800H Renoir / VCN 2.0，Ubuntu + libva 2.23.0 + mesa radeonsi，容器内 `--device /dev/dri/renderD128`）：

| 项 | 值 |
|---|---|
| 输入 | 1080p HEVC，300 AU |
| 调用 | `vaapi.NewAuto(transcode.Options{GOP:60, QP:27}, 1920, 1080)`，选中硬件 |
| 输出 | 8,600,573 B，H.264 Main 1920×1080 yuv420p，300 帧独立解码通过 |
| Y-PSNR | 46.6519 dB（对解码 HEVC 输入逐帧 300 行） |
| 墙钟 | 约 4.0–4.7 秒 |

证据归档于优化工作树的 `reports/vaapi-final/report.md`（含两轮输出 SHA-256 与逐帧 PSNR 日志），未随本仓库分发。CPU 时间不含硬件编解码单元的工作量，不能当作整机功耗或同画质加速比；硬件路径使用固定 QP，与软件路径的码率控制不可直接互比。

**未实测范围**：Intel iHD 驱动实机、4K、10-bit/Main10、动态分辨率中途变更、长时间多路并发稳定性、与 FFmpeg VA-API 路径的性能对照。无设备/无驱动环境的回退行为已由单元测试覆盖（探测失败返回脱敏错误，`NewAuto` 回退纯 Go）。
