package h264enc

import "unsafe"

// deblock.go 去块滤波模块:计算宏块边界滤波强度并对重建图像执行 H.264 环路去块滤波,
// 对应 minih264e.h 行 5728-6082 的 PLAIN_C 标量滤波内核(byteclip_deblock、deblock_chroma、
// deblock_luma_v/h 及 _s4 强滤波变体、h264e_deblock_luma/chroma)与行 10332-10513 的
// 帧级驱动(df_strength、mb_deblock)。
//
// 像素访问约定:C 中 pix 指针允许负偏移(pix[-1]、pix[-4*stride] 访问左/上邻居),
// Go 无指针运算,本模块所有滤波函数以 (buf []uint8, base int) 表达同一指针:
// buf 为平面缓冲切片(含宏块左侧/上方邻块数据),base 为 C 中 pix 所指像素的线性索引,
// 负偏移改写为 buf[base-k]。帧边界处会产生越界访问的滤波列/行由强度清零保证不被调用
// (mb_deblock 对 mbx==0 / mby==0 清零边界强度),与 C 的调用条件完全一致。
//
// 强度表布局:deblockParamsT.strength32 在 C 中按 uint8 别名访问(strength[32]),
// Go 经 deblockStrengthView 以小端字节视图等价实现;字节 0-15 为 4 个垂直边界列
// (每列 4 字节),字节 16-31 为 4 个水平边界行(每行 4 字节)。
//
// 移植裁剪:
//   - df_strength 的 H264E_SVC_API 分支(SVC intra 层间强度)删除,max_long_term_
//     reference_frames=0 下无 SVC 路径;
//   - MB_FLAG_SLICE_START_DEBLOCK_2 仅由多线程分支置位(H264E_MAX_THREADS 已裁剪),
//     恒为 0,判断保留以对齐 C 语义;
//   - long-term reference、denoise 与本模块无交集,未引入。

// deblockAlphaOfs 去块 alpha 查表偏移(对应 C ALPHA_OFS,行 7821),默认 0。
const deblockAlphaOfs = 0

// deblockBetaOfs 去块 beta 查表偏移(对应 C BETA_OFS,行 7822),默认 0。
const deblockBetaOfs = 0

// mbFlagSliceStartDeblock2 当前宏块为 slice 首 macroblock 的标志
// (对应 C MB_FLAG_SLICE_START_DEBLOCK_2,行 10327)。
const mbFlagSliceStartDeblock2 = 2

// deblockAbs 返回 x 的绝对值(对应 C ABS 宏,行 469:((x)>=0?(x):-(x)))。
func deblockAbs(x int) int {
	if x >= 0 {
		return x
	}
	return -x
}

// byteclipDeblock 将滤波结果钳制到 [0,255] 并转为像素(对应 C byteclip_deblock,行 5728-5739)。
func byteclipDeblock(x int) uint8 {
	if x > 255 {
		return 255
	}
	if x < 0 {
		return 0
	}
	return uint8(x)
}

// clipRange 将 src 钳制到 [-range, +range](对应 C clip_range,行 5741-5752)。
// C 参数名 range 与 Go 关键字冲突,改名 rang,语义不变。
func clipRange(rang int, src int) int {
	if src > rang {
		src = rang
	}
	if src < -rang {
		src = -rang
	}
	return src
}

// deblockStrengthView 返回 strength32 的小端字节视图(32 字节),
// 对应 C 中把 uint32_t strength32[8] 重新解释为 uint8_t strength[32] 的别名访问。
// 依赖小端平台语义,与 C 参考实现(x86/ARM 小端)一致;返回切片与 par 共享内存,
// 写视图即写 strength32。
func deblockStrengthView(par *deblockParamsT) []byte {
	return unsafe.Slice((*byte)(unsafe.Pointer(&par.strength32[0])), 32)
}

// deblockChroma 对一条色度边界(p0|q0)执行 2 像素宽滤波(对应 C deblock_chroma,行 5754-5786)。
// step 为像素步进:垂直边界调用传 1,水平边界调用传平面行跨度;
// thr/strength 为该边界的 TC0 与强度值。强度 0 直接返回,strength<4 走常规修正,
// 否则(=4)用跨边界 4 像素强平均。
func deblockChroma(buf []uint8, base int, step int, alpha int, beta int, thr int, strength int) {
	if strength == 0 {
		return
	}

	p1 := int(buf[base-2*step])
	p0 := int(buf[base-1*step])
	q0 := int(buf[base])
	q1 := int(buf[base+1*step])

	// 边界平坦性判定:任一差值超阈值则不滤波
	if deblockAbs(p0-q0) >= alpha || deblockAbs(p1-p0) >= beta || deblockAbs(q1-q0) >= beta {
		return
	}

	if strength < 4 {
		tC := thr + 1
		delta := (((q0-p0)*4 + (p1 - q1) + 4) >> 3)
		delta = clipRange(tC, delta)
		buf[base-1*step] = byteclipDeblock(p0 + delta)
		buf[base] = byteclipDeblock(q0 - delta)
	} else {
		buf[base-1*step] = uint8((2*p1 + p0 + q1 + 2) >> 2)
		buf[base] = uint8((2*q1 + q0 + p1 + 2) >> 2)
	}
}

