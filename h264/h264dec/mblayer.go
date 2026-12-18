// Package h264dec 宏块层语法解析与宏块解码模块(mblayer.go)。
//
// Ported from h264bsd (Android Open Source Project, Apache 2.0) via oneam/h264bsd
// 本文件对应 C 文件:h264bsd/src/h264bsd_macroblock_layer.c
//
// 编译配置:取默认构建路径,未启用 H264DEC_OMXDL 与 H264DEC_NEON 条件分支:
//   - 未翻译的 OMXDL 专用代码:chromaIndex/lumaIndex 常量表、DecodeResidual 的
//     OMXDL 版本、DetermineNc 的 u8* pTotalCoeff 版本、ProcessChromaResidual、
//     ProcessIntra16x16Residual、ProcessIntra4x4Residual,以及
//     h264bsdDecodeMacroblock 中的 OMXDL 残差处理路径;
//   - 未翻译的 NEON 专用代码:h264bsdClearMbLayer 调用(mbLayer 清零改由
//     零值整体赋值完成)。
package h264dec

// dcCoeffIndex luma DC 系数数组到各 luma 4x4 块的映射表。
// C: h264bsd_macroblock_layer.c 79-80 行 static const u32 dcCoeffIndex[16]
var dcCoeffIndex = [16]u32{0, 1, 4, 5, 2, 3, 6, 7, 8, 9, 12, 13, 10, 11, 14, 15}

// H264bsdDecodeMacroblockLayer 从位流解析当前宏块的语法元素并填入 pMbLayer。
// 参数 sliceType 为当前 slice 类型,numRefIdxActive 为最大参考索引;
// 返回 HANTRO_OK 成功,HANTRO_NOK 表示流结束或流错误。
// C: h264bsd_macroblock_layer.c 134 行 h264bsdDecodeMacroblockLayer
func H264bsdDecodeMacroblockLayer(pStrmData *StrmDataT,
	pMbLayer *MacroblockLayerT, pMb *MbStorageT, sliceType u32,
	numRefIdxActive u32) u32 {

	var tmp, i, value u32
	var itmp i32
	var partMode MbPartPredModeE

	// C: memset(pMbLayer, 0, sizeof(macroblockLayer_t))
	*pMbLayer = MacroblockLayerT{}

	tmp = H264bsdDecodeExpGolombUnsigned(pStrmData, &value)

	if IsISlice(sliceType) {
		// I slice:mb_type 语法元素值加 6 映射到 mbType_e
		if (value+6) > 31 || tmp != HANTRO_OK {
			return HANTRO_NOK
		}
		pMbLayer.MbType = MbTypeE(value + 6)
	} else {
		// P slice:mb_type 语法元素值加 1
		if (value+1) > 31 || tmp != HANTRO_OK {
			return HANTRO_NOK
		}
		pMbLayer.MbType = MbTypeE(value + 1)
	}

	if pMbLayer.MbType == I_PCM {
		// 字节对齐前逐位读取 pcm_alignment_zero_bit,必须为 0
		for H264bsdIsByteAligned(pStrmData) == 0 {
			tmp = H264bsdGetBits(pStrmData, 1)
			if tmp != 0 {
				return HANTRO_NOK
			}
		}

		// C: level 指针从 residual.level[0] 起平铺推进 384 个 i32(跨行连续),
		// Go 用行/列游标表达同一顺序写入
		levelRow, levelCol := 0, 0
		for i = 0; i < 384; i++ {
			value = H264bsdGetBits(pStrmData, 8)
			if value == END_OF_STREAM {
				return HANTRO_NOK
			}
			pMbLayer.Residual.Level[levelRow][levelCol] = i32(value)
			levelCol++
			if levelCol == 16 {
				levelCol = 0
				levelRow++
			}
		}
	} else {
		partMode = H264bsdMbPartPredMode(pMbLayer.MbType)
		if partMode == PRED_MODE_INTER &&
			H264bsdNumMbPart(pMbLayer.MbType) == 4 {
			tmp = decodeSubMbPred(pStrmData, &pMbLayer.SubMbPred,
				pMbLayer.MbType, numRefIdxActive)
		} else {
			tmp = decodeMbPred(pStrmData, &pMbLayer.MbPred,
				pMbLayer.MbType, numRefIdxActive)
		}
		if tmp != HANTRO_OK {
			return tmp
		}

		if partMode != PRED_MODE_INTRA16x16 {
			// C: (u32)(partMode == PRED_MODE_INTRA4x4) 作 mapped Exp-Golomb 判据
			isIntra4x4 := u32(0)
			if partMode == PRED_MODE_INTRA4x4 {
				isIntra4x4 = 1
			}
			tmp = H264bsdDecodeExpGolombMapped(pStrmData, &value, isIntra4x4)
			if tmp != HANTRO_OK {
				return tmp
			}
			pMbLayer.CodedBlockPattern = value
		} else {
			pMbLayer.CodedBlockPattern = cbpIntra16x16(pMbLayer.MbType)
		}

		if pMbLayer.CodedBlockPattern != 0 ||
			partMode == PRED_MODE_INTRA16x16 {
			tmp = H264bsdDecodeExpGolombSigned(pStrmData, &itmp)
			if tmp != HANTRO_OK || itmp < -26 || itmp > 25 {
				return HANTRO_NOK
			}
			pMbLayer.MbQpDelta = itmp

			tmp = decodeResidual(pStrmData, &pMbLayer.Residual, pMb,
				pMbLayer.MbType, pMbLayer.CodedBlockPattern)

			// C: (pStrmCurrPos - pStrmBuffStart) * 8 + bitPosInWord;
			// 切片游标约定下 PStrmCurrPos 与 PStrmBuffStart 末端对齐,
			// 二者长度差即已消费的字节偏移
			pStrmData.StrmBuffReadBits =
				u32(len(pStrmData.PStrmBuffStart)-len(pStrmData.PStrmCurrPos))*8 +
					pStrmData.BitPosInWord

			if tmp != HANTRO_OK {
				return tmp
			}
		}
	}

	return HANTRO_OK
}

