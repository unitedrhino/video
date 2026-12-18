// 解码图像缓冲区(DPB)模块:h264bsd_dpb.c 的逐函数 Go 移植。
//
// Ported from h264bsd (Android Open Source Project, Apache 2.0) via oneam/h264bsd
//
// 对应 C 文件:h264bsd_dpb.c(1585 行,24 个函数全部翻译)。
// dpbPictureStatus_e / dpbPicture_t / dpbOutPicture_t / dpbStorage_t 等类型
// 定义已统一翻译于 types.go,本文件只译 .c 内函数与 .c 私有宏
// (IS_REFERENCE / IS_EXISTING / IS_SHORT_TERM / IS_LONG_TERM / SET_UNUSED /
// MAX_NUM_REF_IDX_L0_ACTIVE)。
package h264dec

import ()

import "unsafe"

// MAX_NUM_REF_IDX_L0_ACTIVE 参考列表活跃索引上限,同时决定 DPB 缓冲槽位数
// (C: h264bsd_dpb.c 84 行 #define,缓冲区按 MAX_NUM_REF_IDX_L0_ACTIVE+1 分配)。
const MAX_NUM_REF_IDX_L0_ACTIVE = 16

// ---------------------------------------------------------------------------
// dpb.c 私有宏的 Go 化(以 *DpbPictureT 方法表达,避免与局部变量名冲突)
// ---------------------------------------------------------------------------

// isReference 判断图片是否仍作参考图片。
// C: h264bsd_dpb.c 75 行 IS_REFERENCE 宏(status 非零即参考)。
func (a *DpbPictureT) isReference() bool { return a.Status != 0 }

// isExisting 判断图片是否真实存在(非"丢失标记"占位图)。
// C: h264bsd_dpb.c 76 行 IS_EXISTING 宏。
func (a *DpbPictureT) isExisting() bool { return a.Status > NON_EXISTING }

// isShortTerm 判断图片是否按短期参考处理。
// C: h264bsd_dpb.c 77-78 行 IS_SHORT_TERM 宏;注意按 H.264 标准,
// 非存在(NON_EXISTING)图片也视作短期参考图片。
func (a *DpbPictureT) isShortTerm() bool {
	return a.Status == NON_EXISTING || a.Status == SHORT_TERM
}

// isLongTerm 判断图片是否为长期参考图片。
// C: h264bsd_dpb.c 79 行 IS_LONG_TERM 宏。
func (a *DpbPictureT) isLongTerm() bool { return a.Status == LONG_TERM }

// setUnused 将图片标记为不再作参考。
// C: h264bsd_dpb.c 82 行 SET_UNUSED 宏。
func (a *DpbPictureT) setUnused() { a.Status = UNUSED }

// dpbDataSame 判断两个像素数据切片是否指向同一底层缓冲区,用于替代 C 中的
// 指针相等比较(Go 切片不可直接 ==;以首元素地址为准,双空视为相等,
// 对应 C 中 NULL == NULL)。仅本模块的图像指针身份判断使用。
func dpbDataSame(a, b []u8) bool {
	if len(a) == 0 || len(b) == 0 {
		return len(a) == 0 && len(b) == 0
	}
	return &a[0] == &b[0]
}

// comparePictures 比较 DPB 中的两张图片,供 shellSort 排序使用。排序后的
// 顺序要求:1) 短期参考图按 picNum 从大到小;2) 长期参考图按 longTermPicNum
// (存于 picNum)从小到大;3) 非参考但待显示的图片;4) 其余图片。
// 返回 -1 表示 pic1 "大于" pic2(排在前面),0 表示相等,1 表示 pic2 更大。
// C: h264bsd_dpb.c 139 行 ComparePictures
func comparePictures(pic1, pic2 *DpbPictureT) i32 {
	/* 两张都非参考图:按是否待显示排序 */
	if !pic1.isReference() && !pic2.isReference() {
		if pic1.ToBeDisplayed != 0 && pic2.ToBeDisplayed == 0 {
			return -1
		} else if pic1.ToBeDisplayed == 0 && pic2.ToBeDisplayed != 0 {
			return 1
		}
		return 0
	} else if !pic2.isReference() {
		/* 仅 pic1 作参考 -> 更大 */
		return -1
	} else if !pic1.isReference() {
		/* 仅 pic2 作参考 -> 更大 */
		return 1
	} else if pic1.isShortTerm() && pic2.isShortTerm() {
		/* 两张都是短期参考图 -> 比较 picNum */
		if pic1.PicNum > pic2.PicNum {
			return -1
		} else if pic1.PicNum < pic2.PicNum {
			return 1
		}
		return 0
	} else if pic1.isShortTerm() {
		/* 仅 pic1 是短期 -> 更大 */
		return -1
	} else if pic2.isShortTerm() {
		/* 仅 pic2 是短期 -> 更大 */
		return 1
	}
	/* 两张都是长期参考图 -> 比较 picNum(此处 picNum 存的是 longTermPicNum),
	 * 长期图按序号从小到大 */
	if pic1.PicNum > pic2.PicNum {
		return 1
	} else if pic1.PicNum < pic2.PicNum {
		return -1
	}
	return 0
}

