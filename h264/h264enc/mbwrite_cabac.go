package h264enc

// mbwrite_cabac.go 接入 H.264 Main profile 的 CABAC 宏块语法与残差编码。
// 文件复用 mbWrite 已完成的变换量化、重建和邻块缓存，只替换熵编码写出部分。
// 首期使用固定邻接上下文压缩实现范围，残差 significant/last/level 上下文按标准编码。

import "unsafe"

// cabacMBState 保存 CABAC 模式决策所需的左邻/上邻宏块语法状态。
type cabacMBState struct {
	valid      bool      // 是否与当前 slice 相邻
	skip       bool      // 是否为 skip 宏块
	typ        int       // 宏块类型
	cbp        int       // coded_block_pattern
	chromaPred int       // 色度帧内预测模式
	dcLuma     bool      // I16x16 亮度直流是否存在残差
	dcChromaU  bool      // U 色度直流是否存在残差
	dcChromaV  bool      // V 色度直流是否存在残差
	mvd        [16]Point // 展开到 4x4 块的运动向量差
}

// cabacInitSlice 在 slice 头后写入对齐位并初始化当前 slice 的 CABAC 上下文。
func cabacInitSlice(enc *encoderT) {
	w := enc.nal.Bits()
	if pad := (-w.PosBits()) & 7; pad != 0 {
		w.PutBits(pad, (1<<uint(pad))-1)
	}
	if enc.cabacScratch == nil {
		enc.cabacScratch = &cabacEncoder{}
	}
	cb := enc.cabacScratch
	cb.Init(w.Bytes(), enc.slice.typ == sliceTypeI, enc.rc.qp)
	enc.cabac = cb
	enc.cabacLeftValid = false
	enc.cabacPrevDQP = false
	enc.cabacPrevType = 0
	enc.cabacPrevCBP = 0
	for i := range enc.cabacTop {
		enc.cabacTop[i] = cabacMBState{}
	}
	w.Reset()
}

// cabacEndSlice 排出 CABAC 终止位并追加到当前 NAL，不再补写 CAVLC 的 rbsp_stop_one_bit。
func cabacEndSlice(enc *encoderT) {
	if enc.cabac == nil {
		enc.nal.End()
		return
	}
	enc.nal.AppendRBSP(enc.cabac.Flush(enc.frame.num))
	enc.cabac = nil
}

// cabacSkipContext 计算 P slice skip_flag 的左/上邻上下文。
func cabacSkipContext(enc *encoderT) int {
	ctx := 11
	if enc.cabacLeftValid && !enc.cabacLeft.skip {
		ctx++
	}
	if enc.mb.y > enc.slice.startRow && enc.cabacTop[enc.mb.x].valid && !enc.cabacTop[enc.mb.x].skip {
		ctx++
	}
	return ctx
}

// cabacWriteSkip 立即写出 P slice 的 skip_flag；CABAC 不使用 skip_run 游程。
func cabacWriteSkip(enc *encoderT) {
	if enc.cabac == nil {
		return
	}
	enc.cabac.Decision(cabacSkipContext(enc), true)
	cabacStoreMB(enc, cabacMBState{valid: true, skip: true, typ: -1})
}

// cabacIntraPred 写出一个 Intra 4x4 预测模式。
func cabacIntraPred(cb *cabacEncoder, pred, mode int) {
	if pred == mode {
		cb.Decision(68, true)
		return
	}
	cb.Decision(68, false)
	if mode > pred {
		mode--
	}
	cb.Decision(69, mode&1 != 0)
	cb.Decision(69, mode&2 != 0)
	cb.Decision(69, mode&4 != 0)
}