// H264bsdMbPartPredMode 返回宏块类型对应的预测模式。
// C: h264bsd_macroblock_layer.c 254 行 h264bsdMbPartPredMode
func H264bsdMbPartPredMode(mbType MbTypeE) MbPartPredModeE {
	// 删除的检查:ASSERT(mbType <= 31)
	if mbType <= P_8x8ref0 {
		return PRED_MODE_INTER
	} else if mbType == I_4x4 {
		return PRED_MODE_INTRA4x4
	}
	return PRED_MODE_INTRA16x16
}

// H264bsdNumMbPart 返回帧间宏块类型的分区数量。
// C: h264bsd_macroblock_layer.c 282 行 h264bsdNumMbPart
func H264bsdNumMbPart(mbType MbTypeE) u32 {
	// 删除的检查:ASSERT(h264bsdMbPartPredMode(mbType) == PRED_MODE_INTER)
	switch mbType {
	case P_L0_16x16, P_Skip:
		return 1
	case P_L0_L0_16x8, P_L0_L0_8x16:
		return 2
	default: // P_8x8 或 P_8x8ref0
		return 4
	}
}

// H264bsdNumSubMbPart 返回 8x8 分区子类型的子划分数。
// C: h264bsd_macroblock_layer.c 318 行 h264bsdNumSubMbPart
func H264bsdNumSubMbPart(subMbType SubMbTypeE) u32 {
	// 删除的检查:ASSERT(subMbType <= P_L0_4x4)
	switch subMbType {
	case P_L0_8x8:
		return 1
	case P_L0_8x4, P_L0_4x8:
		return 2
	default: // P_L0_4x4
		return 4
	}
}

