package h264enc

import "unsafe"

// pixel.go 像素原语:整块拷贝、SAD、参考帧边界扩展、1/2 与 1/4 像素插值。
// 对应 minih264e.h 的 PLAIN_C 像素函数段(C 6509-6793)、copy_8x8_s(C 7572-7586)
// 与 pix_copy_*(C 8325-8385)。
//
// 指针翻译约定(全包统一,跨模块调用方需遵守):
//   - C 的 guard 边界保证所有指针运算不会越出 plane 缓冲下界,故 C 指针相对
//     缓冲基址的偏移恒为非负。绝大多数入口直接接收"已定位"的切片,调用方用
//     基址切片重切(base[off:])表达 C 的指针算术;
//   - 少数函数(hpelLpfHor/hpelLpfVer/hpelLpfDiag/qpelInterpolateLuma/copyBorders)
//     在函数内部要做相对入口指针的负向访问(C 的 p-2 列/行、pic-guard),这类
//     入口采用 (buf 切片, off int) 双参数:buf 为 plane 完整缓冲切片(含 guard),
//     off 为 C 指针相对 buf[0] 的字节偏移,内部以 buf[off+i] 等价 C 的 p[i];
//   - 据此 IoYuv.Yuv[c] 约定为"plane 完整缓冲的基址切片"(含 guard),图像原点
//     位于 (stride+1)*guard 处,与 C io_yuv_set_pointers 的 yuv=base+(s+1)*guard
//     一致(C 11032-11044);无 guard 的紧凑缓冲(如 inp/dec 复用输入)原点即切片起点。
//
// 移植裁剪:denoise(SVC/降噪)分支不翻译;h264e_copy_8x8_s 虽位于 C 的
// H264E_SVC_API 条件段,但按任务要求保留(裁剪版无 SVC 层,供 P-skip 亮度回退使用)。

// byteclip 将中间结果裁剪到 [0,255] 并转为像素类型。对应 C byteclip(行 6509-6514)。
func byteclip(x int) uint8 {
	if x > 255 {
		x = 255
	}
	if x < 0 {
		x = 0
	}
	return uint8(x)
}

// hpelLpf 沿步距 s 做 H.264 半像素 6 抽头滤波(1 -5 20 20 -5 1),
// buf[off+i*s] 等价 C 指针 p[i*s]。对应 C hpel_lpf(行 6516-6519)。
func hpelLpf(buf []uint8, off, s int) int {
	return int(buf[off]) - 5*int(buf[off+s]) + 20*int(buf[off+2*s]) +
		20*int(buf[off+3*s]) - 5*int(buf[off+4*s]) + int(buf[off+5*s])
}