// deblockLumaV 对 4 个垂直边界列执行常规强度滤波(对应 C deblock_luma_v,行 5788-5837)。
// base 为边界首列首像素索引,pthr/pstr 为 4 列各自的 TC0 与强度;
// 每列向下处理 4 行。强度为 0 的列整列跳过(C 中直接前进 4 行)。
// (abs(...)-thr) 连位与判负的技巧等价于三个平坦性条件同时成立,按位保真翻译。
// sp/sq 为 (ap-beta)>>31 的符号掩码(ap<beta 时为 -1),用于旁路 p2/q2 修正项。
func deblockLumaV(buf []uint8, base int, stride int, alpha int, beta int, pthr []uint8, pstr []uint8) {
	for i := 0; i < 4; i++ {
		if pstr[i] != 0 {
			thr := int(pthr[i])
			for cloop := 4; cloop != 0; cloop-- {
				p1 := int(buf[base-2])
				p0 := int(buf[base-1])
				q0 := int(buf[base])
				q1 := int(buf[base+1])

				if ((deblockAbs(p0-q0) - alpha) & (deblockAbs(p1-p0) - beta) & (deblockAbs(q1-q0) - beta)) < 0 {
					p2 := int(buf[base-3])
					q2 := int(buf[base+2])
					ap := deblockAbs(p2 - p0)
					aq := deblockAbs(q2 - q0)
					delta := (((q0-p0)*4 + (p1 - q1) + 4) >> 3)

					sp := (ap - beta) >> 31
					sq := (aq - beta) >> 31
					d2 := (((p2 + ((p0 + q0 + 1) >> 1)) >> 1) - p1) & sp
					d2 = clipRange(thr, d2)
					buf[base-2] = uint8(p1 + d2)
					d2 = (((q2 + ((p0 + q0 + 1) >> 1)) >> 1) - q1) & sq
					d2 = clipRange(thr, d2)
					buf[base+1] = uint8(q1 + d2)
					tC := thr - sp - sq
					delta = clipRange(tC, delta)
					buf[base-1] = byteclipDeblock(p0 + delta)
					buf[base] = byteclipDeblock(q0 - delta)
				}
				base += stride
			}
		} else {
			base += 4 * stride
		}
	}
}

// deblockLumaHS4 对水平边界行执行强滤波模式 #4(对应 C deblock_luma_h_s4,行 5839-5888)。
// 整行 16 列逐列处理,列推进 base++。两侧 ap/aq<beta 且边界差足够小时
// 连带修正 p2/p3、q2/q3;short_p/short_q 的累加展开式与 C 逐项一致
// (等价于标准 8 抽头平均 (2p3+3p2+p1+p0+q0+4)>>3 等,保留 C 的合并写法)。
func deblockLumaHS4(buf []uint8, base int, stride int, alpha int, beta int) {
	for cloop := 16; cloop != 0; cloop-- {
		p1 := int(buf[base-2*stride])
		p0 := int(buf[base-1*stride])
		q0 := int(buf[base])
		q1 := int(buf[base+1*stride])
		absP0Q0 := deblockAbs(p0 - q0)
		absP1P0 := deblockAbs(p1 - p0)
		absQ1Q0 := deblockAbs(q1 - q0)
		if absP0Q0 < alpha && absP1P0 < beta && absQ1Q0 < beta {
			shortP := (2*p1 + p0 + q1 + 2)
			shortQ := (2*q1 + q0 + p1 + 2)

			if absP0Q0 < ((alpha >> 2) + 2) {
				p2 := int(buf[base-3*stride])
				q2 := int(buf[base+2*stride])
				ap := deblockAbs(p2 - p0)
				aq := deblockAbs(q2 - q0)
				if ap < beta {
					t := p2 + p1 + p0 + q0 + 2
					p3 := int(buf[base-4*stride])
					shortP += t - p1 + q0
					shortP >>= 1
					buf[base-2*stride] = uint8(t >> 2)
					buf[base-3*stride] = uint8((2*p3 + 2*p2 + t + 2) >> 3)
				}
				if aq < beta {
					t := q2 + q1 + p0 + q0 + 2
					q3 := int(buf[base+3*stride])
					shortQ += (t - q1 + p0)
					shortQ >>= 1
					buf[base+1*stride] = uint8(t >> 2)
					buf[base+2*stride] = uint8((2*q3 + 2*q2 + t + 2) >> 3)
				}
			}
			buf[base-1*stride] = uint8(shortP >> 2)
			buf[base] = uint8(shortQ >> 2)
		}
		base++
	}
}

// deblockLumaVS4 对垂直边界列执行强滤波模式 #4(对应 C deblock_luma_v_s4,行 5890-5931)。
// 整列 16 行逐行处理,行推进 base+=stride;p/q 两侧独立判定,ap/aq<beta 时
// 滤波扩展到 p2/p3、q2/q3,否则仅修正紧邻边界的一像素。
func deblockLumaVS4(buf []uint8, base int, stride int, alpha int, beta int) {
	for cloop := 16; cloop != 0; cloop-- {
		p2 := int(buf[base-3])
		p1 := int(buf[base-2])
		p0 := int(buf[base-1])
		q0 := int(buf[base])
		q1 := int(buf[base+1])
		q2 := int(buf[base+2])
		if deblockAbs(p0-q0) < alpha && deblockAbs(p1-p0) < beta && deblockAbs(q1-q0) < beta {
			ap := deblockAbs(p2 - p0)
			aq := deblockAbs(q2 - q0)

			if ap < beta && deblockAbs(p0-q0) < ((alpha>>2)+2) {
				p3 := int(buf[base-4])
				buf[base-1] = uint8((p2 + 2*p1 + 2*p0 + 2*q0 + q1 + 4) >> 3)
				buf[base-2] = uint8((p2 + p1 + p0 + q0 + 2) >> 2)
				buf[base-3] = uint8((2*p3 + 3*p2 + p1 + p0 + q0 + 4) >> 3)
			} else {
				buf[base-1] = uint8((2*p1 + p0 + q1 + 2) >> 2)
			}

			if aq < beta && deblockAbs(p0-q0) < ((alpha>>2)+2) {
				q3 := int(buf[base+3])
				buf[base] = uint8((q2 + 2*q1 + 2*q0 + 2*p0 + p1 + 4) >> 3)
				buf[base+1] = uint8((q2 + q1 + p0 + q0 + 2) >> 2)
				buf[base+2] = uint8((2*q3 + 3*q2 + q1 + q0 + p0 + 4) >> 3)
			} else {
				buf[base] = uint8((2*q1 + q0 + p1 + 2) >> 2)
			}
		}
		base += stride
	}
}

