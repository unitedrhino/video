package h264enc

import "unsafe"

// transform.go 变换与量化模块:残差的 4x4 整数正变换、Hadamard 变换、
// 量化/反量化及重建残差叠加,对应 minih264e.h 行 6776-7554 的 PLAIN_C 标量实现。
//
// 配置基线:C 在 H264E_ENABLE_PLAIN_C 分支下固定 TRANSPOSE_BLOCK=1、
// UNZIGSAG_IN_QUANT=0(行 6798-6799),本文件按该组合翻译:
//   - 正变换输出转置存储,后续 TransformResidual4x4/量化按转置布局读取;
//   - 量化阶段不做块内 zigzag 重排,zigzag 由熵编码层经 iscan16Tr 完成。
//
// 指针算术改写说明:C 中使用 `((int16_t*)q) - 16` 把 DC 暂存区叠在 quant_t
// 数组正前方,依赖 scratch_t 的布局(dcy[16] 紧邻 qy[16] 之前、dcu[16] 紧邻
// qu[4] 之前、dcv[16] 紧邻 qv[4] 之前,C 行 565-572)。Go 无指针运算,相关
// 函数显式增加 tmp/dc 切片参数,由调用方按上述对应关系传入。
//
// 移植裁剪:long-term reference、denoise、多线程、SVC 分支与本模块无交集,未引入。

// QDQ_MODE_* 量化/反量化工作模式(对应 C 行 500-503 宏定义)。
// 低 1 位(i0 = mode&1):置位表示跳过 DC 系数;高位(n = mode>>1):4x4 块阵列边长。
const (
	qdqModeIntra4  = 2     // 帧内 4x4:n=1,块 DC 直接量化
	qdqModeInter   = 8     // 帧间:n=4,块 DC 直接量化
	qdqModeIntra16 = 8 + 1 // 帧内 16x16:n=4,块 DC 交由 quant_luma_dc 处理
	qdqModeChroma  = 4 + 1 // 色度:n=2,块 DC 交由 quant_chroma_dc 处理
)

// hadamar4_2d 对 16 元素缓冲做 4x4 二维 Hadamard 变换(对应 C hadamar4_2d,行 6814-6846)。
// 两遍一维变换:第一遍读 x 的列(p 步长 4),结果按行写入 tmp(s=1 顺序写,
// 转置存储);第二遍读 tmp 的列,结果按行写回 x(s=4 行步长)。SUM_DIF 宏
// (行 6800)按 t=a+b; b=a-b; a=t 内联展开。两遍之间 C 以 out=x、p=tmp
// 重置读写指针,Go 以 src/dst 切片交换等价实现。
func hadamar4_2d(x []int16) {
	var tmp [16]int16
	// 两遍结构固定为"读列（步长 4）→ 蝶形 → 顺序写行"，定长展开消除
	// 内层 cloop 的循环变量、指针进退与末轮交换判断（边界由 [16]int16
	// 定长类型静态保证）。SUM_DIF(a,b) 按 t=a+b; b=a-b; a=t 内联展开。
	// 第一遍：读 x 的第 c 列（x[c+4r]），按行顺序写 tmp。
	for c := 0; c < 4; c++ {
		a := int(x[c])
		b := int(x[c+4])
		cc := int(x[c+8])
		d := int(x[c+12])
		t := a + cc
		cc = a - cc
		a = t
		t = b + d
		d = b - d
		b = t
		t = a + b
		b = a - b
		a = t
		t = cc + d
		d = cc - d
		cc = t
		tmp[c*4+0] = int16(a)
		tmp[c*4+1] = int16(cc)
		tmp[c*4+2] = int16(d)
		tmp[c*4+3] = int16(b)
	}
	// 第二遍：读 tmp 的第 c 列（tmp[c+4r]），结果按列写回 x（s=4 行步长
	// 与 sback=-11 的写出游标实为同列 4 行，即 x[c+4j]）。
	for c := 0; c < 4; c++ {
		a := int(tmp[c])
		b := int(tmp[c+4])
		cc := int(tmp[c+8])
		d := int(tmp[c+12])
		t := a + cc
		cc = a - cc
		a = t
		t = b + d
		d = b - d
		b = t
		t = a + b
		b = a - b
		a = t
		t = cc + d
		d = cc - d
		cc = t
		x[c] = int16(a)
		x[c+4] = int16(cc)
		x[c+8] = int16(d)
		x[c+12] = int16(b)
	}
}

