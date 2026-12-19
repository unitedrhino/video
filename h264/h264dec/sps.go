// Package h264dec
//
// 本文件翻译 h264bsd 的序列参数集(SPS)与 VUI 参数解析模块。
// Ported from h264bsd (Android Open Source Project, Apache 2.0) via oneam/h264bsd。
// 对应 C 文件清单:
//   - .reference/h264bsd/src/h264bsd_seq_param_set.c(h264bsdDecodeSeqParamSet、GetDpbSize、h264bsdCompareSeqParamSets)
//   - .reference/h264bsd/src/h264bsd_vui.c(h264bsdDecodeVuiParameters、DecodeHrdParameters)
package h264dec

// ---------------------------------------------------------------------------
// 模块私有常量
// ---------------------------------------------------------------------------

// INVALID_DPB_SIZE GetDpbSize 的"非法 DPB 尺寸"哨兵返回值,表示 levelIdc 非法
// 或图像尺寸超出该级别支持上限(C: h264bsd_seq_param_set.c 52 行匿名枚举)。
const INVALID_DPB_SIZE = 0x7FFFFFFF

// MAX_PIC_SIZE_IN_MBS 单幅画面宏块总数上限,取 H.264 支持的最大画面尺寸
// (级别 5.1 的 36864 个宏块,对应 4096x2304)。用于 SPS 宽高解析后的钳制,
// 防止 Exp-Golomb 码号回绕或乘积超出时在 DPB 计算与参数集激活分配阶段崩溃。
const MAX_PIC_SIZE_IN_MBS = 36864

// 以下三个常量为 vui.c 模块私有宏(C: h264bsd_vui.c 51-53 行)。
const MAX_DPB_SIZE = 16 // DPB 容量上限(帧)
const MAX_BR = 240000   // 级别 5.1 的 MaxBR(CPB 比特率上限基数)
const MAX_CPB = 240000  // 级别 5.1 的 MaxCPB(CPB 容量上限基数)

// flagU32 表达 C 中处处出现的三目运算 (cond == 1) ? HANTRO_TRUE : HANTRO_FALSE,
// 纯语法等价转换,语义与逐处展开的 if/else 完全一致(C 源无对应函数)。
func flagU32(cond bool) u32 {
	if cond {
		return HANTRO_TRUE
	}
	return HANTRO_FALSE
}

// ---------------------------------------------------------------------------
// h264bsd_seq_param_set.c
// ---------------------------------------------------------------------------

