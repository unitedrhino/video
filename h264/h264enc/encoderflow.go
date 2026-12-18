package h264enc

// encoderflow.go 顶层编码流程与对外 API,
// 对应 C minih264e.h 10940-11714 行(Top-level API 段)与
// encode_sps/encode_pps(8837-8973 行)。
//
// 主要模块划分:
//   - encCheckCreateParams      创建参数校验(C enc_check_create_params)
//   - encAlloc/encAllocScratch  帧缓冲与上下文分配(C enc_alloc/enc_alloc_scratch)
//   - ioYuvSetPointers          连续缓冲上的 YUV 平面布局(C io_yuv_set_pointers)
//   - encInitOne                单层编码器初始化(C H264E_init_one/H264E_init)
//   - encodeSps/encodePps       参数集码流(C encode_sps/encode_pps)
//   - encodeOne                 单帧编码主体(C H264E_encode_one)
//   - checkParametersAlign      输入缓冲对齐校验(C check_parameters_align)
//   - Encoder/NewEncoder/EncodeFrame/SetVBVState 对外 Go API
//     (C H264E_encode/H264E_set_vbv_state)
//
// 移植裁剪:
//   - SVC:num_layers 恒 1,multi-layer 初始化与下采样分支
//     (C 11180-11202、11577-11598、11613-11652)删除;
//   - 多线程:Go 版支持 2/4 个固定行 slice worker,每个 worker 私有编码上下文与输出缓冲;
//   - long-term reference:max_long_term_reference_frames 恒 0,lt_yuv/lt_used
//     缓冲与 SWAP 激活/停用分支(C 11285-11292、11385-11387、11395-11419)删除;
//     GOLDEN/RECOVERY 帧类型依赖 long-term 缓冲,C 原有的 BAD_FRAME_TYPE 检查
//     (11605-11610 行)自然拒绝,分支与检查均保留以便对拍;
//   - denoise:H264E_ENABLE_DENOISE 分支(C 11141-11148、11484-11497)删除;
//   - 内存池:C 的持久/scratch 连续内存池由 Go 切片按 C 的 ALLOC 尺寸语义
//     逐项分配替代(16 字节对齐由 Go 运行时保证),尺寸数值保留在注释中。

// encFlowMaxLongTermFrames 长期参考帧数上限(C MAX_LONG_TERM_FRAMES,337 行)。
// 裁剪版上限恒为 0,常量保留供帧类型合法性检查(对应 C 11605-11607 行)。
const encFlowMaxLongTermFrames = 8

// encFlowMvGuard 帧外运动向量的像素级限制(C MV_GUARD,7826 行)。
const encFlowMvGuard = 14

// encFlowScalableBaseline SVC baseline 的 profile_idc(C SCALABLE_BASELINE)。
// 裁剪版不再产出 SVC SPS,仅用于 constrains 掩码表达式与 C 保持一致。
const encFlowScalableBaseline = 83

// encFlowB2I 布尔转 0/1 整数,对应 C 逻辑比较表达式的 int 结果。
func encFlowB2I(v bool) int {
	if v {
		return 1
	}
	return 0
}

// Encoder H.264 编码器对外句柄,内部持有 encoderT 主结构
// (对应 C H264E_persist_t 句柄语义)。
// 输出切片与内部缓冲共享,仅在下次 EncodeFrame 前有效。
type Encoder struct {
	enc     encoderT
	started bool
}

// NewEncoder 创建并初始化编码器(对应 C H264E_init)。
// 校验失败时返回携带 C 错误码的 error(statusError)。
// 裁剪说明:C 的 SVC 多层初始化循环(11180-11202 行)随 num_layers=1 删除;
// C 的内存尺寸查询 API(H264E_sizeof/H264E_sizeof_one)在 Go 中无对应需求,
// 分配在创建期一次完成。
func NewEncoder(param CreateParam) (*Encoder, error) {
	if code := encCheckCreateParams(&param); code != statusSuccess {
		return nil, statusError(code)
	}
	e := &Encoder{}
	if code := encInitOne(&e.enc, &param, 0); code != statusSuccess {
		return nil, statusError(code)
	}
	// C 在每次 H264E_encode 入口用 enc_alloc_scratch 重设 scratch 指针;
	// Go 切片一次分配后地址不变,移到创建期完成
	encAllocScratch(&e.enc, &param)
	return e, nil
}

