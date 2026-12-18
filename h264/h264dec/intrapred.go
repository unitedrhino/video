// Package h264dec - 帧内预测模块:处理帧内宏块的亮度 16x16/4x4 与色度 8x8 预测,
// 把残差叠加进预测结果,并写入输出图像。
//
// Ported from h264bsd (Android Open Source Project, Apache 2.0) via oneam/h264bsd。
// 对应 C 文件清单:
//   - .reference/h264bsd/src/h264bsd_intra_prediction.c(全部函数与常量表)
//   - .reference/h264bsd/src/h264bsd_intra_prediction.h(接口语义确认)
//
// 编译配置:取默认构建路径,H264DEC_OMXDL 加速分支不翻译。
// 全文件各函数中的 ASSERT() 调试断言已按移植约定删除,不再逐处标注。
package h264dec

import ()

// ---------------------------------------------------------------------------
// 模块常量表(非 static,供其他模块引用)
// ---------------------------------------------------------------------------

// H264bsdBlockX 各 4x4 子块在宏块内的 x 坐标(C: h264bsd_intra_prediction.c 86 行)。
var H264bsdBlockX = [16]u32{0, 4, 0, 4, 8, 12, 8, 12, 0, 4, 0, 4, 8, 12, 8, 12}

// H264bsdBlockY 各 4x4 子块在宏块内的 y 坐标(C: h264bsd_intra_prediction.c 88 行)。
var H264bsdBlockY = [16]u32{0, 0, 4, 4, 0, 0, 4, 4, 8, 8, 12, 12, 8, 8, 12, 12}

// H264bsdClip 像素裁剪表:索引 i 给出 clip 到 [0,255] 的结果,布局为
// [0..511]=0、[512..767]=i-512、[768..1279]=255;使用方以 +512 为零点取表,
// 使索引可直接容纳 [-512,767] 的预测+残差加法结果
// (C: h264bsd_intra_prediction.c 91 行)。
var H264bsdClip = [1280]u8{
	// 0 x 512(C: 93-108 行)
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	// 0..255 递增(C: 109-124 行)
	0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15,
	16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30, 31,
	32, 33, 34, 35, 36, 37, 38, 39, 40, 41, 42, 43, 44, 45, 46, 47,
	48, 49, 50, 51, 52, 53, 54, 55, 56, 57, 58, 59, 60, 61, 62, 63,
	64, 65, 66, 67, 68, 69, 70, 71, 72, 73, 74, 75, 76, 77, 78, 79,
	80, 81, 82, 83, 84, 85, 86, 87, 88, 89, 90, 91, 92, 93, 94, 95,
	96, 97, 98, 99, 100, 101, 102, 103, 104, 105, 106, 107, 108, 109, 110, 111,
	112, 113, 114, 115, 116, 117, 118, 119, 120, 121, 122, 123, 124, 125, 126, 127,
	128, 129, 130, 131, 132, 133, 134, 135, 136, 137, 138, 139, 140, 141, 142, 143,
	144, 145, 146, 147, 148, 149, 150, 151, 152, 153, 154, 155, 156, 157, 158, 159,
	160, 161, 162, 163, 164, 165, 166, 167, 168, 169, 170, 171, 172, 173, 174, 175,
	176, 177, 178, 179, 180, 181, 182, 183, 184, 185, 186, 187, 188, 189, 190, 191,
	192, 193, 194, 195, 196, 197, 198, 199, 200, 201, 202, 203, 204, 205, 206, 207,
	208, 209, 210, 211, 212, 213, 214, 215, 216, 217, 218, 219, 220, 221, 222, 223,
	224, 225, 226, 227, 228, 229, 230, 231, 232, 233, 234, 235, 236, 237, 238, 239,
	240, 241, 242, 243, 244, 245, 246, 247, 248, 249, 250, 251, 252, 253, 254, 255,
	// 255 x 512(C: 125-156 行)
	255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255,
	255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255,
	255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255,
	255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255,
	255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255,
	255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255,
	255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255,
	255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255,
	255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255,
	255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255,
	255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255,
	255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255,
	255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255,
	255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255,
	255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255,
	255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255,
}

// Get_h264bsdClip 返回像素裁剪表切片,供其他模块(变换/重建等)使用。
// C 中返回 h264bsdClip 指针,Go 以全表切片等价表达。
// C: h264bsd_intra_prediction.c 159 行 get_h264bsdClip
func Get_h264bsdClip() []u8 {
	return H264bsdClip[:]
}

// ---------------------------------------------------------------------------
// 主流程函数
// ---------------------------------------------------------------------------

// H264bsdIntraPrediction 处理一个帧内宏块:按宏块类型执行 16x16 或 4x4 亮度
// 帧内预测与色度帧内预测,叠加残差后把最终宏块(预测+残差)写入输出图像。
// 参数 pMb 宏块状态(intra4x4PredMode 会被更新);mbLayer 码流解析出的宏块层;
// image 输出图像;mbNum 当前宏块序号;constrainedIntraPred 受限帧内预测标志;
// data 输出宏块缓冲(256 字节亮度 + 128 字节色度)。
// 返回 HANTRO_OK 成功;HANTRO_NOK 预测模式所需邻居不可用。
// C: h264bsd_intra_prediction.c 478 行 h264bsdIntraPrediction
func H264bsdIntraPrediction(pMb *MbStorageT, mbLayer *MacroblockLayerT,
	image *ImageT, mbNum u32, constrainedIntraPred u32, data []u8) u32 {

	// pelAbove/pelLeft 保存当前宏块上方与左侧样点;above 数组还包含左上 1 个
	// 样点及右上 4 个样点(后者仅亮度)(C: 484-489 行)
	// lumD + lumB + lumC + cbD + cbB + crD + crB
	var pelAbove [1 + 16 + 4 + 1 + 8 + 1 + 8]u8
	// lumA + cbA + crA
	var pelLeft [16 + 8 + 8]u8
	var tmp u32

	H264bsdGetNeighbourPels(image, pelAbove[:], pelLeft[:], mbNum)

	if H264bsdMbPartPredMode(pMb.MbType) == PRED_MODE_INTRA16x16 {
		tmp = H264bsdIntra16x16Prediction(pMb, data, mbLayer.Residual.Level[:],
			pelAbove[:], pelLeft[:], constrainedIntraPred)
		if tmp != HANTRO_OK {
			return tmp
		}
	} else {
		tmp = H264bsdIntra4x4Prediction(pMb, data, mbLayer,
			pelAbove[:], pelLeft[:], constrainedIntraPred)
		if tmp != HANTRO_OK {
			return tmp
		}
	}

	tmp = H264bsdIntraChromaPrediction(pMb, data[256:],
		mbLayer.Residual.Level[16:], pelAbove[21:], pelLeft[16:],
		mbLayer.MbPred.IntraChromaPredMode, constrainedIntraPred)
	if tmp != HANTRO_OK {
		return tmp
	}

	// decoded > 1 表示该宏块此前已成功解码并写入输出,不重复写(C: 524-527 行)
	if pMb.Decoded > 1 {
		return HANTRO_OK
	}

	H264bsdWriteMacroblock(image, data)

	return HANTRO_OK
}

