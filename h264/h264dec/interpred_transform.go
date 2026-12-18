// Ported from h264bsd (Android Open Source Project, Apache 2.0) via oneam/h264bsd。
// 本文件对应 C 文件:h264bsd_inter_prediction.c(h264bsd_inter_prediction.h)、
// h264bsd_transform.c(h264bsd_transform.h)。
//
// 条件编译说明:取默认构建路径(H264DEC_OMXDL 不启用),
// h264bsdInterPrediction 翻译 C 361-482 行的 #else 分支。
package h264dec

// ---------------------------------------------------------------------------
// 本模块局部类型
// ---------------------------------------------------------------------------

// InterNeighbourT 帧间预测邻居信息:可用性、参考索引与运动向量
// (C: h264bsd_inter_prediction.c 57-62 行 interNeighbour_t)。
type InterNeighbourT struct {
	Available u32 // 邻居是否可用(HANTRO_TRUE/HANTRO_FALSE)
	RefIndex  u32 // 邻居参考索引,不可用时置 0xFFFFFFFF
	Mv        MvT // 邻居运动向量
}

// ---------------------------------------------------------------------------
// 模块常量表
// ---------------------------------------------------------------------------

// N_A_SUB_PART 8x8 分区 A(左)邻居定位表,[mbPartIdx][subMbPartMode][subMbPartIdx]
// (C: h264bsd_inter_prediction.c 84-103 行 N_A_SUB_PART)。
var N_A_SUB_PART = [4][4][4]NeighbourT{
	{{{MB_A, 5}, {MB_NA, 0}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_A, 5}, {MB_A, 7}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_A, 5}, {MB_CURR, 0}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_A, 5}, {MB_CURR, 0}, {MB_A, 7}, {MB_CURR, 2}}},

	{{{MB_CURR, 1}, {MB_NA, 0}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_CURR, 1}, {MB_CURR, 3}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_CURR, 1}, {MB_CURR, 4}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_CURR, 1}, {MB_CURR, 4}, {MB_CURR, 3}, {MB_CURR, 6}}},

	{{{MB_A, 13}, {MB_NA, 0}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_A, 13}, {MB_A, 15}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_A, 13}, {MB_CURR, 8}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_A, 13}, {MB_CURR, 8}, {MB_A, 15}, {MB_CURR, 10}}},

	{{{MB_CURR, 9}, {MB_NA, 0}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_CURR, 9}, {MB_CURR, 11}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_CURR, 9}, {MB_CURR, 12}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_CURR, 9}, {MB_CURR, 12}, {MB_CURR, 11}, {MB_CURR, 14}}}}

// N_B_SUB_PART 8x8 分区 B(上)邻居定位表
// (C: h264bsd_inter_prediction.c 105-124 行 N_B_SUB_PART)。
var N_B_SUB_PART = [4][4][4]NeighbourT{
	{{{MB_B, 10}, {MB_NA, 0}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_B, 10}, {MB_CURR, 0}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_B, 10}, {MB_B, 11}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_B, 10}, {MB_B, 11}, {MB_CURR, 0}, {MB_CURR, 1}}},

	{{{MB_B, 14}, {MB_NA, 0}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_B, 14}, {MB_CURR, 4}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_B, 14}, {MB_B, 15}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_B, 14}, {MB_B, 15}, {MB_CURR, 4}, {MB_CURR, 5}}},

	{{{MB_CURR, 2}, {MB_NA, 0}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_CURR, 2}, {MB_CURR, 8}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_CURR, 2}, {MB_CURR, 3}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_CURR, 2}, {MB_CURR, 3}, {MB_CURR, 8}, {MB_CURR, 9}}},

	{{{MB_CURR, 6}, {MB_NA, 0}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_CURR, 6}, {MB_CURR, 12}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_CURR, 6}, {MB_CURR, 7}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_CURR, 6}, {MB_CURR, 7}, {MB_CURR, 12}, {MB_CURR, 13}}}}

// N_C_SUB_PART 8x8 分区 C(右上)邻居定位表
// (C: h264bsd_inter_prediction.c 126-145 行 N_C_SUB_PART)。
var N_C_SUB_PART = [4][4][4]NeighbourT{
	{{{MB_B, 14}, {MB_NA, 0}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_B, 14}, {MB_NA, 4}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_B, 11}, {MB_B, 14}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_B, 11}, {MB_B, 14}, {MB_CURR, 1}, {MB_NA, 4}}},

	{{{MB_C, 10}, {MB_NA, 0}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_C, 10}, {MB_NA, 0}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_B, 15}, {MB_C, 10}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_B, 15}, {MB_C, 10}, {MB_CURR, 5}, {MB_NA, 0}}},

	{{{MB_CURR, 6}, {MB_NA, 0}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_CURR, 6}, {MB_NA, 12}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_CURR, 3}, {MB_CURR, 6}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_CURR, 3}, {MB_CURR, 6}, {MB_CURR, 9}, {MB_NA, 12}}},

	{{{MB_NA, 2}, {MB_NA, 0}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_NA, 2}, {MB_NA, 8}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_CURR, 7}, {MB_NA, 2}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_CURR, 7}, {MB_NA, 2}, {MB_CURR, 13}, {MB_NA, 8}}}}

