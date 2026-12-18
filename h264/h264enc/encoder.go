package h264enc

// encoderT 编码器持久状态,字段与 C 的 h264e_enc_t 一一对应(驼峰化)。
// 移植裁剪:long-term reference 缓冲(lt_yuv/lt_used)、denoise 缓冲的 C 内存池
// 与 SVC 扩展字段均已移除;并行 slice worker 的私有 scratch 由 Go 按需分配。

type encoderT struct {
	param CreateParam // 创建参数副本
	inp   IoYuv       // 输入图像

	sps struct {
		picInitQP int // 初始 QP
	}

	frame struct {
		num          int       // 帧序号
		nmbx         int       // 帧宽(宏块数)
		nmby         int       // 帧高(宏块数)
		nmb          int       // 帧内宏块总数
		w            int       // 帧宽(像素,16 对齐后)
		h            int       // 帧高(像素,16 对齐后)
		mvLimit      Rectangle // MV 活动范围 = 帧 + 边界扩展
		mvQpelLimit  Rectangle // 1/4 像素插值滤波所需的收缩 MV 范围
		croppingFlag int       // 裁剪指示
	}

	slice struct {
		typ              int     // 当前 slice 类型(I/P)
		startMbNum       int     // 当前 slice 首个宏块编号
		startRow         int     // 当前 slice 首个宏块行
		parallel         bool    // 当前编码使用固定行并行 slice
		decBand          bool    // dec 平面仅包含当前 slice 的重建行带
		mvClusterUpdates []Point // 当前 worker 按宏块顺序收集的 MV 聚类更新
	}

	sliceWorkers    []encoderT // 并行 slice 的私有 worker 缓冲池，仅并行路径分配
	sliceWorkerErrs []error    // 并行 worker 的逐帧错误槽，复用前会清空

	mb struct {
		x       int // 宏块 x 位置
		y       int // 宏块 y 位置
		num     int // 宏块编号
		skipRun int // skip 游程计数

		// 依据 H.264 表 7-13:
		// -1 = skip,0 = P16x16,1 = P16x8,2 = P8x16,3 = P8x8,5 = I4x4,>=6 = I16x16
		typ int

		i16 struct {
			predModeLuma int // Intra 16x16 预测模式
		}

		i4x4Mode   [16]int8 // Intra 4x4 各块预测模式
		i4x4Actual [16]int8 // Intra 4x4 各块实际预测模式，供 CABAC 写出
		i4x4Left   [4]int8  // 当前宏块左邻的 Intra 4x4 模式
		i4x4Top    [4]int8  // 当前宏块上邻的 Intra 4x4 模式

		cost  int       // 最优编码代价
		avail int       // 邻块可用性标志
		mvd   [16]Point // 各 4x4 子部分的 delta-MV
		mv    [16]Point // 各 4x4 子部分的 MV

		mvSkipPred Point // skip MV 预测值
	}

	ref IoYuv // 当前参考图像
	dec IoYuv // 当前宏块重建图像

	rc struct {
		qp        int // 当前 QP
		vbvBits   int // 当前 VBV 填充度(bit)
		qpSmooth  int // 平滑后的 QP
		dqpSmooth int // 按可压缩性自适应的 QP 调整
		maxDqp    int // 最坏 DQP(long-term 参考 QP 调整用,裁剪版保留字段)

		bitBudget   int // 帧比特预算
		prevQP      int // 前一宏块 QP
		prevErr     int // 累计码字大小误差
		stableCount int // 稳定/不稳定状态机计数

		vbvTargetLevel int // 帧编码完成后的期望 VBV 填充

		// 量化参数块,布局(与 C 706-713 行宏对应):
		// 量化乘子/反量化乘子/舍入因子/零系数阈值等,亮度与色度各一组
		qdat [2][qdatLen]uint16
	}

	df    deblockFilterT // 去块滤波上下文
	speed struct {
		disableDeblock int // 去块滤波禁用标志(速度档位控制)
	}

	mostRecentRefFrameIdx int // 最近更新的短期参考帧序号

	// 预测上下文(指向当前 MB 行的缓冲,Go 用切片承载)
	mvPred   []Point // 左/上 4x4 块的 MV
	nnz      []uint8 // 左/上 4x4 块的非零系数个数
	i4x4mode []int32 // 左/上 4x4 块的帧内模式
	topLine  []uint8 // 左/上邻像素

	out            []byte         // 输出数据存储
	outPos         int            // 输出字节位置
	nal            NALWriter      // Annex-B 输出组装
	cabac          *cabacEncoder  // 当前 slice 的 CABAC 状态；CAVLC 模式为 nil
	cabacScratch   *cabacEncoder  // 跨 slice 复用的 CABAC 状态与输出缓冲
	cabacLeft      cabacMBState   // 当前宏块左邻的 CABAC 语法状态
	cabacLeftValid bool           // 左邻是否与当前 slice 相邻
	cabacTop       []cabacMBState // 上一行各列宏块的 CABAC 语法状态
	cabacPrevDQP   bool           // 前一宏块是否写过非零 mb_qp_delta
	cabacPrevType  int            // 前一宏块类型，用于 mb_qp_delta 上下文
	cabacPrevCBP   int            // 前一宏块 CBP，用于 mb_qp_delta 上下文

	scratch  scratchT // 当前 MB 暂存区
	runParam RunParam // 运行参数副本

	// 连续 IDR 必须使用不同的 idr_pic_id,除非中间有 P 帧
	nextIdrPicId uint8

	pbest []uint8 // 当前宏块最优预测器
	ptest []uint8 // 待测预测器

	mvClusters [2]Point // MV 聚类(预测用)

	shortTermUsed int // 短期参考缓冲占用标志(MMCO 1 用)
}