// H264bsdGetNeighbourPels 从相邻宏块取像素值填入 above 与 left 数组。
// 参数 image 当前图像;above 上方样点数组(39 字节);left 左侧样点数组
// (32 字节);mbNum 当前宏块序号(0 号宏块无邻居,直接返回)。
// C: h264bsd_intra_prediction.c 545 行 h264bsdGetNeighbourPels
func H264bsdGetNeighbourPels(image *ImageT, above []u8, left []u8, mbNum u32) {

	// C: u32 i; u32 width, picSize; u8 *ptr, *tmp; u32 row, col;
	// C 指针游标 above/left/ptr/tmp 以显式偏移变量表达
	var width, picSize u32
	var row, col u32
	aboveOff := 0
	leftOff := 0

	if mbNum == 0 {
		return
	}

	width = image.Width
	picSize = width * image.Height
	row = mbNum / width
	col = mbNum - row*width

	width *= 16
	ptr := int(row)*16*int(width) + int(col)*16

	// 最右列宏块的右上样点、最左列的左上样点本身无意义,
	// 但实际使用由预测阶段的邻居可用性控制(C: 573-577 行)
	if row != 0 {
		tmp := ptr - (int(width) + 1)
		for i := u32(21); i != 0; i-- {
			above[aboveOff] = image.Data[tmp]
			aboveOff++
			tmp++
		}
	}

	if col != 0 {
		ptr--
		for i := u32(16); i != 0; i-- {
			left[leftOff] = image.Data[ptr]
			leftOff++
			ptr += int(width)
		}
	}

	width >>= 1
	ptr = int(picSize)*256 + int(row)*8*int(width) + int(col)*8

	if row != 0 {
		tmp := ptr - (int(width) + 1)
		for i := u32(9); i != 0; i-- {
			above[aboveOff] = image.Data[tmp]
			aboveOff++
			tmp++
		}
		// 跨过 Cb 平面取 Cr 平面对应位置(Cb 平面大小为 picSize*64 字节)
		tmp += int(picSize)*64 - 9
		for i := u32(9); i != 0; i-- {
			above[aboveOff] = image.Data[tmp]
			aboveOff++
			tmp++
		}
	}

	if col != 0 {
		ptr--
		for i := u32(8); i != 0; i-- {
			left[leftOff] = image.Data[ptr]
			leftOff++
			ptr += int(width)
		}
		ptr += int(picSize)*64 - 8*int(width)
		for i := u32(8); i != 0; i-- {
			left[leftOff] = image.Data[ptr]
			leftOff++
			ptr += int(width)
		}
	}
}

// H264bsdIntra16x16Prediction 对亮度执行 Intra16x16 帧内预测并把 16 个 4x4 块的
// 残差叠加进预测结果,结果存于宏块数组 data。
// 参数 residual 为 16 个块的残差系数(C: i32 residual[][16],指向 level[0]);
// above/left 为整宏块邻域样点。
// 返回 HANTRO_OK 成功;HANTRO_NOK 预测模式所需邻居不可用。
// C: h264bsd_intra_prediction.c 627 行 h264bsdIntra16x16Prediction
func H264bsdIntra16x16Prediction(pMb *MbStorageT, data []u8, residual [][16]i32,
	above []u8, left []u8, constrainedIntraPred u32) u32 {

	// C: u32 i; u32 availableA, availableB, availableD;
	var i u32
	var availableA, availableB, availableD u32

	availableA = H264bsdIsNeighbourAvailable(pMb, pMb.MbA)
	if availableA != 0 && constrainedIntraPred != 0 &&
		H264bsdMbPartPredMode(pMb.MbA.MbType) == PRED_MODE_INTER {
		availableA = HANTRO_FALSE
	}
	availableB = H264bsdIsNeighbourAvailable(pMb, pMb.MbB)
	if availableB != 0 && constrainedIntraPred != 0 &&
		H264bsdMbPartPredMode(pMb.MbB.MbType) == PRED_MODE_INTER {
		availableB = HANTRO_FALSE
	}
	availableD = H264bsdIsNeighbourAvailable(pMb, pMb.MbD)
	if availableD != 0 && constrainedIntraPred != 0 &&
		H264bsdMbPartPredMode(pMb.MbD.MbType) == PRED_MODE_INTER {
		availableD = HANTRO_FALSE
	}

	switch H264bsdPredModeIntra16x16(pMb.MbType) {
	case 0: // Intra_16x16_Vertical
		if availableB == 0 {
			return HANTRO_NOK
		}
		intra16x16VerticalPrediction(data, above[1:])
	case 1: // Intra_16x16_Horizontal
		if availableA == 0 {
			return HANTRO_NOK
		}
		intra16x16HorizontalPrediction(data, left)
	case 2: // Intra_16x16_DC
		intra16x16DcPrediction(data, above[1:], left, availableA, availableB)
	default: // case 3: Intra_16x16_Plane
		if availableA == 0 || availableB == 0 || availableD == 0 {
			return HANTRO_NOK
		}
		// aboveOff=1 对应 C 实参 above+1,函数内需访问 above[-1]
		intra16x16PlanePrediction(data, above, 1, left)
	}
	// 叠加残差
	for i = 0; i < 16; i++ {
		H264bsdAddResidual(data, residual[i][:], i)
	}

	return HANTRO_OK
}

