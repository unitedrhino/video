package h264enc

import (
	"math/bits"
	"unsafe"
)

// intra.go 帧内预测与帧内模式决策,对应 minih264e.h PLAIN_C 段 6162-6507 与 9514-9693。
//
// 主要模块划分:
//   - intraLd32/intraSt32         小端 uint32 打包/展开原语(替代 C 的 *(uint32_t*) 访问)
//   - intraPredictDc              邻域 DC 预测原语(对应 intra_predict_dc)
//   - intraPredict16x16           亮度 16x16 预测(对应 h264e_intra_predict_16x16)
//   - intraPredictChroma          色度 8x8x2 预测(对应 h264e_intra_predict_chroma)
//   - pixSad4                     4x4 块逐字节 SAD(对应 pix_sad_4)
//   - intraPredictChoose4x4       4x4 预测模式选择核心(对应 h264e_intra_choose_4x4)
//   - intraChoose4x4              宏块级 4x4 模式决策(对应 intra_choose_4x4)
//   - intraEstimate16x16          16x16 模式启发式估计(对应 intra_estimate_16x16)
//   - intraChoose16x16            宏块级 16x16 模式决策(对应 intra_choose_16x16)
//   - rc lambda 表                lambdaQ4/lambdaI4Q4/lambdaI16Q4/skipThrI4x4
//                                 (归属 rc 模块,暂置本文件,见文末说明)
//
// C 中对 NULL 邻块指针的判断(IS_NULL(p) 即 p < 32)在 Go 中以 nil 切片表达;
// C 里"NULL+4 仍满足 IS_NULL"的写法翻译为:仅当切片非 nil 时才 reslice 出子视图。

// intraLd32 从 b 的 off 处按小端读取 4 字节打包为 uint32,
// 等价 C 的 *(const uint32_t*)&b[off](x86/ARM 小端布局)。
func intraLd32(b []uint8, off int) uint32 {
	// 小端平台一次 32 位加载；调用方保证 off..off+3 位于块/边界缓冲内。
	return *(*uint32)(unsafe.Add(unsafe.Pointer(unsafe.SliceData(b)), off))
}

// intraSt32 将 v 按小端写入 b 的 off 处 4 字节,
// 等价 C 的 *(uint32_t*)&b[off] = v。
func intraSt32(b []uint8, off int, v uint32) {
	// 小端平台一次 32 位写，避免四次字节拆写与重复边界检查。
	*(*uint32)(unsafe.Add(unsafe.Pointer(unsafe.SliceData(b)), off)) = v
}

// intraLd64 从 b 的 off 处按小端读取 8 字节打包为 uint64,
// 调用方保证 off..off+7 位于缓冲内。
func intraLd64(b []uint8, off int) uint64 {
	return *(*uint64)(unsafe.Add(unsafe.Pointer(unsafe.SliceData(b)), off))
}

// intraSt64 将 v 按小端写入 b 的 off 处 8 字节。
func intraSt64(b []uint8, off int, v uint64) {
	*(*uint64)(unsafe.Add(unsafe.Pointer(unsafe.SliceData(b)), off)) = v
}

// intraPredictDc 计算 DC 预测值并按字节复制成 uint32(对应 C intra_predict_dc,行 6162-6188)。
//
// left/top 为邻像素视图(len ≥ side),nil 表示该侧不可用;
// logSide 为块边长以 2 为底的对数(4x4 块传 2,16x16 块传 4)。
// 分支依据:round 累计已参与求和的侧数(side>>1 每侧),
// 两邻可用时 round==side,结果先 >>1 再 >>logSide(即除以 2*side);
// 单邻可用时只 >>logSide(除以 side);两侧全无时直接取 128。
func intraPredictDc(left []uint8, top []uint8, logSide int) uint32 {
	dc := uint32(0)
	side := uint32(1) << uint(logSide)
	round := uint32(0)
	// C 的 do-while(left):先处理 left(可为 nil),再把 left 换成 top、top 置 NULL
	cur, next := left, top
	for {
		if cur != nil {
			cloop := int(side)
			round += side >> 1
			// C 内层 do-while(cloop -= 4):side 恒为 4 的倍数(4 或 16)
			for {
				dc += uint32(cur[0]) + uint32(cur[1]) + uint32(cur[2]) + uint32(cur[3])
				cur = cur[4:]
				cloop -= 4
				if cloop == 0 {
					break
				}
			}
		}
		cur, next = next, nil
		if cur == nil {
			break
		}
	}
	dc += round
	if round == side {
		dc >>= 1
	}
	dc >>= uint(logSide)
	if round == 0 {
		dc = 128
	}
	return dc * 0x01010101
}