// decodeMbPred 解析宏块级预测语法元素并写入 pMbPred。
// 返回 HANTRO_OK 成功,否则为流错误。
// C: h264bsd_macroblock_layer.c 354 行 DecodeMbPred(static)
func decodeMbPred(pStrmData *StrmDataT, pMbPred *MbPredT, mbType MbTypeE,
	numRefIdxActive u32) u32 {

	var tmp, i, j, value u32
	var itmp i32

	// 删除的检查:ASSERT(pStrmData); ASSERT(pMbPred)

	switch H264bsdMbPartPredMode(mbType) {
	case PRED_MODE_INTER:
		if numRefIdxActive > 1 {
			// C: for (i = h264bsdNumMbPart(mbType), j = 0; i--; j++)
			for i, j = H264bsdNumMbPart(mbType), 0; i != 0; i, j = i-1, j+1 {
				// C: (u32)(numRefIdxActive > 2)
				greaterThanOne := u32(0)
				if numRefIdxActive > 2 {
					greaterThanOne = 1
				}
				tmp = H264bsdDecodeExpGolombTruncated(pStrmData, &value,
					greaterThanOne)
				if tmp != HANTRO_OK || value >= numRefIdxActive {
					return HANTRO_NOK
				}
				pMbPred.RefIdxL0[j] = value
			}
		}

		for i, j = H264bsdNumMbPart(mbType), 0; i != 0; i, j = i-1, j+1 {
			tmp = H264bsdDecodeExpGolombSigned(pStrmData, &itmp)
			if tmp != HANTRO_OK {
				return tmp
			}
			pMbPred.MvdL0[j].Hor = i16(itmp)

			tmp = H264bsdDecodeExpGolombSigned(pStrmData, &itmp)
			if tmp != HANTRO_OK {
				return tmp
			}
			pMbPred.MvdL0[j].Ver = i16(itmp)
		}

	case PRED_MODE_INTRA4x4:
		// itmp 在此分支用作外层字节组计数(共 2 组,每组 8 个 4x4 块),
		// i 跨外层迭代持续累加至 16
		for itmp, i = 0, 0; itmp < 2; itmp++ {
			value = H264bsdShowBits32(pStrmData)
			tmp = 0
			for j = 8; j != 0; j, i = j-1, i+1 {
				if value&0x80000000 != 0 {
					pMbPred.PrevIntra4x4PredModeFlag[i] = HANTRO_TRUE
				} else {
					pMbPred.PrevIntra4x4PredModeFlag[i] = HANTRO_FALSE
				}
				value <<= 1
				if pMbPred.PrevIntra4x4PredModeFlag[i] == HANTRO_FALSE {
					pMbPred.RemIntra4x4PredMode[i] = value >> 29
					value <<= 3
					tmp++
				}
			}
			if H264bsdFlushBits(pStrmData, 8+3*tmp) == END_OF_STREAM {
				return HANTRO_NOK
			}
		}
		fallthrough // C: INTRA4x4 分支继续解析色度预测模式

	case PRED_MODE_INTRA16x16:
		tmp = H264bsdDecodeExpGolombUnsigned(pStrmData, &value)
		if tmp != HANTRO_OK || value > 3 {
			return HANTRO_NOK
		}
		pMbPred.IntraChromaPredMode = value
	}

	return HANTRO_OK
}

// decodeSubMbPred 解析 P_8x8 宏块的子分区预测语法元素并写入 pSubMbPred。
// C: h264bsd_macroblock_layer.c 442 行 DecodeSubMbPred(static)
func decodeSubMbPred(pStrmData *StrmDataT, pSubMbPred *SubMbPredT,
	mbType MbTypeE, numRefIdxActive u32) u32 {

	var tmp, i, j, value u32
	var itmp i32

	// 删除的检查:ASSERT(pStrmData); ASSERT(pSubMbPred);
	// ASSERT(h264bsdMbPartPredMode(mbType) == PRED_MODE_INTER)

	for i = 0; i < 4; i++ {
		tmp = H264bsdDecodeExpGolombUnsigned(pStrmData, &value)
		if tmp != HANTRO_OK || value > 3 {
			return HANTRO_NOK
		}
		pSubMbPred.SubMbType[i] = SubMbTypeE(value)
	}

	if numRefIdxActive > 1 && mbType != P_8x8ref0 {
		for i = 0; i < 4; i++ {
			// C: (u32)(numRefIdxActive > 2)
			greaterThanOne := u32(0)
			if numRefIdxActive > 2 {
				greaterThanOne = 1
			}
			tmp = H264bsdDecodeExpGolombTruncated(pStrmData, &value,
				greaterThanOne)
			if tmp != HANTRO_OK || value >= numRefIdxActive {
				return HANTRO_NOK
			}
			pSubMbPred.RefIdxL0[i] = value
		}
	}

	for i = 0; i < 4; i++ {
		j = 0
		// C: for (value = h264bsdNumSubMbPart(...); value--; j++)
		for value = H264bsdNumSubMbPart(pSubMbPred.SubMbType[i]); value != 0; value-- {
			tmp = H264bsdDecodeExpGolombSigned(pStrmData, &itmp)
			if tmp != HANTRO_OK {
				return tmp
			}
			pSubMbPred.MvdL0[i][j].Hor = i16(itmp)

			tmp = H264bsdDecodeExpGolombSigned(pStrmData, &itmp)
			if tmp != HANTRO_OK {
				return tmp
			}
			pSubMbPred.MvdL0[i][j].Ver = i16(itmp)
			j++
		}
	}

	return HANTRO_OK
}

