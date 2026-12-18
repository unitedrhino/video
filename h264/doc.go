// Package h264 提供纯 Go 实现的 H.264(baseline)编解码能力,零 cgo、零外部进程依赖。
//
// 编码器核心 h264enc 子包自 minih264(lieff/minih264,CC0 公有领域)标量路径逐行复刻,
// 验收目标为与 C 版产生 bit-exact 的比特流。
//
// 解码器核心 h264dec 子包自 h264bsd(Android Open Source Project,Apache 2.0,
// 经 oneam/h264bsd 独立化)逐行复刻,验收目标为与 C 版在同码流下产生
// bit-exact 的 YUV 输出。
//
// 当前能力范围:编码器支持 baseline/CAVLC 与可选 Main/CABAC，解码器支持 baseline/CAVLC；
// 均支持 I/P 帧、帧内 4x4/16x16/色度、帧间多划分运动估计/补偿与去块滤波；
// 不含 SVC、B 帧、High profile。
//
// 详见包目录 README.md。
package h264