// N_D_SUB_PART 8x8 分区 D(左上)邻居定位表
// (C: h264bsd_inter_prediction.c 147-166 行 N_D_SUB_PART)。
var N_D_SUB_PART = [4][4][4]NeighbourT{
	{{{MB_D, 15}, {MB_NA, 0}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_D, 15}, {MB_A, 5}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_D, 15}, {MB_B, 10}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_D, 15}, {MB_B, 10}, {MB_A, 5}, {MB_CURR, 0}}},

	{{{MB_B, 11}, {MB_NA, 0}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_B, 11}, {MB_CURR, 1}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_B, 11}, {MB_B, 14}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_B, 11}, {MB_B, 14}, {MB_CURR, 1}, {MB_CURR, 4}}},

	{{{MB_A, 7}, {MB_NA, 0}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_A, 7}, {MB_A, 13}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_A, 7}, {MB_CURR, 2}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_A, 7}, {MB_CURR, 2}, {MB_A, 13}, {MB_CURR, 8}}},

	{{{MB_CURR, 3}, {MB_NA, 0}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_CURR, 3}, {MB_CURR, 9}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_CURR, 3}, {MB_CURR, 6}, {MB_NA, 0}, {MB_NA, 0}},
		{{MB_CURR, 3}, {MB_CURR, 6}, {MB_CURR, 9}, {MB_CURR, 12}}}}

// ---------------------------------------------------------------------------
// 反变换常量表(C: h264bsd_transform.c)
// ---------------------------------------------------------------------------

// levelScale LevelScale 反量化缩放表,[qp%6][0..2]
// (C: h264bsd_transform.c 58-59 行 levelScale)。
var levelScale = [6][3]i32{
	{10, 13, 16}, {11, 14, 18}, {13, 16, 20}, {14, 18, 23}, {16, 20, 25}, {18, 23, 29}}

// qpMod6 qp%6 查询表,下标即 qp(C: h264bsd_transform.c 62-63 行 qpMod6)。
var qpMod6 = [52]u8{0, 1, 2, 3, 4, 5, 0, 1, 2, 3, 4, 5, 0, 1, 2, 3, 4, 5, 0, 1, 2, 3, 4, 5,
	0, 1, 2, 3, 4, 5, 0, 1, 2, 3, 4, 5, 0, 1, 2, 3, 4, 5, 0, 1, 2, 3, 4, 5, 0, 1, 2, 3}

// qpDiv6 qp/6 查询表,下标即 qp(C: h264bsd_transform.c 66-67 行 qpDiv6)。
var qpDiv6 = [52]u8{0, 0, 0, 0, 0, 0, 1, 1, 1, 1, 1, 1, 2, 2, 2, 2, 2, 2, 3, 3, 3, 3, 3, 3,
	4, 4, 4, 4, 4, 4, 5, 5, 5, 5, 5, 5, 6, 6, 6, 6, 6, 6, 7, 7, 7, 7, 7, 7, 8, 8, 8, 8}

// ---------------------------------------------------------------------------
// 帧间预测(C: h264bsd_inter_prediction.c)
// ---------------------------------------------------------------------------

