// h264dec 包 slice header 解码模块:从位流解析 slice 头语法元素、参考帧列表
// 重排命令与参考图像标记(MMCO)命令,并提供一组不移动原流游标的 Check 系列
// 预读校验函数。
//
// Ported from h264bsd (Android Open Source Project, Apache 2.0) via oneam/h264bsd
// 对应 C 源文件:h264bsd_slice_header.c(本文件全部函数)、h264bsd_slice_header.h
// (类型与常量已译于 types.go)。
// 说明:C 中 ASSERT/RANGE_CHECK 调试宏一律删除;EPRINT 出错打印以单行注释
// 保留位置;static 函数(RefPicListReordering/DecRefPicMarking/
// NumSliceGroupChangeCycleBits)按约定保持小写原名。
package h264dec

import ()

// H264bsdDecodeSliceHeader 从码流解码 slice 头数据并存入 pSliceHeader。
// 返回 HANTRO_OK 表示成功;流数据非法或流结束返回 HANTRO_NOK(或底层解码
// 函数返回的错误码)。
//
// C: h264bsd_slice_header.c 96 行 h264bsdDecodeSliceHeader
func H264bsdDecodeSliceHeader(pStrmData *StrmDataT, pSliceHeader *SliceHeaderT,
	pSeqParamSet *SeqParamSetT, pPicParamSet *PicParamSetT,
	pNalUnit *NalUnitT) u32 {

	var tmp, i, value u32
	var itmp i32
	var picSizeInMbs u32

	picSizeInMbs = pSeqParamSet.PicWidthInMbs * pSeqParamSet.PicHeightInMbs

	// C: memset(pSliceHeader, 0, sizeof(sliceHeader_t))
	*pSliceHeader = SliceHeaderT{}

	tmp = H264bsdDecodeExpGolombUnsigned(pStrmData, &value)
	if tmp != HANTRO_OK {
		return tmp
	}
	pSliceHeader.FirstMbInSlice = value
	if value >= picSizeInMbs {
		// EPRINT("first_mb_in_slice")
		return HANTRO_NOK
	}

	tmp = H264bsdDecodeExpGolombUnsigned(pStrmData, &value)
	if tmp != HANTRO_OK {
		return tmp
	}
	pSliceHeader.SliceType = value
	// slice 类型只允许 I 或 P;IDR NAL 单元或 num_ref_frames 为 0 时禁止 P slice
	if !IsISlice(pSliceHeader.SliceType) &&
		(!IsPSlice(pSliceHeader.SliceType) ||
			IsIdrNalUnit(pNalUnit) ||
			pSeqParamSet.NumRefFrames == 0) {
		// EPRINT("slice_type")
		return HANTRO_NOK
	}

	tmp = H264bsdDecodeExpGolombUnsigned(pStrmData, &value)
	if tmp != HANTRO_OK {
		return tmp
	}
	pSliceHeader.PicParameterSetId = value
	if pSliceHeader.PicParameterSetId != pPicParamSet.PicParameterSetId {
		// EPRINT("pic_parameter_set_id")
		return HANTRO_NOK
	}

	// log2(maxFrameNum) -> 表示 frame_num 所需位数
	i = 0
	for pSeqParamSet.MaxFrameNum>>i != 0 {
		i++
	}
	i--

	tmp = H264bsdGetBits(pStrmData, i)
	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}
	if IsIdrNalUnit(pNalUnit) && tmp != 0 {
		// EPRINT("frame_num")
		return HANTRO_NOK
	}
	pSliceHeader.FrameNum = tmp

	if IsIdrNalUnit(pNalUnit) {
		tmp = H264bsdDecodeExpGolombUnsigned(pStrmData, &value)
		if tmp != HANTRO_OK {
			return tmp
		}
		pSliceHeader.IdrPicId = value
		if value > 65535 {
			// EPRINT("idr_pic_id")
			return HANTRO_NOK
		}
	}

	if pSeqParamSet.PicOrderCntType == 0 {
		// log2(maxPicOrderCntLsb) -> 表示 pic_order_cnt_lsb 所需位数
		i = 0
		for pSeqParamSet.MaxPicOrderCntLsb>>i != 0 {
			i++
		}
		i--

		tmp = H264bsdGetBits(pStrmData, i)
		if tmp == END_OF_STREAM {
			return HANTRO_NOK
		}
		pSliceHeader.PicOrderCntLsb = tmp

		if pPicParamSet.PicOrderPresentFlag != 0 {
			tmp = H264bsdDecodeExpGolombSigned(pStrmData, &itmp)
			if tmp != HANTRO_OK {
				return tmp
			}
			pSliceHeader.DeltaPicOrderCntBottom = itmp
		}

		// 确保 IDR 图像的 picOrderCnt 为 0,逻辑见 DecodePicOrderCnt
		if IsIdrNalUnit(pNalUnit) &&
			(pSliceHeader.PicOrderCntLsb > pSeqParamSet.MaxPicOrderCntLsb/2 ||
				MIN(i32(pSliceHeader.PicOrderCntLsb),
					i32(pSliceHeader.PicOrderCntLsb)+
						pSliceHeader.DeltaPicOrderCntBottom) != 0) {
			return HANTRO_NOK
		}
	}

	if pSeqParamSet.PicOrderCntType == 1 &&
		pSeqParamSet.DeltaPicOrderAlwaysZeroFlag == 0 {
		tmp = H264bsdDecodeExpGolombSigned(pStrmData, &itmp)
		if tmp != HANTRO_OK {
			return tmp
		}
		pSliceHeader.DeltaPicOrderCnt[0] = itmp

		if pPicParamSet.PicOrderPresentFlag != 0 {
			tmp = H264bsdDecodeExpGolombSigned(pStrmData, &itmp)
			if tmp != HANTRO_OK {
				return tmp
			}
			pSliceHeader.DeltaPicOrderCnt[1] = itmp
		}

		// 确保 IDR 图像的 picOrderCnt 为 0,逻辑见 DecodePicOrderCnt
		if IsIdrNalUnit(pNalUnit) &&
			MIN(pSliceHeader.DeltaPicOrderCnt[0],
				pSliceHeader.DeltaPicOrderCnt[0]+
					pSeqParamSet.OffsetForTopToBottomField+
					pSliceHeader.DeltaPicOrderCnt[1]) != 0 {
			return HANTRO_NOK
		}
	}

	if pPicParamSet.RedundantPicCntPresentFlag != 0 {
		tmp = H264bsdDecodeExpGolombUnsigned(pStrmData, &value)
		if tmp != HANTRO_OK {
			return tmp
		}
		pSliceHeader.RedundantPicCnt = value
		if value > 127 {
			// EPRINT("redundant_pic_cnt")
			return HANTRO_NOK
		}
	}

	if IsPSlice(pSliceHeader.SliceType) {
		tmp = H264bsdGetBits(pStrmData, 1)
		if tmp == END_OF_STREAM {
			return HANTRO_NOK
		}
		pSliceHeader.NumRefIdxActiveOverrideFlag = tmp

		if pSliceHeader.NumRefIdxActiveOverrideFlag != 0 {
			tmp = H264bsdDecodeExpGolombUnsigned(pStrmData, &value)
			if tmp != HANTRO_OK {
				return tmp
			}
			if value > 15 {
				// EPRINT("num_ref_idx_l0_active_minus1")
				return HANTRO_NOK
			}
			pSliceHeader.NumRefIdxL0Active = value + 1
		} else {
			// 从图像参数集取 numRefIdxL0Active;
			// PPS 中的值(minus1 形式)超过 15 时应在此被覆盖
			if pPicParamSet.NumRefIdxL0Active > 16 {
				// EPRINT("num_ref_idx_active_override_flag")
				return HANTRO_NOK
			}
			pSliceHeader.NumRefIdxL0Active = pPicParamSet.NumRefIdxL0Active
		}
	}

	if IsPSlice(pSliceHeader.SliceType) {
		tmp = refPicListReordering(pStrmData,
			&pSliceHeader.RefPicListReordering,
			pSliceHeader.NumRefIdxL0Active,
			pSeqParamSet.MaxFrameNum)
		if tmp != HANTRO_OK {
			return tmp
		}
	}

	if pNalUnit.NalRefIdc != 0 {
		tmp = decRefPicMarking(pStrmData, &pSliceHeader.DecRefPicMarking,
			pNalUnit.NalUnitType, pSeqParamSet.NumRefFrames)
		if tmp != HANTRO_OK {
			return tmp
		}
	}

	// 解码 sliceQpDelta 并确保 slice 初始 QP 落在 [0, 51]
	tmp = H264bsdDecodeExpGolombSigned(pStrmData, &itmp)
	if tmp != HANTRO_OK {
		return tmp
	}
	pSliceHeader.SliceQpDelta = itmp
	itmp += i32(pPicParamSet.PicInitQp)
	if itmp < 0 || itmp > 51 {
		// EPRINT("slice_qp_delta")
		return HANTRO_NOK
	}

	if pPicParamSet.DeblockingFilterControlPresentFlag != 0 {
		tmp = H264bsdDecodeExpGolombUnsigned(pStrmData, &value)
		if tmp != HANTRO_OK {
			return tmp
		}
		pSliceHeader.DisableDeblockingFilterIdc = value
		if pSliceHeader.DisableDeblockingFilterIdc > 2 {
			// EPRINT("disable_deblocking_filter_idc")
			return HANTRO_NOK
		}

		if pSliceHeader.DisableDeblockingFilterIdc != 1 {
			tmp = H264bsdDecodeExpGolombSigned(pStrmData, &itmp)
			if tmp != HANTRO_OK {
				return tmp
			}
			if itmp < -6 || itmp > 6 {
				// EPRINT("slice_alpha_c0_offset_div2")
				return HANTRO_NOK
			}
			pSliceHeader.SliceAlphaC0Offset = itmp * 2

			tmp = H264bsdDecodeExpGolombSigned(pStrmData, &itmp)
			if tmp != HANTRO_OK {
				return tmp
			}
			if itmp < -6 || itmp > 6 {
				// EPRINT("slice_beta_offset_div2")
				return HANTRO_NOK
			}
			pSliceHeader.SliceBetaOffset = itmp * 2
		}
	}

	if pPicParamSet.NumSliceGroups > 1 &&
		pPicParamSet.SliceGroupMapType >= 3 &&
		pPicParamSet.SliceGroupMapType <= 5 {
		// tmp 置为流中 slice_group_change_cycle 的位数
		tmp = numSliceGroupChangeCycleBits(picSizeInMbs,
			pPicParamSet.SliceGroupChangeRate)
		value = H264bsdGetBits(pStrmData, tmp)
		if value == END_OF_STREAM {
			return HANTRO_NOK
		}
		pSliceHeader.SliceGroupChangeCycle = value

		// 对应 tmp = Ceil(picSizeInMbs / sliceGroupChangeRate)
		tmp = (picSizeInMbs + pPicParamSet.SliceGroupChangeRate - 1) /
			pPicParamSet.SliceGroupChangeRate
		if pSliceHeader.SliceGroupChangeCycle > tmp {
			// EPRINT("slice_group_change_cycle")
			return HANTRO_NOK
		}
	}

	return HANTRO_OK
}