// cabacIntraHeader 写出 I slice 或 P slice 内 Intra 宏块的 mb_type 前缀。
func cabacIntraHeader(enc *encoderT, cbpl, cbpc, predMode int, inP bool) {
	cb := enc.cabac
	ctx0, ctx1, ctx2, ctx3, ctx4, ctx5 := 3, 6, 7, 8, 9, 10
	if !inP {
		if enc.cabacLeftValid && enc.cabacLeft.typ != 5 {
			ctx0++
		}
		if enc.mb.y > enc.slice.startRow && enc.cabacTop[enc.mb.x].valid && enc.cabacTop[enc.mb.x].typ != 5 {
			ctx0++
		}
	}
	if inP {
		cb.DecisionNoUpdate(14, true)
		ctx0, ctx1, ctx2, ctx3, ctx4, ctx5 = 17, 18, 19, 19, 20, 20
	}
	if enc.mb.typ == 5 {
		cb.DecisionNoUpdate(ctx0, false)
		return
	}
	cb.DecisionNoUpdate(ctx0, true)
	cb.Terminal()
	cb.DecisionNoUpdate(ctx1, cbpl != 0)
	if cbpc == 0 {
		cb.DecisionNoUpdate(ctx2, false)
	} else {
		cb.Decision(ctx2, true)
		cb.DecisionNoUpdate(ctx3, cbpc > 1)
	}
	cb.Decision(ctx4, predMode>>1 != 0)
	cb.DecisionNoUpdate(ctx5, predMode&1 != 0)
}

// cabacMVDX 写出 MVD 的一个分量，base 为 40（水平）或 47（垂直）。
func cabacMVDX(cb *cabacEncoder, value int16, base, ctx int) {
	if value == 0 {
		cb.Decision(base+ctx, false)
		return
	}
	cb.Decision(base+ctx, true)
	cabacMVDMagnitude(cb, base, absInt(int(value)))
	cb.Bypass(value < 0)
}

// cabacMVDContext 按当前块左上邻的 MVD 绝对值之和计算水平/垂直上下文增量。
func cabacMVDContext(enc *encoderT, current [16]Point, x, y int) (int, int) {
	sumX, sumY := 0, 0
	if x > 0 {
		v := current[y*4+x-1]
		sumX += absInt(int(v.X))
		sumY += absInt(int(v.Y))
	} else if enc.cabacLeftValid {
		v := enc.cabacLeft.mvd[y*4+3]
		sumX += absInt(int(v.X))
		sumY += absInt(int(v.Y))
	}
	if y > 0 {
		v := current[(y-1)*4+x]
		sumX += absInt(int(v.X))
		sumY += absInt(int(v.Y))
	} else if enc.mb.y > enc.slice.startRow && enc.cabacTop[enc.mb.x].valid {
		v := enc.cabacTop[enc.mb.x].mvd[12+x]
		sumX += absInt(int(v.X))
		sumY += absInt(int(v.Y))
	}
	return boolInt(sumX > 2) + boolInt(sumX > 32), boolInt(sumY > 2) + boolInt(sumY > 32)
}

// cabacMVDMagnitude 写出 MVD 绝对值的条件上下文部分，符号由调用方以 bypass 写出。
func cabacMVDMagnitude(cb *cabacEncoder, base, value int) {
	ctxes := [8]int{3, 4, 5, 6, 6, 6, 6, 6}
	if value < 9 {
		for i := 1; i < value; i++ {
			cb.Decision(base+ctxes[i-1], true)
		}
		cb.Decision(base+ctxes[value-1], false)
		return
	}
	for i := 1; i < 9; i++ {
		cb.Decision(base+ctxes[i-1], true)
	}
	cb.UEBypass(3, value-9)
}

// cabacCBP 写出非 Intra16x16 宏块的亮度与色度 coded_block_pattern。
func cabacCBP(enc *encoderT, cbpl, cbpc int) {
	cb := enc.cabac
	cbpL, cbpT := -1, -1
	if enc.cabacLeftValid {
		cbpL = enc.cabacLeft.cbp
	}
	if enc.mb.y > enc.slice.startRow && enc.cabacTop[enc.mb.x].valid {
		cbpT = enc.cabacTop[enc.mb.x].cbp
	}
	cb.Decision(76-((cbpL>>1)&1)-((cbpT>>1)&2), cbpl&1 != 0)
	cb.Decision(76-(cbpl&1)-((cbpT>>2)&2), cbpl&2 != 0)
	cb.Decision(76-((cbpL>>3)&1)-((cbpl<<1)&2), cbpl&4 != 0)
	cb.DecisionNoUpdate(76-((cbpl>>2)&1)-(cbpl&2), cbpl&8 != 0)

	ctx := 0
	cbpA, cbpB := cbpL&0x30, cbpT&0x30
	if cbpA != 0 && cbpL != -1 {
		ctx++
	}
	if cbpB != 0 && cbpT != -1 {
		ctx += 2
	}
	cb.DecisionNoUpdate(77+ctx, cbpc != 0)
	if cbpc != 0 {
		ctx = 4
		if cbpA == 0x20 {
			ctx++
		}
		if cbpB == 0x20 {
			ctx += 2
		}
		cb.DecisionNoUpdate(77+ctx, cbpc > 1)
	}
}

