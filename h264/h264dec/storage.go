// Ported from h264bsd (Android Open Source Project, Apache 2.0) via oneam/h264bsd.
// 本文件对应 C:h264bsd_storage.c(解码器状态存储与访问单元边界检查)。
package h264dec

// C: h264bsd_storage.c 81 行 H264bsdInitStorage
func H264bsdInitStorage(pStorage *StorageT) {
	*pStorage = StorageT{}
	pStorage.ActiveSpsId = MAX_NUM_SEQ_PARAM_SETS
	pStorage.ActivePpsId = MAX_NUM_PIC_PARAM_SETS
	pStorage.Aub[0].FirstCallFlag = HANTRO_TRUE
}

// C: h264bsd_storage.c 118 行 H264bsdStoreSeqParamSet
func H264bsdStoreSeqParamSet(pStorage *StorageT, pSeqParamSet *SeqParamSetT) u32 {
	id := pSeqParamSet.SeqParameterSetId
	if pStorage.Sps[id] == nil {
		pStorage.Sps[id] = new(SeqParamSetT)
	} else if id == pStorage.ActiveSpsId {
		if H264bsdCompareSeqParamSets(pSeqParamSet, pStorage.ActiveSps) != 0 {
			pStorage.Sps[id].OffsetForRefFrame = nil
			pStorage.Sps[id].VuiParameters = nil
			pStorage.ActiveSpsId = MAX_NUM_SEQ_PARAM_SETS + 1
			pStorage.ActivePpsId = MAX_NUM_PIC_PARAM_SETS + 1
			pStorage.ActiveSps = nil
			pStorage.ActivePps = nil
		} else {
			pSeqParamSet.OffsetForRefFrame = nil
			pSeqParamSet.VuiParameters = nil
			return HANTRO_OK
		}
	} else {
		pStorage.Sps[id].OffsetForRefFrame = nil
		pStorage.Sps[id].VuiParameters = nil
	}
	*pStorage.Sps[id] = *pSeqParamSet
	return HANTRO_OK
}

// C: h264bsd_storage.c 205 行 H264bsdStorePicParamSet
func H264bsdStorePicParamSet(pStorage *StorageT, pPicParamSet *PicParamSetT) u32 {
	id := pPicParamSet.PicParameterSetId
	if pStorage.Pps[id] == nil {
		pStorage.Pps[id] = new(PicParamSetT)
	} else if id == pStorage.ActivePpsId {
		if pPicParamSet.SeqParameterSetId != pStorage.ActiveSpsId {
			pStorage.ActivePpsId = MAX_NUM_PIC_PARAM_SETS + 1
		}
		pStorage.Pps[id].RunLength = nil
		pStorage.Pps[id].TopLeft = nil
		pStorage.Pps[id].BottomRight = nil
		pStorage.Pps[id].SliceGroupId = nil
	} else {
		pStorage.Pps[id].RunLength = nil
		pStorage.Pps[id].TopLeft = nil
		pStorage.Pps[id].BottomRight = nil
		pStorage.Pps[id].SliceGroupId = nil
	}
	*pStorage.Pps[id] = *pPicParamSet
	return HANTRO_OK
}