// H264bsdReorderRefPicList 依据 slice 头中的重排命令执行参考图片列表重排序,
// 修改 dpb.List。若重排命令引用了不存在的图片返回 HANTRO_NOK。
// C: h264bsd_dpb.c 225 行 h264bsdReorderRefPicList
func H264bsdReorderRefPicList(
	dpb *DpbStorageT,
	order *RefPicListReorderingT,
	currFrameNum u32,
	numRefIdxActive u32) u32 {

	/* 变量 */
	var i, j, k, picNumPred, refIdx u32
	var picNum, picNumNoWrap, index i32
	var isShortTerm u32

	/* 为排序设置 DPB 图片序号 */
	setPicNums(dpb, currFrameNum)

	if order.RefPicListReorderingFlagL0 == 0 {
		return HANTRO_OK
	}

	refIdx = 0
	picNumPred = currFrameNum

	i = 0
	for order.Command[i].ReorderingOfPicNumsIdc < 3 {
		/* 短期 */
		if order.Command[i].ReorderingOfPicNumsIdc < 2 {
			if order.Command[i].ReorderingOfPicNumsIdc == 0 {
				picNumNoWrap = i32(picNumPred) - i32(order.Command[i].AbsDiffPicNum)
				if picNumNoWrap < 0 {
					picNumNoWrap += i32(dpb.MaxFrameNum)
				}
			} else {
				/* C 先做 u32 加法(允许回绕)再转 i32 */
				picNumNoWrap = i32(picNumPred + order.Command[i].AbsDiffPicNum)
				if picNumNoWrap >= i32(dpb.MaxFrameNum) {
					picNumNoWrap -= i32(dpb.MaxFrameNum)
				}
			}
			picNumPred = u32(picNumNoWrap)
			picNum = picNumNoWrap
			if u32(picNumNoWrap) > currFrameNum {
				picNum -= i32(dpb.MaxFrameNum)
			}
			isShortTerm = HANTRO_TRUE
		} else {
			/* 长期 */
			picNum = i32(order.Command[i].LongTermPicNum)
			isShortTerm = HANTRO_FALSE
		}
		/* 从 DPB 中找到对应图片 */
		index = findDpbPic(dpb, picNum, isShortTerm)
		if index < 0 || !dpb.Buffer[index].isExisting() {
			return HANTRO_NOK
		}

		/* 后移图片腾出位置 */
		for j = numRefIdxActive; j > refIdx; j-- {
			dpb.List[j] = dpb.List[j-1]
		}
		/* 把图片插入列表 */
		dpb.List[refIdx] = &dpb.Buffer[index]
		refIdx++
		/* 去除后面对同一图片的重复引用 */
		for j, k = refIdx, refIdx; j <= numRefIdxActive; j++ {
			if dpb.List[j] != &dpb.Buffer[index] {
				dpb.List[k] = dpb.List[j]
				k++
			}
		}

		i++
	}

	return HANTRO_OK
}

// mmcop1 将某短期参考图片标记为不再作参考
// (memory_management_control_operation = 1)。
// 找不到对应图片时返回 HANTRO_NOK。
// C: h264bsd_dpb.c 322 行 Mmcop1
func mmcop1(dpb *DpbStorageT, currPicNum u32, differenceOfPicNums u32) u32 {

	/* 变量 */
	var index, picNum i32

	picNum = i32(currPicNum) - i32(differenceOfPicNums)

	index = findDpbPic(dpb, picNum, HANTRO_TRUE)
	if index < 0 {
		return HANTRO_NOK
	}

	dpb.Buffer[index].setUnused()
	dpb.NumRefFrames--
	if dpb.Buffer[index].ToBeDisplayed == 0 {
		dpb.Fullness--
	}

	return HANTRO_OK
}

// mmcop2 将某长期参考图片标记为不再作参考
// (memory_management_control_operation = 2)。
// 找不到对应图片时返回 HANTRO_NOK。
// C: h264bsd_dpb.c 362 行 Mmcop2
func mmcop2(dpb *DpbStorageT, longTermPicNum u32) u32 {

	/* 变量 */
	var index i32

	index = findDpbPic(dpb, i32(longTermPicNum), HANTRO_FALSE)
	if index < 0 {
		return HANTRO_NOK
	}

	dpb.Buffer[index].setUnused()
	dpb.NumRefFrames--
	if dpb.Buffer[index].ToBeDisplayed == 0 {
		dpb.Fullness--
	}

	return HANTRO_OK
}