// numSliceGroupChangeCycleBits 计算流中表示 slice_group_change_cycle 所需的
// 位数。标准规定该语法元素占 Ceil(Log2((picSizeInMbs / sliceGroupChangeRate)+1))
// 位,式中的除法为非截断除法。返回所需位数。
//
// C: h264bsd_slice_header.c 410 行 NumSliceGroupChangeCycleBits
func numSliceGroupChangeCycleBits(picSizeInMbs u32, sliceGroupChangeRate u32) u32 {

	var tmp, numBits, mask u32

	// 计算 (picSizeInMbs / sliceGroupChangeRate + 1),向上取整
	if picSizeInMbs%sliceGroupChangeRate != 0 {
		tmp = 2 + picSizeInMbs/sliceGroupChangeRate
	} else {
		tmp = 1 + picSizeInMbs/sliceGroupChangeRate
	}

	numBits = 0
	mask = ^u32(0)

	// C: while (tmp & (mask<<++numBits)); —— 将 numBits 置为最高有效位右侧的
	// 位置;调用路径保证 tmp >= 2,不会出现 C 中 numBits 无符号下溢路径
	for tmp&(mask<<(numBits+1)) != 0 {
		numBits++
	}
	numBits--

	// 值大于 2^numBits 时再补一位
	if tmp&((u32(1)<<numBits)-1) != 0 {
		numBits++
	}

	return numBits
}

