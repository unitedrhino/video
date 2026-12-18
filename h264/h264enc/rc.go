package h264enc

// rc.go 码控模块(Rate Control),对应 C minih264e.h 10610-10987 行。
//
// 职责划分:
//   - rcRnd2thr    计算零系数判定阈值(rc_set_qp 的子例程)
//   - rcSetQp      按 QP 生成 qdat 量化参数块(乘子/死区/舍入阈值)
//   - rcFrameStart 帧级比特预算估计与初始 QP 选择
//   - rcFrameEnd   帧后 QP 偏移自适应与 VBV 模型更新(含 stuffing/overflow)
//   - rcMbEnd      宏块级码控:按已用比特微调 QP
//
// 移植裁剪:
//   - H264E_RATE_CONTROL_GOLDEN_FRAMES(默认 1)的 golden 帧分支依赖
//     is_refers_to_long_term;本项目 max_long_term_reference_frames=0 时该标志
//     恒为 false(C 11556 行),故相关分支整体删除,rc_frame_start/rc_frame_end
//     的 is_refers_to_long_term 参数一并移除。
//   - VBV underflow stuffing(nal_start(12) 填充)与 overflow 处理完整保留。
//   - rc_mb_end 的 assert 宏仅为调试断言,不翻译。

// rcSliceTypeP P slice 类型常量(C SLICE_TYPE_P = 0,7807 行)。
// rc 模块本地命名,避免与 slice 模块任务的常量定义冲突。
const rcSliceTypeP = 0

// rcMinQP 最小量化参数(C MIN_QP = 10,7798 行)。rc 模块本地命名。
const rcMinQP = 10

// rcDqpChroma 色度 QP 偏移(C DQP_CHROMA = 0,7823 行)。rc 模块本地命名。
const rcDqpChroma = 0

// gRndInter 帧间舍入因子表(C g_rnd_inter,988 行,52 项,ADJUSTABLE 静态初值)。
// 仅 rc_set_qp 使用,故定义于本文件;其余模块未引用。
var gRndInter = [52]uint16{
	11665, 11665, 11665, 11665, 11665, 11665, 11665, 11665, 11665, 11665,
	11665, 12868, 14071, 15273, 16476,
	17679, 17740, 17801, 17863, 17924,
	17985, 17445, 16904, 16364, 15823,
	15283, 15198, 15113, 15027, 14942,
	14857, 15667, 16478, 17288, 18099,
	18909, 19213, 19517, 19822, 20126,
	20430, 16344, 12259, 8173, 4088,
	4088, 4088, 4088, 4088, 4088,
	4088, 4088,
}

// gThrInter 帧间零系数主阈值表(C g_thr_inter,1001 行,52 项)。
var gThrInter = [52]uint16{
	31878, 31878, 31878, 31878, 31878, 31878, 31878, 31878, 31878, 31878,
	31878, 33578, 35278, 36978, 38678,
	40378, 41471, 42563, 43656, 44748,
	45841, 46432, 47024, 47615, 48207,
	48798, 49354, 49911, 50467, 51024,
	51580, 51580, 51580, 51580, 51580,
	51580, 52222, 52864, 53506, 54148,
	54790, 45955, 37120, 28286, 19451,
	10616, 9326, 8036, 6745, 5455,
	4165, 4165,
}

// gThrInter2 帧间零系数次阈值表(C g_thr_inter2,1014 行,52 项)。
var gThrInter2 = [52]uint16{
	45352, 45352, 45352, 45352, 45352, 45352, 45352, 45352, 45352, 45352,
	45352, 41100, 36848, 32597, 28345,
	24093, 25904, 27715, 29525, 31336,
	33147, 33429, 33711, 33994, 34276,
	34558, 32902, 31246, 29590, 27934,
	26278, 26989, 27700, 28412, 29123,
	29834, 29038, 28242, 27445, 26649,
	25853, 23440, 21028, 18615, 16203,
	13790, 11137, 8484, 5832, 3179,
	526, 526,
}

