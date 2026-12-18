package h264enc

import (
	"math/bits"
)

// 运动估计与帧间模式决策(对应 minih264e.h 行 9702-10321 的 Inter mode encoding 段)。
//
// 主要内容:
//   - interpolateLuma/interpolateChroma  亚像素插值封装(整数/分数 MV 分离)
//   - meMvCost/meMvCandCost              MV 的 RD 代价(拉格朗日乘子)
//   - meSearchDiamond                    小菱形整像素 + 1/4 像素分数搜索
//   - meMvSetRange                       按 mby 限制 MV 搜索窗口
//   - meMvRefineCand                     MV 候选去重
//   - mbInterPartition                   由 8x8 SAD 梯度决定尝试 16x8/8x16/8x8 划分
//   - mvClustersUpdate                   在线 MV 双聚类("长"/"短")均值维护
//   - interChooseMode                    skip/16x16/16x8/8x16/8x8 帧间模式决策主流程
//
// 移植说明:像素指针一律以 mbPixStore 内的偏移(int)表示,C 的 pix_t* 比较与
// SWAP 均翻译为偏移比较与交换;SAD 缓存 union(cache/cache32)按 uint16 对展开。

// dir2mv 整像素菱形搜索的 4 个方向步长(qpel 单位),对应 C dir2mv(行 9789)。
var dir2mv = [4]Point{{X: 4, Y: 0}, {X: -4, Y: 0}, {X: 0, Y: 4}, {X: 0, Y: -4}}

// mvRange MV 搜索半径(像素),对应 C MV_RANGE(行 7825)。
const mvRange = 32

// maxMvCand MV 候选点容量上限,对应 C MAX_MV_CAND(行 7812)。
const maxMvCand = 20

// subpelStaticSADThreshold 是跳过近静态块亚像素细化的16x16 SAD上限；用于限制CPU，同时保留高误差块的搜索。
const subpelStaticSADThreshold = 256

// interpolateLuma 以 qpel 单位 MV 对亮度参考图做亚像素插值,结果写入 dst。
// 对应 C interpolate_luma(行 9702-9707):先按整像素部分平移参考指针
// (refOff 累加块首相对平面首的偏移),再把 MV 截为低 2 位分数部分
// (C mv.u32 &= 0x000030003,即 x/y 各保留 2bit)。
// ref 须为含边距 guard 的完整参考平面切片,以支持滤波窗口的负向邻读
// (pixel.go qpelInterpolateLuma 按 buf+off 接口访问)。
// 专项热点优化:整数 MV(x/y 低 2 位均为 0,skip/16x16 搜索主路径最高频)
// 时插值退化为按步距整块拷贝,此处直接 copyWh 返回,不再经过 qpelInterpolateLuma
// 的相位位图与栈 scratch 声明路径(编译器无法跨函数消除该开销)。
// 分数 MV 仍走原 qpelInterpolateLuma,数值与原实现逐位一致。
func interpolateLuma(ref []uint8, refOff int, stride int, mv Point, wh Point, dst []uint8) {
	off := refOff + (int(mv.Y)>>2)*stride + (int(mv.X) >> 2)
	mv.X &= 3
	mv.Y &= 3
	if mv.X|mv.Y == 0 {
		copyWh(ref[off:], stride, dst, int(wh.X), int(wh.Y))
		return
	}
	qpelInterpolateLuma(ref, off, stride, dst, wh, mv)
}

// interpolateChroma 以绝对 MV 对 U/V 两色度平面做 1/8 像素插值,写入 enc.ptest。
// 对应 C interpolate_chroma(行 9712-9744):按宏块划分类型决定子块尺寸
// (typ&2 决定水平 8/4、typ&1 决定垂直 8/4;skip 时固定 8x8),
// 逐子块取自身 MV 的整像素部分定位参考、低 3 位(C &= 0x00070007)为分数;
// dst 布局按 16 像素行距排布(C enc->ptest + (i-1)*8 + 16*y + x)。
// 热路径优化:子块尺寸与计数在进入前先算好(典型 2 平面 × 1~4 子块),
// 平面原点、行距与 ptest 基址提升为循环不变量;整数 MV 直接整块拷贝,
// 免插值;qpelInterpolateChroma 为包内小函数,直接调用省去接口层。
func interpolateChroma(enc *encoderT, mv Point) {
	// 子块宽高由划分类型决定;skip(-1)一律 8x8
	wh := Point{X: 8, Y: 8}
	if enc.mb.typ != -1 {
		if enc.mb.typ&2 != 0 {
			wh.X = 4
		}
		if enc.mb.typ&1 != 0 {
			wh.Y = 4
		}
	}
	if wh.X == 8 && wh.Y == 8 {
		// 绝大多数宏块为 16x16/skip:跳过两层网格循环与除法,每色度平面单点处理。
		mva := mbAbsMv(enc, enc.mb.mv[0])
		my, mx := int(mva.Y)>>3, int(mva.X)>>3
		fx, fy := mva.X&7, mva.Y&7
		for i := 1; i < 3; i++ {
			refBase := enc.ref.Yuv[i]
			stride := enc.ref.Stride[i]
			ref := refBase[planeOrigin(&enc.ref, i)+my*stride+mx:]
			dstBase := enc.ptest[(i-1)*8:]
			if fx|fy == 0 {
				copyWh(ref, stride, dstBase, 8, 8)
			} else {
				qpelInterpolateChroma(ref, stride, dstBase, wh, Point{X: fx, Y: fy})
			}
		}
		return
	}
	// 4 像素子块:色度宏块为 8×8,C 循环以 (x+wh.X)&7 回绕等价于每方向
	// 2 个子块;避免运行时整数除法。
	nx, ny := 1, 1
	if wh.X == 4 {
		nx = 2
	}
	if wh.Y == 4 {
		ny = 2
	}
	for i := 1; i < 3; i++ {
		refBase := enc.ref.Yuv[i]
		stride := enc.ref.Stride[i]
		origin := planeOrigin(&enc.ref, i)
		dstBase := enc.ptest[(i-1)*8:]
		x, y := 0, 0
		for py := 0; py < ny; py++ {
			for px := 0; px < nx; px++ {
				mva := mbAbsMv(enc, enc.mb.mv[py*nx+px])
				ref := refBase[origin+((int(mva.Y)>>3)+y)*stride+(int(mva.X)>>3)+x:]
				mva.X &= 7
				mva.Y &= 7
				if mva.X|mva.Y == 0 {
					// 整数 MV:整块拷贝,免双线性混合
					copyWh(ref, stride, dstBase[16*y+x:], int(wh.X), int(wh.Y))
				} else {
					qpelInterpolateChroma(ref, stride, dstBase[16*y+x:], wh, mva)
				}
				x += int(wh.X)
			}
			x = 0
			y += int(wh.Y)
		}
	}
}