// C: h264bsd_storage.c 315 行 H264bsdActivateParamSets
func H264bsdActivateParamSets(pStorage *StorageT, ppsId u32, isIdr u32) u32 {
	var tmp u32
	var flag u32
	if ppsId >= MAX_NUM_PIC_PARAM_SETS {
		return HANTRO_NOK
	}
	if pStorage.Pps[ppsId] == nil ||
		pStorage.Sps[pStorage.Pps[ppsId].SeqParameterSetId] == nil {
		return HANTRO_NOK
	}
	tmp = checkPps(pStorage.Pps[ppsId], pStorage.Sps[pStorage.Pps[ppsId].SeqParameterSetId])
	if tmp != HANTRO_OK {
		return tmp
	}
	// first activation part1
	if pStorage.ActivePpsId == MAX_NUM_PIC_PARAM_SETS {
		pStorage.ActivePpsId = ppsId
		pStorage.ActivePps = pStorage.Pps[ppsId]
		pStorage.ActiveSpsId = pStorage.ActivePps.SeqParameterSetId
		pStorage.ActiveSps = pStorage.Sps[pStorage.ActiveSpsId]
		pStorage.PicSizeInMbs = pStorage.ActiveSps.PicWidthInMbs * pStorage.ActiveSps.PicHeightInMbs
		pStorage.CurrImage[0].Width = pStorage.ActiveSps.PicWidthInMbs
		pStorage.CurrImage[0].Height = pStorage.ActiveSps.PicHeightInMbs
		pStorage.PendingActivation = HANTRO_TRUE
	} else if pStorage.PendingActivation != 0 {
		// first activation part2
		pStorage.PendingActivation = HANTRO_FALSE
		pStorage.Mb = make([]MbStorageT, pStorage.PicSizeInMbs)
		pStorage.SliceGroupMap = make([]u32, pStorage.PicSizeInMbs)
		H264bsdInitMbNeighbours(pStorage.Mb, pStorage.ActiveSps.PicWidthInMbs, pStorage.PicSizeInMbs)
		// dpb output reordering disabled if noReordering || pocType==2 ||(VUI 限制且 numReorderFrames==0)
		if pStorage.NoReordering != 0 ||
			pStorage.ActiveSps.PicOrderCntType == 2 ||
			(pStorage.ActiveSps.VuiParametersPresentFlag != 0 &&
				pStorage.ActiveSps.VuiParameters != nil &&
				pStorage.ActiveSps.VuiParameters.BitstreamRestrictionFlag != 0 &&
				pStorage.ActiveSps.VuiParameters.NumReorderFrames == 0) {
			flag = HANTRO_TRUE
		} else {
			flag = HANTRO_FALSE
		}
		tmp = H264bsdResetDpb(&pStorage.Dpb[0],
			pStorage.ActiveSps.PicWidthInMbs*pStorage.ActiveSps.PicHeightInMbs,
			pStorage.ActiveSps.MaxDpbSize,
			pStorage.ActiveSps.NumRefFrames,
			pStorage.ActiveSps.MaxFrameNum,
			flag)
		if tmp != HANTRO_OK {
			return tmp
		}
	} else if ppsId != pStorage.ActivePpsId {
		// sequence parameter set shall not change but before an IDR picture
		if pStorage.Pps[ppsId].SeqParameterSetId != pStorage.ActiveSpsId {
			if isIdr != 0 {
				pStorage.ActivePpsId = ppsId
				pStorage.ActivePps = pStorage.Pps[ppsId]
				pStorage.ActiveSpsId = pStorage.ActivePps.SeqParameterSetId
				pStorage.ActiveSps = pStorage.Sps[pStorage.ActiveSpsId]
				pStorage.PicSizeInMbs = pStorage.ActiveSps.PicWidthInMbs * pStorage.ActiveSps.PicHeightInMbs
				pStorage.CurrImage[0].Width = pStorage.ActiveSps.PicWidthInMbs
				pStorage.CurrImage[0].Height = pStorage.ActiveSps.PicHeightInMbs
				pStorage.PendingActivation = HANTRO_TRUE
			} else {
				return HANTRO_NOK
			}
		} else {
			pStorage.ActivePpsId = ppsId
			pStorage.ActivePps = pStorage.Pps[ppsId]
		}
	}
	return HANTRO_OK
}

// C: h264bsd_storage.c 460 行 H264bsdResetStorage
func H264bsdResetStorage(pStorage *StorageT) {
	pStorage.Slice[0].NumDecodedMbs = 0
	pStorage.Slice[0].SliceId = 0
	for i := u32(0); i < pStorage.PicSizeInMbs; i++ {
		pStorage.Mb[i].SliceId = 0
		pStorage.Mb[i].Decoded = 0
	}
}

// C: h264bsd_storage.c 490 行 H264bsdIsStartOfPicture
func H264bsdIsStartOfPicture(pStorage *StorageT) u32 {
	if pStorage.ValidSliceInAccessUnit == HANTRO_FALSE {
		return HANTRO_TRUE
	}
	return HANTRO_FALSE
}

// C: h264bsd_storage.c 529 行 H264bsdIsEndOfPicture
func H264bsdIsEndOfPicture(pStorage *StorageT) u32 {
	var i, tmp u32
	if pStorage.SliceHeader[0].RedundantPicCnt == 0 {
		if pStorage.Slice[0].NumDecodedMbs == pStorage.PicSizeInMbs {
			return HANTRO_TRUE
		}
	} else {
		tmp = 0
		for i = 0; i < pStorage.PicSizeInMbs; i++ {
			if pStorage.Mb[i].Decoded != 0 {
				tmp++
			}
		}
		if tmp == pStorage.PicSizeInMbs {
			return HANTRO_TRUE
		}
	}
	return HANTRO_FALSE
}

