// deblocking.go — h264bsd 去块滤波(deblocking filter)模块的 Go 移植。
//
// 来源:Ported from h264bsd (Android Open Source Project, Apache 2.0) via oneam/h264bsd
// 对应 C 文件:.reference/h264bsd/src/h264bsd_deblocking.c(2426 行)与
// h264bsd_deblocking.h。取默认构建路径(H264DEC_OMXDL 不启用),翻译其中
// #ifndef H264DEC_OMXDL 分支及两配置共有的函数;OMXDL 专属函数
// (EdgeBoundaryStrengthTop/EdgeBoundaryStrengthLeft 及 OMXDL 版
// h264bsdFilterPicture/GetBoundaryStrengths/GetLumaEdgeThresholds/
// GetChromaEdgeThresholds)不翻译。
//
// 指针翻译口径:C 中 u8 *data 游标支持负索引(data[-3]),故各滤波函数统一
// 收「整图像缓冲切片 data + int 游标 pos」,C 的 data[k]/data[-k] 一律写成
// data[pos+k]/data[pos-k];C 的 data += n 推进对应 pos += n。
// C 文件中的调试残留(642-646 行 sample/hashA~hashD 全局变量及被注释的
// 打点代码)不翻译;ASSERT/EPRINT/DEBUG 调试宏调用按约定删除。
package h264dec

// ---------------------------------------------------------------------------
// 跨模块常量表(见文件尾「集成合并说明」)
// ---------------------------------------------------------------------------

// H264bsdClip 像素裁剪查找表(C: h264bsd_intra_prediction.c 91 行 h264bsdClip[1280],
// deblocking 与 image/intra_prediction 共用;因 types.go 未给归属,暂于本文件定义)。
// 表结构:前 512 项 0,中间 256 项为 0..255,后 512 项 255。

// H264bsdQpC(C: h264bsd_util.c 53-55 行)已由 neighbour_poc_util_image.go 定义,
// 本文件直接引用,不重复定义。

// ---------------------------------------------------------------------------
// 模块内常量表与类型(C: h264bsd_deblocking.c 78-143 行,static 定义仅本模块使用)
// ---------------------------------------------------------------------------

// alphas alpha 阈值表(标准规定值,按 indexA 索引)
// (C: h264bsd_deblocking.c 78-80 行 alphas[52])。
var alphas = [52]u8{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 4, 4, 5, 6, 7, 8, 9, 10,
	12, 13, 15, 17, 20, 22, 25, 28, 32, 36, 40, 45, 50, 56, 63, 71, 80, 90, 101, 113, 127, 144, 162,
	182, 203, 226, 255, 255}

// betas beta 阈值表(标准规定值,按 indexB 索引)
// (C: h264bsd_deblocking.c 83-84 行 betas[52])。
var betas = [52]u8{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 2, 2, 2, 3, 3, 3, 3, 4, 4,
	4, 6, 6, 7, 7, 8, 8, 9, 9, 10, 10, 11, 11, 12, 12, 13, 13, 14, 14, 15, 15, 16, 16, 17, 17, 18, 18}

// tc0 tc 阈值表,每个三元组对应一列,索引方式 tc0[indexA][bS-1]
// (C: h264bsd_deblocking.c 91-99 行 tc0[52][3],非 H264DEC_OMXDL 版本)。
var tc0 = [52][3]u8{
	{0, 0, 0}, {0, 0, 0}, {0, 0, 0}, {0, 0, 0}, {0, 0, 0}, {0, 0, 0}, {0, 0, 0}, {0, 0, 0},
	{0, 0, 0}, {0, 0, 0}, {0, 0, 0}, {0, 0, 0}, {0, 0, 0}, {0, 0, 0}, {0, 0, 0}, {0, 0, 0},
	{0, 0, 0}, {0, 0, 1}, {0, 0, 1}, {0, 0, 1}, {0, 0, 1}, {0, 1, 1}, {0, 1, 1}, {1, 1, 1},
	{1, 1, 1}, {1, 1, 1}, {1, 1, 1}, {1, 1, 2}, {1, 1, 2}, {1, 1, 2}, {1, 1, 2}, {1, 2, 3},
	{1, 2, 3}, {2, 2, 3}, {2, 2, 4}, {2, 3, 4}, {2, 3, 4}, {3, 3, 5}, {3, 4, 6}, {3, 4, 6},
	{4, 5, 7}, {4, 5, 8}, {4, 6, 9}, {5, 7, 10}, {6, 8, 11}, {6, 8, 13}, {7, 10, 14}, {8, 11, 16},
	{9, 12, 18}, {10, 13, 20}, {11, 15, 23}, {13, 17, 25},
}

// mb4x4Index 光栅扫描块索引到 4x4 块索引的映射
// (C: h264bsd_deblocking.c 124-125 行 mb4x4Index[16])。
var mb4x4Index = [16]u32{0, 1, 4, 5, 2, 3, 6, 7, 8, 9, 12, 13, 10, 11, 14, 15}

// edgeThresholdT 单条边的滤波阈值(C: h264bsd_deblocking.c 127-131 行 edgeThreshold_t)。
type edgeThresholdT struct {
	Tc0   []u8 // tc 阈值三元组(C 中 const u8 *tc0,指向 tc0[indexA] 行)
	Alpha u32  // alpha 阈值
	Beta  u32  // beta 阈值
}

// bST 单个 4x4 块边界的上下边界强度(C: h264bsd_deblocking.c 133-136 行 bS_t)。
type bST struct {
	Top  u32 // 上边界强度
	Left u32 // 左边界强度
}

// 边位置枚举(C: h264bsd_deblocking.c 138 行 enum { TOP, LEFT, INNER })。
const (
	TOP   = 0 // 宏块上边缘
	LEFT  = 1 // 宏块左边缘
	INNER = 2 // 宏块内部边缘
)

// 待滤波边缘标志位(C: h264bsd_deblocking.c 141-143 行)。
const (
	FILTER_LEFT_EDGE  = 0x04 // 左边缘需滤波
	FILTER_TOP_EDGE   = 0x02 // 上边缘需滤波
	FILTER_INNER_EDGE = 0x01 // 内部边缘需滤波
)

// refAddrEqual 比较 C 中 refAddr 指针的相等语义:refAddr 各分区在
// h264bsd_inter_prediction.c 中统一赋值为 h264bsdGetRefPicData 的返回值
// (dpb->list[index]->data,参考图像缓冲起点),故「指针相等」等价于
// 「底层数组与起点相同」;nil 与 nil 相等、nil 与非 nil 不等,与 C NULL 语义一致。
func refAddrEqual(a, b []u8) bool {
	if len(a) != len(b) {
		return false
	}
	if len(a) == 0 {
		return true
	}
	return &a[0] == &b[0]
}

// isSliceBoundaryOnLeft 判断宏块左侧是否为 slice 边界,返回 HANTRO_TRUE/HANTRO_FALSE。
// C: h264bsd_deblocking.c 237 行 IsSliceBoundaryOnLeft
func isSliceBoundaryOnLeft(mb *MbStorageT) u32 {

	if mb.SliceId != mb.MbA.SliceId {
		return HANTRO_TRUE
	}
	return HANTRO_FALSE

}

// isSliceBoundaryOnTop 判断宏块上方是否为 slice 边界,返回 HANTRO_TRUE/HANTRO_FALSE。
// C: h264bsd_deblocking.c 262 行 IsSliceBoundaryOnTop
func isSliceBoundaryOnTop(mb *MbStorageT) u32 {

	if mb.SliceId != mb.MbB.SliceId {
		return HANTRO_TRUE
	}
	return HANTRO_FALSE

}

