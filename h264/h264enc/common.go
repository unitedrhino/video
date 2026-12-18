package h264enc

// 基础类型与常量,对应 minih264e.h 的公共定义。
// 命名约定:类型保留 C 语义,字段名与 C 结构一一对应(驼峰化),便于移植对拍。

// 邻块可用性标志位(C 505-509 行),intra/deblock 判定邻居可用性时使用。
const (
	availTR = 8 // 右上邻可用
	availTL = 4 // 左上邻可用
	availL  = 2 // 左邻可用
	availT  = 1 // 上邻可用
)

// 位流 32 位字宽(对应 C bs_item_t = uint32_t)。
const bsBits = 32

// Point 运动向量或宽高二元组(对应 C point_t)。
// C 版以 union 提供打包比较,Go 版直接按字段比较/运算,语义等价。
type Point struct {
	X int16 // 水平或宽
	Y int16 // 垂直或高
}

// Rectangle 矩形框(对应 C rectangle_t),用于 MV 活动范围限制。
type Rectangle struct {
	TL Point // 左上角
	BR Point // 右下角
}

// quantT 4x4 块的量化/反量化双表示(对应 C quant_t)。
type quantT struct {
	qv [16]int16 // 量化系数
	dq [16]int16 // 反量化系数
}

// scratchT 当前宏块编码的暂存区(对应 C scratch_t / H264E_scratch_tag)。
type scratchT struct {
	mbPixInp   [256]uint8     // 输入宏块缓存
	mbPixStore [4 * 256]uint8 // 预测变体存放

	dcy [16]int16  // Y 直流
	qy  [16]quantT // Y 的 16 个 4x4 块

	dcu [16]int16 // U 直流(前 4 个有效)
	qu  [4]quantT // U 的 4 个 4x4 块

	dcv [16]int16 // V 直流(前 4 个有效)
	qv  [4]quantT // V 的 4 个 4x4 块

	quantDc  [16]int16 // Y 量化直流
	quantDcU [4]int16  // U 量化直流
	quantDcV [4]int16  // V 量化直流

	nzMask uint16 // 非零 4x4 块的位标志
}

// deblockFilterT 帧级去块滤波上下文(对应 C deblock_filter_t)。
// dfMv 为当前宏块及上/左边界 4x4 子块的 MV,5x5 阵列去掉左上格:
//
//	T0 T1 T2 T4
//	L0 i0 i1 i2 i3
//	L1 ...
//
// dfQP/mbType 在标准时序下同时服务两个用途:
//  1. 编码期按行维护当前行宏块 QP/类型,供下一行宏块的顶边界参数计算
//     (dfStrength 读 mbType[mbx] 判上邻帧内,dfRecordParams 读 dfQP[mbx] 取上邻 QP);
//  2. 滤波重放期的行状态已由 dfStrength 在编码期完整消费,不再需要。
type deblockFilterT struct {
	dfMv     [24]Point
	dfQP     []uint8 // 当前行宏块的 QP
	mbType   []int8  // 当前行宏块的类型
	nzflag   uint32  // 非零 4x4 块位标志(左邻)
	dfNzflag []uint8 // 非零 4x4 块位标志(上邻,仅低 4 位有效)

	// 帧级去块重放缓冲(标准时序修复):逐宏块滤波参数在编码期记录,
	// 一帧全部宏块重构完成后按光栅序重放滤波(见 deblockPicture)。
	// par 为每宏块 deblockParamsT(含 strength/alpha/beta/tc0 与色度 QP),
	// parValid 标记对应宏块参数已记录(VBV 透明帧无编码宏块时不滤波)。
	par      []deblockParamsT
	parValid []bool
}

// deblockParamsT 当前宏块的去块滤波参数(对应 C deblock_params_t)。
type deblockParamsT struct {
	strength32 [8]uint32 // 4 列 + 4 行的强度
	tc0        [32]uint8 // 4 列 + 4 行的 TC0 参数
	alpha      [4]uint8  // 边界/内部的 alpha
	beta       [4]uint8  // 边界/内部的 beta
	// qpC 色度轮 QP 三元组(当前/左邻/上邻,经 qpy2qpc 映射)。
	// 去块滤波推迟到帧级重放时,亮度参数已在编码期算好存入本结构,
	// 色度参数在滤波时用 qpC 重算(见 mbDeblockFilterAt)。
	qpC [3]uint8
}

// IoYuv 平面 YUV420 图像描述(对应 C H264E_io_yuv_t)。
type IoYuv struct {
	Yuv    [3][]byte // Y/U/V 三个平面
	Stride [3]int    // 各平面行跨度
}

// qdat 内的偏移常量(C 706-713 行宏),码控向底层量化函数传递参数的布局。
const (
	offsRndInter    = 6  // 帧间舍入因子
	offsRndIntra    = 7  // 帧内舍入因子
	offsThrInter    = 8  // 帧间零系数阈值
	offsThr2Inter   = 9  // 帧间第二零系数阈值
	offsThr1Off     = 10 // 色度阈值区起始
	offsThr2Off     = 18 // 色度第二阈值区起始
	offsQuantVect   = 26 // 量化乘子区起始
	offsDequantVect = 34 // 反量化乘子区起始
)

// qdatLen rc.qdat 第二维长度:C uint16_t qdat[2][6+2+2+8+8+8+8]。
const qdatLen = 42

// planeOrigin 返回平面切片中图像原点的偏移(guard 边界扩展区之后)。
// 对应 C io_yuv_set_pointers 的 frm->yuv[i] = base + (s+1)*guard:
// Y 平面 guard 为 16,色度减半为 8。
func planeOrigin(frm *IoYuv, c int) int {
	guard := 16
	if c > 0 {
		guard = 8
	}
	return (frm.Stride[c] + 1) * guard
}

// decMb 返回重建帧 dec 中当前宏块平面的起点切片。
//
// 约定:dec.Yuv 恒为帧基址(不随宏块推进),按宏块坐标定位;
// deblock 等需要相对偏移访问上/左邻的模块依赖此约定,
// 切片基于帧基址,较小的负相对偏移仍落在切片内,不会越界。
// 常规 const_input 平面需加 (stride+1)*guard 原点偏移;并行 slice 的 decBand
// 平面只含本 slice 行带且 mby 改为局部行坐标,不含 guard。复用模式平面原点为 0。
func decMb(enc *encoderT, i int) []uint8 {
	off := 0
	row := enc.mb.y
	if enc.slice.decBand {
		row -= enc.slice.startRow
	} else if enc.param.ConstInputFlag != 0 {
		off = planeOrigin(&enc.dec, i)
	}
	if i == 0 {
		return enc.dec.Yuv[0][off+row*16*enc.dec.Stride[0]+enc.mb.x*16:]
	}
	return enc.dec.Yuv[i][off+row*8*enc.dec.Stride[i]+enc.mb.x*8:]
}