// C: h264bsd_storage.c 575 行 H264bsdComputeSliceGroupMap
func H264bsdComputeSliceGroupMap(pStorage *StorageT, sliceGroupChangeCycle u32) {
	H264bsdDecodeSliceGroupMap(pStorage.SliceGroupMap,
		pStorage.ActivePps, sliceGroupChangeCycle,
		pStorage.ActiveSps.PicWidthInMbs,
		pStorage.ActiveSps.PicHeightInMbs)
}

// C: h264bsd_storage.c 617 行 H264bsdCheckAccessUnitBoundary
func H264bsdCheckAccessUnitBoundary(
	strm *StrmDataT,
	nuNext *NalUnitT,
	storage *StorageT,
	accessUnitBoundaryFlag *u32) u32 {
	var tmp, ppsId, frameNum, idrPicId, picOrderCntLsb u32
	var deltaPicOrderCntBottom i32
	var deltaPicOrderCnt [2]i32
	// initialize default output to FALSE
	*accessUnitBoundaryFlag = HANTRO_FALSE
	if ((nuNext.NalUnitType > 5) && (nuNext.NalUnitType < 12)) ||
		((nuNext.NalUnitType > 12) && (nuNext.NalUnitType <= 18)) {
		return HANTRO_OK
	} else if nuNext.NalUnitType != NAL_CODED_SLICE &&
		nuNext.NalUnitType != NAL_CODED_SLICE_IDR {
		return HANTRO_OK
	}
	// check if this is the very first call to this function
	if storage.Aub[0].FirstCallFlag != 0 {
		*accessUnitBoundaryFlag = HANTRO_TRUE
		storage.Aub[0].FirstCallFlag = HANTRO_FALSE
	}
	// get picture parameter set id
	tmp = H264bsdCheckPpsId(strm, &ppsId)
	if tmp != HANTRO_OK {
		return tmp
	}
	pps := storage.Pps[ppsId]
	if pps == nil || storage.Sps[pps.SeqParameterSetId] == nil ||
		(storage.ActiveSpsId != MAX_NUM_SEQ_PARAM_SETS &&
			pps.SeqParameterSetId != storage.ActiveSpsId &&
			nuNext.NalUnitType != NAL_CODED_SLICE_IDR) {
		return H264BSD_PARAM_SET_ERROR
	}
	sps := storage.Sps[pps.SeqParameterSetId]
	if storage.Aub[0].NuPrev[0].NalRefIdc != nuNext.NalRefIdc &&
		(storage.Aub[0].NuPrev[0].NalRefIdc == 0 || nuNext.NalRefIdc == 0) {
		*accessUnitBoundaryFlag = HANTRO_TRUE
	}
	if (storage.Aub[0].NuPrev[0].NalUnitType == NAL_CODED_SLICE_IDR &&
		nuNext.NalUnitType != NAL_CODED_SLICE_IDR) ||
		(storage.Aub[0].NuPrev[0].NalUnitType != NAL_CODED_SLICE_IDR &&
			nuNext.NalUnitType == NAL_CODED_SLICE_IDR) {
		*accessUnitBoundaryFlag = HANTRO_TRUE
	}
	tmp = H264bsdCheckFrameNum(strm, sps.MaxFrameNum, &frameNum)
	if tmp != HANTRO_OK {
		return HANTRO_NOK
	}
	if storage.Aub[0].PrevFrameNum != frameNum {
		storage.Aub[0].PrevFrameNum = frameNum
		*accessUnitBoundaryFlag = HANTRO_TRUE
	}
	if nuNext.NalUnitType == NAL_CODED_SLICE_IDR {
		tmp = H264bsdCheckIdrPicId(strm, sps.MaxFrameNum, nuNext.NalUnitType, &idrPicId)
		if tmp != HANTRO_OK {
			return HANTRO_NOK
		}
		if storage.Aub[0].NuPrev[0].NalUnitType == NAL_CODED_SLICE_IDR &&
			storage.Aub[0].PrevIdrPicId != idrPicId {
			*accessUnitBoundaryFlag = HANTRO_TRUE
		}
		storage.Aub[0].PrevIdrPicId = idrPicId
	}
	if sps.PicOrderCntType == 0 {
		tmp = H264bsdCheckPicOrderCntLsb(strm, sps, nuNext.NalUnitType, &picOrderCntLsb)
		if tmp != HANTRO_OK {
			return HANTRO_NOK
		}
		if storage.Aub[0].PrevPicOrderCntLsb != picOrderCntLsb {
			storage.Aub[0].PrevPicOrderCntLsb = picOrderCntLsb
			*accessUnitBoundaryFlag = HANTRO_TRUE
		}
		if pps.PicOrderPresentFlag != 0 {
			tmp = H264bsdCheckDeltaPicOrderCntBottom(strm, sps, nuNext.NalUnitType, &deltaPicOrderCntBottom)
			if tmp != HANTRO_OK {
				return tmp
			}
			if storage.Aub[0].PrevDeltaPicOrderCntBottom != deltaPicOrderCntBottom {
				storage.Aub[0].PrevDeltaPicOrderCntBottom = deltaPicOrderCntBottom
				*accessUnitBoundaryFlag = HANTRO_TRUE
			}
		}
	} else if sps.PicOrderCntType == 1 && sps.DeltaPicOrderAlwaysZeroFlag == 0 {
		tmp = H264bsdCheckDeltaPicOrderCnt(strm, sps, nuNext.NalUnitType,
			pps.PicOrderPresentFlag, deltaPicOrderCnt[:])
		if tmp != HANTRO_OK {
			return tmp
		}
		if storage.Aub[0].PrevDeltaPicOrderCnt[0] != deltaPicOrderCnt[0] {
			storage.Aub[0].PrevDeltaPicOrderCnt[0] = deltaPicOrderCnt[0]
			*accessUnitBoundaryFlag = HANTRO_TRUE
		}
		if pps.PicOrderPresentFlag != 0 {
			if storage.Aub[0].PrevDeltaPicOrderCnt[1] != deltaPicOrderCnt[1] {
				storage.Aub[0].PrevDeltaPicOrderCnt[1] = deltaPicOrderCnt[1]
				*accessUnitBoundaryFlag = HANTRO_TRUE
			}
		}
	}
	storage.Aub[0].NuPrev[0] = *nuNext
	return HANTRO_OK
}