// refPicListReordering 从码流解码参考帧列表重排语法元素。重排命令最大条数
// 为 numRefIdxActive。返回 HANTRO_OK 表示成功,流数据非法返回 HANTRO_NOK。
//
// C: h264bsd_slice_header.c 468 行 RefPicListReordering
func refPicListReordering(pStrmData *StrmDataT,
	pRefPicListReordering *RefPicListReorderingT, numRefIdxActive u32,
	maxPicNum u32) u32 {

	var tmp, value, i u32
	var command u32

	tmp = H264bsdGetBits(pStrmData, 1)
	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}

	pRefPicListReordering.RefPicListReorderingFlagL0 = tmp

	if pRefPicListReordering.RefPicListReorderingFlagL0 != 0 {
		i = 0

		// C: do { ... } while (command != 3)
		for {
			if i > numRefIdxActive {
				// EPRINT("Too many reordering commands")
				return HANTRO_NOK
			}

			tmp = H264bsdDecodeExpGolombUnsigned(pStrmData, &command)
			if tmp != HANTRO_OK {
				return tmp
			}
			if command > 3 {
				// EPRINT("reordering_of_pic_nums_idc")
				return HANTRO_NOK
			}

			pRefPicListReordering.Command[i].ReorderingOfPicNumsIdc = command

			if command == 0 || command == 1 {
				tmp = H264bsdDecodeExpGolombUnsigned(pStrmData, &value)
				if tmp != HANTRO_OK {
					return tmp
				}
				if value >= maxPicNum {
					// EPRINT("abs_diff_pic_num_minus1")
					return HANTRO_NOK
				}
				pRefPicListReordering.Command[i].AbsDiffPicNum = value + 1
			} else if command == 2 {
				tmp = H264bsdDecodeExpGolombUnsigned(pStrmData, &value)
				if tmp != HANTRO_OK {
					return tmp
				}
				pRefPicListReordering.Command[i].LongTermPicNum = value
			}
			i++
			if command == 3 {
				break
			}
		}

		// refPicListReorderingFlagL0 置位时至少应有一条重排命令
		if i == 1 {
			// EPRINT("ref_pic_list_reordering")
			return HANTRO_NOK
		}
	}

	return HANTRO_OK
}

