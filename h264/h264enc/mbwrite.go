package h264enc

import "unsafe"

// mbwrite.go CAVLC 熵编码模块:量化残差的 vlc_encode 与宏块语法元素组装 mb_write,
// 对应 minih264e.h 行 7229-7554(vlc_encode,本文件复刻其中 7324-7553 的展开分支)与
// 行 9175-9512(mb_write)。
//
// 分支选择依据:C 的 vlc_encode 在行 7335 按
// `#if H264E_ENABLE_SSE2 || (H264E_ENABLE_PLAIN_C && !H264E_ENABLE_NEON)`
// 分叉;纯标量构建(PLAIN_C=1、NEON=0)与 SSE2 构建同样命中展开分支,本包第一波
// transform.go 固定按 PLAIN_C 的 TRANSPOSE_BLOCK=1 配置翻译,其转置布局恰与展开
// 分支的显式读序配套(读序 (15,11,14,...) 即标准 zigzag 的逆序),故复刻展开分支。
//
// nz 上下文窗口约定:C 的 vlc_encode 以指针 nz_ctx 为中心访问 nz_ctx[-1]、nz_ctx[0]、
// nz_ctx[1];Go 无负索引,参数 nzCtx 改为从 C nz_ctx[-1] 起的切片,
// 即 nzCtx[0]/[1]/[2] 对应 C 的 nz_ctx[-1]/[0]/[1],调用方负责保证长度 >= 3。
//
// 移植裁剪:H264E_SVC_API 的 base_mode/enc_type 形参与 adaptive_base_mode_flag
// 分支删除(base_mode 恒 0);C 的 assert 仅调试用,不移植。