// deblockLumaH 对 4 个水平边界行执行常规强度滤波(对应 C deblock_luma_h,行 5933-5984)。
// base 为边界首行首像素索引,pthr/pstr 为 4 行各自的 TC0 与强度;每行向右处理 4 列,
// 列推进 base++。与 deblockLumaV 同构,仅像素步进方向不同(sp/sq 计算顺序与 C 一致)。
func deblockLumaH(buf []uint8, base int, stride int, alpha int, beta int, pthr []uint8, pstr []uint8) {
	for i := 0; i < 4; i++ {
		if pstr[i] != 0 {
			thr := int(pthr[i])
			for cloop := 4; cloop != 0; cloop-- {
				p1 := int(buf[base-2*stride])
				p0 := int(buf[base-1*stride])
				q0 := int(buf[base])
				q1 := int(buf[base+1*stride])

				if ((deblockAbs(p0-q0) - alpha) & (deblockAbs(p1-p0) - beta) & (deblockAbs(q1-q0) - beta)) < 0 {
					p2 := int(buf[base-3*stride])
					q2 := int(buf[base+2*stride])
					ap := deblockAbs(p2 - p0)
					aq := deblockAbs(q2 - q0)
					delta := (((q0-p0)*4 + (p1 - q1) + 4) >> 3)

					sp := (ap - beta) >> 31
					d2 := (((p2 + ((p0 + q0 + 1) >> 1)) >> 1) - p1) & sp
					d2 = clipRange(thr, d2)
					buf[base-2*stride] = uint8(p1 + d2)

					sq := (aq - beta) >> 31
					d2 = (((q2 + ((p0 + q0 + 1) >> 1)) >> 1) - q1) & sq
					d2 = clipRange(thr, d2)
					buf[base+1*stride] = uint8(q1 + d2)

					tC := thr - sp - sq
					delta = clipRange(tC, delta)

					buf[base-1*stride] = byteclipDeblock(p0 + delta)
					buf[base] = byteclipDeblock(q0 - delta)
				}
				base++
			}
		} else {
			base += 4
		}
	}
}

// deblockChromaV 对 8x8 色度块的垂直中缝滤波(对应 C deblock_chroma_v,行 5986-5994)。
// step=1 滤波体内联展开,消除逐行函数调用;thr/str 按行号 i>>1 索引,
// 即上下两个 4 行段共用一组参数。滤波逻辑与 deblockChroma 逐句一致,输出逐字节相同。
func deblockChromaV(buf []uint8, base int, stride int, a int, b int, thr []uint8, str []uint8) {
	for i := 0; i < 8; i++ {
		if s := int(str[i>>1]); s != 0 {
			// deblockChroma step=1 内联:p1/p0/q0/q1 位于 base-2/-1/0/+1
			p1 := int(buf[base-2])
			p0 := int(buf[base-1])
			q0 := int(buf[base])
			q1 := int(buf[base+1])
			if deblockAbs(p0-q0) < a && deblockAbs(p1-p0) < b && deblockAbs(q1-q0) < b {
				if s < 4 {
					delta := clipRange(int(thr[i>>1])+1, ((q0-p0)*4+(p1-q1)+4)>>3)
					buf[base-1] = byteclipDeblock(p0 + delta)
					buf[base] = byteclipDeblock(q0 - delta)
				} else {
					buf[base-1] = uint8((2*p1 + p0 + q1 + 2) >> 2)
					buf[base] = uint8((2*q1 + q0 + p1 + 2) >> 2)
				}
			}
		}
		base += stride
	}
}

// deblockChromaH 对 8x8 色度块的水平中缝滤波(对应 C deblock_chroma_h,行 5996-6004)。
// step=stride 滤波体内联展开,消除逐列函数调用;thr/str 按列号 i>>1 索引,
// 即左右两个 4 列段共用一组参数。滤波逻辑与 deblockChroma 逐句一致,输出逐字节相同。
func deblockChromaH(buf []uint8, base int, stride int, a int, b int, thr []uint8, str []uint8) {
	for i := 0; i < 8; i++ {
		if s := int(str[i>>1]); s != 0 {
			// deblockChroma step=stride 内联:p1/p0/q0/q1 位于 base∓2*stride/-stride/0/+stride
			p1 := int(buf[base-2*stride])
			p0 := int(buf[base-stride])
			q0 := int(buf[base])
			q1 := int(buf[base+stride])
			if deblockAbs(p0-q0) < a && deblockAbs(p1-p0) < b && deblockAbs(q1-q0) < b {
				if s < 4 {
					delta := clipRange(int(thr[i>>1])+1, ((q0-p0)*4+(p1-q1)+4)>>3)
					buf[base-stride] = byteclipDeblock(p0 + delta)
					buf[base] = byteclipDeblock(q0 - delta)
				} else {
					buf[base-stride] = uint8((2*p1 + p0 + q1 + 2) >> 2)
					buf[base] = uint8((2*q1 + q0 + p1 + 2) >> 2)
				}
			}
		}
		base++
	}
}