// intraPredict16x16 按指定模式生成 16x16 亮度预测块(对应 C h264e_intra_predict_16x16,行 6214-6251)。
//
// predict 为 256 字节输出缓冲(16x16 紧凑布局);left/top 为邻像素,不可用侧传 nil;
// mode:0 垂直(复制上邻行)、1 水平(复制左邻列)、2 DC。
// mode=0/1 时调用契约保证对应侧非 nil(由模式有效性表 modeI16x16Valid 保证)。
// 相同 32 位模式值的 16 行写出按行展开(编译器可向量化),垂直模式额外
// 用 64 位写对(两行 8 字节相同仅当 t0==t1==t2==t3,即垂直/DC)合并相邻行。
func intraPredict16x16(predict []uint8, left []uint8, top []uint8, mode int) {
	if mode != 1 {
		var t0, t1, t2, t3 uint32
		if mode < 1 { // mode == 0:垂直,整块按上邻 16 字节展开
			t0 = intraLd32(top, 0)
			t1 = intraLd32(top, 4)
			t2 = intraLd32(top, 8)
			t3 = intraLd32(top, 12)
		} else { // mode == 2:DC,左右两邻各 16 像素求平均
			t0 = intraPredictDc(left, top, 4)
			t1, t2, t3 = t0, t0, t0
		}
		for r := 0; r < 16; r++ {
			intraSt32(predict, r*16, t0)
			intraSt32(predict, r*16+4, t1)
			intraSt32(predict, r*16+8, t2)
			intraSt32(predict, r*16+12, t3)
		}
	} else { // mode == 1:水平,每行复制左邻对应像素
		for r := 0; r < 16; r++ {
			val := uint32(left[r]) * 0x01010101
			off := r * 16
			intraSt32(predict, off, val)
			intraSt32(predict, off+4, val)
			intraSt32(predict, off+8, val)
			intraSt32(predict, off+12, val)
		}
	}
}

// intraPredictChroma 生成色度预测(U 与 V 并排存放:每行前 8 字节为 U、后 8 字节为 V,
// 共 16 字节宽 ×8 行 = 128 字节;对应 C h264e_intra_predict_chroma,行 6253-6318)。
//
// left/top 为色度邻像素(U 左 8 字节 + V 左 8 字节连续存放),不可用传 nil;
// mode:0 垂直、1 水平、2 DC。
func intraPredictChroma(predict []uint8, left []uint8, top []uint8, mode int) {
	if mode < 1 { // mode == 0:垂直,整块按上邻 16 字节(U8+V8)展开
		t0 := intraLd32(top, 0)
		t1 := intraLd32(top, 4)
		t2 := intraLd32(top, 8)
		t3 := intraLd32(top, 12)
		for r := 0; r < 8; r++ {
			off := r * 16
			intraSt32(predict, off, t0)
			intraSt32(predict, off+4, t1)
			intraSt32(predict, off+8, t2)
			intraSt32(predict, off+12, t3)
		}
	} else if mode == 1 { // mode == 1:水平,行 r 的 U 部分 = left[r]、V 部分 = left[8+r]
		for r := 0; r < 8; r++ {
			u := uint32(left[r]) * 0x01010101
			v := uint32(left[8+r]) * 0x01010101
			off := r * 16
			intraSt32(predict, off, u)
			intraSt32(predict, off+4, u)
			intraSt32(predict, off+8, v)
			intraSt32(predict, off+12, v)
		}
	} else { // mode == 2:DC,按 4x4 子块分别求值
		// C 版以 uint32_t* d 遍历 predict(共 32 个 uint32);
		// 先算第 0 行与第 4 行(= 4x4 子块的顶行),再逐行向下复制传播。
		// C 的 d 为 uint32 下标(步进 4 字节),Go 侧用字节偏移 db = 4*d 表达
		db := 0
		for cc := 0; cc < 2; cc++ {
			// C 中 intra_predict_dc(left+4, top+4, ...) 即使 left/top 为 NULL,
			// NULL+4 仍满足 IS_NULL;Go 用"仅非 nil 才 reslice"等价表达
			var lp4, tp4 []uint8
			if left != nil {
				lp4 = left[4:]
			}
			if top != nil {
				tp4 = top[4:]
			}
			dc := intraPredictDc(left, top, 2)
			intraSt32(predict, db, dc)
			intraSt32(predict, db+4, dc)
			intraSt32(predict, db+64, dc)
			intraSt32(predict, db+68, intraPredictDc(lp4, tp4, 2))
			if top != nil { // 右上子块只用上邻
				intraSt32(predict, db+4, intraPredictDc(nil, tp4, 2))
			}
			if left != nil { // 左下子块只用左邻
				intraSt32(predict, db+64, intraPredictDc(nil, lp4, 2))
			}
			db += 8
			if left != nil {
				left = left[8:] // 切到 V 的邻像素
			}
			if top != nil {
				top = top[8:]
			}
		}
		// 行 0 向下复制填行 1..3,行 4 向下复制填行 5..7(每次 12 个 uint32 = 3 行)
		for cc := 0; cc < 2; cc++ {
			for i := 0; i < 12; i++ {
				intraSt32(predict, db, intraLd32(predict, db-16))
				db += 4
			}
			db += 16
		}
	}
}