// H264bsdDecodeSeqParamSet 从码流解码序列参数集(SPS)。
//
// POC 类型为 1 且 numRefFramesInPicOrderCntCycle > 0 时,为 offsetForRefFrame
// 数组分配内存。C 中 ALLOCATE 失败返回 MEMORY_ALLOCATION_ERROR 的分支在 Go 中
// 不可达(make 失败直接 panic),故省略。
//
// 参数 pStrmData 位流读取游标;参数 pSeqParamSet 解码结果写入此结构(先整体清零)。
// 返回 HANTRO_OK 成功;HANTRO_NOK 信息非法或流提前结束;MEMORY_ALLOCATION_ERROR
// 在 Go 中不会返回(C 语义保留说明)。
//
// C: h264bsd_seq_param_set.c 84 行 h264bsdDecodeSeqParamSet
func H264bsdDecodeSeqParamSet(pStrmData *StrmDataT, pSeqParamSet *SeqParamSetT) u32 {

	// C: u32 tmp, i, value;
	var tmp u32
	var value u32
	var i u32

	// C: memset(pSeqParamSet, 0, sizeof(seqParamSet_t));
	*pSeqParamSet = SeqParamSetT{}

	// profile_idc
	tmp = H264bsdGetBits(pStrmData, 8)
	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}
	// C: if (tmp != 66) DEBUG(("NOT BASELINE PROFILE %d\n", tmp)); — DEBUG 检查已删除
	if tmp != 66 {
		// 非 baseline 档次,C 版仅 DEBUG 打印,不影响解码
	}
	pSeqParamSet.ProfileIdc = tmp

	// constrained_set0_flag(返回值被后续读取覆盖,C 亦不检查)
	tmp = H264bsdGetBits(pStrmData, 1)
	// constrained_set1_flag(同上)
	tmp = H264bsdGetBits(pStrmData, 1)
	// constrained_set2_flag
	tmp = H264bsdGetBits(pStrmData, 1)

	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}

	// reserved_zero_5bits,按标准这些位的值应被忽略
	tmp = H264bsdGetBits(pStrmData, 5)
	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}

	tmp = H264bsdGetBits(pStrmData, 8)
	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}
	pSeqParamSet.LevelIdc = tmp

	tmp = H264bsdDecodeExpGolombUnsigned(pStrmData,
		&pSeqParamSet.SeqParameterSetId)
	if tmp != HANTRO_OK {
		return tmp
	}
	// C: EPRINT("seq_param_set_id") 已删除
	if pSeqParamSet.SeqParameterSetId >= MAX_NUM_SEQ_PARAM_SETS {
		return HANTRO_NOK
	}

	// log2_max_frame_num_minus4
	tmp = H264bsdDecodeExpGolombUnsigned(pStrmData, &value)
	if tmp != HANTRO_OK {
		return tmp
	}
	// C: EPRINT("log2_max_frame_num_minus4") 已删除
	if value > 12 {
		return HANTRO_NOK
	}
	// maxFrameNum = 2^(log2_max_frame_num_minus4 + 4)
	pSeqParamSet.MaxFrameNum = u32(1) << (value + 4)

	// 合法 POC 类型为 0、1、2
	tmp = H264bsdDecodeExpGolombUnsigned(pStrmData, &value)
	if tmp != HANTRO_OK {
		return tmp
	}
	// C: EPRINT("pic_order_cnt_type") 已删除
	if value > 2 {
		return HANTRO_NOK
	}
	pSeqParamSet.PicOrderCntType = value

	if pSeqParamSet.PicOrderCntType == 0 {
		// log2_max_pic_order_cnt_lsb_minus4
		tmp = H264bsdDecodeExpGolombUnsigned(pStrmData, &value)
		if tmp != HANTRO_OK {
			return tmp
		}
		// C: EPRINT("log2_max_pic_order_cnt_lsb_minus4") 已删除
		if value > 12 {
			return HANTRO_NOK
		}
		// maxPicOrderCntLsb = 2^(log2_max_pic_order_cnt_lsb_minus4 + 4)
		pSeqParamSet.MaxPicOrderCntLsb = u32(1) << (value + 4)
	} else if pSeqParamSet.PicOrderCntType == 1 {
		tmp = H264bsdGetBits(pStrmData, 1)
		if tmp == END_OF_STREAM {
			return HANTRO_NOK
		}
		pSeqParamSet.DeltaPicOrderAlwaysZeroFlag = flagU32(tmp == 1)

		tmp = H264bsdDecodeExpGolombSigned(pStrmData,
			&pSeqParamSet.OffsetForNonRefPic)
		if tmp != HANTRO_OK {
			return tmp
		}

		tmp = H264bsdDecodeExpGolombSigned(pStrmData,
			&pSeqParamSet.OffsetForTopToBottomField)
		if tmp != HANTRO_OK {
			return tmp
		}

		tmp = H264bsdDecodeExpGolombUnsigned(pStrmData,
			&pSeqParamSet.NumRefFramesInPicOrderCntCycle)
		if tmp != HANTRO_OK {
			return tmp
		}
		// C: EPRINT("num_ref_frames_in_pic_order_cnt_cycle") 已删除
		if pSeqParamSet.NumRefFramesInPicOrderCntCycle > 255 {
			return HANTRO_NOK
		}

		if pSeqParamSet.NumRefFramesInPicOrderCntCycle != 0 {
			// C: ALLOCATE(offsetForRefFrame, numRefFramesInPicOrderCntCycle, i32);
			// 内存分配失败返回 MEMORY_ALLOCATION_ERROR 的分支不可达(make 失败即 panic)
			pSeqParamSet.OffsetForRefFrame =
				make([]i32, pSeqParamSet.NumRefFramesInPicOrderCntCycle)

			for i = 0; i < pSeqParamSet.NumRefFramesInPicOrderCntCycle; i++ {
				tmp = H264bsdDecodeExpGolombSigned(pStrmData,
					&pSeqParamSet.OffsetForRefFrame[i])
				if tmp != HANTRO_OK {
					return tmp
				}
			}
		} else {
			pSeqParamSet.OffsetForRefFrame = nil
		}
	}

	tmp = H264bsdDecodeExpGolombUnsigned(pStrmData,
		&pSeqParamSet.NumRefFrames)
	if tmp != HANTRO_OK {
		return tmp
	}
	// C: EPRINT("num_ref_frames") 已删除
	if pSeqParamSet.NumRefFrames > MAX_NUM_REF_PICS {
		return HANTRO_NOK
	}

	tmp = H264bsdGetBits(pStrmData, 1)
	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}
	pSeqParamSet.GapsInFrameNumValueAllowedFlag = flagU32(tmp == 1)

	tmp = H264bsdDecodeExpGolombUnsigned(pStrmData, &value)
	if tmp != HANTRO_OK {
		return tmp
	}
	pSeqParamSet.PicWidthInMbs = value + 1

	tmp = H264bsdDecodeExpGolombUnsigned(pStrmData, &value)
	if tmp != HANTRO_OK {
		return tmp
	}
	pSeqParamSet.PicHeightInMbs = value + 1

	// frame_mbs_only_flag,baseline 档次下必须为 1
	// (C: EPRINT("frame_mbs_only_flag") 已删除)
	tmp = H264bsdGetBits(pStrmData, 1)
	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}
	if tmp == 0 {
		return HANTRO_NOK
	}

	// direct_8x8_inference_flag(读取后忽略其值,与 C 一致)
	tmp = H264bsdGetBits(pStrmData, 1)
	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}

	tmp = H264bsdGetBits(pStrmData, 1)
	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}
	pSeqParamSet.FrameCroppingFlag = flagU32(tmp == 1)

	if pSeqParamSet.FrameCroppingFlag != 0 {
		tmp = H264bsdDecodeExpGolombUnsigned(pStrmData,
			&pSeqParamSet.FrameCropLeftOffset)
		if tmp != HANTRO_OK {
			return tmp
		}
		tmp = H264bsdDecodeExpGolombUnsigned(pStrmData,
			&pSeqParamSet.FrameCropRightOffset)
		if tmp != HANTRO_OK {
			return tmp
		}
		tmp = H264bsdDecodeExpGolombUnsigned(pStrmData,
			&pSeqParamSet.FrameCropTopOffset)
		if tmp != HANTRO_OK {
			return tmp
		}
		tmp = H264bsdDecodeExpGolombUnsigned(pStrmData,
			&pSeqParamSet.FrameCropBottomOffset)
		if tmp != HANTRO_OK {
			return tmp
		}

		// 校验裁剪参数有效:裁剪区域必须位于原图内的非负区域
		// (C: EPRINT("frame_cropping") 已删除)
		if i32(pSeqParamSet.FrameCropLeftOffset) >
			8*i32(pSeqParamSet.PicWidthInMbs)-(i32(pSeqParamSet.FrameCropRightOffset)+1) ||
			i32(pSeqParamSet.FrameCropTopOffset) >
				8*i32(pSeqParamSet.PicHeightInMbs)-(i32(pSeqParamSet.FrameCropBottomOffset)+1) {
			return HANTRO_NOK
		}
	}

	// 校验图像尺寸与 levelIdc 匹配
	// (C 的两条 DEBUG 警告打印已删除;级别不支持或超尺寸时回退 numRefFrames)
	//
	// Exp-Golomb 无符号域理论上限远超 u32 容纳的宏块数,这里对回绕与超大值做
	// 统一钳制,上限取 H.264 支持的最大画面 36864 个宏块(级别 5.1,4096x2304):
	//   - picWidthInMbs/picHeightInMbs 为码号 0xFFFFFFFF 时加 1 回绕为 0,乘积
	//     为 0,GetDpbSize 的 384*picSizeInMbs 除法会触发整数除零 panic;
	//   - 宽高接近 2^28 时乘积不回绕(如 0x0FFFFFFF x 15),但任何级别都放不下,
	//     原实现仅在 GetDpbSize 里静默降级 DPB,参数集激活时会按该乘积
	//     make([]MbStorageT, ...) 直接 out of memory 崩溃。
	// 超出范围的 SPS 按非法信息处理,与宽度 0 的处置一致(C 对应路径本就拒绝)。
	// C: h264bsd_seq_param_set.c h264bsdDecodeSeqParamSet(Go 移植新增防线)
	if pSeqParamSet.PicWidthInMbs == 0 || pSeqParamSet.PicHeightInMbs == 0 ||
		pSeqParamSet.PicWidthInMbs > MAX_PIC_SIZE_IN_MBS ||
		pSeqParamSet.PicHeightInMbs > MAX_PIC_SIZE_IN_MBS ||
		pSeqParamSet.PicWidthInMbs*pSeqParamSet.PicHeightInMbs > MAX_PIC_SIZE_IN_MBS {
		return HANTRO_NOK
	}

	tmp = pSeqParamSet.PicWidthInMbs * pSeqParamSet.PicHeightInMbs
	value = GetDpbSize(tmp, pSeqParamSet.LevelIdc)
	if value == INVALID_DPB_SIZE || pSeqParamSet.NumRefFrames > value {
		value = pSeqParamSet.NumRefFrames
	}
	pSeqParamSet.MaxDpbSize = value

	tmp = H264bsdGetBits(pStrmData, 1)
	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}
	pSeqParamSet.VuiParametersPresentFlag = flagU32(tmp == 1)

	// VUI
	if pSeqParamSet.VuiParametersPresentFlag != 0 {
		// C: ALLOCATE(vuiParameters, 1, vuiParameters_t);分配失败分支不可达
		pSeqParamSet.VuiParameters = new(VuiParametersT)
		tmp = H264bsdDecodeVuiParameters(pStrmData,
			pSeqParamSet.VuiParameters)
		if tmp != HANTRO_OK {
			return tmp
		}
		// 校验 numReorderFrames 与 maxDecFrameBuffering 的一致性
		if pSeqParamSet.VuiParameters.BitstreamRestrictionFlag != 0 {
			if pSeqParamSet.VuiParameters.NumReorderFrames >
				pSeqParamSet.VuiParameters.MaxDecFrameBuffering ||
				pSeqParamSet.VuiParameters.MaxDecFrameBuffering <
					pSeqParamSet.NumRefFrames ||
				pSeqParamSet.VuiParameters.MaxDecFrameBuffering >
					pSeqParamSet.MaxDpbSize {
				return HANTRO_NOK
			}

			// 标准规定序列所需的 DPB 不超过 max(1, maxDecFrameBuffering)
			pSeqParamSet.MaxDpbSize =
				MAX(1, pSeqParamSet.VuiParameters.MaxDecFrameBuffering)
		}
	}

	tmp = H264bsdRbspTrailingBits(pStrmData)

	// 忽略参数集尾部 trailing bits 的可能错误与返回值,与 C 一致
	return HANTRO_OK

}