// decodeResidual 从位流解析残差系数并写入 pResidual(非 OMXDL 默认路径)。
// 返回值低 4 位含错误码时直接向上传递。
// C: h264bsd_macroblock_layer.c 700 行 DecodeResidual(static,#else 分支)
func decodeResidual(pStrmData *StrmDataT, pResidual *ResidualT,
	pMb *MbStorageT, mbType MbTypeE, codedBlockPattern u32) u32 {

	var i, j, tmp u32
	var nc i32
	var blockCoded, blockIndex, is16x16 u32

	// 删除的检查:ASSERT(pStrmData); ASSERT(pResidual)

	// C: 行指针 i32 (*level)[16] → 行切片
	level := pResidual.Level[:]

	// 亮度 DC 块索引为 24
	if H264bsdMbPartPredMode(mbType) == PRED_MODE_INTRA16x16 {
		nc = i32(determineNc(pMb, 0, pResidual.TotalCoeff[:]))
		tmp = H264bsdDecodeResidualBlockCavlc(pStrmData, level[24][:], nc, 16)
		if (tmp & 0xF) != HANTRO_OK {
			return tmp
		}
		pResidual.TotalCoeff[24] = i16((tmp >> 4) & 0xFF)
		is16x16 = HANTRO_TRUE
	} else {
		is16x16 = HANTRO_FALSE
	}

	for i, blockIndex = 4, 0; i != 0; i-- {
		// 亮度 CBP 位于 codedBlockPattern 的位 0-3
		blockCoded = codedBlockPattern & 0x1
		codedBlockPattern >>= 1
		if blockCoded != 0 {
			for j = 4; j != 0; j, blockIndex = j-1, blockIndex+1 {
				nc = i32(determineNc(pMb, blockIndex, pResidual.TotalCoeff[:]))
				if is16x16 != 0 {
					// C: level[blockIndex] + 1 → 跳过 DC 位置后共 15 个系数
					tmp = H264bsdDecodeResidualBlockCavlc(pStrmData,
						level[blockIndex][1:], nc, 15)
					pResidual.CoeffMap[blockIndex] = tmp >> 15
				} else {
					tmp = H264bsdDecodeResidualBlockCavlc(pStrmData,
						level[blockIndex][:], nc, 16)
					pResidual.CoeffMap[blockIndex] = tmp >> 16
				}
				if (tmp & 0xF) != HANTRO_OK {
					return tmp
				}
				pResidual.TotalCoeff[blockIndex] = i16((tmp >> 4) & 0xFF)
			}
		} else {
			blockIndex += 4
		}
	}

	// 色度 DC 块索引为 25 与 26
	blockCoded = codedBlockPattern & 0x3
	if blockCoded != 0 {
		tmp = H264bsdDecodeResidualBlockCavlc(pStrmData, level[25][:], -1, 4)
		if (tmp & 0xF) != HANTRO_OK {
			return tmp
		}
		pResidual.TotalCoeff[25] = i16((tmp >> 4) & 0xFF)
		tmp = H264bsdDecodeResidualBlockCavlc(pStrmData, level[25][4:], -1, 4)
		if (tmp & 0xF) != HANTRO_OK {
			return tmp
		}
		pResidual.TotalCoeff[26] = i16((tmp >> 4) & 0xFF)
	}

	// 色度 AC
	blockCoded = codedBlockPattern & 0x2
	if blockCoded != 0 {
		for i = 8; i != 0; i, blockIndex = i-1, blockIndex+1 {
			nc = i32(determineNc(pMb, blockIndex, pResidual.TotalCoeff[:]))
			tmp = H264bsdDecodeResidualBlockCavlc(pStrmData,
				level[blockIndex][1:], nc, 15)
			if (tmp & 0xF) != HANTRO_OK {
				return tmp
			}
			pResidual.TotalCoeff[blockIndex] = i16((tmp >> 4) & 0xFF)
			pResidual.CoeffMap[blockIndex] = tmp >> 15
		}
	}

	return HANTRO_OK
}