// h264eDeblockChroma 按 deblockParamsT 对一个宏块的色度平面执行去块滤波
// (对应 C h264e_deblock_chroma,行 6006-6040)。base 为当前宏块色度起点索引
// (对应 C 的 pix 指针)。垂直中缝在 luma 列 0/8 对应的 chroma 列 0/4,
// 分别使用 alpha[0]/alpha[1] 与 strength32 第 0/2 组;水平中缝在 chroma 行 0/4,
// 使用 alpha[2]/alpha[3] 与 strength32 第 4/6 组(水平组从字节 16 起算)。
func h264eDeblockChroma(buf []uint8, stride int, par *deblockParamsT, base int) {
	strength := deblockStrengthView(par)
	a := int(par.alpha[0])
	b := int(par.beta[0])
	for x := 0; x < 16; x += 8 {
		str := par.strength32[x>>2]
		if str != 0 && a != 0 {
			deblockChromaV(buf, base+(x>>1), stride, a, b, par.tc0[x:x+8], strength[x:x+8])
		}
		a = int(par.alpha[1])
		b = int(par.beta[1])
	}
	a = int(par.alpha[2])
	b = int(par.beta[2])
	for y := 0; y < 16; y += 8 {
		// C 按字节视图读 *(uint32_t*)&strength[16+y],y=8 时为字节 24-27;
		// 不能按 strength32 数组下标换算,中缝组在布局中不相邻
		str := uint32(strength[16+y]) | uint32(strength[17+y])<<8 | uint32(strength[18+y])<<16 | uint32(strength[19+y])<<24
		if str != 0 && a != 0 {
			deblockChromaH(buf, base, stride, a, b, par.tc0[16+y:16+y+8], strength[16+y:16+y+8])
		}
		base += 4 * stride
		a = int(par.alpha[3])
		b = int(par.beta[3])
	}
}

// h264eDeblockLuma 按 deblockParamsT 对一个宏块的亮度平面执行去块滤波
// (对应 C h264e_deblock_luma,行 6042-6082)。base 为当前宏块亮度起点索引
// (对应 C 的 pix 指针)。4 个垂直边界列分别使用 alpha[0]/alpha[1] 与 strength32[0..3],
// 4 个水平边界行使用 alpha[2]/alpha[3] 与 strength32[4..7](字节 16 起);
// 边界 4 字节强度全为 4 时走 s4 强滤波,否则非零强度且 alpha 非零时走常规滤波。
func h264eDeblockLuma(buf []uint8, stride int, par *deblockParamsT, base int) {
	strength := deblockStrengthView(par)
	a := int(par.alpha[0])
	b := int(par.beta[0])
	for x := 0; x < 16; x += 4 {
		str := par.strength32[x>>2]
		// C 中 (uint8_t)str == 4:小端下取打包值低字节,即该列首字节强度为 4
		if uint8(str) == 4 {
			deblockLumaVS4(buf, base+x, stride, a, b)
		} else if str != 0 && a != 0 {
			deblockLumaV(buf, base+x, stride, a, b, par.tc0[x:x+4], strength[x:x+4])
		}
		a = int(par.alpha[1])
		b = int(par.beta[1])
	}
	a = int(par.alpha[2])
	b = int(par.beta[2])
	for y := 0; y < 16; y += 4 {
		str := par.strength32[4+(y>>2)]
		if uint8(str) == 4 {
			deblockLumaHS4(buf, base, stride, a, b)
		} else if str != 0 && a != 0 {
			deblockLumaH(buf, base, stride, a, b, par.tc0[16+y:16+y+4], strength[16+y:16+y+4])
		}
		a = int(par.alpha[3])
		b = int(par.beta[3])
		base += 4 * stride
	}
}