// vlcEncode 按 CAVLC 把一个 4x4 块的量化残差编码进码流,同时维护 nC 上下文
// (对应 C h264e_vlc_encode,行 7324-7553,展开扫描分支)。
// quant 为按 TRANSPOSE_BLOCK=1 转置布局存放的量化系数(仅读前 maxNumCoeff 个),
// maxNumCoeff 取 16(帧内 16x16 DC 块/4x4 AC 块)、15(I16x16 的 AC 块,跳过 DC)
// 或 4(2x2 色度直流块);nzCtx 见文件头窗口约定。
// 流程:zigzag 逆序收集非零系数(levels 存 2*coef、runs 存扫描序位置编号)→
// 识别开头至多 3 个 ±1 的 trailing ones → 查 coeff_token 表写总系数数与
// trailing ones 数 → 逐个写 level(vlcnum 自适应 + escape)→ 按 total_zeros/
// run_before 表写零游程;表值均为高 4 位 code 低 4 位长度的打包格式,值为 0
// 表示无效项(有效路径不会取到)。
func vlcEncode(bs *BitWriter, quant []int16, maxNumCoeff int, nzCtx []uint8) {
	trailingOnes := 0     // 开头的 ±1 系数个数
	trailingOnesSign := 0 // 各 trailing one 的符号位(按扫描序左移移入)
	var runs [16]uint8    // 非零系数的扫描序位置编号(1 起),压入序与 zzquant 一一对应
	nrun := 0
	var zzquant [16]int16 // levels 缓冲:从尾部向头部生长,存 2*coef

	// C 7338/7386:levels 区起点,4 系数块用缓冲尾部 4 格,其余用 16 格
	levelsStart := 16
	if maxNumCoeff == 4 {
		levelsStart = 4
	}
	levelsPos := levelsStart

	// C 7342-7384 的展开读序,即标准 zigzag 的逆序(转置布局下从扫描末尾
	// 向扫描开头收集);4 系数块为 2x2 直流的简单逆序。run 值 = scanLen-i,
	// 与 C 的立即数 16/15/.../1 一致。
	var scanArr [16]uint8
	var scan []uint8
	if maxNumCoeff == 4 {
		scanArr = [16]uint8{3, 2, 1, 0}
		scan = scanArr[:4]
	} else {
		scanArr = [16]uint8{15, 11, 14, 13, 10, 7, 3, 6, 9, 12, 8, 5, 2, 1, 4, 0}
		if maxNumCoeff == 16 {
			scan = scanArr[:16]
		} else {
			scan = scanArr[:15]
		}
	}
	for i, q := range scan {
		v := int(quant[q]) * 2 // C: v = quant[k]*2,写回时截断 int16
		if v != 0 {
			levelsPos--
			zzquant[levelsPos] = int16(v)
			runs[nrun] = uint8(len(scan) - i)
			nrun++
		}
	}
	nnz := levelsStart - levelsPos // 非零系数总数(nnz = nlevels + trailing_ones)

	// 识别扫描序开头的至多 3 个 |coef|<=1 的 trailing ones
	// (C 7404-7417;levels 值为 2*coef,±2 内即原系数 ±1)
	li := levelsStart - 1 // 当前 level 游标,与 C 的 levels 指针同义
	if nnz != 0 {
		cloop := 3
		if nnz < cloop {
			cloop = nnz
		}
		for {
			lv := int(zzquant[li])
			if uint32(lv+2) > 4 { // 无符号比较:|lv| > 2 即原系数绝对值 > 1
				break
			}
			trailingOnesSign = trailingOnesSign << 1
			if lv < 0 {
				trailingOnesSign |= 1
			}
			trailingOnes++
			li--
			cloop--
			if cloop == 0 {
				break
			}
		}
	}
	nlevels := nnz - trailingOnes

	// nC 上下文:取左/右邻居的 nnz 均值(>34 时按规范截断),并把自身写回
	// (C 7420-7427;nzCtx[1] 即 C nz_ctx[0])
	nnzContext := int(nzCtx[0]) + int(nzCtx[2])
	nzCtx[1] = uint8(nnz)
	if nnzContext <= 34 {
		nnzContext = (nnzContext + 1) >> 1
	}
	nnzContext &= 31

	// coeff_token:总系数数与 trailing ones 的联合编码
	// (C 7429-7439;off==230 的 nC>=12 档表值本身就是 6 位码,不拆包)
	off := int(coeffToken[nnzContext])
	n := 6
	val := int(coeffToken[off+trailingOnes+4*nlevels])
	if off != 230 {
		n = int(val&15) + 1
		val >>= 4
	}
	bs.PutBits(n, uint32(val))

	if nnz != 0 {
		if trailingOnes != 0 {
			bs.PutBits(trailingOnes, uint32(trailingOnesSign))
		}
		if nlevels != 0 {
			// 首个非 trailing-one level:sym 为 H.264 的 level_code 映射
			// (lv-2 后负值按 -3-lv 对称折叠);|coef|>=4 时换用 vlcnum=2 的表
			vlcnum := 1
			sym := int(zzquant[li]) - 2
			li--
			if sym < 0 {
				sym = -3 - sym
			}
			if sym >= 6 {
				vlcnum++
			}
			firstDone := false
			if trailingOnes < 3 {
				// 首 level 前存在未满 3 个 trailing ones 时按规范减 2;
				// nC>10 的高码率上下文直接走 k=1 的 Exp-Golomb 形式
				sym -= 2
				if nnz > 10 {
					symLen := 1
					prefixLen := sym >> 1
					if prefixLen >= 15 { // 超出前缀能力转 escape:suffix 12 位
						prefixLen = 15
						symLen = 12
					}
					sym -= prefixLen << 1
					sym |= 1 << uint(symLen)
					symLen += prefixLen + 1
					bs.PutBits(symLen, uint32(sym))
					firstDone = true
				}
			}
			if !firstDone {
				var prefixLen, symLen int
				switch {
				case sym < 14:
					// 一元前缀:sym 个 0 + 终止 1,无 suffix
					prefixLen, symLen, sym = sym, 0, 0
				case sym < 30:
					// 14 位前缀 + 4 位 suffix
					prefixLen, symLen = 14, 4
					sym -= 14
				default:
					// escape:vlcnum 重置后按 15 位前缀 + 12 位 suffix。
					// C 的 escape 标签位于"prefix_len>=3 且 vlcnum<6 则 vlcnum++"行
					// 之前,escape 是首个 level 各分支中唯一经过该行的路径
					//(prefix_len=15≥3),escape 后 vlcnum 须递增到 2;漏掉会使后续
					// level 查错码表,位流从此漂移(ffmpeg 侧表现为 out of range
					// intra chroma pred mode 等读偏错误)。
					vlcnum = 1
					prefixLen, symLen = 15, 12
					sym -= 15 << 1
					vlcnum++
				}
				sym |= 1 << uint(symLen)
				symLen += prefixLen + 1
				bs.PutBits(symLen, uint32(sym))
			}
			// 后续 level:按当前 vlcnum 表的 Exp-Golomb(k = vlcnum)编码,
			// 前缀 >= 3 时 vlcnum 逐级自适应至 6(C 7491-7512)
			for {
				nlevels--
				if nlevels == 0 {
					break
				}
				sym = int(zzquant[li]) - 2
				li--
				if sym < 0 {
					sym = -3 - sym
				}
				symLen := vlcnum
				prefixLen := sym >> uint(vlcnum)
				if prefixLen >= 15 { // escape:15 位前缀 + 12 位 suffix,vlcnum 不变
					prefixLen = 15
					symLen = 12
				}
				sym -= prefixLen << uint(vlcnum)
				if prefixLen >= 3 && vlcnum < 6 {
					vlcnum++
				}
				sym |= 1 << uint(symLen)
				symLen += prefixLen + 1
				bs.PutBits(symLen, uint32(sym))
			}
		}

		// total_zeros / run_before:仅当块尾(扫描序末尾)存在零系数
		// (C 7515-7550)。C 侧 run 指针先消费 runs[0] 再写哨兵 run[nnz-1],
		// 实际落在 runs[nnz];Go 无指针语义,直接写 runs[nnz],使游程读取
		// 在真实 run 消费完后自然终结;zeros_left 维护剩余零数,首元素查
		// total_zeros 表,之后切换 run_before 表。
		if nnz < maxNumCoeff {
			vlc := totalZeros[:]
			if maxNumCoeff == 4 {
				vlc = totalZerosCr2x2[:]
			}
			runIdx := 1 // 已消费 runs[0]
			runPrev := int(runs[0])
			nzeros := runPrev - nnz
			zerosLeft := 2*nzeros - 1
			ctx := nnz - 1
			runs[nnz] = uint8(maxNumCoeff) // 哨兵(C 的 run[nnz-1],run 已前移一位)
			for {
				// 双层查表:vlc[ctx] 为子表偏移,nzeros 为表内索引。
				// 合法残差序列下索引有界(total_zeros ≤149,run_before ≤55);
				// 与 C 参考存在残差差异的异常输入可能越界(C 为 UB 读),
				// 此处夹取到表尾保证输出仍为可解码码流
				idx := int(vlc[ctx]) + nzeros
				if idx >= len(vlc) {
					idx = len(vlc) - 1
				}
				val := int(vlc[idx])
				n := val & 15
				val >>= 4
				bs.PutBits(n, uint32(val))

				zerosLeft -= nzeros
				if zerosLeft < 0 {
					break
				}
				t := int(runs[runIdx])
				runIdx++
				nzeros = runPrev - t - 1
				if nzeros < 0 {
					break
				}
				runPrev = t
				vlc = runBefore[:]
				ctx = zerosLeft
				if ctx > 14 {
					ctx = 14 // C 的 assert(zeros_left < 14) 语义,防御异常序列
				}
			}
		}
	}
}

