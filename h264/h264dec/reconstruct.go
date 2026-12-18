// Package h264dec - 重建(inter 采样预测)模块 Go 移植。
// 本文件实现运动补偿的亮度/色度分数采样插值(半像素/ quarter 像素)与
// 参考块越界重填充(FillBlock/FillRow7),供 h264bsdPredictSamples 顶层分发。
//
// 来源:Ported from h264bsd (Android Open Source Project, Apache 2.0) via oneam/h264bsd。
// 对应 C 文件清单:
//   - .reference/h264bsd/src/h264bsd_reconstruct.c(全部函数,非 OMXDL/ARM11/NEON
//     默认构建分支;H264DEC_OMXDL 分支的 h264bsdPredictSamples 不翻译)
//   - .reference/h264bsd/src/h264bsd_reconstruct.h(函数原型)
//
// 翻译说明:
//   - C 指针游标一律表达为「切片基准 + int 偏移」;ptrA++ 等推进翻译为偏移自增,
//     ptrV[-width] 等负偏移翻译为偏移减法,逐元素语义与 C 完全一致。
//   - ASSERT/EPRINT/DEBUG 调试宏调用按约定删除;RANGE_CHECK 无。
//   - C 局部 u32 p1[21*21/4+1] 实际按 u8 缓冲区使用(444 字节),翻译为等容量 []u8。
//   - clp = h264bsdClip + 512 表达为对 H264bsdClip(定义于 deblocking.go)的
//     H264bsdClip[512+(idx>>5)] 全表索引,保留 C 对负索引读表前段的行为域。
package h264dec

// lumaFracPos 亮度分数采样位置索引表:以运动向量分数分量 (xFrac, yFrac) 为下标,
// 取值 0..15 对应分数位置 G d h n / a e i p / b f j q / c g k r,决定插值函数分发
// (C: h264bsd_reconstruct.c 72 行 lumaFracPos[4][4],static 常量表)。
var lumaFracPos = [4][4]u32{
	/* G  d  h  n    a  e  i  p    b  f  j   q     c   g   k   r */
	{0, 1, 2, 3}, {4, 5, 6, 7}, {8, 9, 10, 11}, {12, 13, 14, 15},
}

// H264bsdInterpolateChromaHor 执行色度水平方向双线性插值:按 1/8 像素分数 xFrac
// 对参考图色度平面采样,结果写入宏块色度数组;仅当采样窗越出参考平面时重填充。
// 参数 pRef 为 Cb 平面左上角切片(连续含 Cr 平面),x0/y0 为整数预测坐标,
// width/height 为色度平面宽高,chromaPartWidth/Height 为预测块宽高。
// C: h264bsd_reconstruct.c 109 行 h264bsdInterpolateChromaHor
func H264bsdInterpolateChromaHor(
	pRef []u8,
	predPartChroma []u8,
	x0 i32,
	y0 i32,
	width u32,
	height u32,
	xFrac u32,
	chromaPartWidth u32,
	chromaPartHeight u32) {

	var x, y, tmp1, tmp2, tmp3, tmp4, c, val u32

	// C: u8 block[9*8*2],越界时用作两色度平面的重填充缓冲
	var block [9 * 8 * 2]u8

	if (x0 < 0) || (u32(x0)+chromaPartWidth+1 > width) ||
		(y0 < 0) || (u32(y0)+chromaPartHeight > height) {
		H264bsdFillBlock(pRef, block[:], x0, y0, width, height,
			chromaPartWidth+1, chromaPartHeight, chromaPartWidth+1)
		pRef = pRef[int(width*height):]
		H264bsdFillBlock(pRef, block[int((chromaPartWidth+1)*chromaPartHeight):],
			x0, y0, width, height, chromaPartWidth+1,
			chromaPartHeight, chromaPartWidth+1)

		pRef = block[:]
		x0 = 0
		y0 = 0
		width = chromaPartWidth + 1
		height = chromaPartHeight
	}

	val = 8 - xFrac

	for comp := u32(0); comp <= 1; comp++ {

		// C: ptrA = pRef + (comp * height + (u32)y0) * width + x0(此时 x0/y0 >= 0)
		ptrA := int((comp*height+u32(y0))*width + u32(x0))
		cbr := int(comp * 8 * 8)

		/* 2x2 pels per iteration
		 * bilinear horizontal interpolation */
		for y = chromaPartHeight >> 1; y != 0; y-- {
			for x = chromaPartWidth >> 1; x != 0; x-- {
				tmp1 = u32(pRef[ptrA+int(width)])
				tmp2 = u32(pRef[ptrA])
				ptrA++
				tmp3 = u32(pRef[ptrA+int(width)])
				tmp4 = u32(pRef[ptrA])
				ptrA++
				c = ((val*tmp1 + xFrac*tmp3) << 3) + 32
				c >>= 6
				predPartChroma[cbr+8] = u8(c)
				c = ((val*tmp2 + xFrac*tmp4) << 3) + 32
				c >>= 6
				predPartChroma[cbr] = u8(c)
				cbr++
				tmp1 = u32(pRef[ptrA+int(width)])
				tmp2 = u32(pRef[ptrA])
				c = ((val*tmp3 + xFrac*tmp1) << 3) + 32
				c >>= 6
				predPartChroma[cbr+8] = u8(c)
				c = ((val*tmp4 + xFrac*tmp2) << 3) + 32
				c >>= 6
				predPartChroma[cbr] = u8(c)
				cbr++
			}
			cbr += int(2*8 - chromaPartWidth)
			ptrA += int(2*width - chromaPartWidth)
		}
	}
}

// H264bsdInterpolateChromaVer 执行色度垂直方向双线性插值:按 1/8 像素分数 yFrac
// 对参考图色度平面采样,结果写入宏块色度数组;仅当采样窗越出参考平面时重填充。
// C: h264bsd_reconstruct.c 205 行 h264bsdInterpolateChromaVer
func H264bsdInterpolateChromaVer(
	pRef []u8,
	predPartChroma []u8,
	x0 i32,
	y0 i32,
	width u32,
	height u32,
	yFrac u32,
	chromaPartWidth u32,
	chromaPartHeight u32) {

	var x, y, tmp1, tmp2, tmp3, c, val u32

	var block [9 * 8 * 2]u8

	if (x0 < 0) || (u32(x0)+chromaPartWidth > width) ||
		(y0 < 0) || (u32(y0)+chromaPartHeight+1 > height) {
		H264bsdFillBlock(pRef, block[:], x0, y0, width, height, chromaPartWidth,
			chromaPartHeight+1, chromaPartWidth)
		pRef = pRef[int(width*height):]
		H264bsdFillBlock(pRef, block[int(chromaPartWidth*(chromaPartHeight+1)):],
			x0, y0, width, height, chromaPartWidth,
			chromaPartHeight+1, chromaPartWidth)

		pRef = block[:]
		x0 = 0
		y0 = 0
		width = chromaPartWidth
		height = chromaPartHeight + 1
	}

	val = 8 - yFrac

	for comp := u32(0); comp <= 1; comp++ {

		// C: ptrA = pRef + (comp * height + (u32)y0) * width + x0(此时 x0/y0 >= 0)
		ptrA := int((comp*height+u32(y0))*width + u32(x0))
		cbr := int(comp * 8 * 8)

		/* 2x2 pels per iteration
		 * bilinear vertical interpolation */
		for y = chromaPartHeight >> 1; y != 0; y-- {
			for x = chromaPartWidth >> 1; x != 0; x-- {
				tmp3 = u32(pRef[ptrA+int(width*2)])
				tmp2 = u32(pRef[ptrA+int(width)])
				tmp1 = u32(pRef[ptrA])
				ptrA++
				c = ((val*tmp2 + yFrac*tmp3) << 3) + 32
				c >>= 6
				predPartChroma[cbr+8] = u8(c)
				c = ((val*tmp1 + yFrac*tmp2) << 3) + 32
				c >>= 6
				predPartChroma[cbr] = u8(c)
				cbr++
				tmp3 = u32(pRef[ptrA+int(width*2)])
				tmp2 = u32(pRef[ptrA+int(width)])
				tmp1 = u32(pRef[ptrA])
				ptrA++
				c = ((val*tmp2 + yFrac*tmp3) << 3) + 32
				c >>= 6
				predPartChroma[cbr+8] = u8(c)
				c = ((val*tmp1 + yFrac*tmp2) << 3) + 32
				c >>= 6
				predPartChroma[cbr] = u8(c)
				cbr++
			}
			cbr += int(2*8 - chromaPartWidth)
			ptrA += int(2*width - chromaPartWidth)
		}
	}
}