// GetDpbSize 按图像大小与级别计算 DPB 容量(帧数)。
//
// 容量由该级别的 MaxDPB(Annex A 表 A-1)与图像大小共同决定,并上限 16 帧,
// 返回二者中的较小值。levelIdc 非法或 picSizeInMbs 超出该级别支持上限时返回
// INVALID_DPB_SIZE。
// 注:picSizeInMbs 为 0 时除法会整数除零 panic,防御性返回
// INVALID_DPB_SIZE(调用方已按 MAX_PIC_SIZE_IN_MBS 拒绝 0 尺寸;此守卫兜底
// 直接调用,对应 C 的未定义行为)。
//
// 参数 picSizeInMbs 图像宏块总数(须为正);参数 levelIdc 级别 ID。
// 返回 DPB 容量(帧),或 INVALID_DPB_SIZE。
//
// C: h264bsd_seq_param_set.c 384 行 GetDpbSize
func GetDpbSize(picSizeInMbs u32, levelIdc u32) u32 {

	// C: u32 tmp; u32 maxPicSizeInMbs;
	var tmp u32
	var maxPicSizeInMbs u32

	// picSizeInMbs 为 0 会使下方除法整数除零 panic
	if picSizeInMbs == 0 {
		return INVALID_DPB_SIZE
	}

	// tmp 表示该级别 DPB 的字节数,按 1024 * MaxDPB 计算(Annex A 表 A-1)
	switch levelIdc {
	case 10:
		tmp = 152064
		maxPicSizeInMbs = 99
	case 11:
		tmp = 345600
		maxPicSizeInMbs = 396
	case 12:
		tmp = 912384
		maxPicSizeInMbs = 396
	case 13:
		tmp = 912384
		maxPicSizeInMbs = 396
	case 20:
		tmp = 912384
		maxPicSizeInMbs = 396
	case 21:
		tmp = 1824768
		maxPicSizeInMbs = 792
	case 22:
		tmp = 3110400
		maxPicSizeInMbs = 1620
	case 30:
		tmp = 3110400
		maxPicSizeInMbs = 1620
	case 31:
		tmp = 6912000
		maxPicSizeInMbs = 3600
	case 32:
		tmp = 7864320
		maxPicSizeInMbs = 5120
	case 40:
		tmp = 12582912
		maxPicSizeInMbs = 8192
	case 41:
		tmp = 12582912
		maxPicSizeInMbs = 8192
	case 42:
		tmp = 34816 * 384
		maxPicSizeInMbs = 8704
	case 50:
		// 标准原文为 42301440,勘误(corrigendum)"更正"为 42393600
		tmp = 42393600
		maxPicSizeInMbs = 22080
	case 51:
		tmp = 70778880
		maxPicSizeInMbs = 36864
	default:
		return INVALID_DPB_SIZE
	}

	// 返回值并非"正确"语义,但会使解码报错,这里是检查图像大小最方便的位置
	if picSizeInMbs > maxPicSizeInMbs {
		return INVALID_DPB_SIZE
	}

	tmp /= picSizeInMbs * 384

	return MIN(tmp, 16)

}