// decRefPicMarking 从码流解码参考图像标记语法元素。返回 HANTRO_OK 表示成功,
// 流数据非法返回 HANTRO_NOK。
//
// C: h264bsd_slice_header.c 572 行 DecRefPicMarking
func decRefPicMarking(pStrmData *StrmDataT,
	pDecRefPicMarking *DecRefPicMarkingT, nalUnitType NalUnitTypeE,
	numRefFrames u32) u32 {

	var tmp, value u32
	var i u32
	var operation u32
	// 错误检查用变量,统计各类型内存管理操作的条数
	var num4, num5, num6, num1to3 u32

	if nalUnitType == NAL_CODED_SLICE_IDR {
		tmp = H264bsdGetBits(pStrmData, 1)
		if tmp == END_OF_STREAM {
			return HANTRO_NOK
		}
		pDecRefPicMarking.NoOutputOfPriorPicsFlag = tmp

		tmp = H264bsdGetBits(pStrmData, 1)
		if tmp == END_OF_STREAM {
			return HANTRO_NOK
		}
		pDecRefPicMarking.LongTermReferenceFlag = tmp
		if numRefFrames == 0 && pDecRefPicMarking.LongTermReferenceFlag != 0 {
			// EPRINT("long_term_reference_flag")
			return HANTRO_NOK
		}
	} else {
		tmp = H264bsdGetBits(pStrmData, 1)
		if tmp == END_OF_STREAM {
			return HANTRO_NOK
		}
		pDecRefPicMarking.AdaptiveRefPicMarkingModeFlag = tmp
		if pDecRefPicMarking.AdaptiveRefPicMarkingModeFlag != 0 {
			i = 0
			// C: do { ... } while (operation != 0)
			for {
				// 上限说明见 slice_header.h 中 MAX_NUM_MMC_OPERATIONS 的注释
				if i > 2*numRefFrames+2 {
					// EPRINT("Too many management operations")
					return HANTRO_NOK
				}

				tmp = H264bsdDecodeExpGolombUnsigned(pStrmData, &operation)
				if tmp != HANTRO_OK {
					return tmp
				}
				if operation > 6 {
					// EPRINT("memory_management_control_operation")
					return HANTRO_NOK
				}

				pDecRefPicMarking.Operation[i].MemoryManagementControlOperation = operation
				if operation == 1 || operation == 3 {
					tmp = H264bsdDecodeExpGolombUnsigned(pStrmData, &value)
					if tmp != HANTRO_OK {
						return tmp
					}
					pDecRefPicMarking.Operation[i].DifferenceOfPicNums = value + 1
				}
				if operation == 2 {
					tmp = H264bsdDecodeExpGolombUnsigned(pStrmData, &value)
					if tmp != HANTRO_OK {
						return tmp
					}
					pDecRefPicMarking.Operation[i].LongTermPicNum = value
				}
				if operation == 3 || operation == 6 {
					tmp = H264bsdDecodeExpGolombUnsigned(pStrmData, &value)
					if tmp != HANTRO_OK {
						return tmp
					}
					pDecRefPicMarking.Operation[i].LongTermFrameIdx = value
				}
				if operation == 4 {
					tmp = H264bsdDecodeExpGolombUnsigned(pStrmData, &value)
					if tmp != HANTRO_OK {
						return tmp
					}
					// value 应在 [0, numRefFrames] 范围内
					if value > numRefFrames {
						// EPRINT("max_long_term_frame_idx_plus1")
						return HANTRO_NOK
					}
					if value == 0 {
						pDecRefPicMarking.Operation[i].MaxLongTermFrameIdx =
							NO_LONG_TERM_FRAME_INDICES
					} else {
						pDecRefPicMarking.Operation[i].MaxLongTermFrameIdx = value - 1
					}
					num4++
				}
				if operation == 5 {
					num5++
				}
				if operation != 0 && operation <= 3 {
					num1to3++
				}
				if operation == 6 {
					num6++
				}

				i++
				if operation == 0 {
					break
				}
			}

			// 错误检查
			if num4 > 1 || num5 > 1 || num6 > 1 || (num1to3 != 0 && num5 != 0) {
				return HANTRO_NOK
			}
		}
	}

	return HANTRO_OK
}

// H264bsdCheckPpsId 预读 slice 头中 pic_parameter_set_id 的值。函数不修改
// 原流位置,而是将流结构拷贝到临时结构后再访问码流。picParamSetId 存放
// 读取结果;返回 HANTRO_OK 表示成功,流数据非法返回 HANTRO_NOK。
//
// C: h264bsd_slice_header.c 731 行 h264bsdCheckPpsId
func H264bsdCheckPpsId(pStrmData *StrmDataT, picParamSetId *u32) u32 {

	var tmp, value u32
	var tmpStrmData StrmDataT

	// 不触碰原流位置参数(C: *tmpStrmData = *pStrmData)
	tmpStrmData = *pStrmData

	// first_mb_in_slice
	tmp = H264bsdDecodeExpGolombUnsigned(&tmpStrmData, &value)
	if tmp != HANTRO_OK {
		return tmp
	}

	// slice_type
	tmp = H264bsdDecodeExpGolombUnsigned(&tmpStrmData, &value)
	if tmp != HANTRO_OK {
		return tmp
	}

	tmp = H264bsdDecodeExpGolombUnsigned(&tmpStrmData, &value)
	if tmp != HANTRO_OK {
		return tmp
	}
	if value >= MAX_NUM_PIC_PARAM_SETS {
		return HANTRO_NOK
	}

	*picParamSetId = value

	return HANTRO_OK
}