// SetFullRange 在首帧编码前设置输入 YUV 的颜色范围；开始编码后调用不再生效。
// 预分配编码器但尚未取得源 SPS 的调用方可在首帧前补齐该参数。
func (e *Encoder) SetFullRange(fullRange bool) {
	if !e.started {
		e.enc.param.FullRange = fullRange
	}
}

// encCheckCreateParams 校验创建参数,返回 C 错误码(0 = 合法)。
// 对应 C enc_check_create_params(11049-11083 行)。
// 裁剪说明:C 的 NULL 入参检查由 Go 值语义天然排除;
// max_long_term_reference_frames 上限检查(C 11068-11071 行)因参数未暴露
// (恒 0)不适用。
func encCheckCreateParams(par *CreateParam) int {
	if (par.VBVSizeBytes | par.GOP) < 0 {
		return statusBadParameter // 负的 GOP 或 VBV 尺寸
	}
	if par.Width <= 0 || par.Height <= 0 {
		return statusBadParameter // 非正帧尺寸
	}
	if uint32(par.ConstInputFlag|par.FineRateControlFlag|par.VBVOverflowEmptyFrameFlag|par.VBVUnderflowStuffingFlag) > 1 {
		return statusBadParameter // 任一标志不是 0 或 1
	}
	if (par.Width|par.Height)&1 != 0 {
		return statusSizeNotMultiple2 // 帧尺寸须为 2 的倍数
	}
	if (par.Width|par.Height)&15 != 0 && par.ConstInputFlag == 0 {
		// 输入缓冲复用作 scratch(const_input_flag == 0)时帧尺寸须为 16 的倍数
		return statusSizeNotMultiple16
	}
	if par.SliceCount != 0 && par.SliceCount != 1 && par.SliceCount != 2 && par.SliceCount != 4 {
		return statusBadParameter
	}
	return statusSuccess
}

// ioYuvSetPointers 在连续缓冲 base 上按 C 布局切出带 guard 边界的 YUV420 平面:
// 每平面有效区原点偏移 (行宽+1)*guard(前方 guard 整行 + 行内 guard 列),
// 行宽 s = 有效宽 + 2*guard,平面总占 s*(有效高 + 2*guard);
// 亮度平面切完后 guard/行宽/行高减半进入色度。
// 返回剩余缓冲起点,供 const_input 模式追加重建平面。
// 对应 C io_yuv_set_pointers(11032-11044 行);
// 原点偏移约定与 pixel.go 的 copyBorders(入参 originOff)一致。
func ioYuvSetPointers(base []byte, w int, h int, frm *IoYuv) []byte {
	s := w + (16 + 16) // guards
	guard := 16
	for i := 0; i < 3; i++ {
		plane := s * (h + 2*guard)
		frm.Stride[i] = s
		// 平面完整切片(含前后 guard),图像原点位于 planeOrigin 处;
		// 三索引切片限定 cap,防止 guard 写入越界到相邻平面
		frm.Yuv[i] = base[:plane:plane]
		base = base[plane:]
		if i == 0 {
			guard >>= 1
			s >>= 1
			h >>= 1
		}
	}
	return base
}

// encAlloc 分配持久帧缓冲,返回分配字节数(C 尺寸语义保留)。
// 单块缓冲容纳 nref_frames 份带 guard 的 YUV420:
// 每份 (nmbx+2)*(nmby+2)*384 字节,恰好覆盖 io_yuv_set_pointers 的
// Y 256 + U 64 + V 64 字节/宏块布局;nref_frames = 1 + max_long_term(恒 0)
// + const_input(denoise 已裁剪)。
// 对应 C enc_alloc(10988-11006 行);
// 裁剪说明:SVC 的 inp 缓冲分支(C 10999-11004 行)不翻译;
// C ALLOC 宏的 16 字节对齐由 Go make 的运行时对齐保证。
func encAlloc(enc *encoderT, par *CreateParam) int {
	nmbx := (par.Width + 15) >> 4
	nmby := (par.Height + 15) >> 4
	nrefFrames := 1 + encFlowB2I(par.ConstInputFlag != 0)
	size := (nmbx + 2) * (nmby + 2) * 384 * nrefFrames
	enc.ref.Yuv[0] = make([]byte, size) // C: ref.Yuv[0] 指向整块持久缓冲起点
	return size
}

