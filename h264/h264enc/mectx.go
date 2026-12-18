package h264enc

// mectx.go 实现 ME(运动估计)的 MV 预测上下文:mv_pred 缓冲的保存/恢复、
// 去块滤波 MV 矩阵写入、H.264 标准中值 MV 预测器(MVPRED)以及 ME 搜索起点候选。
// 对应 minih264e.h 行 8443-8721 的 me_mv_medianpredictor_* / me_mv_dfmatrix_put,
// 另含其依赖且包内尚无定义的 MVPRED 常量与 MV_NA/AVAIL(行 7800-7805)。
// mv_pred 缓冲布局(行主序,由调用方按宏块行滚动):
//   - [0..3]     当前宏块左邻一列 4x4 块的 MV
//   - [4..7]     左上角一列 4x4 块的 MV
//   - [8+mb.x*4] 起为当前宏块上邻一行 MV(mvtop[0..3]),mvtop[4] 供右上参考

// MVPRED 中值预测类型(对应 C 7800-7803 行宏),仅被本文件的中值预测器使用。
const (
	mvpredMedian = 1 // 标准中值预测
	mvpredL      = 2 // 方向预测:取左邻
	mvpredU      = 3 // 方向预测:取上邻
	mvpredUR     = 4 // 方向预测:取右上邻
)

// mvNA 返回无效 MV 标记(对应 C 宏 MV_NA,行 7804,打包值 0x8000)。
// C 中 a.u32 = MV_NA 使打包 32 位值为 0x00008000,即 x=-32768、y=0;
// point(MV_NA, 0) 经 16 位截断后亦为同一值,故统一以该 Point 表示。
func mvNA() Point {
	return Point{X: -32768, Y: 0}
}

// pointAvail 判断 MV 是否有效(对应 C 宏 AVAIL(mv),行 7805:u32 != MV_NA)。
// 打包值等于 0x00008000 当且仅当 X=-32768 且 Y=0,按字段比较语义等价。
func pointAvail(mv Point) bool {
	return mv != mvNA()
}

// meMvMedianpredictorSaveCtx 保存当前宏块的 MV 预测上下文到调用方缓冲
// (对应 C me_mv_medianpredictor_save_ctx,行 8443-8453)。
// 每列依次写入 [左邻 mv_pred[i]、左上角 mv_pred[4+i]、上邻 mvtop[i]],
// 共 12 个 Point;ctx 由调用方分配,须至少容纳 12 个元素(同 C)。
func meMvMedianpredictorSaveCtx(enc *encoderT, ctx []Point) {
	mvtop := enc.mvPred[8+enc.mb.x*4:]
	k := 0
	for i := 0; i < 4; i++ {
		ctx[k] = enc.mvPred[i]
		k++
		ctx[k] = enc.mvPred[4+i]
		k++
		ctx[k] = mvtop[i]
		k++
	}
}

// meMvMedianpredictorRestoreCtx 从先前保存的缓冲恢复 MV 预测上下文
// (对应 C me_mv_medianpredictor_restore_ctx,行 8458-8468)。
// 读取顺序与 meMvMedianpredictorSaveCtx 的写入顺序严格一致。
func meMvMedianpredictorRestoreCtx(enc *encoderT, ctx []Point) {
	mvtop := enc.mvPred[8+enc.mb.x*4:]
	k := 0
	for i := 0; i < 4; i++ {
		enc.mvPred[i] = ctx[k]
		k++
		enc.mvPred[4+i] = ctx[k]
		k++
		mvtop[i] = ctx[k]
		k++
	}
}

// meMvDfmatrixPut 将运动向量写入去块滤波 MV 矩阵
// (对应 C me_mv_dfmatrix_put,行 8470-8488)。
// dfMv 为 5x5 阵列去掉左上格后的 24 点行主序矩阵;x、y、w、h 为 16x16 宏块内
// 以 4x4 块为单位的区域,取值范围 [0,4]。起始下标 y*5+x+5 跳过左上格,
// 行进距 5;C 的 do-while 语义在 h>=1 时与本实现一致(调用方保证 h>=1)。
// C 原处 assert(y < 4 && x < 4) 仅为调试约束,不影响码流,未翻译。
func meMvDfmatrixPut(dfMv []Point, x int, y int, w int, h int, mv Point) {
	i := y*5 + x + 5
	for ; h > 0; h-- {
		for j := 0; j < w; j++ {
			dfMv[i+j] = mv
		}
		i += 5
	}
}

// meMvMedianpredictorPut 以给定 MV 直接填充 MV 预测上下文
// (对应 C me_mv_medianpredictor_put,行 8490-8512)。
// 填充依据:w>1 时把区域行首的左上角对齐为本区域右上角的实际 MV,
// 其余后续行的左上角、整列左邻与整行上邻均沿用本 MV。
// C 原处 assert(y < 4 && x < 4) 仅为调试约束,未翻译。
func meMvMedianpredictorPut(enc *encoderT, x int, y int, w int, h int, mv Point) {
	mvtop := enc.mvPred[8+enc.mb.x*4:]

	enc.mvPred[4+y] = mvtop[x+w-1] // 左上角 = 右上角
	for i := 1; i < h; i++ {
		enc.mvPred[4+y+i] = mv // 下一行的左上角 = 本 MV
	}
	for i := 0; i < h; i++ {
		enc.mvPred[y+i] = mv // 左邻 = 本 MV
	}
	for i := 0; i < w; i++ {
		mvtop[x+i] = mv // 上邻 = 本 MV
	}
}