// dequant_dc 将 n 个反量化乘子作用到各量化块的 DC 位置(对应 C dequant_dc,行 6848-6851)。
// dequant 先按 C 语义截断为 int16,再与 qval 逐元素相乘并截断存入 q[i].dq[0]。
func dequant_dc(q []quantT, qval []int16, dequant int, n int) {
	d := int16(dequant)
	for i := 0; i < n; i++ {
		q[i].dq[0] = int16(int(qval[i]) * int(d))
	}
}

// quant_dc 对前 n 个元素做直流量化,量化值同时写回 qval(截断 int16)并输出到 deq
// (对应 C quant_dc,行 6853-6875,UNZIGSAG_IN_QUANT=0 分支)。
// roundQ18 为 Q18 定点舍入因子;负系数按 C 用互补舍入 r_minus = (1<<18) - round_q18,
// 保证对称舍入。v*quant+r 的乘加在 int 域进行,右移 18 位后截断 int16。
func quant_dc(qval []int16, deq []int16, quant int16, n int, roundQ18 int) {
	rMinus := (1 << 18) - roundQ18
	for i := 0; i < n; i++ {
		v := int(qval[i])
		r := roundQ18
		if v < 0 {
			r = rMinus
		}
		qval[i] = int16((v*int(quant) + r) >> 18)
		deq[i] = qval[i]
	}
}

// hadamar2_2d 对 4 元素缓冲做 2x2 二维 Hadamard 变换(对应 C hadamar2_2d,行 6877-6887)。
func hadamar2_2d(x []int16) {
	a := int(x[0])
	b := int(x[1])
	c := int(x[2])
	d := int(x[3])
	x[0] = int16(a + b + c + d)
	x[1] = int16(a - b + c - d)
	x[2] = int16(a + b - c - d)
	x[3] = int16(a - b - c + d)
}

// quant_luma_dc 量化 Intra16x16 的亮度直流块(对应 C h264e_quant_luma_dc,行 6889-6898)。
// q 为 16 个 4x4 块,tmp 为与其关联的 DC 暂存区(C 中为 q 数组正前 16 个 int16,
// 即 scratch.dcy),deq 输出量化直流(scratch.quantDc)。
// 流程:tmp 先做 4x4 Hadamard,量化(舍入因子 0x20000,恰为 2^18,负系数互补舍入
// 退化为不加速),再做 Hadamard 反变换;块 DC 的反量化乘子取 qdat[1]>>2 ——
// C 注释说明 qdat[1] 低 2 位恒为 0,且因右移丢弃舍入仅对 qp>=9 有影响(qp 实际范围
// 内无差异),此处按位原样翻译。assert 语句(C 行 6895)不移植。
func quant_luma_dc(q []quantT, tmp []int16, deq []int16, qdat []uint16) {
	hadamar4_2d(tmp)
	quant_dc(tmp, deq, int16(qdat[0]), 16, 0x20000)
	hadamar4_2d(tmp)
	dequant_dc(q, tmp, int(qdat[1])>>2, 16)
}

