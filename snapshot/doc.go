// Package snapshot 提供从 Annex-B 视频访问单元生成 JPEG 截图的纯 Go 能力。
//
// 支持 H.264 Baseline/Main/High（8-bit 4:2:0、逐行，使用
// github.com/go-avkit/h264/decoder）和 H.265（使用仓库内 h265/hevc 解码器，
// 支持 8–16 位及 4:2:0/4:2:2/4:4:4/单色并转换为 8 位 YCbCr420）生成 JPEG。
// 输入均为 Annex-B 裸流，输出按需等比缩小后由标准库 image/jpeg 编码，不启动
// 外部进程、不依赖 cgo。H.264 单帧和 NewH264AccessUnitDecoder 自动尝试 MPP 和
// VA-API，后者每次接收一个完整访问单元，用后须 Close。NewH264Decoder 保留
// 纯 Go 分块解码能力。H.265 自动尝试 MPP 和 VA-API，硬件路径缓存同一图像的
// 切片，直到下个访问单元或 Flush 才提交。使用完毕应调用 Close 释放会话。
// 硬件路径每个访问单元最多缓存 32 MiB 和 4096 个 NAL，超限返回 ErrLimit。
// NewH265SoftwareDecoder 可强制使用软件解码，Reset 后仍保持该模式。
//
// H264Decoder/H265Decoder 面向连续访问单元：Decode 返回当前已就绪的 JPEG 列表
// （按显示顺序），Flush 返回重排序缓冲中的剩余图像。DecodeH264JPEG/DecodeH265JPEG
// 面向单帧关键帧场景，一次完成解码、排空和编码。调用方负责按需要限制输入访问单元
// 大小，并在错误后用新实例或 Reset 恢复。
//
// 本包不解析 RTP、FLV、MP4 等封装，也不做音视频同步与色彩范围转换；JPEG 编码按
// 解码器输出的 8-bit YCbCr 420 平面直接编码，等比缩小使用最近邻采样。
package snapshot