// meMvMedianpredictorGet 计算 H.264 标准定义的非 skip 宏块 MV 中值预测器
// (对应 C me_mv_medianpredictor_get,行 8514-8669)。
// xy/wh 为 1/4 像素单位的子块位置与尺寸,内部换算为 4x4 块粒度。
// 分支依据:先按邻块可用性把不可用的 a(左)/b(上)/c(右上)/d(左上)置为 MV_NA;
// 右上角越出上邻行时用左上角 d 顶替 c;仅一个方向可用时改用方向预测
// (MVPRED_L/U/UR);16x8/8x16 划分按标准强制单向预测;中值分支中若 b、c
// 均不可用则直接取 a,否则把不可用项替换为 0 后取三者中值。
// C 原处 assert 仅为范围调试约束,未翻译。
func meMvMedianpredictorGet(enc *encoderT, xy Point, wh Point) Point {
	x := int(xy.X) >> 2
	y := int(xy.Y) >> 2
	w := int(wh.X) >> 2
	h := int(wh.Y) >> 2
	mvPredType := mvpredMedian
	ret := point(0, 0)
	mvtop := enc.mvPred[8+enc.mb.x*4:]
	flag := enc.mb.avail

	a := enc.mvPred[y]
	b := mvtop[x]
	// C 的 mvtop[x+w] 在 x+w==4(右上越出上邻行末)时为分配富余内的脏读,
	// 读值仅在 y==0 且有右上邻时被使用,而该组合下本宏块必非最后一列,
	// 实际不会越界;Go 置零并在后续 x+w==4 分支按 C 逻辑被覆盖,行为等价
	var c Point
	if x+w < len(mvtop) {
		c = mvtop[x+w]
	}
	d := enc.mvPred[4+y]

	if x == 0 {
		if flag&availL == 0 {
			a = mvNA()
		}
		if flag&availTL == 0 {
			d = mvNA()
		}
	}
	if y == 0 {
		if flag&availT == 0 {
			b = mvNA()
			if x+w < 4 {
				c = mvNA()
			}
			if x > 0 {
				d = mvNA()
			}
		}
		if flag&availTL == 0 && x == 0 {
			d = mvNA()
		}
		if flag&availTR == 0 && x+w == 4 {
			c = mvNA()
		}
	}

	if x+w == 4 && (flag&availTR == 0 || y != 0) {
		c = d
	}

	if pointAvail(a) && !pointAvail(b) && !pointAvail(c) {
		mvPredType = mvpredL
	} else if !pointAvail(a) && pointAvail(b) && !pointAvail(c) {
		mvPredType = mvpredU
	} else if !pointAvail(a) && !pointAvail(b) && pointAvail(c) {
		mvPredType = mvpredUR
	}

	// 方向预测:8x8 的非方形划分(16x8 / 8x16)按标准改用确定方向的邻居
	if w == 2 && h == 4 {
		if x == 0 {
			if pointAvail(a) {
				mvPredType = mvpredL
			}
		} else {
			if pointAvail(c) {
				mvPredType = mvpredUR
			}
		}
	} else if w == 4 && h == 2 {
		if y == 0 {
			if pointAvail(b) {
				mvPredType = mvpredU
			}
		} else {
			if pointAvail(a) {
				mvPredType = mvpredL
			}
		}
	}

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
		// MVPRED_MEDIAN:C 的 default 与该 case 共用同一分支体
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

// meMvMedianpredictorGetSkip 计算 skip 宏块的 MV 中值预测器
// (对应 C me_mv_medianpredictor_get_skip,行 8671-8687)。
// 始终返回 16x16 中值预测;仅当上、左邻均可用且二者 MV 均非零时,
// 才把 enc.mb.mvSkipPred 设为该预测值(skip 模式的实际 MV),
// 否则保持零向量。
func meMvMedianpredictorGetSkip(enc *encoderT) Point {
	pred16x16 := meMvMedianpredictorGet(enc, point(0, 0), point(16, 16))
	enc.mb.mvSkipPred = point(0, 0)
	if ^(enc.mb.avail)&(availL|availT) == 0 {
		mvtop := enc.mvPred[8+enc.mb.x*4:]
		if !mvIsZero(enc.mvPred[0]) && !mvIsZero(mvtop[0]) {
			enc.mb.mvSkipPred = pred16x16
		}
	}
	return pred16x16
}

// meMvMedianpredictorGetCand 收集 ME 搜索的起始点候选 MV
// (对应 C me_mv_medianpredictor_get_cand,行 8689-8711)。
// 固定首候选为零向量;随后按可用性依次加入左邻、上邻、右上邻(非 MV_NA 时)。
// mv 为调用方提供的输出切片(至少 4 个元素),返回写入的候选个数(至少 1)。
func meMvMedianpredictorGetCand(enc *encoderT, mv []Point) int {
	n := 0
	mvtop := enc.mvPred[8+enc.mb.x*4:]
	flag := enc.mb.avail
	mv[n] = point(0, 0)
	n++
	if flag&availL != 0 && pointAvail(enc.mvPred[0]) {
		mv[n] = enc.mvPred[0]
		n++
	}
	if flag&availT != 0 && pointAvail(mvtop[0]) {
		mv[n] = mvtop[0]
		n++
	}
	if flag&availTR != 0 && pointAvail(mvtop[4]) {
		mv[n] = mvtop[4]
		n++
	}
	return n
}
