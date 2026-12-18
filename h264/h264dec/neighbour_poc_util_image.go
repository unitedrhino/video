// h264dec 包:邻居宏块、图像顺序计数(POC)、通用工具与图像写回模块。
//
// Ported from h264bsd (Android Open Source Project, Apache 2.0) via oneam/h264bsd。
// 本文件对应 C 文件:h264bsd_neighbour.c、h264bsd_pic_order_cnt.c、
// h264bsd_util.c、h264bsd_image.c。
//
// 翻译说明:
//   - C 中经 u32*/i32* 指针别名做的逐 4 字节读写(图像写回路径),在不解译数值、
//     输入输出缓冲独立的前提下等价于小端机器上的连续字节搬运,Go 以 copy 表达;
//   - ASSERT/EPRINT/RANGE_CHECK 等调试宏与 H264DEC_NEON/H264DEC_OMXDL 条件编译
//     分支按 types.go 约定删除(取默认构建路径);
//   - 图像偏移公式依赖 image.Width/Height 存的是 MB 单位(picWidthInMbs/
//     picHeightInMbs,见 h264bsd_storage.c 334 行),与 C 完全一致。
package h264dec

// ---------------------------------------------------------------------------
// neighbour 模块(h264bsd_neighbour.c)
// ---------------------------------------------------------------------------

// nA4x4B 每个块的左邻居表:前 16 项为亮度块,随后 4 项 Cb、4 项 Cr。
// C: h264bsd_neighbour.c 65 行 N_A_4x4B(static)。
var nA4x4B = [24]NeighbourT{
	{MB_A, 5}, {MB_CURR, 0}, {MB_A, 7}, {MB_CURR, 2},
	{MB_CURR, 1}, {MB_CURR, 4}, {MB_CURR, 3}, {MB_CURR, 6},
	{MB_A, 13}, {MB_CURR, 8}, {MB_A, 15}, {MB_CURR, 10},
	{MB_CURR, 9}, {MB_CURR, 12}, {MB_CURR, 11}, {MB_CURR, 14},
	{MB_A, 17}, {MB_CURR, 16}, {MB_A, 19}, {MB_CURR, 18},
	{MB_A, 21}, {MB_CURR, 20}, {MB_A, 23}, {MB_CURR, 22},
}

// nB4x4B 每个块的上邻居表。C: h264bsd_neighbour.c 74 行 N_B_4x4B(static)。
var nB4x4B = [24]NeighbourT{
	{MB_B, 10}, {MB_B, 11}, {MB_CURR, 0}, {MB_CURR, 1},
	{MB_B, 14}, {MB_B, 15}, {MB_CURR, 4}, {MB_CURR, 5},
	{MB_CURR, 2}, {MB_CURR, 3}, {MB_CURR, 8}, {MB_CURR, 9},
	{MB_CURR, 6}, {MB_CURR, 7}, {MB_CURR, 12}, {MB_CURR, 13},
	{MB_B, 18}, {MB_B, 19}, {MB_CURR, 16}, {MB_CURR, 17},
	{MB_B, 22}, {MB_B, 23}, {MB_CURR, 20}, {MB_CURR, 21},
}

// nC4x4B 每个块的右上邻居表。C: h264bsd_neighbour.c 83 行 N_C_4x4B(static)。
var nC4x4B = [24]NeighbourT{
	{MB_B, 11}, {MB_B, 14}, {MB_CURR, 1}, {MB_NA, 4},
	{MB_B, 15}, {MB_C, 10}, {MB_CURR, 5}, {MB_NA, 0},
	{MB_CURR, 3}, {MB_CURR, 6}, {MB_CURR, 9}, {MB_NA, 12},
	{MB_CURR, 7}, {MB_NA, 2}, {MB_CURR, 13}, {MB_NA, 8},
	{MB_B, 19}, {MB_C, 18}, {MB_CURR, 17}, {MB_NA, 16},
	{MB_B, 23}, {MB_C, 22}, {MB_CURR, 21}, {MB_NA, 20},
}