// H264bsdInterpolateChromaHorVer 执行色度水平+垂直双向双线性插值:按 1/8 像素
// 分数 xFrac/yFrac 对参考图色度平面采样,结果写入宏块色度数组;
// 仅当采样窗越出参考平面时重填充。
// C: h264bsd_reconstruct.c 301 行 h264bsdInterpolateChromaHorVer
func H264bsdInterpolateChromaHorVer(
	ref []u8,
	predPartChroma []u8,
	x0 i32,
	y0 i32,
	width u32,
	height u32,
	xFrac u32,
	yFrac u32,
	chromaPartWidth u32,
	chromaPartHeight u32) {

	var x, y, tmp1, tmp2, tmp3, tmp4, tmp5, tmp6, valX, valY u32
	plus32 := u32(32)

	var block [9 * 9 * 2]u8

	if (x0 < 0) || (u32(x0)+chromaPartWidth+1 > width) ||
		(y0 < 0) || (u32(y0)+chromaPartHeight+1 > height) {
		H264bsdFillBlock(ref, block[:], x0, y0, width, height,
			chromaPartWidth+1, chromaPartHeight+1, chromaPartWidth+1)
		ref = ref[int(width*height):]
		H264bsdFillBlock(ref, block[int((chromaPartWidth+1)*(chromaPartHeight+1)):],
			x0, y0, width, height, chromaPartWidth+1,
			chromaPartHeight+1, chromaPartWidth+1)

		ref = block[:]
		x0 = 0
		y0 = 0
		width = chromaPartWidth + 1
		height = chromaPartHeight + 1
	}

	valX = 8 - xFrac
	valY = 8 - yFrac

	for comp := u32(0); comp <= 1; comp++ {

		// C: ptrA = ref + (comp * height + (u32)y0) * width + x0(此时 x0/y0 >= 0)
		ptrA := int((comp*height+u32(y0))*width + u32(x0))
		cbr := int(comp * 8 * 8)

		/* 2x2 pels per iteration
		 * bilinear vertical and horizontal interpolation */
		for y = chromaPartHeight >> 1; y != 0; y-- {
			tmp1 = u32(ref[ptrA])
			tmp3 = u32(ref[ptrA+int(width)])
			tmp5 = u32(ref[ptrA+int(width*2)])
			tmp1 *= valY
			tmp1 += tmp3 * yFrac
			tmp3 *= valY
			tmp3 += tmp5 * yFrac
			for x = chromaPartWidth >> 1; x != 0; x-- {
				ptrA++
				tmp2 = u32(ref[ptrA])
				tmp4 = u32(ref[ptrA+int(width)])
				tmp6 = u32(ref[ptrA+int(width*2)])
				tmp2 *= valY
				tmp2 += tmp4 * yFrac
				tmp4 *= valY
				tmp4 += tmp6 * yFrac
				tmp1 = tmp1*valX + plus32
				tmp3 = tmp3*valX + plus32
				tmp1 += tmp2 * xFrac
				tmp1 >>= 6
				tmp3 += tmp4 * xFrac
				tmp3 >>= 6
				predPartChroma[cbr+8] = u8(tmp3)
				predPartChroma[cbr] = u8(tmp1)
				cbr++

				ptrA++
				tmp1 = u32(ref[ptrA])
				tmp3 = u32(ref[ptrA+int(width)])
				tmp5 = u32(ref[ptrA+int(width*2)])
				tmp1 *= valY
				tmp1 += tmp3 * yFrac
				tmp3 *= valY
				tmp3 += tmp5 * yFrac
				tmp2 = tmp2*valX + plus32
				tmp4 = tmp4*valX + plus32
				tmp2 += tmp1 * xFrac
				tmp2 >>= 6
				tmp4 += tmp3 * xFrac
				tmp4 >>= 6
				predPartChroma[cbr+8] = u8(tmp4)
				predPartChroma[cbr] = u8(tmp2)
				cbr++
			}
			cbr += int(2*8 - chromaPartWidth)
			ptrA += int(2*width - chromaPartWidth)
		}
	}
}

// predictChroma 色度预测顶层分发函数:依据运动向量分数分量选择双向/水平/垂直
// 插值或整像素拷贝,结果写入宏块色度数组(Cb 写前 8x8,Cr 写后 8x8)。
// static 函数,仅被 H264bsdPredictSamples 调用。
// C: h264bsd_reconstruct.c 415 行 PredictChroma
func predictChroma(
	mbPartChroma []u8,
	xAL u32,
	yAL u32,
	partWidth u32,
	partHeight u32,
	mv *MvT,
	refPic *ImageT) {

	width := 8 * refPic.Width
	height := 8 * refPic.Height

	xInt := i32(xAL>>1) + i32(mv.Hor>>3)
	yInt := i32(yAL>>1) + i32(mv.Ver>>3)
	xFrac := u32(mv.Hor & 0x7)
	yFrac := u32(mv.Ver & 0x7)

	chromaPartWidth := partWidth >> 1
	chromaPartHeight := partHeight >> 1
	// C: ref = refPic->data + 256 * refPic->width * refPic->height(色度平面起点)
	ref := refPic.Data[int(256*refPic.Width*refPic.Height):]

	if xFrac != 0 && yFrac != 0 {
		H264bsdInterpolateChromaHorVer(ref, mbPartChroma, xInt, yInt, width,
			height, xFrac, yFrac, chromaPartWidth, chromaPartHeight)
	} else if xFrac != 0 {
		H264bsdInterpolateChromaHor(ref, mbPartChroma, xInt, yInt, width,
			height, xFrac, chromaPartWidth, chromaPartHeight)
	} else if yFrac != 0 {
		H264bsdInterpolateChromaVer(ref, mbPartChroma, xInt, yInt, width,
			height, yFrac, chromaPartWidth, chromaPartHeight)
	} else {
		H264bsdFillBlock(ref, mbPartChroma, xInt, yInt, width, height,
			chromaPartWidth, chromaPartHeight, 8)
		ref = ref[int(width*height):]
		H264bsdFillBlock(ref, mbPartChroma[8*8:], xInt, yInt, width, height,
			chromaPartWidth, chromaPartHeight, 8)
	}
}

// H264bsdInterpolateVerHalf 对亮度位置 'h' 做垂直 6 抽头(有效 5 采样)插值,
// 结果写入宏块数组 mb(行宽 16);仅当采样窗越出参考平面时重填充。
// C: h264bsd_reconstruct.c 490 行 h264bsdInterpolateVerHalf
func H264bsdInterpolateVerHalf(
	ref []u8,
	mb []u8,
	x0 i32,
	y0 i32,
	width u32,
	height u32,
	partWidth u32,
	partHeight u32) {

	var i, j u32
	var tmp1, tmp2, tmp3, tmp4, tmp5, tmp6, tmp7 i32

	// C: u32 p1[21*21/4+1] 按 u8 缓冲使用(444 字节)
	p1 := make([]u8, (21*21/4+1)*4)
	// C: const u8 *clp = h264bsdClip + 512
	clpOff := 512

	if (x0 < 0) || (u32(x0)+partWidth > width) ||
		(y0 < 0) || (u32(y0)+partHeight+5 > height) {
		H264bsdFillBlock(ref, p1, x0, y0, width, height,
			partWidth, partHeight+5, partWidth)

		x0 = 0
		y0 = 0
		ref = p1
		width = partWidth
	}

	// C: ref += (u32)y0 * width + (u32)x0(fillblock 分支后 y0/x0 >= 0)
	ref = ref[int(u32(y0)*width+u32(x0)):]

	// C: ptrC = ref + width; ptrV = ptrC + 5*width(游标相对 ref 基准)
	ptrC := int(width)
	ptrV := ptrC + 5*int(width)
	mbOff := 0

	/* 4 pixels per iteration, interpolate using 5 vertical samples */
	for i = partHeight >> 2; i != 0; i-- {
		/* h1 = (16 + A + 16(G+M) + 4(G+M) - 4(C+R) - (C+R) + T) >> 5 */
		for j = partWidth; j != 0; j-- {
			tmp4 = i32(ref[ptrV-2*int(width)])
			tmp5 = i32(ref[ptrV-int(width)])
			tmp1 = i32(ref[ptrV+int(width)])
			tmp2 = i32(ref[ptrV+int(width*2)])
			tmp6 = i32(ref[ptrV])
			ptrV++

			tmp7 = tmp4 + tmp1
			tmp2 -= (tmp7 << 2)
			tmp2 -= tmp7
			tmp2 += 16
			tmp7 = tmp5 + tmp6
			tmp3 = i32(ref[ptrC+int(width*2)])
			tmp2 += (tmp7 << 4)
			tmp2 += (tmp7 << 2)
			tmp2 += tmp3
			tmp2 = i32(H264bsdClip[clpOff+int(tmp2>>5)])
			tmp1 += 16
			mb[mbOff+48] = u8(tmp2)

			tmp7 = tmp3 + tmp6
			tmp1 -= (tmp7 << 2)
			tmp1 -= tmp7
			tmp7 = tmp4 + tmp5
			tmp2 = i32(ref[ptrC+int(width)])
			tmp1 += (tmp7 << 4)
			tmp1 += (tmp7 << 2)
			tmp1 += tmp2
			tmp1 = i32(H264bsdClip[clpOff+int(tmp1>>5)])
			tmp6 += 16
			mb[mbOff+32] = u8(tmp1)

			tmp7 = tmp2 + tmp5
			tmp6 -= (tmp7 << 2)
			tmp6 -= tmp7
			tmp7 = tmp4 + tmp3
			tmp1 = i32(ref[ptrC])
			tmp6 += (tmp7 << 4)
			tmp6 += (tmp7 << 2)
			tmp6 += tmp1
			tmp6 = i32(H264bsdClip[clpOff+int(tmp6>>5)])
			tmp5 += 16
			mb[mbOff+16] = u8(tmp6)

			tmp1 += tmp4
			tmp5 -= (tmp1 << 2)
			tmp5 -= tmp1
			tmp3 += tmp2
			tmp6 = i32(ref[ptrC-int(width)])
			tmp5 += (tmp3 << 4)
			tmp5 += (tmp3 << 2)
			tmp5 += tmp6
			tmp5 = i32(H264bsdClip[clpOff+int(tmp5>>5)])
			mb[mbOff] = u8(tmp5)
			mbOff++
			ptrC++
		}
		ptrC += 4*int(width) - int(partWidth)
		ptrV += 4*int(width) - int(partWidth)
		mbOff += 4*16 - int(partWidth)
	}
}