// meMvCost 计算 MV 相对预测器的码率代价(拉格朗日加权)。
// 对应 C me_mv_cost(行 9749-9753):deltas 的 SE golomb 位数 × g_lambda_mv_q4 >> 4。
// 热路径内联优化:bitsizeUe 的 clz 循环以 bits.Len32 等价替换(值非零时
// 32-clz32(v) 即位长,v+1==0 的回绕行为也一致),消除每候选点的循环调用;
// 表达式收敛后语句数压进编译器内联预算(原 3 临时变量版 cost 86 超预算),
// 菱形搜索/候选评估每宏块数十次的调用帧得以消除。数值与原版逐位一致。
func meMvCost(mv Point, mvPred Point, qp int) int {
	svx := int32(2*(int32(mv.X)-int32(mvPred.X)) - 1)
	svy := int32(2*(int32(mv.Y)-int32(mvPred.Y)) - 1)
	svx ^= svx >> 31
	svy ^= svy >> 31
	return (2*bits.Len32(uint32(svx)+1) + 2*bits.Len32(uint32(svy)+1) - 2) * int(lambdaMvQ4[qp]) >> 4
}

// meMvCandCost 计算 MV 候选点的代价。
// 对应 C 宏 me_mv_cand_cost(行 9758),当前与 me_mv_cost 同一实现。
// 表达式与 meMvCost 相同,同样收敛以压进内联预算;数值与原版逐位一致。
func meMvCandCost(mv Point, mvPred Point, qp int) int {
	svx := int32(2*(int32(mv.X)-int32(mvPred.X)) - 1)
	svy := int32(2*(int32(mv.Y)-int32(mvPred.Y)) - 1)
	svx ^= svx >> 31
	svy ^= svy >> 31
	return (2*bits.Len32(uint32(svx)+1) + 2*bits.Len32(uint32(svy)+1) - 2) * int(lambdaMvQ4[qp]) >> 4
}