// getMbFilteringFlags 计算宏块哪些边缘需要滤波,结果为 FILTER_LEFT_EDGE、
// FILTER_TOP_EDGE、FILTER_INNER_EDGE 的按位或。
// C: h264bsd_deblocking.c 289 行 GetMbFilteringFlags
func getMbFilteringFlags(mb *MbStorageT) u32 {

	flags := u32(0)

	// disableDeblockingFilterIdc == 1 时整个宏块不滤波
	if mb.DisableDeblockingFilterIdc != 1 {
		flags |= FILTER_INNER_EDGE

		// filterLeftMbEdgeFlag,左邻宏块为 MB_A
		if mb.MbA != nil &&
			((mb.DisableDeblockingFilterIdc != 2) ||
				isSliceBoundaryOnLeft(mb) == HANTRO_FALSE) {
			flags |= FILTER_LEFT_EDGE
		}

		// filterTopMbEdgeFlag
		if mb.MbB != nil &&
			((mb.DisableDeblockingFilterIdc != 2) ||
				isSliceBoundaryOnTop(mb) == HANTRO_FALSE) {
			flags |= FILTER_TOP_EDGE
		}
	}

	return flags

}

// innerBoundaryStrength 计算宏块内部边的边界强度 bS;宏块类型在调用前已检查,
// 此处无帧内宏块分支。返回 0/1/2。
// C: h264bsd_deblocking.c 332 行 InnerBoundaryStrength
func innerBoundaryStrength(mb1 *MbStorageT, ind1, ind2 u32) u32 {
	var tmp1, tmp2 i32
	var mv1, mv2, mv3, mv4 i32

	tmp1 = i32(mb1.TotalCoeff[ind1])
	tmp2 = i32(mb1.TotalCoeff[ind2])
	mv1 = i32(mb1.Mv[ind1].Hor)
	mv2 = i32(mb1.Mv[ind2].Hor)
	mv3 = i32(mb1.Mv[ind1].Ver)
	mv4 = i32(mb1.Mv[ind2].Ver)

	if tmp1 != 0 || tmp2 != 0 {
		return 2
	} else if u32(ABS(mv1-mv2)) >= 4 || u32(ABS(mv3-mv4)) >= 4 ||
		!refAddrEqual(mb1.RefAddr[int(ind1>>2)], mb1.RefAddr[int(ind2>>2)]) {
		return 1
	}
	return 0
}

// innerBoundaryStrength2 计算宏块内部边的边界强度 bS,与 innerBoundaryStrength
// 相同但不检查 totalCoeff。非 OMXDL 构建下 C 中无 static 原型(外部链接),故导出;
// 该函数仅被 OMXDL 分支使用,非 OMXDL 下无调用者。
// C: h264bsd_deblocking.c 367 行 InnerBoundaryStrength2
func InnerBoundaryStrength2(mb1 *MbStorageT, ind1, ind2 u32) u32 {
	var tmp1, tmp2, tmp3, tmp4 i32

	tmp1 = i32(mb1.Mv[ind1].Hor)
	tmp2 = i32(mb1.Mv[ind2].Hor)
	tmp3 = i32(mb1.Mv[ind1].Ver)
	tmp4 = i32(mb1.Mv[ind2].Ver)

	if u32(ABS(tmp1-tmp2)) >= 4 || u32(ABS(tmp3-tmp4)) >= 4 ||
		!refAddrEqual(mb1.RefAddr[int(ind1>>2)], mb1.RefAddr[int(ind2>>2)]) {
		return 1
	}
	return 0
}

// edgeBoundaryStrength 计算宏块最左/最上边的边界强度 bS;两侧宏块类型在调用前
// 已检查,此处无帧内宏块分支。返回 0/1/2。
// C: h264bsd_deblocking.c 395 行 EdgeBoundaryStrength
func edgeBoundaryStrength(mb1, mb2 *MbStorageT, ind1, ind2 u32) u32 {

	if mb1.TotalCoeff[ind1] != 0 || mb2.TotalCoeff[ind2] != 0 {
		return 2
	} else if !refAddrEqual(mb1.RefAddr[int(ind1>>2)], mb2.RefAddr[int(ind2>>2)]) ||
		u32(ABS(i32(mb1.Mv[ind1].Hor)-i32(mb2.Mv[ind2].Hor))) >= 4 ||
		u32(ABS(i32(mb1.Mv[ind1].Ver)-i32(mb2.Mv[ind2].Ver))) >= 4 {
		return 1
	}
	return 0
}

// H264bsdFilterPicture 对一帧图像执行去块滤波,直接在原图像数据上修改。
// image 为待滤波图像(Width/Height 存的是宏块数,与 C 一致);mb 为图像左上角
// 宏块起的宏块存储数组(C 中为指向数组首元素的指针,Go 以切片表达以便推进)。
// C: h264bsd_deblocking.c 575 行 h264bsdFilterPicture
func H264bsdFilterPicture(
	image *ImageT,
	mb []MbStorageT) {

	var bS [16]bST
	var thresholds [3]edgeThresholdT

	picWidthInMbs := image.Width
	picSizeInMbs := picWidthInMbs * image.Height

	pIdx := 0

	for mbRow, mbCol := u32(0), u32(0); mbRow < image.Height; pIdx++ {
		pMb := &mb[pIdx]

		flags := getMbFilteringFlags(pMb)

		if flags != 0 {
			// GetBoundaryStrengths 返回非零表示该宏块存在非零 bS 值
			if getBoundaryStrengths(pMb, bS[:], flags) != 0 {
				// luma
				getLumaEdgeThresholds(thresholds[:], pMb, flags)
				dataPos := int(mbRow*picWidthInMbs*256 + mbCol*16)

				filterLuma(image.Data, dataPos, bS[:], thresholds[:], picWidthInMbs*16)

				// chroma
				getChromaEdgeThresholds(thresholds[:], pMb, flags,
					pMb.ChromaQpIndexOffset)
				dataPos = int(picSizeInMbs*256 +
					mbRow*picWidthInMbs*64 + mbCol*8)

				filterChroma(image.Data, dataPos, dataPos+int(64*picSizeInMbs), bS[:],
					thresholds[:], picWidthInMbs*8)

			}
		}

		mbCol++
		if mbCol == picWidthInMbs {
			mbCol = 0
			mbRow++
		}
	}

}

// filterVerLumaEdge 滤波一条垂直的 4 像素亮度边;pos 为当前边在 data 中的游标,
// 沿垂直方向共处理 4 行,每行后 pos 前进 imageWidth。
// C: h264bsd_deblocking.c 656 行 FilterVerLumaEdge
func filterVerLumaEdge(
	data []u8,
	pos int,
	bS u32,
	thresholds *edgeThresholdT,
	imageWidth u32) {

	var delta, tc, tmp i32
	var p0, q0, p1, q1, p2, q2 i32
	var tmpFlag u32
	clpOff := 512 // C: clp = h264bsdClip + 512

	alpha := thresholds.Alpha
	beta := thresholds.Beta
	var val i32

	if bS < 4 {
		tc = i32(thresholds.Tc0[int(bS-1)])
		tmp = tc
		for i := u32(4); i != 0; i-- {
			p1 = i32(data[pos-2])
			p0 = i32(data[pos-1])
			q0 = i32(data[pos])
			q1 = i32(data[pos+1])

			if u32(ABS(p0-q0)) < alpha &&
				u32(ABS(p1-p0)) < beta &&
				u32(ABS(q1-q0)) < beta {
				p2 = i32(data[pos-3])
				q2 = i32(data[pos+2])

				if u32(ABS(p2-p0)) < beta {
					val = (p2 + ((p0 + q0 + 1) >> 1) - (p1 << 1)) >> 1
					// C: data[-2] = (p1 + CLIP3(...)),int 隐式截断为 u8
					data[pos-2] = u8(p1 + CLIP3(-tc, tc, val))
					tmp++
				}

				if u32(ABS(q2-q0)) < beta {
					val = (q2 + ((p0 + q0 + 1) >> 1) - (q1 << 1)) >> 1
					data[pos+1] = u8(q1 + CLIP3(-tc, tc, val))
					tmp++
				}

				val = (((q0 - p0) << 2) + (p1 - q1) + 4) >> 3
				delta = CLIP3(-tmp, tmp, val)

				p0 = i32(H264bsdClip[clpOff+int(p0+delta)])
				q0 = i32(H264bsdClip[clpOff+int(q0-delta)])
				tmp = tc
				data[pos-1] = u8(p0)
				data[pos] = u8(q0)
			}

			pos += int(imageWidth)
		}
	} else {
		for i := u32(4); i != 0; i-- {
			p1 = i32(data[pos-2])
			p0 = i32(data[pos-1])
			q0 = i32(data[pos])
			q1 = i32(data[pos+1])
			if u32(ABS(p0-q0)) < alpha &&
				u32(ABS(p1-p0)) < beta &&
				u32(ABS(q1-q0)) < beta {
				if u32(ABS(p0-q0)) < (alpha>>2)+2 {
					tmpFlag = HANTRO_TRUE
				} else {
					tmpFlag = HANTRO_FALSE
				}

				p2 = i32(data[pos-3])
				q2 = i32(data[pos+2])

				if tmpFlag != 0 && u32(ABS(p2-p0)) < beta {
					tmp = p1 + p0 + q0
					data[pos-1] = u8((p2 + 2*tmp + q1 + 4) >> 3)
					data[pos-2] = u8((p2 + tmp + 2) >> 2)
					data[pos-3] = u8((2*i32(data[pos-4]) + 3*p2 + tmp + 4) >> 3)
				} else {
					data[pos-1] = u8((2*p1 + p0 + q1 + 2) >> 2)
				}

				if tmpFlag != 0 && u32(ABS(q2-q0)) < beta {
					tmp = p0 + q0 + q1
					data[pos] = u8((p1 + 2*tmp + q2 + 4) >> 3)
					data[pos+1] = u8((tmp + q2 + 2) >> 2)
					data[pos+2] = u8((2*i32(data[pos+3]) + 3*q2 + tmp + 4) >> 3)
				} else {
					data[pos] = u8((2*q1 + q0 + p1 + 2) >> 2)
				}
			}

			pos += int(imageWidth)
		}
	}

}