// encAllocScratch 分配每帧编码的上下文缓冲,返回分配字节数。
// 对应 C enc_alloc_scratch(11011-11027 行)的 ALLOC 序列;
// C ALLOC(enc->scratch, sizeof(scratch_t)) 对应的 scratchT 在 encoderT 内
// 为值类型,零值即可用,无需显式分配。返回值仅为 out 缓冲尺寸
// (Go 无内存池布局需求,总数无消费方),C 尺寸语义保留在注释:
//   - out:   nmbx*nmby*(384+2+10)*3/2
//   - nnz:   nmbx*8+8
//   - mv_pred: (nmbx*4+8) 个 point_t
//   - i4x4mode: nmbx*4+4
//   - df_qp/mb_type/df_nzflag: 各 nmbx
//   - top_line: nmbx*32+32+16
func encAllocScratch(enc *encoderT, par *CreateParam) int {
	nmbx := (par.Width + 15) >> 4
	nmby := (par.Height + 15) >> 4
	outSize := nmbx * nmby * (384 + 2 + 10) * 3 / 2
	enc.out = make([]byte, outSize)
	enc.nal = *NewNALWriter(enc.out) // Annex-B 输出流,out 仅作初始容量
	enc.nnz = make([]uint8, nmbx*8+8)
	enc.mvPred = make([]Point, nmbx*4+8)
	enc.i4x4mode = make([]int32, nmbx*4+4)
	// C 8984: memset(enc->i4x4mode, -1, (nmbx+1)*4) — 初始帧内模式为"沿用预测器"
	for i := range enc.i4x4mode {
		enc.i4x4mode[i] = -1
	}
	enc.df.dfQP = make([]uint8, nmbx)
	enc.df.mbType = make([]int8, nmbx)
	enc.df.dfNzflag = make([]uint8, nmbx)
	enc.topLine = make([]uint8, nmbx*32+32+16)
	if par.CABAC {
		enc.cabacTop = make([]cabacMBState, nmbx)
	}
	// C 10542-10543 在 mb 层每宏块重设;pbest/ptest 固定指向暂存区前两段,
	// mbEncode 与模式决策通过交换二者滚动比较,此处仅完成初始绑定
	enc.pbest = enc.scratch.mbPixStore[:256]
	enc.ptest = enc.scratch.mbPixStore[256:512]
	return outSize
}

// encInitOne 初始化单层编码器:帧几何、MV 活动范围、参考/重建平面布局。
// inpBufFlag 仅服务 SVC 输入缓冲(C 11128-11138 行),裁剪后恒 0。
// 对应 C H264E_init_one(11106-11166 行);
// C 入口的 memset 清零由 Go 新建对象的零值天然满足。
// 裁剪说明:denoise 缓冲(C 11141-11148 行)、long-term 参考缓冲
// (C 11153-11164 行)与 SVC 分支删除。
func encInitOne(enc *encoderT, opt *CreateParam, inpBufFlag int) int {
	_ = inpBufFlag // SVC 裁剪:恒 0

	enc.frame.nmbx = (opt.Width + 15) >> 4
	enc.frame.nmby = (opt.Height + 15) >> 4
	enc.frame.nmb = enc.frame.nmbx * enc.frame.nmby
	enc.frame.w = enc.frame.nmbx * 16
	enc.frame.h = enc.frame.nmby * 16

	// MV 活动范围 = 帧矩形向四周扩 MV_GUARD*4(1/4 像素坐标);
	// qpel 限制框再向内收 4*4(供 1/4 像素插值滤波的取数范围)
	enc.frame.mvLimit.TL = point(-encFlowMvGuard*4, -encFlowMvGuard*4)
	enc.frame.mvQpelLimit.TL = mvAdd(enc.frame.mvLimit.TL, point(4*4, 4*4))
	enc.frame.mvLimit.BR = point((enc.frame.nmbx*16-(16-encFlowMvGuard))*4,
		(enc.frame.nmby*16-(16-encFlowMvGuard))*4)
	enc.frame.mvQpelLimit.BR = mvAdd(enc.frame.mvLimit.BR, point(-4*4, -4*4))

	// 非 16 对齐尺寸需在 SPS 中声明 cropping(C 11123 行)
	enc.frame.croppingFlag = encFlowB2I((opt.Width|opt.Height)&15 != 0)

	enc.param = *opt

	encAlloc(enc, opt)

	// 参考平面从单块缓冲头部切出(带 guard 边界);
	// denoise 缓冲分支(C 11141-11148 行)裁剪
	base := ioYuvSetPointers(enc.ref.Yuv[0], enc.frame.nmbx*16, enc.frame.nmby*16, &enc.ref)
	if enc.param.ConstInputFlag != 0 {
		// 输入不改写模式:重建平面追加在参考缓冲之后
		base = ioYuvSetPointers(base, enc.frame.nmbx*16, enc.frame.nmby*16, &enc.dec)
	}
	// long-term 参考缓冲序列(C 11153-11164 行)裁剪
	_ = base
	return statusSuccess
}