// dfStrength 计算当前宏块 4 列 + 4 行边界的去块强度
// (对应 C df_strength,行 10332-10434;SVC 分支裁剪,IntraBLFlag 参数随之移除)。
// strength 为 32 字节强度表(deblockStrengthView 视图),写入即同步 strength32。
// 强度来源:帧间宏块按 nzflag 非零位图(优先,强度 2)与边界两侧 MV 差异(强度 1)判定;
// 帧内宏块内部边界强度 3,与帧内邻块的边界强度 4。
// nzflag 为 24 位位图描述当前宏块及其邻域 4x4 块非零系数分布,内循环每次右移一位,
// 每列/行处理完后额外右移一位(位图行宽 5,实际使用 4);mv 为 df_mv 游标,同样
// 内循环 +1、外循环 +1(5 宽阵列换行)。sv 写垂直列(字节步进 4,外循环回退 15 净 +1),
// sh 写水平行(步进 1)。
func dfStrength(df *deblockFilterT, mbType int, mbx int, strength []uint8) {
	flag := int(df.nzflag)
	// 保存当前宏块的 nz 高 4 位作为上邻标志,供下一行宏块更新 nzflag 使用
	df.dfNzflag[mbx] = uint8(flag >> 20)

	if mbType < 5 {
		if flag&(3<<4) != 0 { // 下邻含非零系数
			strength[0] = 2
		} else if mvDiffers3(df.dfMv[4], df.dfMv[5]) {
			strength[0] = 1
		} else {
			strength[0] = 0
		}
		if flag&(1<<0|1<<5) != 0 { // 当前/右下含非零系数
			strength[16] = 2
		} else if mvDiffers3(df.dfMv[0], df.dfMv[5]) {
			strength[16] = 1
		} else {
			strength[16] = 0
		}
		if flag&(3<<5) != 0 { // 下邻含非零系数
			strength[4] = 2
		} else if mvDiffers3(df.dfMv[5], df.dfMv[6]) {
			strength[4] = 1
		} else {
			strength[4] = 0
		}
		if flag&(1<<1|1<<6) != 0 { // 当前/右下含非零系数
			strength[17] = 2
		} else if mvDiffers3(df.dfMv[1], df.dfMv[6]) {
			strength[17] = 1
		} else {
			strength[17] = 0
		}
		if flag&(3<<6) != 0 { // 下邻含非零系数
			strength[8] = 2
		} else if mvDiffers3(df.dfMv[6], df.dfMv[7]) {
			strength[8] = 1
		} else {
			strength[8] = 0
		}
		if flag&(1<<2|1<<7) != 0 { // 当前/右下含非零系数
			strength[18] = 2
		} else if mvDiffers3(df.dfMv[2], df.dfMv[7]) {
			strength[18] = 1
		} else {
			strength[18] = 0
		}
		if flag&(3<<7) != 0 { // 下邻含非零系数
			strength[12] = 2
		} else if mvDiffers3(df.dfMv[7], df.dfMv[8]) {
			strength[12] = 1
		} else {
			strength[12] = 0
		}
		if flag&(1<<3|1<<8) != 0 { // 当前/右下含非零系数
			strength[19] = 2
		} else if mvDiffers3(df.dfMv[3], df.dfMv[8]) {
			strength[19] = 1
		} else {
			strength[19] = 0
		}
		if flag&(3<<9) != 0 { // 下邻含非零系数
			strength[1] = 2
		} else if mvDiffers3(df.dfMv[9], df.dfMv[10]) {
			strength[1] = 1
		} else {
			strength[1] = 0
		}
		if flag&(1<<5|1<<10) != 0 { // 当前/右下含非零系数
			strength[20] = 2
		} else if mvDiffers3(df.dfMv[5], df.dfMv[10]) {
			strength[20] = 1
		} else {
			strength[20] = 0
		}
		if flag&(3<<10) != 0 { // 下邻含非零系数
			strength[5] = 2
		} else if mvDiffers3(df.dfMv[10], df.dfMv[11]) {
			strength[5] = 1
		} else {
			strength[5] = 0
		}
		if flag&(1<<6|1<<11) != 0 { // 当前/右下含非零系数
			strength[21] = 2
		} else if mvDiffers3(df.dfMv[6], df.dfMv[11]) {
			strength[21] = 1
		} else {
			strength[21] = 0
		}
		if flag&(3<<11) != 0 { // 下邻含非零系数
			strength[9] = 2
		} else if mvDiffers3(df.dfMv[11], df.dfMv[12]) {
			strength[9] = 1
		} else {
			strength[9] = 0
		}
		if flag&(1<<7|1<<12) != 0 { // 当前/右下含非零系数
			strength[22] = 2
		} else if mvDiffers3(df.dfMv[7], df.dfMv[12]) {
			strength[22] = 1
		} else {
			strength[22] = 0
		}
		if flag&(3<<12) != 0 { // 下邻含非零系数
			strength[13] = 2
		} else if mvDiffers3(df.dfMv[12], df.dfMv[13]) {
			strength[13] = 1
		} else {
			strength[13] = 0
		}
		if flag&(1<<8|1<<13) != 0 { // 当前/右下含非零系数
			strength[23] = 2
		} else if mvDiffers3(df.dfMv[8], df.dfMv[13]) {
			strength[23] = 1
		} else {
			strength[23] = 0
		}
		if flag&(3<<14) != 0 { // 下邻含非零系数
			strength[2] = 2
		} else if mvDiffers3(df.dfMv[14], df.dfMv[15]) {
			strength[2] = 1
		} else {
			strength[2] = 0
		}
		if flag&(1<<10|1<<15) != 0 { // 当前/右下含非零系数
			strength[24] = 2
		} else if mvDiffers3(df.dfMv[10], df.dfMv[15]) {
			strength[24] = 1
		} else {
			strength[24] = 0
		}
		if flag&(3<<15) != 0 { // 下邻含非零系数
			strength[6] = 2
		} else if mvDiffers3(df.dfMv[15], df.dfMv[16]) {
			strength[6] = 1
		} else {
			strength[6] = 0
		}
		if flag&(1<<11|1<<16) != 0 { // 当前/右下含非零系数
			strength[25] = 2
		} else if mvDiffers3(df.dfMv[11], df.dfMv[16]) {
			strength[25] = 1
		} else {
			strength[25] = 0
		}
		if flag&(3<<16) != 0 { // 下邻含非零系数
			strength[10] = 2
		} else if mvDiffers3(df.dfMv[16], df.dfMv[17]) {
			strength[10] = 1
		} else {
			strength[10] = 0
		}
		if flag&(1<<12|1<<17) != 0 { // 当前/右下含非零系数
			strength[26] = 2
		} else if mvDiffers3(df.dfMv[12], df.dfMv[17]) {
			strength[26] = 1
		} else {
			strength[26] = 0
		}
		if flag&(3<<17) != 0 { // 下邻含非零系数
			strength[14] = 2
		} else if mvDiffers3(df.dfMv[17], df.dfMv[18]) {
			strength[14] = 1
		} else {
			strength[14] = 0
		}
		if flag&(1<<13|1<<18) != 0 { // 当前/右下含非零系数
			strength[27] = 2
		} else if mvDiffers3(df.dfMv[13], df.dfMv[18]) {
			strength[27] = 1
		} else {
			strength[27] = 0
		}
		if flag&(3<<19) != 0 { // 下邻含非零系数
			strength[3] = 2
		} else if mvDiffers3(df.dfMv[19], df.dfMv[20]) {
			strength[3] = 1
		} else {
			strength[3] = 0
		}
		if flag&(1<<15|1<<20) != 0 { // 当前/右下含非零系数
			strength[28] = 2
		} else if mvDiffers3(df.dfMv[15], df.dfMv[20]) {
			strength[28] = 1
		} else {
			strength[28] = 0
		}
		if flag&(3<<20) != 0 { // 下邻含非零系数
			strength[7] = 2
		} else if mvDiffers3(df.dfMv[20], df.dfMv[21]) {
			strength[7] = 1
		} else {
			strength[7] = 0
		}
		if flag&(1<<16|1<<21) != 0 { // 当前/右下含非零系数
			strength[29] = 2
		} else if mvDiffers3(df.dfMv[16], df.dfMv[21]) {
			strength[29] = 1
		} else {
			strength[29] = 0
		}
		if flag&(3<<21) != 0 { // 下邻含非零系数
			strength[11] = 2
		} else if mvDiffers3(df.dfMv[21], df.dfMv[22]) {
			strength[11] = 1
		} else {
			strength[11] = 0
		}
		if flag&(1<<17|1<<22) != 0 { // 当前/右下含非零系数
			strength[30] = 2
		} else if mvDiffers3(df.dfMv[17], df.dfMv[22]) {
			strength[30] = 1
		} else {
			strength[30] = 0
		}
		if flag&(3<<22) != 0 { // 下邻含非零系数
			strength[15] = 2
		} else if mvDiffers3(df.dfMv[22], df.dfMv[23]) {
			strength[15] = 1
		} else {
			strength[15] = 0
		}
		if flag&(1<<18|1<<23) != 0 { // 当前/右下含非零系数
			strength[31] = 2
		} else if mvDiffers3(df.dfMv[18], df.dfMv[23]) {
			strength[31] = 1
		} else {
			strength[31] = 0
		}
	} else {
		// 帧内:去块模式 #3,内部 3 列与内部 3 行强度全 3
		// (对应 C 对 strength32[1..3] 与 strength32[5..7] 写 0x03030303);
		// 左列与顶行由下方邻块类型条件覆盖
		for k := 4; k < 16; k++ {
			strength[k] = 3
		}
		for k := 20; k < 32; k++ {
			strength[k] = 3
		}
	}
	// 左邻或当前宏块为帧内 → 左列用强滤波模式 #4(对应 C strength32[0]=0x04040404)。
	// mbx==0 时 C 为投机读 df->mb_type[-1],Go 跳过读取:该值仅影响 strength32[0],
	// 而 mb_deblock 在 mbx==0 时会将其清零,行为一致
	if mbType >= 5 || (mbx > 0 && df.mbType[mbx-1] >= 5) {
		for k := 0; k < 4; k++ {
			strength[k] = 4
		}
	}
	// 上邻或当前宏块为帧内 → 顶行用强滤波模式 #4(对应 C strength32[4]=0x04040404)
	if mbType >= 5 || df.mbType[mbx] >= 5 {
		for k := 16; k < 20; k++ {
			strength[k] = 4
		}
	}
	df.mbType[mbx] = int8(mbType)
}

