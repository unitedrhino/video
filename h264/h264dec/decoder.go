// Ported from h264bsd (Android Open Source Project, Apache 2.0) via oneam/h264bsd.
// 本文件对应 C:h264bsd_decoder.c(h264bsdInit / h264bsdDecodeInternal 顶层状态机)。
//
// 与 C 的差异(有意为之):
//   - conceal.c(错误隐藏)未移植:访问单元边界处若上一帧不完整,直接按
//     PIC_READY 输出当前(残缺)图像并要求重喂当前 NAL,不做像素隐藏。
//   - 输入按"调用方推进"模型:byteStrm 为本次可处理的字节,返回 consumed
//     表示实际消费;PIC_READY 且 consumed==0 表示当前 NAL 需原样重喂。
package h264dec

import ()

import ()

// H264bsdInit C: h264bsd_decoder.c 84 行 h264bsdInit(内部调用 storage.c 的 InitStorage)
func H264bsdInit(pStorage *StorageT, noOutputReordering u32) u32 {
	H264bsdInitStorage(pStorage)
	pStorage.MbLayer = new(MacroblockLayerT)
	if noOutputReordering != 0 {
		pStorage.NoReordering = HANTRO_TRUE
	}
	return HANTRO_OK
}

// H264bsdDecodeInternal C: h264bsd_decoder.c 152 行 h264bsdDecode(内层)。
// 处理一个 NAL 单元;返回 (status, consumed)。
func H264bsdDecodeInternal(pStorage *StorageT, byteStrm []u8, picId u32) (u32, u32) {
	var tmp, ppsId, spsId u32
	readBytes := u32(0)
	var picOrderCnt i32
	var nalUnit NalUnitT
	var seqParamSet SeqParamSetT
	var picParamSet PicParamSetT
	var strm StrmDataT
	var accessUnitBoundaryFlag u32 = HANTRO_FALSE
	picReady := HANTRO_FALSE

	// C: prevBufNotFinished && 同指针 → 跳过 NAL 提取,恢复 strm 从上次
	// 未完成的位置继续(HDRS_RDY 后调用方重喂同一 NAL 的重入)。
	isReentry := pStorage.PrevBufNotFinished != 0
	if isReentry {
		strm = pStorage.Strm[0]
		strm.PStrmCurrPos = strm.PStrmBuffStart
		strm.StrmBuffReadBits = 0
		strm.BitPosInWord = 0
		readBytes = pStorage.PrevBytesConsumed
		pStorage.PrevBufNotFinished = HANTRO_FALSE
	} else {
		readBytes = u32(0)
		tmp = H264bsdExtractNalUnit(byteStrm, u32(len(byteStrm)), &strm, &readBytes)
		if tmp != HANTRO_OK {
			return H264BSD_ERROR, 0
		}
		pStorage.Strm[0] = strm
		pStorage.PrevBytesConsumed = readBytes
	}
	tmp = H264bsdDecodeNalUnit(&strm, &nalUnit)
	if tmp != HANTRO_OK {
		return H264BSD_ERROR, readBytes
	}
	// Discard unspecified, reserved, SPS extension and auxiliary picture slices
	if nalUnit.NalUnitType == 0 || nalUnit.NalUnitType >= 13 {
		return H264BSD_RDY, readBytes
	}
	if isReentry {
		// C: prevBufNotFinished 重入时跳过 AU 边界检查与边界分支,直接进入
		// NAL 类型分发。picStarted 已在首轮设置,validSliceInAccessUnit 仍为
		// FALSE → IsStartOfPicture 返回 TRUE → ActivateParamSets part2 执行。
	} else {
		tmp = H264bsdCheckAccessUnitBoundary(&strm, &nalUnit, pStorage, &accessUnitBoundaryFlag)
		if tmp != HANTRO_OK {
			if tmp == H264BSD_PARAM_SET_ERROR {
				return H264BSD_PARAM_SET_ERROR, readBytes
			}
			return H264BSD_ERROR, readBytes
		}
		if accessUnitBoundaryFlag != 0 {
			// conceal if picture started and param sets activated
			// (conceal.c 未移植:跳过错误隐藏,直接判定上帧完成;当前 NAL 重喂)
			if pStorage.PicStarted != 0 && pStorage.ActiveSps != nil {
				if pStorage.PendingActivation != 0 {
					return H264BSD_ERROR, 0
				}
				picReady = HANTRO_TRUE
				pStorage.PrevBufNotFinished = HANTRO_TRUE
			} else {
				pStorage.ValidSliceInAccessUnit = HANTRO_FALSE
			}
			pStorage.SkipRedundantSlices = HANTRO_FALSE
		}
	}
	if picReady == HANTRO_FALSE {
		switch nalUnit.NalUnitType {
		case NAL_SEQ_PARAM_SET:
			tmp = H264bsdDecodeSeqParamSet(&strm, &seqParamSet)
			if tmp != HANTRO_OK {
				seqParamSet.OffsetForRefFrame = nil
				seqParamSet.VuiParameters = nil
				return H264BSD_ERROR, readBytes
			}
			tmp = H264bsdStoreSeqParamSet(pStorage, &seqParamSet)
		case NAL_PIC_PARAM_SET:
			tmp = H264bsdDecodePicParamSet(&strm, &picParamSet)
			if tmp != HANTRO_OK {
				picParamSet.RunLength = nil
				picParamSet.TopLeft = nil
				picParamSet.BottomRight = nil
				picParamSet.SliceGroupId = nil
				return H264BSD_ERROR, readBytes
			}
			tmp = H264bsdStorePicParamSet(pStorage, &picParamSet)
		case NAL_CODED_SLICE_IDR:
			// fall through
			fallthrough
		case NAL_CODED_SLICE:
			// picture successfully finished and still decoding same old AU
			if pStorage.SkipRedundantSlices != 0 {
				return H264BSD_RDY, readBytes
			}
			pStorage.PicStarted = HANTRO_TRUE
			if H264bsdIsStartOfPicture(pStorage) != 0 {
				pStorage.NumConcealedMbs = 0
				pStorage.CurrentPicId = picId
				tmp = H264bsdCheckPpsId(&strm, &ppsId) // store old activeSpsId and return headers ready
				spsId = pStorage.ActiveSpsId
				if IsIdrNalUnit(&nalUnit) {
					tmp = H264bsdActivateParamSets(pStorage, ppsId, HANTRO_TRUE)
				} else {
					tmp = H264bsdActivateParamSets(pStorage, ppsId, HANTRO_FALSE)
				}
				if tmp != HANTRO_OK {
					pStorage.ActivePpsId = MAX_NUM_PIC_PARAM_SETS
					pStorage.ActivePps = nil
					pStorage.ActiveSpsId = MAX_NUM_SEQ_PARAM_SETS
					pStorage.ActiveSps = nil
					pStorage.PendingActivation = HANTRO_FALSE
					if tmp == MEMORY_ALLOCATION_ERROR {
						return H264BSD_MEMALLOC_ERROR, readBytes
					}
					return H264BSD_PARAM_SET_ERROR, readBytes
				}
				if spsId != pStorage.ActiveSpsId {
					var oldSPS *SeqParamSetT
					newSPS := pStorage.ActiveSps
					noOutputOfPriorPicsFlag := u32(1)
					if pStorage.OldSpsId < MAX_NUM_SEQ_PARAM_SETS {
						oldSPS = pStorage.Sps[pStorage.OldSpsId]
					}
					pStorage.PrevBufNotFinished = HANTRO_TRUE
					if nalUnit.NalUnitType == NAL_CODED_SLICE_IDR {
						tmp = H264bsdCheckPriorPicsFlag(&noOutputOfPriorPicsFlag,
							&strm, newSPS, pStorage.ActivePps, nalUnit.NalUnitType)
					} else {
						tmp = HANTRO_NOK
					}
					if tmp != HANTRO_OK || noOutputOfPriorPicsFlag != 0 ||
						pStorage.Dpb[0].NoReordering != 0 ||
						oldSPS == nil ||
						oldSPS.PicWidthInMbs != newSPS.PicWidthInMbs ||
						oldSPS.PicHeightInMbs != newSPS.PicHeightInMbs ||
						oldSPS.MaxDpbSize != newSPS.MaxDpbSize {
						pStorage.Dpb[0].Flushed = 0
					} else {
						H264bsdFlushDpb(&pStorage.Dpb[0])
					}
					pStorage.OldSpsId = pStorage.ActiveSpsId
					// C:HDRS_RDY 时 *readBytes = 0,强制调用方重喂同一 NAL
					// (prevBufNotFinished),从 spsId==activeSpsId 路径完整解码
					return H264BSD_HDRS_RDY, 0
				}
			}
			// return error if second phase of activation pending
			if pStorage.PendingActivation != 0 {
				return H264BSD_ERROR, readBytes
			}
			tmp = H264bsdDecodeSliceHeader(&strm, &pStorage.SliceHeader[1],
				pStorage.ActiveSps, pStorage.ActivePps, &nalUnit)
			if tmp != HANTRO_OK {
				return H264BSD_ERROR, readBytes
			}
			if H264bsdIsStartOfPicture(pStorage) != 0 {
				if !IsIdrNalUnit(&nalUnit) {
					var gapsTrue u32
					if nalUnit.NalRefIdc != 0 {
						gapsTrue = HANTRO_TRUE
					} else {
						gapsTrue = HANTRO_FALSE
					}
					tmp = H264bsdCheckGapsInFrameNum(&pStorage.Dpb[0],
						pStorage.SliceHeader[1].FrameNum,
						gapsTrue,
						pStorage.ActiveSps.GapsInFrameNumValueAllowedFlag)
					if tmp != HANTRO_OK {
						return H264BSD_ERROR, readBytes
					}
				}
				pStorage.CurrImage[0].Data = H264bsdAllocateDpbImage(&pStorage.Dpb[0])
			}
			// store slice header to storage if successfully decoded
			pStorage.SliceHeader[0] = pStorage.SliceHeader[1]
			pStorage.ValidSliceInAccessUnit = HANTRO_TRUE
			pStorage.PrevNalUnit[0] = nalUnit
			H264bsdComputeSliceGroupMap(pStorage, pStorage.SliceHeader[0].SliceGroupChangeCycle)
			H264bsdInitRefPicList(&pStorage.Dpb[0])
			tmp = H264bsdReorderRefPicList(&pStorage.Dpb[0],
				&pStorage.SliceHeader[0].RefPicListReordering,
				pStorage.SliceHeader[0].FrameNum,
				pStorage.SliceHeader[0].NumRefIdxL0Active)
			if tmp != HANTRO_OK {
				return H264BSD_ERROR, readBytes
			}
			tmp = H264bsdDecodeSliceData(&strm, pStorage,
				&pStorage.CurrImage[0], &pStorage.SliceHeader[0])
			if tmp != HANTRO_OK {
				H264bsdMarkSliceCorrupted(pStorage, pStorage.SliceHeader[0].FirstMbInSlice)
				return H264BSD_ERROR, readBytes
			}
			if H264bsdIsEndOfPicture(pStorage) != 0 {
				picReady = HANTRO_TRUE
				pStorage.SkipRedundantSlices = HANTRO_TRUE
			}
		case NAL_SEI:
			// SEI 不影响解码像素,跳过
		default:
			// 未指定的 NAL 已在前面丢弃;此处视为跳过
			return H264BSD_RDY, readBytes
		}
	}
	if picReady != HANTRO_FALSE {
		H264bsdFilterPicture(&pStorage.CurrImage[0], pStorage.Mb)
		H264bsdResetStorage(pStorage)
		picOrderCnt = H264bsdDecodePicOrderCnt(&pStorage.Poc[0],
			pStorage.ActiveSps, &pStorage.SliceHeader[0], &pStorage.PrevNalUnit[0])
		_ = picOrderCnt
		if pStorage.ValidSliceInAccessUnit != 0 {
			if pStorage.PrevNalUnit[0].NalRefIdc != 0 {
				var idrTrue u32
				if IsIdrNalUnit(&pStorage.PrevNalUnit[0]) {
					idrTrue = HANTRO_TRUE
				} else {
					idrTrue = HANTRO_FALSE
				}
				_ = H264bsdMarkDecRefPic(&pStorage.Dpb[0],
					&pStorage.SliceHeader[0].DecRefPicMarking,
					&pStorage.CurrImage[0], pStorage.SliceHeader[0].FrameNum,
					picOrderCnt, idrTrue,
					pStorage.CurrentPicId, pStorage.NumConcealedMbs)
			} else {
				// non-reference picture, just store for possible display reordering
				_ = H264bsdMarkDecRefPic(&pStorage.Dpb[0], nil,
					&pStorage.CurrImage[0], pStorage.SliceHeader[0].FrameNum,
					picOrderCnt, 0,
					pStorage.CurrentPicId, pStorage.NumConcealedMbs)
			}
		}
		pStorage.PicStarted = HANTRO_FALSE
		pStorage.ValidSliceInAccessUnit = HANTRO_FALSE
		// C:AU 边界触发的完成(prevBufNotFinished)返回 0,调用方须重喂当前 NAL
		if pStorage.PrevBufNotFinished != 0 {
			return H264BSD_PIC_RDY, 0
		}
		return H264BSD_PIC_RDY, readBytes
	}
	return H264BSD_RDY, readBytes
}