// determineNc 计算指定 4x4 块的 nC(CAVLC 上下文参数,取相邻块非零系数数的均值)。
// pTotalCoeff 为当前宏块残差解码得到的 totalCoeff 数组:邻居块属于当前宏块时
// mbStorage 中的 totalCoeff 尚未更新,须用它代替。
// C: h264bsd_macroblock_layer.c 810 行 DetermineNc(static,非 OMXDL 版本)
func determineNc(pMb *MbStorageT, blockIndex u32, pTotalCoeff []i16) u32 {
	var tmp u32
	var n i32
	var neighbourA, neighbourB *NeighbourT
	var neighbourAindex, neighbourBindex u8

	// 删除的检查:ASSERT(blockIndex < 24)

	neighbourA = H264bsdNeighbour4x4BlockA(blockIndex)
	neighbourB = H264bsdNeighbour4x4BlockB(blockIndex)
	neighbourAindex = neighbourA.Index
	neighbourBindex = neighbourB.Index
	if neighbourA.Mb == MB_CURR && neighbourB.Mb == MB_CURR {
		// C: i16 提升 int 后相加右移
		n = (i32(pTotalCoeff[neighbourAindex]) +
			i32(pTotalCoeff[neighbourBindex]) + 1) >> 1
	} else if neighbourA.Mb == MB_CURR {
		n = i32(pTotalCoeff[neighbourAindex])
		if H264bsdIsNeighbourAvailable(pMb, pMb.MbB) != 0 {
			n = (n + i32(pMb.MbB.TotalCoeff[neighbourBindex]) + 1) >> 1
		}
	} else if neighbourB.Mb == MB_CURR {
		n = i32(pTotalCoeff[neighbourBindex])
		if H264bsdIsNeighbourAvailable(pMb, pMb.MbA) != 0 {
			n = (n + i32(pMb.MbA.TotalCoeff[neighbourAindex]) + 1) >> 1
		}
	} else {
		n = 0
		tmp = 0
		if H264bsdIsNeighbourAvailable(pMb, pMb.MbA) != 0 {
			n = i32(pMb.MbA.TotalCoeff[neighbourAindex])
			tmp = 1
		}
		if H264bsdIsNeighbourAvailable(pMb, pMb.MbB) != 0 {
			if tmp != 0 {
				n = (n + i32(pMb.MbB.TotalCoeff[neighbourBindex]) + 1) >> 1
			} else {
				n = i32(pMb.MbB.TotalCoeff[neighbourBindex])
			}
		}
	}
	return u32(n)
}

// cbpIntra16x16 返回 I_16x16 宏块类型对应的编码块模式(CBP)。
// C: h264bsd_macroblock_layer.c 881 行 CbpIntra16x16(static)
func cbpIntra16x16(mbType MbTypeE) u32 {
	var cbp, tmp u32

	// 删除的检查:ASSERT(mbType >= I_16x16_0_0_0 && mbType <= I_16x16_3_2_1)

	if mbType >= I_16x16_0_0_1 {
		cbp = 15
	} else {
		cbp = 0
	}

	// C: tmp = (mbType - I_16x16_0_0_0) >> 2(I_16x16_0_0_0 时为 0);
	// mbType 处于断言保证的合法区间内,无符号右移与 C 有符号右移结果一致
	tmp = (mbType - I_16x16_0_0_0) >> 2
	if tmp > 2 {
		tmp -= 3
	}

	cbp += tmp << 4

	return cbp
}

// H264bsdPredModeIntra16x16 返回 I_16x16 宏块的亮度帧内预测模式(0-3)。
// C: h264bsd_macroblock_layer.c 919 行 h264bsdPredModeIntra16x16
func H264bsdPredModeIntra16x16(mbType MbTypeE) u32 {
	var tmp u32

	// 删除的检查:ASSERT(mbType >= I_16x16_0_0_0 && mbType <= I_16x16_3_2_1)

	// C: tmp = mbType - I_16x16_0_0_0(I_16x16_0_0_0 时为 0)
	tmp = mbType - I_16x16_0_0_0

	return tmp & 0x3
}

