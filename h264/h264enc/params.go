package h264enc

// 编码器创建与运行时参数,对应 C H264E_create_param_t / H264E_run_param_t。
// 移植裁剪:SVC 层数、多线程回调、降噪开关、long-term reference 相关项不暴露。

// 帧类型常量(对应 C H264E_FRAME_TYPE_*)。
// 裁剪说明:Golden/Recovery/Custom 依赖 long-term reference,本期仅支持 Default/Key/I/P。
const (
	frameTypeDefault = 0 // 按 GOP 规则决定
	frameTypeKey     = 6 // 随机接入点:SPS+PPS+IDR
	frameTypeI       = 5 // 帧内帧
	frameTypeP       = 2 // 帧间预测帧
)

// 速度档位(对应 C H264E_SPEED_*)。
const (
	speedSlowest  = 0 // 全部编码工具
	speedBalanced = 5
	speedFastest  = 10 // 最少编码工具
)

// 错误码(对应 C H264E_STATUS_*)。
const (
	statusSuccess           = 0
	statusBadArgument       = 1
	statusBadParameter      = 2
	statusBadFrameType      = 3
	statusSizeNotMultiple16 = 4
	statusSizeNotMultiple2  = 5
	statusBadLumaAlign      = 6
	statusBadLumaStride     = 7
	statusBadChromaAlign    = 8
	statusBadChromaStride   = 9
)

// CreateParam 编码器创建参数(对应 C H264E_create_param_t)。
type CreateParam struct {
	Width      int // 帧宽,须为 16 的倍数(非对齐尺寸由 crop 逻辑处理)
	Height     int // 帧高,须为 16 的倍数
	GOP        int // GOP 大小(关键帧周期);0 = 仅首帧为关键帧(无限 GOP);1 = 仅帧内帧
	SliceCount int // 固定行 slice 数:0/1 为单 slice,2/4 启用并行;行数不足时回退单 slice

	VBVSizeBytes              int // VBV 缓冲大小,字节;0 = 禁用 VBV 模型
	VBVOverflowEmptyFrameFlag int // 置位:VBV 溢出时产出透明帧
	VBVUnderflowStuffingFlag  int // 置位:VBV 欠载时用 stuffing 维持最小码率
	FineRateControlFlag       int // 置位:宏块级码控(码率精度高);否则帧级(质量好)
	ConstInputFlag            int // 置位:不改写输入,额外分配帧缓冲
	// CABAC 启用 H.264 Main profile 的 CABAC 熵编码；false 保持 Baseline/CAVLC。
	CABAC bool
	// FullRange 标记输入 YUV 为全范围，并在 SPS VUI 中写入 video_full_range_flag。
	FullRange bool

	SPSID int // SPS 标识
}

// RunParam 单帧编码的运行时参数(对应 C H264E_run_param_t)。
type RunParam struct {
	EncodeSpeed int  // 速度/质量权衡:0 质量最好
	PreferSkip  bool // 提高跳过阈值以减少帧间搜索和残差编码，可能损失细节。
	SkipSAD     bool // PreferSkip 下同时限制最大与总 SAD，避免接受局部误差过大的块。

	FrameType         int  // 帧类型覆盖(frameType*);0 = 按 GOP 规则
	DesiredFrameBytes int  // 目标帧大小,典型 = 码率/帧率;0 = 不限制
	QPMin             int  // 最小量化参数,范围 [10; qp_max]
	QPMax             int  // 最大量化参数,范围 [qp_min; 51]
	DesiredNaluBytes  int  // 目标 NALU 大小,超过即切分;0 = 单 NALU
	Deblock           bool // 显式启用去块滤波,解除 EncodeSpeed 8/10 的默认禁用;false = 保持速度档默认行为
}

// statusError 将 C 错误码转为 error;0 表示成功返回 nil。
type statusError int

func (s statusError) Error() string {
	switch int(s) {
	case statusSuccess:
		return "success"
	case statusBadArgument:
		return "bad argument"
	case statusBadParameter:
		return "bad parameter"
	case statusBadFrameType:
		return "bad frame type"
	case statusSizeNotMultiple16:
		return "size not multiple of 16"
	case statusSizeNotMultiple2:
		return "size not multiple of 2"
	case statusBadLumaAlign:
		return "bad luma align"
	case statusBadLumaStride:
		return "bad luma stride"
	case statusBadChromaAlign:
		return "bad chroma align"
	case statusBadChromaStride:
		return "bad chroma stride"
	}
	return "unknown status"
}