// H264bsdInterPrediction 处理一个帧间宏块:完成运动向量预测并重建预测宏块,
// 将最终宏块(预测 + 残差)写入输出图像 currImage
// (C: h264bsd_inter_prediction.c 361-482 行 h264bsdInterPrediction,
// 非 H264DEC_OMXDL 分支)。
//
// 参数含义:data 为预测宏块输出缓冲区(16x16 亮度采样);
// 返回 HANTRO_OK 成功,HANTRO_NOK 运动向预测出错。
func H264bsdInterPrediction(pMb *MbStorageT, pMbLayer *MacroblockLayerT,
	dpb *DpbStorageT, mbNum u32, currImage *ImageT, data []u8) u32 {

	// 变量(C: 367-371 行)
	var i u32
	var x, y u32
	var row, col u32
	var subPartMode SubMbPartModeE
	var refImage ImageT

	// 已删除 ASSERT 检查:pMb 非空、h264bsdMbPartPredMode(pMb->mbType) ==
	// PRED_MODE_INTER、pMbLayer 非空(C: 375-377 行)

	row = mbNum / currImage.Width
	col = mbNum - row*currImage.Width
	row *= 16
	col *= 16

	refImage.Width = currImage.Width
	refImage.Height = currImage.Height

	switch pMb.MbType {
	case P_Skip, P_L0_16x16:
		if mvPrediction16x16(pMb, &pMbLayer.MbPred, dpb) != HANTRO_OK {
			return HANTRO_NOK
		}
		refImage.Data = pMb.RefAddr[0]
		H264bsdPredictSamples(data, &pMb.Mv[0], &refImage, col, row, 0, 0,
			16, 16)

	case P_L0_L0_16x8:
		if mvPrediction16x8(pMb, &pMbLayer.MbPred, dpb) != HANTRO_OK {
			return HANTRO_NOK
		}
		refImage.Data = pMb.RefAddr[0]
		H264bsdPredictSamples(data, &pMb.Mv[0], &refImage, col, row, 0, 0,
			16, 8)
		refImage.Data = pMb.RefAddr[2]
		H264bsdPredictSamples(data, &pMb.Mv[8], &refImage, col, row, 0, 8,
			16, 8)

	case P_L0_L0_8x16:
		if mvPrediction8x16(pMb, &pMbLayer.MbPred, dpb) != HANTRO_OK {
			return HANTRO_NOK
		}
		refImage.Data = pMb.RefAddr[0]
		H264bsdPredictSamples(data, &pMb.Mv[0], &refImage, col, row, 0, 0,
			8, 16)
		refImage.Data = pMb.RefAddr[1]
		H264bsdPredictSamples(data, &pMb.Mv[4], &refImage, col, row, 8, 0,
			8, 16)

	default: /* P_8x8 和 P_8x8ref0 */
		if mvPrediction8x8(pMb, &pMbLayer.SubMbPred, dpb) != HANTRO_OK {
			return HANTRO_NOK
		}
		for i = 0; i < 4; i++ {
			refImage.Data = pMb.RefAddr[i]
			subPartMode = H264bsdSubMbPartMode(pMbLayer.SubMbPred.SubMbType[i])
			if i&0x1 != 0 {
				x = 8
			} else {
				x = 0
			}
			if i < 2 {
				y = 0
			} else {
				y = 8
			}
			switch subPartMode {
			case MB_SP_8x8:
				H264bsdPredictSamples(data, &pMb.Mv[4*i], &refImage,
					col, row, x, y, 8, 8)

			case MB_SP_8x4:
				H264bsdPredictSamples(data, &pMb.Mv[4*i], &refImage,
					col, row, x, y, 8, 4)
				H264bsdPredictSamples(data, &pMb.Mv[4*i+2], &refImage,
					col, row, x, y+4, 8, 4)

			case MB_SP_4x8:
				H264bsdPredictSamples(data, &pMb.Mv[4*i], &refImage,
					col, row, x, y, 4, 8)
				H264bsdPredictSamples(data, &pMb.Mv[4*i+1], &refImage,
					col, row, x+4, y, 4, 8)

			default:
				H264bsdPredictSamples(data, &pMb.Mv[4*i], &refImage,
					col, row, x, y, 4, 4)
				H264bsdPredictSamples(data, &pMb.Mv[4*i+1], &refImage,
					col, row, x+4, y, 4, 4)
				H264bsdPredictSamples(data, &pMb.Mv[4*i+2], &refImage,
					col, row, x, y+4, 4, 4)
				H264bsdPredictSamples(data, &pMb.Mv[4*i+3], &refImage,
					col, row, x+4, y+4, 4, 4)
			}
		}
	}

	/* 若 decoded 标志 > 1,说明该 MB 已成功解码并写入输出,不再重复写 */
	if pMb.Decoded > 1 {
		return HANTRO_OK
	}

	if pMb.MbType != P_Skip {
		H264bsdWriteOutputBlocks(currImage, mbNum, data,
			pMbLayer.Residual.Level[:])
	} else {
		H264bsdWriteMacroblock(currImage, data)
	}

	return HANTRO_OK
}

// mvPrediction16x16 16x16 分区模式的运动向量预测
// (C: h264bsd_inter_prediction.c 494-567 行 MvPrediction16x16,static)。
func mvPrediction16x16(pMb *MbStorageT, mbPred *MbPredT, dpb *DpbStorageT) u32 {

	var mv MvT
	var mvPred MvT
	var a [3]InterNeighbourT /* A, B, C */
	var refIndex u32
	var tmp []u8

	refIndex = mbPred.RefIdxL0[0]

	getInterNeighbour(pMb.SliceId, pMb.MbA, &a[0], 5)
	getInterNeighbour(pMb.SliceId, pMb.MbB, &a[1], 10)
	// C: 通过 (u32*)(&a[0].mv)/(u32*)(&a[1].mv) 强转仅检测 MV 两个 16 位
	// 分量是否同时为零;Go 无别名访问,语义等价改写为 Hor == 0 && Ver == 0。
	if pMb.MbType == P_Skip &&
		(a[0].Available == 0 || a[1].Available == 0 ||
			(a[0].RefIndex == 0 && a[0].Mv.Hor == 0 && a[0].Mv.Ver == 0) ||
			(a[1].RefIndex == 0 && a[1].Mv.Hor == 0 && a[1].Mv.Ver == 0)) {
		mv.Hor = 0
		mv.Ver = 0
	} else {
		mv = mbPred.MvdL0[0]
		getInterNeighbour(pMb.SliceId, pMb.MbC, &a[2], 10)
		if a[2].Available == 0 {
			getInterNeighbour(pMb.SliceId, pMb.MbD, &a[2], 15)
		}

		getPredictionMv(&mvPred, a[:], refIndex)

		mv.Hor += mvPred.Hor
		mv.Ver += mvPred.Ver

		/* 水平运动向量范围 [-2048, 2047.75] */
		if u32(i32(mv.Hor)+8192) >= 16384 {
			return HANTRO_NOK
		}

		/* 垂直运动向量范围 [-512, 511.75](低 level 更小) */
		if u32(i32(mv.Ver)+2048) >= 4096 {
			return HANTRO_NOK
		}
	}

	tmp = H264bsdGetRefPicData(dpb, refIndex)
	if tmp == nil {
		return HANTRO_NOK
	}

	/* C: pMb->mv[0] = ... = pMb->mv[15] = mv 链式赋值 */
	pMb.Mv[0] = mv
	pMb.Mv[1] = mv
	pMb.Mv[2] = mv
	pMb.Mv[3] = mv
	pMb.Mv[4] = mv
	pMb.Mv[5] = mv
	pMb.Mv[6] = mv
	pMb.Mv[7] = mv
	pMb.Mv[8] = mv
	pMb.Mv[9] = mv
	pMb.Mv[10] = mv
	pMb.Mv[11] = mv
	pMb.Mv[12] = mv
	pMb.Mv[13] = mv
	pMb.Mv[14] = mv
	pMb.Mv[15] = mv

	pMb.RefPic[0] = refIndex
	pMb.RefPic[1] = refIndex
	pMb.RefPic[2] = refIndex
	pMb.RefPic[3] = refIndex
	pMb.RefAddr[0] = tmp
	pMb.RefAddr[1] = tmp
	pMb.RefAddr[2] = tmp
	pMb.RefAddr[3] = tmp

	return HANTRO_OK

}