// filterHorLumaEdge 滤波一条水平的 4 像素亮度边;pos 沿水平方向共推进 4 列。
// imageWidth 为带符号行距(C 原型即 i32)。
// C: h264bsd_deblocking.c 771 行 FilterHorLumaEdge
func filterHorLumaEdge(
	data []u8,
	pos int,
	bS u32,
	thresholds *edgeThresholdT,
	imageWidth i32) {

	var delta, tc, tmp i32
	var p0, q0, p1, q1, p2, q2 u8
	clpOff := 512 // C: clp = h264bsdClip + 512
	var val i32

	tc = i32(thresholds.Tc0[int(bS-1)])
	tmp = tc
	for i := u32(4); i != 0; i-- {
		p1 = data[pos-2*int(imageWidth)]
		p0 = data[pos-int(imageWidth)]
		q0 = data[pos]
		q1 = data[pos+int(imageWidth)]
		if u32(ABS(int(p0)-int(q0))) < thresholds.Alpha &&
			u32(ABS(int(p1)-int(p0))) < thresholds.Beta &&
			u32(ABS(int(q1)-int(q0))) < thresholds.Beta {
			p2 = data[pos-3*int(imageWidth)]

			if u32(ABS(int(p2)-int(p0))) < thresholds.Beta {
				val = i32((int(p2) + ((int(p0) + int(q0) + 1) >> 1) - (int(p1) << 1)) >> 1)
				data[pos-2*int(imageWidth)] = u8(i32(p1) + CLIP3(-tc, tc, val))
				tmp++
			}

			q2 = data[pos+2*int(imageWidth)]

			if u32(ABS(int(q2)-int(q0))) < thresholds.Beta {
				val = i32((int(q2) + ((int(p0) + int(q0) + 1) >> 1) - (int(q1) << 1)) >> 1)
				data[pos+int(imageWidth)] = u8(i32(q1) + CLIP3(-tc, tc, val))
				tmp++
			}

			val = i32(((((int(q0) - int(p0)) << 2) + (int(p1) - int(q1)) + 4) >> 3))
			delta = CLIP3(-tmp, tmp, val)

			p0 = H264bsdClip[clpOff+int(p0)+int(delta)]
			q0 = H264bsdClip[clpOff+int(q0)-int(delta)]
			tmp = tc
			data[pos-int(imageWidth)] = p0
			data[pos] = q0
		}

		pos++
	}
}

// filterHorLuma 滤波连续四条相同的水平 4 像素亮度边(bS 对四条边相同时使用),
// 循环 16 次,每次 pos 水平推进 1 列。
// C: h264bsd_deblocking.c 847 行 FilterHorLuma
func filterHorLuma(
	data []u8,
	pos int,
	bS u32,
	thresholds *edgeThresholdT,
	imageWidth i32) {

	var delta, tc, tmp i32
	var p0, q0, p1, q1, p2, q2 i32
	var tmpFlag u32
	clpOff := 512 // C: clp = h264bsdClip + 512
	alpha := thresholds.Alpha
	beta := thresholds.Beta
	var val i32

	if bS < 4 {
		tc = i32(thresholds.Tc0[int(bS-1)])
		tmp = tc
		for i := u32(16); i != 0; i-- {
			p1 = i32(data[pos-2*int(imageWidth)])
			p0 = i32(data[pos-int(imageWidth)])
			q0 = i32(data[pos])
			q1 = i32(data[pos+int(imageWidth)])
			if u32(ABS(p0-q0)) < alpha &&
				u32(ABS(p1-p0)) < beta &&
				u32(ABS(q1-q0)) < beta {
				p2 = i32(data[pos-3*int(imageWidth)])

				if u32(ABS(p2-p0)) < beta {
					val = (p2 + ((p0 + q0 + 1) >> 1) - (p1 << 1)) >> 1
					data[pos-2*int(imageWidth)] = u8(p1 + CLIP3(-tc, tc, val))
					tmp++
				}

				q2 = i32(data[pos+2*int(imageWidth)])

				if u32(ABS(q2-q0)) < beta {
					val = (q2 + ((p0 + q0 + 1) >> 1) - (q1 << 1)) >> 1
					data[pos+int(imageWidth)] = u8(q1 + CLIP3(-tc, tc, val))
					tmp++
				}

				val = ((((q0 - p0) << 2) + (p1 - q1) + 4) >> 3)
				delta = CLIP3(-tmp, tmp, val)

				p0 = i32(H264bsdClip[clpOff+int(p0+delta)])
				q0 = i32(H264bsdClip[clpOff+int(q0-delta)])
				tmp = tc
				data[pos-int(imageWidth)] = u8(p0)
				data[pos] = u8(q0)
			}

			pos++
		}
	} else {
		for i := u32(16); i != 0; i-- {
			p1 = i32(data[pos-2*int(imageWidth)])
			p0 = i32(data[pos-int(imageWidth)])
			q0 = i32(data[pos])
			q1 = i32(data[pos+int(imageWidth)])
			if u32(ABS(p0-q0)) < alpha &&
				u32(ABS(p1-p0)) < beta &&
				u32(ABS(q1-q0)) < beta {
				if u32(ABS(p0-q0)) < (alpha>>2)+2 {
					tmpFlag = HANTRO_TRUE
				} else {
					tmpFlag = HANTRO_FALSE
				}

				p2 = i32(data[pos-3*int(imageWidth)])
				q2 = i32(data[pos+2*int(imageWidth)])

				if tmpFlag != 0 && u32(ABS(p2-p0)) < beta {
					tmp = p1 + p0 + q0
					data[pos-int(imageWidth)] = u8((p2 + 2*tmp + q1 + 4) >> 3)
					data[pos-2*int(imageWidth)] = u8((p2 + tmp + 2) >> 2)
					data[pos-3*int(imageWidth)] = u8((2*i32(data[pos-4*int(imageWidth)]) +
						3*p2 + tmp + 4) >> 3)
				} else {
					data[pos-int(imageWidth)] = u8((2*p1 + p0 + q1 + 2) >> 2)
				}

				if tmpFlag != 0 && u32(ABS(q2-q0)) < beta {
					tmp = p0 + q0 + q1
					data[pos] = u8((p1 + 2*tmp + q2 + 4) >> 3)
					data[pos+int(imageWidth)] = u8((tmp + q2 + 2) >> 2)
					data[pos+2*int(imageWidth)] = u8((2*i32(data[pos+3*int(imageWidth)]) +
						3*q2 + tmp + 4) >> 3)
				} else {
					// C: data[0] = (2 * q1 + q0 + p1 + 2) >> 2,int 隐式截断为 u8
					data[pos] = u8((2*q1 + q0 + p1 + 2) >> 2)
				}
			}

			pos++
		}
	}

}