// H264bsdIntra4x4Prediction 对亮度逐 4x4 块执行帧内预测并叠加残差,结果存于
// 宏块数组 data;各块的最终预测模式回写 pMb.Intra4x4PredMode。
// C: h264bsd_intra_prediction.c 701 行 h264bsdIntra4x4Prediction
func H264bsdIntra4x4Prediction(pMb *MbStorageT, data []u8,
	mbLayer *MacroblockLayerT, above []u8, left []u8, constrainedIntraPred u32) u32 {

	// C: u32 block; u32 mode; neighbour_t neighbour, neighbourB;
	//    mbStorage_t *nMb, *nMb2; u8 a[1+4+4], l[1+4]; u32 data4x4[4];
	//    u32 availableA, availableB, availableC, availableD;
	var block u32
	var mode u32
	var neighbour, neighbourB NeighbourT
	var nMb, nMb2 *MbStorageT
	var a [1 + 4 + 4]u8
	var l [1 + 4]u8
	// C 中为 u32 data4x4[4],仅取其 16 字节空间与对齐,(u8*) 强转后按字节访问;
	// Go 切片无对齐概念,直接以 16 字节缓冲表达
	var data4x4 [16]u8
	var availableA, availableB, availableC, availableD u32

	for block = 0; block < 16; block++ {

		neighbour = *H264bsdNeighbour4x4BlockA(block)
		nMb = H264bsdGetNeighbourMb(pMb, neighbour.Mb)
		availableA = H264bsdIsNeighbourAvailable(pMb, nMb)
		if availableA != 0 && constrainedIntraPred != 0 &&
			H264bsdMbPartPredMode(nMb.MbType) == PRED_MODE_INTER {
			availableA = HANTRO_FALSE
		}

		neighbourB = *H264bsdNeighbour4x4BlockB(block)
		nMb2 = H264bsdGetNeighbourMb(pMb, neighbourB.Mb)
		availableB = H264bsdIsNeighbourAvailable(pMb, nMb2)
		if availableB != 0 && constrainedIntraPred != 0 &&
			H264bsdMbPartPredMode(nMb2.MbType) == PRED_MODE_INTER {
			availableB = HANTRO_FALSE
		}

		// C: (u32)(availableA && availableB)
		var availAB u32
		if availableA != 0 && availableB != 0 {
			availAB = HANTRO_TRUE
		}
		mode = determineIntra4x4PredMode(mbLayer, availAB,
			&neighbour, &neighbourB, block, nMb, nMb2)
		pMb.Intra4x4PredMode[block] = u8(mode)

		neighbour = *H264bsdNeighbour4x4BlockC(block)
		nMb = H264bsdGetNeighbourMb(pMb, neighbour.Mb)
		availableC = H264bsdIsNeighbourAvailable(pMb, nMb)
		if availableC != 0 && constrainedIntraPred != 0 &&
			H264bsdMbPartPredMode(nMb.MbType) == PRED_MODE_INTER {
			availableC = HANTRO_FALSE
		}

		neighbour = *H264bsdNeighbour4x4BlockD(block)
		nMb = H264bsdGetNeighbourMb(pMb, neighbour.Mb)
		availableD = H264bsdIsNeighbourAvailable(pMb, nMb)
		if availableD != 0 && constrainedIntraPred != 0 &&
			H264bsdMbPartPredMode(nMb.MbType) == PRED_MODE_INTER {
			availableD = HANTRO_FALSE
		}

		get4x4NeighbourPels(a[:], l[:], data, above, left, block)

		switch mode {
		case 0: // Intra_4x4_Vertical
			if availableB == 0 {
				return HANTRO_NOK
			}
			intra4x4VerticalPrediction(data4x4[:], a[1:])
		case 1: // Intra_4x4_Horizontal
			if availableA == 0 {
				return HANTRO_NOK
			}
			intra4x4HorizontalPrediction(data4x4[:], l[1:])
		case 2: // Intra_4x4_DC
			intra4x4DcPrediction(data4x4[:], a[1:], l[1:],
				availableA, availableB)
		case 3: // Intra_4x4_Diagonal_Down_Left
			if availableB == 0 {
				return HANTRO_NOK
			}
			if availableC == 0 {
				// C: a[5] = a[6] = a[7] = a[8] = a[4](右上不可用时复制最右样点)
				a[5] = a[4]
				a[6] = a[4]
				a[7] = a[4]
				a[8] = a[4]
			}
			intra4x4DiagonalDownLeftPrediction(data4x4[:], a[1:])
		case 4: // Intra_4x4_Diagonal_Down_Right
			if availableA == 0 || availableB == 0 || availableD == 0 {
				return HANTRO_NOK
			}
			// 偏移 1 对应 C 实参 a+1/l+1,函数内需访问 above[-1]/left[-1]
			intra4x4DiagonalDownRightPrediction(data4x4[:], a[:], 1, l[:], 1)
		case 5: // Intra_4x4_Vertical_Right
			if availableA == 0 || availableB == 0 || availableD == 0 {
				return HANTRO_NOK
			}
			intra4x4VerticalRightPrediction(data4x4[:], a[:], 1, l[:], 1)
		case 6: // Intra_4x4_Horizontal_Down
			if availableA == 0 || availableB == 0 || availableD == 0 {
				return HANTRO_NOK
			}
			intra4x4HorizontalDownPrediction(data4x4[:], a[:], 1, l[:], 1)
		case 7: // Intra_4x4_Vertical_Left
			if availableB == 0 {
				return HANTRO_NOK
			}
			if availableC == 0 {
				a[5] = a[4]
				a[6] = a[4]
				a[7] = a[4]
				a[8] = a[4]
			}
			intra4x4VerticalLeftPrediction(data4x4[:], a[1:])
		default: // case 8: Intra_4x4_Horizontal_Up
			if availableA == 0 {
				return HANTRO_NOK
			}
			intra4x4HorizontalUpPrediction(data4x4[:], l[1:])
		}

		write4x4To16x16(data, data4x4[:], block)
		H264bsdAddResidual(data, mbLayer.Residual.Level[block][:], block)
	}

	return HANTRO_OK
}

// H264bsdIntraChromaPrediction 对两个色度分量执行帧内预测并叠加残差,结果存于
// data(128 字节,Cb 前 64 字节、Cr 后 64 字节)。
// 参数 residual 为块 16..23 的残差系数(C: i32 residual[][16],入口指向 level[16]);
// above/left 为色度邻域样点(above 自 cbD 起、left 自 cbA 起)。
// C: h264bsd_intra_prediction.c 845 行 h264bsdIntraChromaPrediction
func H264bsdIntraChromaPrediction(pMb *MbStorageT, data []u8, residual [][16]i32,
	above []u8, left []u8, predMode u32, constrainedIntraPred u32) u32 {

	// C: u32 i, comp, block; u32 availableA, availableB, availableD;
	var i, comp, block u32
	var availableA, availableB, availableD u32

	availableA = H264bsdIsNeighbourAvailable(pMb, pMb.MbA)
	if availableA != 0 && constrainedIntraPred != 0 &&
		H264bsdMbPartPredMode(pMb.MbA.MbType) == PRED_MODE_INTER {
		availableA = HANTRO_FALSE
	}
	availableB = H264bsdIsNeighbourAvailable(pMb, pMb.MbB)
	if availableB != 0 && constrainedIntraPred != 0 &&
		H264bsdMbPartPredMode(pMb.MbB.MbType) == PRED_MODE_INTER {
		availableB = HANTRO_FALSE
	}
	availableD = H264bsdIsNeighbourAvailable(pMb, pMb.MbD)
	if availableD != 0 && constrainedIntraPred != 0 &&
		H264bsdMbPartPredMode(pMb.MbD.MbType) == PRED_MODE_INTER {
		availableD = HANTRO_FALSE
	}

	for comp, block = 0, 16; comp < 2; comp++ {
		switch predMode {
		case 0: // Intra_Chroma_DC
			intraChromaDcPrediction(data, above[1:], left, availableA,
				availableB)
		case 1: // Intra_Chroma_Horizontal
			if availableA == 0 {
				return HANTRO_NOK
			}
			intraChromaHorizontalPrediction(data, left)
		case 2: // Intra_Chroma_Vertical
			if availableB == 0 {
				return HANTRO_NOK
			}
			intraChromaVerticalPrediction(data, above[1:])
		default: // case 3: Intra_Chroma_Plane
			if availableA == 0 || availableB == 0 || availableD == 0 {
				return HANTRO_NOK
			}
			// aboveOff=1 对应 C 实参 above+1,函数内需访问 above[-1]
			intraChromaPlanePrediction(data, above, 1, left)
		}
		for i = 0; i < 4; i++ {
			H264bsdAddResidual(data, residual[i][:], block)
			block++
		}

		// 推进指针(C: data += 64; above += 9; left += 8; residual += 4)
		data = data[64:]
		above = above[9:]
		left = left[8:]
		residual = residual[4:]
	}

	return HANTRO_OK
}