// mvPrediction16x8 16x8 分区模式的运动向量预测
// (C: h264bsd_inter_prediction.c 578-674 行 MvPrediction16x8,static)。
func mvPrediction16x8(pMb *MbStorageT, mbPred *MbPredT, dpb *DpbStorageT) u32 {

	var mv MvT
	var mvPred MvT
	var a [3]InterNeighbourT /* A, B, C */
	var refIndex u32
	var tmp []u8

	mv = mbPred.MvdL0[0]
	refIndex = mbPred.RefIdxL0[0]

	getInterNeighbour(pMb.SliceId, pMb.MbB, &a[1], 10)

	if a[1].RefIndex == refIndex {
		mvPred = a[1].Mv
	} else {
		getInterNeighbour(pMb.SliceId, pMb.MbA, &a[0], 5)
		getInterNeighbour(pMb.SliceId, pMb.MbC, &a[2], 10)
		if a[2].Available == 0 {
			getInterNeighbour(pMb.SliceId, pMb.MbD, &a[2], 15)
		}

		getPredictionMv(&mvPred, a[:], refIndex)

	}
	mv.Hor += mvPred.Hor
	mv.Ver += mvPred.Ver

	/* 水平运动向量范围 [-2048, 2047.75] */
	if u32(i32(mv.Hor)+8192) >= 16384 {
		return HANTRO_NOK
	}

	/* 垂直运动向量范围 [-512, 511.75](低 level 更小) */
	if u32(i32(mv.Ver)+2048) >= 4096 {
		return HANTRO_NOK
	}

	tmp = H264bsdGetRefPicData(dpb, refIndex)
	if tmp == nil {
		return HANTRO_NOK
	}

	/* C: pMb->mv[0] = ... = pMb->mv[7] = mv 链式赋值 */
	pMb.Mv[0] = mv
	pMb.Mv[1] = mv
	pMb.Mv[2] = mv
	pMb.Mv[3] = mv
	pMb.Mv[4] = mv
	pMb.Mv[5] = mv
	pMb.Mv[6] = mv
	pMb.Mv[7] = mv
	pMb.RefPic[0] = refIndex
	pMb.RefPic[1] = refIndex
	pMb.RefAddr[0] = tmp
	pMb.RefAddr[1] = tmp

	mv = mbPred.MvdL0[1]
	refIndex = mbPred.RefIdxL0[1]

	getInterNeighbour(pMb.SliceId, pMb.MbA, &a[0], 13)
	if a[0].RefIndex == refIndex {
		mvPred = a[0].Mv
	} else {
		a[1].Available = HANTRO_TRUE
		a[1].RefIndex = pMb.RefPic[0]
		a[1].Mv = pMb.Mv[0]

		/* c 不可用 */
		getInterNeighbour(pMb.SliceId, pMb.MbA, &a[2], 7)

		getPredictionMv(&mvPred, a[:], refIndex)

	}
	mv.Hor += mvPred.Hor
	mv.Ver += mvPred.Ver

	/* 水平运动向量范围 [-2048, 2047.75] */
	if u32(i32(mv.Hor)+8192) >= 16384 {
		return HANTRO_NOK
	}

	/* 垂直运动向量范围 [-512, 511.75](低 level 更小) */
	if u32(i32(mv.Ver)+2048) >= 4096 {
		return HANTRO_NOK
	}

	tmp = H264bsdGetRefPicData(dpb, refIndex)
	if tmp == nil {
		return HANTRO_NOK
	}

	/* C: pMb->mv[8] = ... = pMb->mv[15] = mv 链式赋值 */
	pMb.Mv[8] = mv
	pMb.Mv[9] = mv
	pMb.Mv[10] = mv
	pMb.Mv[11] = mv
	pMb.Mv[12] = mv
	pMb.Mv[13] = mv
	pMb.Mv[14] = mv
	pMb.Mv[15] = mv
	pMb.RefPic[2] = refIndex
	pMb.RefPic[3] = refIndex
	pMb.RefAddr[2] = tmp
	pMb.RefAddr[3] = tmp

	return HANTRO_OK

}