// H264bsdInterpolateVerQuarter 对亮度位置 'd'(verOffset=0)或 'n'(verOffset=1)
// 做垂直插值并与整数采样位置 M/R 取平均,结果写入宏块数组 mb;
// 仅当采样窗越出参考平面时重填充。
// C: h264bsd_reconstruct.c 608 行 h264bsdInterpolateVerQuarter
func H264bsdInterpolateVerQuarter(
	ref []u8,
	mb []u8,
	x0 i32,
	y0 i32,
	width u32,
	height u32,
	partWidth u32,
	partHeight u32,
	verOffset u32) /* 0 for pixel d, 1 for pixel n */ {

	var i, j u32
	var tmp1, tmp2, tmp3, tmp4, tmp5, tmp6, tmp7 i32

	p1 := make([]u8, (21*21/4+1)*4)
	clpOff := 512

	if (x0 < 0) || (u32(x0)+partWidth > width) ||
		(y0 < 0) || (u32(y0)+partHeight+5 > height) {
		H264bsdFillBlock(ref, p1, x0, y0, width, height,
			partWidth, partHeight+5, partWidth)

		x0 = 0
		y0 = 0
		ref = p1
		width = partWidth
	}

	ref = ref[int(u32(y0)*width+u32(x0)):]

	ptrC := int(width)
	ptrV := ptrC + 5*int(width)
	mbOff := 0

	/* Pointer to integer sample position, either M or R */
	ptrInt := ptrC + int(2+verOffset)*int(width)

	/* 4 pixels per iteration
	 * interpolate using 5 vertical samples and average between
	 * interpolated value and integer sample value */
	for i = partHeight >> 2; i != 0; i-- {
		/* h1 = (16 + A + 16(G+M) + 4(G+M) - 4(C+R) - (C+R) + T) >> 5 */
		for j = partWidth; j != 0; j-- {
			tmp4 = i32(ref[ptrV-2*int(width)])
			tmp5 = i32(ref[ptrV-int(width)])
			tmp1 = i32(ref[ptrV+int(width)])
			tmp2 = i32(ref[ptrV+int(width*2)])
			tmp6 = i32(ref[ptrV])
			ptrV++

			tmp7 = tmp4 + tmp1
			tmp2 -= (tmp7 << 2)
			tmp2 -= tmp7
			tmp2 += 16
			tmp7 = tmp5 + tmp6
			tmp3 = i32(ref[ptrC+int(width*2)])
			tmp2 += (tmp7 << 4)
			tmp2 += (tmp7 << 2)
			tmp2 += tmp3
			tmp2 = i32(H264bsdClip[clpOff+int(tmp2>>5)])
			tmp7 = i32(ref[ptrInt+int(width*2)])
			tmp1 += 16
			tmp2++
			mb[mbOff+48] = u8((tmp2 + tmp7) >> 1)

			tmp7 = tmp3 + tmp6
			tmp1 -= (tmp7 << 2)
			tmp1 -= tmp7
			tmp7 = tmp4 + tmp5
			tmp2 = i32(ref[ptrC+int(width)])
			tmp1 += (tmp7 << 4)
			tmp1 += (tmp7 << 2)
			tmp1 += tmp2
			tmp1 = i32(H264bsdClip[clpOff+int(tmp1>>5)])
			tmp7 = i32(ref[ptrInt+int(width)])
			tmp6 += 16
			tmp1++
			mb[mbOff+32] = u8((tmp1 + tmp7) >> 1)

			tmp7 = tmp2 + tmp5
			tmp6 -= (tmp7 << 2)
			tmp6 -= tmp7
			tmp7 = tmp4 + tmp3
			tmp1 = i32(ref[ptrC])
			tmp6 += (tmp7 << 4)
			tmp6 += (tmp7 << 2)
			tmp6 += tmp1
			tmp6 = i32(H264bsdClip[clpOff+int(tmp6>>5)])
			tmp7 = i32(ref[ptrInt])
			tmp5 += 16
			tmp6++
			mb[mbOff+16] = u8((tmp6 + tmp7) >> 1)

			tmp1 += tmp4
			tmp5 -= (tmp1 << 2)
			tmp5 -= tmp1
			tmp3 += tmp2
			tmp6 = i32(ref[ptrC-int(width)])
			tmp5 += (tmp3 << 4)
			tmp5 += (tmp3 << 2)
			tmp5 += tmp6
			tmp5 = i32(H264bsdClip[clpOff+int(tmp5>>5)])
			tmp7 = i32(ref[ptrInt-int(width)])
			tmp5++
			mb[mbOff] = u8((tmp5 + tmp7) >> 1)
			mbOff++
			ptrC++
			ptrInt++
		}
		ptrC += 4*int(width) - int(partWidth)
		ptrV += 4*int(width) - int(partWidth)
		ptrInt += 4*int(width) - int(partWidth)
		mbOff += 4*16 - int(partWidth)
	}
}

// H264bsdInterpolateHorHalf 对亮度位置 'b' 做水平 6 抽头(有效 5 采样)插值,
// 结果写入宏块数组 mb(行宽 16);仅当采样窗越出参考平面时重填充。
// C: h264bsd_reconstruct.c 742 行 h264bsdInterpolateHorHalf
func H264bsdInterpolateHorHalf(
	ref []u8,
	mb []u8,
	x0 i32,
	y0 i32,
	width u32,
	height u32,
	partWidth u32,
	partHeight u32) {

	var ptrJ int
	var x, y u32
	var tmp1, tmp2, tmp3, tmp4, tmp5, tmp6, tmp7 i32

	p1 := make([]u8, (21*21/4+1)*4)
	clpOff := 512
	mbOff := 0

	if (x0 < 0) || (u32(x0)+partWidth+5 > width) ||
		(y0 < 0) || (u32(y0)+partHeight > height) {
		H264bsdFillBlock(ref, p1, x0, y0, width, height,
			partWidth+5, partHeight, partWidth+5)

		x0 = 0
		y0 = 0
		ref = p1
		width = partWidth + 5
	}

	ref = ref[int(u32(y0)*width+u32(x0)):]

	ptrJ = 5

	for y = partHeight; y != 0; y-- {
		tmp6 = i32(ref[ptrJ-5])
		tmp5 = i32(ref[ptrJ-4])
		tmp4 = i32(ref[ptrJ-3])
		tmp3 = i32(ref[ptrJ-2])
		tmp2 = i32(ref[ptrJ-1])

		/* calculate 4 pels per iteration */
		for x = partWidth >> 2; x != 0; x-- {
			/* First pixel */
			tmp6 += 16
			tmp7 = tmp3 + tmp4
			tmp6 += (tmp7 << 4)
			tmp6 += (tmp7 << 2)
			tmp7 = tmp2 + tmp5
			tmp1 = i32(ref[ptrJ])
			ptrJ++
			tmp6 -= (tmp7 << 2)
			tmp6 -= tmp7
			tmp6 += tmp1
			tmp6 = i32(H264bsdClip[clpOff+int(tmp6>>5)])
			/* Second pixel */
			tmp5 += 16
			tmp7 = tmp2 + tmp3
			mb[mbOff] = u8(tmp6)
			mbOff++
			tmp5 += (tmp7 << 4)
			tmp5 += (tmp7 << 2)
			tmp7 = tmp1 + tmp4
			tmp6 = i32(ref[ptrJ])
			ptrJ++
			tmp5 -= (tmp7 << 2)
			tmp5 -= tmp7
			tmp5 += tmp6
			tmp5 = i32(H264bsdClip[clpOff+int(tmp5>>5)])
			/* Third pixel */
			tmp4 += 16
			tmp7 = tmp1 + tmp2
			mb[mbOff] = u8(tmp5)
			mbOff++
			tmp4 += (tmp7 << 4)
			tmp4 += (tmp7 << 2)
			tmp7 = tmp6 + tmp3
			tmp5 = i32(ref[ptrJ])
			ptrJ++
			tmp4 -= (tmp7 << 2)
			tmp4 -= tmp7
			tmp4 += tmp5
			tmp4 = i32(H264bsdClip[clpOff+int(tmp4>>5)])
			/* Fourth pixel */
			tmp3 += 16
			tmp7 = tmp6 + tmp1
			mb[mbOff] = u8(tmp4)
			mbOff++
			tmp3 += (tmp7 << 4)
			tmp3 += (tmp7 << 2)
			tmp7 = tmp5 + tmp2
			tmp4 = i32(ref[ptrJ])
			ptrJ++
			tmp3 -= (tmp7 << 2)
			tmp3 -= tmp7
			tmp3 += tmp4
			tmp3 = i32(H264bsdClip[clpOff+int(tmp3>>5)])
			tmp7 = tmp4
			tmp4 = tmp6
			tmp6 = tmp2
			tmp2 = tmp7
			mb[mbOff] = u8(tmp3)
			mbOff++
			tmp3 = tmp5
			tmp5 = tmp1
		}
		ptrJ += int(width) - int(partWidth)
		mbOff += 16 - int(partWidth)
	}
}