// pixSad4 计算 4x4 块的逐字节绝对差之和(对应 C pix_sad_4,行 6320-6353)。
// r0..r3/x0..x3 为小端打包的 4 行像素(每行 4 字节)。
func pixSad4(r0 uint32, r1 uint32, r2 uint32, r3 uint32, x0 uint32, x1 uint32, x2 uint32, x3 uint32) int {
	// 像素差范围为 −255..255，算术右移产生符号掩码，16 项之和不会溢出 int32。
	var sad int32
	d0 := int32(uint8(r0>>0)) - int32(uint8(x0>>0))
	sad += (d0 ^ (d0 >> 31)) - (d0 >> 31)
	d1 := int32(uint8(r0>>8)) - int32(uint8(x0>>8))
	sad += (d1 ^ (d1 >> 31)) - (d1 >> 31)
	d2 := int32(uint8(r0>>16)) - int32(uint8(x0>>16))
	sad += (d2 ^ (d2 >> 31)) - (d2 >> 31)
	d3 := int32(uint8(r0>>24)) - int32(uint8(x0>>24))
	sad += (d3 ^ (d3 >> 31)) - (d3 >> 31)
	d4 := int32(uint8(r1>>0)) - int32(uint8(x1>>0))
	sad += (d4 ^ (d4 >> 31)) - (d4 >> 31)
	d5 := int32(uint8(r1>>8)) - int32(uint8(x1>>8))
	sad += (d5 ^ (d5 >> 31)) - (d5 >> 31)
	d6 := int32(uint8(r1>>16)) - int32(uint8(x1>>16))
	sad += (d6 ^ (d6 >> 31)) - (d6 >> 31)
	d7 := int32(uint8(r1>>24)) - int32(uint8(x1>>24))
	sad += (d7 ^ (d7 >> 31)) - (d7 >> 31)
	d8 := int32(uint8(r2>>0)) - int32(uint8(x2>>0))
	sad += (d8 ^ (d8 >> 31)) - (d8 >> 31)
	d9 := int32(uint8(r2>>8)) - int32(uint8(x2>>8))
	sad += (d9 ^ (d9 >> 31)) - (d9 >> 31)
	d10 := int32(uint8(r2>>16)) - int32(uint8(x2>>16))
	sad += (d10 ^ (d10 >> 31)) - (d10 >> 31)
	d11 := int32(uint8(r2>>24)) - int32(uint8(x2>>24))
	sad += (d11 ^ (d11 >> 31)) - (d11 >> 31)
	d12 := int32(uint8(r3>>0)) - int32(uint8(x3>>0))
	sad += (d12 ^ (d12 >> 31)) - (d12 >> 31)
	d13 := int32(uint8(r3>>8)) - int32(uint8(x3>>8))
	sad += (d13 ^ (d13 >> 31)) - (d13 >> 31)
	d14 := int32(uint8(r3>>16)) - int32(uint8(x3>>16))
	sad += (d14 ^ (d14 >> 31)) - (d14 >> 31)
	d15 := int32(uint8(r3>>24)) - int32(uint8(x3>>24))
	sad += (d15 ^ (d15 >> 31)) - (d15 >> 31)
	return int(sad)
}