// spsLimitT SPS level 选择表的条目(对应 C encode_sps 内局部 struct limit_t)。
type spsLimitT struct {
	level      uint8  // level_idc
	constrains uint8  // constraint_set 标志字节
	maxFs      uint16 // 最大宏块帧数(MaxFS)
	maxVbvdiv5 uint16 // 最大 VBV 容量除以 5*1000/8 的商
	maxDpb     uint32 // 最大解码 picture buffer(宏块数)
}

// encFlowSpsLimit level 上限表(C 8847-8864 行),逐项与 C 一致。
var encFlowSpsLimit = [...]spsLimitT{
	{10, 0xE0, 99, 175 / 5, 396},
	{10, 0xF0, 99, 350 / 5, 396},
	{11, 0xE0, 396, 500 / 5, 900},
	{12, 0xE0, 396, 1000 / 5, 2376},
	{13, 0xE0, 396, 2000 / 5, 2376},
	{20, 0xE0, 396, 2000 / 5, 2376},
	{21, 0xE0, 792, 4000 / 5, 4752},
	{22, 0xE0, 1620, 4000 / 5, 8100},
	{30, 0xE0, 1620, 10000 / 5, 8100},
	{31, 0xE0, 3600, 14000 / 5, 18000},
	{32, 0xE0, 5120, 20000 / 5, 20480},
	{40, 0xE0, 8192, 25000 / 5, 32768},
	{41, 0xE0, 8192, 62500 / 5, 32768},
	{42, 0xE0, 8704, 62500 / 5, 34816},
	{50, 0xE0, 22080, 135000 / 5, 110400},
	{51, 0xE0, 36864, 240000 / 5, 184320},
}