// dfRecordParams 在当前宏块编码完成时记录其去块滤波参数(不修改像素)。
// 与 C mb_deblock 的参数计算段逐句对应:
//   - dfStrength 计算 4 列 + 4 行边界强度并更新 df 运行状态(nzflag/dfMv/mbType);
//   - 帧左边界/slice 首宏块清零左列强度,帧顶/slice 首行清零顶行强度
//     (slice 首行由 slice.startRow 统一表达,单 slice 恒 0);
//   - 顶边界/左边界 alpha/beta 用相邻宏块 QP 均值查表,内部边界用当前 QP;
//   - 色度轮 QP 经 qpy2qpc 映射后存入 par.qpC,滤波重放时据此重算色度参数。
//
// qpTop/qpLeft 为上一行/左邻宏块的亮度 QP,读自 df.dfQP 行状态
// (无邻块时 0,与 C 的 df_qp 初值一致,此时对应边界强度已被清零,
// 数值不参与滤波)。
// 记录的参数存入 df.par[mbNum],帧尾由 deblockPicture 按光栅序消费。
func dfRecordParams(df *deblockFilterT, mbType int, qpThis int, mbx int, mby int, mbNum int) {
	par := &df.par[mbNum]
	strength := deblockStrengthView(par)

	dfStrength(df, mbType, mbx, strength)
	if mbx == 0 {
		par.strength32[0] = 0 // 帧左边界:左边界无邻块,不滤波
	}
	if mby == 0 {
		par.strength32[4] = 0 // 帧顶或 slice 首行:上边界无可滤波邻块
	}

	// 全零强度快速路径:亮度/色度 8 组边界强度全为 0 时滤波整体为空操作
	// (所有滤波入口按组检查 str!=0),只需推进行 QP 状态供下宏块顶边界使用;
	// 不写 alpha/beta/tc0/qpC 也不置 parValid,deblockPicture 按 parValid 跳过
	// 整宏块(含色度参数重算),与逐项执行的输出逐字节一致。
	if par.strength32[0]|par.strength32[1]|par.strength32[2]|par.strength32[3]|
		par.strength32[4]|par.strength32[5]|par.strength32[6]|par.strength32[7] == 0 {
		df.dfQP[mbx] = uint8(qpThis)
		return
	}

	qpTop := int(df.dfQP[mbx])
	qpLeft := 0
	if mbx > 0 {
		qpLeft = int(df.dfQP[mbx-1])
	}
	df.dfQP[mbx] = uint8(qpThis)
	par.qpC[0] = uint8(qpy2qpc[qpThis+rcDqpChroma])
	par.qpC[1] = uint8(qpy2qpc[qpLeft+rcDqpChroma])
	par.qpC[2] = uint8(qpy2qpc[qpTop+rcDqpChroma])

	if par.strength32[0] != 0 {
		qp := (qpLeft + qpThis + 1) >> 1
		lut := &aTc0B[qp-10+deblockAlphaOfs]
		par.alpha[0] = lut[0]
		par.beta[0] = lut[4+(deblockBetaOfs-deblockAlphaOfs)*5]
		for i := 0; i < 4; i++ {
			par.tc0[i] = lut[strength[i]]
		}
	}
	if par.strength32[4] != 0 {
		qp := (qpTop + qpThis + 1) >> 1
		lut := &aTc0B[qp-10+deblockAlphaOfs]
		par.alpha[2] = lut[0]
		par.beta[2] = lut[4+(deblockBetaOfs-deblockAlphaOfs)*5]
		for i := 0; i < 4; i++ {
			par.tc0[16+i] = lut[strength[16+i]]
		}
	}

	lut := &aTc0B[qpThis-10+deblockAlphaOfs]
	par.alpha[1] = lut[0]
	par.alpha[3] = lut[0]
	par.beta[1] = lut[4+(deblockBetaOfs-deblockAlphaOfs)*5]
	par.beta[3] = lut[4+(deblockBetaOfs-deblockAlphaOfs)*5]
	for i := 4; i < 16; i++ {
		par.tc0[i] = lut[strength[i]]
		par.tc0[16+i] = lut[strength[16+i]]
	}
	df.parValid[mbNum] = true
}