// H264bsdCheckFrameNum 预读 slice 头中 frame_num 的值。函数不修改原流位置;
// frameNum 存放读取结果。maxFrameNum 为活跃 SPS 的 frameNum 上限。
// 返回 HANTRO_OK 表示成功,流数据非法返回 HANTRO_NOK。
//
// C: h264bsd_slice_header.c 791 行 h264bsdCheckFrameNum
func H264bsdCheckFrameNum(
	pStrmData *StrmDataT,
	maxFrameNum u32,
	frameNum *u32) u32 {

	var tmp, value, i u32
	var tmpStrmData StrmDataT

	// 不触碰原流位置参数
	tmpStrmData = *pStrmData

	// 跳过 first_mb_in_slice
	tmp = H264bsdDecodeExpGolombUnsigned(&tmpStrmData, &value)
	if tmp != HANTRO_OK {
		return tmp
	}

	// 跳过 slice_type
	tmp = H264bsdDecodeExpGolombUnsigned(&tmpStrmData, &value)
	if tmp != HANTRO_OK {
		return tmp
	}

	// 跳过 pic_parameter_set_id
	tmp = H264bsdDecodeExpGolombUnsigned(&tmpStrmData, &value)
	if tmp != HANTRO_OK {
		return tmp
	}

	// log2(maxFrameNum) -> 表示 frame_num 所需位数
	i = 0
	for maxFrameNum>>i != 0 {
		i++
	}
	i--

	// frame_num
	tmp = H264bsdGetBits(&tmpStrmData, i)
	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}
	*frameNum = tmp

	return HANTRO_OK
}

// H264bsdCheckIdrPicId 预读 slice 头中 idr_pic_id 的值。函数不修改原流位置;
// idrPicId 存放读取结果。当前 NAL 单元非 IDR 时返回 HANTRO_NOK(idrPicId
// 不存在)。返回 HANTRO_OK 表示成功,流数据非法返回 HANTRO_NOK。
//
// C: h264bsd_slice_header.c 866 行 h264bsdCheckIdrPicId
func H264bsdCheckIdrPicId(
	pStrmData *StrmDataT,
	maxFrameNum u32,
	nalUnitType NalUnitTypeE,
	idrPicId *u32) u32 {

	var tmp, value, i u32
	var tmpStrmData StrmDataT

	// nalUnitType 必须等于 5,否则 idrPicId 不存在
	if nalUnitType != NAL_CODED_SLICE_IDR {
		return HANTRO_NOK
	}

	// 不触碰原流位置参数
	tmpStrmData = *pStrmData

	// 跳过 first_mb_in_slice
	tmp = H264bsdDecodeExpGolombUnsigned(&tmpStrmData, &value)
	if tmp != HANTRO_OK {
		return tmp
	}

	// 跳过 slice_type
	tmp = H264bsdDecodeExpGolombUnsigned(&tmpStrmData, &value)
	if tmp != HANTRO_OK {
		return tmp
	}

	// 跳过 pic_parameter_set_id
	tmp = H264bsdDecodeExpGolombUnsigned(&tmpStrmData, &value)
	if tmp != HANTRO_OK {
		return tmp
	}

	// log2(maxFrameNum) -> 表示 frame_num 所需位数
	i = 0
	for maxFrameNum>>i != 0 {
		i++
	}
	i--

	// 跳过 frame_num
	tmp = H264bsdGetBits(&tmpStrmData, i)
	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}

	// idr_pic_id
	tmp = H264bsdDecodeExpGolombUnsigned(&tmpStrmData, idrPicId)
	if tmp != HANTRO_OK {
		return tmp
	}

	return HANTRO_OK
}