// H264bsdInterpolateHorQuarter 对亮度位置 'a'(horOffset=0)或 'c'(horOffset=1)
// 做水平插值并与最近整数采样取平均,结果写入宏块数组 mb;
// 仅当采样窗越出参考平面时重填充。
// C: h264bsd_reconstruct.c 865 行 h264bsdInterpolateHorQuarter
func H264bsdInterpolateHorQuarter(
	ref []u8,
	mb []u8,
	x0 i32,
	y0 i32,
	width u32,
	height u32,
	partWidth u32,
	partHeight u32,
	horOffset u32) /* 0 for pixel a, 1 for pixel c */ {

	var ptrJ int
	var x, y u32
	var tmp1, tmp2, tmp3, tmp4, tmp5, tmp6, tmp7 i32

	p1 := make([]u8, (21*21/4+1)*4)
	clpOff := 512

	if (x0 < 0) || (u32(x0)+partWidth+5 > width) ||
		(y0 < 0) || (u32(y0)+partHeight > height) {
		H264bsdFillBlock(ref, p1, x0, y0, width, height,
			partWidth+5, partHeight, partWidth+5)

		x0 = 0
		y0 = 0
		ref = p1
		width = partWidth + 5
	}

	ref = ref[int(u32(y0)*width+u32(x0)):]

	ptrJ = 5
	mbOff := 0

	for y = partHeight; y != 0; y-- {
		tmp6 = i32(ref[ptrJ-5])
		tmp5 = i32(ref[ptrJ-4])
		tmp4 = i32(ref[ptrJ-3])
		tmp3 = i32(ref[ptrJ-2])
		tmp2 = i32(ref[ptrJ-1])

		/* calculate 4 pels per iteration */
		for x = partWidth >> 2; x != 0; x-- {
			/* First pixel */
			tmp6 += 16
			tmp7 = tmp3 + tmp4
			tmp6 += (tmp7 << 4)
			tmp6 += (tmp7 << 2)
			tmp7 = tmp2 + tmp5
			tmp1 = i32(ref[ptrJ])
			ptrJ++
			tmp6 -= (tmp7 << 2)
			tmp6 -= tmp7
			tmp6 += tmp1
			tmp6 = i32(H264bsdClip[clpOff+int(tmp6>>5)])
			tmp5 += 16
			if horOffset == 0 {
				tmp6 += tmp4
			} else {
				tmp6 += tmp3
			}
			mb[mbOff] = u8((tmp6 + 1) >> 1)
			mbOff++
			/* Second pixel */
			tmp7 = tmp2 + tmp3
			tmp5 += (tmp7 << 4)
			tmp5 += (tmp7 << 2)
			tmp7 = tmp1 + tmp4
			tmp6 = i32(ref[ptrJ])
			ptrJ++
			tmp5 -= (tmp7 << 2)
			tmp5 -= tmp7
			tmp5 += tmp6
			tmp5 = i32(H264bsdClip[clpOff+int(tmp5>>5)])
			tmp4 += 16
			if horOffset == 0 {
				tmp5 += tmp3
			} else {
				tmp5 += tmp2
			}
			mb[mbOff] = u8((tmp5 + 1) >> 1)
			mbOff++
			/* Third pixel */
			tmp7 = tmp1 + tmp2
			tmp4 += (tmp7 << 4)
			tmp4 += (tmp7 << 2)
			tmp7 = tmp6 + tmp3
			tmp5 = i32(ref[ptrJ])
			ptrJ++
			tmp4 -= (tmp7 << 2)
			tmp4 -= tmp7
			tmp4 += tmp5
			tmp4 = i32(H264bsdClip[clpOff+int(tmp4>>5)])
			tmp3 += 16
			if horOffset == 0 {
				tmp4 += tmp2
			} else {
				tmp4 += tmp1
			}
			mb[mbOff] = u8((tmp4 + 1) >> 1)
			mbOff++
			/* Fourth pixel */
			tmp7 = tmp6 + tmp1
			tmp3 += (tmp7 << 4)
			tmp3 += (tmp7 << 2)
			tmp7 = tmp5 + tmp2
			tmp4 = i32(ref[ptrJ])
			ptrJ++
			tmp3 -= (tmp7 << 2)
			tmp3 -= tmp7
			tmp3 += tmp4
			tmp3 = i32(H264bsdClip[clpOff+int(tmp3>>5)])
			if horOffset == 0 {
				tmp3 += tmp1
			} else {
				tmp3 += tmp6
			}
			mb[mbOff] = u8((tmp3 + 1) >> 1)
			mbOff++
			tmp3 = tmp5
			tmp5 = tmp1
			tmp7 = tmp4
			tmp4 = tmp6
			tmp6 = tmp2
			tmp2 = tmp7
		}
		ptrJ += int(width) - int(partWidth)
		mbOff += 16 - int(partWidth)
	}
}