// nD4x4B 每个块的左上邻居表。C: h264bsd_neighbour.c 92 行 N_D_4x4B(static)。
var nD4x4B = [24]NeighbourT{
	{MB_D, 15}, {MB_B, 10}, {MB_A, 5}, {MB_CURR, 0},
	{MB_B, 11}, {MB_B, 14}, {MB_CURR, 1}, {MB_CURR, 4},
	{MB_A, 7}, {MB_CURR, 2}, {MB_A, 13}, {MB_CURR, 8},
	{MB_CURR, 3}, {MB_CURR, 6}, {MB_CURR, 9}, {MB_CURR, 12},
	{MB_D, 19}, {MB_B, 18}, {MB_A, 17}, {MB_CURR, 16},
	{MB_D, 23}, {MB_B, 22}, {MB_A, 21}, {MB_CURR, 20},
}

// H264bsdInitMbNeighbours 初始化每个宏块的邻居指针,使其指向左、上、右上、
// 左上宏块;邻居越出图像时置 nil。pMbStorage 为整图 MB 存储数组(C 中为
// mbStorage_t 数组首指针,按缓冲区语义译为切片)。
// C: h264bsd_neighbour.c 128 行 h264bsdInitMbNeighbours。
func H264bsdInitMbNeighbours(pMbStorage []MbStorageT, picWidth u32, picSizeInMbs u32) {
	var i u32
	var row u32
	var col u32

	row = 0
	col = 0

	for i = 0; i < picSizeInMbs; i++ {
		if col != 0 {
			pMbStorage[i].MbA = &pMbStorage[i-1]
		} else {
			pMbStorage[i].MbA = nil
		}

		if row != 0 {
			pMbStorage[i].MbB = &pMbStorage[i-picWidth]
		} else {
			pMbStorage[i].MbB = nil
		}

		if row != 0 && (col < picWidth-1) {
			pMbStorage[i].MbC = &pMbStorage[i-(picWidth-1)]
		} else {
			pMbStorage[i].MbC = nil
		}

		if row != 0 && col != 0 {
			pMbStorage[i].MbD = &pMbStorage[i-(picWidth+1)]
		} else {
			pMbStorage[i].MbD = nil
		}

		col++
		if col == picWidth {
			col = 0
			row++
		}
	}
}

// H264bsdGetNeighbourMb 返回指定方位的邻居宏块;不可用时返回 nil。
// C: h264bsd_neighbour.c 199 行 h264bsdGetNeighbourMb。
func H264bsdGetNeighbourMb(pMb *MbStorageT, neighbour NeighbourMbE) *MbStorageT {
	if neighbour == MB_A {
		return pMb.MbA
	} else if neighbour == MB_B {
		return pMb.MbB
	} else if neighbour == MB_C {
		return pMb.MbC
	} else if neighbour == MB_D {
		return pMb.MbD
	} else if neighbour == MB_CURR {
		return pMb
	}
	return nil
}

// H264bsdNeighbour4x4BlockA 返回指定块的左邻居定位(指向包级邻居表的元素,
// 与 C 返回表内指针一致)。C: h264bsd_neighbour.c 242 行 h264bsdNeighbour4x4BlockA。
func H264bsdNeighbour4x4BlockA(blockIndex u32) *NeighbourT {
	return &nA4x4B[blockIndex]
}

// H264bsdNeighbour4x4BlockB 返回指定块的上邻居定位。
// C: h264bsd_neighbour.c 273 行 h264bsdNeighbour4x4BlockB。
func H264bsdNeighbour4x4BlockB(blockIndex u32) *NeighbourT {
	return &nB4x4B[blockIndex]
}