// H264bsdDecodeMacroblock 解码单个宏块:更新宏块状态、对残差做反量化与反变换,
// 并完成帧内/帧间预测,结果写入 currImage。
// qpY 为 slice 级 QP 的出入参,data 为 384 字节的宏块像素工作缓冲区。
// C: h264bsd_macroblock_layer.c 965 行 h264bsdDecodeMacroblock(非 OMXDL 路径)
func H264bsdDecodeMacroblock(pMb *MbStorageT, pMbLayer *MacroblockLayerT,
	currImage *ImageT, dpb *DpbStorageT, qpY *i32, mbNum u32,
	constrainedIntraPredFlag u32, data []u8) u32 {

	var i, tmp u32
	var mbType MbTypeE

	// 删除的检查:ASSERT(pMb); ASSERT(pMbLayer); ASSERT(currImage);
	// ASSERT(qpY && *qpY < 52); ASSERT(mbNum < currImage->width*currImage->height)

	mbType = pMbLayer.MbType
	pMb.MbType = mbType

	pMb.Decoded++

	H264bsdSetCurrImageMbPointers(currImage, mbNum)

	if mbType == I_PCM {
		// C 指针游标的 Go 下标对应:pData→dataIdx,tot→totIdx,
		// lev 自 residual.level[0] 平铺推进→levRow/levCol
		dataIdx := 0
		totIdx := 0
		levRow, levCol := 0, 0

		pMb.QpY = 0

		// decoded > 1 说明该宏块此前已成功解码并写入输出,不再重复写图像
		if pMb.Decoded > 1 {
			for i = 24; i != 0; i-- {
				pMb.TotalCoeff[totIdx] = 16
				totIdx++
			}
			return HANTRO_OK
		}

		for i = 24; i != 0; i-- {
			pMb.TotalCoeff[totIdx] = 16
			totIdx++
			for tmp = 16; tmp != 0; tmp-- {
				// C: (u8)(*lev++),I_PCM 样本为原始 8 位值
				data[dataIdx] = u8(pMbLayer.Residual.Level[levRow][levCol])
				dataIdx++
				levCol++
				if levCol == 16 {
					levCol = 0
					levRow++
				}
			}
		}
		H264bsdWriteMacroblock(currImage, data)

		return HANTRO_OK
	}

	if mbType != P_Skip {
		// C: memcpy(pMb->totalCoeff, pMbLayer->residual.totalCoeff,
		//          27*sizeof(i16)),数组整体赋值等价拷贝
		pMb.TotalCoeff = pMbLayer.Residual.TotalCoeff

		// 更新 slice 级 qpY
		if pMbLayer.MbQpDelta != 0 {
			*qpY = *qpY + pMbLayer.MbQpDelta
			if *qpY < 0 {
				*qpY += 52
			} else if *qpY >= 52 {
				*qpY -= 52
			}
		}
		pMb.QpY = u32(*qpY)

		tmp = processResidual(pMb, pMbLayer.Residual.Level[:],
			pMbLayer.Residual.CoeffMap[:])
		if tmp != HANTRO_OK {
			return tmp
		}
	} else {
		// C: memset(pMb->totalCoeff, 0, 27*sizeof(i16))
		pMb.TotalCoeff = [27]i16{}
		pMb.QpY = u32(*qpY)
	}

	if H264bsdMbPartPredMode(mbType) != PRED_MODE_INTER {
		tmp = H264bsdIntraPrediction(pMb, pMbLayer, currImage, mbNum,
			constrainedIntraPredFlag, data)
		if tmp != HANTRO_OK {
			return tmp
		}
	} else {
		tmp = H264bsdInterPrediction(pMb, pMbLayer, dpb, mbNum,
			currImage, data)
		if tmp != HANTRO_OK {
			return tmp
		}
	}

	return HANTRO_OK
}