// intraPredictChoose4x4 遍历 9 种帧内 4x4 预测模式,
// 以 SAD + 模式偏离惩罚选最优,并把最优预测写入 blockpred
// (对应 C h264e_intra_choose_4x4,行 6355-6507)。
//
// blockin/blockpred 为 4x4 块在宏块缓冲(跨距 16)中的视图,从块首字节开始;
// avail 为邻块可用性标志(availT/availL/availTL/availTR);
// edge 为邻像素缓冲,e 为 C edge 指针等价下标,宏对照:
//
//	UL = edge[e-1],U0 = edge[e],T1 = edge[e+1],U2..U7 = edge[e+2..e+7]
//	L0..L3 = edge[e-2..e-5]
//
// mpred 为预测模式(左右上下文较小者),penalty 为偏离 mpred 的 SAD 惩罚;
// 返回值打包为 bestMode + (bestSad << 4),调用方按 sad&15 / sad>>4 拆分。
//
// 性能说明:邻像素读取在入口一次性打包为局部变量(u0..u7/l1..l5),
// SAD 统一走 intra4x4SadAsm(SSE2 PSADBW 内核,与 pixSad4 逐位一致);
// 右上邻不可用时不再回写 edge 缓冲,改为本地寄存器替换,消除一次
// 32 位读 + 一次 32 位写与内存往返。
func intraPredictChoose4x4(blockin []uint8, blockpred []uint8, avail int, edge []uint8, e int, mpred int, penalty int) int {
	// edge 固定邻像素在函数入口一次性打包为 dword(闭包展开消除 9 模式循环
	// 内的重复加载与移位;u1..u7 对应 edge[e+1..e+7],l1..l5 对应 edge[e-1..e-5])
	eu0 := uint32(edge[e])
	u1 := uint32(edge[e+1])
	u2 := uint32(edge[e+2])
	u3 := uint32(edge[e+3])
	u4 := uint32(edge[e+4])
	u5 := uint32(edge[e+5])
	u6 := uint32(edge[e+6])
	u7 := uint32(edge[e+7])
	l1 := uint32(edge[e-1])
	l2 := uint32(edge[e-2])
	l3 := uint32(edge[e-3])
	l4 := uint32(edge[e-4])
	l5 := uint32(edge[e-5])
	bestM := 2 // 默认 DC

	var x0, x1, x2, x3 uint32
	bestSad := 0
	// SAD 经 intra4x4SadAsm(SSE2 PSADBW 内核)计算,数值与 pixSad4 逐位一致。

	// DC:作为初始最优(无条件写入 blockpred,不参与 test 比较)
	var dcL, dcT []uint8
	if avail&availL != 0 {
		dcL = edge[e-5:] // &L3
	}
	if avail&availT != 0 {
		dcT = edge[e:] // &U0
	}
	x0 = intraPredictDc(dcL, dcT, 2)
	x1, x2, x3 = x0, x0, x0
	bestSad = intra4x4SadAsm(blockin, x0, x1, x2, x3)
	if 2 != mpred {
		bestSad += penalty
	}
	intraSt32(blockpred, 0, x0)
	intraSt32(blockpred, 16, x1)
	intraSt32(blockpred, 32, x2)
	intraSt32(blockpred, 48, x3)

	if avail&availT != 0 {
		// 右上邻不可用时在本地用 U3 顶替 U4..U7(C 原实现借 edge 缓冲
		// 暂存/恢复,此处改为寄存器替换,不再触碰共享 edge 内存)
		if avail&availTR == 0 {
			u4, u5, u6, u7 = u3, u3, u3, u3
		}

		// 模式 0(垂直):U0..U3 原样 4 字节作为每行预测(非单字节广播)
		x0 = intraLd32(edge, e)
		x1, x2, x3 = x0, x0, x0
		{
			sad := intra4x4SadAsm(blockin, x0, x1, x2, x3)
			if 0 != mpred {
				sad += penalty
			}
			if sad < bestSad {
				intraSt32(blockpred, 0, x0)
				intraSt32(blockpred, 16, x1)
				intraSt32(blockpred, 32, x2)
				intraSt32(blockpred, 48, x3)
				bestSad = sad
				bestM = 0
			}
		}
		// 模式 3(右下对角):上邻 + 右上邻 1/4 插值
		x := ((u6+3*u7+2)>>2)<<24 |
			((u5+2*u6+u7+2)>>2)<<16 |
			((u4+2*u5+u6+2)>>2)<<8 |
			((u3 + 2*u4 + u5 + 2) >> 2)
		x3 = x
		x = x<<8 | ((u2 + 2*u3 + u4 + 2) >> 2)
		x2 = x
		x = x<<8 | ((u1 + 2*u2 + u3 + 2) >> 2)
		x1 = x
		x = x<<8 | ((eu0 + 2*u1 + u2 + 2) >> 2)
		x0 = x
		{
			sad := intra4x4SadAsm(blockin, x0, x1, x2, x3)
			if 3 != mpred {
				sad += penalty
			}
			if sad < bestSad {
				intraSt32(blockpred, 0, x0)
				intraSt32(blockpred, 16, x1)
				intraSt32(blockpred, 32, x2)
				intraSt32(blockpred, 48, x3)
				bestSad = sad
				bestM = 3
			}
		}
		// 模式 7(右上对角):上邻 1/2 插值
		x3 = x1
		x1 = x0
		x = ((u4+u5+1)>>1)<<24 |
			((u3+u4+1)>>1)<<16 |
			((u2+u3+1)>>1)<<8 |
			((u1 + u2 + 1) >> 1)
		x2 = x
		x = x<<8 | ((eu0 + u1 + 1) >> 1)
		x0 = x
		{
			sad := intra4x4SadAsm(blockin, x0, x1, x2, x3)
			if 7 != mpred {
				sad += penalty
			}
			if sad < bestSad {
				intraSt32(blockpred, 0, x0)
				intraSt32(blockpred, 16, x1)
				intraSt32(blockpred, 32, x2)
				intraSt32(blockpred, 48, x3)
				bestSad = sad
				bestM = 7
			}
		}
	}

	if avail&availL != 0 {
		x0 = 0x01010101 * l2 // 模式 1(水平):左邻原样
		x1 = 0x01010101 * l3
		x2 = 0x01010101 * l4
		x3 = 0x01010101 * l5
		{
			sad := intra4x4SadAsm(blockin, x0, x1, x2, x3)
			if 1 != mpred {
				sad += penalty
			}
			if sad < bestSad {
				intraSt32(blockpred, 0, x0)
				intraSt32(blockpred, 16, x1)
				intraSt32(blockpred, 32, x2)
				intraSt32(blockpred, 48, x3)
				bestSad = sad
				bestM = 1
			}
		}
		// 模式 8(左下对角):左邻 1/2、1/4 插值
		x := x3
		x = x << 16
		x |= ((l4 + 3*l5 + 2) >> 2) << 8
		x |= (l4 + l5 + 1) >> 1
		x2 = x
		x = x << 16
		x |= ((l3 + 2*l4 + l5 + 2) >> 2) << 8
		x |= (l3 + l4 + 1) >> 1
		x1 = x
		x = x << 16
		x |= ((l2 + 2*l3 + l4 + 2) >> 2) << 8
		x |= (l2 + l3 + 1) >> 1
		x0 = x
		{
			sad := intra4x4SadAsm(blockin, x0, x1, x2, x3)
			if 8 != mpred {
				sad += penalty
			}
			if sad < bestSad {
				intraSt32(blockpred, 0, x0)
				intraSt32(blockpred, 16, x1)
				intraSt32(blockpred, 32, x2)
				intraSt32(blockpred, 48, x3)
				bestSad = sad
				bestM = 8
			}
		}
	}

	if avail&(availT|availL|availTL) == availT|availL|availTL {
		// 模式 4(左上对角)、6(右下对角)、5(右上对角):需左上角像素参与
		x := ((u3+2*u2+u1+2)>>2)<<24 |
			((u2+2*u1+eu0+2)>>2)<<16 |
			((u1+2*eu0+l1+2)>>2)<<8 |
			((eu0 + 2*l1 + l2 + 2) >> 2)
		line0 := x
		x0 = x
		x = x<<8 | ((l1 + 2*l2 + l3 + 2) >> 2)
		x1 = x
		x = x<<8 | ((l2 + 2*l3 + l4 + 2) >> 2)
		x2 = x
		x = x<<8 | ((l3 + 2*l4 + l5 + 2) >> 2)
		x3 = x
		line3 := x
		{
			sad := intra4x4SadAsm(blockin, x0, x1, x2, x3)
			if 4 != mpred {
				sad += penalty
			}
			if sad < bestSad {
				intraSt32(blockpred, 0, x0)
				intraSt32(blockpred, 16, x1)
				intraSt32(blockpred, 32, x2)
				intraSt32(blockpred, 48, x3)
				bestSad = sad
				bestM = 4
			}
		}
		x = x0 << 8
		x |= (l1 + l2 + 1) >> 1
		x0 = x
		x = x << 8
		x |= (line3 >> 16) & 0xff
		x = x << 8
		x |= (l2 + l3 + 1) >> 1
		x1 = x
		x = x << 8
		x |= (line3 >> 8) & 0xff
		x = x << 8
		x |= (l3 + l4 + 1) >> 1
		x2 = x
		x = x << 8
		x |= line3 & 0xff
		x = x << 8
		x |= (l4 + l5 + 1) >> 1
		x3 = x
		{
			sad := intra4x4SadAsm(blockin, x0, x1, x2, x3)
			if 6 != mpred {
				sad += penalty
			}
			if sad < bestSad {
				intraSt32(blockpred, 0, x0)
				intraSt32(blockpred, 16, x1)
				intraSt32(blockpred, 32, x2)
				intraSt32(blockpred, 48, x3)
				bestSad = sad
				bestM = 6
			}
		}
		x1 = line0
		x3 = x1<<8 | (line3>>8)&0xFF
		x = ((u2+u3+1)>>1)<<24 |
			((u1+u2+1)>>1)<<16 |
			((eu0+u1+1)>>1)<<8 |
			((l1 + eu0 + 1) >> 1)
		x0 = x
		x = x<<8 | (line3>>16)&0xFF
		x2 = x
		{
			sad := intra4x4SadAsm(blockin, x0, x1, x2, x3)
			if 5 != mpred {
				sad += penalty
			}
			if sad < bestSad {
				intraSt32(blockpred, 0, x0)
				intraSt32(blockpred, 16, x1)
				intraSt32(blockpred, 32, x2)
				intraSt32(blockpred, 48, x3)
				bestSad = sad
				bestM = 5
			}
		}
	}
	return bestM + (bestSad << 4)
}