// H264bsdCompareSeqParamSets 比较两个序列参数集是否等价。
//
// 先比较不依赖其他参数存在性的公共字段,全部相等时再按 POC 类型与裁剪标志
// 比较其余字段。
//
// 参数 pSps1、pSps2 待比较的两个 SPS。
// 返回 0 表示两参数集相等,1 表示不等。
//
// C: h264bsd_seq_param_set.c 509 行 h264bsdCompareSeqParamSets
func H264bsdCompareSeqParamSets(pSps1 *SeqParamSetT, pSps2 *SeqParamSetT) u32 {

	// C: u32 i;
	var i u32

	// 先比较存在性不依赖其他参数的字段,相等时才继续比较其余参数
	if pSps1.ProfileIdc == pSps2.ProfileIdc &&
		pSps1.LevelIdc == pSps2.LevelIdc &&
		pSps1.MaxFrameNum == pSps2.MaxFrameNum &&
		pSps1.PicOrderCntType == pSps2.PicOrderCntType &&
		pSps1.NumRefFrames == pSps2.NumRefFrames &&
		pSps1.GapsInFrameNumValueAllowedFlag == pSps2.GapsInFrameNumValueAllowedFlag &&
		pSps1.PicWidthInMbs == pSps2.PicWidthInMbs &&
		pSps1.PicHeightInMbs == pSps2.PicHeightInMbs &&
		pSps1.FrameCroppingFlag == pSps2.FrameCroppingFlag &&
		pSps1.VuiParametersPresentFlag == pSps2.VuiParametersPresentFlag {
		if pSps1.PicOrderCntType == 0 {
			if pSps1.MaxPicOrderCntLsb != pSps2.MaxPicOrderCntLsb {
				return 1
			}
		} else if pSps1.PicOrderCntType == 1 {
			if pSps1.DeltaPicOrderAlwaysZeroFlag != pSps2.DeltaPicOrderAlwaysZeroFlag ||
				pSps1.OffsetForNonRefPic != pSps2.OffsetForNonRefPic ||
				pSps1.OffsetForTopToBottomField != pSps2.OffsetForTopToBottomField ||
				pSps1.NumRefFramesInPicOrderCntCycle != pSps2.NumRefFramesInPicOrderCntCycle {
				return 1
			} else {
				for i = 0; i < pSps1.NumRefFramesInPicOrderCntCycle; i++ {
					if pSps1.OffsetForRefFrame[i] != pSps2.OffsetForRefFrame[i] {
						return 1
					}
				}
			}
		}
		if pSps1.FrameCroppingFlag != 0 {
			if pSps1.FrameCropLeftOffset != pSps2.FrameCropLeftOffset ||
				pSps1.FrameCropRightOffset != pSps2.FrameCropRightOffset ||
				pSps1.FrameCropTopOffset != pSps2.FrameCropTopOffset ||
				pSps1.FrameCropBottomOffset != pSps2.FrameCropBottomOffset {
				return 1
			}
		}

		return 0
	}

	return 1
}