// hpelLpfDiag 对角(水平+垂直)半像素插值:先对 (y-2) 行、(x-2) 列起的窗口做
// 水平 6 抽头滤波存入中间面,再做垂直滤波并右移 10 位(两级 1/2 精度合成
// 对角 1/4 像素)。buf 为参考 plane 完整缓冲,off 为窗口基准点偏移,调用方须
// 保证 off ≥ 2*srcStride+2。对应 C hpel_lpf_diag(行 6535-6572)。
func hpelLpfDiag(buf []uint8, off, srcStride int, dst []uint8, w, h int) {
	if w == 16 && hpelDiagBlock(buf, off, srcStride, dst, h) {
		return
	}
	// 中间面尺寸 (h+5)×w,按 MB 上限 21×16 分配
	var scratch [21 * 16]int16
	for y := 0; y < h+5; y++ {
		// 水平滤波行窗口化(同 hpelLpfHor):一次切片免逐像素检查
		rs := off + (y-2)*srcStride
		if rs < 2 || rs+w+3 > len(buf) {
			// 越界回退:本行起全部走逐像素(保持原读序)
			for yy := y; yy < h+5; yy++ {
				r2 := off + (yy-2)*srcStride
				for x := 0; x < w; x++ {
					scratch[yy*w+x] = int16(hpelLpf(buf, r2+x, 1))
				}
			}
			break
		}
		src := buf[rs-2 : rs+w+3]
		sc := scratch[y*w : y*w+w]
		if w == 16 {
			// 宏块宽度固定时走向量路径,直接保存未舍入、未裁剪的中间值。
			hpelHorRowRawAsm(&src[0], &sc[0])
			continue
		}
		for x := range sc {
			// 利用 6 抽头系数的左右对称性,减少纯 Go 路径的乘加次数。
			sc[x] = int16(int(src[x]) + int(src[x+5]) -
				5*(int(src[x+1])+int(src[x+4])) +
				20*(int(src[x+2])+int(src[x+3])))
		}
	}
	// 垂直半像素结果直接写入 dst;
	// 16 宽度调用整行核(默认 amd64 为 SSE2),其余宽度保留标量路径。
	for y := 0; y < h; y++ {
		d := dst[y*16 : y*16+w]
		base := y * w
		if w == 16 {
			hpelVerRowRawAsm(&scratch[base], &scratch[base+w], &scratch[base+2*w],
				&scratch[base+3*w], &scratch[base+4*w], &scratch[base+5*w], &d[0])
			continue
		}
		r0 := scratch[base:]
		r1 := scratch[base+w:]
		r2 := scratch[base+2*w:]
		r3 := scratch[base+3*w:]
		r4 := scratch[base+4*w:]
		r5 := scratch[base+5*w:]
		for x := range d {
			half := int(r0[x]) - 5*int(r1[x]) + 20*int(r2[x]) +
				20*int(r3[x]) - 5*int(r4[x]) + int(r5[x])
			d[x] = byteclip((half + 512) >> 10)
		}
	}
}

// hpelLpfHor 水平半像素插值:每像素取同行 6 抽头滤波后右移 5 位。
// buf 为参考 plane 完整缓冲,off 为行起点偏移,调用方须保证 off ≥ 2。
// 对应 C hpel_lpf_hor(行 6574-6584)。
func hpelLpfHor(buf []uint8, off, srcStride int, dst []uint8, w, h int) {
	if w == 16 && hpelHorBlock(buf, off, srcStride, dst, h) {
		return
	}
	for y := 0; y < h; y++ {
		// 行窗口 [row-2, row+w+2) 一次切片,内层直接索引无边界检查;
		// 六抽头取 x-2..x+3(相对窗口 0..w+4),数值与逐像素 hpelLpf 一致
		rs := off + y*srcStride
		if rs < 2 || rs+w+3 > len(buf) {
			// 行窗口越界(极端 MV):余下行全部回退逐像素,结果一致
			for yy := y; yy < h; yy++ {
				r2 := off + yy*srcStride
				for x := 0; x < w; x++ {
					dst[yy*16+x] = byteclip((hpelLpf(buf, r2+x-2, 1) + 16) >> 5)
				}
			}
			return
		}
		if w == 16 {
			hpelHorRowAsm(&buf[rs-2], &dst[y*16])
			continue
		}
		row := buf[rs-2 : rs+w+3]
		d := dst[y*16 : y*16+w]
		for x := range d {
			d[x] = byteclip((int(row[x]) - 5*int(row[x+1]) + 20*int(row[x+2]) +
				20*int(row[x+3]) - 5*int(row[x+4]) + int(row[x+5]) + 16) >> 5)
		}
	}
}