// H264bsdCheckPicOrderCntLsb 预读 slice 头中 pic_order_cnt_lsb 的值。函数不
// 修改原流位置;picOrderCntLsb 存放读取结果。要求活跃 SPS 的
// picOrderCntType 为 0。返回 HANTRO_OK 表示成功,流数据非法返回 HANTRO_NOK。
//
// C: h264bsd_slice_header.c 951 行 h264bsdCheckPicOrderCntLsb
func H264bsdCheckPicOrderCntLsb(
	pStrmData *StrmDataT,
	pSeqParamSet *SeqParamSetT,
	nalUnitType NalUnitTypeE,
	picOrderCntLsb *u32) u32 {

	var tmp, value, i u32
	var tmpStrmData StrmDataT

	// 不触碰原流位置参数
	tmpStrmData = *pStrmData

	// 跳过 first_mb_in_slice
	tmp = H264bsdDecodeExpGolombUnsigned(&tmpStrmData, &value)
	if tmp != HANTRO_OK {
		return tmp
	}

	// 跳过 slice_type
	tmp = H264bsdDecodeExpGolombUnsigned(&tmpStrmData, &value)
	if tmp != HANTRO_OK {
		return tmp
	}

	// 跳过 pic_parameter_set_id
	tmp = H264bsdDecodeExpGolombUnsigned(&tmpStrmData, &value)
	if tmp != HANTRO_OK {
		return tmp
	}

	// log2(maxFrameNum) -> 表示 frame_num 所需位数
	i = 0
	for pSeqParamSet.MaxFrameNum>>i != 0 {
		i++
	}
	i--

	// 跳过 frame_num
	tmp = H264bsdGetBits(&tmpStrmData, i)
	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}

	// 必要时跳过 idr_pic_id
	if nalUnitType == NAL_CODED_SLICE_IDR {
		tmp = H264bsdDecodeExpGolombUnsigned(&tmpStrmData, &value)
		if tmp != HANTRO_OK {
			return tmp
		}
	}

	// log2(maxPicOrderCntLsb) -> 表示 pic_order_cnt_lsb 所需位数
	i = 0
	for pSeqParamSet.MaxPicOrderCntLsb>>i != 0 {
		i++
	}
	i--

	// pic_order_cnt_lsb
	tmp = H264bsdGetBits(&tmpStrmData, i)
	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}
	*picOrderCntLsb = tmp

	return HANTRO_OK
}

// H264bsdCheckDeltaPicOrderCntBottom 预读 slice 头中 delta_pic_order_cnt_bottom
// 的值。函数不修改原流位置;deltaPicOrderCntBottom 存放读取结果。要求活跃
// SPS 的 picOrderCntType 为 0 且 picOrderPresentFlag 为真。
// 返回 HANTRO_OK 表示成功,流数据非法返回 HANTRO_NOK。
//
// C: h264bsd_slice_header.c 1051 行 h264bsdCheckDeltaPicOrderCntBottom
func H264bsdCheckDeltaPicOrderCntBottom(
	pStrmData *StrmDataT,
	pSeqParamSet *SeqParamSetT,
	nalUnitType NalUnitTypeE,
	deltaPicOrderCntBottom *i32) u32 {

	var tmp, value, i u32
	var tmpStrmData StrmDataT

	// 不触碰原流位置参数
	tmpStrmData = *pStrmData

	// 跳过 first_mb_in_slice
	tmp = H264bsdDecodeExpGolombUnsigned(&tmpStrmData, &value)
	if tmp != HANTRO_OK {
		return tmp
	}

	// 跳过 slice_type
	tmp = H264bsdDecodeExpGolombUnsigned(&tmpStrmData, &value)
	if tmp != HANTRO_OK {
		return tmp
	}

	// 跳过 pic_parameter_set_id
	tmp = H264bsdDecodeExpGolombUnsigned(&tmpStrmData, &value)
	if tmp != HANTRO_OK {
		return tmp
	}

	// log2(maxFrameNum) -> 表示 frame_num 所需位数
	i = 0
	for pSeqParamSet.MaxFrameNum>>i != 0 {
		i++
	}
	i--

	// 跳过 frame_num
	tmp = H264bsdGetBits(&tmpStrmData, i)
	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}

	// 必要时跳过 idr_pic_id
	if nalUnitType == NAL_CODED_SLICE_IDR {
		tmp = H264bsdDecodeExpGolombUnsigned(&tmpStrmData, &value)
		if tmp != HANTRO_OK {
			return tmp
		}
	}

	// log2(maxPicOrderCntLsb) -> 表示 pic_order_cnt_lsb 所需位数
	i = 0
	for pSeqParamSet.MaxPicOrderCntLsb>>i != 0 {
		i++
	}
	i--

	// 跳过 pic_order_cnt_lsb
	tmp = H264bsdGetBits(&tmpStrmData, i)
	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}

	// delta_pic_order_cnt_bottom
	tmp = H264bsdDecodeExpGolombSigned(&tmpStrmData, deltaPicOrderCntBottom)
	if tmp != HANTRO_OK {
		return tmp
	}

	return HANTRO_OK
}

