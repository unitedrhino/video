// Package snapshot 提供从 Annex-B 视频访问单元生成 JPEG 截图的纯 Go 能力。
//
// 当前支持 H.264 Baseline/Main/High（8-bit 4:2:0、逐行）解码为 JPEG。
// 输入为 Annex-B 裸流；内部通过固定版本的 github.com/go-avkit/h264/decoder
// 解码，再按需等比缩小并使用标准库 image/jpeg 编码，不启动外部进程、不依赖 cgo。
//
// H264Decoder 面向连续访问单元：Decode 返回当前已就绪的 JPEG 列表（按显示顺序），
// Flush 返回重排序缓冲中的剩余图像。DecodeH264JPEG 面向单帧关键帧场景，一次完成
// 解码、排空和编码。调用方负责按需要限制输入访问单元大小，并在错误后用新实例或
// Reset 恢复。
//
// 本包不解析 RTP、FLV、MP4 等封装，也不做音视频同步与色彩范围转换；JPEG 编码按
// 解码器输出的 8-bit YCbCr 420 平面直接编码，等比缩小使用最近邻采样。
package snapshot