// deblockPicture 一帧全部宏块重构完成后,按宏块光栅序对重建帧执行去块滤波
// (标准 H.264 时序:帧内预测用未滤波邻块,整帧重构后再滤波)。
// 单 slice 与并行固定行 slice 均在 encodeSlicesParallel/encodeSlice 返回后的
// 帧级位置调用;dec 平面为整帧布局(含 ConstInputFlag 原点偏移)。
// 亮度参数直接使用编码期记录值;色度参数按记录的色度 QP 重算
// (等价 mbDeblock 第二轮循环,含 OMX 兼容的 tc0 组复制)。
func deblockPicture(enc *encoderT) {
	nmbx := enc.frame.nmbx
	nmby := enc.frame.nmby
	// 非 const_input 模式 dec 为紧凑布局(原点 0);const_input 模式带 guard 原点
	origin := 0
	if enc.param.ConstInputFlag != 0 {
		origin = planeOrigin(&enc.dec, 0)
	}
	for mby := 0; mby < nmby; mby++ {
		for mbx := 0; mbx < nmbx; mbx++ {
			mbNum := mby*nmbx + mbx
			if !enc.df.parValid[mbNum] {
				continue
			}
			par := &enc.df.par[mbNum]
			lumaBase := origin + mby*16*enc.dec.Stride[0] + mbx*16
			h264eDeblockLuma(enc.dec.Yuv[0], enc.dec.Stride[0], par, lumaBase)

			// 色度轮:按记录的色度 QP 三元组重算 alpha/beta/tc0。
			// 仅存在非零边界强度时才有滤波消费这些参数;全零组(快路径下不会到达,
			// 部分零组时逐组条件跳过)重算结果不被读取,整段条件化跳过输出不变。
			if par.strength32[0]|par.strength32[1]|par.strength32[2]|par.strength32[3]|
				par.strength32[4]|par.strength32[5]|par.strength32[6]|par.strength32[7] != 0 {
				strength := deblockStrengthView(par)
				qpThis := int(par.qpC[0])
				qpLeft := int(par.qpC[1])
				qpTop := int(par.qpC[2])
				if par.strength32[0] != 0 {
					qp := (qpLeft + qpThis + 1) >> 1
					lut := &aTc0B[qp-10+deblockAlphaOfs]
					par.alpha[0] = lut[0]
					par.beta[0] = lut[4+(deblockBetaOfs-deblockAlphaOfs)*5]
					for i := 0; i < 4; i++ {
						par.tc0[i] = lut[strength[i]]
					}
				}
				if par.strength32[4] != 0 {
					qp := (qpTop + qpThis + 1) >> 1
					lut := &aTc0B[qp-10+deblockAlphaOfs]
					par.alpha[2] = lut[0]
					par.beta[2] = lut[4+(deblockBetaOfs-deblockAlphaOfs)*5]
					for i := 0; i < 4; i++ {
						par.tc0[16+i] = lut[strength[16+i]]
					}
				}
				lut := &aTc0B[qpThis-10+deblockAlphaOfs]
				par.alpha[1] = lut[0]
				par.alpha[3] = lut[0]
				par.beta[1] = lut[4+(deblockBetaOfs-deblockAlphaOfs)*5]
				par.beta[3] = lut[4+(deblockBetaOfs-deblockAlphaOfs)*5]
				for i := 4; i < 16; i++ {
					par.tc0[i] = lut[strength[i]]
					par.tc0[16+i] = lut[strength[16+i]]
				}
				copy(par.tc0[4:8], par.tc0[8:12])
				copy(par.tc0[20:24], par.tc0[24:28])
			}
			for i := 2; i != 0; i-- {
				// 色度宏块 8x8:起点偏移按行宽 8 计算;guard 原点按平面减半
				chromaBase := mby*8*enc.dec.Stride[i] + mbx*8
				if origin != 0 {
					chromaBase += planeOrigin(&enc.dec, i)
				}
				h264eDeblockChroma(enc.dec.Yuv[i], enc.dec.Stride[i], par, chromaBase)
			}
		}
	}
}