// H264bsdCheckDeltaPicOrderCnt 预读 slice 头中 delta_pic_order_cnt[0] 与
// delta_pic_order_cnt[1] 的值。函数不修改原流位置;deltaPicOrderCnt 为至少
// 2 个元素的切片(C 中为 i32 数组首地址),结果分别存入其 [0]/[1]。
// picOrderPresentFlag 指示 delta_pic_order_cnt[1] 是否出现在流中。
// 返回 HANTRO_OK 表示成功,流数据非法返回 HANTRO_NOK。
//
// C: h264bsd_slice_header.c 1158 行 h264bsdCheckDeltaPicOrderCnt
func H264bsdCheckDeltaPicOrderCnt(
	pStrmData *StrmDataT,
	pSeqParamSet *SeqParamSetT,
	nalUnitType NalUnitTypeE,
	picOrderPresentFlag u32,
	deltaPicOrderCnt []i32) u32 {

	var tmp, value, i u32
	var tmpStrmData StrmDataT

	// 不触碰原流位置参数
	tmpStrmData = *pStrmData

	// 跳过 first_mb_in_slice
	tmp = H264bsdDecodeExpGolombUnsigned(&tmpStrmData, &value)
	if tmp != HANTRO_OK {
		return tmp
	}

	// 跳过 slice_type
	tmp = H264bsdDecodeExpGolombUnsigned(&tmpStrmData, &value)
	if tmp != HANTRO_OK {
		return tmp
	}

	// 跳过 pic_parameter_set_id
	tmp = H264bsdDecodeExpGolombUnsigned(&tmpStrmData, &value)
	if tmp != HANTRO_OK {
		return tmp
	}

	// log2(maxFrameNum) -> 表示 frame_num 所需位数
	i = 0
	for pSeqParamSet.MaxFrameNum>>i != 0 {
		i++
	}
	i--

	// 跳过 frame_num
	tmp = H264bsdGetBits(&tmpStrmData, i)
	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}

	// 必要时跳过 idr_pic_id
	if nalUnitType == NAL_CODED_SLICE_IDR {
		tmp = H264bsdDecodeExpGolombUnsigned(&tmpStrmData, &value)
		if tmp != HANTRO_OK {
			return tmp
		}
	}

	// delta_pic_order_cnt[0]
	tmp = H264bsdDecodeExpGolombSigned(&tmpStrmData, &deltaPicOrderCnt[0])
	if tmp != HANTRO_OK {
		return tmp
	}

	// delta_pic_order_cnt[1](存在时)
	if picOrderPresentFlag != 0 {
		tmp = H264bsdDecodeExpGolombSigned(&tmpStrmData, &deltaPicOrderCnt[1])
		if tmp != HANTRO_OK {
			return tmp
		}
	}

	return HANTRO_OK
}

// H264bsdCheckRedundantPicCnt 预读 slice 头中 redundant_pic_cnt 的值。函数
// 不修改原流位置;redundantPicCnt 存放读取结果。要求活跃 PPS 的
// redundantPicCntPresentFlag 为真。返回 HANTRO_OK 表示成功,流数据非法返回
// HANTRO_NOK。
//
// C: h264bsd_slice_header.c 1262 行 h264bsdCheckRedundantPicCnt
func H264bsdCheckRedundantPicCnt(
	pStrmData *StrmDataT,
	pSeqParamSet *SeqParamSetT,
	pPicParamSet *PicParamSetT,
	nalUnitType NalUnitTypeE,
	redundantPicCnt *u32) u32 {

	var tmp, value, i u32
	var ivalue i32
	var tmpStrmData StrmDataT

	// 不触碰原流位置参数
	tmpStrmData = *pStrmData

	// 跳过 first_mb_in_slice
	tmp = H264bsdDecodeExpGolombUnsigned(&tmpStrmData, &value)
	if tmp != HANTRO_OK {
		return tmp
	}

	// 跳过 slice_type
	tmp = H264bsdDecodeExpGolombUnsigned(&tmpStrmData, &value)
	if tmp != HANTRO_OK {
		return tmp
	}

	// 跳过 pic_parameter_set_id
	tmp = H264bsdDecodeExpGolombUnsigned(&tmpStrmData, &value)
	if tmp != HANTRO_OK {
		return tmp
	}

	// log2(maxFrameNum) -> 表示 frame_num 所需位数
	i = 0
	for pSeqParamSet.MaxFrameNum>>i != 0 {
		i++
	}
	i--

	// 跳过 frame_num
	tmp = H264bsdGetBits(&tmpStrmData, i)
	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}

	// 必要时跳过 idr_pic_id
	if nalUnitType == NAL_CODED_SLICE_IDR {
		tmp = H264bsdDecodeExpGolombUnsigned(&tmpStrmData, &value)
		if tmp != HANTRO_OK {
			return tmp
		}
	}

	if pSeqParamSet.PicOrderCntType == 0 {
		// log2(maxPicOrderCntLsb) -> 表示 pic_order_cnt_lsb 所需位数
		i = 0
		for pSeqParamSet.MaxPicOrderCntLsb>>i != 0 {
			i++
		}
		i--

		// pic_order_cnt_lsb
		tmp = H264bsdGetBits(&tmpStrmData, i)
		if tmp == END_OF_STREAM {
			return HANTRO_NOK
		}

		if pPicParamSet.PicOrderPresentFlag != 0 {
			// 跳过 delta_pic_order_cnt_bottom
			tmp = H264bsdDecodeExpGolombSigned(&tmpStrmData, &ivalue)
			if tmp != HANTRO_OK {
				return tmp
			}
		}
	}

	if pSeqParamSet.PicOrderCntType == 1 &&
		pSeqParamSet.DeltaPicOrderAlwaysZeroFlag == 0 {
		// delta_pic_order_cnt[0]
		tmp = H264bsdDecodeExpGolombSigned(&tmpStrmData, &ivalue)
		if tmp != HANTRO_OK {
			return tmp
		}

		// delta_pic_order_cnt[1](存在时)
		if pPicParamSet.PicOrderPresentFlag != 0 {
			tmp = H264bsdDecodeExpGolombSigned(&tmpStrmData, &ivalue)
			if tmp != HANTRO_OK {
				return tmp
			}
		}
	}

	// redundant_pic_cnt
	tmp = H264bsdDecodeExpGolombUnsigned(&tmpStrmData, redundantPicCnt)
	if tmp != HANTRO_OK {
		return tmp
	}

	return HANTRO_OK
}