// quant_chroma_dc 量化色度直流块(对应 C h264e_quant_chroma_dc,行 6900-6909)。
// q 为 2x2 个 4x4 块,tmp 为关联 DC 区(C 中为 q 数组正前 16 个 int16,即
// scratch.dcu 或 scratch.dcv),deq 输出量化直流(scratch.quantDcU/V)。
// 色度 DC 的量化乘子为 qdat[0]<<1 截断 int16(补偿 2x2 尺寸差),舍入因子 0xAAAA;
// 反量化乘子取 qdat[1]>>1。返回 1 表示存在非零直流(CBP 需要 u_dc/v_dc 位),
// 0 表示全零。assert 语句(C 行 6906)不移植。
func quant_chroma_dc(q []quantT, tmp []int16, deq []int16, qdat []uint16) int {
	hadamar2_2d(tmp)
	quant_dc(tmp, deq, int16(int(qdat[0])<<1), 4, 0xAAAA)
	hadamar2_2d(tmp)
	dequant_dc(q, tmp, int(qdat[1])>>1, 4)
	if tmp[0]|tmp[1]|tmp[2]|tmp[3] != 0 {
		return 1
	}
	return 0
}

// FwdTransformResidual4x42 计算 inp 与 pred 之差的 4x4 整数正变换,结果写入 out
// (对应 C FwdTransformResidual4x42,行 6930-6979,TRANSPOSE_BLOCK=1 分支)。
// inp 为帧/缓存平面切片(行距 inpStride),pred 为 16 字节行距的宏块预测器。
// TRANSFORM 宏(行 6919-6928)在两处内联展开:先对列做一维变换写入 tmp
// (步长 1),再对 tmp 行做一维变换写入 out(步长 4),输出为转置布局。
func FwdTransformResidual4x42(inp []uint8, pred []uint8, inpStride int, out []int16) {
	var tmp [16]int16
	// 各行只校验一次边界，保证列变换的像素读取位于同一 4×4 块。
	in0, in1 := inp[:4], inp[inpStride:][:4]
	in2, in3 := inp[2*inpStride:][:4], inp[3*inpStride:][:4]
	p0, p1, p2, p3 := pred[:4], pred[16:20], pred[32:36], pred[48:52]
	_ = out[15]
	if [4]byte(in0) == [4]byte(p0) && [4]byte(in1) == [4]byte(p1) && [4]byte(in2) == [4]byte(p2) && [4]byte(in3) == [4]byte(p3) {
		clear(out[:16])
		return
	}
	for i := 0; i < 4; i++ {
		f0 := int(in0[i]) - int(p0[i])
		f1 := int(in1[i]) - int(p1[i])
		f2 := int(in2[i]) - int(p2[i])
		f3 := int(in3[i]) - int(p3[i])
		t0 := f0 + f3
		t1 := f0 - f3
		t2 := f1 + f2
		t3 := f1 - f2
		tmp[i*4+0] = int16(t0 + t2)
		tmp[i*4+1] = int16(t1*2 + t3)
		tmp[i*4+2] = int16(t0 - t2)
		tmp[i*4+3] = int16(t1 - t3*2)
	}
	// 变换行:步长 4,写回 out 的转置位置
	for i := 0; i < 4; i++ {
		d0 := int(tmp[i+0])
		d1 := int(tmp[i+4])
		d2 := int(tmp[i+8])
		d3 := int(tmp[i+12])
		t0 := d0 + d3
		t1 := d0 - d3
		t2 := d1 + d2
		t3 := d1 - d2
		out[i+0] = int16(t0 + t2)
		out[i+4] = int16(t1*2 + t3)
		out[i+8] = int16(t0 - t2)
		out[i+12] = int16(t1 - t3*2)
	}
}

