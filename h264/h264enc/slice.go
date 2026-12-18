package h264enc

// slice.go slice 头语法元素写出与帧级宏块主循环,
// 对应 C minih264e.h 的 encode_slice_header(8979-9170 行)与
// encode_slice(11206-11258 行)。
//
// 主要模块划分:
//   - 常量:slice 类型(C 7807-7808)、NNZ_NA(C 7810)、frame_num 位宽(C 8835)
//   - encodeSliceHeader:slice 上下文复位 + slice 头语法元素
//   - encodeSlice:按行遍历宏块逐个 mbEncode、单 NALU 字节上限截断、
//     skip_run 游程补写与 NAL 收尾
//
// 移植裁剪:
//   - SVC:H264E_SVC_API 的 prefix NAL(C 8990-9019)与 enc_type != 0 的
//     scalable 扩展头(C 9024-9041、9132-9169)整体删除,仅保留 AVC 主路径;
//   - long-term reference:max_long_term_reference_frames = 0 时,C 顶层
//     H264E_encode(11537-11541 行)对 I/KEY/P 帧给出的 long_term_idx_use/
//     long_term_idx_update 组合恒为 -1/0/0,两个形参随之删除,但其派生的
//     语法元素(NAL header 的 nal_ref_idc、ref_pic_list_modification、
//     dec_ref_pic_marking)仍按 C 原样写出,保证 bit-exact;
//   - 多线程:并行 slice 的 disable_deblocking_filter_idc 固定写 2,其余码流语法共用此实现;
//     worker 包装与私有状态分配见 slice_parallel.go。

// slice 类型常量(C 7807-7808 行)。
const (
	sliceTypeP = 0 // P slice
	sliceTypeI = 2 // I slice
)

// nnzNA 非零系数上下文的"不可用"标记(C NNZ_NA,7810 行)。
// 去块滤波忽略 slice 边界但使用自己的 nnz,slice 头复位时预填该值。
const nnzNA = 64

// log2MaxFrameNumMinus4 frame_num 语法元素位宽 = 4 + 该值(C 8835 行宏,
// 与 encode_sps 中写出的 log2_max_frame_num_minus4 保持一致)。
const log2MaxFrameNumMinus4 = 1

// encodeSliceHeader 写出 slice 头并复位 slice 级上下文。
// 对应 C encode_slice_header(8979-9170 行);
// 裁剪说明:long_term_idx_use/long_term_idx_update/enc_type 形参按取值
// 常量化展开(见文件头裁剪说明),frameType 取 frameType* 常量。
func encodeSliceHeader(enc *encoderT, frameType int, ppsID int) {
	// slice reset(C 8981-8985)
	enc.slice.startMbNum = enc.mb.num
	enc.mb.skipRun = 0
	// C 8984:memset(enc->i4x4mode, -1, (nmbx+1)*4) 按字节填 0xFF,
	// 等价于每个 int32 元素为 -1(每字节存放一个 4x4 块的帧内模式,
	// 打包访问约定见 intra.go)
	for i := 0; i < enc.frame.nmbx+1; i++ {
		enc.i4x4mode[i] = -1
	}
	// C 8985:memset(enc->nnz, NNZ_NA, (nmbx+1)*8),按字节填 NNZ_NA。
	// CABAC 的 P slice 不可用邻块按 0 初始化，I slice 保持 64。
	initialNNZ := uint8(nnzNA)
	if enc.param.CABAC && enc.slice.typ == sliceTypeP {
		initialNNZ = 0
	}
	for i := 0; i < (enc.frame.nmbx+1)*8; i++ {
		enc.nnz[i] = initialNNZ
	}

	// NAL header(C 9021):nal_unit_type KEY = 5(IDR)、其余 = 1;
	// nal_ref_idc 位:C 中 (long_term_idx_update >= 0 ? 0x60 : 0),
	// 裁剪后 update 恒 0,恒带 0x60(参考帧,0x60>>5 = 3)
	isKey := frameType == frameTypeKey
	nalType := 1
	if isKey {
		nalType = 5
	}
	enc.nal.Start(byte(nalType | 0x60))

	w := enc.nal.Bits()
	w.PutGolomb(uint32(enc.slice.startMbNum)) // first_mb_in_slice
	w.PutGolomb(uint32(enc.slice.typ))        // slice_type
	w.PutGolomb(uint32(ppsID))                // pic_parameter_set_id
	// frame_num(C 9048):U(4 + log2_max_frame_num_minus4, num & ((1<<width)-1))
	w.PutBits(4+log2MaxFrameNumMinus4, uint32(enc.frame.num)&((1<<uint(log2MaxFrameNumMinus4+4))-1))
	if isKey {
		w.PutGolomb(uint32(enc.nextIdrPicId)) // idr_pic_id(C 9051)
	}
	// quality_id 恒 0(C 8835 行宏),!quality_id 恒真(C 9054)
	if enc.slice.typ == sliceTypeP {
		// C 9065:num_ref_idx_active_override_flag 与
		// ref_pic_list_modification_flag_l0 合并一次 U(2) 写出;
		// 修改标志 = (long_term_idx_use > 0),裁剪后 use 恒 <= 0 → 两标志均 0
		w.PutBits(2, 0)
	}
	// dec_ref_pic_marking(C 9075-9109):update 恒 0(>= 0),恒进入
	if isKey {
		// C 9082:no_output_of_prior_pics_flag | long_term_reference_flag;
		// max_long_term_reference_frames = 0 → long_term_reference_flag 恒 0
		w.PutBits(2, 0)
	} else {
		// C 9085-9086:adaptive_ref_pic_marking_mode_flag = (update > 0) = 0,
		// 为 0 时不写 marking 循环
		w.PutU1(0)
	}
	if enc.param.CABAC && enc.slice.typ != sliceTypeI {
		w.PutGolomb(0) // cabac_init_idc，首期固定使用 P 片初始化表 0
	}
	// slice_qp_delta(C 9111)
	w.PutSGolomb(int32(enc.rc.prevQP - enc.sps.picInitQP))
	// 并行 slice 启用 idc=2,保留 slice 内滤波并禁止跨 slice 滤波;速度档禁用滤波时仍写 idc=1。
	deblockIDC := enc.speed.disableDeblock
	if enc.slice.parallel && deblockIDC == 0 {
		deblockIDC = 2
	}
	w.PutGolomb(uint32(deblockIDC))
	if enc.speed.disableDeblock != 1 {
		// C 9128:ALPHA_OFS = BETA_OFS = 0(C 7821-7822),
		// slice_alpha_c0_offset_div2 与 slice_beta_offset_div2 合并写常量 3
		w.PutBits(2, 3)
	}
	// SVC 裁剪:C 9132-9169 enc_type != 0 的 inter-layer 扩展语法删除
	if enc.param.CABAC {
		cabacInitSlice(enc)
	}
}