// H264bsdNeighbour4x4BlockC 返回指定块的右上邻居定位。
// C: h264bsd_neighbour.c 304 行 h264bsdNeighbour4x4BlockC。
func H264bsdNeighbour4x4BlockC(blockIndex u32) *NeighbourT {
	return &nC4x4B[blockIndex]
}

// H264bsdNeighbour4x4BlockD 返回指定块的左上邻居定位。
// C: h264bsd_neighbour.c 335 行 h264bsdNeighbour4x4BlockD。
func H264bsdNeighbour4x4BlockD(blockIndex u32) *NeighbourT {
	return &nD4x4B[blockIndex]
}

// H264bsdIsNeighbourAvailable 检查邻居宏块是否可用:邻居在图像内(nil 检查)
// 且与当前宏块属于同一 slice 才可用。
// C: h264bsd_neighbour.c 370 行 h264bsdIsNeighbourAvailable。
func H264bsdIsNeighbourAvailable(pMb *MbStorageT, pNeighbour *MbStorageT) u32 {
	if pNeighbour == nil || pMb.SliceId != pNeighbour.SliceId {
		return HANTRO_FALSE
	}
	return HANTRO_TRUE
}

// ---------------------------------------------------------------------------
// pic_order_cnt 模块(h264bsd_pic_order_cnt.c)
// ---------------------------------------------------------------------------