// mvPrediction8x16 8x16 分区模式的运动向量预测
// (C: h264bsd_inter_prediction.c 685-784 行 MvPrediction8x16,static)。
func mvPrediction8x16(pMb *MbStorageT, mbPred *MbPredT, dpb *DpbStorageT) u32 {

	var mv MvT
	var mvPred MvT
	var a [3]InterNeighbourT /* A, B, C */
	var refIndex u32
	var tmp []u8

	mv = mbPred.MvdL0[0]
	refIndex = mbPred.RefIdxL0[0]

	getInterNeighbour(pMb.SliceId, pMb.MbA, &a[0], 5)

	if a[0].RefIndex == refIndex {
		mvPred = a[0].Mv
	} else {
		getInterNeighbour(pMb.SliceId, pMb.MbB, &a[1], 10)
		getInterNeighbour(pMb.SliceId, pMb.MbB, &a[2], 14)
		if a[2].Available == 0 {
			getInterNeighbour(pMb.SliceId, pMb.MbD, &a[2], 15)
		}

		getPredictionMv(&mvPred, a[:], refIndex)

	}
	mv.Hor += mvPred.Hor
	mv.Ver += mvPred.Ver

	/* 水平运动向量范围 [-2048, 2047.75] */
	if u32(i32(mv.Hor)+8192) >= 16384 {
		return HANTRO_NOK
	}

	/* 垂直运动向量范围 [-512, 511.75](低 level 更小) */
	if u32(i32(mv.Ver)+2048) >= 4096 {
		return HANTRO_NOK
	}

	tmp = H264bsdGetRefPicData(dpb, refIndex)
	if tmp == nil {
		return HANTRO_NOK
	}

	/* C: pMb->mv[0..3] 与 pMb->mv[8..11] = mv 链式赋值 */
	pMb.Mv[0] = mv
	pMb.Mv[1] = mv
	pMb.Mv[2] = mv
	pMb.Mv[3] = mv
	pMb.Mv[8] = mv
	pMb.Mv[9] = mv
	pMb.Mv[10] = mv
	pMb.Mv[11] = mv
	pMb.RefPic[0] = refIndex
	pMb.RefPic[2] = refIndex
	pMb.RefAddr[0] = tmp
	pMb.RefAddr[2] = tmp

	mv = mbPred.MvdL0[1]
	refIndex = mbPred.RefIdxL0[1]

	getInterNeighbour(pMb.SliceId, pMb.MbC, &a[2], 10)
	if a[2].Available == 0 {
		getInterNeighbour(pMb.SliceId, pMb.MbB, &a[2], 11)
	}
	if a[2].RefIndex == refIndex {
		mvPred = a[2].Mv
	} else {
		a[0].Available = HANTRO_TRUE
		a[0].RefIndex = pMb.RefPic[0]
		a[0].Mv = pMb.Mv[0]

		getInterNeighbour(pMb.SliceId, pMb.MbB, &a[1], 14)

		getPredictionMv(&mvPred, a[:], refIndex)

	}
	mv.Hor += mvPred.Hor
	mv.Ver += mvPred.Ver

	/* 水平运动向量范围 [-2048, 2047.75] */
	if u32(i32(mv.Hor)+8192) >= 16384 {
		return HANTRO_NOK
	}

	/* 垂直运动向量范围 [-512, 511.75](低 level 更小) */
	if u32(i32(mv.Ver)+2048) >= 4096 {
		return HANTRO_NOK
	}

	tmp = H264bsdGetRefPicData(dpb, refIndex)
	if tmp == nil {
		return HANTRO_NOK
	}

	/* C: pMb->mv[4..7] 与 pMb->mv[12..15] = mv 链式赋值 */
	pMb.Mv[4] = mv
	pMb.Mv[5] = mv
	pMb.Mv[6] = mv
	pMb.Mv[7] = mv
	pMb.Mv[12] = mv
	pMb.Mv[13] = mv
	pMb.Mv[14] = mv
	pMb.Mv[15] = mv
	pMb.RefPic[1] = refIndex
	pMb.RefPic[3] = refIndex
	pMb.RefAddr[1] = tmp
	pMb.RefAddr[3] = tmp

	return HANTRO_OK

}

// mvPrediction8x8 8x8 分区模式的运动向量预测
// (C: h264bsd_inter_prediction.c 795-821 行 MvPrediction8x8,static)。
func mvPrediction8x8(pMb *MbStorageT, subMbPred *SubMbPredT, dpb *DpbStorageT) u32 {

	var i, j u32
	var numSubMbPart u32

	for i = 0; i < 4; i++ {
		numSubMbPart = H264bsdNumSubMbPart(subMbPred.SubMbType[i])
		pMb.RefPic[i] = subMbPred.RefIdxL0[i]
		pMb.RefAddr[i] = H264bsdGetRefPicData(dpb, subMbPred.RefIdxL0[i])
		if pMb.RefAddr[i] == nil {
			return HANTRO_NOK
		}
		for j = 0; j < numSubMbPart; j++ {
			if mvPrediction(pMb, subMbPred, i, j) != HANTRO_OK {
				return HANTRO_NOK
			}
		}
	}

	return HANTRO_OK

}