// TransformResidual4x4 就地对 16 个系数做 4x4 整数正变换的第二级(核心变换)
// (对应 C TransformResidual4x4,行 6981-7034,TRANSPOSE_BLOCK=1 分支)。
// 输入为 FwdTransformResidual4x42 的转置布局输出,行变换按列读取
// (pSrc[(i>>2)+k*4])以还原行序;列变换带 (h+32)>>6 的归一化移位。
func TransformResidual4x4(pSrc []int16) {
	arr := (*[16]int16)(unsafe.Pointer(unsafe.SliceData(pSrc)))
	// 两遍变换融合：第一遍按行处理转置输入（pSrc[4r..4r+3]），每行 4 个
	// 中间结果全部保留在寄存器（原 16 格 tmp 数组的 16 写 + 16 读消除）；
	// 第二遍按分量序号 i 组合各行同位置中间量，原位写回并带 (x+32)>>6。
	// 行变换蝶形：e0..e3 与列变换蝶形 g0..g3 同构，(h+32)>>6 仅在末级。
	// 行变换蝶形：原实现按转置输入读 pSrc[(i>>2)+k*4]（i>>2 = 行号 r），
	// 即第 r 行输入为 pSrc[r], pSrc[r+4], pSrc[r+8], pSrc[r+12]，输出按
	// 位置 0..3 对应原 tmp[4r..4r+3]。
	a0, b0, c0, d0 := rowPass(int(arr[0]), int(arr[4]), int(arr[8]), int(arr[12]))
	a1, b1, c1, d1 := rowPass(int(arr[1]), int(arr[5]), int(arr[9]), int(arr[13]))
	a2, b2, c2, d2 := rowPass(int(arr[2]), int(arr[6]), int(arr[10]), int(arr[14]))
	a3, b3, c3, d3 := rowPass(int(arr[3]), int(arr[7]), int(arr[11]), int(arr[15]))
	g0_0 := a0 + a2
	g1_0 := a0 - a2
	g2_0 := (a1 >> 1) - a3
	g3_0 := a1 + (a3 >> 1)
	arr[0] = int16((g0_0 + g3_0 + 32) >> 6)
	arr[4] = int16((g1_0 + g2_0 + 32) >> 6)
	arr[8] = int16((g1_0 - g2_0 + 32) >> 6)
	arr[12] = int16((g0_0 - g3_0 + 32) >> 6)
	g0_1 := b0 + b2
	g1_1 := b0 - b2
	g2_1 := (b1 >> 1) - b3
	g3_1 := b1 + (b3 >> 1)
	arr[1] = int16((g0_1 + g3_1 + 32) >> 6)
	arr[5] = int16((g1_1 + g2_1 + 32) >> 6)
	arr[9] = int16((g1_1 - g2_1 + 32) >> 6)
	arr[13] = int16((g0_1 - g3_1 + 32) >> 6)
	g0_2 := c0 + c2
	g1_2 := c0 - c2
	g2_2 := (c1 >> 1) - c3
	g3_2 := c1 + (c3 >> 1)
	arr[2] = int16((g0_2 + g3_2 + 32) >> 6)
	arr[6] = int16((g1_2 + g2_2 + 32) >> 6)
	arr[10] = int16((g1_2 - g2_2 + 32) >> 6)
	arr[14] = int16((g0_2 - g3_2 + 32) >> 6)
	g0_3 := d0 + d2
	g1_3 := d0 - d2
	g2_3 := (d1 >> 1) - d3
	g3_3 := d1 + (d3 >> 1)
	arr[3] = int16((g0_3 + g3_3 + 32) >> 6)
	arr[7] = int16((g1_3 + g2_3 + 32) >> 6)
	arr[11] = int16((g1_3 - g2_3 + 32) >> 6)
	arr[15] = int16((g0_3 - g3_3 + 32) >> 6)
}

// rowPass 一维整数变换蝶形（原行变换体）：输入 4 个系数，返回 4 个中间量。
// 返回值按原实现 tmp 的 int16 存储截断回绕，保证溢出时位结果一致。
func rowPass(d0, d1, d2, d3 int) (int, int, int, int) {
	e0 := d0 + d2
	e1 := d0 - d2
	e2 := (d1 >> 1) - d3
	e3 := d1 + (d3 >> 1)
	return int(int16(e0 + e3)), int(int16(e1 + e2)), int(int16(e1 - e2)), int(int16(e0 - e3))
}