// hpelLpfVer 垂直半像素插值:每像素取同列 6 抽头滤波后右移 5 位。
// buf 为参考 plane 完整缓冲,off 为块首偏移,调用方须保证 off ≥ 2*srcStride。
// 对应 C hpel_lpf_ver(行 6586-6596)。
func hpelLpfVer(buf []uint8, off, srcStride int, dst []uint8, w, h int) {
	if w == 16 && hpelVerBlock(buf, off, srcStride, dst, h) {
		return
	}
	// 与水平版同理:x 方向窗口 [off-2*stride, off+(h+3)*stride+w) 一次切片;
	// 每像素取 buf[r0], buf[r1]..buf[r5](行距 srcStride),数值与逐像素一致
	w0 := off - 2*srcStride
	w1 := off + (h+3)*srcStride + w
	if w0 < 0 || w1 > len(buf) || w1 < 0 {
		// 窗口越过缓冲边界(极端 MV 位置,调用点只保证逐像素索引合法):
		// 回退逐像素路径,结果一致
		for y := 0; y < h; y++ {
			row := off + (y-2)*srcStride
			for x := 0; x < w; x++ {
				dst[y*16+x] = byteclip((hpelLpf(buf, row+x, srcStride) + 16) >> 5)
			}
		}
		return
	}
	row := buf[w0:w1]
	for y := 0; y < h; y++ {
		base := y * srcStride // 行 y-2 相对窗口起点的偏移(窗口首行即 y=0 的读取行)
		if w == 16 {
			hpelVerRowAsm(&row[base], &row[base+srcStride], &row[base+2*srcStride],
				&row[base+3*srcStride], &row[base+4*srcStride], &row[base+5*srcStride], &dst[y*16])
			continue
		}
		d := dst[y*16 : y*16+w]
		r0 := row[base:]
		r1 := row[base+srcStride:]
		r2 := row[base+2*srcStride:]
		r3 := row[base+3*srcStride:]
		r4 := row[base+4*srcStride:]
		r5 := row[base+5*srcStride:]
		for x := range d {
			d[x] = byteclip((int(r0[x]) - 5*int(r1[x]) + 20*int(r2[x]) +
				20*int(r3[x]) - 5*int(r4[x]) + int(r5[x]) + 16) >> 5)
		}
	}
}

// average16x16Unalign 将整像素参考块与 dst 中已有预测按 (a+b+1)>>1 对位平均,
// src1 行宽任意(不对齐),dst 行宽固定 16。对应 C average_16x16_unalign(行 6598-6608)。
func average16x16Unalign(dst []uint8, src1 []uint8, src1Stride int) {
	avgRowsAsm(&dst[0], &src1[0], &dst[0], 16, 16, uintptr(src1Stride))
}

// qpelAverageWhAlign 将两个同布局(行宽 16)预测块按 (a+b+1)>>1 对位平均写入 dst。
// 对应 C h264e_qpel_average_wh_align(行 6610-6622)。
func qpelAverageWhAlign(src0 []uint8, src1 []uint8, dst []uint8, wh Point) {
	w := int(wh.X)
	h := int(wh.Y)
	if w == 16 {
		// 行宽 16 时两块在 16 行距缓冲内连续,整块一次 PAVGB
		avgRowsAsm(&src0[0], &src1[0], &dst[0], h, 16, 16)
		return
	}
	for y := 0; y < h; y++ {
		a := src0[y*16 : y*16+w]
		b := src1[y*16 : y*16+w]
		d := dst[y*16 : y*16+w]
		// SWAR:一次 8 字节并行做 (a+b+1)>>1。h = (a^b)&0x01 为逐字节
		// 进位低位,与逐字节加法平均值完全一致(PSAVGBBR 语义)。
		x := 0
		for ; x+8 <= w; x += 8 {
			av := *(*uint64)(unsafe.Pointer(&a[x]))
			bv := *(*uint64)(unsafe.Pointer(&b[x]))
			hb := (av ^ bv) & 0x0101010101010101 // 逐字节低位进位
			r := (av&^hb)>>1 + (bv&^hb)>>1 + hb
			*(*uint64)(unsafe.Pointer(&d[x])) = r
		}
		for ; x < w; x++ {
			d[x] = uint8((int(a[x]) + int(b[x]) + 1) >> 1)
		}
	}
}