// mmcop3 给某短期参考帧指定 longTermFrameIdx,将其转为长期参考图片
// (memory_management_control_operation = 3)。若同索引的长期图已存在则先
// 将其移除;短期图不存在/为非存在图或 longTermFrameIdx 非法时返回 HANTRO_NOK。
// C: h264bsd_dpb.c 401 行 Mmcop3
func mmcop3(dpb *DpbStorageT, currPicNum u32, differenceOfPicNums u32,
	longTermFrameIdx u32) u32 {

	/* 变量 */
	var index, picNum i32
	var i u32

	if dpb.MaxLongTermFrameIdx == NO_LONG_TERM_FRAME_INDICES ||
		longTermFrameIdx > dpb.MaxLongTermFrameIdx {
		return HANTRO_NOK
	}

	/* 若已有同 longTermFrameIdx 的长期图则先移除 */
	for i = 0; i < dpb.MaxRefFrames; i++ {
		if dpb.Buffer[i].isLongTerm() &&
			u32(dpb.Buffer[i].PicNum) == longTermFrameIdx {
			dpb.Buffer[i].setUnused()
			dpb.NumRefFrames--
			if dpb.Buffer[i].ToBeDisplayed == 0 {
				dpb.Fullness--
			}
			break
		}
	}

	picNum = i32(currPicNum) - i32(differenceOfPicNums)

	index = findDpbPic(dpb, picNum, HANTRO_TRUE)
	if index < 0 {
		return HANTRO_NOK
	}
	if !dpb.Buffer[index].isExisting() {
		return HANTRO_NOK
	}

	dpb.Buffer[index].Status = LONG_TERM
	dpb.Buffer[index].PicNum = i32(longTermFrameIdx)

	return HANTRO_OK
}

// mmcop4 设置 maxLongTermFrameIdx 并将超出上限的长期参考图片标记为不再参考
// (memory_management_control_operation = 4)。恒返回 HANTRO_OK。
// C: h264bsd_dpb.c 460 行 Mmcop4
func mmcop4(dpb *DpbStorageT, maxLongTermFrameIdx u32) u32 {

	/* 变量 */
	var i u32

	dpb.MaxLongTermFrameIdx = maxLongTermFrameIdx

	for i = 0; i < dpb.MaxRefFrames; i++ {
		if dpb.Buffer[i].isLongTerm() &&
			((u32(dpb.Buffer[i].PicNum) > maxLongTermFrameIdx) ||
				(dpb.MaxLongTermFrameIdx == NO_LONG_TERM_FRAME_INDICES)) {
			dpb.Buffer[i].setUnused()
			dpb.NumRefFrames--
			if dpb.Buffer[i].ToBeDisplayed == 0 {
				dpb.Fullness--
			}
		}
	}

	return HANTRO_OK
}

// mmcop5 将所有参考图片标记为不再作参考,并把 maxLongTermFrameIdx 置为
// NO_LONG_TERM_FRAME_INDICES(memory_management_control_operation = 5)。
// 函数冲刷缓冲区,把所有待显示图片放入输出缓冲。
// 恒返回 HANTRO_OK。
// C: h264bsd_dpb.c 502 行 Mmcop5
func mmcop5(dpb *DpbStorageT) u32 {

	/* 变量 */
	var i u32

	/* C 原文固定遍历 16 个槽位(等于 MAX_NUM_REF_IDX_L0_ACTIVE) */
	for i = 0; i < 16; i++ {
		if dpb.Buffer[i].isReference() {
			dpb.Buffer[i].setUnused()
			if dpb.Buffer[i].ToBeDisplayed == 0 {
				dpb.Fullness--
			}
		}
	}

	/* 输出全部图片 */
	for outputPicture(dpb) == HANTRO_OK {
	}
	dpb.NumRefFrames = 0
	dpb.MaxLongTermFrameIdx = NO_LONG_TERM_FRAME_INDICES
	dpb.PrevRefFrameNum = 0

	return HANTRO_OK
}

// mmcop6 给当前图片指定 longTermFrameIdx
// (memory_management_control_operation = 6)。
// longTermFrameIdx 非法或缓冲区无空位时返回 HANTRO_NOK。
// C: h264bsd_dpb.c 547 行 Mmcop6
func mmcop6(dpb *DpbStorageT, frameNum u32, picOrderCnt i32,
	longTermFrameIdx u32) u32 {

	/* 变量 */
	var i u32

	if dpb.MaxLongTermFrameIdx == NO_LONG_TERM_FRAME_INDICES ||
		longTermFrameIdx > dpb.MaxLongTermFrameIdx {
		return HANTRO_NOK
	}

	/* 若已有同 longTermFrameIdx 的长期图则先移除 */
	for i = 0; i < dpb.MaxRefFrames; i++ {
		if dpb.Buffer[i].isLongTerm() &&
			u32(dpb.Buffer[i].PicNum) == longTermFrameIdx {
			dpb.Buffer[i].setUnused()
			dpb.NumRefFrames--
			if dpb.Buffer[i].ToBeDisplayed == 0 {
				dpb.Fullness--
			}
			break
		}
	}

	if dpb.NumRefFrames < dpb.MaxRefFrames {
		dpb.CurrentOut.FrameNum = frameNum
		dpb.CurrentOut.PicNum = i32(longTermFrameIdx)
		dpb.CurrentOut.PicOrderCnt = picOrderCnt
		dpb.CurrentOut.Status = LONG_TERM
		if dpb.NoReordering != 0 {
			dpb.CurrentOut.ToBeDisplayed = HANTRO_FALSE
		} else {
			dpb.CurrentOut.ToBeDisplayed = HANTRO_TRUE
		}
		dpb.NumRefFrames++
		dpb.Fullness++
		return HANTRO_OK
	}
	/* 无空位则报错 */
	return HANTRO_NOK
}