// isZeroScalar 判断 dat[i0:16] 是否全部落在零系数判定的死区内(对应 C is_zero,行 7036-7047)。
// 判据 |dat[i]| <= thr[i&7](thr 为 8 元素循环的阈值表);C 以无符号比较
// (unsigned)(dat[i]+thr) > (unsigned)2*thr 实现等价判定,Go 按 32 位无符号
// 截断后比较,保持逐位一致。
func isZeroScalar(dat []int16, i0 int, thr []uint16) bool {
	for i := i0; i < 16; i++ {
		t := int(thr[i&7])
		if uint32(int(dat[i])+t) > uint32(2*t) {
			return false
		}
	}
	return true
}

// is_zero4 判断 2x2 分布的 4 个 4x4 块(索引 0、1、4、5)是否可整体置零
// (对应 C is_zero4,行 7049-7055)。q 传入 8x8 块组的起始切片。
func is_zero4(q []quantT, i0 int, thr []uint16) bool {
	return is_zero(q[0].dq[:], i0, thr) &&
		is_zero(q[1].dq[:], i0, thr) &&
		is_zero(q[4].dq[:], i0, thr) &&
		is_zero(q[5].dq[:], i0, thr)
}

// zero_smallq 在低码率时试探整体置零若干 4x4 块,返回候选块位掩码 zmask
// (对应 C zero_smallq,行 7057-7079)。仅帧间与色度模式启用;阈值区分别位于
// qdat[offsThr1Off] 与 qdat[offsThr2Off](每通道 8 个,循环取用)。帧间模式
// 进一步按 8x8 块组(起始块 0/2/8/10,位段 0x33 系列)做第二级判定:
// 仅当组内尚无任何候选块时才允许整组置零,降低纹理丢失风险。
func zero_smallq(q []quantT, mode int, qdat []uint16) int {
	zmask := 0
	i0 := mode & 1
	n := mode >> 1
	if mode == qdqModeInter || mode == qdqModeChroma {
		thr1 := qdat[offsThr1Off:]
		if zero, ok := tryZeroQuantBlocks(q, n*n, thr1, i0); ok {
			zmask = zero
		} else {
			for i := 0; i < n*n; i++ {
				if is_zero(q[i].dq[:], i0, thr1) {
					zmask |= 1 << uint(i)
				}
			}
		}
		if mode == qdqModeInter {
			thr2 := qdat[offsThr2Off:]
			if ^zmask&0x0033 != 0 && is_zero4(q[0:], i0, thr2) {
				zmask |= 0x33
			}
			if ^zmask&0x00CC != 0 && is_zero4(q[2:], i0, thr2) {
				zmask |= 0x33 << 2
			}
			if ^zmask&0x3300 != 0 && is_zero4(q[8:], i0, thr2) {
				zmask |= 0x33 << 8
			}
			if ^zmask&0xCC00 != 0 && is_zero4(q[10:], i0, thr2) {
				zmask |= 0x33 << 10
			}
		}
	}
	return zmask
}

// quantize 按码控下发的乘子对块阵列做量化+反量化,返回非零块的位掩码
// (对应 C quantize,行 7081-7142,UNZIGSAG_IN_QUANT=0 分支)。
// 入参 zmask 为 zero_smallq 的候选掩码,命中位对应的块直接整体清零;
// 其余块逐系数计算 v = (dq*乘子 + round) >> 16:乘子对取自
// qdat[idx2quant[i]]/qdat[idx2quant[i]+1](0/2/4 对应 Y 基准及色度偏移,
// 调用方以 qdat 子切片切换通道),舍入因子取 qdat[offsRndInter],负系数用
// 0xFFFF-round 互补舍入;量化值截断存 qv,同时乘反量化乘子写回 dq 供重建。
// 末处理的块位于返回掩码的最低位(循环内左移累积)。
func quantize(q []quantT, mode int, qdat []uint16, zmask int) int {
	if mask, ok := tryQuantizeBlocks(q, mode, qdat, zmask); ok {
		return mask
	}
	return quantizeScalar(q, mode, qdat, zmask)
}

