// pps_slgmap.go 实现 h264bsd 解码器的图像参数集(PPS)码流解码与 slice 组映射表构建。
//
// 来源:Ported from h264bsd (Android Open Source Project, Apache 2.0) via oneam/h264bsd
//
// 本文件对应的 C 文件:
//   - h264bsd_pic_param_set.c:h264bsdDecodePicParamSet(PPS 语法解析)
//   - h264bsd_slice_group_map.c:h264bsdDecodeSliceGroupMap 与 6 个 static 映射
//     构建函数(DecodeInterleavedMap/DecodeDispersedMap/DecodeForegroundLeftOverMap/
//     DecodeBoxOutMap/DecodeRasterScanMap/DecodeWipeMap)
//
// 翻译说明:
//   - C 参数名 map 与 Go 关键字冲突,统一改名为 groupMap,语义不变;
//   - 调试宏 ASSERT/EPRINT/DEBUG/RANGE_CHECK 调用删除,EPRINT 的原始消息以
//     注释保留便于对拍;ALLOCATE/FREE 由 make() 与 GC 接管,内存分配失败分支
//     (MEMORY_ALLOCATION_ERROR)在 Go 下不可达,不保留返回路径;
//   - 引用的外部函数 H264bsdGetBits、H264bsdDecodeExpGolombUnsigned、
//     H264bsdDecodeExpGolombSigned、H264bsdRbspTrailingBits 由 util/vlc/stream
//     模块的翻译文件提供,本文件不含其定义。
package h264dec

// ceilLog2NumSliceGroups 为 ceil(log2(numSliceGroups)) 查找表,即表示区间
// [0, numSliceGroups) 所需的位长;下标为 numSliceGroups-1(取值 0..7,即
// numSliceGroups 为 1..8)。C 中为 static const,MAX_NUM_SLICE_GROUPS 大于 8
// 时需同步扩表。
// C: h264bsd_pic_param_set.c 53 行 CeilLog2NumSliceGroups
var ceilLog2NumSliceGroups = [8]u32{1, 1, 2, 2, 3, 3, 3, 3}