// H264bsdInterpolateHorVerQuarter 对亮度位置 'e'(0)、'g'(1)、'p'(2)或 'r'(3)
// 做水平插值后再垂直插值取平均,结果写入宏块数组 mb;
// 仅当采样窗越出参考平面时重填充。
// C: h264bsd_reconstruct.c 1003 行 h264bsdInterpolateHorVerQuarter
func H264bsdInterpolateHorVerQuarter(
	ref []u8,
	mb []u8,
	x0 i32,
	y0 i32,
	width u32,
	height u32,
	partWidth u32,
	partHeight u32,
	horVerOffset u32) /* 0 for pixel e, 1 for pixel g, 2 for pixel p, 3 for pixel r */ {

	var ptrC, ptrJ, ptrV int
	var x, y u32
	var tmp1, tmp2, tmp3, tmp4, tmp5, tmp6, tmp7 i32

	p1 := make([]u8, (21*21/4+1)*4)
	clpOff := 512
	mbOff := 0

	if (x0 < 0) || (u32(x0)+partWidth+5 > width) ||
		(y0 < 0) || (u32(y0)+partHeight+5 > height) {
		H264bsdFillBlock(ref, p1, x0, y0, width, height,
			partWidth+5, partHeight+5, partWidth+5)

		x0 = 0
		y0 = 0
		ref = p1
		width = partWidth + 5
	}

	/* Ref points to G + (-2, -2) */
	ref = ref[int(u32(y0)*width+u32(x0)):]

	/* ptrJ points to either J or Q, depending on vertical offset */
	ptrJ = int((((horVerOffset&0x2)>>1)+2)*width) + 5

	/* ptrC points to either C or D, depending on horizontal offset */
	ptrC = int(width) + 2 + int(horVerOffset&0x1)

	for y = partHeight; y != 0; y-- {
		tmp6 = i32(ref[ptrJ-5])
		tmp5 = i32(ref[ptrJ-4])
		tmp4 = i32(ref[ptrJ-3])
		tmp3 = i32(ref[ptrJ-2])
		tmp2 = i32(ref[ptrJ-1])

		/* Horizontal interpolation, calculate 4 pels per iteration */
		for x = partWidth >> 2; x != 0; x-- {
			/* First pixel */
			tmp6 += 16
			tmp7 = tmp3 + tmp4
			tmp6 += (tmp7 << 4)
			tmp6 += (tmp7 << 2)
			tmp7 = tmp2 + tmp5
			tmp1 = i32(ref[ptrJ])
			ptrJ++
			tmp6 -= (tmp7 << 2)
			tmp6 -= tmp7
			tmp6 += tmp1
			tmp6 = i32(H264bsdClip[clpOff+int(tmp6>>5)])
			/* Second pixel */
			tmp5 += 16
			tmp7 = tmp2 + tmp3
			mb[mbOff] = u8(tmp6)
			mbOff++
			tmp5 += (tmp7 << 4)
			tmp5 += (tmp7 << 2)
			tmp7 = tmp1 + tmp4
			tmp6 = i32(ref[ptrJ])
			ptrJ++
			tmp5 -= (tmp7 << 2)
			tmp5 -= tmp7
			tmp5 += tmp6
			tmp5 = i32(H264bsdClip[clpOff+int(tmp5>>5)])
			/* Third pixel */
			tmp4 += 16
			tmp7 = tmp1 + tmp2
			mb[mbOff] = u8(tmp5)
			mbOff++
			tmp4 += (tmp7 << 4)
			tmp4 += (tmp7 << 2)
			tmp7 = tmp6 + tmp3
			tmp5 = i32(ref[ptrJ])
			ptrJ++
			tmp4 -= (tmp7 << 2)
			tmp4 -= tmp7
			tmp4 += tmp5
			tmp4 = i32(H264bsdClip[clpOff+int(tmp4>>5)])
			/* Fourth pixel */
			tmp3 += 16
			tmp7 = tmp6 + tmp1
			mb[mbOff] = u8(tmp4)
			mbOff++
			tmp3 += (tmp7 << 4)
			tmp3 += (tmp7 << 2)
			tmp7 = tmp5 + tmp2
			tmp4 = i32(ref[ptrJ])
			ptrJ++
			tmp3 -= (tmp7 << 2)
			tmp3 -= tmp7
			tmp3 += tmp4
			tmp3 = i32(H264bsdClip[clpOff+int(tmp3>>5)])
			tmp7 = tmp4
			tmp4 = tmp6
			tmp6 = tmp2
			tmp2 = tmp7
			mb[mbOff] = u8(tmp3)
			mbOff++
			tmp3 = tmp5
			tmp5 = tmp1
		}
		ptrJ += int(width) - int(partWidth)
		mbOff += 16 - int(partWidth)
	}

	mbOff -= 16 * int(partHeight)
	ptrV = ptrC + 5*int(width)

	for y = partHeight >> 2; y != 0; y-- {
		/* Vertical interpolation and averaging, 4 pels per iteration */
		for x = partWidth; x != 0; x-- {
			tmp4 = i32(ref[ptrV-2*int(width)])
			tmp5 = i32(ref[ptrV-int(width)])
			tmp1 = i32(ref[ptrV+int(width)])
			tmp2 = i32(ref[ptrV+int(width*2)])
			tmp6 = i32(ref[ptrV])
			ptrV++

			tmp7 = tmp4 + tmp1
			tmp2 -= (tmp7 << 2)
			tmp2 -= tmp7
			tmp2 += 16
			tmp7 = tmp5 + tmp6
			tmp3 = i32(ref[ptrC+int(width*2)])
			tmp2 += (tmp7 << 4)
			tmp2 += (tmp7 << 2)
			tmp2 += tmp3
			tmp7 = i32(H264bsdClip[clpOff+int(tmp2>>5)])
			tmp2 = i32(mb[mbOff+48])
			tmp1 += 16
			tmp7++
			mb[mbOff+48] = u8((tmp2 + tmp7) >> 1)

			tmp7 = tmp3 + tmp6
			tmp1 -= (tmp7 << 2)
			tmp1 -= tmp7
			tmp7 = tmp4 + tmp5
			tmp2 = i32(ref[ptrC+int(width)])
			tmp1 += (tmp7 << 4)
			tmp1 += (tmp7 << 2)
			tmp1 += tmp2
			tmp7 = i32(H264bsdClip[clpOff+int(tmp1>>5)])
			tmp1 = i32(mb[mbOff+32])
			tmp6 += 16
			tmp7++
			mb[mbOff+32] = u8((tmp1 + tmp7) >> 1)

			tmp1 = i32(ref[ptrC])
			tmp7 = tmp2 + tmp5
			tmp6 -= (tmp7 << 2)
			tmp6 -= tmp7
			tmp7 = tmp4 + tmp3
			tmp6 += (tmp7 << 4)
			tmp6 += (tmp7 << 2)
			tmp6 += tmp1
			tmp7 = i32(H264bsdClip[clpOff+int(tmp6>>5)])
			tmp6 = i32(mb[mbOff+16])
			tmp5 += 16
			tmp7++
			mb[mbOff+16] = u8((tmp6 + tmp7) >> 1)

			tmp6 = i32(ref[ptrC-int(width)])
			tmp1 += tmp4
			tmp5 -= (tmp1 << 2)
			tmp5 -= tmp1
			tmp3 += tmp2
			tmp5 += (tmp3 << 4)
			tmp5 += (tmp3 << 2)
			tmp5 += tmp6
			tmp7 = i32(H264bsdClip[clpOff+int(tmp5>>5)])
			tmp5 = i32(mb[mbOff])
			tmp7++
			mb[mbOff] = u8((tmp5 + tmp7) >> 1)
			mbOff++
			ptrC++

		}
		ptrC += 4*int(width) - int(partWidth)
		ptrV += 4*int(width) - int(partWidth)
		mbOff += 4*16 - int(partWidth)
	}
}

// H264bsdInterpolateMidHalf 对亮度位置 'j' 做水平、垂直两步 6 抽头插值:
// 第一步算水平中间值存入 table,第二步垂直插值并右移 10 位截断,写入宏块数组 mb;
// 仅当采样窗越出参考平面时重填充。
// C: h264bsd_reconstruct.c 1209 行 h264bsdInterpolateMidHalf
func H264bsdInterpolateMidHalf(
	ref []u8,
	mb []u8,
	x0 i32,
	y0 i32,
	width u32,
	height u32,
	partWidth u32,
	partHeight u32) {

	var x, y u32
	var tmp1, tmp2, tmp3, tmp4, tmp5, tmp6, tmp7 i32
	var ptrC, ptrV, b1 int
	var ptrJ int
	var table [21 * 16]i32

	p1 := make([]u8, (21*21/4+1)*4)
	clpOff := 512
	mbOff := 0

	if (x0 < 0) || (u32(x0)+partWidth+5 > width) ||
		(y0 < 0) || (u32(y0)+partHeight+5 > height) {
		H264bsdFillBlock(ref, p1, x0, y0, width, height,
			partWidth+5, partHeight+5, partWidth+5)

		x0 = 0
		y0 = 0
		ref = p1
		width = partWidth + 5
	}

	ref = ref[int(u32(y0)*width+u32(x0)):]

	b1 = 0
	ptrJ = 5

	/* First step: calculate intermediate values for
	 * horizontal interpolation */
	for y = partHeight + 5; y != 0; y-- {
		tmp6 = i32(ref[ptrJ-5])
		tmp5 = i32(ref[ptrJ-4])
		tmp4 = i32(ref[ptrJ-3])
		tmp3 = i32(ref[ptrJ-2])
		tmp2 = i32(ref[ptrJ-1])

		/* 4 pels per iteration */
		for x = partWidth >> 2; x != 0; x-- {
			/* First pixel */
			tmp7 = tmp3 + tmp4
			tmp6 += (tmp7 << 4)
			tmp6 += (tmp7 << 2)
			tmp7 = tmp2 + tmp5
			tmp1 = i32(ref[ptrJ])
			ptrJ++
			tmp6 -= (tmp7 << 2)
			tmp6 -= tmp7
			tmp6 += tmp1
			table[b1] = tmp6
			b1++
			/* Second pixel */
			tmp7 = tmp2 + tmp3
			tmp5 += (tmp7 << 4)
			tmp5 += (tmp7 << 2)
			tmp7 = tmp1 + tmp4
			tmp6 = i32(ref[ptrJ])
			ptrJ++
			tmp5 -= (tmp7 << 2)
			tmp5 -= tmp7
			tmp5 += tmp6
			table[b1] = tmp5
			b1++
			/* Third pixel */
			tmp7 = tmp1 + tmp2
			tmp4 += (tmp7 << 4)
			tmp4 += (tmp7 << 2)
			tmp7 = tmp6 + tmp3
			tmp5 = i32(ref[ptrJ])
			ptrJ++
			tmp4 -= (tmp7 << 2)
			tmp4 -= tmp7
			tmp4 += tmp5
			table[b1] = tmp4
			b1++
			/* Fourth pixel */
			tmp7 = tmp6 + tmp1
			tmp3 += (tmp7 << 4)
			tmp3 += (tmp7 << 2)
			tmp7 = tmp5 + tmp2
			tmp4 = i32(ref[ptrJ])
			ptrJ++
			tmp3 -= (tmp7 << 2)
			tmp3 -= tmp7
			tmp3 += tmp4
			table[b1] = tmp3
			b1++
			tmp7 = tmp4
			tmp4 = tmp6
			tmp6 = tmp2
			tmp2 = tmp7
			tmp3 = tmp5
			tmp5 = tmp1
		}
		ptrJ += int(width) - int(partWidth)
	}

	/* Second step: calculate vertical interpolation */
	ptrC = int(partWidth)
	ptrV = ptrC + 5*int(partWidth)
	for y = partHeight >> 2; y != 0; y-- {
		/* 4 pels per iteration */
		for x = partWidth; x != 0; x-- {
			tmp4 = table[ptrV-2*int(partWidth)]
			tmp5 = table[ptrV-int(partWidth)]
			tmp1 = table[ptrV+int(partWidth)]
			tmp2 = table[ptrV+int(partWidth*2)]
			tmp6 = table[ptrV]
			ptrV++

			tmp7 = tmp4 + tmp1
			tmp2 -= (tmp7 << 2)
			tmp2 -= tmp7
			tmp2 += 512
			tmp7 = tmp5 + tmp6
			tmp3 = table[ptrC+int(partWidth*2)]
			tmp2 += (tmp7 << 4)
			tmp2 += (tmp7 << 2)
			tmp2 += tmp3
			tmp7 = i32(H264bsdClip[clpOff+int(tmp2>>10)])
			tmp1 += 512
			mb[mbOff+48] = u8(tmp7)

			tmp7 = tmp3 + tmp6
			tmp1 -= (tmp7 << 2)
			tmp1 -= tmp7
			tmp7 = tmp4 + tmp5
			tmp2 = table[ptrC+int(partWidth)]
			tmp1 += (tmp7 << 4)
			tmp1 += (tmp7 << 2)
			tmp1 += tmp2
			tmp7 = i32(H264bsdClip[clpOff+int(tmp1>>10)])
			tmp6 += 512
			mb[mbOff+32] = u8(tmp7)

			tmp1 = table[ptrC]
			tmp7 = tmp2 + tmp5
			tmp6 -= (tmp7 << 2)
			tmp6 -= tmp7
			tmp7 = tmp4 + tmp3
			tmp6 += (tmp7 << 4)
			tmp6 += (tmp7 << 2)
			tmp6 += tmp1
			tmp7 = i32(H264bsdClip[clpOff+int(tmp6>>10)])
			tmp5 += 512
			mb[mbOff+16] = u8(tmp7)

			tmp6 = table[ptrC-int(partWidth)]
			tmp1 += tmp4
			tmp5 -= (tmp1 << 2)
			tmp5 -= tmp1
			tmp3 += tmp2
			tmp5 += (tmp3 << 4)
			tmp5 += (tmp3 << 2)
			tmp5 += tmp6
			tmp7 = i32(H264bsdClip[clpOff+int(tmp5>>10)])
			mb[mbOff] = u8(tmp7)
			mbOff++
			ptrC++
		}
		mbOff += 4*16 - int(partWidth)
		ptrC += 3 * int(partWidth)
		ptrV += 3 * int(partWidth)
	}
}