// H264bsdAddResidual 把一个 4x4 块的残差叠加进宏块数组 data 中的预测值,
// 结果(预测+残差,经裁剪表限幅)写回 data。
// 参数 residual 该块 16 个系数;blockNum 全宏块块序号(0..23,0..15 亮度、
// 16..19 Cb、20..23 Cr)。
// C 中 RANGE_CHECK_ARRAY(residual, -512, 511, 16) 为调试检查,已删除;
// clp 索引依赖 residual ∈ [-512,511],越界在 C 中为未定义行为、Go 中为 panic。
// C: h264bsd_intra_prediction.c 927 行 h264bsdAddResidual
func H264bsdAddResidual(data []u8, residual []i32, blockNum u32) {

	// C: u32 i; u32 x, y; u32 width; i32 tmp1, tmp2, tmp3, tmp4; u8 *tmp;
	//    const u8 *clp = h264bsdClip + 512;
	var i u32
	var x, y, width u32
	var tmp1, tmp2, tmp3, tmp4 i32
	clp := H264bsdClip // C: clp = h264bsdClip + 512,负残差索引由 512 基址吸收
	// C 游标 residual++/tmp 以显式偏移变量表达
	resOff := 0
	var tmpOff int

	if IsResidualEmpty(residual) {
		return
	}

	if blockNum < 16 {
		width = 16
		x = H264bsdBlockX[blockNum]
		y = H264bsdBlockY[blockNum]
	} else {
		width = 8
		x = H264bsdBlockX[blockNum&0x3]
		y = H264bsdBlockY[blockNum&0x3]
	}

	tmpOff = int(y*width + x)
	for i = 4; i != 0; i-- {
		tmp1 = residual[resOff]
		resOff++
		tmp2 = i32(data[tmpOff+0])
		tmp3 = residual[resOff]
		resOff++
		tmp4 = i32(data[tmpOff+1])

		data[tmpOff+0] = clp[512+tmp1+tmp2]

		tmp1 = residual[resOff]
		resOff++
		tmp2 = i32(data[tmpOff+2])

		data[tmpOff+1] = clp[512+tmp3+tmp4]

		tmp3 = residual[resOff]
		resOff++
		tmp4 = i32(data[tmpOff+3])

		tmp1 = i32(clp[512+tmp1+tmp2])
		tmp3 = i32(clp[512+tmp3+tmp4])
		data[tmpOff+2] = u8(tmp1)
		data[tmpOff+3] = u8(tmp3)

		tmpOff += int(width)
	}
}

// ---------------------------------------------------------------------------
// 16x16 亮度预测模式实现
// ---------------------------------------------------------------------------

// intra16x16VerticalPrediction Intra_16x16_Vertical:每一行复制上方一行样点。
// C: h264bsd_intra_prediction.c 1000 行 Intra16x16VerticalPrediction
func intra16x16VerticalPrediction(data []u8, above []u8) {

	// C: u32 i, j; data 按游标推进,以显式偏移表达
	off := 0
	for i := u32(0); i < 16; i++ {
		for j := u32(0); j < 16; j++ {
			data[off] = above[j]
			off++
		}
	}
}

// intra16x16HorizontalPrediction Intra_16x16_Horizontal:每一行复制对应左侧样点。
// C: h264bsd_intra_prediction.c 1031 行 Intra16x16HorizontalPrediction
func intra16x16HorizontalPrediction(data []u8, left []u8) {

	// C: u32 i, j;
	off := 0
	for i := u32(0); i < 16; i++ {
		for j := u32(0); j < 16; j++ {
			data[off] = left[i]
			off++
		}
	}
}

// intra16x16DcPrediction Intra_16x16_DC:按邻居可用性求均值后填充全部 256 样点;
// availableA 左侧可用、availableB 上方可用,均不可用时填 128。
// C: h264bsd_intra_prediction.c 1062 行 Intra16x16DcPrediction
func intra16x16DcPrediction(data []u8, above []u8, left []u8, availableA u32,
	availableB u32) {

	// C: u32 i, tmp;
	var i, tmp u32

	if availableA != 0 && availableB != 0 {
		tmp = 0
		for i = 0; i < 16; i++ {
			tmp += u32(above[i]) + u32(left[i])
		}
		tmp = (tmp + 16) >> 5
	} else if availableA != 0 {
		tmp = 0
		for i = 0; i < 16; i++ {
			tmp += u32(left[i])
		}
		tmp = (tmp + 8) >> 4
	} else if availableB != 0 {
		tmp = 0
		for i = 0; i < 16; i++ {
			tmp += u32(above[i])
		}
		tmp = (tmp + 8) >> 4
	} else {
		// A、B 均不可用
		tmp = 128
	}
	for i = 0; i < 256; i++ {
		data[i] = u8(tmp)
	}
}

// intra16x16PlanePrediction Intra_16x16_Plane:按 H.264 平面预测公式生成 256 样点。
// 参数 aboveOff 为 C 指针相对 above 切片的偏移(调用方传 above+1,即 1),
// 以此表达 above[-1](宏块左上样点 p[-1,-1])的访问。
// C: h264bsd_intra_prediction.c 1113 行 Intra16x16PlanePrediction
func intra16x16PlanePrediction(data []u8, above []u8, aboveOff int, left []u8) {

	// C: i32 i, j; i32 a, b, c; i32 tmp;
	var i, j i32
	var a, b, c i32
	var tmp i32

	a = 16 * (i32(above[aboveOff+15]) + i32(left[15]))

	b = 0
	for i = 0; i < 8; i++ {
		b += (i + 1) * (i32(above[aboveOff+int(8+i)]) - i32(above[aboveOff+int(6-i)]))
	}
	b = (5*b + 32) >> 6

	c = 0
	for i = 0; i < 7; i++ {
		c += (i + 1) * (i32(left[8+i]) - i32(left[6-i]))
	}
	// p[-1,-1] 须经 above 指针访问(循环结束时 i == 7,取 left[15])
	c += (i + 1) * (i32(left[8+i]) - i32(above[aboveOff-1]))
	c = (5*c + 32) >> 6

	for i = 0; i < 16; i++ {
		for j = 0; j < 16; j++ {
			tmp = (a + b*(j-7) + c*(i-7) + 16) >> 5
			data[i*16+j] = u8(CLIP1(tmp))
		}
	}
}

// ---------------------------------------------------------------------------
// 色度预测模式实现
// ---------------------------------------------------------------------------