// meSearchDiamond 小菱形整像素搜索 + 可选 1/4 像素细化,返回最优 SAD 代价。
// 对应 C me_search_diamond(行 9770-9973)。
//
// 参数/返回的指针语义:C 的 ref 为参考平面内子块首指针(含调用方偏移),
// Go 拆为完整平面切片 ref + 块首偏移 refOff(插值滤波需要负向 guard 读);
// C 的 scratch 与 *ppbest 是 mb_pix_store 内指针,Go 以 mbStore(该数组切片)
// + store(基址偏移)表达,最优预测器经 *ppbest 以偏移返回。
// b 为调用方已按子块偏移好的输入像素切片。
//
// 关键逻辑:
//  1. 整像素菱形:中心点一旦被某方向超越立即移到该点(dir-- 重试同方向),
//     sadCache[0..3] 缓存当前 4 邻域 SAD,移动时把旧缓存滚动到 [4..7]
//     (C 经 cache32 整组赋值,对应展开为 uint16 对拷贝),
//     其中 dir_prev 对侧点直接复用上轮结果(C "cache double moves" 注释)。
//  2. 对角步:若两主方向合成对角点更优则移动并整体 restart。
//  3. 分数步:在主/次方向上插值半 pel 点(02/20/22)、其均值点(01/10/12)
//     与对角均值(11),逐点以 SAD+MV 代价更新最优;
//     hpel/hpel1/hpel2 缓冲与 pbest 冲突时按 C 原样重定向到 scratch。
func meSearchDiamond(enc *encoderT, ref []uint8, refOff int, b []uint8, rowbytes int, mv *Point,
	rng *Rectangle, qp int, mvPred Point, minSad int, wh Point,
	mbStore []uint8, store int, ppbest *int, storeBytes int) int {

	var sadCache [8]uint16 // C union sad 的 cache[8];cache32 批量赋值展开为 uint16 对
	var dir, cloop, dirPrev int

restart:
	dir = 0      // 从 dir2mv[0] 方向开始梯度下降
	cloop = 4    // 尝试 4 个方向
	dirPrev = -1 // 尚未移动
	sadCache[0], sadCache[1], sadCache[2], sadCache[3] = 0xffff, 0xffff, 0xffff, 0xffff
	sadCache[4], sadCache[5], sadCache[6], sadCache[7] = 0xffff, 0xffff, 0xffff, 0xffff

	// 菱形主循环:每步尝试 dir2mv[dir] 方向,邻域 SAD 缓存语义与 C 一致。
	for {
		v := mvAdd(*mv, dir2mv[dir])
		if mvInRect(v, rng) && sadCache[dir] == 0xffff {
			cost := sadMbUnlaignWh(ref[refOff+((int(v.Y)*rowbytes+int(v.X))>>2):], rowbytes, b, wh)
			cost += meMvCost(v, mvPred, qp)
			sadCache[dir] = uint16(cost)
			if cost < minSad {
				// 该点优于中心:中心移到该点并继续
				corner := -1
				if dirPrev >= 0 {
					corner = int(sadCache[4+dir]) // 缓存对侧点供下轮复用
				}
				sadCache[4], sadCache[5] = sadCache[0], sadCache[1]                                 // C: sad.cache32[2] = sad.cache32[0]
				sadCache[6], sadCache[7] = sadCache[2], sadCache[3]                                 // C: sad.cache32[3] = sad.cache32[1]
				sadCache[0], sadCache[1], sadCache[2], sadCache[3] = 0xffff, 0xffff, 0xffff, 0xffff // C: cache32[0]=cache32[1]=~0u
				if dirPrev >= 0 {
					sadCache[dirPrev^1] = uint16(corner) // C "cache double moves"
				}
				sadCache[dir^1] = uint16(minSad) // 旧中心 SAD 变为新邻域缓存
				dirPrev = dir
				dir--
				cloop = 4 + 1
				*mv = v
				minSad = cost
			}
		}
		dir = (dir + 1) & 3
		cloop--
		if cloop == 0 {
			break
		}
	}

	// 可选对角步:两个方向的合成若更优则移动并 restart
	{
		primaryDir := 2 // C: sad.cache[3] >= sad.cache[2] ? 2 : 3
		if sadCache[3] < sadCache[2] {
			primaryDir = 3
		}
		secondaryDir := 0 // C: sad.cache[1] >= sad.cache[0] ? 0 : 1
		if sadCache[1] < sadCache[0] {
			secondaryDir = 1
		}
		if sadCache[primaryDir] < sadCache[secondaryDir] {
			primaryDir, secondaryDir = secondaryDir, primaryDir
		}

		v := mvAdd(mvAdd(dir2mv[secondaryDir], dir2mv[primaryDir]), *mv)
		if mvInRect(v, rng) {
			cost := sadMbUnlaignWh(ref[refOff+((int(v.Y)*rowbytes+int(v.X))>>2):], rowbytes, b, wh)
			cost += meMvCost(v, mvPred, qp)
			if cost < minSad {
				*mv = v
				minSad = cost
				goto restart
			}
		}
	}

	interpolateLuma(ref, refOff, rowbytes, *mv, wh, mbStore[store:]) // 整像素直接拷贝
	*ppbest = store

	// 1/4 像素搜索:7 个测试点(02/01/20/10/11/22/12)的生成路径固定,
	// 手动展开消去 switch 分发与循环计数;插值/平均与 SAD 调用顺序保持
	// 原序,数值与循环版完全一致。
	if enc.runParam.EncodeSpeed < 9 && (!enc.runParam.SkipSAD || minSad > subpelStaticSADThreshold) && mvInRect(*mv, &enc.frame.mvQpelLimit) {
		vbest := *mv
		pbest := store
		hpel := store + storeBytes
		hpel1 := store
		if storeBytes == 8 {
			hpel1 += 256
		} else {
			hpel1 += 2 * storeBytes
		}
		hpel2 := hpel1 + storeBytes

		var sadTest int
		var primaryQpel, secondaryQpel, vdiag Point

		minsad1 := int(sadCache[1])
		minsad2 := int(sadCache[3])
		secondaryQpel = Point{X: -1, Y: 0}
		primaryQpel = Point{X: 0, Y: -1}
		if sadCache[3] >= sadCache[2] {
			primaryQpel = Point{X: 0, Y: 1}
			minsad2 = int(sadCache[2])
		}
		if sadCache[1] >= sadCache[0] {
			secondaryQpel = Point{X: 1, Y: 0}
			minsad1 = int(sadCache[0])
		}
		if minsad2 > minsad1 {
			secondaryQpel, primaryQpel = primaryQpel, secondaryQpel
		}

		//     ============> primary
		//     |00 01 02
		//     |10 11 12
		//     |20    22
		//     V
		//     secondary
		vdiag = mvAdd(primaryQpel, secondaryQpel)

		// i=0:02 = 主方向半 pel 插值
		v := mvAdd(*mv, mvAdd(primaryQpel, primaryQpel))
		ptest := hpel1
		interpolateLuma(ref, refOff, rowbytes, v, wh, mbStore[ptest:])
		sadTest = sadMbUnlaignWh(mbStore[ptest:], 16, b, wh) + meMvCost(v, mvPred, qp)
		if sadTest < minSad {
			minSad = sadTest
			vbest = v
			pbest = ptest
		}
		// i=1:01 q-pel = (00 + 02)/2
		v = mvAdd(*mv, primaryQpel)
		ptest = hpel
		qpelAverageWhAlign(mbStore[store:], mbStore[hpel1:], mbStore[ptest:], wh)
		sadTest = sadMbUnlaignWh(mbStore[ptest:], 16, b, wh) + meMvCost(v, mvPred, qp)
		if sadTest < minSad {
			minSad = sadTest
			vbest = v
			pbest = ptest
		}
		// i=2:20 = 次方向半 pel 插值
		v = mvAdd(*mv, mvAdd(secondaryQpel, secondaryQpel))
		ptest = hpel2
		interpolateLuma(ref, refOff, rowbytes, v, wh, mbStore[ptest:])
		sadTest = sadMbUnlaignWh(mbStore[ptest:], 16, b, wh) + meMvCost(v, mvPred, qp)
		if sadTest < minSad {
			minSad = sadTest
			vbest = v
			pbest = ptest
		}
		// i=3:10 q-pel = (00 + 20)/2
		hpel = store + storeBytes
		if pbest == hpel {
			hpel = store
		}
		v = mvAdd(*mv, secondaryQpel)
		ptest = hpel
		qpelAverageWhAlign(mbStore[store:], mbStore[hpel2:], mbStore[ptest:], wh)
		sadTest = sadMbUnlaignWh(mbStore[ptest:], 16, b, wh) + meMvCost(v, mvPred, qp)
		if sadTest < minSad {
			minSad = sadTest
			vbest = v
			pbest = ptest
		}
		// i=4:11 q-pel = (02 + 20)/2
		hpel = store + storeBytes
		if pbest == hpel {
			hpel = store
		}
		v = mvAdd(*mv, vdiag)
		ptest = hpel
		qpelAverageWhAlign(mbStore[hpel1:], mbStore[hpel2:], mbStore[ptest:], wh)
		sadTest = sadMbUnlaignWh(mbStore[ptest:], 16, b, wh) + meMvCost(v, mvPred, qp)
		if sadTest < minSad {
			minSad = sadTest
			vbest = v
			pbest = ptest
		}
		// i=5:22 = 中心半 pel 插值
		if pbest == hpel2 {
			hpel2 = store
			hpel = store + storeBytes
		}
		v = mvAdd(*mv, mvAdd(vdiag, vdiag))
		ptest = hpel2
		interpolateLuma(ref, refOff, rowbytes, v, wh, mbStore[ptest:])
		sadTest = sadMbUnlaignWh(mbStore[ptest:], 16, b, wh) + meMvCost(v, mvPred, qp)
		if sadTest < minSad {
			minSad = sadTest
			vbest = v
			pbest = ptest
		}
		// i=6:12 q-pel = (02 + 22)/2
		hpel = store + storeBytes
		if pbest == hpel {
			hpel = store
		}
		v = mvAdd(*mv, mvAdd(primaryQpel, vdiag))
		ptest = hpel
		qpelAverageWhAlign(mbStore[hpel2:], mbStore[hpel1:], mbStore[ptest:], wh)
		sadTest = sadMbUnlaignWh(mbStore[ptest:], 16, b, wh) + meMvCost(v, mvPred, qp)
		if sadTest < minSad {
			minSad = sadTest
			vbest = v
			pbest = ptest
		}

		*mv = vbest
		*ppbest = pbest
	}
	return minSad
}