// processResidual 对当前宏块残差做反量化与反变换(非 OMXDL 默认路径)。
// residualLevel 为残差电平数组(行 0-23 为 luma/chroma AC 块,行 24 为 luma DC,
// 行 25 为 chroma DC),coeffMap 为各块系数位置位图。
// C: h264bsd_macroblock_layer.c 1340 行 ProcessResidual(static,#else 分支)
func processResidual(pMb *MbStorageT, residualLevel [][16]i32,
	coeffMap []u32) u32 {

	var i, chromaQp u32

	// 删除的检查:ASSERT(pMb); ASSERT(residualLevel)

	// C 指针游标的 Go 下标对应:blockData→blockDataIdx(行游标),
	// totalCoeff→totalCoeffIdx,coeffMap→coeffMapIdx
	blockDataIdx := 0
	totalCoeffIdx := 0
	coeffMapIdx := 0
	// C: blockDc = residualLevel + 24,固定指向 luma DC 块
	blockDc := residualLevel[24][:]

	if H264bsdMbPartPredMode(pMb.MbType) == PRED_MODE_INTRA16x16 {
		// totalCoeff 游标初值为块 0,totalCoeff[24] 即 luma DC 块的非零系数数
		if pMb.TotalCoeff[24] != 0 {
			H264bsdProcessLumaDc(blockDc, pMb.QpY)
		}
		dcCoeffIdx := 0 // C: dcCoeffIdx 指向 dcCoeffIndex 表的游标
		for i = 16; i != 0; i-- {
			// 设置 luma 块的 DC 系数:C: (*blockData)[0] = (*blockDc)[*dcCoeffIdx++]
			residualLevel[blockDataIdx][0] = blockDc[dcCoeffIndex[dcCoeffIdx]]
			dcCoeffIdx++
			if residualLevel[blockDataIdx][0] != 0 || pMb.TotalCoeff[totalCoeffIdx] != 0 {
				if H264bsdProcessBlock(residualLevel[blockDataIdx][:], pMb.QpY, 1,
					coeffMap[coeffMapIdx]) != HANTRO_OK {
					return HANTRO_NOK
				}
			} else {
				MarkResidualEmpty(residualLevel[blockDataIdx][:])
			}
			blockDataIdx++
			totalCoeffIdx++
			coeffMapIdx++
		}
	} else {
		for i = 16; i != 0; i-- {
			if pMb.TotalCoeff[totalCoeffIdx] != 0 {
				if H264bsdProcessBlock(residualLevel[blockDataIdx][:], pMb.QpY, 0,
					coeffMap[coeffMapIdx]) != HANTRO_OK {
					return HANTRO_NOK
				}
			} else {
				MarkResidualEmpty(residualLevel[blockDataIdx][:])
			}
			blockDataIdx++
			totalCoeffIdx++
			coeffMapIdx++
		}
	}

	// 色度 DC 处理,第一个 chroma DC 块索引为 25
	chromaQp = H264bsdQpC[CLIP3(0, 51, i32(pMb.QpY)+pMb.ChromaQpIndexOffset)]
	if pMb.TotalCoeff[25] != 0 || pMb.TotalCoeff[26] != 0 {
		H264bsdProcessChromaDc(residualLevel[25][:], chromaQp)
	}
	chromaDc := residualLevel[25][:]
	chromaDcIdx := 0
	for i = 8; i != 0; i-- {
		// 设置 chroma 块的 DC 系数:C: (*blockData)[0] = *chromaDc++
		residualLevel[blockDataIdx][0] = chromaDc[chromaDcIdx]
		chromaDcIdx++
		if residualLevel[blockDataIdx][0] != 0 || pMb.TotalCoeff[totalCoeffIdx] != 0 {
			if H264bsdProcessBlock(residualLevel[blockDataIdx][:], chromaQp, 1,
				coeffMap[coeffMapIdx]) != HANTRO_OK {
				return HANTRO_NOK
			}
		} else {
			MarkResidualEmpty(residualLevel[blockDataIdx][:])
		}
		blockDataIdx++
		totalCoeffIdx++
		coeffMapIdx++
	}

	return HANTRO_OK
}

// H264bsdSubMbPartMode 返回宏块子分区模式(与子分区类型数值一致)。
// C: h264bsd_macroblock_layer.c 1433 行 h264bsdSubMbPartMode
func H264bsdSubMbPartMode(subMbType SubMbTypeE) SubMbPartModeE {
	// 删除的检查:ASSERT(subMbType < 4)
	return SubMbPartModeE(subMbType)
}