// mvPrediction 对单个子分区执行运动向量预测
// (C: h264bsd_inter_prediction.c 832-909 行 MvPrediction,static)。
func mvPrediction(pMb *MbStorageT, subMbPred *SubMbPredT, mbPartIdx u32,
	subMbPartIdx u32) u32 {

	var mv, mvPred MvT
	var refIndex u32
	var subMbPartMode SubMbPartModeE
	var n *NeighbourT
	var nMb *MbStorageT
	var a [3]InterNeighbourT /* A, B, C */

	mv = subMbPred.MvdL0[mbPartIdx][subMbPartIdx]
	subMbPartMode = H264bsdSubMbPartMode(subMbPred.SubMbType[mbPartIdx])
	refIndex = subMbPred.RefIdxL0[mbPartIdx]

	n = &N_A_SUB_PART[mbPartIdx][subMbPartMode][subMbPartIdx]
	nMb = H264bsdGetNeighbourMb(pMb, n.Mb)
	getInterNeighbour(pMb.SliceId, nMb, &a[0], u32(n.Index))

	n = &N_B_SUB_PART[mbPartIdx][subMbPartMode][subMbPartIdx]
	nMb = H264bsdGetNeighbourMb(pMb, n.Mb)
	getInterNeighbour(pMb.SliceId, nMb, &a[1], u32(n.Index))

	n = &N_C_SUB_PART[mbPartIdx][subMbPartMode][subMbPartIdx]
	nMb = H264bsdGetNeighbourMb(pMb, n.Mb)
	getInterNeighbour(pMb.SliceId, nMb, &a[2], u32(n.Index))

	if a[2].Available == 0 {
		n = &N_D_SUB_PART[mbPartIdx][subMbPartMode][subMbPartIdx]
		nMb = H264bsdGetNeighbourMb(pMb, n.Mb)
		getInterNeighbour(pMb.SliceId, nMb, &a[2], u32(n.Index))
	}

	getPredictionMv(&mvPred, a[:], refIndex)

	mv.Hor += mvPred.Hor
	mv.Ver += mvPred.Ver

	/* 水平运动向量范围 [-2048, 2047.75] */
	if u32(i32(mv.Hor)+8192) >= 16384 {
		return HANTRO_NOK
	}

	/* 垂直运动向量范围 [-512, 511.75](低 level 更小) */
	if u32(i32(mv.Ver)+2048) >= 4096 {
		return HANTRO_NOK
	}

	switch subMbPartMode {
	case MB_SP_8x8:
		pMb.Mv[4*mbPartIdx] = mv
		pMb.Mv[4*mbPartIdx+1] = mv
		pMb.Mv[4*mbPartIdx+2] = mv
		pMb.Mv[4*mbPartIdx+3] = mv

	case MB_SP_8x4:
		pMb.Mv[4*mbPartIdx+2*subMbPartIdx] = mv
		pMb.Mv[4*mbPartIdx+2*subMbPartIdx+1] = mv

	case MB_SP_4x8:
		pMb.Mv[4*mbPartIdx+subMbPartIdx] = mv
		pMb.Mv[4*mbPartIdx+subMbPartIdx+2] = mv

	case MB_SP_4x4:
		pMb.Mv[4*mbPartIdx+subMbPartIdx] = mv
	}

	return HANTRO_OK

}

// medianFilter 运动向预测的中值滤波
// (C: h264bsd_inter_prediction.c 920-952 行 MedianFilter,static)。
func medianFilter(a i32, b i32, c i32) i32 {

	var max, min, med i32

	max = a
	min = a
	med = a
	if b > max {
		max = b
	} else if b < min {
		min = b
	}
	if c > max {
		med = max
	} else if c < min {
		med = min
	} else {
		med = c
	}

	return med
}

// getInterNeighbour 获取邻居的可用性、参考索引与运动向量
// (C: h264bsd_inter_prediction.c 963-988 行 GetInterNeighbour,static)。
// nMb 为邻居宏块(可为 nil,表示该方位不存在)。
func getInterNeighbour(sliceId u32, nMb *MbStorageT,
	n *InterNeighbourT, index u32) {

	n.Available = HANTRO_FALSE
	n.RefIndex = 0xFFFFFFFF
	n.Mv.Hor = 0
	n.Mv.Ver = 0

	if nMb != nil && sliceId == nMb.SliceId {
		var tmp u32
		var tmpMv MvT

		tmp = nMb.MbType
		n.Available = HANTRO_TRUE
		/* MbPartPredMode 内联展开:mbType <= P_8x8ref0 即帧间宏块 */
		if tmp <= P_8x8ref0 {
			tmpMv = nMb.Mv[index]
			tmp = nMb.RefPic[index>>2]
			n.RefIndex = tmp
			n.Mv = tmpMv
		}
	}

}

// getPredictionMv 根据邻居 A、B、C 计算运动向量预测值
// (C: h264bsd_inter_prediction.c 999-1026 行 GetPredictionMv,static)。
func getPredictionMv(mv *MvT, a []InterNeighbourT, refIndex u32) {

	if a[1].Available != 0 || a[2].Available != 0 || a[0].Available == 0 {
		var isA, isB, isC u32
		if a[0].RefIndex == refIndex {
			isA = HANTRO_TRUE
		} else {
			isA = HANTRO_FALSE
		}
		if a[1].RefIndex == refIndex {
			isB = HANTRO_TRUE
		} else {
			isB = HANTRO_FALSE
		}
		if a[2].RefIndex == refIndex {
			isC = HANTRO_TRUE
		} else {
			isC = HANTRO_FALSE
		}

		if (isA + isB + isC) != 1 {
			// C: (i16)MedianFilter(...) 显式截断为 16 位
			mv.Hor = i16(medianFilter(i32(a[0].Mv.Hor), i32(a[1].Mv.Hor), i32(a[2].Mv.Hor)))
			mv.Ver = i16(medianFilter(i32(a[0].Mv.Ver), i32(a[1].Mv.Ver), i32(a[2].Mv.Ver)))
		} else if isA != 0 {
			*mv = a[0].Mv
		} else if isB != 0 {
			*mv = a[1].Mv
		} else {
			*mv = a[2].Mv
		}
	} else {
		*mv = a[0].Mv
	}

}

// ---------------------------------------------------------------------------
// 反变换(C: h264bsd_transform.c)
// ---------------------------------------------------------------------------