// C: h264bsd_storage.c 783 行 H264bsdValidParamSets
func H264bsdValidParamSets(pStorage *StorageT) u32 {
	for i := u32(0); i < MAX_NUM_PIC_PARAM_SETS; i++ {
		if pStorage.Pps[i] != nil &&
			pStorage.Sps[pStorage.Pps[i].SeqParameterSetId] != nil &&
			checkPps(pStorage.Pps[i], pStorage.Sps[pStorage.Pps[i].SeqParameterSetId]) == HANTRO_OK {
			return HANTRO_OK
		}
	}
	return HANTRO_NOK
}

// C: h264bsd_storage.c 833 行 CheckPps(static)
func checkPps(pps *PicParamSetT, sps *SeqParamSetT) u32 {
	var i u32
	picSize := sps.PicWidthInMbs * sps.PicHeightInMbs
	// check slice group params
	if pps.NumSliceGroups > 1 {
		if pps.SliceGroupMapType == 0 {
			for i = 0; i < pps.NumSliceGroups; i++ {
				if pps.RunLength[i] > picSize {
					return HANTRO_NOK
				}
			}
		} else if pps.SliceGroupMapType == 2 {
			for i = 0; i < pps.NumSliceGroups-1; i++ {
				if pps.TopLeft[i] > pps.BottomRight[i] ||
					pps.BottomRight[i] >= picSize {
					return HANTRO_NOK
				}
				if pps.TopLeft[i]%sps.PicWidthInMbs > pps.BottomRight[i]%sps.PicWidthInMbs {
					return HANTRO_NOK
				}
			}
		} else if pps.SliceGroupMapType > 2 && pps.SliceGroupMapType < 6 {
			if pps.SliceGroupChangeRate > picSize {
				return HANTRO_NOK
			}
		} else if pps.SliceGroupMapType == 6 && pps.PicSizeInMapUnits < picSize {
			return HANTRO_NOK
		}
	}
	return HANTRO_OK
}