// intraChoose4x4 宏块级 Intra 4x4 模式决策:逐 4x4 块选模式、量化,累计总代价,
// 优于当前最优(16x16/帧间)时把宏块类型定为 I4x4 并回写重建缓冲
// (对应 C intra_choose_4x4,行 9520-9630)。
//
// 裁剪说明:原 C 为 SSE/NEON/PLAIN_C 多配置,此处仅复刻 PLAIN_C 语义;
// 上下文数组 enc.i4x4mode 在 C 中按字节访问(int8_t* + 偏移),
// Go 版按 int32 元素的字节移位/掩码读写(元素 0 = 左上下文 4 字节,
// 元素 mb.x+1 = 第 mb.x 列上上下文 4 字节),语义与 C 完全一致。
func intraChoose4x4(enc *encoderT) {
	qp := enc.rc.qp
	cost := int(lambdaI4Q4[qp]) // 4x4 块至少 16 bit + 惩罚的常数项(C 9526)
	nzMask := 0
	avail := mbAvailFlag(enc)
	mbDec := decMb(enc, 0)
	dec := enc.ptest
	penalty := 3 * int(lambdaQ4[qp]) >> 4 // MUL_LAMBDA(3, g_lambda_q4[qp])

	// edge 缓冲:C 为 uint32_t edge_store[12](48 字节),
	// 布局(以 e0 为 C 的 edge 基准下标):
	//   [e0-16..e0-1] 左邻 16 像素 + [e0-1] 左上角(重叠,[e0-1] 最后写入)
	//   [e0..e0+15]   上邻 16 像素,[e0+16..e0+19] 右上 4 像素
	var edgeStore [48]uint8
	const e0 = 3 + 16 + 1
	topOff := 48 + enc.mb.x*32
	tl := unsafe.SliceData(enc.topLine[:])
	es := unsafe.SliceData(edgeStore[:])
	// 左邻 16 像素逆序复制:topLine 前 16 字节按 8 字节读、字节反转后
	// 两次 64 位写(edgeStore[e0-17..e0-10] = 逆序 topLine[8..15],
	// edgeStore[e0-9..e0-2] = 逆序 topLine[0..7]);topLine[0] 是当前块
	// 尚未写入的历史像素(C 按块左边缘 16 字节逐字节复制),这里同样只
	// 复制 [0..15] 16 字节,不读 [16] 及以后(该处可能未初始化)
	tl64 := (*[2]uint64)(unsafe.Pointer(tl))
	es64 := (*[2]uint64)(unsafe.Add(unsafe.Pointer(es), e0-17))
	es64[0] = bits.ReverseBytes64(tl64[1])
	es64[1] = bits.ReverseBytes64(tl64[0])
	edgeStore[e0-1] = enc.topLine[32] // 左上角像素
	// 上邻 16 像素:topLine[topOff..topOff+15] 两次 64 位合并写
	tp := (*[2]uint64)(unsafe.Add(unsafe.Pointer(tl), uintptr(topOff)))
	ep := (*[2]uint64)(unsafe.Add(unsafe.Pointer(es), e0))
	ep[0] = tp[0]
	ep[1] = tp[1]
	// 右上 4 像素:最后列无右邻 MB 时 C 为分配尾外 UB 读(值被可用位门控
	// 不参与决策),此处写 0;否则取 topLine[topOff+32] 处 4 字节
	if enc.mb.x+1 < enc.frame.nmbx {
		intraSt32(edgeStore[:], e0+16, intraLd32(enc.topLine, topOff+32))
	} else {
		intraSt32(edgeStore[:], e0+16, 0)
	}

	for n := 0; n < 16; n++ {
		r := n >> 2
		c := n & 3
		bav := int(block2avail[n])
		// 每块的 edge 视图随行列偏移(右/下块复用已重建的邻像素)
		eb := e0 + 4*c - 4*r

		// block2avail 低 4 位掩掉帧级不可用方向,高 4 位为块内强制可用方向
		a := avail & bav
		a |= bav >> 4

		// TL 替换:块级掩码缺 TL 但帧级有对应邻(首行看上邻、其余看左邻)时补 TL
		if bav&availTL == 0 {
			if (n <= 3 && avail&availT != 0) || (n > 3 && avail&availL != 0) {
				a |= availTL
			}
		}
		if n < 3 && avail&availT != 0 {
			a |= availTR
		}

		bi := (c + r*16) * 4

		// 预测模式 = 左/上上下文中较小者;负值(未初始化)按 DC(2)处理
		cl := int8(enc.i4x4mode[0] >> uint(8*r))
		ct := int8(enc.i4x4mode[enc.mb.x+1] >> uint(8*c))
		mpred := int(cl)
		if int(ct) < mpred {
			mpred = int(ct)
		}
		if mpred < 0 {
			mpred = 2
		}

		sad := intraPredictChoose4x4(enc.scratch.mbPixInp[bi:], dec[bi:], a, edgeStore[:], eb, mpred, penalty)
		mode := sad & 15
		sad >>= 4
		enc.mb.i4x4Actual[n] = int8(mode)

		// 写回左右上下文(*ctx_l = *ctx_t = mode,按字节写入 int32 元素)
		enc.i4x4mode[0] = enc.i4x4mode[0]&^(int32(0xFF)<<uint(8*r)) | int32(uint8(mode))<<uint(8*r)
		enc.i4x4mode[enc.mb.x+1] = enc.i4x4mode[enc.mb.x+1]&^(int32(0xFF)<<uint(8*c)) | int32(uint8(mode))<<uint(8*c)

		// 码流里的差分模式:与预测相同记 -1,大于预测则减 1
		if mode == mpred {
			mode = -1
		} else if mode > mpred {
			mode--
		}
		enc.mb.i4x4Mode[n] = int8(mode)

		nzMask <<= 1
		if sad > int(skipThrI4x4[qp]) {
			// SAD 低于阈值时跳过变换以提速(全 I 帧仅 ~2% 损失)
			nzMask |= transform_sub_quant_dequant(enc.scratch.mbPixInp[bi:], dec[bi:], 16, qdqModeIntra4,
				enc.scratch.qy[n:n+1], nil, enc.rc.qdat[0][:])
			if nzMask&1 != 0 {
				transform_add(dec[bi:], 16, dec[bi:], enc.scratch.qy[n:n+1], 1, ^int32(0))
			}
		} else {
			enc.scratch.qy[n] = quantT{}
		}

		cost += sad

		// 用重建后的块右/下边缘更新 edge,供后续块使用(C 9617-9620);
		// 三列像素源跨距 16 不连续、[eb+3] 由上一行块的行 3 dword 写维护,
		// 不能合并为连续 64 位写,保持与 C 相同的 4 次拆散写
		edgeStore[eb+2] = dec[bi+3]
		edgeStore[eb+1] = dec[bi+3+16]
		edgeStore[eb+0] = dec[bi+3+16*2]
		intraSt32(edgeStore[:], eb-4, intraLd32(dec, bi+16*3))
	}
	enc.scratch.nzMask = uint16(nzMask)

	if cost < enc.mb.cost {
		enc.mb.cost = cost
		enc.mb.typ = 5                               // intra 4x4
		copy16x16(mbDec, enc.dec.Stride[0], dec, 16) // 回写重建参考
	}
}