// H264bsdDecodePicOrderCnt 计算当前图像的图像顺序计数(POC),实现标准全部
// 三种 POC 类型(0/1/2),类型取自 sps。返回顶场与底场 POC 中的较小值;
// 同时把下一帧计算所需的状态写回 poc。
// C: h264bsd_pic_order_cnt.c 80 行 h264bsdDecodePicOrderCnt。
// C 中 #if 0 禁用的"逐帧推进 prevFrameNum"预处理块未翻译。
func H264bsdDecodePicOrderCnt(poc *PocStorageT, sps *SeqParamSetT,
	pSliceHeader *SliceHeaderT, pNalUnit *NalUnitT) i32 {
	var i u32
	var picOrderCnt i32
	var frameNumOffset u32
	var absFrameNum u32
	var picOrderCntCycleCnt u32
	var frameNumInPicOrderCntCycle u32
	var expectedDeltaPicOrderCntCycle i32
	var containsMmco5 u32

	// 检查当前 slice 是否包含 mmco==5 命令。C 依赖 operation 数组末位的 0
	// 终止元素;Go 版补充数组边界保护避免 panic,正常码流下行为一致。
	containsMmco5 = HANTRO_FALSE
	if pSliceHeader.DecRefPicMarking.AdaptiveRefPicMarkingModeFlag != 0 {
		i = 0
		for i < u32(len(pSliceHeader.DecRefPicMarking.Operation)) &&
			pSliceHeader.DecRefPicMarking.Operation[i].MemoryManagementControlOperation != 0 {
			if pSliceHeader.DecRefPicMarking.Operation[i].MemoryManagementControlOperation == 5 {
				containsMmco5 = HANTRO_TRUE
				break
			}
			i++
		}
	}

	switch sps.PicOrderCntType {

	case 0:
		// IDR 帧时设置 prevPicOrderCnt 值
		if IsIdrNalUnit(pNalUnit) {
			poc.PrevPicOrderCntMsb = 0
			poc.PrevPicOrderCntLsb = 0
		}

		// 计算 picOrderCntMsb(暂存于 picOrderCnt)
		if (pSliceHeader.PicOrderCntLsb < poc.PrevPicOrderCntLsb) &&
			((poc.PrevPicOrderCntLsb - pSliceHeader.PicOrderCntLsb) >=
				sps.MaxPicOrderCntLsb/2) {
			picOrderCnt = poc.PrevPicOrderCntMsb + i32(sps.MaxPicOrderCntLsb)
		} else if (pSliceHeader.PicOrderCntLsb > poc.PrevPicOrderCntLsb) &&
			((pSliceHeader.PicOrderCntLsb - poc.PrevPicOrderCntLsb) >
				sps.MaxPicOrderCntLsb/2) {
			picOrderCnt = poc.PrevPicOrderCntMsb - i32(sps.MaxPicOrderCntLsb)
		} else {
			picOrderCnt = poc.PrevPicOrderCntMsb
		}

		// 标准规定 prevPicOrderCntMsb 取自上一个参考帧 → 仅当前帧为参考帧时更新
		if pNalUnit.NalRefIdc != 0 {
			poc.PrevPicOrderCntMsb = picOrderCnt
		}

		// 计算顶场 order cnt(暂存于 picOrderCnt)
		picOrderCnt += i32(pSliceHeader.PicOrderCntLsb)

		// 底场差分为负 → 底场是最小 POC
		if pSliceHeader.DeltaPicOrderCntBottom < 0 {
			picOrderCnt += pSliceHeader.DeltaPicOrderCntBottom
		}

		// 标准规定 prevPicOrderCntLsb 取自上一个参考帧 → 仅参考帧时更新
		if pNalUnit.NalRefIdc != 0 {
			// 当前帧含 mmco5 时修改要保存的值
			if containsMmco5 != 0 {
				poc.PrevPicOrderCntMsb = 0
				// mmco5 后 prevPicOrderCntLsb 应为上一帧顶场 POC:顶场为最小
				// (底场差分非负)时为 0,否则为 -deltaPicOrderCntBottom
				if pSliceHeader.DeltaPicOrderCntBottom < 0 {
					poc.PrevPicOrderCntLsb = u32(-pSliceHeader.DeltaPicOrderCntBottom)
				} else {
					poc.PrevPicOrderCntLsb = 0
				}
				picOrderCnt = 0
			} else {
				poc.PrevPicOrderCntLsb = pSliceHeader.PicOrderCntLsb
			}
		}

	case 1:

		// 标准步骤 1
		if IsIdrNalUnit(pNalUnit) {
			frameNumOffset = 0
		} else if poc.PrevFrameNum > pSliceHeader.FrameNum {
			frameNumOffset = poc.PrevFrameNumOffset + sps.MaxFrameNum
		} else {
			frameNumOffset = poc.PrevFrameNumOffset
		}

		// 步骤 2
		if sps.NumRefFramesInPicOrderCntCycle != 0 {
			absFrameNum = frameNumOffset + pSliceHeader.FrameNum
		} else {
			absFrameNum = 0
		}

		if pNalUnit.NalRefIdc == 0 && absFrameNum > 0 {
			absFrameNum -= 1
		}

		// 步骤 3(picOrderCntCycleCnt/frameNumInPicOrderCntCycle 仅在
		// absFrameNum > 0 时赋值并使用,与 C 的初始化依赖一致)
		if absFrameNum > 0 {
			picOrderCntCycleCnt = (absFrameNum - 1) / sps.NumRefFramesInPicOrderCntCycle
			frameNumInPicOrderCntCycle = (absFrameNum - 1) % sps.NumRefFramesInPicOrderCntCycle
		}

		// 步骤 4
		expectedDeltaPicOrderCntCycle = 0
		for i = 0; i < sps.NumRefFramesInPicOrderCntCycle; i++ {
			expectedDeltaPicOrderCntCycle += sps.OffsetForRefFrame[i]
		}

		// 步骤 5(picOrderCnt 暂存 expectedPicOrderCnt)
		if absFrameNum > 0 {
			picOrderCnt = i32(picOrderCntCycleCnt) * expectedDeltaPicOrderCntCycle
			for i = 0; i <= frameNumInPicOrderCntCycle; i++ {
				picOrderCnt += sps.OffsetForRefFrame[i]
			}
		} else {
			picOrderCnt = 0
		}

		if pNalUnit.NalRefIdc == 0 {
			picOrderCnt += sps.OffsetForNonRefPic
		}

		// 步骤 6:底场差分为正时 picOrderCnt 为顶场 order cnt,否则为底场
		picOrderCnt += pSliceHeader.DeltaPicOrderCnt[0]

		if (sps.OffsetForTopToBottomField + pSliceHeader.DeltaPicOrderCnt[1]) < 0 {
			picOrderCnt += sps.OffsetForTopToBottomField + pSliceHeader.DeltaPicOrderCnt[1]
		}

		// 含 mmco5 时将 prevFrameNumOffset/prevFrameNum 清零供下一帧计算,
		// 否则保存 frameNum 与 frameNumOffset
		if containsMmco5 == 0 {
			poc.PrevFrameNumOffset = frameNumOffset
			poc.PrevFrameNum = pSliceHeader.FrameNum
		} else {
			poc.PrevFrameNumOffset = 0
			poc.PrevFrameNum = 0
			picOrderCnt = 0
		}

	default: // case 2
		// 求解 frameNumOffset
		if IsIdrNalUnit(pNalUnit) {
			frameNumOffset = 0
		} else if poc.PrevFrameNum > pSliceHeader.FrameNum {
			frameNumOffset = poc.PrevFrameNumOffset + sps.MaxFrameNum
		} else {
			frameNumOffset = poc.PrevFrameNumOffset
		}

		// 求解 picOrderCnt(类型 2 顶/底场 order cnt 同值)
		if IsIdrNalUnit(pNalUnit) {
			picOrderCnt = 0
		} else if pNalUnit.NalRefIdc == 0 {
			picOrderCnt = 2*i32(frameNumOffset+pSliceHeader.FrameNum) - 1
		} else {
			picOrderCnt = 2 * i32(frameNumOffset+pSliceHeader.FrameNum)
		}

		// 含 mmco5 时清零,否则保存(同类型 1)
		if containsMmco5 == 0 {
			poc.PrevFrameNumOffset = frameNumOffset
			poc.PrevFrameNum = pSliceHeader.FrameNum
		} else {
			poc.PrevFrameNumOffset = 0
			poc.PrevFrameNum = 0
			picOrderCnt = 0
		}

	}

	return picOrderCnt
}