// gDeadzonei 帧内死区表(C g_deadzonei,1078 行,52 项;P 帧色度亦使用)。
var gDeadzonei = [52]uint16{
	3419, 3419, 3419, 3419, 3419, 3419, 3419, 3419, 3419, 3419,
	30550, 8845, 14271, 19698, 25124,
	30550, 29556, 28562, 27569, 26575,
	25581, 25284, 24988, 24691, 24395,
	24098, 24116, 24134, 24153, 24171,
	24189, 24010, 23832, 23653, 23475,
	23296, 23569, 23842, 24115, 24388,
	24661, 19729, 14797, 9865, 4933,
	24661, 3499, 6997, 10495, 13993,
	17491, 17491,
}

// rcRnd2thr 计算给定舍入偏移下的零系数阈值。
// 二分逼近:从高位到低位逐位试探,使 (thr)*q 尽量大且不超过 0x10000-round;
// round 为阈值偏移(g_thr_inter[qp]-0x7fff,可为负),q 为量化乘子。
// 对应 C rc_rnd2thr(10619-10630 行)。
func rcRnd2thr(round int, q int) uint16 {
	thr := 0
	for b := 0x8000; b != 0; b >>= 1 {
		t := (thr | b) * q
		if t <= 0x10000-round {
			thr |= b
		}
	}
	return uint16(thr)
}

// rcSetQp 设置给定 QP 的量化常量(死区、舍入阈值、量化/反量化乘子)并写入
// enc.rc.qdat 两个平面(亮度 qdat[0]、色度 qdat[1],各 qdatLen 项)。
// 第二轮循环的 qp 经 qpy2qpc 映射为色度 QP。
// C 语义保真:乘子中间结果按 int 运算后显式截断为 uint16,与 C 的
// uint16_t 赋值截断一致;qp 仅在 [qp_min, min(qp_max,51)] 内时才重算。
// 对应 C rc_set_qp(10632-10713 行)。
func rcSetQp(enc *encoderT, qp int) {
	if qp > enc.runParam.QPMax {
		qp = enc.runParam.QPMax
	}
	if qp < enc.runParam.QPMin {
		qp = enc.runParam.QPMin
	}
	if qp > 51 {
		qp = 51
	}

	if enc.rc.qp != qp {
		cloop := 2
		enc.rc.qp = qp
		for {
			// 第一轮 cloop=2 → qdat[0](亮度),第二轮 cloop=1 → qdat[1](色度)
			qd := &enc.rc.qdat[2-cloop]
			qpDiv6 := qp * 86 >> 9
			qpMod6 := qp - qpDiv6*6
			qc := qpMod6 * 6 // quantCoeff 内的行起点(g_quant_coeff + qp_mod6*6)

			// 量化乘子:偶数项 <<1 >>qp_div6,奇数项 <<qp_div6,均截断为 uint16
			qd[0] = uint16(int(quantCoeff[qc+0]) << 1 >> uint(qpDiv6))
			qd[1] = uint16(int(quantCoeff[qc+1]) << uint(qpDiv6))
			qd[2] = uint16(int(quantCoeff[qc+2]) << 1 >> uint(qpDiv6))
			qd[3] = uint16(int(quantCoeff[qc+3]) << uint(qpDiv6))
			qd[4] = uint16(int(quantCoeff[qc+4]) << 1 >> uint(qpDiv6))
			qd[5] = uint16(int(quantCoeff[qc+5]) << uint(qpDiv6))

			// 死区:P slice 用帧间舍入因子,I slice 用帧内死区
			if enc.slice.typ == rcSliceTypeP {
				qd[6] = gRndInter[qp]
			} else {
				qd[6] = gDeadzonei[qp]
			}
			qd[7] = gDeadzonei[qp]

			// C 中 uint16 表值先提升为 int 再减 0x7fff(可为负),赋回 uint16 截断
			qd[8] = uint16(int(gThrInter[qp]) - 0x7fff)
			qd[9] = uint16(int(gThrInter2[qp]) - 0x7fff)

			// 零系数阈值:按三档乘子 qd[0]/qd[2]/qd[4] 反解,主阈值与次阈值各 8 项
			qd[10] = rcRnd2thr(int(gThrInter[qp])-0x7fff, int(qd[0]))
			qd[12] = qd[10]
			qd[11] = rcRnd2thr(int(gThrInter[qp])-0x7fff, int(qd[2]))
			qd[13] = qd[11]
			qd[14] = qd[11]
			qd[16] = qd[11]
			qd[15] = rcRnd2thr(int(gThrInter[qp])-0x7fff, int(qd[4]))
			qd[17] = qd[15]

			qd[18] = rcRnd2thr(int(gThrInter2[qp])-0x7fff, int(qd[0]))
			qd[20] = qd[18]
			qd[19] = rcRnd2thr(int(gThrInter2[qp])-0x7fff, int(qd[2]))
			qd[21] = qd[19]
			qd[22] = qd[19]
			qd[24] = qd[19]
			qd[23] = rcRnd2thr(int(gThrInter2[qp])-0x7fff, int(qd[4]))
			qd[25] = qd[23]

			// 反量化乘子:直接广播量化乘子的三档值
			qd[26] = qd[0]
			qd[28] = qd[26]
			qd[27] = qd[2]
			qd[29] = qd[27]
			qd[30] = qd[27]
			qd[32] = qd[27]
			qd[31] = qd[4]
			qd[33] = qd[31]

			qd[34] = qd[1]
			qd[36] = qd[34]
			qd[35] = qd[3]
			qd[37] = qd[35]
			qd[38] = qd[35]
			qd[40] = qd[35]
			qd[39] = qd[5]
			qd[41] = qd[39]

			qp = int(qpy2qpc[qp+rcDqpChroma])
			cloop--
			if cloop == 0 {
				break
			}
		}
	}
}