// filterVerChromaEdge 滤波一条垂直的 2 像素色度边;先处理 pos 所在行,
// 再处理下一行(对应 C 的 data += width)。
// C: h264bsd_deblocking.c 967 行 FilterVerChromaEdge
func filterVerChromaEdge(
	data []u8,
	pos int,
	bS u32,
	thresholds *edgeThresholdT,
	width u32) {

	var delta, tc i32
	var p0, q0, p1, q1 u8
	clpOff := 512 // C: clp = h264bsdClip + 512

	p1 = data[pos-2]
	p0 = data[pos-1]
	q0 = data[pos]
	q1 = data[pos+1]
	if u32(ABS(int(p0)-int(q0))) < thresholds.Alpha &&
		u32(ABS(int(p1)-int(p0))) < thresholds.Beta &&
		u32(ABS(int(q1)-int(q0))) < thresholds.Beta {
		if bS < 4 {
			tc = i32(thresholds.Tc0[int(bS-1)] + 1)
			delta = CLIP3(-tc, tc, i32(((((int(q0) - int(p0)) << 2) +
				(int(p1) - int(q1)) + 4) >> 3)))
			p0 = H264bsdClip[clpOff+int(p0)+int(delta)]
			q0 = H264bsdClip[clpOff+int(q0)-int(delta)]
			data[pos-1] = p0
			data[pos] = q0
		} else {
			data[pos-1] = u8((2*int(p1) + int(p0) + int(q1) + 2) >> 2)
			data[pos] = u8((2*int(q1) + int(q0) + int(p1) + 2) >> 2)
		}
	}
	// C: data += width,处理下一行
	pos += int(width)
	p1 = data[pos-2]
	p0 = data[pos-1]
	q0 = data[pos]
	q1 = data[pos+1]
	if u32(ABS(int(p0)-int(q0))) < thresholds.Alpha &&
		u32(ABS(int(p1)-int(p0))) < thresholds.Beta &&
		u32(ABS(int(q1)-int(q0))) < thresholds.Beta {
		if bS < 4 {
			tc = i32(thresholds.Tc0[int(bS-1)] + 1)
			delta = CLIP3(-tc, tc, i32(((((int(q0) - int(p0)) << 2) +
				(int(p1) - int(q1)) + 4) >> 3)))
			p0 = H264bsdClip[clpOff+int(p0)+int(delta)]
			q0 = H264bsdClip[clpOff+int(q0)-int(delta)]
			data[pos-1] = p0
			data[pos] = q0
		} else {
			data[pos-1] = u8((2*int(p1) + int(p0) + int(q1) + 2) >> 2)
			data[pos] = u8((2*int(q1) + int(q0) + int(p1) + 2) >> 2)
		}
	}

}

// filterHorChromaEdge 滤波一条水平的 2 像素色度边;pos 沿水平方向共推进 2 列。
// C: h264bsd_deblocking.c 1042 行 FilterHorChromaEdge
func filterHorChromaEdge(
	data []u8,
	pos int,
	bS u32,
	thresholds *edgeThresholdT,
	width i32) {

	var delta, tc i32
	var p0, q0, p1, q1 u8
	clpOff := 512 // C: clp = h264bsdClip + 512

	tc = i32(thresholds.Tc0[int(bS-1)] + 1)
	for i := u32(2); i != 0; i-- {
		p1 = data[pos-2*int(width)]
		p0 = data[pos-int(width)]
		q0 = data[pos]
		q1 = data[pos+int(width)]
		if u32(ABS(int(p0)-int(q0))) < thresholds.Alpha &&
			u32(ABS(int(p1)-int(p0))) < thresholds.Beta &&
			u32(ABS(int(q1)-int(q0))) < thresholds.Beta {
			delta = CLIP3(-tc, tc, i32(((((int(q0) - int(p0)) << 2) +
				(int(p1) - int(q1)) + 4) >> 3)))
			p0 = H264bsdClip[clpOff+int(p0)+int(delta)]
			q0 = H264bsdClip[clpOff+int(q0)-int(delta)]
			data[pos-int(width)] = p0
			data[pos] = q0
		}

		pos++
	}
}

// filterHorChroma 滤波连续四条相同的水平 2 像素色度边(bS 对四条边相同时使用),
// 循环 8 次,每次 pos 水平推进 1 列。
// C: h264bsd_deblocking.c 1090 行 FilterHorChroma
func filterHorChroma(
	data []u8,
	pos int,
	bS u32,
	thresholds *edgeThresholdT,
	width i32) {

	var delta, tc i32
	var p0, q0, p1, q1 u8
	clpOff := 512 // C: clp = h264bsdClip + 512

	if bS < 4 {
		tc = i32(thresholds.Tc0[int(bS-1)] + 1)
		for i := u32(8); i != 0; i-- {
			p1 = data[pos-2*int(width)]
			p0 = data[pos-int(width)]
			q0 = data[pos]
			q1 = data[pos+int(width)]
			if u32(ABS(int(p0)-int(q0))) < thresholds.Alpha &&
				u32(ABS(int(p1)-int(p0))) < thresholds.Beta &&
				u32(ABS(int(q1)-int(q0))) < thresholds.Beta {
				delta = CLIP3(-tc, tc, i32(((((int(q0) - int(p0)) << 2) +
					(int(p1) - int(q1)) + 4) >> 3)))
				p0 = H264bsdClip[clpOff+int(p0)+int(delta)]
				q0 = H264bsdClip[clpOff+int(q0)-int(delta)]
				data[pos-int(width)] = p0
				data[pos] = q0
			}

			pos++
		}
	} else {
		for i := u32(8); i != 0; i-- {
			p1 = data[pos-2*int(width)]
			p0 = data[pos-int(width)]
			q0 = data[pos]
			q1 = data[pos+int(width)]
			if u32(ABS(int(p0)-int(q0))) < thresholds.Alpha &&
				u32(ABS(int(p1)-int(p0))) < thresholds.Beta &&
				u32(ABS(int(q1)-int(q0))) < thresholds.Beta {
				// C: int 运算后隐式截断为 u8
				data[pos-int(width)] = u8((2*int(p1) + int(p0) + int(q1) + 2) >> 2)
				data[pos] = u8((2*int(q1) + int(q0) + int(p1) + 2) >> 2)
			}

			pos++
		}
	}

}