// intraChromaDcPrediction Intra_Chroma_DC:按邻居可用性对上下 4 行分别求均值填充;
// availableA 左侧可用、availableB 上方可用,均不可用时填 128。
// C: h264bsd_intra_prediction.c 1160 行 IntraChromaDcPrediction
func intraChromaDcPrediction(data []u8, above []u8, left []u8, availableA u32,
	availableB u32) {

	// C: u32 i; u32 tmp1, tmp2; data 按游标推进,以显式偏移表达
	var i u32
	var tmp1, tmp2 u32
	dataOff := 0

	// y = 0..3
	if availableA != 0 && availableB != 0 {
		tmp1 = u32(above[0]) + u32(above[1]) + u32(above[2]) + u32(above[3]) +
			u32(left[0]) + u32(left[1]) + u32(left[2]) + u32(left[3])
		tmp1 = (tmp1 + 4) >> 3
		tmp2 = (u32(above[4]) + u32(above[5]) + u32(above[6]) + u32(above[7]) + 2) >> 2
	} else if availableB != 0 {
		tmp1 = (u32(above[0]) + u32(above[1]) + u32(above[2]) + u32(above[3]) + 2) >> 2
		tmp2 = (u32(above[4]) + u32(above[5]) + u32(above[6]) + u32(above[7]) + 2) >> 2
	} else if availableA != 0 {
		tmp1 = (u32(left[0]) + u32(left[1]) + u32(left[2]) + u32(left[3]) + 2) >> 2
		tmp2 = tmp1
	} else {
		// A、B 均不可用
		tmp1 = 128
		tmp2 = 128
	}

	for i = 4; i != 0; i-- {
		data[dataOff] = u8(tmp1)
		dataOff++
		data[dataOff] = u8(tmp1)
		dataOff++
		data[dataOff] = u8(tmp1)
		dataOff++
		data[dataOff] = u8(tmp1)
		dataOff++
		data[dataOff] = u8(tmp2)
		dataOff++
		data[dataOff] = u8(tmp2)
		dataOff++
		data[dataOff] = u8(tmp2)
		dataOff++
		data[dataOff] = u8(tmp2)
		dataOff++
	}

	// y = 4..7
	if availableA != 0 {
		tmp1 = (u32(left[4]) + u32(left[5]) + u32(left[6]) + u32(left[7]) + 2) >> 2
		if availableB != 0 {
			tmp2 = u32(above[4]) + u32(above[5]) + u32(above[6]) + u32(above[7]) +
				u32(left[4]) + u32(left[5]) + u32(left[6]) + u32(left[7])
			tmp2 = (tmp2 + 4) >> 3
		} else {
			tmp2 = tmp1
		}
	} else if availableB != 0 {
		tmp1 = (u32(above[0]) + u32(above[1]) + u32(above[2]) + u32(above[3]) + 2) >> 2
		tmp2 = (u32(above[4]) + u32(above[5]) + u32(above[6]) + u32(above[7]) + 2) >> 2
	} else {
		tmp1 = 128
		tmp2 = 128
	}

	for i = 4; i != 0; i-- {
		data[dataOff] = u8(tmp1)
		dataOff++
		data[dataOff] = u8(tmp1)
		dataOff++
		data[dataOff] = u8(tmp1)
		dataOff++
		data[dataOff] = u8(tmp1)
		dataOff++
		data[dataOff] = u8(tmp2)
		dataOff++
		data[dataOff] = u8(tmp2)
		dataOff++
		data[dataOff] = u8(tmp2)
		dataOff++
		data[dataOff] = u8(tmp2)
		dataOff++
	}
}

// intraChromaHorizontalPrediction Intra_Chroma_Horizontal:每行复制对应左侧样点。
// C: h264bsd_intra_prediction.c 1258 行 IntraChromaHorizontalPrediction
func intraChromaHorizontalPrediction(data []u8, left []u8) {

	// C: u32 i; 游标 data/left 以显式偏移表达
	dataOff := 0
	leftOff := 0

	for i := u32(8); i != 0; i-- {
		data[dataOff] = left[leftOff]
		dataOff++
		data[dataOff] = left[leftOff]
		dataOff++
		data[dataOff] = left[leftOff]
		dataOff++
		data[dataOff] = left[leftOff]
		dataOff++
		data[dataOff] = left[leftOff]
		dataOff++
		data[dataOff] = left[leftOff]
		dataOff++
		data[dataOff] = left[leftOff]
		dataOff++
		data[dataOff] = left[leftOff]
		dataOff++
		leftOff++
	}
}

// intraChromaVerticalPrediction Intra_Chroma_Vertical:每列复制对应上方样点。
// C: h264bsd_intra_prediction.c 1293 行 IntraChromaVerticalPrediction
func intraChromaVerticalPrediction(data []u8, above []u8) {

	// C: u32 i; 游标 data/above 以显式偏移表达
	dataOff := 0
	aboveOff := 0

	for i := u32(8); i != 0; i-- {
		data[dataOff+0] = above[aboveOff]
		data[dataOff+8] = above[aboveOff]
		data[dataOff+16] = above[aboveOff]
		data[dataOff+24] = above[aboveOff]
		data[dataOff+32] = above[aboveOff]
		data[dataOff+40] = above[aboveOff]
		data[dataOff+48] = above[aboveOff]
		data[dataOff+56] = above[aboveOff]
		dataOff++
		aboveOff++
	}
}

// intraChromaPlanePrediction Intra_Chroma_Plane:8x8 平面预测。
// 参数 aboveOff 含义同 intra16x16PlanePrediction(调用方传 above+1)。
// C: h264bsd_intra_prediction.c 1328 行 IntraChromaPlanePrediction
func intraChromaPlanePrediction(data []u8, above []u8, aboveOff int, left []u8) {

	// C: u32 i; i32 a, b, c; i32 tmp; const u8 *clp = h264bsdClip + 512;
	var i u32
	var a, b, c i32
	var tmp i32
	clp := H264bsdClip[512:]
	// C 游标 data 以显式偏移表达
	dataOff := 0

	a = 16 * (i32(above[aboveOff+7]) + i32(left[7]))

	b = (i32(above[aboveOff+4]) - i32(above[aboveOff+2])) +
		2*(i32(above[aboveOff+5])-i32(above[aboveOff+1])) +
		3*(i32(above[aboveOff+6])-i32(above[aboveOff+0])) +
		4*(i32(above[aboveOff+7])-i32(above[aboveOff-1]))
	b = (17*b + 16) >> 5

	// p[-1,-1] 须经 above 指针访问
	c = (i32(left[4]) - i32(left[2])) +
		2*(i32(left[5])-i32(left[1])) +
		3*(i32(left[6])-i32(left[0])) +
		4*(i32(left[7])-i32(above[aboveOff-1]))
	c = (17*c + 16) >> 5

	a = a - 3*c + 16
	for i = 8; i != 0; i-- {
		tmp = a - 3*b
		data[dataOff] = clp[tmp>>5]
		dataOff++
		tmp += b
		data[dataOff] = clp[tmp>>5]
		dataOff++
		tmp += b
		data[dataOff] = clp[tmp>>5]
		dataOff++
		tmp += b
		data[dataOff] = clp[tmp>>5]
		dataOff++
		tmp += b
		data[dataOff] = clp[tmp>>5]
		dataOff++
		tmp += b
		data[dataOff] = clp[tmp>>5]
		dataOff++
		tmp += b
		data[dataOff] = clp[tmp>>5]
		dataOff++
		tmp += b
		data[dataOff] = clp[tmp>>5]
		dataOff++
		a += c
	}
}

// ---------------------------------------------------------------------------
// 4x4 亮度预测支持函数
// ---------------------------------------------------------------------------

// get4x4NeighbourPels 取 4x4 块的邻近样点填入 a(上方,1+4+4 字节,含左上与右上)
// 与 l(左侧,1+4 字节,含左上)。
// 参数 data 当前宏块 16x16 亮度缓冲;above/left 整宏块邻域样点;blockNum 块序号。
// C: h264bsd_intra_prediction.c 1388 行 Get4x4NeighbourPels
func get4x4NeighbourPels(a []u8, l []u8, data []u8, above []u8, left []u8,
	blockNum u32) {

	// C: u32 x, y; u8 t1, t2;
	var x, y u32
	var t1, t2 u8

	x = H264bsdBlockX[blockNum]
	y = H264bsdBlockY[blockNum]

	// A 与 D(左侧样点)
	if x == 0 {
		t1 = left[y+0]
		t2 = left[y+1]
		l[1] = t1
		l[2] = t2
		t1 = left[y+2]
		t2 = left[y+3]
		l[3] = t1
		l[4] = t2
	} else {
		t1 = data[y*16+x-1]
		t2 = data[y*16+x-1+16]
		l[1] = t1
		l[2] = t2
		t1 = data[y*16+x-1+32]
		t2 = data[y*16+x-1+48]
		l[3] = t1
		l[4] = t2
	}

	// B、C 与 D(上方样点)
	if y == 0 {
		t1 = above[x+0]
		t2 = above[x+0]
		l[0] = t1
		a[0] = t2
		t1 = above[x+1]
		t2 = above[x+2]
		a[1] = t1
		a[2] = t2
		t1 = above[x+3]
		t2 = above[x+4]
		a[3] = t1
		a[4] = t2
		t1 = above[x+5]
		t2 = above[x+6]
		a[5] = t1
		a[6] = t2
		t1 = above[x+7]
		t2 = above[x+8]
		a[7] = t1
		a[8] = t2
	} else {
		t1 = data[(y-1)*16+x+0]
		t2 = data[(y-1)*16+x+1]
		a[1] = t1
		a[2] = t2
		t1 = data[(y-1)*16+x+2]
		t2 = data[(y-1)*16+x+3]
		a[3] = t1
		a[4] = t2
		t1 = data[(y-1)*16+x+4]
		t2 = data[(y-1)*16+x+5]
		a[5] = t1
		a[6] = t2
		t1 = data[(y-1)*16+x+6]
		t2 = data[(y-1)*16+x+7]
		a[7] = t1
		a[8] = t2

		if x == 0 {
			l[0] = left[y-1]
			a[0] = left[y-1]
		} else {
			l[0] = data[(y-1)*16+x-1]
			a[0] = data[(y-1)*16+x-1]
		}
	}
}