// rcFrameStart 估计当前帧的比特预算并选择初始 QP。
//
// 比特预算分配思路(对应 C 注释):
//  1. 按 I/P 宏块同等质量估计目标大小:I/P 尺寸比(peak_factor)由
//     bits_per_mb 两行之比经 Q16 定点除法得出;
//  2. 期望比特 = desired*gop = i + p*(gop-1),解出 nominal_p 与 nominal_i;
//  3. 非关键帧额外向 VBV 稳态水位漂移,并受 VBV 容量 7/8 上限约束。
//
// 移植裁剪:golden 帧(is_refers_to_long_term)分支按
// max_long_term_reference_frames=0 的恒 false 语义删除。
// 返回值:1 表示 VBV 已超出容量(溢出),否则 0。
// 对应 C rc_frame_start(10727-10860 行)。
func rcFrameStart(enc *encoderT, isIntra int) int {
	// C 的 gop-1u 为无符号运算:GOP=0 时回绕为 0xFFFFFFFF,再被 63 截断,
	// 故 GOP=0(仅首帧关键帧)等价于按 64 帧 GOP 估计,须用 uint32 保真
	np := uint32(enc.param.GOP) - 1
	if np > 63 {
		np = 63
	}
	nmb := enc.frame.nmb

	qp := -1
	bitBudget := enc.runParam.DesiredFrameBytes * 8
	var nominalP int

	// 估计 QP:找到 GOP 总比特能塞进目标帧尺寸的最小 qp
	// (gop_bits*nmb 与目标乘积均按 C 的 32 位 int 溢出回绕语义用 int32 保真)
	var gopBits int32
	for {
		qp++
		gopBits = int32(int(bitsPerMb[0][qp])*int(np) + int(bitsPerMb[1][qp]))
		if !(gopBits*int32(nmb) > int32(np+1)*int32(enc.runParam.DesiredFrameBytes)*8 && qp < 40) {
			break
		}
	}

	// desired*gop = i + p*(gop-1);i/p = peak_factor
	// p = desired*gop/(gop-1+peak_factor),i = p*peak_factor
	peakFactorQ16 := divQ16(uint32(bitsPerMb[1][qp])<<16, uint32(bitsPerMb[0][qp])<<16)
	if np != 0 {
		ratioQ16 := divQ16((np+1)<<16, (np<<16)+peakFactorQ16)
		nominalP = int(mul32x32shr16(uint32(enc.runParam.DesiredFrameBytes*8), ratioQ16))
	}

	stationaryVbvLevel := enc.param.VBVSizeBytes * 8 >> 4
	if stationaryVbvLevel > enc.runParam.DesiredFrameBytes*8 {
		stationaryVbvLevel = enc.runParam.DesiredFrameBytes * 8
	}

	var addBits int
	if isIntra != 0 {
		nominalI := int(mul32x32shr16(uint32(nominalP), peakFactorQ16))
		addBits = nominalI - bitBudget
	} else {
		addBits = nominalP - bitBudget

		// 向 VBV 稳态水位缓慢漂移
		if enc.param.VBVSizeBytes != 0 {
			addBits += (enc.rc.vbvTargetLevel - enc.rc.vbvBits) >> 4
		}
	}
	if enc.param.VBVSizeBytes != 0 {
		// 不得超过 VBV 容量的 7/8,防止关键帧把缓冲打满
		limit := enc.param.VBVSizeBytes*8*7>>3 - enc.rc.vbvBits
		if addBits > limit {
			addBits = limit
		}
	}

	bitBudget += addBits
	if bitBudget > enc.runParam.DesiredFrameBytes*8*16 {
		bitBudget = enc.runParam.DesiredFrameBytes * 8 * 16
	}
	if bitBudget < enc.runParam.DesiredFrameBytes*8>>2 {
		bitBudget = enc.runParam.DesiredFrameBytes * 8 >> 2
	}

	if isIntra != 0 {
		// 关键帧负载抬高 VBV 目标水位,避免关键帧后 QP 立即自适应回调
		enc.rc.vbvTargetLevel = enc.rc.vbvBits + bitBudget - enc.runParam.DesiredFrameBytes*8
	}

	// 目标水位向稳态缓慢漂移,直至到达稳态水位下限
	enc.rc.vbvTargetLevel -= enc.runParam.DesiredFrameBytes*8 - nominalP
	if enc.rc.vbvTargetLevel < stationaryVbvLevel {
		enc.rc.vbvTargetLevel = stationaryVbvLevel
	}

	enc.rc.bitBudget = bitBudget

	if enc.param.FineRateControlFlag != 0 && enc.frame.num != 0 {
		qp = enc.rc.qpSmooth >> 8
	} else {
		// 按 I/P 帧各自的可压缩曲线查第一个满足预算的 qp;
		// 循环上限 41 保证索引不越界(表长 41),未命中时 qp 落在 41
		bits := &bitsPerMb[0]
		if isIntra != 0 {
			bits = &bitsPerMb[1]
		}
		for qp = 0; qp < 42-1; qp++ {
			if int(bits[qp])*nmb < bitBudget {
				break
			}
		}
		qp += rcMinQP

		qp += enc.rc.dqpSmooth

		// 参考帧 QP 偏高会降低运动补偿效率,故上调当前 QP
		if enc.rc.prevQP > qp+1 {
			qp = (enc.rc.prevQP + qp + 1) / 2
		}
	}

	enc.rc.qp = 0 // 强制 rcSetQp 重算(其内部按 qp 变化短路)
	rcSetQp(enc, qp)
	qp = enc.rc.qp

	enc.rc.qpSmooth = qp << 8
	enc.rc.prevQP = qp

	if enc.rc.vbvBits > enc.param.VBVSizeBytes*8 {
		return 1
	}
	return 0
}