// quantizeScalar 对缺少 AVX2 的构建执行原始整数运算。
// idx2quant 逐位置取 0/2/4，量化/反量化乘子按系数位置在 3 组预读常量间切换，
// 避免循环内的 qdat 重复切片寻址。
func quantizeScalar(q []quantT, mode int, qdat []uint16, zmask int) int {
	i0 := mode & 1
	n := mode >> 1
	nzBlockMask := 0
	roundBase := int(qdat[offsRndInter])
	// idx2quant 的三种取值对应的量化/反量化乘子（偶数下标，块内逐位置切换）。
	qm0, qd0 := int(qdat[0]), int(qdat[1])
	qm2, qd2 := int(qdat[2]), int(qdat[3])
	qm4, qd4 := int(qdat[4]), int(qdat[5])
	for qi := 0; qi < n*n; qi++ {
		nzMask := 0
		block := &q[qi]
		if zmask&1 != 0 {
			clear(block.qv[:])
		} else {
			for i := i0; i < 16; i++ {
				var qm, qd int
				switch idx2quant[i] {
				case 2:
					qm, qd = qm2, qd2
				case 4:
					qm, qd = qm4, qd4
				default:
					qm, qd = qm0, qd0
				}
				value := int(block.dq[i])
				round := roundBase
				if value < 0 {
					round = 0xFFFF - round
				}
				v := (value*qm + round) >> 16
				if v != 0 {
					nzMask |= 1 << uint(i)
				}
				block.qv[i] = int16(v)
				block.dq[i] = int16(v * qd)
			}
		}
		zmask >>= 1
		nzBlockMask <<= 1
		if nzMask != 0 {
			nzBlockMask |= 1
		}
	}
	return nzBlockMask
}

// transform 对宏块内 n×n 个 4x4 块计算残差正变换,结果写入各块的 dq
// (对应 C transform,行 7144-7162)。inp 为平面切片(行距 inpStride),
// pred 为 16 字节行距的预测器,二者均从块阵列左上角开始。
// C 的指针推进(inp += 4*(inp_stride-ccol) 等)等价于行距 4*inpStride、
// 列距 4 的双循环,此处直接以行列索引表达。
// 16×16 亮度块可由向量内核一次写出全部系数。
func transform(inp []uint8, pred []uint8, inpStride int, mode int, q []quantT) {
	crow := mode >> 1
	if crow == 2 && tryTransformChroma(inp, pred, inpStride, q) {
		return
	}
	if crow == 4 && tryTransformMacroblock(inp, pred, inpStride, q) {
		return
	}
	ccol := crow
	qi := 0
	for row := 0; row < crow; row++ {
		for col := 0; col < ccol; col++ {
			FwdTransformResidual4x42(inp[row*4*inpStride+col*4:], pred[row*4*16+col*4:], inpStride, q[qi].dq[:])
			qi++
		}
	}
}

// transform_sub_quant_dequant 变换-量化-反量化一条流水:残差正变换、可选的
// DC 抽取、零块试探与量化,返回非零 4x4 块掩码
// (对应 C h264e_transform_sub_quant_dequant,行 7164-7181)。
// dc 参数承接 C 的 `((int16_t*)q) - 16` 指针技巧:Intra16x16 模式传
// scratch.dcy[:],色度模式传 scratch.dcu[:]/dcv[:],Intra4x4 模式不使用
// (mode&1 == 0,可传 nil)。qdat 按 C 调用约定传 rc.qdat[0](亮度)或
// rc.qdat[1](色度)。
func transform_sub_quant_dequant(inp []uint8, pred []uint8, inpStride int, mode int, q []quantT, dc []int16, qdat []uint16) int {
	transform(inp, pred, inpStride, mode, q)
	if mode&1 != 0 { // QDQ_MODE_INTRA_16 || QDQ_MODE_CHROMA:抽取各块 DC 备作直流变换输入
		cloop := (mode >> 1) * (mode >> 1)
		for i := 0; i < cloop; i++ {
			dc[i] = q[i].dq[0]
		}
	}
	zmask := zero_smallq(q, mode, qdat)
	return quantize(q, mode, qdat, zmask)
}