// ---------------------------------------------------------------------------
// h264bsd_vui.c
// ---------------------------------------------------------------------------

// H264bsdDecodeVuiParameters 从码流解码 VUI(视频可用性信息)参数。
//
// 参数 pStrmData 位流读取游标;参数 pVuiParameters 解码结果写入此结构(先整体清零)。
// 返回 HANTRO_OK 成功;HANTRO_NOK 流数据非法或提前结束。
//
// C: h264bsd_vui.c 82 行 h264bsdDecodeVuiParameters
func H264bsdDecodeVuiParameters(pStrmData *StrmDataT, pVuiParameters *VuiParametersT) u32 {

	// C: u32 tmp;
	var tmp u32

	// C: memset(pVuiParameters, 0, sizeof(vuiParameters_t));
	*pVuiParameters = VuiParametersT{}

	tmp = H264bsdGetBits(pStrmData, 1)
	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}
	pVuiParameters.AspectRatioPresentFlag = flagU32(tmp == 1)

	if pVuiParameters.AspectRatioPresentFlag != 0 {
		tmp = H264bsdGetBits(pStrmData, 8)
		if tmp == END_OF_STREAM {
			return HANTRO_NOK
		}
		pVuiParameters.AspectRatioIdc = tmp

		if pVuiParameters.AspectRatioIdc == ASPECT_RATIO_EXTENDED_SAR {
			tmp = H264bsdGetBits(pStrmData, 16)
			if tmp == END_OF_STREAM {
				return HANTRO_NOK
			}
			pVuiParameters.SarWidth = tmp

			tmp = H264bsdGetBits(pStrmData, 16)
			if tmp == END_OF_STREAM {
				return HANTRO_NOK
			}
			pVuiParameters.SarHeight = tmp
		}
	}

	tmp = H264bsdGetBits(pStrmData, 1)
	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}
	pVuiParameters.OverscanInfoPresentFlag = flagU32(tmp == 1)

	if pVuiParameters.OverscanInfoPresentFlag != 0 {
		tmp = H264bsdGetBits(pStrmData, 1)
		if tmp == END_OF_STREAM {
			return HANTRO_NOK
		}
		pVuiParameters.OverscanAppropriateFlag = flagU32(tmp == 1)
	}

	tmp = H264bsdGetBits(pStrmData, 1)
	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}
	pVuiParameters.VideoSignalTypePresentFlag = flagU32(tmp == 1)

	if pVuiParameters.VideoSignalTypePresentFlag != 0 {
		tmp = H264bsdGetBits(pStrmData, 3)
		if tmp == END_OF_STREAM {
			return HANTRO_NOK
		}
		pVuiParameters.VideoFormat = tmp

		tmp = H264bsdGetBits(pStrmData, 1)
		if tmp == END_OF_STREAM {
			return HANTRO_NOK
		}
		pVuiParameters.VideoFullRangeFlag = flagU32(tmp == 1)

		tmp = H264bsdGetBits(pStrmData, 1)
		if tmp == END_OF_STREAM {
			return HANTRO_NOK
		}
		pVuiParameters.ColourDescriptionPresentFlag = flagU32(tmp == 1)

		if pVuiParameters.ColourDescriptionPresentFlag != 0 {
			tmp = H264bsdGetBits(pStrmData, 8)
			if tmp == END_OF_STREAM {
				return HANTRO_NOK
			}
			pVuiParameters.ColourPrimaries = tmp

			tmp = H264bsdGetBits(pStrmData, 8)
			if tmp == END_OF_STREAM {
				return HANTRO_NOK
			}
			pVuiParameters.TransferCharacteristics = tmp

			tmp = H264bsdGetBits(pStrmData, 8)
			if tmp == END_OF_STREAM {
				return HANTRO_NOK
			}
			pVuiParameters.MatrixCoefficients = tmp
		} else {
			pVuiParameters.ColourPrimaries = 2
			pVuiParameters.TransferCharacteristics = 2
			pVuiParameters.MatrixCoefficients = 2
		}
	} else {
		pVuiParameters.VideoFormat = 5
		pVuiParameters.ColourPrimaries = 2
		pVuiParameters.TransferCharacteristics = 2
		pVuiParameters.MatrixCoefficients = 2
	}

	tmp = H264bsdGetBits(pStrmData, 1)
	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}
	pVuiParameters.ChromaLocInfoPresentFlag = flagU32(tmp == 1)

	if pVuiParameters.ChromaLocInfoPresentFlag != 0 {
		tmp = H264bsdDecodeExpGolombUnsigned(pStrmData,
			&pVuiParameters.ChromaSampleLocTypeTopField)
		if tmp != HANTRO_OK {
			return tmp
		}
		if pVuiParameters.ChromaSampleLocTypeTopField > 5 {
			return HANTRO_NOK
		}

		tmp = H264bsdDecodeExpGolombUnsigned(pStrmData,
			&pVuiParameters.ChromaSampleLocTypeBottomField)
		if tmp != HANTRO_OK {
			return tmp
		}
		if pVuiParameters.ChromaSampleLocTypeBottomField > 5 {
			return HANTRO_NOK
		}
	}

	tmp = H264bsdGetBits(pStrmData, 1)
	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}
	pVuiParameters.TimingInfoPresentFlag = flagU32(tmp == 1)

	if pVuiParameters.TimingInfoPresentFlag != 0 {
		tmp = H264bsdShowBits32(pStrmData)
		if H264bsdFlushBits(pStrmData, 32) == END_OF_STREAM {
			return HANTRO_NOK
		}
		if tmp == 0 {
			return HANTRO_NOK
		}
		pVuiParameters.NumUnitsInTick = tmp

		tmp = H264bsdShowBits32(pStrmData)
		if H264bsdFlushBits(pStrmData, 32) == END_OF_STREAM {
			return HANTRO_NOK
		}
		if tmp == 0 {
			return HANTRO_NOK
		}
		pVuiParameters.TimeScale = tmp

		tmp = H264bsdGetBits(pStrmData, 1)
		if tmp == END_OF_STREAM {
			return HANTRO_NOK
		}
		pVuiParameters.FixedFrameRateFlag = flagU32(tmp == 1)
	}

	tmp = H264bsdGetBits(pStrmData, 1)
	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}
	pVuiParameters.NalHrdParametersPresentFlag = flagU32(tmp == 1)

	if pVuiParameters.NalHrdParametersPresentFlag != 0 {
		tmp = decodeHrdParameters(pStrmData, &pVuiParameters.NalHrdParameters)
		if tmp != HANTRO_OK {
			return tmp
		}
	} else {
		pVuiParameters.NalHrdParameters.CpbCnt = 1
		// MaxBR/MaxCPB 本应取包含本 VUI 的 SPS 中 levelIdc 对应的值,
		// 但这些值在别处未被使用,故直接取所有级别的最大值
		pVuiParameters.NalHrdParameters.BitRateValue[0] = 1200*MAX_BR + 1
		pVuiParameters.NalHrdParameters.CpbSizeValue[0] = 1200*MAX_CPB + 1
		pVuiParameters.NalHrdParameters.InitialCpbRemovalDelayLength = 24
		pVuiParameters.NalHrdParameters.CpbRemovalDelayLength = 24
		pVuiParameters.NalHrdParameters.DpbOutputDelayLength = 24
		pVuiParameters.NalHrdParameters.TimeOffsetLength = 24
	}

	tmp = H264bsdGetBits(pStrmData, 1)
	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}
	pVuiParameters.VclHrdParametersPresentFlag = flagU32(tmp == 1)

	if pVuiParameters.VclHrdParametersPresentFlag != 0 {
		tmp = decodeHrdParameters(pStrmData, &pVuiParameters.VclHrdParameters)
		if tmp != HANTRO_OK {
			return tmp
		}
	} else {
		pVuiParameters.VclHrdParameters.CpbCnt = 1
		// MaxBR/MaxCPB 本应取包含本 VUI 的 SPS 中 levelIdc 对应的值,
		// 但这些值在别处未被使用,故直接取所有级别的最大值
		pVuiParameters.VclHrdParameters.BitRateValue[0] = 1000*MAX_BR + 1
		pVuiParameters.VclHrdParameters.CpbSizeValue[0] = 1000*MAX_CPB + 1
		pVuiParameters.VclHrdParameters.InitialCpbRemovalDelayLength = 24
		pVuiParameters.VclHrdParameters.CpbRemovalDelayLength = 24
		pVuiParameters.VclHrdParameters.DpbOutputDelayLength = 24
		pVuiParameters.VclHrdParameters.TimeOffsetLength = 24
	}

	if pVuiParameters.NalHrdParametersPresentFlag != 0 ||
		pVuiParameters.VclHrdParametersPresentFlag != 0 {
		tmp = H264bsdGetBits(pStrmData, 1)
		if tmp == END_OF_STREAM {
			return HANTRO_NOK
		}
		pVuiParameters.LowDelayHrdFlag = flagU32(tmp == 1)
	}

	tmp = H264bsdGetBits(pStrmData, 1)
	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}
	pVuiParameters.PicStructPresentFlag = flagU32(tmp == 1)

	tmp = H264bsdGetBits(pStrmData, 1)
	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}
	pVuiParameters.BitstreamRestrictionFlag = flagU32(tmp == 1)

	if pVuiParameters.BitstreamRestrictionFlag != 0 {
		tmp = H264bsdGetBits(pStrmData, 1)
		if tmp == END_OF_STREAM {
			return HANTRO_NOK
		}
		pVuiParameters.MotionVectorsOverPicBoundaries = flagU32(tmp == 1)

		tmp = H264bsdDecodeExpGolombUnsigned(pStrmData,
			&pVuiParameters.MaxBytesPerPicDenom)
		if tmp != HANTRO_OK {
			return tmp
		}
		if pVuiParameters.MaxBytesPerPicDenom > 16 {
			return HANTRO_NOK
		}

		tmp = H264bsdDecodeExpGolombUnsigned(pStrmData,
			&pVuiParameters.MaxBitsPerMbDenom)
		if tmp != HANTRO_OK {
			return tmp
		}
		if pVuiParameters.MaxBitsPerMbDenom > 16 {
			return HANTRO_NOK
		}

		tmp = H264bsdDecodeExpGolombUnsigned(pStrmData,
			&pVuiParameters.Log2MaxMvLengthHorizontal)
		if tmp != HANTRO_OK {
			return tmp
		}
		if pVuiParameters.Log2MaxMvLengthHorizontal > 16 {
			return HANTRO_NOK
		}

		tmp = H264bsdDecodeExpGolombUnsigned(pStrmData,
			&pVuiParameters.Log2MaxMvLengthVertical)
		if tmp != HANTRO_OK {
			return tmp
		}
		if pVuiParameters.Log2MaxMvLengthVertical > 16 {
			return HANTRO_NOK
		}

		tmp = H264bsdDecodeExpGolombUnsigned(pStrmData,
			&pVuiParameters.NumReorderFrames)
		if tmp != HANTRO_OK {
			return tmp
		}

		tmp = H264bsdDecodeExpGolombUnsigned(pStrmData,
			&pVuiParameters.MaxDecFrameBuffering)
		if tmp != HANTRO_OK {
			return tmp
		}
	} else {
		pVuiParameters.MotionVectorsOverPicBoundaries = HANTRO_TRUE
		pVuiParameters.MaxBytesPerPicDenom = 2
		pVuiParameters.MaxBitsPerMbDenom = 1
		pVuiParameters.Log2MaxMvLengthHorizontal = 16
		pVuiParameters.Log2MaxMvLengthVertical = 16
		pVuiParameters.NumReorderFrames = MAX_DPB_SIZE
		pVuiParameters.MaxDecFrameBuffering = MAX_DPB_SIZE
	}

	return HANTRO_OK

}