// GetBoundaryStrengthsA 为 16x16 帧间宏块快速计算全部内部边的 bS 值
// (各边仅需检查两相邻块是否含系数;C 中该函数无 static 原型,为外部链接,故导出)。
// C: h264bsd_deblocking.c 1149 行 GetBoundaryStrengthsA
func GetBoundaryStrengthsA(mb *MbStorageT, bS []bST) {
	if mb.TotalCoeff[2] != 0 || mb.TotalCoeff[0] != 0 {
		bS[4].Top = 2
	} else {
		bS[4].Top = 0
	}
	if mb.TotalCoeff[3] != 0 || mb.TotalCoeff[1] != 0 {
		bS[5].Top = 2
	} else {
		bS[5].Top = 0
	}
	if mb.TotalCoeff[6] != 0 || mb.TotalCoeff[4] != 0 {
		bS[6].Top = 2
	} else {
		bS[6].Top = 0
	}
	if mb.TotalCoeff[7] != 0 || mb.TotalCoeff[5] != 0 {
		bS[7].Top = 2
	} else {
		bS[7].Top = 0
	}
	if mb.TotalCoeff[8] != 0 || mb.TotalCoeff[2] != 0 {
		bS[8].Top = 2
	} else {
		bS[8].Top = 0
	}
	if mb.TotalCoeff[9] != 0 || mb.TotalCoeff[3] != 0 {
		bS[9].Top = 2
	} else {
		bS[9].Top = 0
	}
	if mb.TotalCoeff[12] != 0 || mb.TotalCoeff[6] != 0 {
		bS[10].Top = 2
	} else {
		bS[10].Top = 0
	}
	if mb.TotalCoeff[13] != 0 || mb.TotalCoeff[7] != 0 {
		bS[11].Top = 2
	} else {
		bS[11].Top = 0
	}
	if mb.TotalCoeff[10] != 0 || mb.TotalCoeff[8] != 0 {
		bS[12].Top = 2
	} else {
		bS[12].Top = 0
	}
	if mb.TotalCoeff[11] != 0 || mb.TotalCoeff[9] != 0 {
		bS[13].Top = 2
	} else {
		bS[13].Top = 0
	}
	if mb.TotalCoeff[14] != 0 || mb.TotalCoeff[12] != 0 {
		bS[14].Top = 2
	} else {
		bS[14].Top = 0
	}
	if mb.TotalCoeff[15] != 0 || mb.TotalCoeff[13] != 0 {
		bS[15].Top = 2
	} else {
		bS[15].Top = 0
	}

	if mb.TotalCoeff[1] != 0 || mb.TotalCoeff[0] != 0 {
		bS[1].Left = 2
	} else {
		bS[1].Left = 0
	}
	if mb.TotalCoeff[4] != 0 || mb.TotalCoeff[1] != 0 {
		bS[2].Left = 2
	} else {
		bS[2].Left = 0
	}
	if mb.TotalCoeff[5] != 0 || mb.TotalCoeff[4] != 0 {
		bS[3].Left = 2
	} else {
		bS[3].Left = 0
	}
	if mb.TotalCoeff[3] != 0 || mb.TotalCoeff[2] != 0 {
		bS[5].Left = 2
	} else {
		bS[5].Left = 0
	}
	if mb.TotalCoeff[6] != 0 || mb.TotalCoeff[3] != 0 {
		bS[6].Left = 2
	} else {
		bS[6].Left = 0
	}
	if mb.TotalCoeff[7] != 0 || mb.TotalCoeff[6] != 0 {
		bS[7].Left = 2
	} else {
		bS[7].Left = 0
	}
	if mb.TotalCoeff[9] != 0 || mb.TotalCoeff[8] != 0 {
		bS[9].Left = 2
	} else {
		bS[9].Left = 0
	}
	if mb.TotalCoeff[12] != 0 || mb.TotalCoeff[9] != 0 {
		bS[10].Left = 2
	} else {
		bS[10].Left = 0
	}
	if mb.TotalCoeff[13] != 0 || mb.TotalCoeff[12] != 0 {
		bS[11].Left = 2
	} else {
		bS[11].Left = 0
	}
	if mb.TotalCoeff[11] != 0 || mb.TotalCoeff[10] != 0 {
		bS[13].Left = 2
	} else {
		bS[13].Left = 0
	}
	if mb.TotalCoeff[14] != 0 || mb.TotalCoeff[11] != 0 {
		bS[14].Left = 2
	} else {
		bS[14].Left = 0
	}
	if mb.TotalCoeff[15] != 0 || mb.TotalCoeff[14] != 0 {
		bS[15].Left = 2
	} else {
		bS[15].Left = 0
	}
}