// ---------------------------------------------------------------------------
// 4x4 亮度预测模式实现
// ---------------------------------------------------------------------------

// intra4x4VerticalPrediction Intra_4x4_Vertical:各列复制上方样点。
// C: h264bsd_intra_prediction.c 1493 行 Intra4x4VerticalPrediction
func intra4x4VerticalPrediction(data []u8, above []u8) {

	// C: u8 t1, t2;
	var t1, t2 u8

	t1 = above[0]
	t2 = above[1]
	data[0] = t1
	data[4] = t1
	data[8] = t1
	data[12] = t1
	data[1] = t2
	data[5] = t2
	data[9] = t2
	data[13] = t2
	t1 = above[2]
	t2 = above[3]
	data[2] = t1
	data[6] = t1
	data[10] = t1
	data[14] = t1
	data[3] = t2
	data[7] = t2
	data[11] = t2
	data[15] = t2
}

// intra4x4HorizontalPrediction Intra_4x4_Horizontal:各行复制左侧样点。
// C: h264bsd_intra_prediction.c 1525 行 Intra4x4HorizontalPrediction
func intra4x4HorizontalPrediction(data []u8, left []u8) {

	// C: u8 t1, t2;
	var t1, t2 u8

	t1 = left[0]
	t2 = left[1]
	data[0] = t1
	data[1] = t1
	data[2] = t1
	data[3] = t1
	data[4] = t2
	data[5] = t2
	data[6] = t2
	data[7] = t2
	t1 = left[2]
	t2 = left[3]
	data[8] = t1
	data[9] = t1
	data[10] = t1
	data[11] = t1
	data[12] = t2
	data[13] = t2
	data[14] = t2
	data[15] = t2
}

// intra4x4DcPrediction Intra_4x4_DC:按邻居可用性求均值填充;
// availableA 左侧可用、availableB 上方可用,均不可用时填 128。
// C: h264bsd_intra_prediction.c 1557 行 Intra4x4DcPrediction
func intra4x4DcPrediction(data []u8, above []u8, left []u8, availableA u32,
	availableB u32) {

	// C: u32 tmp; u8 t1, t2, t3, t4;
	var tmp u32
	var t1, t2, t3, t4 u8

	if availableA != 0 && availableB != 0 {
		t1 = above[0]
		t2 = above[1]
		t3 = above[2]
		t4 = above[3]
		tmp = u32(t1) + u32(t2) + u32(t3) + u32(t4)
		t1 = left[0]
		t2 = left[1]
		t3 = left[2]
		t4 = left[3]
		tmp += u32(t1) + u32(t2) + u32(t3) + u32(t4)
		tmp = (tmp + 4) >> 3
	} else if availableA != 0 {
		t1 = left[0]
		t2 = left[1]
		t3 = left[2]
		t4 = left[3]
		tmp = (u32(t1) + u32(t2) + u32(t3) + u32(t4) + 2) >> 2
	} else if availableB != 0 {
		t1 = above[0]
		t2 = above[1]
		t3 = above[2]
		t4 = above[3]
		tmp = (u32(t1) + u32(t2) + u32(t3) + u32(t4) + 2) >> 2
	} else {
		tmp = 128
	}

	data[0] = u8(tmp)
	data[1] = u8(tmp)
	data[2] = u8(tmp)
	data[3] = u8(tmp)
	data[4] = u8(tmp)
	data[5] = u8(tmp)
	data[6] = u8(tmp)
	data[7] = u8(tmp)
	data[8] = u8(tmp)
	data[9] = u8(tmp)
	data[10] = u8(tmp)
	data[11] = u8(tmp)
	data[12] = u8(tmp)
	data[13] = u8(tmp)
	data[14] = u8(tmp)
	data[15] = u8(tmp)
}

// intra4x4DiagonalDownLeftPrediction Intra_4x4_Diagonal_Down_Left。
// C: h264bsd_intra_prediction.c 1612 行 Intra4x4DiagonalDownLeftPrediction
func intra4x4DiagonalDownLeftPrediction(data []u8, above []u8) {

	data[0] = u8((u32(above[0]) + 2*u32(above[1]) + u32(above[2]) + 2) >> 2)
	data[1] = u8((u32(above[1]) + 2*u32(above[2]) + u32(above[3]) + 2) >> 2)
	data[4] = u8((u32(above[1]) + 2*u32(above[2]) + u32(above[3]) + 2) >> 2)
	data[2] = u8((u32(above[2]) + 2*u32(above[3]) + u32(above[4]) + 2) >> 2)
	data[5] = u8((u32(above[2]) + 2*u32(above[3]) + u32(above[4]) + 2) >> 2)
	data[8] = u8((u32(above[2]) + 2*u32(above[3]) + u32(above[4]) + 2) >> 2)
	data[3] = u8((u32(above[3]) + 2*u32(above[4]) + u32(above[5]) + 2) >> 2)
	data[6] = u8((u32(above[3]) + 2*u32(above[4]) + u32(above[5]) + 2) >> 2)
	data[9] = u8((u32(above[3]) + 2*u32(above[4]) + u32(above[5]) + 2) >> 2)
	data[12] = u8((u32(above[3]) + 2*u32(above[4]) + u32(above[5]) + 2) >> 2)
	data[7] = u8((u32(above[4]) + 2*u32(above[5]) + u32(above[6]) + 2) >> 2)
	data[10] = u8((u32(above[4]) + 2*u32(above[5]) + u32(above[6]) + 2) >> 2)
	data[13] = u8((u32(above[4]) + 2*u32(above[5]) + u32(above[6]) + 2) >> 2)
	data[11] = u8((u32(above[5]) + 2*u32(above[6]) + u32(above[7]) + 2) >> 2)
	data[14] = u8((u32(above[5]) + 2*u32(above[6]) + u32(above[7]) + 2) >> 2)
	data[15] = u8((u32(above[6]) + 3*u32(above[7]) + 2) >> 2)
}