// decodeHrdParameters 从码流解码 HRD(假想参考解码器)参数。
//
// 参数 pStrmData 位流读取游标;参数 pHrdParameters 解码结果写入此结构。
// 返回 HANTRO_OK 成功;HANTRO_NOK 流数据非法或提前结束。
//
// C: h264bsd_vui.c 402 行 DecodeHrdParameters
func decodeHrdParameters(pStrmData *StrmDataT, pHrdParameters *HrdParametersT) u32 {

	// C: u32 tmp, i;
	var tmp u32
	var i u32

	tmp = H264bsdDecodeExpGolombUnsigned(pStrmData, &pHrdParameters.CpbCnt)
	if tmp != HANTRO_OK {
		return tmp
	}
	// cpbCount = cpb_cnt_minus1 + 1
	pHrdParameters.CpbCnt++
	if pHrdParameters.CpbCnt > MAX_CPB_CNT {
		return HANTRO_NOK
	}

	tmp = H264bsdGetBits(pStrmData, 4)
	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}
	pHrdParameters.BitRateScale = tmp

	tmp = H264bsdGetBits(pStrmData, 4)
	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}
	pHrdParameters.CpbSizeScale = tmp

	for i = 0; i < pHrdParameters.CpbCnt; i++ {
		// bit_rate_value_minus1 取值范围 [0, 2^32 - 2]
		tmp = H264bsdDecodeExpGolombUnsigned(pStrmData,
			&pHrdParameters.BitRateValue[i])
		if tmp != HANTRO_OK {
			return tmp
		}
		if pHrdParameters.BitRateValue[i] > 4294967294 {
			return HANTRO_NOK
		}
		pHrdParameters.BitRateValue[i]++
		// 此处乘法可能溢出回绕,但该值不被任何逻辑使用,与 C 行为一致
		pHrdParameters.BitRateValue[i] *= u32(1) << (6 + pHrdParameters.BitRateScale)

		// cpb_size_value_minus1 取值范围 [0, 2^32 - 2]
		tmp = H264bsdDecodeExpGolombUnsigned(pStrmData,
			&pHrdParameters.CpbSizeValue[i])
		if tmp != HANTRO_OK {
			return tmp
		}
		if pHrdParameters.CpbSizeValue[i] > 4294967294 {
			return HANTRO_NOK
		}
		pHrdParameters.CpbSizeValue[i]++
		// 此处乘法可能溢出回绕,但该值不被任何逻辑使用,与 C 行为一致
		pHrdParameters.CpbSizeValue[i] *= u32(1) << (4 + pHrdParameters.CpbSizeScale)

		tmp = H264bsdGetBits(pStrmData, 1)
		if tmp == END_OF_STREAM {
			return HANTRO_NOK
		}
		pHrdParameters.CbrFlag[i] = flagU32(tmp == 1)
	}

	tmp = H264bsdGetBits(pStrmData, 5)
	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}
	pHrdParameters.InitialCpbRemovalDelayLength = tmp + 1

	tmp = H264bsdGetBits(pStrmData, 5)
	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}
	pHrdParameters.CpbRemovalDelayLength = tmp + 1

	tmp = H264bsdGetBits(pStrmData, 5)
	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}
	pHrdParameters.DpbOutputDelayLength = tmp + 1

	tmp = H264bsdGetBits(pStrmData, 5)
	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}
	pHrdParameters.TimeOffsetLength = tmp

	return HANTRO_OK

}
