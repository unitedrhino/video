# 四路 1080p 软件转码复测

[对照结果](measured/summary.md) · [逐轮数据](measured/results.csv) · [输出与统计核对](measured/check.json) · [其他性能记录](../../PERFORMANCE.md)

同一个调用 FFmpeg 库的程序，由四个进程改为单进程四线程，转完同样的四路视频要花多少时间、占多少内存？同样在一个进程里转四路，换用 `github.com/unitedrhino/video v0.2.0` 有什么差别？

**Reproduce on Linux**. Run the Bash commands below in this directory with Go 1.26, Python 3, a C11 compiler, `pkg-config`, `taskset`, FFmpeg 7.1 with libx264/libx265, ffprobe and the matching development headers. Adjust CPU IDs to match the host. Only the benchmark uses the FFmpeg development libraries. The nested Go module pins the tested release.

## 输入和资源

- `input.h265` 由下方命令在本地生成。这是 FFmpeg `testsrc2` 生成的动态测试图，x265 编码，1920×1080、30 帧/秒、8 位 4:2:0、10 秒，共 300 帧，其中 5 个 I 帧、71 个 P 帧、224 个 B 帧。每个访问单元带 AUD。生成时使用 FFmpeg 7.1.6 和 x265 4.1，绑定逻辑 CPU 4–7。不同环境生成的字节可能不同。
- 输入共 8,682,297 字节，SHA-256 为 `e0c282dc6f44a4c1242d8c2205381e8ec7a94d23d8d46440f065a49acda5aae2`。四路并发，各自打开这一文件，独立完成解码和编码，写四份裸 H.264。每组一轮共 1,200 帧。没有同源转发、音频、网络、ZLM 或硬件加速。
- Debian 13 x86-64 KVM，Xeon Gold 6240R。任务组绑定同一组 4 个逻辑 CPU（9、10、11、13），采样器使用另外 2 个（6、7）。绑定不代表独占，耗时受同时运行的其他任务影响。每路内部串行解码、编码，跨路并行。这组设定用来控制实验条件，各自的最佳性能需要另测。

## 四种方案

| 标识 | 本轮启动方式 | 每路工作 |
|---|---|---|
| `cli4` | 4 个 `ffmpeg` 命令行进程 | 每进程一路 |
| `lib4` | 4 个 `avbench` 进程 | 每进程一个工作线程转一路 |
| `lib1` | 1 个 `avbench` 进程 | 4 个工作线程各转一路 |
| `go1` | 1 个 `gobench` 进程 | 4 个 goroutine 各转一路 |

`lib4` 和 `lib1` 用的是同一个程序，两者的对照更适合判断进程数的影响。`cli4` 只是逐路使用 FFmpeg 命令行的一种部署方式。单进程两组还存在码率控制、解码器、编码器、分帧、内存管理和文件输出等实现差异，无法把差值单独归给编程语言。

前三组使用系统 FFmpeg 7.1.6、原生 HEVC 软件解码和 libx264 0.164（31e19f9）编码，解码器和编码器各设单线程。Main、GOP 60、禁 B 帧和场景切换，`veryfast`、`zerolatency`、CRF 23.5。Go 使用 Go 1.26.0、`GOEXPERIMENT=simd`、`GOAMD64=v1`、`CGO_ENABLED=0`、PGO 关闭、`GOMAXPROCS=4`，保持默认垃圾回收配置。Go 编码选择 Main/CABAC、速度档 8、GOP 60、I/P QP 20/27、`PreferSkip`、`SkipSAD`，单切片、单解码线程、关闭流水线。详细命令及参数见 [run.py](run.py)、[avbench.c](ffmpeg/avbench.c)、[gobench.go](gobench.go)。

固定 Go 参数后，先按单路成品字节数校准 x264。试跑 CRF 23、25、23.5 分别得到 10,585,530、8,457,845、9,939,679 字节，Go 输出 10,014,925 字节。选择最接近的 23.5 再计时。两边的码率控制策略不同，输出大小接近也不能保证画质相同。

## 复测

在 Linux 上准备 `taskset`、Python 3、Go 1.26、C11 编译器、`pkg-config`、FFmpeg 7.1（含 libx264、libx265 和 ffprobe）和与运行库匹配的 `libavcodec`、`libavformat`、`libavutil`、`libswresample` 开发文件。需有权读取自己启动的子进程的 `/proc/<pid>/smaps_rollup`。预留 1 GiB 以上可用空间。在 `benchmarks/1080p` 目录用 Bash 运行，按本机可用的逻辑 CPU 选择编号。`trial` 须为新目录。已有 `input.h265` 时可跳过生成步骤。

```bash
set -euo pipefail
export GOWORK=off
GOEXPERIMENT=simd GOAMD64=v1 CGO_ENABLED=0 go build -p 4 -pgo=off -o gobench gobench.go
cc -O2 -Wall -Wextra -std=c11 -pthread ffmpeg/avbench.c -o avbench \
  $(pkg-config --cflags --libs libavformat libavcodec libavutil)
taskset -c 4-7 ffmpeg -hide_banner -loglevel error -nostdin \
  -f lavfi -i testsrc2=size=1920x1080:rate=30 -frames:v 300 -pix_fmt yuv420p \
  -c:v libx265 -preset fast -crf 26 \
  -x265-params pools=2:frame-threads=1:log-level=error:aud=1:repeat-headers=1:keyint=60:min-keyint=60:bframes=3:scenecut=0 \
  -f hevc input.h265
sha256sum input.h265
# 机器只有四核时，去掉下面行首的 taskset -c 6,7，再把任务组编号改为可用的四个核。
taskset -c 6,7 python3 run.py 9,10,11,13 23.5 trial
python3 check.py trial
```

每种方案测 4 轮，轮换起始顺序，每轮内逐组运行。计时包括进程启动、读入、解码、编码、排空和写出，不含编译、输出校验和 PSNR 计算。文件以最快速度处理，无实时限速。CPU 时间为各子进程的用户态与内核态时间之和，实际耗时从启动前计到最后一个进程退出。每隔约 50 毫秒读取任务组中各进程的 PSS 和 RSS，按当次采样相加，再取每轮最大值。PSS 对共享内存页按映射份额分摊，RSS 总和可能重复计算，均不等于整机可回收的物理内存。读数受系统上其他映射同一文件的进程影响，采样也可能错过短峰。正文时间和内存分别取四轮中位数。

`check.py` 对每个文件重新核对大小与 SHA-256。逐字节相同的输出选一份用 ffprobe 完整解码，核对每一帧的尺寸、格式和帧型。对每个不同输出，用 FFmpeg 分别解码 H.264 和源 H.265，按显示序号重建共同时间轴，检查 300 个配对，记录整体亮度 PSNR。H.264 是裸流，比较按输入的 30 帧/秒换算，没有检验封装时间戳。PSNR 只反映相对输入的像素误差，画质还要结合人工观感。

## 读数怎么查

`measured/results.csv` 保存本次 16 组数据与输出哈希。`measured/check.json` 的时间和内存数组依次为最小值、中位数、最大值。`measured/summary.md` 是本次结果速查。复测后在 `trial` 下比较相应文件。`trial/<轮次>-<方案>.csv` 是每轮的任务组内存采样，`trial/*.psnr` 是逐帧对照。结果仅适用于这段合成画面、这台机器和这些参数，无法换算成真实监控设备的稳定路数，也不能据此重算此前 352×288 的百路测试。