// cabacQPDelta 写出宏块级 QP 差；固定 QP 路径只写一个终止 0。
func cabacQPDelta(enc *encoderT) {
	cb := enc.cabac
	delta := enc.rc.qp - enc.rc.prevQP
	ctx := 0
	if enc.cabacPrevDQP && (enc.cabacPrevType >= 6 || enc.cabacPrevCBP&0x3f != 0) {
		ctx = 1
	}
	if delta == 0 {
		cb.DecisionNoUpdate(60+ctx, false)
		enc.cabacPrevDQP = false
		return
	}
	value := absInt(delta)
	for i := 0; i < value; i++ {
		cb.Decision(60+ctx, true)
		ctx = 2 + (ctx >> 1)
	}
	cb.DecisionNoUpdate(60+ctx, false)
	enc.cabacPrevDQP = true
	enc.rc.prevQP = enc.rc.qp
}

// mbWriteCABAC 写出当前非 skip 宏块的 CABAC 语法、残差和邻接上下文。
func mbWriteCABAC(enc *encoderT, cbpl, cbpc, intra16x16Flag, mbTypeSvc int, nnzTop, nnzLeft []uint8) {
	cb := enc.cabac
	scr := &enc.scratch
	if enc.slice.typ != sliceTypeI {
		cb.Decision(cabacSkipContext(enc), false)
	}

	if enc.slice.typ == sliceTypeI || enc.mb.typ >= 5 {
		cabacIntraHeader(enc, cbpl, cbpc, enc.mb.i16.predModeLuma, enc.slice.typ == sliceTypeP)
	} else {
		switch enc.mb.typ {
		case 0:
			cb.DecisionNoUpdate(14, false)
			cb.DecisionNoUpdate(15, false)
			cb.DecisionNoUpdate(16, false)
		case 1:
			cb.DecisionNoUpdate(14, false)
			cb.DecisionNoUpdate(15, true)
			cb.DecisionNoUpdate(17, true)
		case 2:
			cb.DecisionNoUpdate(14, false)
			cb.DecisionNoUpdate(15, true)
			cb.DecisionNoUpdate(17, false)
		case 3:
			cb.DecisionNoUpdate(14, false)
			cb.DecisionNoUpdate(15, false)
			cb.DecisionNoUpdate(16, true)
			for i := 0; i < 4; i++ {
				cb.Decision(21, true)
			}
		}
	}

	if enc.mb.typ >= 5 {
		if enc.mb.typ == 5 {
			var actual [16]int8
			for syntax := 0; syntax < 16; syntax++ {
				j := int(decodeBlockScan[syntax])
				r, c := j>>2, j&3
				cl := enc.mb.i4x4Left[r]
				if c > 0 {
					cl = actual[j-1]
				}
				ct := enc.mb.i4x4Top[c]
				if r > 0 {
					ct = actual[j-4]
				}
				pred := 2
				if cl >= 0 && ct >= 0 {
					pred = int(cl)
					if int(ct) < pred {
						pred = int(ct)
					}
				}
				mode := int(enc.mb.i4x4Actual[j])
				actual[j] = int8(mode)
				cabacIntraPred(cb, pred, mode)
			}
		}
		predModeChroma := enc.mb.i16.predModeLuma
		if predModeChroma&1 == 0 {
			predModeChroma ^= 2
		}
		chromaCtx := 64
		if enc.cabacLeftValid && enc.cabacLeft.chromaPred != 0 {
			chromaCtx++
		}
		if enc.mb.y > enc.slice.startRow && enc.cabacTop[enc.mb.x].valid && enc.cabacTop[enc.mb.x].chromaPred != 0 {
			chromaCtx++
		}
		cb.DecisionNoUpdate(chromaCtx, predModeChroma > 0)
		if predModeChroma > 0 {
			cb.Decision(67, predModeChroma > 1)
			if predModeChroma > 1 {
				cb.DecisionNoUpdate(67, predModeChroma > 2)
			}
		}
		meMvMedianpredictorPut(enc, 0, 0, 4, 4, mvNA())
	} else {
		x, y := 0, 0
		dx, dy := 4, 4
		if enc.mb.typ&2 != 0 {
			dx = 2
		}
		if enc.mb.typ&1 != 0 {
			dy = 2
		}
		var currentMvd [16]Point
		for part := 0; ; part++ {
			ctxX, ctxY := cabacMVDContext(enc, currentMvd, x, y)
			mvd := enc.mb.mvd[part]
			cabacMVDX(cb, mvd.X, 40, ctxX)
			cabacMVDX(cb, mvd.Y, 47, ctxY)
			for by := 0; by < dy; by++ {
				for bx := 0; bx < dx; bx++ {
					currentMvd[(y+by)*4+x+bx] = mvd
				}
			}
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

	if mbTypeSvc < 6 {
		cabacCBP(enc, cbpl, cbpc)
	}
	if cbpl != 0 || cbpc != 0 || intra16x16Flag != 0 {
		cabacQPDelta(enc)
	} else {
		enc.cabacPrevDQP = false
	}

	dcLuma, dcChromaU, dcChromaV := false, false, false
	defaultNNZ := uint8(0)
	if enc.mb.typ >= 5 {
		defaultNNZ = nnzNA
	}
	var blockNNZ [16]uint8
	for i := range blockNNZ {
		blockNNZ[i] = nnzNA
	}
	if intra16x16Flag != 0 {
		leftDC, topDC := uint8(1), uint8(1)
		if enc.cabacLeftValid && !enc.cabacLeft.dcLuma {
			leftDC = 0
		}
		if enc.mb.y > enc.slice.startRow && enc.cabacTop[enc.mb.x].valid && !enc.cabacTop[enc.mb.x].dcLuma {
			topDC = 0
		}
		dcLuma = cabacResidualBlock(cb, scr.quantDc[:], 16, 85, 105, 166, 227, leftDC, topDC) != 0
		if cbpl != 0 {
			for syntax := 0; syntax < 16; syntax++ {
				j := int(decodeBlockScan[syntax])
				r, c := j>>2, j&3
				left, top := nnzLeft[r], nnzTop[c]
				if c > 0 {
					left = blockNNZ[j-1]
				} else if !enc.cabacLeftValid {
					left = defaultNNZ
				}
				if r > 0 {
					top = blockNNZ[j-4]
				} else if enc.mb.y == enc.slice.startRow {
					top = defaultNNZ
				}
				nnz := cabacResidualBlock(cb, scr.qy[j].qv[:], 15, 89, 120, 181, 237, left, top)
				blockNNZ[j] = uint8(nnz)
				if nnz != 0 {
					enc.df.nzflag |= 1 << uint(5+c+5*r)
				}
			}
		} else {
			clear(blockNNZ[:])
		}
	} else {
		for syntax := 0; syntax < 16; syntax++ {
			j := int(decodeBlockScan[syntax])
			r, c := j>>2, j&3
			if cbpl&(1<<uint(syntax>>2)) == 0 {
				blockNNZ[j] = 0
				continue
			}
			left, top := nnzLeft[r], nnzTop[c]
			if c > 0 {
				left = blockNNZ[j-1]
			} else if !enc.cabacLeftValid {
				left = defaultNNZ
			}
			if r > 0 {
				top = blockNNZ[j-4]
			} else if enc.mb.y == enc.slice.startRow {
				top = defaultNNZ
			}
			nnz := cabacResidualBlock(cb, scr.qy[j].qv[:], 16, 93, 134, 195, 247, left, top)
			blockNNZ[j] = uint8(nnz)
			if nnz != 0 {
				enc.df.nzflag |= 1 << uint(5+c+5*r)
			}
		}
	}
	for i := 0; i < 4; i++ {
		nnzTop[i] = blockNNZ[12+i]
		nnzLeft[i] = blockNNZ[i*4+3]
	}

	if cbpc != 0 {
		for uv := 1; uv < 3; uv++ {
			qdc := scr.quantDcU[:]
			if uv == 2 {
				qdc = scr.quantDcV[:]
			}
			defaultDC := uint8(0)
			if enc.mb.typ >= 5 {
				defaultDC = 1
			}
			leftDC, topDC := defaultDC, defaultDC
			if enc.cabacLeftValid {
				leftDC = 0
				if uv == 1 && enc.cabacLeft.dcChromaU {
					leftDC = 1
				}
				if uv == 2 && enc.cabacLeft.dcChromaV {
					leftDC = 1
				}
			}
			if enc.mb.y > enc.slice.startRow && enc.cabacTop[enc.mb.x].valid {
				topDC = 0
				if uv == 1 && enc.cabacTop[enc.mb.x].dcChromaU {
					topDC = 1
				}
				if uv == 2 && enc.cabacTop[enc.mb.x].dcChromaV {
					topDC = 1
				}
			}
			hasDC := cabacResidualBlock(cb, qdc, 4, 97, 149, 210, 257, leftDC, topDC) != 0
			if uv == 1 {
				dcChromaU = hasDC
			} else {
				dcChromaV = hasDC
			}
		}
		if cbpc > 1 {
			for uv := 1; uv < 3; uv++ {
				nnzOff := 4
				if uv == 2 {
					nnzOff = 6
				}
				var planeNNZ [4]uint8
				for i := range planeNNZ {
					planeNNZ[i] = nnzNA
				}
				pquv := scr.qu[:]
				if uv == 2 {
					pquv = scr.qv[:]
				}
				for i := 0; i < 4; i++ {
					r, c := i>>1, i&1
					left, top := nnzLeft[nnzOff+r], nnzTop[nnzOff+c]
					if c > 0 {
						left = planeNNZ[i-1]
					} else if !enc.cabacLeftValid {
						left = defaultNNZ
					}
					if r > 0 {
						top = planeNNZ[i-2]
					} else if enc.mb.y == enc.slice.startRow {
						top = defaultNNZ
					}
					planeNNZ[i] = uint8(cabacResidualBlock(cb, pquv[i].qv[:], 15, 101, 152, 213, 266, left, top))
				}
				for i := 0; i < 2; i++ {
					nnzTop[nnzOff+i] = planeNNZ[2+i]
					nnzLeft[nnzOff+i] = planeNNZ[i*2+1]
				}
			}
		}
	}
	if cbpc != 2 {
		for i := 4; i < 8; i++ {
			nnzTop[i] = 0
			nnzLeft[i] = 0
		}
	}
	chromaPred := 0
	if enc.mb.typ >= 5 {
		chromaPred = enc.mb.i16.predModeLuma
		if chromaPred&1 == 0 {
			chromaPred ^= 2
		}
	}
	cabacStoreMB(enc, cabacMBState{
		valid:      true,
		typ:        enc.mb.typ,
		cbp:        cbpl | (cbpc << 4),
		chromaPred: chromaPred,
		dcLuma:     dcLuma,
		dcChromaU:  dcChromaU,
		dcChromaV:  dcChromaV,
	})
}

// cabacStoreMB 保存当前宏块的 CABAC 邻接状态，并把分区 MVD 展开到 4x4 块。
func cabacStoreMB(enc *encoderT, state cabacMBState) {
	if !state.skip && state.typ < 5 {
		x, y := 0, 0
		dx, dy := 4, 4
		if state.typ&2 != 0 {
			dx = 2
		}
		if state.typ&1 != 0 {
			dy = 2
		}
		for part := 0; ; part++ {
			mvd := enc.mb.mvd[part]
			for by := 0; by < dy; by++ {
				for bx := 0; bx < dx; bx++ {
					state.mvd[(y+by)*4+x+bx] = mvd
				}
			}
			x = (x + dx) & 3
			if x == 0 {
				y = (y + dy) & 3
				if y == 0 {
					break
				}
			}
		}
	}
	enc.cabacTop[enc.mb.x] = state
	enc.cabacLeft = state
	enc.cabacLeftValid = true
	enc.cabacPrevType = state.typ
	enc.cabacPrevCBP = state.cbp
	if state.skip {
		enc.cabacPrevDQP = false
	}
}

// cabacResidualBlock 写出 coded_block_flag,并在存在残差时写出完整块。
//
// 单趟扫描同时完成:非零系数计数、最后非零扫描位置、显著位掩码与
// 非零系数收集(转置量化布局按块类型切换扫描表),原先 nnz 预扫与
// cabacResidualData 内两次 quant 重读合并为一次读取。
// count 取 16/15/4,分别对应 Y 4x4 全块、Y AC(排除直流)与 2x2 色度直流;
// 其余 count 按标准回退到 16 系数扫描(与原 cabacCoeffAt 的 default 一致)。
func cabacResidualBlock(cb *cabacEncoder, quant []int16, count, cbfBase, sigBase, lastBase, levelBase int, nza, nzb uint8) int {
	var sigMask uint16   // 扫描序显著位掩码:bit i=1 表示第 i 个扫描位非零
	var coeffs [16]int16 // 扫描序非零系数,供 level 阶段逆序写出
	coeffCount := 0      // 非零系数个数,即 coded_block_flag 的判定值
	last := 0            // 最后一个非零系数的扫描位置
	q := (*[16]int16)(unsafe.Pointer(unsafe.SliceData(quant)))
	switch count {
	case 4:
		if v := q[0]; v != 0 {
			sigMask |= 1
			coeffs[coeffCount] = v
			coeffCount++
			last = 0
		}
		if v := q[1]; v != 0 {
			sigMask |= 2
			coeffs[coeffCount] = v
			coeffCount++
			last = 1
		}
		if v := q[2]; v != 0 {
			sigMask |= 4
			coeffs[coeffCount] = v
			coeffCount++
			last = 2
		}
		if v := q[3]; v != 0 {
			sigMask |= 8
			coeffs[coeffCount] = v
			coeffCount++
			last = 3
		}
	case 15:
		if v := q[4]; v != 0 {
			sigMask |= 1
			coeffs[coeffCount] = v
			coeffCount++
			last = 0
		}
		if v := q[1]; v != 0 {
			sigMask |= 2
			coeffs[coeffCount] = v
			coeffCount++
			last = 1
		}
		if v := q[2]; v != 0 {
			sigMask |= 4
			coeffs[coeffCount] = v
			coeffCount++
			last = 2
		}
		if v := q[5]; v != 0 {
			sigMask |= 8
			coeffs[coeffCount] = v
			coeffCount++
			last = 3
		}
		if v := q[8]; v != 0 {
			sigMask |= 16
			coeffs[coeffCount] = v
			coeffCount++
			last = 4
		}
		if v := q[12]; v != 0 {
			sigMask |= 32
			coeffs[coeffCount] = v
			coeffCount++
			last = 5
		}
		if v := q[9]; v != 0 {
			sigMask |= 64
			coeffs[coeffCount] = v
			coeffCount++
			last = 6
		}
		if v := q[6]; v != 0 {
			sigMask |= 128
			coeffs[coeffCount] = v
			coeffCount++
			last = 7
		}
		if v := q[3]; v != 0 {
			sigMask |= 256
			coeffs[coeffCount] = v
			coeffCount++
			last = 8
		}
		if v := q[7]; v != 0 {
			sigMask |= 512
			coeffs[coeffCount] = v
			coeffCount++
			last = 9
		}
		if v := q[10]; v != 0 {
			sigMask |= 1024
			coeffs[coeffCount] = v
			coeffCount++
			last = 10
		}
		if v := q[13]; v != 0 {
			sigMask |= 2048
			coeffs[coeffCount] = v
			coeffCount++
			last = 11
		}
		if v := q[14]; v != 0 {
			sigMask |= 4096
			coeffs[coeffCount] = v
			coeffCount++
			last = 12
		}
		if v := q[11]; v != 0 {
			sigMask |= 8192
			coeffs[coeffCount] = v
			coeffCount++
			last = 13
		}
		if v := q[15]; v != 0 {
			sigMask |= 16384
			coeffs[coeffCount] = v
			coeffCount++
			last = 14
		}
	default:
		if v := q[0]; v != 0 {
			sigMask |= 1
			coeffs[coeffCount] = v
			coeffCount++
			last = 0
		}
		if v := q[4]; v != 0 {
			sigMask |= 2
			coeffs[coeffCount] = v
			coeffCount++
			last = 1
		}
		if v := q[1]; v != 0 {
			sigMask |= 4
			coeffs[coeffCount] = v
			coeffCount++
			last = 2
		}
		if v := q[2]; v != 0 {
			sigMask |= 8
			coeffs[coeffCount] = v
			coeffCount++
			last = 3
		}
		if v := q[5]; v != 0 {
			sigMask |= 16
			coeffs[coeffCount] = v
			coeffCount++
			last = 4
		}
		if v := q[8]; v != 0 {
			sigMask |= 32
			coeffs[coeffCount] = v
			coeffCount++
			last = 5
		}
		if v := q[12]; v != 0 {
			sigMask |= 64
			coeffs[coeffCount] = v
			coeffCount++
			last = 6
		}
		if v := q[9]; v != 0 {
			sigMask |= 128
			coeffs[coeffCount] = v
			coeffCount++
			last = 7
		}
		if v := q[6]; v != 0 {
			sigMask |= 256
			coeffs[coeffCount] = v
			coeffCount++
			last = 8
		}
		if v := q[3]; v != 0 {
			sigMask |= 512
			coeffs[coeffCount] = v
			coeffCount++
			last = 9
		}
		if v := q[7]; v != 0 {
			sigMask |= 1024
			coeffs[coeffCount] = v
			coeffCount++
			last = 10
		}
		if v := q[10]; v != 0 {
			sigMask |= 2048
			coeffs[coeffCount] = v
			coeffCount++
			last = 11
		}
		if v := q[13]; v != 0 {
			sigMask |= 4096
			coeffs[coeffCount] = v
			coeffCount++
			last = 12
		}
		if v := q[14]; v != 0 {
			sigMask |= 8192
			coeffs[coeffCount] = v
			coeffCount++
			last = 13
		}
		if v := q[11]; v != 0 {
			sigMask |= 16384
			coeffs[coeffCount] = v
			coeffCount++
			last = 14
		}
		if v := q[15]; v != 0 {
			sigMask |= 32768
			coeffs[coeffCount] = v
			coeffCount++
			last = 15
		}
	}
	ctx := cbfBase + 2*boolInt(nzb != 0) + boolInt(nza != 0)
	cb.Decision(ctx, coeffCount != 0)
	if coeffCount == 0 {
		return 0
	}
	cabacWriteSigLast(cb, sigMask, last, count, sigBase, lastBase)
	cabacWriteLevels(cb, coeffs[:coeffCount], levelBase)
	return coeffCount
}

// cabacWriteSigLast 按显著位掩码写出 significant/last bins。
//
// 基线语义:扫描位置 count-1 的标志从不出现在码流(循环在 i==count-1 处
// 于写任何 bin 之前 break,解码端按扫描长度推断 last=count-1);
// last==count-1 时 sig 只写到 count-2,且其中每个非零位置仍要写
// last=0 终止前缀;last<count-1 时在 i==last 处写 last=1 后终止。
// 与基线逐位一致,由 TestCABACResidualDiffAgainstReference 随机差分守护。
func cabacWriteSigLast(cb *cabacEncoder, sigMask uint16, last, count, sigBase, lastBase int) {
	end := last
	if end > count-2 {
		end = count - 2
	}
	for i := 0; i < end; i++ {
		if sigMask&(1<<uint(i)) != 0 {
			cb.Decision(sigBase+i, true)
			cb.Decision(lastBase+i, false)
		} else {
			cb.Decision(sigBase+i, false)
		}
	}
	sig := sigMask&(1<<uint(end)) != 0
	cb.Decision(sigBase+end, sig)
	if last < count-1 {
		cb.Decision(lastBase+end, true)
	} else if sig {
		// last 推断为 count-1 时,end 处的 last=0 终止前缀仍须写出。
		cb.Decision(lastBase+end, false)
	}
}

// cabacWriteLevels 按解码端逆序写出非零系数的 level bins 与符号旁路位。
// coeffs 为扫描序非零系数;level 上下文节点沿 absLevel 系列表转移,
// |level|≥15 的溢出部分经 UEBypass 写出。
func cabacWriteLevels(cb *cabacEncoder, coeffs []int16, levelBase int) {
	node := 0
	for i := len(coeffs) - 1; i >= 0; i-- {
		coeff := int(coeffs[i])
		value := absInt(coeff)
		if value > 1 {
			p := levelPack[node]
			cb.Decision(levelBase+int(p>>8&0xff), true)
			ctx := levelBase + int(p>>16&0xff)
			for j := min(value, 15) - 2; j > 0; j-- {
				cb.Decision(ctx, true)
			}
			if value < 15 {
				cb.Decision(ctx, false)
			} else {
				cb.UEBypass(0, value-15)
			}
			node = int(p >> 24)
		} else {
			p := levelPack[node]
			cb.Decision(levelBase+int(p>>8&0xff), false)
			node = int(p & 0xff)
		}
		cb.Bypass(coeff < 0)
	}
}

// levelPack 打包 level 上下文表:bit24..31 为 value>1 的 node 转移
// (transitionGT1Tab),bit16..23 为 value>1 的上下文增量(absLevelGT1Tab),
// bit8..15 为 value==1 的上下文增量(absLevel1Tab),bit0..7 为 value==1
// 的 node 转移(transitionOneTab)。一次读取即可完成上下文选择与状态转移,
// 与原四张 [8]int 表逐项一致,由 init 派生并由差分测试守护。
var levelPack [8]uint32

func init() {
	for node := 0; node < 8; node++ {
		levelPack[node] = uint32(transitionGT1Tab[node])<<24 |
			uint32(absLevelGT1Tab[node])<<16 |
			uint32(absLevel1Tab[node])<<8 |
			uint32(transitionOneTab[node])
	}
}

// absLevel1Tab 是 level 上下文增量表:abs_level_g1 前四系数后归零。
var absLevel1Tab = [8]int{1, 2, 3, 4, 0, 0, 0, 0}

// absLevelGT1Tab 是 abs_level_g2 上下文增量表。
var absLevelGT1Tab = [8]int{5, 5, 5, 5, 6, 7, 8, 9}

// transitionOneTab 是 value==1 时 node 状态转移表。
var transitionOneTab = [8]int{1, 2, 3, 3, 4, 5, 6, 7}

// transitionGT1Tab 是 value>1 时 node 状态转移表。
var transitionGT1Tab = [8]int{4, 4, 4, 4, 5, 6, 7, 7}

// cabacScanLuma16 是 16 系数块的 CABAC 扫描序到 minih264 转置量化布局的映射。
var cabacScanLuma16 = [16]uint8{0, 4, 1, 2, 5, 8, 12, 9, 6, 3, 7, 10, 13, 14, 11, 15}

// cabacScanLuma15 是 15 系数 AC 块(排除直流)的扫描映射。
var cabacScanLuma15 = [15]uint8{4, 1, 2, 5, 8, 12, 9, 6, 3, 7, 10, 13, 14, 11, 15}

// absInt 返回整数绝对值。
func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// boolInt 将布尔值转换为 0 或 1。
func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

// bool16 将布尔值转换为 0 或 1 的 uint16,供位计数函数免分支使用。
func bool16(v bool) uint16 {
	if v {
		return 1
	}
	return 0
}