// H264bsdDecodePicParamSet 从码流解码图像参数集(PPS)信息。
// 函数会为映射类型 0 分配 RunLength、类型 2 分配 TopLeft/BottomRight、类型 6
// 分配 SliceGroupId;部分映射参数的合法性依赖图像尺寸,此处不检查,延后到
// 参数集激活阶段(C 版同样如此,见 CheckPps)。
// 参数 pStrmData 为位流游标;pPicParamSet 为解码结果输出结构,进入时整体清零
// (对应 C memset)。
// 返回 HANTRO_OK 成功;HANTRO_NOK 信息非法或流提前结束。
//
// C: h264bsd_pic_param_set.c 90 行 h264bsdDecodePicParamSet
func H264bsdDecodePicParamSet(pStrmData *StrmDataT, pPicParamSet *PicParamSetT) u32 {

	var tmp, value u32
	var itmp i32

	// 对应 C memset(pPicParamSet, 0, sizeof(picParamSet_t)),切片字段随之置 nil
	*pPicParamSet = PicParamSetT{}

	tmp = H264bsdDecodeExpGolombUnsigned(pStrmData, &pPicParamSet.PicParameterSetId)
	if tmp != HANTRO_OK {
		return tmp
	}
	if pPicParamSet.PicParameterSetId >= MAX_NUM_PIC_PARAM_SETS {
		// EPRINT("pic_parameter_set_id")
		return HANTRO_NOK
	}

	tmp = H264bsdDecodeExpGolombUnsigned(pStrmData, &pPicParamSet.SeqParameterSetId)
	if tmp != HANTRO_OK {
		return tmp
	}
	if pPicParamSet.SeqParameterSetId >= MAX_NUM_SEQ_PARAM_SETS {
		// EPRINT("seq_param_set_id")
		return HANTRO_NOK
	}

	// entropy_coding_mode_flag,baseline 档次必须为 0
	tmp = H264bsdGetBits(pStrmData, 1)
	if tmp != 0 {
		// EPRINT("entropy_coding_mode_flag");C 版未单判 END_OF_STREAM,
		// 流耗尽返回的非零值同样走到本分支
		return HANTRO_NOK
	}

	tmp = H264bsdGetBits(pStrmData, 1)
	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}
	pPicParamSet.PicOrderPresentFlag = HANTRO_FALSE
	if tmp == 1 {
		pPicParamSet.PicOrderPresentFlag = HANTRO_TRUE
	}

	// num_slice_groups_minus1
	tmp = H264bsdDecodeExpGolombUnsigned(pStrmData, &value)
	if tmp != HANTRO_OK {
		return tmp
	}
	pPicParamSet.NumSliceGroups = value + 1
	if pPicParamSet.NumSliceGroups > MAX_NUM_SLICE_GROUPS {
		// EPRINT("num_slice_groups_minus1")
		return HANTRO_NOK
	}

	// 多于一个 slice 组时才解码映射信息
	if pPicParamSet.NumSliceGroups > 1 {
		tmp = H264bsdDecodeExpGolombUnsigned(pStrmData, &pPicParamSet.SliceGroupMapType)
		if tmp != HANTRO_OK {
			return tmp
		}
		if pPicParamSet.SliceGroupMapType > 6 {
			// EPRINT("slice_group_map_type")
			return HANTRO_NOK
		}

		if pPicParamSet.SliceGroupMapType == 0 {
			// C: ALLOCATE(runLength, numSliceGroups, u32)
			pPicParamSet.RunLength = make([]u32, pPicParamSet.NumSliceGroups)
			for i := u32(0); i < pPicParamSet.NumSliceGroups; i++ {
				tmp = H264bsdDecodeExpGolombUnsigned(pStrmData, &value)
				if tmp != HANTRO_OK {
					return tmp
				}
				pPicParamSet.RunLength[i] = value + 1
				// 参数取值在 CheckPps() 中检查
			}
		} else if pPicParamSet.SliceGroupMapType == 2 {
			// C: ALLOCATE(topLeft/bottomRight, numSliceGroups-1, u32)
			pPicParamSet.TopLeft = make([]u32, pPicParamSet.NumSliceGroups-1)
			pPicParamSet.BottomRight = make([]u32, pPicParamSet.NumSliceGroups-1)
			for i := u32(0); i < pPicParamSet.NumSliceGroups-1; i++ {
				tmp = H264bsdDecodeExpGolombUnsigned(pStrmData, &value)
				if tmp != HANTRO_OK {
					return tmp
				}
				pPicParamSet.TopLeft[i] = value
				tmp = H264bsdDecodeExpGolombUnsigned(pStrmData, &value)
				if tmp != HANTRO_OK {
					return tmp
				}
				pPicParamSet.BottomRight[i] = value
				// 参数取值在 CheckPps() 中检查
			}
		} else if pPicParamSet.SliceGroupMapType == 3 ||
			pPicParamSet.SliceGroupMapType == 4 ||
			pPicParamSet.SliceGroupMapType == 5 {
			tmp = H264bsdGetBits(pStrmData, 1)
			if tmp == END_OF_STREAM {
				return HANTRO_NOK
			}
			pPicParamSet.SliceGroupChangeDirectionFlag = HANTRO_FALSE
			if tmp == 1 {
				pPicParamSet.SliceGroupChangeDirectionFlag = HANTRO_TRUE
			}
			tmp = H264bsdDecodeExpGolombUnsigned(pStrmData, &value)
			if tmp != HANTRO_OK {
				return tmp
			}
			pPicParamSet.SliceGroupChangeRate = value + 1
			// 参数取值在 CheckPps() 中检查
		} else if pPicParamSet.SliceGroupMapType == 6 {
			tmp = H264bsdDecodeExpGolombUnsigned(pStrmData, &value)
			if tmp != HANTRO_OK {
				return tmp
			}
			pPicParamSet.PicSizeInMapUnits = value + 1

			// C: ALLOCATE(sliceGroupId, picSizeInMapUnits, u32)
			pPicParamSet.SliceGroupId = make([]u32, pPicParamSet.PicSizeInMapUnits)

			// 表示区间 [0, numSliceGroups) 所需位长
			tmp = ceilLog2NumSliceGroups[pPicParamSet.NumSliceGroups-1]

			for i := u32(0); i < pPicParamSet.PicSizeInMapUnits; i++ {
				pPicParamSet.SliceGroupId[i] = H264bsdGetBits(pStrmData, tmp)
				if pPicParamSet.SliceGroupId[i] >= pPicParamSet.NumSliceGroups {
					// EPRINT("slice_group_id")
					return HANTRO_NOK
				}
			}
		}
	}

	// num_ref_idx_l0_active_minus1
	tmp = H264bsdDecodeExpGolombUnsigned(pStrmData, &value)
	if tmp != HANTRO_OK {
		return tmp
	}
	if value > 31 {
		// EPRINT("num_ref_idx_l0_active_minus1")
		return HANTRO_NOK
	}
	pPicParamSet.NumRefIdxL0Active = value + 1

	// num_ref_idx_l1_active_minus1(C 版解析后仅做范围检查,不存储)
	tmp = H264bsdDecodeExpGolombUnsigned(pStrmData, &value)
	if tmp != HANTRO_OK {
		return tmp
	}
	if value > 31 {
		// EPRINT("num_ref_idx_l1_active_minus1")
		return HANTRO_NOK
	}

	// weighted_pred_flag,baseline 档次必须为 0
	tmp = H264bsdGetBits(pStrmData, 1)
	if tmp != 0 {
		// EPRINT("weighted_pred_flag")
		return HANTRO_NOK
	}

	// weighted_bipred_idc,baseline 档次必须为 0..2
	tmp = H264bsdGetBits(pStrmData, 2)
	if tmp > 2 {
		// EPRINT("weighted_bipred_idc")
		return HANTRO_NOK
	}

	// pic_init_qp_minus26
	tmp = H264bsdDecodeExpGolombSigned(pStrmData, &itmp)
	if tmp != HANTRO_OK {
		return tmp
	}
	if itmp < -26 || itmp > 25 {
		// EPRINT("pic_init_qp_minus26")
		return HANTRO_NOK
	}
	pPicParamSet.PicInitQp = u32(itmp + 26)

	// pic_init_qs_minus26(C 版解析后仅做范围检查,不存储)
	tmp = H264bsdDecodeExpGolombSigned(pStrmData, &itmp)
	if tmp != HANTRO_OK {
		return tmp
	}
	if itmp < -26 || itmp > 25 {
		// EPRINT("pic_init_qs_minus26")
		return HANTRO_NOK
	}

	// chroma_qp_index_offset
	tmp = H264bsdDecodeExpGolombSigned(pStrmData, &itmp)
	if tmp != HANTRO_OK {
		return tmp
	}
	if itmp < -12 || itmp > 12 {
		// EPRINT("chroma_qp_index_offset")
		return HANTRO_NOK
	}
	pPicParamSet.ChromaQpIndexOffset = itmp

	tmp = H264bsdGetBits(pStrmData, 1)
	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}
	pPicParamSet.DeblockingFilterControlPresentFlag = HANTRO_FALSE
	if tmp == 1 {
		pPicParamSet.DeblockingFilterControlPresentFlag = HANTRO_TRUE
	}

	tmp = H264bsdGetBits(pStrmData, 1)
	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}
	pPicParamSet.ConstrainedIntraPredFlag = HANTRO_FALSE
	if tmp == 1 {
		pPicParamSet.ConstrainedIntraPredFlag = HANTRO_TRUE
	}

	tmp = H264bsdGetBits(pStrmData, 1)
	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}
	pPicParamSet.RedundantPicCntPresentFlag = HANTRO_FALSE
	if tmp == 1 {
		pPicParamSet.RedundantPicCntPresentFlag = HANTRO_TRUE
	}

	// 忽略 trailing bits 的可能错误(C 版注释:参数集尾部位错误不视为失败)
	H264bsdRbspTrailingBits(pStrmData)

	return HANTRO_OK
}