// dfResetPicture 重置帧级去块重放缓冲(每帧编码前调用):
// 清空逐宏块参数有效标志(VBV 透明帧无记录,不滤波)与行 QP 状态;
// dfQP 行缓冲清零对齐 C 每帧 reset 段对 deblock_filter_t 的清零。
func dfResetPicture(df *deblockFilterT, nmb int, nmbx int) {
	if cap(df.par) < nmb {
		df.par = make([]deblockParamsT, nmb)
		df.parValid = make([]bool, nmb)
	} else {
		df.par = df.par[:nmb]
		clear(df.parValid)
	}
	if len(df.dfQP) < nmbx {
		return // dfQP/mbType 由 encAllocScratch 分配,此处仅防御
	}
	clear(df.dfQP)
	clear(df.mbType)
}

// mbDeblock 旧入口(逐宏块立即滤波):已废弃,保留签名供对拍工具参考;
// 生产路径改用 dfRecordParams + deblockPicture 帧级重放。
func mbDeblock(df *deblockFilterT, mbType int, qpThis int, mbx int, mby int, mbyuv *IoYuv, intraBLFlag int) {
	var par deblockParamsT
	strength := deblockStrengthView(&par)

	dfStrength(df, mbType, mbx, strength)
	if mbx == 0 || (intraBLFlag&mbFlagSliceStartDeblock2) != 0 {
		par.strength32[0] = 0 // 帧左边界 / slice 首宏块:左边界无邻块,不滤波
	}
	if mby == 0 {
		par.strength32[4] = 0 // 帧顶或 slice 首行:上边界无可滤波邻块
	}

	qpTop := int(df.dfQP[mbx])
	qpLeft := 0
	if mbx > 0 {
		// C 为投机读 df_qp[-1];读值仅在 strength32[0]!=0(mbx>0 已保证)时使用
		qpLeft = int(df.dfQP[mbx-1])
	}
	df.dfQP[mbx] = uint8(qpThis)

	// 当前宏块起点偏移,对应 C 中已推进的 mbyuv->yuv[0] 指针
	lumaBase := mby*16*mbyuv.Stride[0] + mbx*16

	for cr := 0; ; cr++ {
		var lut *[5]uint8
		if par.strength32[0] != 0 {
			qp := (qpLeft + qpThis + 1) >> 1
			lut = &aTc0B[qp-10+deblockAlphaOfs]
			par.alpha[0] = lut[0]
			par.beta[0] = lut[4+(deblockBetaOfs-deblockAlphaOfs)*5]
			for i := 0; i < 4; i++ {
				par.tc0[i] = lut[strength[i]]
			}
		}
		if par.strength32[4] != 0 {
			qp := (qpTop + qpThis + 1) >> 1
			lut = &aTc0B[qp-10+deblockAlphaOfs]
			par.alpha[2] = lut[0]
			par.beta[2] = lut[4+(deblockBetaOfs-deblockAlphaOfs)*5]
			for i := 0; i < 4; i++ {
				par.tc0[16+i] = lut[strength[16+i]]
			}
		}

		lut = &aTc0B[qpThis-10+deblockAlphaOfs]
		par.alpha[1] = lut[0]
		par.alpha[3] = lut[0]
		par.beta[1] = lut[4+(deblockBetaOfs-deblockAlphaOfs)*5]
		par.beta[3] = lut[4+(deblockBetaOfs-deblockAlphaOfs)*5]
		for i := 4; i < 16; i++ {
			par.tc0[i] = lut[strength[i]]
			par.tc0[16+i] = lut[strength[16+i]]
		}
		if cr != 0 {
			// 色度轮:第 3 组 tc0 复制到第 2 组(C 注释:need only for OMX,
			// 色度中缝实际读取的是第 1/3 组,复制仅影响 OMX 兼容视图)
			copy(par.tc0[4:8], par.tc0[8:12])
			copy(par.tc0[20:24], par.tc0[24:28])
			for i := 2; i != 0; i-- {
				// 色度宏块 8x8:起点偏移按行宽 8 计算
				chromaBase := mby*8*mbyuv.Stride[i] + mbx*8
				h264eDeblockChroma(mbyuv.Yuv[i], mbyuv.Stride[i], &par, chromaBase)
			}
			break
		}
		h264eDeblockLuma(mbyuv.Yuv[0], mbyuv.Stride[0], &par, lumaBase)

		qpThis = int(qpy2qpc[qpThis+rcDqpChroma])
		qpLeft = int(qpy2qpc[qpLeft+rcDqpChroma])
		qpTop = int(qpy2qpc[qpTop+rcDqpChroma])
	}
}