// H264bsdMarkDecRefPic 执行参考图片标记过程,参考与非参考图片都要调用,
// 非参考图片的 mark 传 nil。把当前图片存入缓冲区,必要时输出溢出图片。
// C: h264bsd_dpb.c 629 行 h264bsdMarkDecRefPic
func H264bsdMarkDecRefPic(
	dpb *DpbStorageT,
	mark *DecRefPicMarkingT,
	image *ImageT,
	frameNum u32,
	picOrderCnt i32,
	isIdr u32,
	currentPicId u32,
	numErrMbs u32) u32 {

	/* 变量 */
	var i, status u32
	var markedAsLongTerm u32
	var toBeDisplayed u32

	/* C 还断言 mark 非空或非 IDR、IDR 时 frameNum/picOrderCnt 为 0
	 * (ASSERT,调试宏,Go 版删除) */

	/* image 与 DPB 当前输出槽不是同一缓冲区:直接报错
	 * (C 为指针比较,此处比较切片底层数组身份) */
	if !dpbDataSame(image.Data, dpb.CurrentOut.Data) {
		/* EPRINT("TRYING TO MARK NON-ALLOCATED IMAGE") 调试输出已删 */ return HANTRO_NOK
	}

	dpb.LastContainsMmco5 = HANTRO_FALSE
	status = HANTRO_OK
	if dpb.NoReordering != 0 {
		toBeDisplayed = HANTRO_FALSE
	} else {
		toBeDisplayed = HANTRO_TRUE
	}

	/* 非参考图片:仅为显示重排而存储 */
	if mark == nil {
		dpb.CurrentOut.Status = UNUSED
		dpb.CurrentOut.FrameNum = frameNum
		dpb.CurrentOut.PicNum = i32(frameNum)
		dpb.CurrentOut.PicOrderCnt = picOrderCnt
		dpb.CurrentOut.ToBeDisplayed = toBeDisplayed
		if dpb.NoReordering == 0 {
			dpb.Fullness++
		}
	} else if isIdr != 0 {
		/* IDR 图片:IDR 不调用 h264bsdCheckGapsInFrameNum,
		 * 须在此重置 numOut 与 outIndex */
		dpb.NumOut = 0
		dpb.OutIndex = 0

		/* 冲刷缓冲区 */
		mmcop5(dpb)
		/* noOutputOfPriorPicsFlag 置位时 IDR 前的图片不得输出,
		 * 清空输出缓冲 */
		if mark.NoOutputOfPriorPicsFlag != 0 || dpb.NoReordering != 0 {
			dpb.NumOut = 0
			dpb.OutIndex = 0
		}

		if mark.LongTermReferenceFlag != 0 {
			dpb.CurrentOut.Status = LONG_TERM
			dpb.MaxLongTermFrameIdx = 0
		} else {
			dpb.CurrentOut.Status = SHORT_TERM
			dpb.MaxLongTermFrameIdx = NO_LONG_TERM_FRAME_INDICES
		}
		dpb.CurrentOut.FrameNum = 0
		dpb.CurrentOut.PicNum = 0
		dpb.CurrentOut.PicOrderCnt = 0
		dpb.CurrentOut.ToBeDisplayed = toBeDisplayed
		dpb.Fullness = 1
		dpb.NumRefFrames = 1
	} else {
		/* 参考图片 */
		markedAsLongTerm = HANTRO_FALSE
		if mark.AdaptiveRefPicMarkingModeFlag != 0 {
			i = 0
			for mark.Operation[i].MemoryManagementControlOperation != 0 {
				switch mark.Operation[i].MemoryManagementControlOperation {
				case 1:
					status = mmcop1(dpb, frameNum,
						mark.Operation[i].DifferenceOfPicNums)

				case 2:
					status = mmcop2(dpb, mark.Operation[i].LongTermPicNum)

				case 3:
					status = mmcop3(dpb, frameNum,
						mark.Operation[i].DifferenceOfPicNums,
						mark.Operation[i].LongTermFrameIdx)

				case 4:
					status = mmcop4(dpb, mark.Operation[i].MaxLongTermFrameIdx)

				case 5:
					status = mmcop5(dpb)
					dpb.LastContainsMmco5 = HANTRO_TRUE
					frameNum = 0

				case 6:
					status = mmcop6(dpb, frameNum, picOrderCnt,
						mark.Operation[i].LongTermFrameIdx)
					if status == HANTRO_OK {
						markedAsLongTerm = HANTRO_TRUE
					}

				default:
					/* 非法的内存管理控制操作 */
					status = HANTRO_NOK
				}
				if status != HANTRO_OK {
					break
				}
				i++
			}
		} else {
			status = slidingWindowRefPicMarking(dpb)
		}
		/* 当前图片未被 MMCO6 标为长期参考 -> 按短期参考存入 DPB(有空位时) */
		if markedAsLongTerm == HANTRO_FALSE {
			if dpb.NumRefFrames < dpb.MaxRefFrames {
				dpb.CurrentOut.FrameNum = frameNum
				dpb.CurrentOut.PicNum = i32(frameNum)
				dpb.CurrentOut.PicOrderCnt = picOrderCnt
				dpb.CurrentOut.Status = SHORT_TERM
				dpb.CurrentOut.ToBeDisplayed = toBeDisplayed
				dpb.Fullness++
				dpb.NumRefFrames++
			} else {
				/* 无空位 */
				status = HANTRO_NOK
			}
		}
	}

	dpb.CurrentOut.IsIdr = isIdr
	dpb.CurrentOut.PicId = currentPicId
	dpb.CurrentOut.NumErrMbs = numErrMbs

	/* DPB 初始化为不重排 -> 立即输出当前图片 */
	if dpb.NoReordering != 0 {
		dpb.OutBuf[dpb.NumOut].Data = dpb.CurrentOut.Data
		dpb.OutBuf[dpb.NumOut].IsIdr = dpb.CurrentOut.IsIdr
		dpb.OutBuf[dpb.NumOut].PicId = dpb.CurrentOut.PicId
		dpb.OutBuf[dpb.NumOut].NumErrMbs = dpb.CurrentOut.NumErrMbs
		dpb.NumOut++
	} else {
		/* 缓冲满则输出图片 */
		for dpb.Fullness > dpb.DpbSize {
			i = outputPicture(dpb)
			/* C 断言返回 HANTRO_OK(ASSERT,已删) */
		}
	}

	/* 排序 DPB */
	shellSort(dpb.Buffer, dpb.DpbSize+1)

	return status
}