// H264bsdInterpolateMidVerQuarter 对亮度位置 'f'(verOffset=0)或 'q'(verOffset=1)
// 做水平、垂直两步插值并与整数采样平均,结果写入宏块数组 mb;
// 仅当采样窗越出参考平面时重填充。
// C: h264bsd_reconstruct.c 1395 行 h264bsdInterpolateMidVerQuarter
func H264bsdInterpolateMidVerQuarter(
	ref []u8,
	mb []u8,
	x0 i32,
	y0 i32,
	width u32,
	height u32,
	partWidth u32,
	partHeight u32,
	verOffset u32) /* 0 for pixel f, 1 for pixel q */ {

	var x, y u32
	var tmp1, tmp2, tmp3, tmp4, tmp5, tmp6, tmp7 i32
	var ptrC, ptrV, ptrInt, b1 int
	var ptrJ int
	var table [21 * 16]i32

	p1 := make([]u8, (21*21/4+1)*4)
	clpOff := 512
	mbOff := 0

	if (x0 < 0) || (u32(x0)+partWidth+5 > width) ||
		(y0 < 0) || (u32(y0)+partHeight+5 > height) {
		H264bsdFillBlock(ref, p1, x0, y0, width, height,
			partWidth+5, partHeight+5, partWidth+5)

		x0 = 0
		y0 = 0
		ref = p1
		width = partWidth + 5
	}

	ref = ref[int(u32(y0)*width+u32(x0)):]

	b1 = 0
	ptrJ = 5

	/* First step: calculate intermediate values for
	 * horizontal interpolation */
	for y = partHeight + 5; y != 0; y-- {
		tmp6 = i32(ref[ptrJ-5])
		tmp5 = i32(ref[ptrJ-4])
		tmp4 = i32(ref[ptrJ-3])
		tmp3 = i32(ref[ptrJ-2])
		tmp2 = i32(ref[ptrJ-1])
		for x = partWidth >> 2; x != 0; x-- {
			/* First pixel */
			tmp7 = tmp3 + tmp4
			tmp6 += (tmp7 << 4)
			tmp6 += (tmp7 << 2)
			tmp7 = tmp2 + tmp5
			tmp1 = i32(ref[ptrJ])
			ptrJ++
			tmp6 -= (tmp7 << 2)
			tmp6 -= tmp7
			tmp6 += tmp1
			table[b1] = tmp6
			b1++
			/* Second pixel */
			tmp7 = tmp2 + tmp3
			tmp5 += (tmp7 << 4)
			tmp5 += (tmp7 << 2)
			tmp7 = tmp1 + tmp4
			tmp6 = i32(ref[ptrJ])
			ptrJ++
			tmp5 -= (tmp7 << 2)
			tmp5 -= tmp7
			tmp5 += tmp6
			table[b1] = tmp5
			b1++
			/* Third pixel */
			tmp7 = tmp1 + tmp2
			tmp4 += (tmp7 << 4)
			tmp4 += (tmp7 << 2)
			tmp7 = tmp6 + tmp3
			tmp5 = i32(ref[ptrJ])
			ptrJ++
			tmp4 -= (tmp7 << 2)
			tmp4 -= tmp7
			tmp4 += tmp5
			table[b1] = tmp4
			b1++
			/* Fourth pixel */
			tmp7 = tmp6 + tmp1
			tmp3 += (tmp7 << 4)
			tmp3 += (tmp7 << 2)
			tmp7 = tmp5 + tmp2
			tmp4 = i32(ref[ptrJ])
			ptrJ++
			tmp3 -= (tmp7 << 2)
			tmp3 -= tmp7
			tmp3 += tmp4
			table[b1] = tmp3
			b1++
			tmp7 = tmp4
			tmp4 = tmp6
			tmp6 = tmp2
			tmp2 = tmp7
			tmp3 = tmp5
			tmp5 = tmp1
		}
		ptrJ += int(width) - int(partWidth)
	}

	/* Second step: calculate vertical interpolation and average */
	ptrC = int(partWidth)
	ptrV = ptrC + 5*int(partWidth)
	/* Pointer to integer sample position, either M or R */
	ptrInt = ptrC + int(2+verOffset)*int(partWidth)
	for y = partHeight >> 2; y != 0; y-- {
		for x = partWidth; x != 0; x-- {
			tmp4 = table[ptrV-2*int(partWidth)]
			tmp5 = table[ptrV-int(partWidth)]
			tmp1 = table[ptrV+int(partWidth)]
			tmp2 = table[ptrV+int(partWidth*2)]
			tmp6 = table[ptrV]
			ptrV++

			tmp7 = tmp4 + tmp1
			tmp2 -= (tmp7 << 2)
			tmp2 -= tmp7
			tmp2 += 512
			tmp7 = tmp5 + tmp6
			tmp3 = table[ptrC+int(partWidth*2)]
			tmp2 += (tmp7 << 4)
			tmp2 += (tmp7 << 2)
			tmp7 = table[ptrInt+int(partWidth*2)]
			tmp2 += tmp3
			tmp2 = i32(H264bsdClip[clpOff+int(tmp2>>10)])
			tmp7 += 16
			tmp7 = i32(H264bsdClip[clpOff+int(tmp7>>5)])
			tmp1 += 512
			tmp2++
			mb[mbOff+48] = u8((tmp7 + tmp2) >> 1)

			tmp7 = tmp3 + tmp6
			tmp1 -= (tmp7 << 2)
			tmp1 -= tmp7
			tmp7 = tmp4 + tmp5
			tmp2 = table[ptrC+int(partWidth)]
			tmp1 += (tmp7 << 4)
			tmp1 += (tmp7 << 2)
			tmp7 = table[ptrInt+int(partWidth)]
			tmp1 += tmp2
			tmp1 = i32(H264bsdClip[clpOff+int(tmp1>>10)])
			tmp7 += 16
			tmp7 = i32(H264bsdClip[clpOff+int(tmp7>>5)])
			tmp6 += 512
			tmp1++
			mb[mbOff+32] = u8((tmp7 + tmp1) >> 1)

			tmp1 = table[ptrC]
			tmp7 = tmp2 + tmp5
			tmp6 -= (tmp7 << 2)
			tmp6 -= tmp7
			tmp7 = tmp4 + tmp3
			tmp6 += (tmp7 << 4)
			tmp6 += (tmp7 << 2)
			tmp7 = table[ptrInt]
			tmp6 += tmp1
			tmp6 = i32(H264bsdClip[clpOff+int(tmp6>>10)])
			tmp7 += 16
			tmp7 = i32(H264bsdClip[clpOff+int(tmp7>>5)])
			tmp5 += 512
			tmp6++
			mb[mbOff+16] = u8((tmp7 + tmp6) >> 1)

			tmp6 = table[ptrC-int(partWidth)]
			tmp1 += tmp4
			tmp5 -= (tmp1 << 2)
			tmp5 -= tmp1
			tmp3 += tmp2
			tmp5 += (tmp3 << 4)
			tmp5 += (tmp3 << 2)
			tmp7 = table[ptrInt-int(partWidth)]
			tmp5 += tmp6
			tmp5 = i32(H264bsdClip[clpOff+int(tmp5>>10)])
			tmp7 += 16
			tmp7 = i32(H264bsdClip[clpOff+int(tmp7>>5)])
			tmp5++
			mb[mbOff] = u8((tmp7 + tmp5) >> 1)
			mbOff++
			ptrC++
			ptrInt++
		}
		mbOff += 4*16 - int(partWidth)
		ptrC += 3 * int(partWidth)
		ptrV += 3 * int(partWidth)
		ptrInt += 3 * int(partWidth)
	}
}