// H264bsdCheckPriorPicsFlag 预读 slice 头中 no_output_of_prior_pics_flag 的
// 值。函数不修改原流位置;noOutputOfPriorPicsFlag 存放读取结果。仅对 IDR
// slice 有意义(C 中 ASSERT 限定,Go 保留参数但不使用)。
// 返回 HANTRO_OK 表示成功,流数据非法返回 HANTRO_NOK。
//
// C: h264bsd_slice_header.c 1400 行 h264bsdCheckPriorPicsFlag
func H264bsdCheckPriorPicsFlag(noOutputOfPriorPicsFlag *u32,
	pStrmData *StrmDataT,
	pSeqParamSet *SeqParamSetT,
	pPicParamSet *PicParamSetT,
	nalUnitType NalUnitTypeE) u32 {

	var tmp, value, i u32
	var ivalue i32
	var tmpStrmData StrmDataT

	// 不触碰原流位置参数
	tmpStrmData = *pStrmData

	// 跳过 first_mb_in_slice
	tmp = H264bsdDecodeExpGolombUnsigned(&tmpStrmData, &value)
	if tmp != HANTRO_OK {
		return tmp
	}

	// slice_type
	tmp = H264bsdDecodeExpGolombUnsigned(&tmpStrmData, &value)
	if tmp != HANTRO_OK {
		return tmp
	}

	// 跳过 pic_parameter_set_id
	tmp = H264bsdDecodeExpGolombUnsigned(&tmpStrmData, &value)
	if tmp != HANTRO_OK {
		return tmp
	}

	// log2(maxFrameNum) -> 表示 frame_num 所需位数
	i = 0
	for pSeqParamSet.MaxFrameNum>>i != 0 {
		i++
	}
	i--

	// 跳过 frame_num
	tmp = H264bsdGetBits(&tmpStrmData, i)
	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}

	// 跳过 idr_pic_id
	tmp = H264bsdDecodeExpGolombUnsigned(&tmpStrmData, &value)
	if tmp != HANTRO_OK {
		return tmp
	}

	if pSeqParamSet.PicOrderCntType == 0 {
		// log2(maxPicOrderCntLsb) -> 表示 pic_order_cnt_lsb 所需位数
		i = 0
		for pSeqParamSet.MaxPicOrderCntLsb>>i != 0 {
			i++
		}
		i--

		// 跳过 pic_order_cnt_lsb
		tmp = H264bsdGetBits(&tmpStrmData, i)
		if tmp == END_OF_STREAM {
			return HANTRO_NOK
		}

		if pPicParamSet.PicOrderPresentFlag != 0 {
			// 跳过 delta_pic_order_cnt_bottom
			tmp = H264bsdDecodeExpGolombSigned(&tmpStrmData, &ivalue)
			if tmp != HANTRO_OK {
				return tmp
			}
		}
	}

	if pSeqParamSet.PicOrderCntType == 1 &&
		pSeqParamSet.DeltaPicOrderAlwaysZeroFlag == 0 {
		// 跳过 delta_pic_order_cnt[0]
		tmp = H264bsdDecodeExpGolombSigned(&tmpStrmData, &ivalue)
		if tmp != HANTRO_OK {
			return tmp
		}

		// 跳过 delta_pic_order_cnt[1](存在时)
		if pPicParamSet.PicOrderPresentFlag != 0 {
			tmp = H264bsdDecodeExpGolombSigned(&tmpStrmData, &ivalue)
			if tmp != HANTRO_OK {
				return tmp
			}
		}
	}

	// 跳过 redundant_pic_cnt
	if pPicParamSet.RedundantPicCntPresentFlag != 0 {
		tmp = H264bsdDecodeExpGolombUnsigned(&tmpStrmData, &value)
		if tmp != HANTRO_OK {
			return tmp
		}
	}

	*noOutputOfPriorPicsFlag = H264bsdGetBits(&tmpStrmData, 1)
	if *noOutputOfPriorPicsFlag == END_OF_STREAM {
		return HANTRO_NOK
	}

	return HANTRO_OK
}