// decodeInterleavedMap 构建 interleaved 型 slice 组映射(slice_group_map_type 0):
// 按 runLength 给出的游程长度依组号 0..numSliceGroups-1 轮流为各组分配合 map
// 单元,直到填满 picSize 个单元。
// 参数 groupMap 为映射表输出(C 参数名 map 因 Go 关键字改名,下同)。
//
// C: h264bsd_slice_group_map.c 121 行 DecodeInterleavedMap
func decodeInterleavedMap(groupMap []u32, numSliceGroups u32, runLength []u32, picSize u32) {

	i := u32(0)
	// C 为 do-while:即使 picSize 为 0 也先执行一轮再判断退出
	for {
		// C for (group = 0; group < numSliceGroups && i < picSize;
		//       i += runLength[group++])
		for group := u32(0); group < numSliceGroups && i < picSize; {
			for j := u32(0); j < runLength[group] && i+j < picSize; j++ {
				groupMap[i+j] = group
			}
			// C for 增量:i += runLength[group++]
			i += runLength[group]
			group++
		}
		if !(i < picSize) {
			break
		}
	}
}

// decodeDispersedMap 构建 dispersed 型 slice 组映射(slice_group_map_type 1):
// 组号 = (列坐标 + (行坐标 × numSliceGroups)/2) mod numSliceGroups。
//
// C: h264bsd_slice_group_map.c 175 行 DecodeDispersedMap
func decodeDispersedMap(groupMap []u32, numSliceGroups u32, picWidth u32, picHeight u32) {

	picSize := picWidth * picHeight

	for i := u32(0); i < picSize; i++ {
		groupMap[i] = ((i % picWidth) + (((i / picWidth) * numSliceGroups) >> 1)) % numSliceGroups
	}
}