// encodeSps 写出序列参数集(对应 C encode_sps,8837-8938 行)。
// profileIdc 为 profile_idc(66 = baseline);SVC 的 SCALABLE_BASELINE 分支
// (C 8882-8891、8911-8936 行)随 num_layers=1 裁剪,nal 头恒 0x67;
// num_ref_frames 与 DPB 检查中的 max_long_term_reference_frames 恒 0。
func encodeSps(enc *encoderT, profileIdc int) {
	// level 选择:取第一个满足帧尺寸/VBV/DPB 约束的 level(C 8867-8872 行);
	// 末项 level == 51 使循环必然终止,DPB 检查的乘子为 max_long_term+1 = 1
	plim := 0
	for encFlowSpsLimit[plim].level < 51 &&
		(enc.frame.nmb > int(encFlowSpsLimit[plim].maxFs) ||
			enc.param.VBVSizeBytes > int(encFlowSpsLimit[plim].maxVbvdiv5)*(5*1000/8) ||
			enc.frame.nmb*(0+1) > int(encFlowSpsLimit[plim].maxDpb)) {
		plim++
	}

	enc.nal.Start(0x67) // C: 0x67 | (profile_idc == SCALABLE_BASELINE)*8,SVC 裁剪
	w := enc.nal.Bits()
	w.PutBits(8, uint32(profileIdc)) // profile_idc,66 = baseline
	// constraint 标志:非 SVC profile 时掩码为 4(C 8876 行)
	w.PutBits(8, uint32(encFlowSpsLimit[plim].constrains&uint8(encFlowB2I(profileIdc != encFlowScalableBaseline)*4)))
	w.PutBits(8, uint32(encFlowSpsLimit[plim].level)) // level_idc
	w.PutGolomb(uint32(enc.param.SPSID))              // seq_parameter_set_id

	// SVC 专属语法(C 8882-8891 行)裁剪

	w.PutGolomb(log2MaxFrameNumMinus4)                // log2_max_frame_num_minus4(C 8835 行宏)
	w.PutGolomb(2)                                    // pic_order_cnt_type
	w.PutGolomb(1 + 0)                                // num_ref_frames = 1 + max_long_term(恒 0)
	w.PutU1(0)                                        // gaps_in_frame_num_value_allowed_flag
	w.PutGolomb(uint32((enc.param.Width+15)>>4 - 1))  // pic_width_in_mbs_minus1
	w.PutGolomb(uint32((enc.param.Height+15)>>4 - 1)) // pic_height_in_map_units_minus1
	// frame_mbs_only_flag | direct_8x8_inference_flag | frame_cropping_flag(C 8898 行)
	w.PutBits(3, uint32(6+enc.frame.croppingFlag))
	if enc.frame.croppingFlag != 0 {
		w.PutGolomb(0)                                             // frame_crop_left_offset
		w.PutGolomb(uint32((enc.frame.w - enc.param.Width) >> 1))  // frame_crop_right_offset
		w.PutGolomb(0)                                             // frame_crop_top_offset
		w.PutGolomb(uint32((enc.frame.h - enc.param.Height) >> 1)) // frame_crop_bottom_offset
	}
	if enc.param.FullRange {
		w.PutU1(1)      // vui_parameters_present_flag
		w.PutU1(0)      // aspect_ratio_info_present_flag
		w.PutU1(0)      // overscan_info_present_flag
		w.PutU1(1)      // video_signal_type_present_flag
		w.PutBits(3, 5) // video_format = unspecified
		w.PutU1(1)      // video_full_range_flag
		w.PutU1(0)      // colour_description_present_flag
		w.PutU1(0)      // chroma_loc_info_present_flag
		w.PutU1(0)      // timing_info_present_flag
		w.PutU1(0)      // nal_hrd_parameters_present_flag
		w.PutU1(0)      // vcl_hrd_parameters_present_flag
		w.PutU1(0)      // pic_struct_present_flag
		w.PutU1(0)      // bitstream_restriction_flag
	} else {
		w.PutU1(0) // vui_parameters_present_flag
	}

	// SVC 专属语法(C 8911-8936 行)裁剪

	enc.nal.End()
}

// encodePps 写出图像参数集(对应 C encode_pps,8944-8973 行)。
// DQP_CHROMA = 0(C 7823 行宏),尾部 5 位按 C 的常量捷径 0x1C 一次写出,
// 展开即 pic_init_qs_minus26 = 0、chroma_qp_index_offset = 0、
// deblocking_filter_control_present_flag = 1、constrained_intra_pred_flag = 0、
// redundant_pic_cnt_present_flag = 0。
func encodePps(enc *encoderT, ppsID int) {
	enc.nal.Start(0x68)
	w := enc.nal.Bits()
	w.PutGolomb(uint32(enc.param.SPSID*4 + ppsID)) // pic_parameter_set_id
	w.PutGolomb(uint32(enc.param.SPSID))           // seq_parameter_set_id
	if enc.param.CABAC {
		w.PutU1(1) // entropy_coding_mode_flag(CABAC)
	} else {
		w.PutU1(0) // entropy_coding_mode_flag(CAVLC)
	}
	w.PutU1(0)                                  // pic_order_present_flag
	w.PutGolomb(0)                              // num_slice_groups_minus1
	w.PutGolomb(0)                              // num_ref_idx_l0_active_minus1
	w.PutGolomb(0)                              // num_ref_idx_l1_active_minus1
	w.PutU1(0)                                  // weighted_pred_flag
	w.PutBits(2, 0)                             // weighted_bipred_idc
	w.PutSGolomb(int32(enc.sps.picInitQP - 26)) // pic_init_qp_minus26
	// DQP_CHROMA = 0 常量捷径(C 8965 行):
	// pic_init_qs_minus26 | chroma_qp_index_offset | deblock_control | constrained | redundant
	w.PutBits(5, 0x1C)
	enc.nal.End()
}