// rcFrameEnd 帧编码完成后更新码控状态:
//  1. 依据实际输出比特做后验 QP 估计,自适应调整 dqp_smooth 与 max_dqp;
//  2. 累计 VBV 比特水位;
//  3. VBV 启用时处理欠载(stuffing 填充字节或忽略)与溢出(忽略)。
//
// 移植裁剪:is_refers_to_long_term 分支恒 false,已按前述语义删除,
// dqp 更新与 max_dqp 分支保留非 long-term 路径。
// 对应 C rc_frame_end(10862-10920 行)。
func rcFrameEnd(enc *encoderT, intraFlag int, skipFlag int) {
	// 1. QP 偏移自适应
	if skipFlag == 0 {
		nmb := enc.frame.nmb
		// 后验 QP 估计:找实际比特对应的 qp;qp==41 先于索引判断,不越界
		qp := 0
		for ; qp != 41 && int(bitsPerMb[intraFlag][qp])*nmb > enc.outPos*8-32; qp++ {
		}

		qp += rcMinQP

		if enc.rc.qpSmooth>>8-enc.rc.dqpSmooth < qp-1 {
			enc.rc.dqpSmooth--
		} else if enc.rc.qpSmooth>>8-enc.rc.dqpSmooth > qp+1 {
			enc.rc.dqpSmooth++
		}
		if intraFlag != 0 {
			enc.rc.maxDqp = enc.rc.dqpSmooth
		} else {
			if m := enc.rc.qpSmooth>>8 - qp; enc.rc.maxDqp < m {
				enc.rc.maxDqp = m
			}
		}
	}

	// 2. 更新 VBV 水位
	enc.rc.vbvBits += enc.outPos*8 - enc.runParam.DesiredFrameBytes*8

	// 3. VBV 溢出/欠载处理
	if enc.param.VBVSizeBytes != 0 {
		if enc.rc.vbvBits < 0 { // VBV 欠载
			if enc.param.VBVUnderflowStuffingFlag != 0 {
				// 填充字节(filler data NAL,nal_hdr=12 即 nal_unit_type=12)
				enc.nal.Start(12)
				for {
					enc.nal.Bits().PutBits(8, 0xFF)
					enc.rc.vbvBits += 8
					if enc.rc.vbvBits >= 0 {
						break
					}
				}
				enc.nal.End()
			} else {
				// 忽略欠载
				enc.rc.vbvBits = 0
			}
		}
		if enc.rc.vbvBits > enc.param.VBVSizeBytes*8 { // VBV 溢出
			if enc.param.VBVOverflowEmptyFrameFlag == 0 {
				// 忽略溢出,水位钳制在容量处
				enc.rc.vbvBits = enc.param.VBVSizeBytes * 8
			}
		}
	} else {
		enc.rc.vbvBits = 0
	}
}