// meMvSetRange 确定当前子块的 MV 搜索起点与窗口。
// 对应 C me_mv_set_range(行 9978-9990):先按 mby 把帧 MV 限制区垂直方向
// 收缩到 ±63*4(C 显式 int16 截断),裁剪起点;再以起点 ±mvRange*4 构造
// 搜索窗口并逐角裁剪到限制区内。
func meMvSetRange(pnt *Point, rng *Rectangle, mvLimit *Rectangle, mby int) {
	r := *mvLimit
	r.TL.Y = int16(max(int(r.TL.Y), mby-63*4))
	r.BR.Y = int16(min(int(r.BR.Y), mby+63*4))
	mvClip(pnt, &r)
	rng.TL = mvAdd(*pnt, Point{X: -mvRange * 4, Y: -mvRange * 4})
	rng.BR = mvAdd(*pnt, Point{X: mvRange * 4, Y: mvRange * 4})
	mvClip(&rng.TL, &r)
	mvClip(&rng.BR, &r)
}

// meMvRefineCand 对 MV 候选列表做 1/4 像素取整并去重,返回去重后数量。
// 对应 C me_mv_refine_cand(行 9995-10015):首元素原地取整,其余与前缀
// 逐一比较(mv_equal),未重复才保留。
// 热路径优化:mvRoundQpel 展开为内联移位,比较用 X/Y 字段直比。
func meMvRefineCand(p []Point, n int) int {
	p[0] = Point{X: int16((int(p[0].X) + 1) &^ 3), Y: int16((int(p[0].Y) + 1) &^ 3)}
	k := 1
	for j := 1; j < n; j++ {
		mv := Point{X: int16((int(p[j].X) + 1) &^ 3), Y: int16((int(p[j].Y) + 1) &^ 3)}
		dup := false
		for i := 0; i < k; i++ {
			if mv == p[i] {
				dup = true
				break
			}
		}
		if !dup {
			p[k] = mv
			k++
		}
	}
	return k
}