// intraEstimate16x16 依据宏块梯度方向启发式选择 16x16 预测模式
// (对应 C intra_estimate_16x16,行 9635-9655)。
//
// p 为 16x16 宏块(s 为跨距,通常 16),avail 决定哪些模式合法
// (modeI16x16Valid 以 avail&(T|L|TL) 为索引,位 0 = 垂直合法、位 1 = 水平合法);
// 返回 0 垂直 / 1 水平 / 2 DC。
// 梯度分支用比较掩码一次算好 dx>30+3*dy、dy>30+3*dx(等效移位减法,免负数分支),
// 可用性位从表里取出后按位与门控最终模式。
func intraEstimate16x16(p []uint8, s int, avail int, qp int) int {
	p00 := int(p[0])
	p01 := int(p[15])
	p10 := int(p[15*s])
	p11 := int(p[15*s+15])
	v := int(modeI16x16Valid[avail&(availT+availL+availTL)])
	// 三采样点梯度(分支消隐的 abs:xor 符号掩码后减回掩码)
	p8s := int(p[8*s])
	p8s15 := int(p[8*s+15])
	p8 := int(p[8])
	p15s8 := int(p[15*s+8])
	var e, m int
	adx := p00 - p01
	m = adx >> 31
	adx ^= m
	adx -= m
	ady := p00 - p10
	m = ady >> 31
	ady ^= m
	ady -= m
	e = p8s - p8s15
	m = e >> 31
	e ^= m
	e -= m
	adx += e
	e = p10 - p11
	m = e >> 31
	e ^= m
	e -= m
	adx += e
	e = p01 - p11
	m = e >> 31
	e ^= m
	e -= m
	ady += e
	e = p8 - p15s8
	m = e >> 31
	e ^= m
	e -= m
	ady += e

	// 梯度占优判定(与原分支逐位等价):dx>30+3*dy ⇔ dx-3*dy>30,用
	// (diff-31) 的符号位取反成 0/1 掩码,免比较分支;QP 上限同理。
	hCond := 1 + ((adx-3*ady-31)>>31) // 1 = dx > 30+3*dy
	vCond := 1 + ((ady-3*adx-31)>>31) // 1 = dy > 30+3*dx
	hLim := 0                          // 1 = QP 上限允许水平模式
	if ady < 150-qp {
		hLim = 1
	}
	vLim := 0 // 1 = QP 上限允许垂直模式
	if adx < 150-qp {
		vLim = 1
	}
	if hCond&hLim&(v&1) != 0 {
		return 0
	}
	if vCond&vLim&((v>>1)&1) != 0 {
		return 1
	}
	return 2
}