// getBoundaryStrengths 计算宏块所有边的边界强度;任一 bS 非零返回 HANTRO_TRUE,
// 否则 HANTRO_FALSE。
// C: h264bsd_deblocking.c 1187 行 GetBoundaryStrengths
func getBoundaryStrengths(mb *MbStorageT, bS []bST, flags u32) u32 {

	// 一旦出现非零边界强度即置 HANTRO_TRUE
	nonZeroBs := u32(HANTRO_FALSE)

	// top edges
	if flags&FILTER_TOP_EDGE != 0 {
		if IsIntraMb(mb.MbType) || IsIntraMb(mb.MbB.MbType) {
			bS[0].Top = 4
			bS[1].Top = 4
			bS[2].Top = 4
			bS[3].Top = 4
			nonZeroBs = HANTRO_TRUE
		} else {
			bS[0].Top = edgeBoundaryStrength(mb, mb.MbB, 0, 10)
			bS[1].Top = edgeBoundaryStrength(mb, mb.MbB, 1, 11)
			bS[2].Top = edgeBoundaryStrength(mb, mb.MbB, 4, 14)
			bS[3].Top = edgeBoundaryStrength(mb, mb.MbB, 5, 15)
			if bS[0].Top != 0 || bS[1].Top != 0 || bS[2].Top != 0 || bS[3].Top != 0 {
				nonZeroBs = HANTRO_TRUE
			}
		}
	} else {
		bS[0].Top = 0
		bS[1].Top = 0
		bS[2].Top = 0
		bS[3].Top = 0
	}

	// left edges
	if flags&FILTER_LEFT_EDGE != 0 {
		if IsIntraMb(mb.MbType) || IsIntraMb(mb.MbA.MbType) {
			bS[0].Left = 4
			bS[4].Left = 4
			bS[8].Left = 4
			bS[12].Left = 4
			nonZeroBs = HANTRO_TRUE
		} else {
			bS[0].Left = edgeBoundaryStrength(mb, mb.MbA, 0, 5)
			bS[4].Left = edgeBoundaryStrength(mb, mb.MbA, 2, 7)
			bS[8].Left = edgeBoundaryStrength(mb, mb.MbA, 8, 13)
			bS[12].Left = edgeBoundaryStrength(mb, mb.MbA, 10, 15)
			if nonZeroBs == HANTRO_FALSE &&
				(bS[0].Left != 0 || bS[4].Left != 0 || bS[8].Left != 0 || bS[12].Left != 0) {
				nonZeroBs = HANTRO_TRUE
			}
		}
	} else {
		bS[0].Left = 0
		bS[4].Left = 0
		bS[8].Left = 0
		bS[12].Left = 0
	}

	// inner edges
	if IsIntraMb(mb.MbType) {
		bS[4].Top = 3
		bS[5].Top = 3
		bS[6].Top = 3
		bS[7].Top = 3
		bS[8].Top = 3
		bS[9].Top = 3
		bS[10].Top = 3
		bS[11].Top = 3
		bS[12].Top = 3
		bS[13].Top = 3
		bS[14].Top = 3
		bS[15].Top = 3

		bS[1].Left = 3
		bS[2].Left = 3
		bS[3].Left = 3
		bS[5].Left = 3
		bS[6].Left = 3
		bS[7].Left = 3
		bS[9].Left = 3
		bS[10].Left = 3
		bS[11].Left = 3
		bS[13].Left = 3
		bS[14].Left = 3
		bS[15].Left = 3
		nonZeroBs = HANTRO_TRUE
	} else {
		// 16x16 帧间宏块:参考地址与运动向量必相同,仅检查块是否含系数
		if H264bsdNumMbPart(mb.MbType) == 1 {
			GetBoundaryStrengthsA(mb, bS)
		} else if mb.MbType == P_L0_L0_16x8 {
			// 16x8 帧间宏块:仅中间水平边的参考地址与运动向量可不同,
			// 其余上边与全部内部左边只检查系数
			if mb.TotalCoeff[2] != 0 || mb.TotalCoeff[0] != 0 {
				bS[4].Top = 2
			} else {
				bS[4].Top = 0
			}
			if mb.TotalCoeff[3] != 0 || mb.TotalCoeff[1] != 0 {
				bS[5].Top = 2
			} else {
				bS[5].Top = 0
			}
			if mb.TotalCoeff[6] != 0 || mb.TotalCoeff[4] != 0 {
				bS[6].Top = 2
			} else {
				bS[6].Top = 0
			}
			if mb.TotalCoeff[7] != 0 || mb.TotalCoeff[5] != 0 {
				bS[7].Top = 2
			} else {
				bS[7].Top = 0
			}
			if mb.TotalCoeff[10] != 0 || mb.TotalCoeff[8] != 0 {
				bS[12].Top = 2
			} else {
				bS[12].Top = 0
			}
			if mb.TotalCoeff[11] != 0 || mb.TotalCoeff[9] != 0 {
				bS[13].Top = 2
			} else {
				bS[13].Top = 0
			}
			if mb.TotalCoeff[14] != 0 || mb.TotalCoeff[12] != 0 {
				bS[14].Top = 2
			} else {
				bS[14].Top = 0
			}
			if mb.TotalCoeff[15] != 0 || mb.TotalCoeff[13] != 0 {
				bS[15].Top = 2
			} else {
				bS[15].Top = 0
			}
			bS[8].Top = innerBoundaryStrength(mb, 8, 2)
			bS[9].Top = innerBoundaryStrength(mb, 9, 3)
			bS[10].Top = innerBoundaryStrength(mb, 12, 6)
			bS[11].Top = innerBoundaryStrength(mb, 13, 7)

			if mb.TotalCoeff[1] != 0 || mb.TotalCoeff[0] != 0 {
				bS[1].Left = 2
			} else {
				bS[1].Left = 0
			}
			if mb.TotalCoeff[4] != 0 || mb.TotalCoeff[1] != 0 {
				bS[2].Left = 2
			} else {
				bS[2].Left = 0
			}
			if mb.TotalCoeff[5] != 0 || mb.TotalCoeff[4] != 0 {
				bS[3].Left = 2
			} else {
				bS[3].Left = 0
			}
			if mb.TotalCoeff[3] != 0 || mb.TotalCoeff[2] != 0 {
				bS[5].Left = 2
			} else {
				bS[5].Left = 0
			}
			if mb.TotalCoeff[6] != 0 || mb.TotalCoeff[3] != 0 {
				bS[6].Left = 2
			} else {
				bS[6].Left = 0
			}
			if mb.TotalCoeff[7] != 0 || mb.TotalCoeff[6] != 0 {
				bS[7].Left = 2
			} else {
				bS[7].Left = 0
			}
			if mb.TotalCoeff[9] != 0 || mb.TotalCoeff[8] != 0 {
				bS[9].Left = 2
			} else {
				bS[9].Left = 0
			}
			if mb.TotalCoeff[12] != 0 || mb.TotalCoeff[9] != 0 {
				bS[10].Left = 2
			} else {
				bS[10].Left = 0
			}
			if mb.TotalCoeff[13] != 0 || mb.TotalCoeff[12] != 0 {
				bS[11].Left = 2
			} else {
				bS[11].Left = 0
			}
			if mb.TotalCoeff[11] != 0 || mb.TotalCoeff[10] != 0 {
				bS[13].Left = 2
			} else {
				bS[13].Left = 0
			}
			if mb.TotalCoeff[14] != 0 || mb.TotalCoeff[11] != 0 {
				bS[14].Left = 2
			} else {
				bS[14].Left = 0
			}
			if mb.TotalCoeff[15] != 0 || mb.TotalCoeff[14] != 0 {
				bS[15].Left = 2
			} else {
				bS[15].Left = 0
			}
		} else if mb.MbType == P_L0_L0_8x16 {
			// 8x16 帧间宏块:仅中间垂直边的参考地址与运动向量可不同,
			// 其余左边与全部内部上边只检查系数
			if mb.TotalCoeff[2] != 0 || mb.TotalCoeff[0] != 0 {
				bS[4].Top = 2
			} else {
				bS[4].Top = 0
			}
			if mb.TotalCoeff[3] != 0 || mb.TotalCoeff[1] != 0 {
				bS[5].Top = 2
			} else {
				bS[5].Top = 0
			}
			if mb.TotalCoeff[6] != 0 || mb.TotalCoeff[4] != 0 {
				bS[6].Top = 2
			} else {
				bS[6].Top = 0
			}
			if mb.TotalCoeff[7] != 0 || mb.TotalCoeff[5] != 0 {
				bS[7].Top = 2
			} else {
				bS[7].Top = 0
			}
			if mb.TotalCoeff[8] != 0 || mb.TotalCoeff[2] != 0 {
				bS[8].Top = 2
			} else {
				bS[8].Top = 0
			}
			if mb.TotalCoeff[9] != 0 || mb.TotalCoeff[3] != 0 {
				bS[9].Top = 2
			} else {
				bS[9].Top = 0
			}
			if mb.TotalCoeff[12] != 0 || mb.TotalCoeff[6] != 0 {
				bS[10].Top = 2
			} else {
				bS[10].Top = 0
			}
			if mb.TotalCoeff[13] != 0 || mb.TotalCoeff[7] != 0 {
				bS[11].Top = 2
			} else {
				bS[11].Top = 0
			}
			if mb.TotalCoeff[10] != 0 || mb.TotalCoeff[8] != 0 {
				bS[12].Top = 2
			} else {
				bS[12].Top = 0
			}
			if mb.TotalCoeff[11] != 0 || mb.TotalCoeff[9] != 0 {
				bS[13].Top = 2
			} else {
				bS[13].Top = 0
			}
			if mb.TotalCoeff[14] != 0 || mb.TotalCoeff[12] != 0 {
				bS[14].Top = 2
			} else {
				bS[14].Top = 0
			}
			if mb.TotalCoeff[15] != 0 || mb.TotalCoeff[13] != 0 {
				bS[15].Top = 2
			} else {
				bS[15].Top = 0
			}

			if mb.TotalCoeff[1] != 0 || mb.TotalCoeff[0] != 0 {
				bS[1].Left = 2
			} else {
				bS[1].Left = 0
			}
			if mb.TotalCoeff[5] != 0 || mb.TotalCoeff[4] != 0 {
				bS[3].Left = 2
			} else {
				bS[3].Left = 0
			}
			if mb.TotalCoeff[3] != 0 || mb.TotalCoeff[2] != 0 {
				bS[5].Left = 2
			} else {
				bS[5].Left = 0
			}
			if mb.TotalCoeff[7] != 0 || mb.TotalCoeff[6] != 0 {
				bS[7].Left = 2
			} else {
				bS[7].Left = 0
			}
			if mb.TotalCoeff[9] != 0 || mb.TotalCoeff[8] != 0 {
				bS[9].Left = 2
			} else {
				bS[9].Left = 0
			}
			if mb.TotalCoeff[13] != 0 || mb.TotalCoeff[12] != 0 {
				bS[11].Left = 2
			} else {
				bS[11].Left = 0
			}
			if mb.TotalCoeff[11] != 0 || mb.TotalCoeff[10] != 0 {
				bS[13].Left = 2
			} else {
				bS[13].Left = 0
			}
			if mb.TotalCoeff[15] != 0 || mb.TotalCoeff[14] != 0 {
				bS[15].Left = 2
			} else {
				bS[15].Left = 0
			}
			bS[2].Left = innerBoundaryStrength(mb, 4, 1)
			bS[6].Left = innerBoundaryStrength(mb, 6, 3)
			bS[10].Left = innerBoundaryStrength(mb, 12, 9)
			bS[14].Left = innerBoundaryStrength(mb, 14, 11)
		} else {
			bS[4].Top = innerBoundaryStrength(mb, mb4x4Index[4], mb4x4Index[0])
			bS[5].Top = innerBoundaryStrength(mb, mb4x4Index[5], mb4x4Index[1])
			bS[6].Top = innerBoundaryStrength(mb, mb4x4Index[6], mb4x4Index[2])
			bS[7].Top = innerBoundaryStrength(mb, mb4x4Index[7], mb4x4Index[3])
			bS[8].Top = innerBoundaryStrength(mb, mb4x4Index[8], mb4x4Index[4])
			bS[9].Top = innerBoundaryStrength(mb, mb4x4Index[9], mb4x4Index[5])
			bS[10].Top = innerBoundaryStrength(mb, mb4x4Index[10], mb4x4Index[6])
			bS[11].Top = innerBoundaryStrength(mb, mb4x4Index[11], mb4x4Index[7])
			bS[12].Top = innerBoundaryStrength(mb, mb4x4Index[12], mb4x4Index[8])
			bS[13].Top = innerBoundaryStrength(mb, mb4x4Index[13], mb4x4Index[9])
			bS[14].Top = innerBoundaryStrength(mb, mb4x4Index[14], mb4x4Index[10])
			bS[15].Top = innerBoundaryStrength(mb, mb4x4Index[15], mb4x4Index[11])

			bS[1].Left = innerBoundaryStrength(mb, mb4x4Index[1], mb4x4Index[0])
			bS[2].Left = innerBoundaryStrength(mb, mb4x4Index[2], mb4x4Index[1])
			bS[3].Left = innerBoundaryStrength(mb, mb4x4Index[3], mb4x4Index[2])
			bS[5].Left = innerBoundaryStrength(mb, mb4x4Index[5], mb4x4Index[4])
			bS[6].Left = innerBoundaryStrength(mb, mb4x4Index[6], mb4x4Index[5])
			bS[7].Left = innerBoundaryStrength(mb, mb4x4Index[7], mb4x4Index[6])
			bS[9].Left = innerBoundaryStrength(mb, mb4x4Index[9], mb4x4Index[8])
			bS[10].Left = innerBoundaryStrength(mb, mb4x4Index[10], mb4x4Index[9])
			bS[11].Left = innerBoundaryStrength(mb, mb4x4Index[11], mb4x4Index[10])
			bS[13].Left = innerBoundaryStrength(mb, mb4x4Index[13], mb4x4Index[12])
			bS[14].Left = innerBoundaryStrength(mb, mb4x4Index[14], mb4x4Index[13])
			bS[15].Left = innerBoundaryStrength(mb, mb4x4Index[15], mb4x4Index[14])
		}
		if nonZeroBs == HANTRO_FALSE &&
			(bS[4].Top != 0 || bS[5].Top != 0 || bS[6].Top != 0 || bS[7].Top != 0 ||
				bS[8].Top != 0 || bS[9].Top != 0 || bS[10].Top != 0 || bS[11].Top != 0 ||
				bS[12].Top != 0 || bS[13].Top != 0 || bS[14].Top != 0 || bS[15].Top != 0 ||
				bS[1].Left != 0 || bS[2].Left != 0 || bS[3].Left != 0 ||
				bS[5].Left != 0 || bS[6].Left != 0 || bS[7].Left != 0 ||
				bS[9].Left != 0 || bS[10].Left != 0 || bS[11].Left != 0 ||
				bS[13].Left != 0 || bS[14].Left != 0 || bS[15].Left != 0) {
			nonZeroBs = HANTRO_TRUE
		}
	}

	return nonZeroBs

}