// encodeSlice 编码一帧:先写 slice 头,再按行遍历宏块逐个 mbEncode,
// 超过 desired_nalu_bytes 上限时截断另起新 slice,最后补写最后一个
// skip_run 游程并收尾 NAL,恢复 dec 帧原点。
// 对应 C encode_slice(11206-11258 行);
// 裁剪说明:long_term_idx_use/long_term_idx_update/enc_type 形参删除,
// C 11260-11272 的多线程包装由 slice_parallel.go 以 Go worker 实现。
// 帧类型与 pps_id 来源:C 顶层 H264E_encode 调用前解析(11526-11530、
// 11655 行)——frameTypeDefault 按 frame.num 取 KEY/P,
// pps_id = sps_id*4 + 0;此处按相同规则推导,保持 encodeSlice(enc) 单参签名。
func encodeSlice(enc *encoderT) {
	frameType := enc.runParam.FrameType
	if frameType == frameTypeDefault {
		// C 11527-11530:非首帧编码 P 帧,首帧编码 IDR
		if enc.frame.num != 0 {
			frameType = frameTypeP
		} else {
			frameType = frameTypeKey
		}
	}
	ppsID := enc.param.SPSID * 4 // C 11655:enc->param.sps_id*4 + 0

	encodeSliceHeader(enc, frameType, ppsID)

	// dec 约定:恒为帧基址,不随宏块推进(C 的指针推进是实现便利,Go 侧由
	// decMb 按宏块坐标定位,deblock 的邻像素负偏移访问依赖帧基址切片)

	for { // encode row
		for { // encode macroblock
			// C 11215-11221:超出单 NALU 字节上限时另起新 slice。
			// C 的 get_pos_bits 含 nal_start 写入的 8 位 NAL header,
			// Go 的 NALWriter.Bits() 从 0 起计,补 8 位保持截断时机一致
			if !enc.param.CABAC && enc.runParam.DesiredNaluBytes != 0 &&
				enc.nal.Bits().PosBits()+8 > enc.runParam.DesiredNaluBytes*8 {
				// start new slice
				enc.nal.End()
				enc.outPos = len(enc.nal.out) // 同步输出水位,保证 rcMbEnd 的码字统计与 C 一致
				encodeSliceHeader(enc, frameType, ppsID)
			}

			mbEncode(enc)

			enc.mb.num++ // before rc_mb_end(C 11229)
			if enc.param.FineRateControlFlag != 0 {
				rcMbEnd(enc)
			}
			// C 11234:} while (++enc->mb.x < enc->frame.nmbx)
			enc.mb.x++
			if enc.mb.x >= enc.frame.nmbx {
				break
			}
		}

		// start new row(C 11241-11244):x 归零、nnz 左缘 8 字节与 i4x4mode[0] 复位;
		// C 以 uint32 写 0x01010101*NNZ_NA,等价于每字节 NNZ_NA
		enc.mb.x = 0
		if enc.param.CABAC {
			enc.cabacLeftValid = false
		}
		leftNNZ := uint8(nnzNA)
		if enc.param.CABAC && enc.slice.typ == sliceTypeP {
			leftNNZ = 0
		}
		for i := 0; i < 8; i++ {
			enc.nnz[i] = leftNNZ
		}
		enc.i4x4mode[0] = -1

		// C 11246:} while (++enc->mb.y < enc->frame.nmby)
		enc.mb.y++
		if enc.mb.y >= enc.frame.nmby {
			break
		}
	}

	// CABAC 的 skip_flag 已逐宏块写出；CAVLC 在此补写最后一个 skip_run 游程。
	if !enc.param.CABAC && enc.mb.skipRun != 0 {
		enc.nal.Bits().PutGolomb(uint32(enc.mb.skipRun))
	}

	if enc.param.CABAC {
		cabacEndSlice(enc)
	} else {
		enc.nal.End()
	}
	enc.outPos = len(enc.nal.out) // 同步输出水位(C 由 nal_end 维护 enc->out_pos)
}