// H264bsdGetRefPicData 从参考图片列表中取指定索引的参考图片像素数据,
// 索引非法或引用了非存在图片时返回 nil。
// C: h264bsd_dpb.c 847 行 h264bsdGetRefPicData
func H264bsdGetRefPicData(dpb *DpbStorageT, index u32) []u8 {

	/* C 原文字面量 16 即 MAX_NUM_REF_IDX_L0_ACTIVE;C 依赖 || 短路避免越界,
	 * Go 相同 */
	if index > MAX_NUM_REF_IDX_L0_ACTIVE || dpb.List[index] == nil {
		return nil
	} else if !dpb.List[index].isExisting() {
		return nil
	}
	return dpb.List[index].Data
}

// H264bsdAllocateDpbImage 为当前解码图片预留一个缓冲槽位并返回其像素缓冲
// (并不真正分配内存,内存已在 h264bsdInitDpb 中分配好)。
// C: h264bsd_dpb.c 878 行 h264bsdAllocateDpbImage
func H264bsdAllocateDpbImage(dpb *DpbStorageT) []u8 {

	/* C 断言末槽位空闲且缓冲未满(ASSERT,已删) */

	dpb.CurrentOut = &dpb.Buffer[dpb.DpbSize]

	return dpb.CurrentOut.Data
}

// slidingWindowRefPicMarking 执行滑动窗口参考图片标记过程:缓冲区满时找出
// 最旧的短期参考图并标记为不再参考。无可移除图片时返回 HANTRO_NOK。
// C: h264bsd_dpb.c 910 行 SlidingWindowRefPicMarking
func slidingWindowRefPicMarking(dpb *DpbStorageT) u32 {

	/* 变量 */
	var index, picNum i32
	var i u32

	if dpb.NumRefFrames < dpb.MaxRefFrames {
		return HANTRO_OK
	}
	index = -1
	picNum = 0
	/* 找出最旧的短期图片(picNum 最小者) */
	for i = 0; i < dpb.NumRefFrames; i++ {
		if dpb.Buffer[i].isShortTerm() {
			if dpb.Buffer[i].PicNum < picNum || index == -1 {
				index = i32(i)
				picNum = dpb.Buffer[i].PicNum
			}
		}
	}
	if index >= 0 {
		dpb.Buffer[index].setUnused()
		dpb.NumRefFrames--
		if dpb.Buffer[index].ToBeDisplayed == 0 {
			dpb.Fullness--
		}

		return HANTRO_OK
	}

	return HANTRO_NOK
}