// transform_add 将量化残差经核心逆变换后叠加到预测器,得到重建像素;掩码
// 位为 0 的块直接拷贝预测器(跳运行)(对应 C h264e_transform_add,行 7183-7226)。
// out 为重建平面切片(行距 outStride),pred 为 16 字节行距的预测器,side 为
// 4x4 块阵列边长。mask 按位与 C 一致:待处理块对齐 int32 符号位,循环中逐位
// 左移,当前位为 1 时 mask 为负、需叠加残差,为 0 时仅拷贝。clip_byte
// (行 6802-6812)在此内联展开,叠加结果裁剪到 [0,255]。
// C 的对齐断言(行 7188-7190)由切片索引天然保证,不移植。
// 整个宏块或行带没有残差时直接拷贝预测像素。
func transform_add(out []uint8, outStride int, pred []uint8, q []quantT, side int, mask int32) {
	if side == 4 && uint32(mask)>>16 == 0 {
		copy16x16(out, outStride, pred, 16)
		return
	}
	qi := 0
	for row := 0; row < side; row++ {
		if side == 4 && uint32(mask)>>28 == 0 {
			for j := 4 * row; j < 4*row+4; j++ {
				o, p := j*outStride, j*16
				copy(out[o:o+16], pred[p:p+16])
			}
			qi += 4
			mask <<= 4
			continue
		}
		for col := 0; col < side; col++ {
			if mask >= 0 {
				// 拷贝 4x4
				for j := 0; j < 4; j++ {
					o := (row*4+j)*outStride + col*4
					p := (row*4+j)*16 + col*4
					copy(out[o:o+4], pred[p:p+4])
				}
			} else {
				TransformResidual4x4(q[qi].dq[:])
				// 残差叠加：pred 行距 16、out 行距 outStride 固定，
				// 提出行切片并按分量展开，消除内层 2×4 循环的
				// 行基址乘法与逐像素索引重算。
				pj := row*4*16 + col*4
				oj := row*4*outStride + col*4
				dq := &q[qi].dq
				pb := unsafe.Pointer(unsafe.SliceData(pred))
				ob := unsafe.Pointer(unsafe.SliceData(out))
				for j := 0; j < 4; j++ {
					prow := unsafe.Add(pb, pj+j*16)
					orow := unsafe.Add(ob, oj+j*outStride)
					v0 := min(max(int(dq[j*4+0])+int(*(*uint8)(unsafe.Add(prow, 0))), 0), 255)
					v1 := min(max(int(dq[j*4+1])+int(*(*uint8)(unsafe.Add(prow, 1))), 0), 255)
					v2 := min(max(int(dq[j*4+2])+int(*(*uint8)(unsafe.Add(prow, 2))), 0), 255)
					v3 := min(max(int(dq[j*4+3])+int(*(*uint8)(unsafe.Add(prow, 3))), 0), 255)
					*(*uint8)(unsafe.Add(orow, 0)) = uint8(v0)
					*(*uint8)(unsafe.Add(orow, 1)) = uint8(v1)
					*(*uint8)(unsafe.Add(orow, 2)) = uint8(v2)
					*(*uint8)(unsafe.Add(orow, 3)) = uint8(v3)
				}
			}
			mask <<= 1
			qi++
		}
	}
}