// H264bsdProcessBlock 对一个亮度或色度残差块执行反 zig-zag 扫描、反量化与
// 反变换(C: h264bsd_transform.c 97-234 行 h264bsdProcessBlock)。
//
// 参数含义:data 为 16 元素系数块,处理结果原地写回;skip 非零时跳过
// data[0](DC 系数另行处理);coeffMap 低 16 位指示非零系数位置,
// bit 0 对应系数 0,bit 1 对应系数 1,依此类推。
// 返回 HANTRO_OK 成功,HANTRO_NOK 处理结果超出有效范围 [-512, 511]。
func H264bsdProcessBlock(data []i32, qp u32, skip u32, coeffMap u32) u32 {

	var tmp0, tmp1, tmp2, tmp3 i32
	var d1, d2, d3 i32
	var row, col u32
	var qpDiv u32
	var ptr []i32

	qpDiv = u32(qpDiv6[qp])
	tmp1 = levelScale[qpMod6[qp]][0] << qpDiv
	tmp2 = levelScale[qpMod6[qp]][1] << qpDiv
	tmp3 = levelScale[qpMod6[qp]][2] << qpDiv

	if skip == 0 {
		data[0] = data[0] * tmp1
	}

	/* 行 1、2、3 至少有一行含非零系数;掩码已考虑扫描顺序 */
	if coeffMap&0xFF9C != 0 {
		/* zig-zag 扫描还原与反量化 */
		d1 = data[1]
		d2 = data[14]
		d3 = data[15]
		data[1] = d1 * tmp2
		data[14] = d2 * tmp2
		data[15] = d3 * tmp3

		d1 = data[2]
		d2 = data[5]
		d3 = data[4]
		data[4] = d1 * tmp2
		data[2] = d2 * tmp1
		data[5] = d3 * tmp3

		d1 = data[8]
		d2 = data[3]
		d3 = data[6]
		tmp0 = d1 * tmp2
		data[8] = d2 * tmp1
		data[3] = d3 * tmp2
		d1 = data[7]
		d2 = data[12]
		d3 = data[9]
		data[6] = d1 * tmp2
		data[7] = d2 * tmp3
		data[12] = d3 * tmp2
		data[9] = tmp0

		d1 = data[10]
		d2 = data[11]
		d3 = data[13]
		data[13] = d1 * tmp3
		data[10] = d2 * tmp1
		data[11] = d3 * tmp2

		/* 水平变换;C: for (row = 4, ptr = data; row--; ptr += 4) */
		ptr = data
		for row = 4; row != 0; row-- {
			tmp0 = ptr[0] + ptr[2]
			tmp1 = ptr[0] - ptr[2]
			tmp2 = (ptr[1] >> 1) - ptr[3]
			tmp3 = ptr[1] + (ptr[3] >> 1)
			ptr[0] = tmp0 + tmp3
			ptr[1] = tmp1 + tmp2
			ptr[2] = tmp1 - tmp2
			ptr[3] = tmp0 - tmp3
			ptr = ptr[4:]
		}

		/* 垂直变换;C: for (col = 4; col--; data++) 游标推进 → 子切片 */
		cursor := data
		for col = 4; col != 0; col-- {
			tmp0 = cursor[0] + cursor[8]
			tmp1 = cursor[0] - cursor[8]
			tmp2 = (cursor[4] >> 1) - cursor[12]
			tmp3 = cursor[4] + (cursor[12] >> 1)
			cursor[0] = (tmp0 + tmp3 + 32) >> 6
			cursor[4] = (tmp1 + tmp2 + 32) >> 6
			cursor[8] = (tmp1 - tmp2 + 32) >> 6
			cursor[12] = (tmp0 - tmp3 + 32) >> 6
			/* 检查每个值都在范围 [-512,511] */
			if u32(cursor[0]+512) > 1023 ||
				u32(cursor[4]+512) > 1023 ||
				u32(cursor[8]+512) > 1023 ||
				u32(cursor[12]+512) > 1023 {
				return HANTRO_NOK
			}
			cursor = cursor[1:]
		}
	} else /* 行 1、2、3 全为零 */ {
		/* 仅 DC 系数非零,即原位置 1、5、6 处系数为零 */
		if coeffMap&0x62 == 0 {
			tmp0 = (data[0] + 32) >> 6
			/* 检查值在范围 [-512,511] */
			if u32(tmp0+512) > 1023 {
				return HANTRO_NOK
			}
			/* C: data[0] = ... = data[15] = tmp0 链式赋值 */
			for idx := 0; idx < 16; idx++ {
				data[idx] = tmp0
			}
		} else /* 系数 1、5、6 中至少一个非零 */ {
			data[1] = data[1] * tmp2
			data[2] = data[5] * tmp1
			data[3] = data[6] * tmp2
			tmp0 = data[0] + data[2]
			tmp1 = data[0] - data[2]
			tmp2 = (data[1] >> 1) - data[3]
			tmp3 = data[1] + (data[3] >> 1)
			data[0] = (tmp0 + tmp3 + 32) >> 6
			data[1] = (tmp1 + tmp2 + 32) >> 6
			data[2] = (tmp1 - tmp2 + 32) >> 6
			data[3] = (tmp0 - tmp3 + 32) >> 6
			data[4] = data[0]
			data[8] = data[0]
			data[12] = data[0]
			data[5] = data[1]
			data[9] = data[1]
			data[13] = data[1]
			data[6] = data[2]
			data[10] = data[2]
			data[14] = data[2]
			data[7] = data[3]
			data[11] = data[3]
			data[15] = data[3]
			/* 检查每个值都在范围 [-512,511] */
			if u32(data[0]+512) > 1023 ||
				u32(data[1]+512) > 1023 ||
				u32(data[2]+512) > 1023 ||
				u32(data[3]+512) > 1023 {
				return HANTRO_NOK
			}
		}
	}

	return HANTRO_OK

}