// ---------------------------------------------------------------------------
// util 模块(h264bsd_util.c)
// ---------------------------------------------------------------------------

// stuffingTable RBSP 填充位期望值查找表(按填充位长索引)。
// C: h264bsd_util.c 50 行 stuffingTable(static)。
var stuffingTable = [8]u32{0x1, 0x2, 0x4, 0x8, 0x10, 0x20, 0x40, 0x80}

// H264bsdQpC 色度量化参数随亮度 QP 的查找表。
// C: h264bsd_util.c 53 行 h264bsdQpC(extern 常量表)。
var H264bsdQpC = [52]u32{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19,
	20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 29, 30, 31, 32, 32, 33, 34, 34, 35, 35, 36, 36, 37, 37, 37,
	38, 38, 38, 39, 39, 39, 39}

// H264bsdCountLeadingZeros 统计码字前导零个数。码字右对齐(最低位为码字
// 最后一比特),length 为码字位长。
// C: h264bsd_util.c 81 行 h264bsdCountLeadingZeros(非 H264DEC_NEON 分支)。
func H264bsdCountLeadingZeros(value u32, length u32) u32 {
	zeros := u32(0)
	mask := u32(1) << (length - 1)

	for mask != 0 && (value&mask) == 0 {
		zeros++
		mask >>= 1
	}
	return zeros
}