// rcMbEnd 宏块编码完成后更新码控状态并为下一宏块设定 QP。
//
// 思路:以 (已用比特*宏块总数) 与 (比特预算*已编宏块数) 的差 err 衡量
// 超支/盈余,结合差分 d_err 判断趋势:双向超支则升 QP、双向盈余则降 QP,
// 其余视为稳定并累加稳定计数;稳定计数 ≥3 时停止逐宏块 QP 调整。
// 最后把 QP 变化钳制在前一宏块 QP ±3 内并重算 qdat。
// 对应 C rc_mb_end(10922-10961 行)。
func rcMbEnd(enc *encoderT) {
	// used / ncoded = budget / total
	// C int 为 32 位:bits_coded*宏块数与 bit_budget*已编宏块数在高码率大帧下
	// 会溢出回绕,按 C 语义用 int32 保真(Go 有符号溢出为确定的回绕,与 GCC 一致)
	bitsCoded := int32(enc.nal.Bits().PosBits() + enc.outPos*8 + 1)
	mbCoded := int32(enc.mb.num) // 自增后:1,2,...
	err := int(bitsCoded*int32(enc.frame.nmb) - int32(enc.rc.bitBudget)*mbCoded)
	// d_err 的减法同样按 C 的 int32 回绕语义保真
	dErr := int(int32(err) - int32(enc.rc.prevErr))
	qp := enc.rc.qp
	enc.rc.prevErr = err

	if err > 0 && dErr > 0 {
		// 溢出风险上升
		if enc.rc.stableCount < 3 {
			qp++ // 状态未稳定:提高 QP
		}
		enc.rc.stableCount = 0 // 置为"不稳定"
	} else if err < 0 && dErr < 0 {
		// 欠载风险上升
		if enc.rc.stableCount < 3 {
			qp--
		}
		enc.rc.stableCount = 0
	} else {
		// 稳定状态
		enc.rc.stableCount++
	}
	enc.rc.qpSmooth += qp - (enc.rc.qpSmooth >> 8)
	if qp > enc.rc.prevQP+3 {
		qp = enc.rc.prevQP + 3
	}
	if qp < enc.rc.prevQP-3 {
		qp = enc.rc.prevQP - 3
	}
	rcSetQp(enc, qp)
}
