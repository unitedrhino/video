// Package h264enc 提供纯 Go H.264 编码器，面向 8bit YUV420 的 I/P 帧实时转码。
// 源自 lieff/minih264 的 CC0 公有领域实现，支持 Baseline/CAVLC 与可选 Main/CABAC，
// 并扩展固定行 slice 并行及 amd64/arm64 汇编优化。
// 默认使用可用的 amd64/arm64 汇编，-tags noasm 使用通用实现。
// GOP=0 仅首帧 IDR，正值按帧数周期输出 IDR 并重发 SPS/PPS；实时共享播放应使用正周期。
package h264enc