// qpelInterpolateLuma 亮度 1/4 像素插值主入口:按小数 MV 分量位图选择
// 水平/垂直/对角滤波与整像素平均的组合路径。
// buf 为参考 plane 完整缓冲,off 为块首偏移(需预留滤波窗口的 guard 余量);
// dst 行宽固定 16。对应 C h264e_qpel_interpolate_luma(行 6624-6676)。
// 平均分支依赖 16×16 整块(C 中为 assert,裁剪版省略)。
// 热路径优化:整数 MV(位图 1)时直接走 copyWh,先于 scratch 的栈分配;
// Go 编译器据此把该函数其余路径的 [256]uint8 栈零初始化也前移为仅非整数
// MV 分支承担,整数拷贝调用成为无栈开销的叶调用。
func qpelInterpolateLuma(buf []uint8, off, srcStride int, dst []uint8, wh Point, dxdy Point) {
	// pos 位图:bit(x + 4*y) 置位,枚举 4×4 小数相位;见 C 头部注释的路径表
	pos := uint32(1) << uint(int32(dxdy.X)+4*int32(dxdy.Y))
	if pos == 1 {
		// 整数 MV:整块拷贝(最高频路径,零额外内存访问)
		copyWh(buf[off:], srcStride, dst, int(wh.X), int(wh.Y))
		return
	}
	var scratch [16 * 16]uint8
	dstused := 0
	if pos&0xe0ee != 0 { // 1110 0000 1110 1110:含水平分量
		d := 0
		if pos&0xe000 != 0 {
			d = srcStride // dx==3 时取下一行
		}
		hpelLpfHor(buf, off+d, srcStride, dst, int(wh.X), int(wh.Y))
		dstused++
	}
	if pos&0xbbb0 != 0 { // 1011 1011 1011 0000:含垂直分量
		d := 0
		if pos&0x8880 != 0 {
			d = 1 // dy 为奇数半采样时取右一列
		}
		if dstused != 0 {
			hpelLpfVer(buf, off+d, srcStride, scratch[:], int(wh.X), int(wh.Y))
		} else {
			hpelLpfVer(buf, off+d, srcStride, dst, int(wh.X), int(wh.Y))
		}
		dstused++
	}
	if pos&0x4e40 != 0 { // 0100 1110 0100 0000:对角分量
		if dstused != 0 {
			hpelLpfDiag(buf, off, srcStride, scratch[:], int(wh.X), int(wh.Y))
		} else {
			hpelLpfDiag(buf, off, srcStride, dst, int(wh.X), int(wh.Y))
		}
		dstused++
	}
	if pos&0xfafa != 0 { // 1111 1010 1111 1010:需与整像素参考平均
		if dstused == 2 {
			// 恰两个滤波结果:分别位于 dst 与 scratch(行宽 16),对位平均
			qpelAverageWhAlign(scratch[:], dst, dst, Point{X: 16, Y: 16})
			return
		}
		// 一个或三个滤波结果:与位移后的整像素参考平均;dx/dy==3 时取下一行/列
		off += int((dxdy.X+1)>>2) + int((dxdy.Y+1)>>2)*srcStride
		average16x16Unalign(dst, buf[off:], srcStride)
	}
}

// sad16Fixed 计算宽 16、高 h 的两块 SAD(b 侧行宽由调用方传入,参考块常用 16)。
// 供已知宽度的 ME 热点直调:函数体保持可内联,调用点经内联后直达
// sadBlockAsm(amd64/arm64 汇编内核),消除 sadBlock 通用包装的调用帧
// 与宽高分支;数值与 sadBlock(w=16) 完全一致。
func sad16Fixed(a []uint8, aStride int, b []uint8, bStride int, h int) int {
	return sadBlockAsm(&a[0], uintptr(aStride), &b[0], uintptr(bStride), h)
}

// sad8Fixed 计算宽 8、高 h 的两块 SAD,语义同 sad16Fixed(直调 sadBlock8Asm)。
func sad8Fixed(a []uint8, aStride int, b []uint8, bStride int, h int) int {
	return sadBlock8Asm(&a[0], uintptr(aStride), &b[0], uintptr(bStride), h)
}