// intra4x4DiagonalDownRightPrediction Intra_4x4_Diagonal_Down_Right。
// 参数 aboveOff/leftOff 为 C 指针相对切片的偏移(调用方传 a+1/l+1,即 1),
// 以表达 above[-1]/left[-1](左上样点)的访问。
// C: h264bsd_intra_prediction.c 1650 行 Intra4x4DiagonalDownRightPrediction
func intra4x4DiagonalDownRightPrediction(data []u8, above []u8, aboveOff int,
	left []u8, leftOff int) {

	data[0] = u8((u32(above[aboveOff+0]) + 2*u32(above[aboveOff-1]) + u32(left[leftOff+0]) + 2) >> 2)
	data[5] = u8((u32(above[aboveOff+0]) + 2*u32(above[aboveOff-1]) + u32(left[leftOff+0]) + 2) >> 2)
	data[10] = u8((u32(above[aboveOff+0]) + 2*u32(above[aboveOff-1]) + u32(left[leftOff+0]) + 2) >> 2)
	data[15] = u8((u32(above[aboveOff+0]) + 2*u32(above[aboveOff-1]) + u32(left[leftOff+0]) + 2) >> 2)
	data[1] = u8((u32(above[aboveOff-1]) + 2*u32(above[aboveOff+0]) + u32(above[aboveOff+1]) + 2) >> 2)
	data[6] = u8((u32(above[aboveOff-1]) + 2*u32(above[aboveOff+0]) + u32(above[aboveOff+1]) + 2) >> 2)
	data[11] = u8((u32(above[aboveOff-1]) + 2*u32(above[aboveOff+0]) + u32(above[aboveOff+1]) + 2) >> 2)
	data[2] = u8((u32(above[aboveOff+0]) + 2*u32(above[aboveOff+1]) + u32(above[aboveOff+2]) + 2) >> 2)
	data[7] = u8((u32(above[aboveOff+0]) + 2*u32(above[aboveOff+1]) + u32(above[aboveOff+2]) + 2) >> 2)
	data[3] = u8((u32(above[aboveOff+1]) + 2*u32(above[aboveOff+2]) + u32(above[aboveOff+3]) + 2) >> 2)
	data[4] = u8((u32(left[leftOff-1]) + 2*u32(left[leftOff+0]) + u32(left[leftOff+1]) + 2) >> 2)
	data[9] = u8((u32(left[leftOff-1]) + 2*u32(left[leftOff+0]) + u32(left[leftOff+1]) + 2) >> 2)
	data[14] = u8((u32(left[leftOff-1]) + 2*u32(left[leftOff+0]) + u32(left[leftOff+1]) + 2) >> 2)
	data[8] = u8((u32(left[leftOff+0]) + 2*u32(left[leftOff+1]) + u32(left[leftOff+2]) + 2) >> 2)
	data[13] = u8((u32(left[leftOff+0]) + 2*u32(left[leftOff+1]) + u32(left[leftOff+2]) + 2) >> 2)
	data[12] = u8((u32(left[leftOff+1]) + 2*u32(left[leftOff+2]) + u32(left[leftOff+3]) + 2) >> 2)
}

// intra4x4VerticalRightPrediction Intra_4x4_Vertical_Right。
// 参数 aboveOff/leftOff 含义同 intra4x4DiagonalDownRightPrediction。
// C: h264bsd_intra_prediction.c 1688 行 Intra4x4VerticalRightPrediction
func intra4x4VerticalRightPrediction(data []u8, above []u8, aboveOff int,
	left []u8, leftOff int) {

	data[0] = u8((u32(above[aboveOff-1]) + u32(above[aboveOff+0]) + 1) >> 1)
	data[9] = u8((u32(above[aboveOff-1]) + u32(above[aboveOff+0]) + 1) >> 1)
	data[5] = u8((u32(above[aboveOff-1]) + 2*u32(above[aboveOff+0]) + u32(above[aboveOff+1]) + 2) >> 2)
	data[14] = u8((u32(above[aboveOff-1]) + 2*u32(above[aboveOff+0]) + u32(above[aboveOff+1]) + 2) >> 2)
	data[4] = u8((u32(above[aboveOff+0]) + 2*u32(above[aboveOff-1]) + u32(left[leftOff+0]) + 2) >> 2)
	data[13] = u8((u32(above[aboveOff+0]) + 2*u32(above[aboveOff-1]) + u32(left[leftOff+0]) + 2) >> 2)
	data[1] = u8((u32(above[aboveOff+0]) + u32(above[aboveOff+1]) + 1) >> 1)
	data[10] = u8((u32(above[aboveOff+0]) + u32(above[aboveOff+1]) + 1) >> 1)
	data[6] = u8((u32(above[aboveOff+0]) + 2*u32(above[aboveOff+1]) + u32(above[aboveOff+2]) + 2) >> 2)
	data[15] = u8((u32(above[aboveOff+0]) + 2*u32(above[aboveOff+1]) + u32(above[aboveOff+2]) + 2) >> 2)
	data[2] = u8((u32(above[aboveOff+1]) + u32(above[aboveOff+2]) + 1) >> 1)
	data[11] = u8((u32(above[aboveOff+1]) + u32(above[aboveOff+2]) + 1) >> 1)
	data[7] = u8((u32(above[aboveOff+1]) + 2*u32(above[aboveOff+2]) + u32(above[aboveOff+3]) + 2) >> 2)
	data[3] = u8((u32(above[aboveOff+2]) + u32(above[aboveOff+3]) + 1) >> 1)
	data[8] = u8((u32(left[leftOff+1]) + 2*u32(left[leftOff+0]) + u32(left[leftOff-1]) + 2) >> 2)
	data[12] = u8((u32(left[leftOff+2]) + 2*u32(left[leftOff+1]) + u32(left[leftOff+0]) + 2) >> 2)
}

// intra4x4HorizontalDownPrediction Intra_4x4_Horizontal_Down。
// 参数 aboveOff/leftOff 含义同 intra4x4DiagonalDownRightPrediction。
// C: h264bsd_intra_prediction.c 1727 行 Intra4x4HorizontalDownPrediction
func intra4x4HorizontalDownPrediction(data []u8, above []u8, aboveOff int,
	left []u8, leftOff int) {

	data[0] = u8((u32(left[leftOff-1]) + u32(left[leftOff+0]) + 1) >> 1)
	data[6] = u8((u32(left[leftOff-1]) + u32(left[leftOff+0]) + 1) >> 1)
	data[5] = u8((u32(left[leftOff-1]) + 2*u32(left[leftOff+0]) + u32(left[leftOff+1]) + 2) >> 2)
	data[11] = u8((u32(left[leftOff-1]) + 2*u32(left[leftOff+0]) + u32(left[leftOff+1]) + 2) >> 2)
	data[4] = u8((u32(left[leftOff+0]) + u32(left[leftOff+1]) + 1) >> 1)
	data[10] = u8((u32(left[leftOff+0]) + u32(left[leftOff+1]) + 1) >> 1)
	data[9] = u8((u32(left[leftOff+0]) + 2*u32(left[leftOff+1]) + u32(left[leftOff+2]) + 2) >> 2)
	data[15] = u8((u32(left[leftOff+0]) + 2*u32(left[leftOff+1]) + u32(left[leftOff+2]) + 2) >> 2)
	data[8] = u8((u32(left[leftOff+1]) + u32(left[leftOff+2]) + 1) >> 1)
	data[14] = u8((u32(left[leftOff+1]) + u32(left[leftOff+2]) + 1) >> 1)
	data[13] = u8((u32(left[leftOff+1]) + 2*u32(left[leftOff+2]) + u32(left[leftOff+3]) + 2) >> 2)
	data[12] = u8((u32(left[leftOff+2]) + u32(left[leftOff+3]) + 1) >> 1)
	data[1] = u8((u32(above[aboveOff+0]) + 2*u32(above[aboveOff-1]) + u32(left[leftOff+0]) + 2) >> 2)
	data[7] = u8((u32(above[aboveOff+0]) + 2*u32(above[aboveOff-1]) + u32(left[leftOff+0]) + 2) >> 2)
	data[2] = u8((u32(above[aboveOff+1]) + 2*u32(above[aboveOff+0]) + u32(above[aboveOff-1]) + 2) >> 2)
	data[3] = u8((u32(above[aboveOff+2]) + 2*u32(above[aboveOff+1]) + u32(above[aboveOff+0]) + 2) >> 2)
}