// H264bsdInitDpb 初始化 DPB,为缓冲区、参考列表与输出缓冲分配内存。
// dpbSize 为按 levelIdc 得到的 DPB 容量上限;noReordering 为真时 DPB 只存
// maxRefFrames 张参考图并立即输出所有图片。Go 的 make 分配失败时 panic,
// 故 C 的 MEMORY_ALLOCATION_ERROR 返回路径不可达,统一返回 HANTRO_OK。
// C: h264bsd_dpb.c 981 行 h264bsdInitDpb
func H264bsdInitDpb(
	dpb *DpbStorageT,
	picSizeInMbs u32,
	dpbSize u32,
	maxRefFrames u32,
	maxFrameNum u32,
	noReordering u32) u32 {

	/* 变量 */
	var i u32

	dpb.MaxLongTermFrameIdx = NO_LONG_TERM_FRAME_INDICES
	dpb.MaxRefFrames = MAX(maxRefFrames, 1)
	if noReordering != 0 {
		dpb.DpbSize = dpb.MaxRefFrames
	} else {
		dpb.DpbSize = dpbSize
	}
	dpb.MaxFrameNum = maxFrameNum
	dpb.NoReordering = noReordering
	dpb.Fullness = 0
	dpb.NumRefFrames = 0
	dpb.PrevRefFrameNum = 0

	/* ALLOCATE + memset:make 分配并零初始化,两步合一 */
	dpb.Buffer = make([]DpbPictureT, MAX_NUM_REF_IDX_L0_ACTIVE+1)
	for i = 0; i < dpb.DpbSize+1; i++ {
		/* 分配容量为图像大小 + 32 + 15:32 为 ARM OpenMax DL 实现允许的
		 * 数组越界读上限,15 为对齐到 16 字节边界的余量(C 同注释) */
		// 前置 padding:帧间预测分数 MV 插值滤波器访问参考帧边界外 ±4 像素
		// (C 依赖裸指针越界读的 UB,Go 切片越界 panic),分配 64KB 前置
		// 安全余量,Data 起点后移使负偏移落在 padding 内。
		const edgePad = 65536 // 64KB 前置余量(覆盖 4K 分辨率的 stride)
		padTotal := picSizeInMbs*384 + 32 + 15 + edgePad
		dpb.Buffer[i].PAllocatedData = make([]u8, padTotal)

		/* C: data = ALIGN(pAllocatedData, 16),即向上对齐到 16 字节边界;
		 * 切片无法直接对齐,改为计算底层地址的对齐偏移后取子切片,
		 * Data 与 C 指针同样指向 16 字节对齐地址 */
		base := uintptr(unsafe.Pointer(&dpb.Buffer[i].PAllocatedData[0]))
		offset := int(((base + 15) &^ 15) - base)
		// Data 起点在对齐偏移 + edgePad 之后,前置 padding 吸收负偏移
		dpAdded := 0
		if offset < edgePad {
			dpAdded = edgePad - offset
		}
		dpb.Buffer[i].Data = dpb.Buffer[i].PAllocatedData[offset+dpAdded:]
	}

	dpb.List = make([]*DpbPictureT, MAX_NUM_REF_IDX_L0_ACTIVE+1)
	dpb.OutBuf = make([]DpbOutPictureT, dpb.DpbSize+1)

	/* C 在此检查 list/outBuf 分配失败(Go make 失败即 panic,检查不可达) */

	/* C 的 memset(list, 0, ...) 由 make 零值覆盖 */

	dpb.NumOut = 0
	dpb.OutIndex = 0

	return HANTRO_OK
}

// H264bsdResetDpb 重置 DPB:当非首个 IDR slice 激活新序列参数集时调用,
// 先释放旧内存再重新初始化。输入输出与 h264bsdInitDpb 相同。
// C: h264bsd_dpb.c 1061 行 h264bsdResetDpb
func H264bsdResetDpb(
	dpb *DpbStorageT,
	picSizeInMbs u32,
	dpbSize u32,
	maxRefFrames u32,
	maxFrameNum u32,
	noReordering u32) u32 {

	H264bsdFreeDpb(dpb)

	return H264bsdInitDpb(dpb, picSizeInMbs, dpbSize, maxRefFrames,
		maxFrameNum, noReordering)
}

// H264bsdInitRefPicList 初始化参考图片列表,仅按缓冲区排序结果设置列表
// 指针(缓冲区被假定已按 H.264 标准的初始参考列表顺序排好)。
// C: h264bsd_dpb.c 1105 行 h264bsdInitRefPicList
func H264bsdInitRefPicList(dpb *DpbStorageT) {

	/* 变量 */
	var i u32

	for i = 0; i < dpb.NumRefFrames; i++ {
		dpb.List[i] = &dpb.Buffer[i]
	}
}

// findDpbPic 在缓冲区中按 picNum 与是否短期(isShortTerm)查找参考图片,
// 返回缓冲区索引,未找到返回 -1。
// C: h264bsd_dpb.c 1133 行 FindDpbPic
func findDpbPic(dpb *DpbStorageT, picNum i32, isShortTerm u32) i32 {

	/* 变量 */
	var i u32 = 0
	var found u32 = HANTRO_FALSE

	if isShortTerm != 0 {
		for i < dpb.MaxRefFrames && found == HANTRO_FALSE {
			if dpb.Buffer[i].isShortTerm() &&
				dpb.Buffer[i].PicNum == picNum {
				found = HANTRO_TRUE
			} else {
				i++
			}
		}
	} else {
		for i < dpb.MaxRefFrames && found == HANTRO_FALSE {
			if dpb.Buffer[i].isLongTerm() &&
				dpb.Buffer[i].PicNum == picNum {
				found = HANTRO_TRUE
			} else {
				i++
			}
		}
	}

	if found != 0 {
		return i32(i)
	}
	return -1
}