// mbInterPartition 依据 4 个 8x8 子块 SAD 的梯度/偏斜决定额外尝试的划分方式。
// 对应 C mb_inter_partition(行 10021-10054):
//   - slope 为水平/垂直梯度差:slope > sum/16 尝试 8x16(模式 1),
//     slope < -sum/16 尝试 16x8(模式 2);
//   - skew 为对角梯度差:|skew| > sum/16 且 |slope| <= sum/16 尝试 8x8(模式 3)。
//
// sum>>4 为算术右移,与 C 一致。
func mbInterPartition(sad []int, mode []int) {
	p00 := sad[0]
	p01 := sad[1]
	p10 := sad[2]
	p11 := sad[3]
	sum := p00 + p01 + p10 + p11
	slopeA := (p00 - p10) + (p01 - p11)
	if slopeA < 0 {
		slopeA = -slopeA
	}
	slopeB := (p00 - p01) + (p10 - p11)
	if slopeB < 0 {
		slopeB = -slopeB
	}
	slope := slopeA - slopeB
	skewA := p11 - p00
	if skewA < 0 {
		skewA = -skewA
	}
	skewB := p10 - p01
	if skewB < 0 {
		skewB = -skewB
	}
	skew := skewA - skewB

	if slope > (sum >> 4) {
		mode[1] = 1 // 尝试 8x16 划分
	}
	if slope < -(sum >> 4) {
		mode[2] = 1 // 尝试 16x8 划分
	}
	// C 10058:mode[3] 用 |skew| 与 |slope| 的无符号比较,与 mode[1]/mode[2]
	// 的带符号比较不同
	skewAbs := skew
	if skewAbs < 0 {
		skewAbs = -skewAbs
	}
	slopeAbs := slope
	if slopeAbs < 0 {
		slopeAbs = -slopeAbs
	}
	if skewAbs > (sum>>4) && slopeAbs <= (sum>>4) {
		mode[3] = 1 // 尝试 8x8 划分
	}
}

// mvClustersUpdate 在线维护"长"/"短"两个 MV 聚类均值。
// 对应 C mv_clusters_update(行 10060-10075):新 MV 范数小于"短"簇时
// 平滑入"短"簇(C SMOOTH 宏:(63*a+p+32)>>6,int16 截断),
// 不小于"长"簇时平滑入"长"簇。范数为 x²+y² 的 int 运算(C SQRP)。
func mvClustersUpdate(enc *encoderT, mv Point) {
	mvNorm := int(mv.X)*int(mv.X) + int(mv.Y)*int(mv.Y)
	n0 := int(enc.mvClusters[0].X)*int(enc.mvClusters[0].X) + int(enc.mvClusters[0].Y)*int(enc.mvClusters[0].Y)
	n1 := int(enc.mvClusters[1].X)*int(enc.mvClusters[1].X) + int(enc.mvClusters[1].Y)*int(enc.mvClusters[1].Y)
	if mvNorm < n1 {
		// "short" 比当前更短时,新 MV 并入短簇
		enc.mvClusters[0].X = int16((63*int(enc.mvClusters[0].X) + int(mv.X) + 32) >> 6)
		enc.mvClusters[0].Y = int16((63*int(enc.mvClusters[0].Y) + int(mv.Y) + 32) >> 6)
	}
	if mvNorm >= n0 {
		// "long" 比当前更短时,新 MV 并入长簇
		enc.mvClusters[1].X = int16((63*int(enc.mvClusters[1].X) + int(mv.X) + 32) >> 6)
		enc.mvClusters[1].Y = int16((63*int(enc.mvClusters[1].Y) + int(mv.Y) + 32) >> 6)
	}
}

// interMvMedian16x16 内联等价计算 meMvMedianpredictorGet(enc, (0,0),(16,16)),
// 与 mectx.go 原函数逐行等价;仅 x==0,y==0,w==4,h==4 的固定特化。
func interMvMedian16x16(enc *encoderT) Point {
	mvtop := enc.mvPred[8+enc.mb.x*4:]
	flag := enc.mb.avail

	a := enc.mvPred[0]
	b := mvtop[0]
	var c Point
	if 4 < len(mvtop) {
		c = mvtop[4]
	}
	d := enc.mvPred[4]

	// x==0 分支:a 依赖 availL,d 依赖 availTL(两者相互独立)
	if flag&availL == 0 {
		a = mvNA()
	}
	if flag&availTL == 0 {
		d = mvNA()
	}
	// y==0 分支:x+w==4 使 c 的 x+w<4 子分支不触发;x==0 使 d 的
	// 二次 NA 条件与上面 availTL 条件重合
	if flag&availT == 0 {
		b = mvNA()
	}
	if flag&availTR == 0 {
		c = mvNA()
	}
	// x+w==4 && (flag&availTR == 0 || y != 0):y 恒为 0,仅在 TR 不可用时 c=d
	if flag&availTR == 0 {
		c = d
	}

	mvPredType := mvpredMedian
	if pointAvail(a) && !pointAvail(b) && !pointAvail(c) {
		mvPredType = mvpredL
	} else if !pointAvail(a) && pointAvail(b) && !pointAvail(c) {
		mvPredType = mvpredU
	} else if !pointAvail(a) && !pointAvail(b) && pointAvail(c) {
		mvPredType = mvpredUR
	}
	// w==4,h==4 不属于 16x8/8x16 方向预测特化分支

	ret := point(0, 0)
	switch mvPredType {
	case mvpredL:
		if pointAvail(a) {
			ret = a
		}
	case mvpredU:
		if pointAvail(b) {
			ret = b
		}
	case mvpredUR:
		if pointAvail(c) {
			ret = c
		}
	default:
		if !(pointAvail(b) || pointAvail(c)) {
			if pointAvail(a) {
				ret = a
			}
		} else {
			if !pointAvail(a) {
				a = ret
			}
			if !pointAvail(b) {
				b = ret
			}
			if !pointAvail(c) {
				c = ret
			}
			ret = pointMedianOf3(a, b, c)
		}
	}
	return ret
}

// flagL/flagT/flagTR 返回 enc.mb.avail 的单邻块可用位,供热路径内联判定。
func flagL(enc *encoderT) int  { return enc.mb.avail & availL }
func flagT(enc *encoderT) int  { return enc.mb.avail & availT }
func flagTR(enc *encoderT) int { return enc.mb.avail & availTR }

