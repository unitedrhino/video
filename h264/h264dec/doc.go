// Package h264dec 是 h264bsd(Android Open Source Project,Apache 2.0)通过
// oneam/h264bsd 独立化的 H.264 baseline 解码器纯 Go 复刻。
//
// 移植范围:仅 baseline profile(66)、CAVLC、I/P 帧;裁剪 SEI 解析与错误
// 隐藏(conceal);剥离 SIMD、多线程。输入为 H.264 Annex-B 裸流,输出为
// YUV420 平面。验证目标:与 C 版在同码流下产生 bit-exact 的 YUV 输出。
//
// 主要模块划分(对应 C 源文件):
//   - types.go      全部结构体/枚举/常量(对应 *.h 类型定义)
//   - storage.go    解码器状态存储与 AU 边界检查(对应 h264bsd_storage.c)
//   - decoder.go    顶层状态机:NAL 分发、参数集激活、slice 解码调度(对应 h264bsd_decoder.c)
//   - bytestream_nal.go  字节流提取、RTP→NAL、NAL 头解析(对应 byte_stream/stream/nal_unit)
//   - sps.go        序列参数集解析(对应 seq_param_set/vui)
//   - pps_slgmap.go 图像参数集与 slice group 映射(对应 pic_param_set/slice_group_map)
//   - sliceheader.go slice header 解析(对应 slice_header)
//   - cavlc_slicedata.go CAVLC 熵解码与 slice data 主循环(对应 cavlc/vlc/slice_data)
//   - mblayer.go    宏块层解码(对应 macroblock_layer)
//   - neighbour.go  宏块邻域关系(对应 neighbour)
//   - intrapred.go  帧内预测(对应 intra_prediction)
//   - interpred_transform.go 帧间预测与变换(对应 inter_prediction/transform)
//   - reconstruct.go 分数像素插值与块重建(对应 reconstruct)
//   - dpb.go        解码图像缓冲区 DPB(对应 dpb)
//   - image.go      图像写入与宏块指针(对应 image)
//   - deblocking.go 去块滤波(对应 deblocking)
//   - neighbour_poc_util_image.go 邻居/POC/工具/图像写入(合并文件)
//
// 典型用法:
//
//	storage := &h264dec.StorageT{}
//	h264dec.H264bsdInit(storage, 1) // 1 = 禁用输出重排序(低延迟)
//	for pos < len(annexB) {
//	    status, consumed := h264dec.H264bsdDecodeInternal(storage, annexB[pos:], picId)
//	    if status == h264dec.H264BSD_PIC_RDY {
//	        // storage.CurrImage[0].Data 为 YUV420 平面数据
//	    }
//	    pos += int(consumed)
//	}
//
// 已知限制:不支持 CABAC、B 帧、Main/High profile;分数 MV 插值在
// 帧边缘的 DPB padding 为 64KB 安全余量(覆盖 4K stride),超出范围
// 的极端 MV 可能产生边缘像素差异。
package h264dec