// setPicNums 为缓冲区中的短期图片设置 picNum。图片编号基于帧号,而帧号按
// maxFrameNum 取模,故缓冲区中较旧图片的帧号可能大于 currFrameNum;此处把
// picNum 设置为当前帧最大、缓冲区短期帧依次递减的"距离"值,相当于把模运算
// 映射回普通算术。
// C: h264bsd_dpb.c 1190 行 SetPicNums
func setPicNums(dpb *DpbStorageT, currFrameNum u32) {

	/* 变量 */
	var i u32
	var frameNumWrap i32

	for i = 0; i < dpb.NumRefFrames; i++ {
		if dpb.Buffer[i].isShortTerm() {
			if dpb.Buffer[i].FrameNum > currFrameNum {
				frameNumWrap = i32(dpb.Buffer[i].FrameNum) - i32(dpb.MaxFrameNum)
			} else {
				frameNumWrap = i32(dpb.Buffer[i].FrameNum)
			}
			dpb.Buffer[i].PicNum = frameNumWrap
		}
	}
}

// H264bsdCheckGapsInFrameNum 检查 frame_num 的空洞并按需生成非存在(短期)
// 参考图片,仅对非 IDR 图片调用。流程:
//  1. gapsAllowed 为 0 时不允许空洞,直接返回;
//  2. frameNum 与上一参考帧号不连续时,从 prevRefFrameNum+1 起逐个把
//     "非存在"占位图经滑动窗口标记塞入 DPB(满了先输出)并排序,直到追上
//     frameNum;
//  3. 末槽位数据指针若已被送入输出缓冲,则与 tmp 记录的槽位交换,避免
//     h264bsdAllocateDpbImage 复用时覆盖待输出图片;
//  4. 参考图 frameNum 不得与上一参考帧号相同,否则返回 HANTRO_NOK。
//
// C: h264bsd_dpb.c 1245 行 h264bsdCheckGapsInFrameNum
func H264bsdCheckGapsInFrameNum(dpb *DpbStorageT, frameNum u32, isRefPic u32,
	gapsAllowed u32) u32 {

	/* 变量 */
	var unUsedShortTermFrameNum u32
	var tmp []u8

	dpb.NumOut = 0
	dpb.OutIndex = 0

	if gapsAllowed == 0 {
		return HANTRO_OK
	}

	if frameNum != dpb.PrevRefFrameNum &&
		frameNum != ((dpb.PrevRefFrameNum+1)%dpb.MaxFrameNum) {

		unUsedShortTermFrameNum = (dpb.PrevRefFrameNum + 1) % dpb.MaxFrameNum

		/* 记录末缓冲槽位的数据指针:若处理完后该槽位数据被送入输出缓冲,
		 * 当前图片不得覆盖它 */
		tmp = dpb.Buffer[dpb.DpbSize].Data
		for {
			setPicNums(dpb, unUsedShortTermFrameNum)

			if slidingWindowRefPicMarking(dpb) != HANTRO_OK {
				return HANTRO_NOK
			}

			/* 缓冲满则输出图片(C 无 _ASSERT_USED 分支:忽略返回值) */
			for dpb.Fullness >= dpb.DpbSize {
				outputPicture(dpb)
			}

			/* 加入列表末尾(C 断言末槽位空闲,已删) */
			dpb.Buffer[dpb.DpbSize].Status = NON_EXISTING
			dpb.Buffer[dpb.DpbSize].FrameNum = unUsedShortTermFrameNum
			dpb.Buffer[dpb.DpbSize].PicNum = i32(unUsedShortTermFrameNum)
			dpb.Buffer[dpb.DpbSize].PicOrderCnt = 0
			dpb.Buffer[dpb.DpbSize].ToBeDisplayed = HANTRO_FALSE
			dpb.Fullness++
			dpb.NumRefFrames++

			/* 排序缓冲区 */
			shellSort(dpb.Buffer, dpb.DpbSize+1)

			unUsedShortTermFrameNum = (unUsedShortTermFrameNum + 1) %
				dpb.MaxFrameNum

			/* C 的 do-while (unUsedShortTermFrameNum != frameNum) */
			if unUsedShortTermFrameNum == frameNum {
				break
			}
		}

		/* 有图片进入输出缓冲 -> 检查末槽位数据指针是否已在输出缓冲中
		 * (该槽位将被 h264bsdAllocateDpbImage 复用),是则与 tmp 交换 */
		if dpb.NumOut != 0 {
			var i u32

			for i = 0; i < dpb.NumOut; i++ {
				if dpbDataSame(dpb.OutBuf[i].Data, dpb.Buffer[dpb.DpbSize].Data) {
					/* 找到数据指针等于 tmp 的缓冲槽位并交换 */
					for i = 0; i < dpb.DpbSize; i++ {
						if dpbDataSame(dpb.Buffer[i].Data, tmp) {
							dpb.Buffer[i].Data =
								dpb.Buffer[dpb.DpbSize].Data
							dpb.Buffer[dpb.DpbSize].Data = tmp
							break
						}
					}
					/* C 断言内层找到了槽位(ASSERT,已删) */
					break
				}
			}
		}
	} else if isRefPic != 0 && frameNum == dpb.PrevRefFrameNum {
		/* 参考图片的 frameNum 不得与上一参考图片相同,否则缓冲区访问
		 * 无法唯一确定 */
		return HANTRO_NOK
	}

	/* 保存当前 frame_num;非参考图时记为最后一个非存在帧的帧号 */
	if isRefPic != 0 {
		dpb.PrevRefFrameNum = frameNum
	} else if frameNum != dpb.PrevRefFrameNum {
		dpb.PrevRefFrameNum =
			(frameNum + dpb.MaxFrameNum - 1) % dpb.MaxFrameNum
	}

	return HANTRO_OK
}