// H264bsdRbspTrailingBits 检查 RBSP trailing bits(填充位):当前字节剩余
// 位(已对齐则为整个字节)应为 '1' 后跟零个或多个 '0'。
// 返回 HANTRO_OK 表示找到填充位,否则 HANTRO_NOK。
// C: h264bsd_util.c 124 行 h264bsdRbspTrailingBits。
func H264bsdRbspTrailingBits(pStrmData *StrmDataT) u32 {
	stuffingLength := 8 - pStrmData.BitPosInWord

	stuffing := H264bsdGetBits(pStrmData, stuffingLength)
	if stuffing == END_OF_STREAM {
		return HANTRO_NOK
	}

	if stuffing != stuffingTable[stuffingLength-1] {
		return HANTRO_NOK
	}
	return HANTRO_OK
}

// H264bsdMoreRbspData 检查当前 RBSP 是否还有更多数据:剩余位多于 8 位,或
// 末尾位不是 RBSP trailing bits 时有更多数据。
// 返回 HANTRO_TRUE / HANTRO_FALSE。
// C: h264bsd_util.c 172 行 h264bsdMoreRbspData(|| 短路求值与 C 一致)。
func H264bsdMoreRbspData(pStrmData *StrmDataT) u32 {
	bits := pStrmData.StrmBuffSize*8 - pStrmData.StrmBuffReadBits

	if bits == 0 {
		return HANTRO_FALSE
	}

	if (bits > 8) ||
		((H264bsdShowBits32(pStrmData) >> (32 - bits)) != (u32(1) << (bits - 1))) {
		return HANTRO_TRUE
	}
	return HANTRO_FALSE
}

// H264bsdNextMbAddress 返回当前 slice 组中下一个宏块地址;后续无同组宏块时
// 返回 0。pSliceGroupMap 为每个 MB 的 slice 组号。
// C: h264bsd_util.c 219 行 h264bsdNextMbAddress。
func H264bsdNextMbAddress(pSliceGroupMap []u32, picSizeInMbs u32, currMbAddr u32) u32 {
	var i u32
	var sliceGroup u32

	sliceGroup = pSliceGroupMap[currMbAddr]

	i = currMbAddr + 1
	for (i < picSizeInMbs) && (pSliceGroupMap[i] != sliceGroup) {
		i++
	}

	if i == picSizeInMbs {
		i = 0
	}

	return i
}

// H264bsdSetCurrImageMbPointers 设置 image 中当前 MB 的亮度/色度分量游标。
// image.Width/Height 为 MB 单位;C 中 luma/cb/cr 为缓冲区内指针,Go 以
// image.Data 的子切片表达(cr 相对 cb 偏移一个色度平面)。
// C: h264bsd_util.c 265 行 h264bsdSetCurrImageMbPointers。
func H264bsdSetCurrImageMbPointers(image *ImageT, mbNum u32) {
	var width u32
	var height u32
	var picSize u32
	var row u32
	var col u32
	var tmp u32

	width = image.Width
	height = image.Height
	row = mbNum / width
	col = mbNum % width

	tmp = row * width
	picSize = width * height

	// C: image->luma = image->data + col*16 + tmp*256(偏移在 u32 域运算)
	image.Luma = image.Data[col*16+tmp*256:]
	// C: image->cb = image->data + picSize*256 + tmp*64 + col*8
	image.Cb = image.Data[picSize*256+tmp*64+col*8:]
	// C: image->cr = image->cb + picSize*64
	image.Cr = image.Cb[picSize*64:]
}

// ---------------------------------------------------------------------------
// image 模块(h264bsd_image.c)
// ---------------------------------------------------------------------------