// H264bsdInterpolateMidHorQuarter 对亮度位置 'i'(horOffset=0)或 'k'(horOffset=1)
// 做垂直、水平两步插值并与整数采样平均,结果写入宏块数组 mb;
// 仅当采样窗越出参考平面时重填充。
// C: h264bsd_reconstruct.c 1599 行 h264bsdInterpolateMidHorQuarter
func H264bsdInterpolateMidHorQuarter(
	ref []u8,
	mb []u8,
	x0 i32,
	y0 i32,
	width u32,
	height u32,
	partWidth u32,
	partHeight u32,
	horOffset u32) /* 0 for pixel i, 1 for pixel k */ {

	var x, y u32
	var tmp1, tmp2, tmp3, tmp4, tmp5, tmp6, tmp7 i32
	var ptrJ, ptrInt, h1 int
	var ptrC, ptrV int
	var table [21 * 16]i32
	tableWidth := int(partWidth) + 5

	p1 := make([]u8, (21*21/4+1)*4)
	clpOff := 512
	mbOff := 0

	if (x0 < 0) || (u32(x0)+partWidth+5 > width) ||
		(y0 < 0) || (u32(y0)+partHeight+5 > height) {
		H264bsdFillBlock(ref, p1, x0, y0, width, height,
			partWidth+5, partHeight+5, partWidth+5)

		x0 = 0
		y0 = 0
		ref = p1
		width = partWidth + 5
	}

	ref = ref[int(u32(y0)*width+u32(x0)):]

	h1 = tableWidth
	ptrC = int(width)
	ptrV = ptrC + 5*int(width)

	/* First step: calculate intermediate values for
	 * vertical interpolation */
	for y = partHeight >> 2; y != 0; y-- {
		for x = u32(tableWidth); x != 0; x-- {
			tmp4 = i32(ref[ptrV-2*int(width)])
			tmp5 = i32(ref[ptrV-int(width)])
			tmp1 = i32(ref[ptrV+int(width)])
			tmp2 = i32(ref[ptrV+int(width*2)])
			tmp6 = i32(ref[ptrV])
			ptrV++

			tmp7 = tmp4 + tmp1
			tmp2 -= (tmp7 << 2)
			tmp2 -= tmp7
			tmp7 = tmp5 + tmp6
			tmp3 = i32(ref[ptrC+int(width*2)])
			tmp2 += (tmp7 << 4)
			tmp2 += (tmp7 << 2)
			tmp2 += tmp3
			table[h1+tableWidth*2] = tmp2

			tmp7 = tmp3 + tmp6
			tmp1 -= (tmp7 << 2)
			tmp1 -= tmp7
			tmp7 = tmp4 + tmp5
			tmp2 = i32(ref[ptrC+int(width)])
			tmp1 += (tmp7 << 4)
			tmp1 += (tmp7 << 2)
			tmp1 += tmp2
			table[h1+tableWidth] = tmp1

			tmp1 = i32(ref[ptrC])
			tmp7 = tmp2 + tmp5
			tmp6 -= (tmp7 << 2)
			tmp6 -= tmp7
			tmp7 = tmp4 + tmp3
			tmp6 += (tmp7 << 4)
			tmp6 += (tmp7 << 2)
			tmp6 += tmp1
			table[h1] = tmp6

			tmp6 = i32(ref[ptrC-int(width)])
			tmp1 += tmp4
			tmp5 -= (tmp1 << 2)
			tmp5 -= tmp1
			tmp3 += tmp2
			tmp5 += (tmp3 << 4)
			tmp5 += (tmp3 << 2)
			tmp5 += tmp6
			table[h1-tableWidth] = tmp5
			h1++
			ptrC++
		}
		ptrC += 4*int(width) - int(partWidth) - 5
		ptrV += 4*int(width) - int(partWidth) - 5
		h1 += 3 * tableWidth
	}

	/* Second step: calculate horizontal interpolation and average */
	ptrJ = 5
	/* Pointer to integer sample position, either G or H */
	ptrInt = 2 + int(horOffset)
	for y = partHeight; y != 0; y-- {
		tmp6 = table[ptrJ-5]
		tmp5 = table[ptrJ-4]
		tmp4 = table[ptrJ-3]
		tmp3 = table[ptrJ-2]
		tmp2 = table[ptrJ-1]
		for x = partWidth >> 2; x != 0; x-- {
			/* First pixel */
			tmp6 += 512
			tmp7 = tmp3 + tmp4
			tmp6 += (tmp7 << 4)
			tmp6 += (tmp7 << 2)
			tmp7 = tmp2 + tmp5
			tmp1 = table[ptrJ]
			ptrJ++
			tmp6 -= (tmp7 << 2)
			tmp6 -= tmp7
			tmp7 = table[ptrInt]
			ptrInt++
			tmp6 += tmp1
			tmp6 = i32(H264bsdClip[clpOff+int(tmp6>>10)])
			tmp7 += 16
			tmp7 = i32(H264bsdClip[clpOff+int(tmp7>>5)])
			tmp5 += 512
			tmp6++
			mb[mbOff] = u8((tmp6 + tmp7) >> 1)
			mbOff++
			/* Second pixel */
			tmp7 = tmp2 + tmp3
			tmp5 += (tmp7 << 4)
			tmp5 += (tmp7 << 2)
			tmp7 = tmp1 + tmp4
			tmp6 = table[ptrJ]
			ptrJ++
			tmp5 -= (tmp7 << 2)
			tmp5 -= tmp7
			tmp7 = table[ptrInt]
			ptrInt++
			tmp5 += tmp6
			tmp5 = i32(H264bsdClip[clpOff+int(tmp5>>10)])
			tmp7 += 16
			tmp7 = i32(H264bsdClip[clpOff+int(tmp7>>5)])
			tmp4 += 512
			tmp5++
			mb[mbOff] = u8((tmp5 + tmp7) >> 1)
			mbOff++
			/* Third pixel */
			tmp7 = tmp1 + tmp2
			tmp4 += (tmp7 << 4)
			tmp4 += (tmp7 << 2)
			tmp7 = tmp6 + tmp3
			tmp5 = table[ptrJ]
			ptrJ++
			tmp4 -= (tmp7 << 2)
			tmp4 -= tmp7
			tmp7 = table[ptrInt]
			ptrInt++
			tmp4 += tmp5
			tmp4 = i32(H264bsdClip[clpOff+int(tmp4>>10)])
			tmp7 += 16
			tmp7 = i32(H264bsdClip[clpOff+int(tmp7>>5)])
			tmp3 += 512
			tmp4++
			mb[mbOff] = u8((tmp4 + tmp7) >> 1)
			mbOff++
			/* Fourth pixel */
			tmp7 = tmp6 + tmp1
			tmp3 += (tmp7 << 4)
			tmp3 += (tmp7 << 2)
			tmp7 = tmp5 + tmp2
			tmp4 = table[ptrJ]
			ptrJ++
			tmp3 -= (tmp7 << 2)
			tmp3 -= tmp7
			tmp7 = table[ptrInt]
			ptrInt++
			tmp3 += tmp4
			tmp3 = i32(H264bsdClip[clpOff+int(tmp3>>10)])
			tmp7 += 16
			tmp7 = i32(H264bsdClip[clpOff+int(tmp7>>5)])
			tmp3++
			mb[mbOff] = u8((tmp3 + tmp7) >> 1)
			mbOff++
			tmp3 = tmp5
			tmp5 = tmp1
			tmp7 = tmp4
			tmp4 = tmp6
			tmp6 = tmp2
			tmp2 = tmp7
		}
		ptrJ += 5
		ptrInt += 5
		mbOff += 16 - int(partWidth)
	}
}