// intra4x4VerticalLeftPrediction Intra_4x4_Vertical_Left。
// C: h264bsd_intra_prediction.c 1765 行 Intra4x4VerticalLeftPrediction
func intra4x4VerticalLeftPrediction(data []u8, above []u8) {

	data[0] = u8((u32(above[0]) + u32(above[1]) + 1) >> 1)
	data[1] = u8((u32(above[1]) + u32(above[2]) + 1) >> 1)
	data[2] = u8((u32(above[2]) + u32(above[3]) + 1) >> 1)
	data[3] = u8((u32(above[3]) + u32(above[4]) + 1) >> 1)
	data[4] = u8((u32(above[0]) + 2*u32(above[1]) + u32(above[2]) + 2) >> 2)
	data[5] = u8((u32(above[1]) + 2*u32(above[2]) + u32(above[3]) + 2) >> 2)
	data[6] = u8((u32(above[2]) + 2*u32(above[3]) + u32(above[4]) + 2) >> 2)
	data[7] = u8((u32(above[3]) + 2*u32(above[4]) + u32(above[5]) + 2) >> 2)
	data[8] = u8((u32(above[1]) + u32(above[2]) + 1) >> 1)
	data[9] = u8((u32(above[2]) + u32(above[3]) + 1) >> 1)
	data[10] = u8((u32(above[3]) + u32(above[4]) + 1) >> 1)
	data[11] = u8((u32(above[4]) + u32(above[5]) + 1) >> 1)
	data[12] = u8((u32(above[1]) + 2*u32(above[2]) + u32(above[3]) + 2) >> 2)
	data[13] = u8((u32(above[2]) + 2*u32(above[3]) + u32(above[4]) + 2) >> 2)
	data[14] = u8((u32(above[3]) + 2*u32(above[4]) + u32(above[5]) + 2) >> 2)
	data[15] = u8((u32(above[4]) + 2*u32(above[5]) + u32(above[6]) + 2) >> 2)
}

// intra4x4HorizontalUpPrediction Intra_4x4_Horizontal_Up。
// C: h264bsd_intra_prediction.c 1803 行 Intra4x4HorizontalUpPrediction
func intra4x4HorizontalUpPrediction(data []u8, left []u8) {

	data[0] = u8((u32(left[0]) + u32(left[1]) + 1) >> 1)
	data[1] = u8((u32(left[0]) + 2*u32(left[1]) + u32(left[2]) + 2) >> 2)
	data[2] = u8((u32(left[1]) + u32(left[2]) + 1) >> 1)
	data[3] = u8((u32(left[1]) + 2*u32(left[2]) + u32(left[3]) + 2) >> 2)
	data[4] = u8((u32(left[1]) + u32(left[2]) + 1) >> 1)
	data[5] = u8((u32(left[1]) + 2*u32(left[2]) + u32(left[3]) + 2) >> 2)
	data[6] = u8((u32(left[2]) + u32(left[3]) + 1) >> 1)
	data[7] = u8((u32(left[2]) + 3*u32(left[3]) + 2) >> 2)
	data[8] = u8((u32(left[2]) + u32(left[3]) + 1) >> 1)
	data[9] = u8((u32(left[2]) + 3*u32(left[3]) + 2) >> 2)
	data[10] = left[3]
	data[11] = left[3]
	data[12] = left[3]
	data[13] = left[3]
	data[14] = left[3]
	data[15] = left[3]
}

// ---------------------------------------------------------------------------
// 4x4 写回与预测模式决策
// ---------------------------------------------------------------------------

// write4x4To16x16 把 4x4 块(data4x4)写入 16x16 宏块(data)中对应位置。
// C 中经 (u32*) 强转按字写入(out32[0/4/8/12] = *in32++),即每行 4 字节拷贝,
// Go 以逐行 copy 等价表达;C 的指针 4 字节对齐断言已删除(Go 切片无对齐要求)。
// C: h264bsd_intra_prediction.c 1844 行 Write4x4To16x16
func write4x4To16x16(data []u8, data4x4 []u8, blockNum u32) {

	// C: u32 x, y; u32 *in32, *out32;
	var x, y u32

	x = H264bsdBlockX[blockNum]
	y = H264bsdBlockY[blockNum]

	// C: data += y*16+x
	base := int(y*16 + x)

	copy(data[base+0:base+4], data4x4[0:4])     // C: out32[0] = *in32++
	copy(data[base+16:base+20], data4x4[4:8])   // C: out32[4] = *in32++
	copy(data[base+32:base+36], data4x4[8:12])  // C: out32[8] = *in32++
	copy(data[base+48:base+52], data4x4[12:16]) // C: out32[12] = *in32++
}

// determineIntra4x4PredMode 依据邻居宏块与码流信息决定一个 4x4 块的帧内预测模式。
// 参数 available 左(A)与上(B)邻居是否同时可用;nA/nB 左/上邻居块定位;
// index 当前块序号;nMbA/nMbB 左/上邻居宏块状态。
// 返回最终预测模式(0..8)。
// C: h264bsd_intra_prediction.c 1886 行 DetermineIntra4x4PredMode
func determineIntra4x4PredMode(pMbLayer *MacroblockLayerT,
	available u32, nA *NeighbourT, nB *NeighbourT, index u32,
	nMbA *MbStorageT, nMbB *MbStorageT) u32 {

	// C: u32 mode1, mode2; mbStorage_t *pMb;
	var mode1, mode2 u32
	var pMb *MbStorageT

	// 邻居不可用时只能用 DC 预测
	if available == 0 {
		mode1 = 2
	} else {
		pMb = nMbA
		if H264bsdMbPartPredMode(pMb.MbType) == PRED_MODE_INTRA4x4 {
			mode1 = u32(pMb.Intra4x4PredMode[nA.Index])
		} else {
			mode1 = 2
		}

		pMb = nMbB
		if H264bsdMbPartPredMode(pMb.MbType) == PRED_MODE_INTRA4x4 {
			mode2 = u32(pMb.Intra4x4PredMode[nB.Index])
		} else {
			mode2 = 2
		}

		mode1 = MIN(mode1, mode2)
	}

	if pMbLayer.MbPred.PrevIntra4x4PredModeFlag[index] == 0 {
		if pMbLayer.MbPred.RemIntra4x4PredMode[index] < mode1 {
			mode1 = pMbLayer.MbPred.RemIntra4x4PredMode[index]
		} else {
			mode1 = pMbLayer.MbPred.RemIntra4x4PredMode[index] + 1
		}
	}

	return mode1
}