// encodeOne 编码单帧主体:slice 类型裁决、码控帧启动、VBV 溢出透明帧分支、
// 参考标记状态机与重建帧落参考。
// 对应 C H264E_encode_one(11274-11423 行)。
// 参数对应:C frame_type → frameType(GOP 决策后的值,已同步到
// enc.runParam.FrameType 供 encodeSlice 读取);
// C opt->frame_type → origFrameType(原始运行参数,仅用于 GOP 回绕判断,
// C 11408 行);C pps_id → ppsID;C enc_type → encType(恒 0,SVC 裁剪后无用)。
// 裁剪说明:long-term 激活/停用 SWAP(C 11285-11292、11395-11402、11413-11419
// 行)与 lt_used 数组(C 11381、11387 行)按 max_long_term_reference_frames = 0
// 删除;is_refers_to_long_term 恒 0(C 11556-11560 行,推导见 EncodeFrame),
// rcFrameStart/rcFrameEnd 随之省参;多线程分支按帧级码控约束保守复用 slice worker。
func encodeOne(enc *encoderT, origFrameType int, frameType int, longTermIdxUse int, longTermIdxUpdate int, ppsID int, encType int) error {
	// slice 类型裁决(C 11280 行):use < 0 → I slice
	if longTermIdxUse < 0 {
		enc.slice.typ = sliceTypeI
	} else {
		enc.slice.typ = sliceTypeP
	}
	rcFrameStart(enc, encFlowB2I(longTermIdxUse < 0))

	enc.mb.x = 0
	enc.mb.y = 0
	enc.mb.num = 0

	// 标准时序去块:帧前重置逐宏块参数重放缓冲(仅去块启用时有意义)
	if enc.speed.disableDeblock == 0 {
		dfResetPicture(&enc.df, enc.frame.nmb, enc.frame.nmbx)
	}

	// long-term 参考缓冲激活(C 11285-11292 行)裁剪:use > 0 恒不成立

	if enc.param.VBVSizeBytes != 0 && longTermIdxUse == 0 && longTermIdxUpdate <= 0 &&
		enc.rc.vbvBits-enc.runParam.DesiredFrameBytes*8 > enc.param.VBVSizeBytes*8 {
		// VBV 溢出:编码透明帧(整帧 skip 游程 + dec 复制参考图像)
		encodeSliceHeader(enc, frameType, ppsID)
		if enc.param.CABAC {
			for i := 0; i < enc.frame.nmb; i++ {
				if i > 0 {
					enc.cabac.Terminal()
				}
				enc.cabac.Decision(11, true)
			}
			enc.mb.skipRun = enc.frame.nmb
			cabacEndSlice(enc)
		} else {
			enc.mb.skipRun = enc.frame.nmb
			enc.nal.Bits().PutGolomb(uint32(enc.mb.skipRun)) // UE(skip_run)
			enc.nal.End()
		}
		enc.outPos = len(enc.nal.out)
		for i, k := 0, 16; i < 3; i, k = i+1, 8 {
			pixCopyPic(enc.dec.Yuv[i], enc.dec.Stride[i], enc.ref.Yuv[i][planeOrigin(&enc.ref, i):], enc.ref.Stride[i],
				enc.frame.nmbx*k, enc.frame.nmby*k)
		}
	} else {
		if sliceCount := parallelSliceCount(enc); sliceCount > 1 {
			if err := encodeSlicesParallel(enc, sliceCount); err != nil {
				return err
			}
		} else {
			encodeSlice(enc)
		}
		// slice 头 nal_start 到 NAL 收尾的字节数在此结算,保证 rcFrameEnd 的
		// VBV 水位按真实输出结算(C 由 nal_end 内部维护 out_pos)
		enc.outPos = len(enc.nal.out)
	}

	// 参考缓冲标记状态机(C 11377-11391 行)
	if frameType == frameTypeKey {
		// KEY 帧重置:lt_used 清零(C 11381 行)裁剪,仅保留短期标记复位
		enc.shortTermUsed = 0
	}
	// update > 0 时置 lt_used[update-1](C 11385-11387 行)裁剪
	if longTermIdxUpdate == 0 {
		enc.shortTermUsed = 1
	}

	// 标准时序去块:一帧全部宏块重构完成后,对重建帧按光栅序执行去块滤波,
	// 再落参考缓冲。滤波读取/修改 enc.dec(与逐宏块路径同一重建平面);
	// VBV 透明帧分支无编码宏块(无参数记录),自然跳过。
	if enc.speed.disableDeblock == 0 {
		deblockPicture(enc)
	}

	rcFrameEnd(enc, encFlowB2I(longTermIdxUse == -1), encFlowB2I(enc.mb.skipRun == enc.frame.nmb))

	// long-term 停用 SWAP(C 11395-11402 行)裁剪

	if longTermIdxUpdate != -1 {
		pixCopyReconPicToRef(enc)

		// GOP 回绕(C 11408 行):帧数计满 GOP 且运行参数未显式指定帧类型时,
		// 下一帧回到 IDR;C 的 ++num 先自增再比较
		enc.frame.num++
		if enc.frame.num >= enc.param.GOP && enc.param.GOP != 0 && origFrameType == frameTypeDefault {
			enc.frame.num = 0
		}

		// long-term 更新 SWAP(C 11413-11419 行)裁剪
	}
	return nil
}

