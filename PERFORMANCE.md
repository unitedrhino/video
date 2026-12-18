# H.265 → H.264 转码实测与 FFmpeg 对比

[中文首页](README.md) · [English overview](README_en.md) · [Go 示例](examples/transcode/main.go) · [RK3576 自动选择](README.md#rk3576-自动硬件加速)

独立库有两组可复测的文件实验。四路 1080p 使用直接调库和逐路命令行作对照，单路 720p 使用仓库附带的短片。后文单列迁出前联犀 `avsvr` 的长文件、RTSP 和 RK3576 实机记录。各组的素材、编码参数、内存口径和构建选项不同，请在同一组内比较。

**Reading the tables**. The four-stream 1080p and single-stream 720p tests use the standalone library. The long-file, RTSP and RK3576 measurements predate extraction. CPU is total user plus system time across threads. Wall is elapsed time. PSS apportions shared pages across processes. RSS includes shared pages in each process. Y-PSNR compares the decoded output against the decoded HEVC input, one frame at a time. A dash indicates an unavailable or unreliable measurement.

## 四路 1080p30 · FFmpeg CLI vs in-process libraries

[复测程序与步骤](benchmarks/1080p/) · [四轮原始记录](benchmarks/1080p/measured/results.csv) · [码流核对和波动范围](benchmarks/1080p/measured/summary.md)

每路独立转同一段 10 秒的 `testsrc2` 动态图案，300 帧 H.265 输入，300 帧 H.264 Main 输出。四路合计 1,200 帧，共用 4 个逻辑 CPU。每组跑 4 轮，取各指标中位数。每隔约 50 ms 对任务组内的进程合计一次 PSS，取每轮采样峰值。时间包括启动与文件读写。

| 四路并发 | 进程数 | CPU (s) | Wall (s) | Peak PSS (MiB) | Bytes/stream | Y-PSNR (dB) |
|---|---:|---:|---:|---:|---:|---:|
| FFmpeg CLI | 4 | 46.58 | 12.15 | 566.1 | 9,939,679 | 47.520 |
| libavformat + libavcodec | 4 | 45.50 | 13.44 | 344.0 | 9,939,679 | 47.520 |
| libavformat + libavcodec | 1 | 44.65 | 13.36 | 320.6 | 9,939,679 | 47.520 |
| Go `transcode` v0.2.0 | 1 | 70.55 | 23.10 | 212.4 | 10,014,925 | 46.757 |

前三组都用 FFmpeg 7.1.6 和 libx264，输出逐字节相同。比较进程数请看中间两行，同一份程序从四进程改为单进程四线程，峰值 PSS 低约 6.8%，耗时差小于轮间波动。最后两行比较两套单进程实现，Go 的峰值 PSS 低约 33.7%，耗时多约 72.9%，输出大约 0.76%，亮度 PSNR 低约 0.76 dB。实际差异也受编码参数、缓冲管理和文件读写方式影响。

All four configurations exceeded the ten-second input duration. These short synthetic file tests include startup and I/O. Measure sustained throughput and latency separately on the target camera streams. The two middle rows use the same C program. The last two rows compare single-process implementations with different rate control at similar output sizes.

## 1. 独立库复测 · 720p, 300 frames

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

在仓库根目录用 Bash 执行，准备 Go、`taskset`、FFmpeg（含 libx264）和 ffprobe。示例整段读入短片，长流请改用按访问单元提交的接口。`0-3` 可替换成当前机器允许的任意四个逻辑 CPU。把 `crf` 改为 `28` 可复测初始参数组。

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

## 2. 联犀 1080p30 长文件与 RTSP · Historical results

2026 年 12 月联犀转码性能记录（TASK-173）。同一组 x86-64 KVM 实验中，`avsvr` 对 24–30 fps 的候选配置使用速度档 8、I/P QP 20/27、Main/CABAC、`PreferSkip`、`SkipSAD` 和采样生成的 `default.pgo`。以下为迁出前实测，独立库的零值选项和上面的短片示例不会自动应用该服务的 PGO 配置。

| 10 分钟文件，18,000 帧 | CPU (s) | Wall (s) | Peak RSS (KiB) | Bytes | Y-PSNR (dB) |
|---|---:|---:|---:|---:|---:|
| Go + PGO | 344.16 | 342.22 | 82,816 | 122,076,778 | 46.816280 |
| FFmpeg/libx264 | 351.09 | — | — | 118,628,144 | 47.287799 |

两边均有 18,000 帧。Go 的 CPU 时间少 1.97%，输出大 2.91%，亮度 PSNR 低 0.471519 dB。完整文件场次没有保留 FFmpeg 的全部命令行参数，无法按这一行精确复跑。`veryfast` 等其他场次的参数仅适用于各自的记录。

**实时 RTSP** 的同传输对照中，Go 实际运行 599.09 秒，CPU 时间 387.88 秒，FFmpeg CPU 时间 550.71 秒。Go 输出 17,997 帧，独立解码无错误。源时间戳不单调导致少 3 帧，因此没有通过严格的 18,000 帧验收。该场次包含网络收发与实时等待，不与上表合并。

## 3. RK3576 实机 · Historical hardware tests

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

`NewAuto` 在已知尺寸的初始化阶段自动回退。输入开始后若硬件失败，调用方应丢弃旧会话，等待下一个携带完整参数集的随机访问点建立软件解码参考链。详见[接口示例](README.md#rk3576-自动硬件加速)和 [English example](README_en.md#automatic-rk3576-acceleration)。