// getLumaEdgeThresholds 计算宏块内部、左、上亮度边的 alpha、beta 与 tc0 阈值。
// C: h264bsd_deblocking.c 1390 行 GetLumaEdgeThresholds
func getLumaEdgeThresholds(
	thresholds []edgeThresholdT,
	mb *MbStorageT,
	filteringFlags u32) {

	var indexA, indexB u32
	var qpAv, qp, qpTmp u32

	qp = mb.QpY

	indexA = u32(CLIP3(0, 51, i32(qp)+mb.FilterOffsetA))
	indexB = u32(CLIP3(0, 51, i32(qp)+mb.FilterOffsetB))

	thresholds[INNER].Alpha = u32(alphas[indexA])
	thresholds[INNER].Beta = u32(betas[indexB])
	thresholds[INNER].Tc0 = tc0[indexA][:]

	if filteringFlags&FILTER_TOP_EDGE != 0 {
		qpTmp = mb.MbB.QpY
		if qpTmp != qp {
			qpAv = (qp + qpTmp + 1) >> 1

			indexA = u32(CLIP3(0, 51, i32(qpAv)+mb.FilterOffsetA))
			indexB = u32(CLIP3(0, 51, i32(qpAv)+mb.FilterOffsetB))

			thresholds[TOP].Alpha = u32(alphas[indexA])
			thresholds[TOP].Beta = u32(betas[indexB])
			thresholds[TOP].Tc0 = tc0[indexA][:]
		} else {
			thresholds[TOP].Alpha = thresholds[INNER].Alpha
			thresholds[TOP].Beta = thresholds[INNER].Beta
			thresholds[TOP].Tc0 = thresholds[INNER].Tc0
		}
	}
	if filteringFlags&FILTER_LEFT_EDGE != 0 {
		qpTmp = mb.MbA.QpY
		if qpTmp != qp {
			qpAv = (qp + qpTmp + 1) >> 1

			indexA = u32(CLIP3(0, 51, i32(qpAv)+mb.FilterOffsetA))
			indexB = u32(CLIP3(0, 51, i32(qpAv)+mb.FilterOffsetB))

			thresholds[LEFT].Alpha = u32(alphas[indexA])
			thresholds[LEFT].Beta = u32(betas[indexB])
			thresholds[LEFT].Tc0 = tc0[indexA][:]
		} else {
			thresholds[LEFT].Alpha = thresholds[INNER].Alpha
			thresholds[LEFT].Beta = thresholds[INNER].Beta
			thresholds[LEFT].Tc0 = thresholds[INNER].Tc0
		}
	}

}

// getChromaEdgeThresholds 计算宏块内部、左、上色度边的 alpha、beta 与 tc0 阈值;
// chromaQpIndexOffset 为色度 QP 偏移,QP 先经 H264bsdQpC 表映射。
// C: h264bsd_deblocking.c 1469 行 GetChromaEdgeThresholds
func getChromaEdgeThresholds(
	thresholds []edgeThresholdT,
	mb *MbStorageT,
	filteringFlags u32,
	chromaQpIndexOffset i32) {

	var indexA, indexB u32
	var qpAv, qp, qpTmp u32

	qp = mb.QpY
	qp = H264bsdQpC[int(CLIP3(0, 51, i32(qp)+chromaQpIndexOffset))]

	indexA = u32(CLIP3(0, 51, i32(qp)+mb.FilterOffsetA))
	indexB = u32(CLIP3(0, 51, i32(qp)+mb.FilterOffsetB))

	thresholds[INNER].Alpha = u32(alphas[indexA])
	thresholds[INNER].Beta = u32(betas[indexB])
	thresholds[INNER].Tc0 = tc0[indexA][:]

	if filteringFlags&FILTER_TOP_EDGE != 0 {
		qpTmp = mb.MbB.QpY
		if qpTmp != mb.QpY {
			qpTmp = H264bsdQpC[int(CLIP3(0, 51, i32(qpTmp)+chromaQpIndexOffset))]
			qpAv = (qp + qpTmp + 1) >> 1

			indexA = u32(CLIP3(0, 51, i32(qpAv)+mb.FilterOffsetA))
			indexB = u32(CLIP3(0, 51, i32(qpAv)+mb.FilterOffsetB))

			thresholds[TOP].Alpha = u32(alphas[indexA])
			thresholds[TOP].Beta = u32(betas[indexB])
			thresholds[TOP].Tc0 = tc0[indexA][:]
		} else {
			thresholds[TOP].Alpha = thresholds[INNER].Alpha
			thresholds[TOP].Beta = thresholds[INNER].Beta
			thresholds[TOP].Tc0 = thresholds[INNER].Tc0
		}
	}
	if filteringFlags&FILTER_LEFT_EDGE != 0 {
		qpTmp = mb.MbA.QpY
		if qpTmp != mb.QpY {
			qpTmp = H264bsdQpC[int(CLIP3(0, 51, i32(qpTmp)+chromaQpIndexOffset))]
			qpAv = (qp + qpTmp + 1) >> 1

			indexA = u32(CLIP3(0, 51, i32(qpAv)+mb.FilterOffsetA))
			indexB = u32(CLIP3(0, 51, i32(qpAv)+mb.FilterOffsetB))

			thresholds[LEFT].Alpha = u32(alphas[indexA])
			thresholds[LEFT].Beta = u32(betas[indexB])
			thresholds[LEFT].Tc0 = tc0[indexA][:]
		} else {
			thresholds[LEFT].Alpha = thresholds[INNER].Alpha
			thresholds[LEFT].Beta = thresholds[INNER].Beta
			thresholds[LEFT].Tc0 = thresholds[INNER].Tc0
		}
	}

}