// checkParametersAlign 校验输入平面指针对齐。
// 对应 C check_parameters_align(11425-11448 行);
// 裁剪说明:C 在 NEON/SSE2 构建下要求 8 字节对齐,纯 Go 实现无 SIMD 路径,
// min_align 恒 0;denoise 相关的对齐豁免分支(C 11432-11435 行)随 denoise
// 裁剪消失。函数保留骨架,恒返回 SUCCESS。
func checkParametersAlign(opt *CreateParam, in *IoYuv) int {
	_, _ = opt, in
	return statusSuccess
}

// EncodeFrame 编码一帧,返回 Annex-B 裸流切片与错误。
// 返回切片与编码器内部输出缓冲共享,仅在下次 EncodeFrame/SetVBVState 前有效,
// 需要保留时由调用方自行拷贝(与 C 的 coded_data 指针语义一致)。
// 对应 C H264E_encode(11454-11661 行)。
// 裁剪说明:每帧的 enc_alloc_scratch 重设与 denoise 滤波(C 11470、11484-11497
// 行)删除;SVC 下采样与双层编码(C 11613-11652 行)删除,恒单层
// H264E_encode_one 路径;GOLDEN/RECOVERY 帧类型经 C 原有检查返回
// BAD_FRAME_TYPE(CUSTOM 的 long_term 入参未暴露,按 C default 分支 = I 语义)。
func (e *Encoder) EncodeFrame(run RunParam, yuv IoYuv) ([]byte, error) {
	enc := &e.enc

	if code := checkParametersAlign(&enc.param, &yuv); code != statusSuccess {
		return nil, statusError(code)
	}
	e.started = true
	// C 11470 行的 enc_alloc_scratch 重设:Go 切片一次分配,无需每帧重设

	enc.inp = yuv // C 11482 行

	// 输出位缓冲复位(C 11499 行 out_pos = 0)
	enc.outPos = 0
	enc.nal.out = enc.nal.out[:0]
	enc.nal.nalStart = 0

	enc.runParam = run // 运行参数本地副本(C 11503 行)

	// 静默修正无效 QP(C 11508-11515 行)
	if enc.runParam.QPMax == 0 || enc.runParam.QPMax > 51 {
		enc.runParam.QPMax = 51
	}
	if enc.runParam.QPMin == 0 || enc.runParam.QPMin < rcMinQP {
		enc.runParam.QPMin = rcMinQP
	}

	// 去块滤波开关决策:RunParam.Deblock 显式置位时优先,解除速度档 8/10 的
	// 默认禁用(解耦速度与去块);未置位时保持存量行为(速度档 8/10 关闭去块)。
	if run.Deblock {
		enc.speed.disableDeblock = 0
	} else {
		enc.speed.disableDeblock = 0
		if run.EncodeSpeed == 8 || run.EncodeSpeed == 10 {
			enc.speed.disableDeblock = 1
		}
	}

	if enc.param.ConstInputFlag == 0 {
		// 输入缓冲复用作 scratch:重建直接写入用户输入平面(C 11519-11523 行)
		enc.dec = yuv
	}

	// 帧类型决策(C 11526-11530 行):DEFAULT 按帧序取 KEY/P(GOP 决策)
	origFrameType := run.FrameType // C 的 opt->frame_type,仅用于 GOP 回绕判断
	frameType := run.FrameType
	if frameType == frameTypeDefault {
		if enc.frame.num != 0 {
			frameType = frameTypeP
		} else {
			frameType = frameTypeKey
		}
	}

	// 由帧类型推导 long-term 索引(C 11534-11554 行):
	// 0 = 短期参考,-1 = 不使用;KEY 的 update 恒 0(max_long_term = 0)
	var longTermIdxUse, longTermIdxUpdate int
	switch frameType {
	case frameTypeKey: // 6:随机接入点
		longTermIdxUse, longTermIdxUpdate = -1, 0
	case frameTypeI: // 5:帧内帧
		longTermIdxUse, longTermIdxUpdate = -1, 0
	case 4: // H264E_FRAME_TYPE_GOLDEN:依赖 long-term 缓冲,经 C 原有检查拒绝
		longTermIdxUse, longTermIdxUpdate = 1, 1
	case 3: // H264E_FRAME_TYPE_RECOVERY:同上
		longTermIdxUse, longTermIdxUpdate = 1, 0
	case frameTypeP: // 2:帧间帧,引用最近更新的短期参考
		longTermIdxUse, longTermIdxUpdate = enc.mostRecentRefFrameIdx, 0
	case 1: // H264E_FRAME_TYPE_DROPPABLE:引用短期参考但不更新
		longTermIdxUse, longTermIdxUpdate = enc.mostRecentRefFrameIdx, -1
	default: // C default 与 I 同分支;CUSTOM(99)的 long_term 入参未暴露,按此裁剪
		longTermIdxUse, longTermIdxUpdate = -1, 0
	}

	// is_refers_to_long_term(C 11556-11560 行)恒 0:
	// use 仅取 -1(直接 false)或 mostRecentRefFrameIdx(裁剪配置下 update 恒
	// 0/-1,most_recent 恒 0,二者相等 → false),rcFrameStart/rcFrameEnd 省参

	if longTermIdxUpdate >= 0 {
		enc.mostRecentRefFrameIdx = longTermIdxUpdate // C 11562-11565 行
	}

	// 决策后帧类型同步到运行参数副本:slice.go 的 encodeSlice(enc) 单参约定下,
	// encodeSliceHeader 由此读取 KEY/非 KEY 与 idr 语义
	enc.runParam.FrameType = frameType

	if frameType == frameTypeKey {
		// 关键帧初始 QP:30 与运行参数 QP 范围取交(C 11566-11575 行)
		picInitQP := 30
		if picInitQP > enc.runParam.QPMax {
			picInitQP = enc.runParam.QPMax
		}
		if picInitQP < enc.runParam.QPMin {
			picInitQP = enc.runParam.QPMin
		}
		enc.sps.picInitQP = picInitQP
		enc.nextIdrPicId ^= 1 // 连续 IDR 交替 idr_pic_id
		enc.frame.num = 0

		// SPS/PPS 在每个 IDR 前输出(C 11595-11598 行,SVC 双参数集分支裁剪)
		profileIDC := 66
		if enc.param.CABAC {
			profileIDC = 77
		}
		encodeSps(enc, profileIDC)
		encodePps(enc, 0)
	} else {
		// 非关键帧:参数集未初始化或 long-term 索引越界均拒绝(C 11599-11611 行)
		if enc.sps.picInitQP == 0 {
			return nil, statusError(statusBadFrameType)
		}
		if longTermIdxUse > 0 || longTermIdxUpdate > 0 || longTermIdxUse > encFlowMaxLongTermFrames {
			return nil, statusError(statusBadFrameType)
		}
	}

	// 单层路径(C 11653-11656 行):pps_id = sps_id*4 + 0,enc_type = 0
	if err := encodeOne(enc, origFrameType, frameType, longTermIdxUse, longTermIdxUpdate, enc.param.SPSID*4+0, 0); err != nil {
		return nil, err
	}

	return enc.nal.Bytes(), nil // C 11658-11659 行
}

// SetVBVState 运行中调整 VBV 模型参数(对应 C H264E_set_vbv_state,11698-11713 行)。
// vbvSizeBytes 为新 VBV 容量(字节);vbvFullnessBytes 为新填充水位(字节),
// 负值表示保持不变。
func (e *Encoder) SetVBVState(vbvSizeBytes int, vbvFullnessBytes int) {
	e.enc.param.VBVSizeBytes = vbvSizeBytes
	if vbvFullnessBytes >= 0 {
		e.enc.rc.vbvBits = vbvFullnessBytes * 8
		e.enc.rc.vbvTargetLevel = e.enc.rc.vbvBits
	}
}