// sadBlock 计算 w×h 块的绝对差和(SAD),b 侧行宽由调用方传入(参考块常用 16)。
// 对应 C sad_block(行 6707-6721)。
// 热点提示:已知宽度为 8/16 的调用点应改用 sad16Fixed/sad8Fixed,
// 使内联后直达汇编内核;本函数保留任意宽度的通用入口。
func sadBlock(a []uint8, aStride int, b []uint8, bStride int, w, h int) int {
	// amd64/arm64 下 8/16 宽度的运动估计 SAD 走架构专用汇编，其余情况保持纯 Go 计算。
	if w == 16 {
		return sadBlockAsm(&a[0], uintptr(aStride), &b[0], uintptr(bStride), h)
	}
	if w == 8 {
		return sadBlock8Asm(&a[0], uintptr(aStride), &b[0], uintptr(bStride), h)
	}
	sad := 0
	for r := 0; r < h; r++ {
		// 行切片让编译器把边界检查移出内层循环(消除逐像素检查);
		// 加减法与绝对值语义与逐像素版完全一致,不改变 SAD 数值
		ar := a[r*aStride : r*aStride+w]
		br := b[r*bStride : r*bStride+w]
		switch w {
		case 16:
			// 双累加器打断 sad 串行依赖;分支无关绝对值
			//(d>>31 为符号掩码,(d+mask)^mask 等价 |d|)
			var s0, s1 int
			for i := 0; i < 8; i++ {
				d := int(ar[i]) - int(br[i])
				m := d >> 31
				s0 += (d + m) ^ m
				d = int(ar[i+8]) - int(br[i+8])
				m = d >> 31
				s1 += (d + m) ^ m
			}
			sad += s0 + s1
		case 8:
			var s0 int
			for i := 0; i < 8; i++ {
				d := int(ar[i]) - int(br[i])
				m := d >> 31
				s0 += (d + m) ^ m
			}
			sad += s0
		default:
			for c := range ar {
				sad += absDiff(ar[c], br[c])
			}
		}
	}
	return sad
}

// absDiff 返回两个像素差的绝对值;与 int 减法取负的语义一致。
func absDiff(x, y uint8) int {
	d := int(x) - int(y)
	if d < 0 {
		return -d
	}
	return d
}

// sadMbUnlaign8x8 按宏块 4 个 8×8 子块分别计算 SAD(便于 P8x8 判决),
// b 行宽固定 16;sad 出参为 4 个子块结果,返回值为总和。
// 对应 C h264e_sad_mb_unlaign_8x8(行 6723-6732)。
// 子块宽度恒为 8:直调可内联的 sad8Fixed,消除通用 sadBlock 的分派层。
func sadMbUnlaign8x8(a []uint8, aStride int, b []uint8, sad *[4]int) int {
	sad[0] = sad8Fixed(a, aStride, b, 16, 8)
	sad[1] = sad8Fixed(a[8:], aStride, b[8:], 16, 8)
	a = a[8*aStride:]
	b = b[8*16:]
	sad[2] = sad8Fixed(a, aStride, b, 16, 8)
	sad[3] = sad8Fixed(a[8:], aStride, b[8:], 16, 8)
	return sad[0] + sad[1] + sad[2] + sad[3]
}

// sadMbUnlaignWh 按给定宽高计算 SAD,b 行宽固定 16。
// 对应 C h264e_sad_mb_unlaign_wh(行 6734-6737)。
// 保持可内联(ME 菱形搜索每候选 1 次的热点):内联后按宽度直达
// sad16Fixed/sad8Fixed(汇编内核直调)或通用 sadBlock。
// 数值与原实现逐位一致。
func sadMbUnlaignWh(a []uint8, aStride int, b []uint8, wh Point) int {
	if wh.X == 16 {
		return sad16Fixed(a, aStride, b, 16, int(wh.Y))
	}
	return sadBlock(a, aStride, b, 16, int(wh.X), int(wh.Y))
}