// intraChoose16x16 宏块级 Intra 16x16 模式决策:启发式选模式、生成预测、
// 计算编码代价(SAD + 模式 side-info 惩罚 + 块类型惩罚),
// 优于当前最优时交换 pbest/ptest 并把宏块类型定为 I16x16
// (对应 C intra_choose_16x16,行 9673-9693)。
//
// left/top 为亮度邻像素(各 16 字节),对应方向不可用时传 nil(与 C 的 NULL 一致)。
func intraChoose16x16(enc *encoderT, left []uint8, top []uint8, avail int) {
	mode := intraEstimate16x16(enc.scratch.mbPixInp[:], 16, avail, enc.rc.qp)
	enc.mb.i16.predModeLuma = mode

	intraPredict16x16(enc.ptest, left, top, mode)

	// 整块 SAD 一次调用(16x16,宽 16 直达 sadBlockAsm 快速路径),
	// 替代原 4 次 8x8 子块 SAD 的重复封装与汇编分派
	sad := sad16Fixed(enc.scratch.mbPixInp[:], 16, enc.ptest, 16, 16) +
		(bitsizeUe(mode+1) * int(lambdaQ4[enc.rc.qp]) >> 4) + // MUL_LAMBDA(side-info penalty)
		int(lambdaI16Q4[enc.rc.qp]) // 块类型惩罚

	if sad < enc.mb.cost {
		enc.mb.cost = sad
		enc.mb.typ = 6 // intra 16x16
		enc.pbest, enc.ptest = enc.ptest, enc.pbest
	}
}