// interChooseMode 帧间宏块模式决策主流程:skip 判定、MV 候选收集与评估、
// 各划分模式的菱形搜索、以及按代价回退 skip。
// 对应 C inter_choose_mode(行 10080-10321)。
//
// 流程:
//  1. 把去块滤波 MV 阵列的当前行/上邻数据从 mvPred 拷入 dfMv;
//  2. skip:整像素范围内插值并按 8x8 SAD 与 g_skip_thr_inter 判定,
//     通过后再查色度 SAD,全部达标直接返回;否则由 8x8 SAD 决定划分候选,
//     并把 skip MV(取整后)加入候选;
//  3. 候选 = skip + 16x16 中值预测器 + me_mv_medianpredictor_get_cand +
//     帧边界的 (32,0)/(0,32) + 两个 MV 聚类;refine 去重后逐个评估
//     (SAD + MV 代价),取最优为菱形搜索起点 mv_best;
//  4. 对 prefered_modes 选中的 4 种 mb_type 逐一执行 me_search_diamond,
//     每种模式先恢复预测器上下文再比较 part_sad 更新 mb.cost/mb.type;
//  5. 若最终代价高于 sad_skip，回到 P16x16 的 skip 向量并重建预测；量化后再决定能否写成 skip。
//
// 移植保真说明:sad_best 在无任何候选命中时保持 0x7FFFFFFF,其后
// sad_best += me_mv_cost 在 C int 下溢出回绕;此处用 int32 截断复现该
// 回绕语义(gcc x86 的实际行为),否则菱形搜索的 min_sad 比较方向反转。
// skipRefOff 为接受 skip 后的整像素亮度参考偏移（-1 表示仍用暂存预测）；
// chromaReady 表示已有完整色度预测；chromaRef 为非负时可直接从整像素参考平面重建。
func interChooseMode(enc *encoderT, inp []uint8, inpStride int, cropped bool) (skipRefOff int, chromaReady bool, chromaRef [2]int) {
	chromaRef = [2]int{-1, -1}
	preferedModes := [4]int{1, 0, 0, 0}
	var mvSkip, mvSkipA Point
	var mvCand [maxMvCand]Point
	// skip 判定用的 16x16 中值预测器:meMvMedianpredictorGetSkip 内部即
	// meMvMedianpredictorGet(0,0,16,16),此处展开为内联等价实现(分支序、
	// NA 替换与方向预测覆盖逻辑逐行对齐原函数),并直接产出 z-scan 循环
	// 里 mbType=0 首个 part 的同一预测器,消除该调用 1 次/宏块的重算。
	pred16x16 := interMvMedian16x16(enc)
	mvPred16x16 := pred16x16
	enc.mb.mvSkipPred = point(0, 0)
	if flagL(enc)|flagT(enc) == availL|availT {
		mvtop := enc.mvPred[8+enc.mb.x*4:]
		if !mvIsZero(enc.mvPred[0]) && !mvIsZero(mvtop[0]) {
			enc.mb.mvSkipPred = mvPred16x16
		}
	}
	mvBest := mvNA() // C: point(MV_NA, 0),无效 MV 标记(无命中候选时保持)

	var sad int
	sadSkip := 0x7FFFFFFF
	sadBest := 0x7FFFFFFF
	j := 0
	ncand := 0
	var candSad4 [maxMvCand][4]int
	refYuv := enc.ref.Yuv[0]
	refOrigin := planeOrigin(&enc.ref, 0)
	refStride := enc.ref.Stride[0]
	mvCandCostBest := 0
	mvSkip = enc.mb.mvSkipPred
	mvSkipA = mbAbsMv(enc, mvSkip)

	for i := 0; i < 4; i++ {
		enc.df.dfMv[4+5*i] = enc.mvPred[i]
		enc.df.dfMv[i] = enc.mvPred[8+4*enc.mb.x+i]
	}

	// 尝试 skip 模式
	if mvInRect(mvSkipA, &enc.frame.mvQpelLimit) {
		sad4 := candSad4[0][:]
		skipOff := -1
		prediction, predStride := enc.ptest, 16
		if (mvSkipA.X|mvSkipA.Y)&3 == 0 {
			skipOff = refOrigin + (int(mvSkipA.Y)>>2)*refStride + (int(mvSkipA.X) >> 2)
			prediction, predStride = refYuv[skipOff:], refStride
		} else {
			interpolateLuma(refYuv, refOrigin, refStride, mvSkipA, Point{X: 16, Y: 16}, enc.ptest)
		}
		sadSkip = skipLumaSADDirect(inp, inpStride, prediction, predStride, &candSad4[0])

		// 低 CPU 档接受更大的预测误差，减少搜索和残差编码。
		threshold := int(skipThrInter[enc.rc.qp])
		maxSAD := max(max(sad4[0], sad4[1]), max(sad4[2], sad4[3]))
		skipOK := maxSAD < threshold
		if enc.runParam.PreferSkip {
			if enc.runParam.SkipSAD {
				skipOK = maxSAD < threshold*5/2 && sad4[0]+sad4[1]+sad4[2]+sad4[3] < threshold*5
			} else {
				skipOK = maxSAD < threshold*5/2
			}
		}
		if skipOK {
			enc.pbest, enc.ptest = enc.ptest, enc.pbest // C: SWAP(pix_t*, enc->pbest, enc->ptest)
			enc.mb.typ = -1
			enc.mb.mv[0] = mvSkip
			enc.mb.cost = 0
			// 未裁剪的整色度像素预测可直接比较参考块，成功时无需中间色度复制。
			if !cropped && (mvSkipA.X|mvSkipA.Y)&7 == 0 {
				if direct, ok := integerChromaSkipReference(enc, mvSkipA, threshold); ok {
					return skipOff, true, direct
				}
			}
			interpolateChroma(enc, mvSkipA)

			// 色度 SAD 过大则放弃 skip
			uv := 1
			for ; uv <= 2; uv++ {
				pred := enc.ptest[(uv-1)*8:]
				pixMbUv := mbInputChroma(enc, uv)
				inpStride := enc.inp.Stride[uv]

				if cropped {
					// 越界读会超出帧边界:先复制出完整宏块
					pixCopyCroppedMb(enc.scratch.mbPixStore[:], 8, pixMbUv, enc.inp.Stride[uv],
						min(8, enc.param.Width/2-enc.mb.x*8),
						min(8, enc.param.Height/2-enc.mb.y*8))
					pixMbUv = enc.scratch.mbPixStore[:]
					inpStride = 8
				}

				if sadUv := sad8Fixed(pixMbUv, inpStride, pred, 16, 8); sadUv >= threshold {
					break
				}
			}
			if uv == 3 {
				return skipOff, !cropped, chromaRef
			}
		}

		if enc.runParam.EncodeSpeed < 1 { // 启用 8x16/16x8/8x8 划分
			mbInterPartition(sad4, preferedModes[:])
		}

		// skip SAD 过大:把 skip 预测器作为菱形搜索起点候选
		mvBest = mvRoundQpel(mvSkip)
		mvCand[ncand] = mvBest
		ncand++
		if (mvSkip.X|mvSkip.Y)&3 == 0 {
			sadBest = sadSkip
			mvCandCostBest = meMvCandCost(mvSkip, mvPred16x16, enc.rc.qp)
			j = 1
		}
	}

	if !cropped {
		copy16x16(enc.scratch.mbPixInp[:], 16, inp, inpStride)
	}
	// meMvMedianpredictorGetCand 的输出只是 enc.mvPred 邻块的只读快照;
	// 从入口到下方候选评估循环之间没有任何 mvPred/avail 写入,故各邻块
	// 可用性与取值在循环内恒定,GetCand 本身只做 3 次条件拷贝,直接复用
	// 其调用即可(此处不再重复读取)。

	mvCand[ncand] = mvPred16x16
	ncand++
	ncand += meMvMedianpredictorGetCand(enc, mvCand[ncand:])

	if enc.mb.x <= 0 {
		mvCand[ncand] = Point{X: 8 * 4, Y: 0}
		ncand++
	}
	if enc.mb.y <= 0 {
		mvCand[ncand] = Point{X: 0, Y: 8 * 4}
		ncand++
	}

	mvCand[ncand] = enc.mvClusters[0]
	ncand++
	mvCand[ncand] = enc.mvClusters[1]
	ncand++

	ncand = meMvRefineCand(mvCand[:], ncand)

	for ; j < ncand; j++ {
		mvX := int(mvCand[j].X) + enc.mb.x*64
		mvY := int(mvCand[j].Y) + enc.mb.y*64
		// 与 mvInRect(mbAbsMv(...), mvLimit) 逐分支等价的内联判定,
		// 避免 per-候选 的 mbAbsMv+mvInRect 调用对。
		if mvY >= int(enc.frame.mvLimit.TL.Y) && mvY <= int(enc.frame.mvLimit.BR.Y) &&
			mvX >= int(enc.frame.mvLimit.TL.X) && mvX <= int(enc.frame.mvLimit.BR.X) {
			mvCandCost := meMvCandCost(mvCand[j], mvPred16x16, enc.rc.qp)

			sad4 := &candSad4[j]
			off := (mvY>>2)*refStride + (mvX >> 2)
			if enc.runParam.EncodeSpeed < 1 { // 启用 8x16/16x8/8x8 划分
				sad = sadMbUnlaign8x8(refYuv[refOrigin+off:], refStride, enc.scratch.mbPixInp[:], sad4)
				mbInterPartition(sad4[:], preferedModes[:])
			} else {
				sad = sad16Fixed(refYuv[refOrigin+off:], refStride, enc.scratch.mbPixInp[:], 16, 16)
			}

			if sad+mvCandCost < sadBest+mvCandCostBest {
				mvCandCostBest = mvCandCost
				sadBest = sad
				mvBest = mvCand[j]
			}
		}
	}

	// C: sad_best += me_mv_cost(...)。无命中候选时 sad_best 为 0x7FFFFFFF,
	// C int 溢出回绕为负,直接影响后续菱形搜索的 min_sad 比较,必须保真。
	sadBest = int(int32(sadBest + meMvCost(mvBest, mvPred16x16, enc.rc.qp)))

	{
		const max8x8Modes = 4 // C: MAX8X8_MODES
		var mvpredCtx [12]Point
		var partMv [max8x8Modes][16]Point
		var partMvd [max8x8Modes][16]Point
		mbStore := enc.scratch.mbPixStore[:]
		store := 0
		predBest := store
		predTest := store + 256

		meMvMedianpredictorSaveCtx(enc, mvpredCtx[:])
		enc.mb.cost = 0xffffff
		for mbType := 0; mbType < max8x8Modes; mbType++ {
			nbits := [4]int{1, 4, 4, 12}
			imv := 0
			partSad := nbits[mbType] * int(lambdaQ4[enc.rc.qp]) >> 4

			if preferedModes[mbType] == 0 {
				continue
			}

			var wh Point
			if mbType&2 != 0 {
				wh.X = 8
			} else {
				wh.X = 16
			}
			if mbType&1 != 0 {
				wh.Y = 8
			} else {
				wh.Y = 16
			}
			part := Point{X: 0, Y: 0}
			for {
				var rng Rectangle
				var diamondOut int
				var mv, mvPred Point
				mvabs := mbAbsMv(enc, mvBest)
				meMvSetRange(&mvabs, &rng, &enc.frame.mvLimit, enc.mb.y*16*4+int(part.Y)*4)

				// mbType 0 首子块即 16x16 整块:其中值预测器与入口处算好的
				// mvPred16x16(interMvMedian16x16 特化)完全一致——从入口到
				// 此处没有任何 mvPred/avail 写入,直接复用省一次完整计算。
				if mbType == 0 && part.X == 0 && part.Y == 0 {
					mvPred = mvPred16x16
				} else {
					mvPred = meMvMedianpredictorGet(enc, part, wh)
				}

				if mbType != 0 {
					mvabs = mvRoundQpel(mbAbsMv(enc, mvPred))
					meMvSetRange(&mvabs, &rng, &enc.frame.mvLimit, enc.mb.y*16*4+int(part.Y)*4)
					off := ((int(mvabs.Y)>>2)+int(part.Y))*refStride + ((int(mvabs.X) >> 2) + int(part.X))
					sadBest = sadMbUnlaignWh(refYuv[refOrigin+off:], refStride, enc.scratch.mbPixInp[int(part.Y)*16+int(part.X):], wh) +
						meMvCost(mvabs, mbAbsMv(enc, mvPred), enc.rc.qp)
				}

				storeBytes := 256
				if mbType != 0 {
					storeBytes = 128
					if mbType == 2 {
						storeBytes = 8
					}
				}
				partSad += meSearchDiamond(enc,
					refYuv, refOrigin+int(part.Y)*refStride+int(part.X),
					enc.scratch.mbPixInp[int(part.Y)*16+int(part.X):],
					refStride, &mvabs, &rng, enc.rc.qp,
					mbAbsMv(enc, mvPred), sadBest, wh,
					mbStore, store, &diamondOut, storeBytes)

				if mbType == 0 {
					predTest = diamondOut
					if predTest < store+2*256 {
						if predTest == store {
							predBest = store + 256
						} else {
							predBest = store
						}
						store += 2 * 256
					} else {
						if predTest == store+512 {
							predBest = store + 512 + 256
						} else {
							predBest = store + 512
						}
					}
				} else {
					copy8x8(mbStore[predTest+int(part.Y)*16+int(part.X):], 16, mbStore[diamondOut:])
					if mbType < 3 {
						partOff := (int(wh.X)>>4)*8 + (int(wh.Y)>>4)*8*16
						copy8x8(mbStore[predTest+partOff+int(part.Y)*16+int(part.X):], 16, mbStore[diamondOut+partOff:])
					}
				}

				mv = mvSub(mvabs, point(enc.mb.x*16*4, enc.mb.y*16*4))

				partMvd[mbType][imv] = mvSub(mv, mvPred)
				partMv[mbType][imv] = mv
				imv++

				meMvMedianpredictorPut(enc, int(part.X)>>2, int(part.Y)>>2, int(wh.X)>>2, int(wh.Y)>>2, mv)

				part.X = (part.X + wh.X) & 15
				if part.X == 0 {
					part.Y = (part.Y + wh.Y) & 15
					if part.Y == 0 {
						break
					}
				}
			}

			meMvMedianpredictorRestoreCtx(enc, mvpredCtx[:])

			if partSad < enc.mb.cost {
				predBest, predTest = predTest, predBest // C: SWAP(pix_t*, pred_best, pred_test)
				enc.mb.cost = partSad
				enc.mb.typ = mbType
			}
		}
		enc.pbest = mbStore[predBest:]
		enc.ptest = mbStore[predTest:]
		enc.mb.mv = partMv[enc.mb.typ]
		enc.mb.mvd = partMvd[enc.mb.typ]

		if enc.mb.cost > sadSkip {
			enc.mb.typ = 0
			enc.mb.cost = sadSkip + meMvCandCost(mvSkip, mvPred16x16, enc.rc.qp)
			enc.mb.mv[0] = mvSkip
			enc.mb.mvd[0] = mvSub(mvSkip, mvPred16x16)

			interpolateLuma(refYuv, refOrigin, refStride, mvSkipA, Point{X: 16, Y: 16}, enc.pbest)
			interpolateChroma(enc, mvSkipA)
		}
	}
	return -1, false, chromaRef
}

// integerChromaSkipReference 对整色度像素的U/V参考块直接计算SAD，返回通过阈值的两平面原始偏移。
// 仅完整非裁剪宏块调用；参考行距与输入行距各自保留。
// 热点直调:色度块宽恒为 8、高恒为 8,不再经 sadBlock 的宽高分派包装,
// 直接调用 sadBlock8Asm(纯 Go 兜底由 sad_scalar.go 同名函数保证一致);
// 首平面超阈值即提前返回,与原顺序一致。
func integerChromaSkipReference(enc *encoderT, mv Point, threshold int) ([2]int, bool) {
	var offsets [2]int
	for uv := 1; uv <= 2; uv++ {
		stride := enc.ref.Stride[uv]
		off := planeOrigin(&enc.ref, uv) + (int(mv.Y)>>3)*stride + (int(mv.X) >> 3)
		if sadBlock8Asm(&mbInputChroma(enc, uv)[0], uintptr(enc.inp.Stride[uv]),
			&enc.ref.Yuv[uv][off], uintptr(stride), 8) >= threshold {
			return offsets, false
		}
		offsets[uv-1] = off
	}
	return offsets, true
}