// H264bsdProcessLumaDc 对亮度 DC 系数块执行反 zig-zag 扫描、反变换与反量化
// (C: h264bsd_transform.c 255-338 行 h264bsdProcessLumaDc)。
// data 为 16 元素 DC 系数块,处理结果原地写回;qp 为量化参数。
func H264bsdProcessLumaDc(data []i32, qp u32) {

	var tmp0, tmp1, tmp2, tmp3 i32
	var row, col u32
	var qpMod, qpDiv u32
	var levScale i32

	qpMod = u32(qpMod6[qp])
	qpDiv = u32(qpDiv6[qp])

	/* zig-zag 扫描还原 */
	tmp0 = data[2]
	data[2] = data[5]
	data[5] = data[4]
	data[4] = tmp0

	tmp0 = data[8]
	data[8] = data[3]
	data[3] = data[6]
	data[6] = data[7]
	data[7] = data[12]
	data[12] = data[9]
	data[9] = tmp0

	tmp0 = data[10]
	data[10] = data[11]
	data[11] = data[13]
	data[13] = tmp0

	/* 水平变换;C: for (row = 4, ptr = data; row--; ptr += 4) */
	ptr := data
	for row = 4; row != 0; row-- {
		tmp0 = ptr[0] + ptr[2]
		tmp1 = ptr[0] - ptr[2]
		tmp2 = ptr[1] - ptr[3]
		tmp3 = ptr[1] + ptr[3]
		ptr[0] = tmp0 + tmp3
		ptr[1] = tmp1 + tmp2
		ptr[2] = tmp1 - tmp2
		ptr[3] = tmp0 - tmp3
		ptr = ptr[4:]
	}

	/* 垂直变换与反量化 */
	levScale = levelScale[qpMod][0]
	if qp >= 12 {
		levScale <<= (qpDiv - 2)
		/* C: for (col = 4; col--; data++) 游标推进 → 子切片 */
		cursor := data
		for col = 4; col != 0; col-- {
			tmp0 = cursor[0] + cursor[8]
			tmp1 = cursor[0] - cursor[8]
			tmp2 = cursor[4] - cursor[12]
			tmp3 = cursor[4] + cursor[12]
			cursor[0] = (tmp0 + tmp3) * levScale
			cursor[4] = (tmp1 + tmp2) * levScale
			cursor[8] = (tmp1 - tmp2) * levScale
			cursor[12] = (tmp0 - tmp3) * levScale
			cursor = cursor[1:]
		}
	} else {
		var tmp i32
		// C: tmp = ((1 - qpDiv) == 0) ? 1 : 2(qp < 12 时 qpDiv 仅 0/1,无下溢)
		if 1-qpDiv == 0 {
			tmp = 1
		} else {
			tmp = 2
		}
		cursor := data
		for col = 4; col != 0; col-- {
			tmp0 = cursor[0] + cursor[8]
			tmp1 = cursor[0] - cursor[8]
			tmp2 = cursor[4] - cursor[12]
			tmp3 = cursor[4] + cursor[12]
			cursor[0] = ((tmp0+tmp3)*levScale + tmp) >> (2 - qpDiv)
			cursor[4] = ((tmp1+tmp2)*levScale + tmp) >> (2 - qpDiv)
			cursor[8] = ((tmp1-tmp2)*levScale + tmp) >> (2 - qpDiv)
			cursor[12] = ((tmp0-tmp3)*levScale + tmp) >> (2 - qpDiv)
			cursor = cursor[1:]
		}
	}

}

// H264bsdProcessChromaDc 对色度 DC 系数块执行反变换与反量化
// (C: h264bsd_transform.c 359-401 行 h264bsdProcessChromaDc)。
// data 为 8 元素 DC 系数块,处理结果原地写回;qp 为量化参数。
func H264bsdProcessChromaDc(data []i32, qp u32) {

	var tmp0, tmp1, tmp2, tmp3 i32
	var qpDiv u32
	var levScale i32
	var levShift u32

	qpDiv = u32(qpDiv6[qp])
	levScale = levelScale[qpMod6[qp]][0]

	if qp >= 6 {
		levScale <<= (qpDiv - 1)
		levShift = 0
	} else {
		levShift = 1
	}

	tmp0 = data[0] + data[2]
	tmp1 = data[0] - data[2]
	tmp2 = data[1] - data[3]
	tmp3 = data[1] + data[3]
	data[0] = ((tmp0 + tmp3) * levScale) >> levShift
	data[1] = ((tmp0 - tmp3) * levScale) >> levShift
	data[2] = ((tmp1 + tmp2) * levScale) >> levShift
	data[3] = ((tmp1 - tmp2) * levScale) >> levShift
	tmp0 = data[4] + data[6]
	tmp1 = data[4] - data[6]
	tmp2 = data[5] - data[7]
	tmp3 = data[5] + data[7]
	data[4] = ((tmp0 + tmp3) * levScale) >> levShift
	data[5] = ((tmp0 - tmp3) * levScale) >> levShift
	data[6] = ((tmp1 + tmp2) * levScale) >> levShift
	data[7] = ((tmp1 - tmp2) * levScale) >> levShift

}