// H264bsdWriteMacroblock 将一个宏块写入图像(亮度与色度同时写)。data 为
// 256 字节亮度 + 各 64 字节的两个色度分量。
// C: h264bsd_image.c 81 行 h264bsdWriteMacroblock(非 H264DEC_NEON 分支)。
// C 版经 u32 指针逐 4 字节复制,Go 以等价的逐行字节复制表达;对齐断言已删。
func H264bsdWriteMacroblock(image *ImageT, data []u8) {
	var i u32
	var width u32

	width = image.Width

	// C: lum/cb/cr/ptr 为 u32* 游标,这里以各缓冲区内的字节偏移游标表达
	lumOff := 0
	cbOff := 0
	crOff := 0
	ptrOff := 0

	width *= 4 // C: u32 单位的亮度行距(字节行距 = width*4)
	for i = 16; i != 0; i-- {
		// C: 每行 4 次 u32 读写 = 16 字节连续复制
		copy(image.Luma[lumOff:lumOff+16], data[ptrOff:ptrOff+16])
		lumOff += 16
		ptrOff += 16
		lumOff += int(width-4) * 4 // C: lum += width-4(u32 游标步进)
	}

	width >>= 1 // C: u32 单位的色度行距(字节行距 = width*4)
	for i = 8; i != 0; i-- {
		copy(image.Cb[cbOff:cbOff+8], data[ptrOff:ptrOff+8])
		cbOff += 8
		ptrOff += 8
		cbOff += int(width-2) * 4 // C: cb += width-2
	}

	for i = 8; i != 0; i-- {
		copy(image.Cr[crOff:crOff+8], data[ptrOff:ptrOff+8])
		crOff += 8
		ptrOff += 8
		crOff += int(width-2) * 4 // C: cr += width-2
	}
}