// filterLuma 滤波宏块的全部亮度边:每块行先滤全部垂直边,再滤水平边;
// 首轮 offset 取 TOP(宏块上边缘),其余轮取 INNER。bS 以 4 个一组对应一行 4x4 块。
// C: h264bsd_deblocking.c 1551 行 FilterLuma
func filterLuma(
	data []u8,
	pos int,
	bS []bST,
	thresholds []edgeThresholdT,
	width u32) {

	var tmpIdx int
	ptrPos := pos
	tmpIdx = 0

	offset := TOP

	// 逐块行循环:先滤该行全部垂直边,再滤各行水平边
	// (C: for (vblock = 4; vblock--;),共 4 轮,体内 vblock 依次为 3..0)
	for vblock := u32(4); vblock != 0; vblock-- {
		// bS 为零的边不滤波;第一组 FilterVerLumaEdge 处理宏块左边缘,
		// 其余处理内部边
		if bS[tmpIdx+0].Left != 0 {
			filterVerLumaEdge(data, ptrPos, bS[tmpIdx+0].Left, &thresholds[LEFT], width)
		}
		if bS[tmpIdx+1].Left != 0 {
			filterVerLumaEdge(data, ptrPos+4, bS[tmpIdx+1].Left, &thresholds[INNER], width)
		}
		if bS[tmpIdx+2].Left != 0 {
			filterVerLumaEdge(data, ptrPos+8, bS[tmpIdx+2].Left, &thresholds[INNER], width)
		}
		if bS[tmpIdx+3].Left != 0 {
			filterVerLumaEdge(data, ptrPos+12, bS[tmpIdx+3].Left, &thresholds[INNER], width)
		}

		// 一行四条水平边 bS 全相等时用 filterHorLuma 一次处理,
		// 否则逐条用 filterHorLumaEdge
		if bS[tmpIdx+0].Top == bS[tmpIdx+1].Top && bS[tmpIdx+1].Top == bS[tmpIdx+2].Top &&
			bS[tmpIdx+2].Top == bS[tmpIdx+3].Top {
			if bS[tmpIdx+0].Top != 0 {
				filterHorLuma(data, ptrPos, bS[tmpIdx+0].Top, &thresholds[offset], i32(width))
			}
		} else {
			if bS[tmpIdx+0].Top != 0 {
				filterHorLumaEdge(data, ptrPos, bS[tmpIdx+0].Top, &thresholds[offset],
					i32(width))
			}
			if bS[tmpIdx+1].Top != 0 {
				filterHorLumaEdge(data, ptrPos+4, bS[tmpIdx+1].Top, &thresholds[offset],
					i32(width))
			}
			if bS[tmpIdx+2].Top != 0 {
				filterHorLumaEdge(data, ptrPos+8, bS[tmpIdx+2].Top, &thresholds[offset],
					i32(width))
			}
			if bS[tmpIdx+3].Top != 0 {
				filterHorLumaEdge(data, ptrPos+12, bS[tmpIdx+3].Top, &thresholds[offset],
					i32(width))
			}
		}

		// 前进 4 个像素行,即下一行 4x4 块
		ptrPos += int(width) * 4
		tmpIdx += 4
		offset = INNER
	}
}

// filterChroma 滤波宏块的全部色度边,cb/cr 两组色度平面并行处理;
// 色度使用亮度边计算出的 bS 值,每个 bS 只作用于 4 像素边中的 2 像素。
// C: h264bsd_deblocking.c 1633 行 FilterChroma
func filterChroma(
	data []u8,
	cbPos int,
	crPos int,
	bS []bST,
	thresholds []edgeThresholdT,
	width u32) {

	tmpIdx := 0
	offset := TOP

	// 逐块行循环(C: for (vblock = 0; vblock < 2; vblock++),共 2 轮)
	for vblock := u32(0); vblock < 2; vblock++ {
		// bS 为零的边不滤波;第一、二组 FilterVerChromaEdge 处理宏块左边缘,
		// 其余处理内部边
		if bS[tmpIdx+0].Left != 0 {
			filterVerChromaEdge(data, cbPos, bS[tmpIdx+0].Left, &thresholds[LEFT], width)
			filterVerChromaEdge(data, crPos, bS[tmpIdx+0].Left, &thresholds[LEFT], width)
		}
		if bS[tmpIdx+4].Left != 0 {
			filterVerChromaEdge(data, cbPos+2*int(width), bS[tmpIdx+4].Left, &thresholds[LEFT],
				width)
			filterVerChromaEdge(data, crPos+2*int(width), bS[tmpIdx+4].Left, &thresholds[LEFT],
				width)
		}
		if bS[tmpIdx+2].Left != 0 {
			filterVerChromaEdge(data, cbPos+4, bS[tmpIdx+2].Left, &thresholds[INNER],
				width)
			filterVerChromaEdge(data, crPos+4, bS[tmpIdx+2].Left, &thresholds[INNER],
				width)
		}
		if bS[tmpIdx+6].Left != 0 {
			filterVerChromaEdge(data, cbPos+2*int(width)+4, bS[tmpIdx+6].Left,
				&thresholds[INNER], width)
			filterVerChromaEdge(data, crPos+2*int(width)+4, bS[tmpIdx+6].Left,
				&thresholds[INNER], width)
		}

		// 一行四条水平边 bS 全相等时用 filterHorChroma 一次处理,
		// 否则逐条用 filterHorChromaEdge
		if bS[tmpIdx+0].Top == bS[tmpIdx+1].Top && bS[tmpIdx+1].Top == bS[tmpIdx+2].Top &&
			bS[tmpIdx+2].Top == bS[tmpIdx+3].Top {
			if bS[tmpIdx+0].Top != 0 {
				filterHorChroma(data, cbPos, bS[tmpIdx+0].Top, &thresholds[offset],
					i32(width))
				filterHorChroma(data, crPos, bS[tmpIdx+0].Top, &thresholds[offset],
					i32(width))
			}
		} else {
			if bS[tmpIdx+0].Top != 0 {
				filterHorChromaEdge(data, cbPos, bS[tmpIdx+0].Top, &thresholds[offset],
					i32(width))
				filterHorChromaEdge(data, crPos, bS[tmpIdx+0].Top, &thresholds[offset],
					i32(width))
			}
			if bS[tmpIdx+1].Top != 0 {
				filterHorChromaEdge(data, cbPos+2, bS[tmpIdx+1].Top, &thresholds[offset],
					i32(width))
				filterHorChromaEdge(data, crPos+2, bS[tmpIdx+1].Top, &thresholds[offset],
					i32(width))
			}
			if bS[tmpIdx+2].Top != 0 {
				filterHorChromaEdge(data, cbPos+4, bS[tmpIdx+2].Top, &thresholds[offset],
					i32(width))
				filterHorChromaEdge(data, crPos+4, bS[tmpIdx+2].Top, &thresholds[offset],
					i32(width))
			}
			if bS[tmpIdx+3].Top != 0 {
				filterHorChromaEdge(data, cbPos+6, bS[tmpIdx+3].Top, &thresholds[offset],
					i32(width))
				filterHorChromaEdge(data, crPos+6, bS[tmpIdx+3].Top, &thresholds[offset],
					i32(width))
			}
		}

		tmpIdx += 8
		cbPos += int(width) * 4
		crPos += int(width) * 4
		offset = INNER
	}
}

// ---------------------------------------------------------------------------
// 集成合并说明(跨模块符号):
//   - H264bsdClip[1280]u8:C 定义于 h264bsd_intra_prediction.c 91 行,
//     types.go 未指定归属代理,全包暂由本文件定义(init 中填充);
//   - H264bsdQpC[52]u32:C 定义于 h264bsd_util.c 53 行,已由
//     neighbour_poc_util_image.go 定义,本文件直接引用;
//   - H264bsdNumMbPart(mbType):C 定义于 h264bsd_macroblock_layer.c 282 行,
//     已由 mblayer.go 定义,本文件直接引用。
// ---------------------------------------------------------------------------