// findSmallestPicOrderCnt 找出缓冲区中图片顺序计数最小(即下一张显示顺序
// 图片)的图片,无待显示图片时返回 nil。
// C: h264bsd_dpb.c 1381 行 FindSmallestPicOrderCnt
func findSmallestPicOrderCnt(dpb *DpbStorageT) *DpbPictureT {

	/* 变量 */
	var i u32
	var picOrderCnt i32
	var tmp *DpbPictureT

	picOrderCnt = 0x7FFFFFFF
	tmp = nil

	for i = 0; i <= dpb.DpbSize; i++ {
		if dpb.Buffer[i].ToBeDisplayed != 0 &&
			(dpb.Buffer[i].PicOrderCnt < picOrderCnt) {
			tmp = &dpb.Buffer[i]
			picOrderCnt = dpb.Buffer[i].PicOrderCnt
		}
	}

	return tmp
}

// outputPicture 把下一张显示顺序图片放入输出缓冲,无图可显示时返回
// HANTRO_NOK。
// C: h264bsd_dpb.c 1424 行 OutputPicture
func outputPicture(dpb *DpbStorageT) u32 {

	/* 变量 */
	var tmp *DpbPictureT

	if dpb.NoReordering != 0 {
		return HANTRO_NOK
	}

	tmp = findSmallestPicOrderCnt(dpb)

	/* 无待显示图片 */
	if tmp == nil {
		return HANTRO_NOK
	}

	dpb.OutBuf[dpb.NumOut].Data = tmp.Data
	dpb.OutBuf[dpb.NumOut].IsIdr = tmp.IsIdr
	dpb.OutBuf[dpb.NumOut].PicId = tmp.PicId
	dpb.OutBuf[dpb.NumOut].NumErrMbs = tmp.NumErrMbs
	dpb.NumOut++

	tmp.ToBeDisplayed = HANTRO_FALSE
	if !tmp.isReference() {
		dpb.Fullness--
	}

	return HANTRO_OK
}

// H264bsdDpbOutputPicture 从输出缓冲中取下一张显示顺序图片,无图可显示时
// 返回 nil。
// C: h264bsd_dpb.c 1473 行 h264bsdDpbOutputPicture
func H264bsdDpbOutputPicture(dpb *DpbStorageT) *DpbOutPictureT {

	if dpb.OutIndex < dpb.NumOut {
		pOut := &dpb.OutBuf[dpb.OutIndex]
		dpb.OutIndex++
		return pOut
	}
	return nil
}

// H264bsdFlushDpb 冲刷 DPB,把所有待显示图片放入输出缓冲;应在码流结束时
// 调用,以取得为显示重排而缓冲的图片。缓冲未分配时不做任何事。
// C: h264bsd_dpb.c 1501 行 h264bsdFlushDpb
func H264bsdFlushDpb(dpb *DpbStorageT) {

	/* 缓冲未预留时不做任何事 */
	if dpb.Buffer != nil {
		dpb.Flushed = 1
		/* 输出全部图片 */
		for outputPicture(dpb) == HANTRO_OK {
		}
	}
}

// H264bsdFreeDpb 释放 DPB 占用的内存。Go 由 GC 接管,此处仅断开引用
// (C 的 FREE 为 free + 置 NULL)。
// C: h264bsd_dpb.c 1524 行 h264bsdFreeDpb
func H264bsdFreeDpb(dpb *DpbStorageT) {

	/* 变量 */
	var i u32

	if dpb.Buffer != nil {
		for i = 0; i < dpb.DpbSize+1; i++ {
			dpb.Buffer[i].PAllocatedData = nil
		}
	}
	dpb.Buffer = nil
	dpb.List = nil
	dpb.OutBuf = nil
}

// shellSort 按显示/参考顺序对缓冲区图片排序,实现 Shell 增量排序法
// (参见 "Numerical Recipes in C")。
// C: h264bsd_dpb.c 1559 行 ShellSort
func shellSort(pPic []DpbPictureT, num u32) {

	var i, j u32
	var step u32
	var tmpPic DpbPictureT

	step = 7

	for step != 0 {
		for i = step; i < num; i++ {
			tmpPic = pPic[i]
			j = i
			for j >= step && comparePictures(&pPic[j-step], &tmpPic) > 0 {
				pPic[j] = pPic[j-step]
				j -= step
			}
			pPic[j] = tmpPic
		}
		step >>= 1
	}
}