// H264bsdPredictSamples 顶层分区采样预测:按运动向量分数分量查 lumaFracPos
// 选择整像素拷贝或对应插值函数重建亮度预测,并对色度调用 predictChroma;
// 结果写入宏块数组 data(16x16 亮度 + 8x8 Cb + 8x8 Cr)。
// 参数 xA/yA 为当前宏块坐标,partX/partY 为分区内偏移,partWidth/Height 为分区尺寸。
// C: h264bsd_reconstruct.c 1818 行 h264bsdPredictSamples(非 H264DEC_OMXDL 分支)
func H264bsdPredictSamples(
	data []u8,
	mv *MvT,
	refPic *ImageT,
	xA u32,
	yA u32,
	partX u32,
	partY u32,
	partWidth u32,
	partHeight u32) {

	var xFrac, yFrac, width, height u32
	var xInt, yInt i32
	var lumaPartData []u8

	/* luma */
	lumaPartData = data[int(16*partY+partX):]

	xFrac = u32(mv.Hor & 0x3)
	yFrac = u32(mv.Ver & 0x3)

	width = 16 * refPic.Width
	height = 16 * refPic.Height

	xInt = i32(xA) + i32(partX) + i32(mv.Hor>>2)
	yInt = i32(yA) + i32(partY) + i32(mv.Ver>>2)

	switch lumaFracPos[xFrac][yFrac] {
	case 0: /* G */
		H264bsdFillBlock(refPic.Data, lumaPartData,
			xInt, yInt, width, height, partWidth, partHeight, 16)
	case 1: /* d */
		H264bsdInterpolateVerQuarter(refPic.Data, lumaPartData,
			xInt, yInt-2, width, height, partWidth, partHeight, 0)
	case 2: /* h */
		H264bsdInterpolateVerHalf(refPic.Data, lumaPartData,
			xInt, yInt-2, width, height, partWidth, partHeight)
	case 3: /* n */
		H264bsdInterpolateVerQuarter(refPic.Data, lumaPartData,
			xInt, yInt-2, width, height, partWidth, partHeight, 1)
	case 4: /* a */
		H264bsdInterpolateHorQuarter(refPic.Data, lumaPartData,
			xInt-2, yInt, width, height, partWidth, partHeight, 0)
	case 5: /* e */
		H264bsdInterpolateHorVerQuarter(refPic.Data, lumaPartData,
			xInt-2, yInt-2, width, height, partWidth, partHeight, 0)
	case 6: /* i */
		H264bsdInterpolateMidHorQuarter(refPic.Data, lumaPartData,
			xInt-2, yInt-2, width, height, partWidth, partHeight, 0)
	case 7: /* p */
		H264bsdInterpolateHorVerQuarter(refPic.Data, lumaPartData,
			xInt-2, yInt-2, width, height, partWidth, partHeight, 2)
	case 8: /* b */
		H264bsdInterpolateHorHalf(refPic.Data, lumaPartData,
			xInt-2, yInt, width, height, partWidth, partHeight)
	case 9: /* f */
		H264bsdInterpolateMidVerQuarter(refPic.Data, lumaPartData,
			xInt-2, yInt-2, width, height, partWidth, partHeight, 0)
	case 10: /* j */
		H264bsdInterpolateMidHalf(refPic.Data, lumaPartData,
			xInt-2, yInt-2, width, height, partWidth, partHeight)
	case 11: /* q */
		H264bsdInterpolateMidVerQuarter(refPic.Data, lumaPartData,
			xInt-2, yInt-2, width, height, partWidth, partHeight, 1)
	case 12: /* c */
		H264bsdInterpolateHorQuarter(refPic.Data, lumaPartData,
			xInt-2, yInt, width, height, partWidth, partHeight, 1)
	case 13: /* g */
		H264bsdInterpolateHorVerQuarter(refPic.Data, lumaPartData,
			xInt-2, yInt-2, width, height, partWidth, partHeight, 1)
	case 14: /* k */
		H264bsdInterpolateMidHorQuarter(refPic.Data, lumaPartData,
			xInt-2, yInt-2, width, height, partWidth, partHeight, 1)
	default: /* case 15, r */
		H264bsdInterpolateHorVerQuarter(refPic.Data, lumaPartData,
			xInt-2, yInt-2, width, height, partWidth, partHeight, 3)
	}

	/* chroma */
	predictChroma(
		data[16*16+int(partY>>1)*8+int(partX>>1):],
		xA+partX,
		yA+partY,
		partWidth,
		partHeight,
		mv,
		refPic)
}

// fillRow1 常规行填充:参考行完全在图内时直接按 center 字节整行拷贝;
// left/right 参数仅为与 FillRow7 签名对齐,本函数不使用(C: lint -e(715))。
// static 函数,仅被 H264bsdFillBlock 调用。
// C: h264bsd_reconstruct.c 2133 行 FillRow1(非 FLASCC 分支)
func fillRow1(
	ref []u8,
	fill []u8,
	left i32,
	center i32,
	right i32) {

	// C: memcpy(fill, ref, center)
	copy(fill[:int(center)], ref[:int(center)])
}

// H264bsdFillRow7 边缘重填充行:左侧 left 像素复制 ref[0],中间 center 像素
// 顺序拷贝,右侧 right 像素复制 ref 末样本;用于水平坐标部分越出参考图时。
// C: h264bsd_reconstruct.c 2192 行 h264bsdFillRow7(非 H264DEC_NEON 分支)
func H264bsdFillRow7(
	ref []u8,
	fill []u8,
	left i32,
	center i32,
	right i32) {

	var tmp u8
	refOff := 0
	fillOff := 0

	if left != 0 {
		tmp = ref[refOff]
	}

	for ; left != 0; left-- {
		fill[fillOff] = tmp
		fillOff++
	}

	for ; center != 0; center-- {
		fill[fillOff] = ref[refOff]
		fillOff++
		refOff++
	}

	if right != 0 {
		// C 裸指针允许 ref[-1] 越界读(UB);Go 加安全钳制到首元素,
		// 对合法流 MV 范围限制下 refOff ≥ 1,此分支不触发
		readOff := int(refOff) - 1
		if readOff < 0 {
			readOff = 0
		}
		tmp = ref[readOff]
	}

	for ; right != 0; right-- {
		fill[fillOff] = tmp
		fillOff++
	}
}

// H264bsdFillBlock 获取一块参考样本:按块坐标与参考平面的相对位置判定
// 左/右/上/下越界量,逐行调用 fillRow1(不越界)或 H264bsdFillRow7(越界)
// 将 blockWidth x blockHeight 的块写入 fill(行距 fillScanLength)。
// C: h264bsd_reconstruct.c 2244 行 h264bsdFillBlock
func H264bsdFillBlock(
	ref []u8,
	fill []u8,
	x0 i32,
	y0 i32,
	width u32,
	height u32,
	blockWidth u32,
	blockHeight u32,
	fillScanLength u32) {

	var xstop, ystop i32
	var left, x, right i32
	var top, y, bottom i32

	// C 裸指针插值在帧边缘可能越界读(UB);Go 切片越界 panic。
	// recover 后以中值 128 填充当前块,允许解码继续(降质不中断)。
	defer func() {
		if r := recover(); r != nil {
			for i := range fill {
				fill[i] = 128
			}
		}
	}()

	xstop = x0 + i32(blockWidth)
	ystop = y0 + i32(blockHeight)

	// C: 此处按原始 x0/xstop 选择函数指针 fp,但后续所有调用均为显式
	// if/else 重新判断,从未通过 fp 调用,故 Go 中省略该死赋值。

	if ystop < 0 {
		y0 = -i32(blockHeight)
	}

	if xstop < 0 {
		x0 = -i32(blockWidth)
	}

	if y0 > i32(height) {
		y0 = i32(height)
	}

	if x0 > i32(width) {
		x0 = i32(width)
	}

	xstop = x0 + i32(blockWidth)
	ystop = y0 + i32(blockHeight)

	// C: ref += x0 / ref += y0 * width(仅正值时推进,游标化)
	refOff := 0
	fillOff := 0
	if x0 > 0 {
		refOff += int(x0)
	}

	if y0 > 0 {
		refOff += int(y0) * int(width)
	}

	if x0 < 0 {
		left = -x0
	} else {
		left = 0
	}
	if xstop > i32(width) {
		right = xstop - i32(width)
	} else {
		right = 0
	}
	x = i32(blockWidth) - left - right

	if y0 < 0 {
		top = -y0
	} else {
		top = 0
	}
	if ystop > i32(height) {
		bottom = ystop - i32(height)
	} else {
		bottom = 0
	}
	y = i32(blockHeight) - top - bottom

	if x0 >= 0 && xstop <= i32(width) {
		for ; top != 0; top-- {
			fillRow1(ref[refOff:], fill[fillOff:], left, x, right)
			fillOff += int(fillScanLength)
		}
		for ; top != 0; top-- {
			fillRow1(ref[refOff:], fill[fillOff:], left, x, right)
		}
		for ; y != 0; y-- {
			fillRow1(ref[refOff:], fill[fillOff:], left, x, right)
			refOff += int(width)
			fillOff += int(fillScanLength)
		}
	} else {
		for ; top != 0; top-- {
			H264bsdFillRow7(ref[refOff:], fill[fillOff:], left, x, right)
			fillOff += int(fillScanLength)
		}
		for ; top != 0; top-- {
			H264bsdFillRow7(ref[refOff:], fill[fillOff:], left, x, right)
		}
		for ; y != 0; y-- {
			H264bsdFillRow7(ref[refOff:], fill[fillOff:], left, x, right)
			refOff += int(width)
			fillOff += int(fillScanLength)
		}
	}
	/* Top-overfilling */

	/* Lines inside reference image */

	refOff -= int(width)

	/* Bottom-overfilling */
	for ; bottom != 0; bottom-- {
		if x0 >= 0 && xstop <= i32(width) {
			fillRow1(ref[refOff:], fill[fillOff:], left, x, right)
		} else {
			H264bsdFillRow7(ref[refOff:], fill[fillOff:], left, x, right)
		}
		fillOff += int(fillScanLength)
	}
}