// copyBorders 扩展参考 plane 的 guard 边界:左右各 guard 列复制行内边缘像素,
// 上下各 guard 行整行复制(含左右边界)。buf 为 plane 完整缓冲切片,originOff
// 为图像原点相对 buf[0] 的偏移(= (行宽+1)*guard,见 io_yuv_set_pointers)。
// C 入参 pic 为原点指针并以负偏移访问边界,Go 以 (buf, originOff) 等价表达。
// 对应 C h264e_copy_borders(行 6777-6793)。
func copyBorders(buf []uint8, originOff, w, h, guard int) {
	rowbytes := w + 2*guard
	// 左右边界:每行向左复制 d[guard](行首有效像素)、向右复制行尾有效像素
	for r := 0; r < h; r++ {
		d := originOff - guard + r*rowbytes
		left := buf[d+guard]
		for i := 0; i < guard; i++ {
			buf[d+i] = left
		}
		right := buf[d+rowbytes-guard-1]
		for i := 0; i < guard; i++ {
			buf[d+rowbytes-guard+i] = right
		}
	}
	// 上下边界:首/末有效行(含左右边界)整行向下/向上复制 guard 遍
	top := originOff - guard
	bottom := originOff - guard + (h-1)*rowbytes
	d := originOff - guard - guard*rowbytes
	for r := 0; r < guard; r++ {
		copy(buf[d:d+rowbytes], buf[top:top+rowbytes])
		copy(buf[d+(guard+h)*rowbytes:d+(guard+h)*rowbytes+rowbytes], buf[bottom:bottom+rowbytes])
		d += rowbytes
	}
}

// pixCopyCroppedMb 将输入 MB(可能部分越出帧界)裁剪拷贝到 dStride×dStride
// 方形缓冲:有效区域逐行拷贝并向右扩展到行宽,底部整行复制补齐。
// 对应 C pix_copy_cropped_mb(行 8325-8351)。
func pixCopyCroppedMb(d []uint8, dStride int, s []uint8, sStride int, w, h int) {
	nbottom := dStride - h // 假设 dst 为 dStride 见方的方形缓冲
	sStride -= w
	di := 0
	si := 0
	for ; h > 0; h-- {
		var last uint8
		for c := w; c > 0; c-- {
			last = s[si]
			si++
			d[di] = last
			di++
		}
		for c := dStride - w; c > 0; c-- {
			d[di] = last // 行尾像素向右扩展
			di++
		}
		si += sStride
	}
	si = di - dStride
	for ; nbottom != 0; nbottom-- {
		copy(d[di:di+dStride], d[si:si+dStride]) // 末行向下扩展
		di += dStride
	}
}

// pixCopyPic 按行拷贝一整个图像分量(w×h,行宽任意)。
// 对应 C pix_copy_pic(行 8356-8364)。
func pixCopyPic(dst []uint8, dstStride int, src []uint8, srcStride int, w, h int) {
	for y := 0; y < h; y++ {
		copy(dst[y*dstStride:y*dstStride+w], src[y*srcStride:y*srcStride+w])
	}
}

// pixCopyReconPicToRef 将重建帧写入参考缓冲并扩展 guard 边界:
// const_input 模式下重建/参考缓冲直接交换(零拷贝),否则逐分量拷贝。
// 依据 io_yuv_set_pointers 布局,ref 原点偏移为 (stride+1)*guard。
// 对应 C pix_copy_recon_pic_to_ref(行 8369-8385)。
// 裁剪说明:C 中 long-term reference 的缓冲交换分支不翻译
// (max_long_term_reference_frames=0,仅短期参考)。
func pixCopyReconPicToRef(enc *encoderT) {
	h := enc.frame.h
	w := enc.frame.w
	guard := 16
	for c := 0; c < 3; c++ {
		refOrigin := (enc.ref.Stride[c] + 1) * guard
		if enc.param.ConstInputFlag != 0 {
			enc.ref.Yuv[c], enc.dec.Yuv[c] = enc.dec.Yuv[c], enc.ref.Yuv[c]
		} else {
			// dec 为紧凑布局(原点 0,有效行宽 w),逐行拷入 ref
			pixCopyPic(enc.ref.Yuv[c][refOrigin:], enc.ref.Stride[c], enc.dec.Yuv[c], w, w, h)
		}
		copyBorders(enc.ref.Yuv[c], refOrigin, w, h, guard)
		if c == 0 {
			// 色度平面尺寸与 guard 减半
			guard >>= 1
			w >>= 1
			h >>= 1
		}
	}
}