// decodeForegroundLeftOverMap 构建 foreground with left-over 型映射
// (slice_group_map_type 2):整图先填最后一组,再按 topLeft/bottomRight 给出的
// 矩形自后向前用各组号覆盖,前面的矩形覆盖后面的。
//
// C: h264bsd_slice_group_map.c 226 行 DecodeForegroundLeftOverMap
func decodeForegroundLeftOverMap(groupMap []u32, numSliceGroups u32, topLeft []u32, bottomRight []u32, picWidth u32, picHeight u32) {

	picSize := picWidth * picHeight

	for i := u32(0); i < picSize; i++ {
		groupMap[i] = numSliceGroups - 1
	}

	// C 循环 for (group = numSliceGroups - 1; group--; ):条件先判断后自减且
	// 无增量表达式,循环体实际处理的组号为 numSliceGroups-2 .. 0
	for group := numSliceGroups - 1; group != 0; {
		group--
		yTopLeft := topLeft[group] / picWidth
		xTopLeft := topLeft[group] % picWidth
		yBottomRight := bottomRight[group] / picWidth
		xBottomRight := bottomRight[group] % picWidth

		for y := yTopLeft; y <= yBottomRight; y++ {
			for x := xTopLeft; x <= xBottomRight; x++ {
				groupMap[y*picWidth+x] = group
			}
		}
	}
}

// decodeBoxOutMap 构建 box-out 型 slice 组映射(slice_group_map_type 3):
// 从图中心单元出发按 box-out 行进规则,为 slice 组 0 圈定
// unitsInSliceGroup0 个 map 单元,其余单元保持组 1。
// 参数 sliceGroupChangeDirectionFlag 决定起点与初始行进方向。
//
// C: h264bsd_slice_group_map.c 295 行 DecodeBoxOutMap
func decodeBoxOutMap(groupMap []u32, sliceGroupChangeDirectionFlag u32, unitsInSliceGroup0 u32, picWidth u32, picHeight u32) {

	var mapUnitVacant u32

	picSize := picWidth * picHeight

	for i := u32(0); i < picSize; i++ {
		groupMap[i] = 1
	}

	// C 中 x/y 为 i32,由 u32 右移结果隐式赋值而来,此处显式转换,位模式一致
	x := i32((picWidth - u32(sliceGroupChangeDirectionFlag)) >> 1)
	y := i32((picHeight - u32(sliceGroupChangeDirectionFlag)) >> 1)

	leftBound := x
	topBound := y
	rightBound := x
	bottomBound := y

	xDir := i32(sliceGroupChangeDirectionFlag) - 1
	yDir := i32(sliceGroupChangeDirectionFlag)

	// C 循环增量 k += mapUnitVacant ? 1 : 0:仅当本单元原为空置(组 1)被
	// 占用后 k 才前进,已占用单元不消耗配额
	for k := u32(0); k < unitsInSliceGroup0; {
		mapUnitVacant = HANTRO_FALSE
		if groupMap[u32(y)*picWidth+u32(x)] == 1 {
			mapUnitVacant = HANTRO_TRUE
		}

		if mapUnitVacant != 0 {
			groupMap[u32(y)*picWidth+u32(x)] = 0
		}

		if xDir == -1 && x == leftBound {
			leftBound = MAX(leftBound-1, 0)
			x = leftBound
			xDir = 0
			yDir = 2*i32(sliceGroupChangeDirectionFlag) - 1
		} else if xDir == 1 && x == rightBound {
			rightBound = MIN(rightBound+1, i32(picWidth)-1)
			x = rightBound
			xDir = 0
			yDir = 1 - 2*i32(sliceGroupChangeDirectionFlag)
		} else if yDir == -1 && y == topBound {
			topBound = MAX(topBound-1, 0)
			y = topBound
			xDir = 1 - 2*i32(sliceGroupChangeDirectionFlag)
			yDir = 0
		} else if yDir == 1 && y == bottomBound {
			bottomBound = MIN(bottomBound+1, i32(picHeight)-1)
			y = bottomBound
			xDir = 2*i32(sliceGroupChangeDirectionFlag) - 1
			yDir = 0
		} else {
			x += xDir
			y += yDir
		}

		if mapUnitVacant != 0 {
			k++
		}
	}
}