// mbWrite 把当前宏块的语法元素(预测信息/CBP/delta_qp/残差)写入码流,并完成
// 变换量化与重建(对应 C mb_write,行 9175-9512)。
// C 形参 enc_type/base_mode 仅服务 SVC 分支,裁剪后省略(base_mode 恒 0,
// mb_type_svc 即 enc->mb.type)。C 的 goto l_skip 回跳以循环重入表达:
// 全零且 MV 等于 skip 预测的帧间宏块回滚为 skip 后重新走 skip 分支。
// skipRefOff 非负时表示跳过块使用参考帧整像素亮度，否则使用暂存预测。
// chromaRef 非负时表示已直接验证的整色度像素参考，其余情况使用暂存预测。
func mbWrite(enc *encoderT, skipRefOff int, chromaRef [2]int) {
	scr := &enc.scratch
	bs := enc.nal.Bits()
	// SVC 裁剪:C 的 mb_type_svc = base_mode ? -2 : enc->mb.type,base_mode 恒 0
	mbTypeSvc := enc.mb.typ
	intra16x16Flag := 0 // 1 = Intra16x16(mb_type >= 6)
	if mbTypeSvc >= 6 {
		intra16x16Flag = 1
	}

	var nz [9]uint8                  // CAVLC nC 上下文环:[0..3] 左邻,[4] 当前,[5..8] 上邻
	nnzTop := enc.nnz[8+enc.mb.x*8:] // 上邻行 nnz,每宏块 8 字节(4Y+2U+2V)
	nnzLeft := enc.nnz[0:]           // 左邻列 nnz,布局同上

	if enc.mb.typ != 5 { // 非 Intra4x4:本宏块不再参考旧 4x4 帧内模式
		enc.i4x4mode[0] = 0x02020202
		enc.i4x4mode[enc.mb.x+1] = 0x02020202
	}

	// 去块滤波非零标志:历史低位移出,叠加上行保存的本列标志
	enc.df.nzflag = (enc.df.nzflag>>4)&0x84210 | uint32(enc.df.dfNzflag[enc.mb.x])
	for i := 0; i < 4; i++ { // 取走左/上 Y 邻居的 nC；CABAC 自行管理光栅 nnz，不清空邻接数组
		nz[5+i] = nnzTop[i]
		nz[3-i] = nnzLeft[i]
		if !enc.param.CABAC {
			nnzTop[i] = 0
			nnzLeft[i] = 0
		}
	}

	// CABAC 在每个非首宏块前编码 end_of_slice_flag=0；首宏块由 Flush 写结束 flag=1。
	if enc.param.CABAC && enc.mb.num > enc.slice.startMbNum {
		enc.cabac.Terminal()
	}

	// C 9200 的 l_skip 循环:skip 分支 break 离开,回滚时 continue 重入
	for {
		if enc.mb.typ == -1 {
			// skip 宏块:CAVLC 累积游程，CABAC 立即写 skip_flag。
			// C 9204 的 assert(slice.type != I) 不移植
			if enc.param.CABAC {
				cabacWriteSkip(enc)
			} else {
				enc.mb.skipRun++
			}

			// skip 无残差：CABAC 保留邻接数组，因此显式清零 Y/U/V nnz。
			if enc.param.CABAC {
				for i := 0; i < 8; i++ {
					nnzTop[i] = 0
					nnzLeft[i] = 0
				}
			} else {
				for i := 4; i < 8; i++ {
					nnzTop[i] = 0
					nnzLeft[i] = 0
				}
			}
			// skip 的实际 MV 即预测值,仍需写入预测上下文与去块滤波矩阵
			meMvMedianpredictorPut(enc, 0, 0, 4, 4, enc.mb.mv[0])
			meMvDfmatrixPut(enc.df.dfMv[:], 0, 0, 4, 4, enc.mb.mv[0])

			// 用重建像素更新参考图(P16x16 预测器即重建结果)
			if skipRefOff >= 0 {
				copy16x16(decMb(enc, 0), enc.dec.Stride[0], enc.ref.Yuv[0][skipRefOff:], enc.ref.Stride[0])
			} else {
				copy16x16(decMb(enc, 0), enc.dec.Stride[0], enc.pbest, 16)
			}
			if chromaRef[0] >= 0 {
				for uv := 1; uv <= 2; uv++ {
					copy8x8S(decMb(enc, uv), enc.dec.Stride[uv], enc.ref.Yuv[uv][chromaRef[uv-1]:], enc.ref.Stride[uv])
				}
			} else {
				copy8x8(decMb(enc, 1), enc.dec.Stride[1], enc.ptest)
				copy8x8(decMb(enc, 2), enc.dec.Stride[2], enc.ptest[8:])
			}
			break
		}

		var lumaMask int32
		// ---- 非 skip:亮度变换量化(Intra4x4 已在模式决策阶段完成) ----
		if enc.mb.typ != 5 {
			mode := qdqModeInter
			dc := []int16(nil)
			if intra16x16Flag != 0 {
				mode = qdqModeIntra16
				dc = scr.dcy[:]
			}
			nzMask := transform_sub_quant_dequant(enc.scratch.mbPixInp[:], enc.pbest, 16, mode,
				scr.qy[:], dc, enc.rc.qdat[0][:])
			scr.nzMask = uint16(nzMask)
			if intra16x16Flag != 0 {
				// I16x16 的块 DC 已抽出交 Hadamard 域处理,残差块视为全非零参与 CBP
				quant_luma_dc(scr.qy[:], scr.dcy[:], scr.quantDc[:], enc.rc.qdat[0][:])
				nzMask = 0xFFFF
			}
			lumaMask = int32(uint32(nzMask) << 16)
		}

		// 亮度 CBP:按 8x8 组(位段 0x0033/0x00CC/0x3300/0xCC00)归并非零标志
		cbpl := 0
		if scr.nzMask&0xCC00 != 0 {
			cbpl |= 1
		}
		if scr.nzMask&0x3300 != 0 {
			cbpl |= 2
		}
		if scr.nzMask&0x00CC != 0 {
			cbpl |= 4
		}
		if scr.nzMask&0x0033 != 0 {
			cbpl |= 8
		}

		// 色度变换量化与 CBP(U、V 各一轮)
		cbpc := 0
		for uv := 1; uv < 3; uv++ {
			pred := enc.ptest[(uv-1)*8:]
			pixMbUv := mbInputChroma(enc, uv)
			inpStride := enc.inp.Stride[uv]
			var pquv []quantT
			var dcUv []int16
			var quantDcUv []int16
			if uv == 1 {
				pquv = scr.qu[:]
				dcUv = scr.dcu[:]
				quantDcUv = scr.quantDcU[:]
			} else {
				pquv = scr.qv[:]
				dcUv = scr.dcv[:]
				quantDcUv = scr.quantDcV[:]
			}

			if enc.frame.croppingFlag != 0 && ((enc.mb.x+1)*16 > enc.param.Width || (enc.mb.y+1)*16 > enc.param.Height) {
				// 宏块越出帧界:仅拷贝有效的色度区域并向右/下扩展补齐
				pixCopyCroppedMb(enc.scratch.mbPixInp[:], 8, pixMbUv, enc.inp.Stride[uv],
					min(8, enc.param.Width/2-enc.mb.x*8),
					min(8, enc.param.Height/2-enc.mb.y*8))
				pixMbUv = enc.scratch.mbPixInp[:]
				inpStride = 8
			}

			nzMask := transform_sub_quant_dequant(pixMbUv, pred, inpStride, qdqModeChroma,
				pquv, dcUv, enc.rc.qdat[1][:])
			if nzMask != 0 {
				cbpc = 2
			}
			dcFlag := quant_chroma_dc(pquv, dcUv, quantDcUv, enc.rc.qdat[1][:])
			cbpc |= dcFlag

			if dcFlag|nzMask == 0 {
				copy8x8(decMb(enc, uv), enc.dec.Stride[uv], pred)
			} else {
				if dcFlag != 0 {
					// 直流非零的块保留 DC 参与 DC 方向的逆变换,其余系数清零;
					// 全直流重建时 4 块都视为非零
					for i := 0; i < 4; i++ {
						if nzMask&(8>>uint(i)) == 0 {
							for k := 1; k < 16; k++ {
								pquv[i].dq[k] = 0
							}
						}
					}
					nzMask = 15
				}
				transform_add(decMb(enc, uv), enc.dec.Stride[uv], pred, pquv, 2,
					int32(uint32(nzMask)<<28))
			}
		}
		cbpc = min(cbpc, 2)

		// 回滚为 skip:帧间预测量化后全零且 MV 等于 skip 预测
		// (C 9291:!(type|cbpl|cbpc) 仅在 type==0 且 cbp 全零时成立)
		if enc.mb.typ == 0 && cbpl == 0 && cbpc == 0 && mvEqual(enc.mb.mv[0], enc.mb.mvSkipPred) {
			enc.mb.typ = -1
			continue
		}

		// skip 回滚会用预测块覆盖亮度，延后重建可避免对同一宏块重复写入。
		if enc.mb.typ != 5 {
			transform_add(decMb(enc, 0), enc.dec.Stride[0], enc.pbest, scr.qy[:], 4, lumaMask)
		}

		if enc.param.CABAC {
			if intra16x16Flag != 0 && cbpl != 0 {
				cbpl = 15
			}
			mbWriteCABAC(enc, cbpl, cbpc, intra16x16Flag, mbTypeSvc, nnzTop, nnzLeft)
			break
		}

		// ---- 语法元素写出(C 9298-9487) ----
		mbType := enc.mb.typ
		if mbTypeSvc >= 6 { // Intra16x16:mb_type 附带预测模式与色度 CBP
			if cbpl != 0 {
				cbpl = 15
			}
			mbType += enc.mb.i16.predModeLuma + cbpc*4
			if cbpl != 0 {
				mbType += 12
			}
		}
		if mbType >= 5 && enc.slice.typ == sliceTypeI { // I slice 内部编号减去 P 偏移
			mbType -= 5
		}

		if enc.slice.typ != sliceTypeI { // flush 之前累积的 skip 游程
			bs.PutGolomb(uint32(enc.mb.skipRun))
			enc.mb.skipRun = 0
		}

		// SVC 裁剪:C 9319-9322 的 adaptive_base_mode_flag 分支删除
		bs.PutGolomb(uint32(mbType))

		if enc.mb.typ == 3 { // P8x8:每个 8x8 子块写子块类型(0 = 8x8)
			for i := 0; i < 4; i++ {
				bs.PutGolomb(0)
			}
		}

		if enc.mb.typ >= 5 { // 帧内
			if enc.mb.typ == 5 { // Intra4x4:16 个块按解码扫描序写预测模式
				for i := 0; i < 16; i++ {
					m := int(enc.mb.i4x4Mode[decodeBlockScan[i]])
					nbits := 4
					if m < 0 { // -1 表示沿用上方块模式,只写 1 位 1
						m, nbits = 1, 1
					}
					bs.PutBits(nbits, uint32(m))
				}
			}
			// 色度预测模式:0/2(DC/平面)与 1/3(水平/垂直)两两互换
			predModeChroma := enc.mb.i16.predModeLuma
			if predModeChroma&1 == 0 {
				predModeChroma ^= 2
			}
			bs.PutGolomb(uint32(predModeChroma))
			// 帧内宏块无 MV,预测上下文全部置 MV_NA
			meMvMedianpredictorPut(enc, 0, 0, 4, 4, mvNA())
		} else { // 帧间:按划分逐块写 MVD 并更新预测上下文
			x, y := 0, 0
			dx, dy := 4, 4
			if enc.mb.typ&2 != 0 {
				dx = 2
			}
			if enc.mb.typ&1 != 0 {
				dy = 2
			}
			for part := 0; ; part++ {
				bs.PutSGolomb(int32(enc.mb.mvd[part].X))
				bs.PutSGolomb(int32(enc.mb.mvd[part].Y))
				meMvMedianpredictorPut(enc, x, y, dx, dy, enc.mb.mv[part])
				meMvDfmatrixPut(enc.df.dfMv[:], x, y, dx, dy, enc.mb.mv[part])
				x = (x + dx) & 3
				if x == 0 {
					y = (y + dy) & 3
					if y == 0 {
						break
					}
				}
			}
		}

		cbp := cbpl + (cbpc << 4)
		if mbTypeSvc < 6 { // CBP 映射表(H.264 9.1.2);Intra16x16 不写 CBP
			// C 以布尔做下标:帧间(typ<5)取表 1,I4x4(typ==5)取表 0
			idx := 0
			if mbTypeSvc < 5 {
				idx = 1
			}
			bs.PutGolomb(uint32(cbp2code[idx][cbp]))
		}

		if cbp != 0 || mbTypeSvc >= 6 { // 存在残差或 I16x16 时写 delta_qp
			bs.PutSGolomb(int32(enc.rc.qp - enc.rc.prevQP))
			enc.rc.prevQP = enc.rc.qp
		}

		// ---- 残差 CAVLC ----
		// 1. 亮度直流(仅 Intra16x16):nC 上下文取 nz[3]/nz[5](窗口自 nz[3] 起)
		if intra16x16Flag != 0 {
			vlcEncode(bs, scr.quantDc[:], 16, nz[3:])
		}

		// 2. 亮度残差(CBP 非零):按解码扫描序遍历 4x4 块,只在所属 8x8 组
		//    的 CBP 位有效时编码;未编码块的 nC 记 0 供邻居参考
		if cbpl != 0 {
			for i := 0; i < 16; i++ {
				j := int(decodeBlockScan[i])
				if cbp&(1<<uint(i>>2)) != 0 {
					nzOff := 4 + (j & 3) - (j >> 2) // 该块在 nz 环中的下标
					vlcEncode(bs, scr.qy[j].qv[:], 16-intra16x16Flag, nz[nzOff-1:])
					if nz[nzOff] != 0 {
						enc.df.nzflag |= 1 << uint(5+(j&3)+5*(j>>2))
					}
				} else {
					nz[4+(j&3)-(j>>2)] = 0
				}
			}
			for i := 0; i < 4; i++ { // 回写下一宏块要用的左/上 Y 邻居 nC
				nnzTop[i] = nz[1+i]
				nnzLeft[i] = nz[7-i]
			}
		}

		// 3. 色度
		if cbpc != 0 {
			var nzcdc [3]uint8
			nzcdc[0] = 17 // 哑邻居:色度直流的 nC 固定取 17
			nzcdc[2] = 17
			// 3.1 色度直流(U、V 各一个 2x2 块)
			for uv := 1; uv < 3; uv++ {
				qdc := scr.quantDcU[:]
				if uv == 2 {
					qdc = scr.quantDcV[:]
				}
				vlcEncode(bs, qdc, 4, nzcdc[0:3])
			}

			// 3.2 色度残差(cbpc == 2 才有 AC)
			if cbpc > 1 {
				for uv := 1; uv < 3; uv++ {
					var nzc [5]uint8 // [0..1] 左邻、[2] 当前、[3..4] 上邻
					nnzOff := 4      // U 区在 8 字节邻居布局中的偏移,V 区为 6
					if uv == 2 {
						nnzOff = 6
					}
					var pquv []quantT
					if uv == 1 {
						pquv = scr.qu[:]
					} else {
						pquv = scr.qv[:]
					}
					for i := 0; i < 2; i++ {
						nzc[3+i] = nnzTop[nnzOff+i]
						nzc[1-i] = nnzLeft[nnzOff+i]
					}
					for i := 0; i < 4; i++ {
						k := 2 + (i & 1) - (i >> 1) // 各块的 nC 窗口中心(2x2 块序依赖)
						vlcEncode(bs, pquv[i].qv[:], 15, nzc[k-1:])
					}
					for i := 0; i < 2; i++ { // 回写左/上邻居 nC
						nnzTop[nnzOff+i] = nzc[1+i]
						nnzLeft[nnzOff+i] = nzc[3-i]
					}
				}
			}
		}
		if cbpc != 2 { // 无色度 AC 时清零色度邻居 nC
			for i := 4; i < 8; i++ {
				nnzTop[i] = 0
				nnzLeft[i] = 0
			}
		}
		break
	}

	x16 := uintptr(enc.mb.x) * 16
	x8 := uintptr(enc.mb.x) * 8
	stride0 := uintptr(enc.dec.Stride[0])
	strideU := uintptr(enc.dec.Stride[1])
	strideV := uintptr(enc.dec.Stride[2])
	// 平面内偏移 = 行偏移 + 宏块列偏移(decBand 行号局部化)
	offY := uintptr(enc.mb.y)*16*stride0 + x16
	offU := uintptr(enc.mb.y)*8*strideU + x8
	offV := uintptr(enc.mb.y)*8*strideV + x8
	if enc.slice.decBand {
		loc := uintptr(enc.slice.startRow)
		offY -= loc * 16 * stride0
		offU -= loc * 8 * strideU
		offV -= loc * 8 * strideV
	}
	if !enc.slice.decBand && enc.param.ConstInputFlag != 0 {
		offY += (stride0 + 1) * 16
		offU += (strideU + 1) * 8
		offV += (strideV + 1) * 8
	}
	// 最远访问点显式边界检查:短平面输入保持原逐字节读写的越界 panic 语义,
	// 其后的行列拷贝经 SliceData 指针访问不再逐字节检查；合法输入不触碰
	// 右下像素，避免每宏块带入一次无关缓存行加载。
	if endY := offY + 15*stride0 + 15; endY >= uintptr(len(enc.dec.Yuv[0])) {
		_ = enc.dec.Yuv[0][endY]
	}
	if endU := offU + 7*strideU + 7; endU >= uintptr(len(enc.dec.Yuv[1])) {
		_ = enc.dec.Yuv[1][endU]
	}
	if endV := offV + 7*strideV + 7; endV >= uintptr(len(enc.dec.Yuv[2])) {
		_ = enc.dec.Yuv[2][endV]
	}
	srcY := unsafe.Pointer(unsafe.SliceData(enc.dec.Yuv[0]))
	srcU := unsafe.Pointer(unsafe.SliceData(enc.dec.Yuv[1]))
	srcV := unsafe.Pointer(unsafe.SliceData(enc.dec.Yuv[2]))
	topCol := uintptr(enc.mb.x) * 32
	dst := unsafe.Pointer(unsafe.SliceData(enc.topLine))
	// 右下角缓存:与原实现一致,取"本列顶行缓存的行尾像素"(写顶行前的旧值,
	// 即上一帧同一宏块列留下的像素),不是当前宏块底行行尾
	*(*uint8)(unsafe.Add(dst, 32)) = *(*uint8)(unsafe.Add(dst, 48+topCol+15))
	*(*uint8)(unsafe.Add(dst, 33)) = *(*uint8)(unsafe.Add(dst, 48+topCol+16+7))
	*(*uint8)(unsafe.Add(dst, 34)) = *(*uint8)(unsafe.Add(dst, 48+topCol+24+7))
	// 顶行段是连续字节，直接整段拷贝；左列段按行跨 stride 取单字节后
	// 合并为机器字写回，避免逐字节循环的写放大开销。
	colY := unsafe.Add(srcY, offY+15)
	// 展开 16 行左列取字节，避免循环依赖链并让独立加载并行发出。
	leftY0 := uint64(*(*uint8)(colY)) |
		uint64(*(*uint8)(unsafe.Add(colY, stride0)))<<8 |
		uint64(*(*uint8)(unsafe.Add(colY, 2*stride0)))<<16 |
		uint64(*(*uint8)(unsafe.Add(colY, 3*stride0)))<<24 |
		uint64(*(*uint8)(unsafe.Add(colY, 4*stride0)))<<32 |
		uint64(*(*uint8)(unsafe.Add(colY, 5*stride0)))<<40 |
		uint64(*(*uint8)(unsafe.Add(colY, 6*stride0)))<<48 |
		uint64(*(*uint8)(unsafe.Add(colY, 7*stride0)))<<56
	leftY1 := uint64(*(*uint8)(unsafe.Add(colY, 8*stride0))) |
		uint64(*(*uint8)(unsafe.Add(colY, 9*stride0)))<<8 |
		uint64(*(*uint8)(unsafe.Add(colY, 10*stride0)))<<16 |
		uint64(*(*uint8)(unsafe.Add(colY, 11*stride0)))<<24 |
		uint64(*(*uint8)(unsafe.Add(colY, 12*stride0)))<<32 |
		uint64(*(*uint8)(unsafe.Add(colY, 13*stride0)))<<40 |
		uint64(*(*uint8)(unsafe.Add(colY, 14*stride0)))<<48 |
		uint64(*(*uint8)(unsafe.Add(colY, 15*stride0)))<<56
	*(*uint64)(dst) = leftY0
	*(*uint64)(unsafe.Add(dst, 8)) = leftY1
	topY := unsafe.Add(srcY, offY+15*stride0)
	topDst := unsafe.Add(dst, 48+topCol)
	*(*uint64)(topDst) = *(*uint64)(topY)
	*(*uint64)(unsafe.Add(topDst, 8)) = *(*uint64)(unsafe.Add(topY, 8))
	// 色度 U/V:左邻段偏移 16(U)/24(V),顶行段偏移 64(U)/72(V)。
	// 顶行各 8 字节连续；左列 8 行合并为一个机器字写回。
	colU := unsafe.Add(srcU, offU+7)
	colV := unsafe.Add(srcV, offV+7)
	leftU := uint64(*(*uint8)(colU)) |
		uint64(*(*uint8)(unsafe.Add(colU, strideU)))<<8 |
		uint64(*(*uint8)(unsafe.Add(colU, 2*strideU)))<<16 |
		uint64(*(*uint8)(unsafe.Add(colU, 3*strideU)))<<24 |
		uint64(*(*uint8)(unsafe.Add(colU, 4*strideU)))<<32 |
		uint64(*(*uint8)(unsafe.Add(colU, 5*strideU)))<<40 |
		uint64(*(*uint8)(unsafe.Add(colU, 6*strideU)))<<48 |
		uint64(*(*uint8)(unsafe.Add(colU, 7*strideU)))<<56
	leftV := uint64(*(*uint8)(colV)) |
		uint64(*(*uint8)(unsafe.Add(colV, strideV)))<<8 |
		uint64(*(*uint8)(unsafe.Add(colV, 2*strideV)))<<16 |
		uint64(*(*uint8)(unsafe.Add(colV, 3*strideV)))<<24 |
		uint64(*(*uint8)(unsafe.Add(colV, 4*strideV)))<<32 |
		uint64(*(*uint8)(unsafe.Add(colV, 5*strideV)))<<40 |
		uint64(*(*uint8)(unsafe.Add(colV, 6*strideV)))<<48 |
		uint64(*(*uint8)(unsafe.Add(colV, 7*strideV)))<<56
	*(*uint64)(unsafe.Add(dst, 16)) = leftU
	*(*uint64)(unsafe.Add(dst, 24)) = leftV
	*(*uint64)(unsafe.Add(dst, 48+topCol+16)) = *(*uint64)(unsafe.Add(srcU, offU+7*strideU))
	*(*uint64)(unsafe.Add(dst, 48+topCol+24)) = *(*uint64)(unsafe.Add(srcV, offV+7*strideV))
}