// H264bsdWriteOutputBlocks 将宏块预测数据与残差相加后逐块写入图像。data 为
// 256 字节亮度 + 各 64 字节的两个色度预测;residual 为 24 个块的残差
// (对应 C 的 i32 residual[][16],调用方传 ResidualT.Level 的切片)。
// C: h264bsd_image.c 172 行 h264bsdWriteOutputBlocks(非 H264DEC_OMXDL 分支)。
// C 版空残差分支经 i32* 别名逐 4 字节复制(逐行 4 字节),Go 以 copy 表达;
// clp = h264bsdClip + 512,越界/对齐断言已删除。
func H264bsdWriteOutputBlocks(image *ImageT, mbNum u32, data []u8,
	residual [][16]i32) {
	var i u32
	var picWidth u32
	var picSize u32
	var row u32
	var col u32
	var block u32
	var x u32
	var y u32
	var tmp1 i32
	var tmp2 i32
	var tmp3 i32
	var tmp4 i32

	// C: lum/cb/cr/tmp/imageBlock 为 u8* 游标 → 缓冲区内字节偏移
	lum := 0
	cb := 0
	cr := 0
	tmp := 0
	imageBlock := 0
	// C: pRes 指向 residual[block] 首元素,*pRes++ → 游标索引
	var pRes []i32
	pResIdx := 0

	// 图像大小(MB 单位,见文件头说明)
	picWidth = image.Width
	picSize = picWidth * image.Height
	row = mbNum / picWidth
	col = mbNum % picWidth

	// C: lum = image->data + row*picWidth*256 + col*16(偏移在 u32 域运算)
	lum = int(row*picWidth*256 + col*16)
	// C: cb = image->data + picSize*256 + row*picWidth*64 + col*8
	cb = int(picSize*256 + row*picWidth*64 + col*8)
	// C: cr = cb + picSize*64
	cr = cb + int(picSize*64)

	picWidth *= 16 // 亮度行宽(字节)

	for block = 0; block < 16; block++ {
		x = H264bsdBlockX[block]
		y = H264bsdBlockY[block]

		pRes = residual[block][:]
		pResIdx = 0

		tmp = int(y*16 + x)                  // C: tmp = data + y*16 + x
		imageBlock = lum + int(y*picWidth+x) // C: imageBlock = lum + y*picWidth + x

		if IsResidualEmpty(pRes) {
			// 残差为零:4x4 预测块逐行 4 字节复制到输出
			// (C: i32 别名读序 0/16/32/48,写序 0/picWidth/2*picWidth/3*picWidth)
			for k := 0; k < 4; k++ {
				copy(image.Data[imageBlock+k*int(picWidth):imageBlock+k*int(picWidth)+4],
					data[tmp+k*16:tmp+k*16+4])
			}
		} else {
			// image = prediction + residual,每次处理块的一行 4 个像素
			for i = 4; i != 0; i-- {
				tmp1 = i32(data[tmp]) // C: tmp1 = tmp[0]
				tmp2 = pRes[pResIdx]  // C: tmp2 = *pRes++
				pResIdx++
				tmp3 = i32(data[tmp+1]) // C: tmp3 = tmp[1]
				// C: tmp1 = clp[tmp1 + tmp2],clp = h264bsdClip + 512
				tmp1 = i32(H264bsdClip[512+int(tmp1+tmp2)])
				tmp4 = pRes[pResIdx]
				pResIdx++
				image.Data[imageBlock] = u8(tmp1) // C: imageBlock[0] = (u8)tmp1
				tmp3 = i32(H264bsdClip[512+int(tmp3+tmp4)])
				tmp1 = i32(data[tmp+2])
				tmp2 = pRes[pResIdx]
				pResIdx++
				image.Data[imageBlock+1] = u8(tmp3)
				tmp1 = i32(H264bsdClip[512+int(tmp1+tmp2)])
				tmp3 = i32(data[tmp+3])
				tmp4 = pRes[pResIdx]
				pResIdx++
				image.Data[imageBlock+2] = u8(tmp1)
				tmp3 = i32(H264bsdClip[512+int(tmp3+tmp4)])
				tmp += 16 // C: tmp += 16(预测块行距)
				image.Data[imageBlock+3] = u8(tmp3)
				imageBlock += int(picWidth) // C: imageBlock += picWidth
			}
		}
	}

	picWidth /= 2 // 色度行宽(字节)

	for block = 16; block <= 23; block++ {
		x = H264bsdBlockX[block&0x3]
		y = H264bsdBlockY[block&0x3]

		pRes = residual[block][:]
		pResIdx = 0

		tmp = 256 // C: tmp = data + 256(色度预测起点)
		imageBlock = cb

		if block >= 20 {
			imageBlock = cr
			tmp += 64 // C: tmp += 64(Cr 预测起点)
		}

		tmp += int(y*8 + x)               // C: tmp += y*8 + x
		imageBlock += int(y*picWidth + x) // C: imageBlock += y*picWidth + x

		if IsResidualEmpty(pRes) {
			// 残差为零:逐行 4 字节复制(源行距 8 字节,同 C 的 i32 别名访问)
			for k := 0; k < 4; k++ {
				copy(image.Data[imageBlock+k*int(picWidth):imageBlock+k*int(picWidth)+4],
					data[tmp+k*8:tmp+k*8+4])
			}
		} else {
			for i = 4; i != 0; i-- {
				tmp1 = i32(data[tmp])
				tmp2 = pRes[pResIdx]
				pResIdx++
				tmp3 = i32(data[tmp+1])
				tmp1 = i32(H264bsdClip[512+int(tmp1+tmp2)])
				tmp4 = pRes[pResIdx]
				pResIdx++
				image.Data[imageBlock] = u8(tmp1)
				tmp3 = i32(H264bsdClip[512+int(tmp3+tmp4)])
				tmp1 = i32(data[tmp+2])
				tmp2 = pRes[pResIdx]
				pResIdx++
				image.Data[imageBlock+1] = u8(tmp3)
				tmp1 = i32(H264bsdClip[512+int(tmp1+tmp2)])
				tmp3 = i32(data[tmp+3])
				tmp4 = pRes[pResIdx]
				pResIdx++
				image.Data[imageBlock+2] = u8(tmp1)
				tmp3 = i32(H264bsdClip[512+int(tmp3+tmp4)])
				tmp += 8 // C: tmp += 8(色度预测块行距)
				image.Data[imageBlock+3] = u8(tmp3)
				imageBlock += int(picWidth) // C: imageBlock += picWidth
			}
		}
	}
}