// decodeRasterScanMap 构建 raster scan 型 slice 组映射(slice_group_map_type 4):
// 前 sizeOfUpperLeftGroup 个 map 单元属上左组(组号由方向标志决定),其余属另一组。
//
// C: h264bsd_slice_group_map.c 401 行 DecodeRasterScanMap
func decodeRasterScanMap(groupMap []u32, sliceGroupChangeDirectionFlag u32, sizeOfUpperLeftGroup u32, picSize u32) {

	for i := u32(0); i < picSize; i++ {
		if i < sizeOfUpperLeftGroup {
			groupMap[i] = sliceGroupChangeDirectionFlag
		} else {
			groupMap[i] = 1 - sliceGroupChangeDirectionFlag
		}
	}
}

// decodeWipeMap 构建 wipe 型 slice 组映射(slice_group_map_type 5):按列优先
// (先列后行)顺序,前 sizeOfUpperLeftGroup 个 map 单元属上左组,其余属另一组。
//
// C: h264bsd_slice_group_map.c 449 行 DecodeWipeMap
func decodeWipeMap(groupMap []u32, sliceGroupChangeDirectionFlag u32, sizeOfUpperLeftGroup u32, picWidth u32, picHeight u32) {

	k := u32(0)
	for j := u32(0); j < picWidth; j++ {
		for i := u32(0); i < picHeight; i++ {
			// C 条件 k++:先取当前值比较,随后无条件自增
			if k < sizeOfUpperLeftGroup {
				groupMap[i*picWidth+j] = sliceGroupChangeDirectionFlag
			} else {
				groupMap[i*picWidth+j] = 1 - sliceGroupChangeDirectionFlag
			}
			k++
		}
	}
}

// H264bsdDecodeSliceGroupMap 按活跃 PPS 构建 MB 地址到 slice 组号的映射表。
// 各映射类型的构建逻辑由上方独立函数完成;只有一个 slice 组时整图置组 0。
// 参数 groupMap 为映射表输出,长度须不小于 picWidth*picHeight;
// sliceGroupChangeCycle 为本 slice 的组变换周期;picWidth/picHeight 为图像
// 尺寸(MB 为单位)。
//
// C: h264bsd_slice_group_map.c 504 行 h264bsdDecodeSliceGroupMap
func H264bsdDecodeSliceGroupMap(groupMap []u32, pps *PicParamSetT, sliceGroupChangeCycle u32, picWidth u32, picHeight u32) {

	var unitsInSliceGroup0 u32
	var sizeOfUpperLeftGroup u32

	picSize := picWidth * picHeight

	// 只有一个 slice 组 → 所有宏块属组 0(对应 C memset(map, 0, picSize*4))
	if pps.NumSliceGroups == 1 {
		for i := u32(0); i < picSize; i++ {
			groupMap[i] = 0
		}
		return
	}

	if pps.SliceGroupMapType > 2 && pps.SliceGroupMapType < 6 {
		// 组 0 的 map 单元数 = 变换周期 × 变换速率,截断到图大小
		// (C: u32 乘法可回绕后与 picSize 取小,Go 无符号乘法行为一致)
		unitsInSliceGroup0 = MIN(sliceGroupChangeCycle*pps.SliceGroupChangeRate, picSize)

		if pps.SliceGroupMapType == 4 || pps.SliceGroupMapType == 5 {
			if pps.SliceGroupChangeDirectionFlag != 0 {
				sizeOfUpperLeftGroup = picSize - unitsInSliceGroup0
			} else {
				sizeOfUpperLeftGroup = unitsInSliceGroup0
			}
		}
	}

	switch pps.SliceGroupMapType {
	case 0:
		decodeInterleavedMap(groupMap, pps.NumSliceGroups, pps.RunLength, picSize)

	case 1:
		decodeDispersedMap(groupMap, pps.NumSliceGroups, picWidth, picHeight)

	case 2:
		decodeForegroundLeftOverMap(groupMap, pps.NumSliceGroups, pps.TopLeft, pps.BottomRight, picWidth, picHeight)

	case 3:
		decodeBoxOutMap(groupMap, pps.SliceGroupChangeDirectionFlag, unitsInSliceGroup0, picWidth, picHeight)

	case 4:
		decodeRasterScanMap(groupMap, pps.SliceGroupChangeDirectionFlag, sizeOfUpperLeftGroup, picSize)

	case 5:
		decodeWipeMap(groupMap, pps.SliceGroupChangeDirectionFlag, sizeOfUpperLeftGroup, picWidth, picHeight)

	default:
		// slice_group_map_type 6:直接查 PPS 解码出的组号表
		// (调用方保证 picSize 与 PPS 的 picSizeInMapUnits 一致,激活阶段校验)
		for i := u32(0); i < picSize; i++ {
			groupMap[i] = pps.SliceGroupId[i]
		}
	}
}
