// Package h264dec 是 h264bsd(H.264 baseline 解码器)的纯 Go 逐行移植。
//
// 本文件是解码器移植的"类型地基":集中翻译 .reference/h264bsd/src/ 下全部 .h
// 头文件中的类型定义、枚举与宏常量,供后续各 .c 模块的函数翻译代理统一引用。
// 本文件不翻译任何函数体;头文件中的 static inline 小函数与简单表达式宏
// 以 Go 内联函数形式保留在文件末尾。
//
// 来源:Ported from h264bsd (Android Open Source Project, Apache 2.0) via oneam/h264bsd。
//
// 翻译约定(后续代理必须遵循,保证全包一致):
//   - 基础类型别名:u32/i32/u16/i16/u8/i8 与 C 逐字对应;u16x/i16x 为 16 位平台
//     专用别名,C 源中未被解码器代码使用,不设别名,按约定一律以 uint32/int32 表达。
//   - 结构体:xxx_t → XxxT,字段名保留 C 的大小写语义并首字母大写。
//   - 指针字段:C 结构体指针 → *T;C 标量指针(u8*/u32*/i32*,缓冲区或动态数组
//     语义)→ 切片 []T;定长数组 → [N]T;定长指针数组 → [N][]T;结构体指针数组
//     → [N]*T;二维数组 → [N][M]T。
//   - 枚举:带 typedef 的 xxx_e → XxxE 命名类型 + 类型化常量;匿名枚举 → 无类型
//     常量块。所有枚举值与 #define 宏一律保留 C 原下划线大写名(与宏规则统一,
//     便于与 C 源逐字对拍;H264BSD_RDY 等亦不做驼峰化,引用时照抄 C 名)。
//   - 编译配置:取默认构建路径(H264DEC_OMXDL/H264DEC_NEON/H264DEC_TRACE 等
//     条件编译分支均不启用),residual/mbStorage 的 totalCoeff 取 i16[27] 分支。
package h264dec

// ---------------------------------------------------------------------------
// 基础类型别名(C: basetype.h 29-42 行)
// ---------------------------------------------------------------------------

// u8 无符号 8 位整数,对应 C u8(C: basetype.h 29 行)。
type u8 = uint8

// i8 有符号 8 位整数,对应 C i8(C: basetype.h 30 行)。
type u16 = uint16

// i16 有符号 16 位整数,对应 C i16(C: basetype.h 32 行)。
type i16 = int16

// u32 无符号 32 位整数,对应 C u32(C: basetype.h 33 行)。
type u32 = uint32

// i32 有符号 32 位整数,对应 C i32(C: basetype.h 34 行)。
type i32 = int32

// 以下为 C 条件编译别名(C: basetype.h 36-42 行):u16x/i16x 仅 16 位平台启用
// 16 位定义,本移植目标平台一律按 32 位处理,故不设别名,直接使用 u32/i32。

// ---------------------------------------------------------------------------
// 模块容量常量(C: h264bsd_cfg.h 44-47 行)
// ---------------------------------------------------------------------------

const MAX_NUM_REF_PICS = 16        // 参考帧列表最大数量
const MAX_NUM_SLICE_GROUPS = 8     // slice 组最大数量
const MAX_NUM_SEQ_PARAM_SETS = 32  // SPS 存储槽位数
const MAX_NUM_PIC_PARAM_SETS = 256 // PPS 存储槽位数

// ---------------------------------------------------------------------------
// 解码器返回值(C: h264bsd_decoder.h 45-52 行匿名枚举)
// ---------------------------------------------------------------------------

const (
	H264BSD_RDY             = iota // 0: 本次调用无输出,解码器就绪
	H264BSD_PIC_RDY                // 1: 有一帧完整图像可输出
	H264BSD_HDRS_RDY               // 2: 解析出新参数集,待激活
	H264BSD_ERROR                  // 3: 一般性流错误
	H264BSD_PARAM_SET_ERROR        // 4: 参数集错误
	H264BSD_MEMALLOC_ERROR         // 5: 内存分配失败
)

// ---------------------------------------------------------------------------
// NAL 单元(C: h264bsd_nal_unit.h)
// ---------------------------------------------------------------------------

// NalUnitTypeE NAL 单元类型(C: h264bsd_nal_unit.h 51-62 行 nalUnitType_e)。
type NalUnitTypeE = u32

const (
	NAL_CODED_SLICE           NalUnitTypeE = 1  // 非 IDR slice
	NAL_CODED_SLICE_IDR       NalUnitTypeE = 5  // IDR slice
	NAL_SEI                   NalUnitTypeE = 6  // 补充增强信息
	NAL_SEQ_PARAM_SET         NalUnitTypeE = 7  // 序列参数集
	NAL_PIC_PARAM_SET         NalUnitTypeE = 8  // 图像参数集
	NAL_ACCESS_UNIT_DELIMITER NalUnitTypeE = 9  // 访问单元定界符
	NAL_END_OF_SEQUENCE       NalUnitTypeE = 10 // 序列结束
	NAL_END_OF_STREAM         NalUnitTypeE = 11 // 流结束
	NAL_FILLER_DATA           NalUnitTypeE = 12 // 填充数据
	NAL_MAX_TYPE_VALUE        NalUnitTypeE = 31 // NAL 类型合法上界
)

// NalUnitT NAL 单元头信息(C: h264bsd_nal_unit.h 64-68 行 nalUnit_t)。
type NalUnitT struct {
	NalUnitType NalUnitTypeE // NAL 单元类型
	NalRefIdc   u32          // 参考优先级(nal_ref_idc)
}

// ---------------------------------------------------------------------------
// 流数据(C: h264bsd_stream.h)
// ---------------------------------------------------------------------------

// StrmDataT 位流读取游标(C: h264bsd_stream.h 46-53 行 strmData_t)。
type StrmDataT struct {
	PStrmBuffStart   []u8 // 位流缓冲区起始(切片自缓冲区头部起)
	PStrmCurrPos     []u8 // 当前读取位置(切片游标,随读取向后推进)
	BitPosInWord     u32  // 当前字节内的位偏移
	StrmBuffSize     u32  // 位流缓冲区大小(字节)
	StrmBuffReadBits u32  // 已从缓冲区读取的总位数
}

// ---------------------------------------------------------------------------
// VUI 参数(C: h264bsd_vui.h)
// ---------------------------------------------------------------------------

const MAX_CPB_CNT = 32 // CPB(编码图像缓冲区)条目上限(C: h264bsd_vui.h 43 行)

// 采样宽高比枚举(C: h264bsd_vui.h 50-67 行匿名枚举),ASPECT_RATIO_M_N 表示 M:N。
const (
	ASPECT_RATIO_UNSPECIFIED  = 0
	ASPECT_RATIO_1_1          = 1
	ASPECT_RATIO_12_11        = 2
	ASPECT_RATIO_10_11        = 3
	ASPECT_RATIO_16_11        = 4
	ASPECT_RATIO_40_33        = 5
	ASPECT_RATIO_24_11        = 6
	ASPECT_RATIO_20_11        = 7
	ASPECT_RATIO_32_11        = 8
	ASPECT_RATIO_80_33        = 9
	ASPECT_RATIO_18_11        = 10
	ASPECT_RATIO_15_11        = 11
	ASPECT_RATIO_64_33        = 12
	ASPECT_RATIO_160_99       = 13
	ASPECT_RATIO_EXTENDED_SAR = 255 // 扩展 SAR,sarWidth/sarHeight 显式给出
)

// HrdParametersT 假想参考解码器 HRD 参数(C: h264bsd_vui.h 70-82 行 hrdParameters_t)。
type HrdParametersT struct {
	CpbCnt                       u32              // CPB 条目数
	BitRateScale                 u32              // 比特率放大指数
	CpbSizeScale                 u32              // CPB 容量放大指数
	BitRateValue                 [MAX_CPB_CNT]u32 // 各 CPB 比特率
	CpbSizeValue                 [MAX_CPB_CNT]u32 // 各 CPB 容量
	CbrFlag                      [MAX_CPB_CNT]u32 // 各 CPB 是否 CBR
	InitialCpbRemovalDelayLength u32              // 初始 CPB 移除延迟位长
	CpbRemovalDelayLength        u32              // CPB 移除延迟位长
	DpbOutputDelayLength         u32              // DPB 输出延迟位长
	TimeOffsetLength             u32              // 时间偏移位长
}

// VuiParametersT VUI 参数集(C: h264bsd_vui.h 85-121 行 vuiParameters_t)。
type VuiParametersT struct {
	AspectRatioPresentFlag         u32            // 宽高比信息存在标志
	AspectRatioIdc                 u32            // 宽高比索引
	SarWidth                       u32            // SAR 宽
	SarHeight                      u32            // SAR 高
	OverscanInfoPresentFlag        u32            // 过扫描信息存在标志
	OverscanAppropriateFlag        u32            // 过扫描适用标志
	VideoSignalTypePresentFlag     u32            // 视频信号类型存在标志
	VideoFormat                    u32            // 视频格式
	VideoFullRangeFlag             u32            // 全量程标志
	ColourDescriptionPresentFlag   u32            // 色彩描述存在标志
	ColourPrimaries                u32            // 色彩基色
	TransferCharacteristics        u32            // 传递特性
	MatrixCoefficients             u32            // 矩阵系数
	ChromaLocInfoPresentFlag       u32            // 色度定位信息存在标志
	ChromaSampleLocTypeTopField    u32            // 顶场色度采样定位
	ChromaSampleLocTypeBottomField u32            // 底场色度采样定位
	TimingInfoPresentFlag          u32            // 时序信息存在标志
	NumUnitsInTick                 u32            // 时基分子
	TimeScale                      u32            // 时基分母
	FixedFrameRateFlag             u32            // 固定帧率标志
	NalHrdParametersPresentFlag    u32            // NAL HRD 参数存在标志
	NalHrdParameters               HrdParametersT // NAL HRD 参数
	VclHrdParametersPresentFlag    u32            // VCL HRD 参数存在标志
	VclHrdParameters               HrdParametersT // VCL HRD 参数
	LowDelayHrdFlag                u32            // HRD 低延迟标志
	PicStructPresentFlag           u32            // 图像结构存在标志
	BitstreamRestrictionFlag       u32            // 码流限制存在标志
	MotionVectorsOverPicBoundaries u32            // MV 越界允许标志
	MaxBytesPerPicDenom            u32            // 每图字节数上限分母
	MaxBitsPerMbDenom              u32            // 每 MB 位数上限分母
	Log2MaxMvLengthHorizontal      u32            // 水平 MV 最大位长 log2
	Log2MaxMvLengthVertical        u32            // 垂直 MV 最大位长 log2
	NumReorderFrames               u32            // 可重排帧数
	MaxDecFrameBuffering           u32            // 最大解码帧缓冲数
}

// ---------------------------------------------------------------------------
// 序列参数集(C: h264bsd_seq_param_set.h)
// ---------------------------------------------------------------------------

// SeqParamSetT 从码流解码出的序列参数集(C: h264bsd_seq_param_set.h 50-75 行 seqParamSet_t)。
type SeqParamSetT struct {
	ProfileIdc                     u32             // 档次 ID
	LevelIdc                       u32             // 级别 ID
	SeqParameterSetId              u32             // SPS ID
	MaxFrameNum                    u32             // frameNum 最大值
	PicOrderCntType                u32             // POC 计算类型
	MaxPicOrderCntLsb              u32             // POC lsb 最大值
	DeltaPicOrderAlwaysZeroFlag    u32             // deltaPicOrder 恒零标志
	OffsetForNonRefPic             i32             // 非参考帧 POC 偏移
	OffsetForTopToBottomField      i32             // 顶底场 POC 偏移
	NumRefFramesInPicOrderCntCycle u32             // POC 周期参考帧数
	OffsetForRefFrame              []i32           // POC 周期偏移数组(动态分配)
	NumRefFrames                   u32             // 最大参考帧数
	GapsInFrameNumValueAllowedFlag u32             // 允许 frameNum 空洞标志
	PicWidthInMbs                  u32             // 图像宽度(MB 为单位)
	PicHeightInMbs                 u32             // 图像高度(MB 为单位)
	FrameCroppingFlag              u32             // 裁剪标志
	FrameCropLeftOffset            u32             // 左裁剪量
	FrameCropRightOffset           u32             // 右裁剪量
	FrameCropTopOffset             u32             // 顶裁剪量
	FrameCropBottomOffset          u32             // 底裁剪量
	VuiParametersPresentFlag       u32             // VUI 存在标志
	VuiParameters                  *VuiParametersT // VUI 参数(存在时分配)
	MaxDpbSize                     u32             // 本档次/分辨率下 DPB 容量上限
}

// ---------------------------------------------------------------------------
// 图像参数集(C: h264bsd_pic_param_set.h)
// ---------------------------------------------------------------------------

// PicParamSetT 从码流解码出的图像参数集(C: h264bsd_pic_param_set.h 48-68 行 picParamSet_t)。
type PicParamSetT struct {
	PicParameterSetId                  u32   // PPS ID
	SeqParameterSetId                  u32   // 引用的 SPS ID
	PicOrderPresentFlag                u32   // 图像顺序计数存在标志
	NumSliceGroups                     u32   // slice 组数量
	SliceGroupMapType                  u32   // slice 组映射类型
	RunLength                          []u32 // 前景/背景运行长度数组(类型 0 动态分配)
	TopLeft                            []u32 // 矩形组左上坐标(类型 2 动态分配)
	BottomRight                        []u32 // 矩形组右下坐标(类型 2 动态分配)
	SliceGroupChangeDirectionFlag      u32   // 变换方向标志
	SliceGroupChangeRate               u32   // 变换速率
	PicSizeInMapUnits                  u32   // 映射单元总数
	SliceGroupId                       []u32 // 映射单元 → slice 组表(动态分配)
	NumRefIdxL0Active                  u32   // L0 参考列表活跃数量
	PicInitQp                          u32   // 初始量化参数
	ChromaQpIndexOffset                i32   // 色度 QP 偏移
	DeblockingFilterControlPresentFlag u32   // 去块滤波控制存在标志
	ConstrainedIntraPredFlag           u32   // 受限帧内预测标志
	RedundantPicCntPresentFlag         u32   // 冗余图像计数存在标志
}

// ---------------------------------------------------------------------------
// slice 头(C: h264bsd_slice_header.h)
// ---------------------------------------------------------------------------

// slice 类型枚举(C: h264bsd_slice_header.h 47-50 行匿名枚举)。
const (
	P_SLICE = 0 // P slice 基准类型值(实际类型 0 与 5)
	I_SLICE = 2 // I slice 基准类型值(实际类型 2 与 7)
)

// NO_LONG_TERM_FRAME_INDICES 长期帧索引的"无"哨兵值(C: h264bsd_slice_header.h 52 行匿名枚举)。
const NO_LONG_TERM_FRAME_INDICES = 0xFFFF

// RefPicListReorderingOperationT 单次参考帧列表重排操作(C: h264bsd_slice_header.h 67-72 行 refPicListReorderingOperation_t)。
type RefPicListReorderingOperationT struct {
	ReorderingOfPicNumsIdc u32 // 重排操作码
	AbsDiffPicNum          u32 // 绝对差分图像序号
	LongTermPicNum         u32 // 长期图像号
}

// RefPicListReorderingT 参考帧列表重排命令集(C: h264bsd_slice_header.h 75-79 行 refPicListReordering_t)。
type RefPicListReorderingT struct {
	RefPicListReorderingFlagL0 u32 // L0 重排标志
	// Command 重排命令列表,末位为终止命令(C: command[MAX_NUM_REF_PICS+1])
	Command [MAX_NUM_REF_PICS + 1]RefPicListReorderingOperationT
}

// MemoryManagementOperationT 单次 DPB 内存管理控制操作(C: h264bsd_slice_header.h 82-89 行 memoryManagementOperation_t)。
type MemoryManagementOperationT struct {
	MemoryManagementControlOperation u32 // MMCO 操作码
	DifferenceOfPicNums              u32 // 图像序号差
	LongTermPicNum                   u32 // 长期图像号
	LongTermFrameIdx                 u32 // 长期帧索引
	MaxLongTermFrameIdx              u32 // 长期帧索引上限
}

// MAX_NUM_MMC_OPERATIONS MMCO 命令最坏情况数量(C: h264bsd_slice_header.h 97 行),
// 末位预留给终止命令。
const MAX_NUM_MMC_OPERATIONS = 2*MAX_NUM_REF_PICS + 2 + 1

// DecRefPicMarkingT 解码参考图像标记数据(C: h264bsd_slice_header.h 100-106 行 decRefPicMarking_t)。
type DecRefPicMarkingT struct {
	NoOutputOfPriorPicsFlag       u32 // 前序图像不输出标志
	LongTermReferenceFlag         u32 // 当前图像标记为长期参考标志
	AdaptiveRefPicMarkingModeFlag u32 // 自适应标记模式标志
	// Operation MMCO 命令列表,末位为终止命令(C: operation[MAX_NUM_MMC_OPERATIONS])
	Operation [MAX_NUM_MMC_OPERATIONS]MemoryManagementOperationT
}

// SliceHeaderT 从码流解码出的 slice 头(C: h264bsd_slice_header.h 109-129 行 sliceHeader_t)。
type SliceHeaderT struct {
	FirstMbInSlice              u32                   // slice 首 MB 地址
	SliceType                   u32                   // slice 类型
	PicParameterSetId           u32                   // 引用的 PPS ID
	FrameNum                    u32                   // 帧号
	IdrPicId                    u32                   // IDR 图像 ID
	PicOrderCntLsb              u32                   // POC 低位
	DeltaPicOrderCntBottom      i32                   // 底场 POC 差分
	DeltaPicOrderCnt            [2]i32                // POC 差分列表
	RedundantPicCnt             u32                   // 冗余图像计数
	NumRefIdxActiveOverrideFlag u32                   // 覆盖参考数量标志
	NumRefIdxL0Active           u32                   // L0 活跃参考数
	SliceQpDelta                i32                   // slice 级 QP 增量
	DisableDeblockingFilterIdc  u32                   // 去块滤波禁用指示
	SliceAlphaC0Offset          i32                   // 滤波 alpha 偏移
	SliceBetaOffset             i32                   // 滤波 beta 偏移
	SliceGroupChangeCycle       u32                   // slice 组变换周期
	RefPicListReordering        RefPicListReorderingT // 参考帧列表重排
	DecRefPicMarking            DecRefPicMarkingT     // 参考图像标记
}

// ---------------------------------------------------------------------------
// 宏块层(C: h264bsd_macroblock_layer.h)
// ---------------------------------------------------------------------------

// MbTypeE 宏块类型(C: h264bsd_macroblock_layer.h 51-84 行 mbType_e)。
type MbTypeE = u32

const (
	P_Skip        MbTypeE = 0
	P_L0_16x16    MbTypeE = 1
	P_L0_L0_16x8  MbTypeE = 2
	P_L0_L0_8x16  MbTypeE = 3
	P_8x8         MbTypeE = 4
	P_8x8ref0     MbTypeE = 5
	I_4x4         MbTypeE = 6
	I_16x16_0_0_0 MbTypeE = 7
	I_16x16_1_0_0 MbTypeE = 8
	I_16x16_2_0_0 MbTypeE = 9
	I_16x16_3_0_0 MbTypeE = 10
	I_16x16_0_1_0 MbTypeE = 11
	I_16x16_1_1_0 MbTypeE = 12
	I_16x16_2_1_0 MbTypeE = 13
	I_16x16_3_1_0 MbTypeE = 14
	I_16x16_0_2_0 MbTypeE = 15
	I_16x16_1_2_0 MbTypeE = 16
	I_16x16_2_2_0 MbTypeE = 17
	I_16x16_3_2_0 MbTypeE = 18
	I_16x16_0_0_1 MbTypeE = 19
	I_16x16_1_0_1 MbTypeE = 20
	I_16x16_2_0_1 MbTypeE = 21
	I_16x16_3_0_1 MbTypeE = 22
	I_16x16_0_1_1 MbTypeE = 23
	I_16x16_1_1_1 MbTypeE = 24
	I_16x16_2_1_1 MbTypeE = 25
	I_16x16_3_1_1 MbTypeE = 26
	I_16x16_0_2_1 MbTypeE = 27
	I_16x16_1_2_1 MbTypeE = 28
	I_16x16_2_2_1 MbTypeE = 29
	I_16x16_3_2_1 MbTypeE = 30
	I_PCM         MbTypeE = 31
)

// SubMbTypeE P_8x8 分区子类型(C: h264bsd_macroblock_layer.h 86-91 行 subMbType_e)。
type SubMbTypeE = u32

const (
	P_L0_8x8 SubMbTypeE = 0
	P_L0_8x4 SubMbTypeE = 1
	P_L0_4x8 SubMbTypeE = 2
	P_L0_4x4 SubMbTypeE = 3
)

// MbPartModeE 宏块分区模式(C: h264bsd_macroblock_layer.h 93-98 行 mbPartMode_e)。
type MbPartModeE = u32

const (
	MB_P_16x16 MbPartModeE = iota // 0
	MB_P_16x8                     // 1
	MB_P_8x16                     // 2
	MB_P_8x8                      // 3
)

// SubMbPartModeE 子分区模式(C: h264bsd_macroblock_layer.h 100-105 行 subMbPartMode_e)。
type SubMbPartModeE = u32

const (
	MB_SP_8x8 SubMbPartModeE = iota // 0
	MB_SP_8x4                       // 1
	MB_SP_4x8                       // 2
	MB_SP_4x4                       // 3
)

// MbPartPredModeE 分区预测模式(C: h264bsd_macroblock_layer.h 107-111 行 mbPartPredMode_e)。
type MbPartPredModeE = u32

const (
	PRED_MODE_INTRA4x4   MbPartPredModeE = iota // 0
	PRED_MODE_INTRA16x16                        // 1
	PRED_MODE_INTER                             // 2
)

// MvT 运动向量,MvPrediction16x16 假定 MV 分量为 16 位(C: h264bsd_macroblock_layer.h 117-122 行 mv_t)。
type MvT struct {
	Hor i16 // 水平分量
	Ver i16 // 垂直分量
}

// MbPredT 宏块预测数据(C: h264bsd_macroblock_layer.h 124-131 行 mbPred_t)。
type MbPredT struct {
	PrevIntra4x4PredModeFlag [16]u32 // 4x4 帧内预测模式覆盖标志
	RemIntra4x4PredMode      [16]u32 // 4x4 帧内预测模式余量
	IntraChromaPredMode      u32     // 色度帧内预测模式
	RefIdxL0                 [4]u32  // L0 参考索引
	MvdL0                    [4]MvT  // L0 运动向量差分
}

// SubMbPredT 8x8 子分区预测数据(C: h264bsd_macroblock_layer.h 133-138 行 subMbPred_t)。
type SubMbPredT struct {
	SubMbType [4]SubMbTypeE // 各 8x8 分区子类型
	RefIdxL0  [4]u32        // 各 8x8 分区 L0 参考索引
	MvdL0     [4][4]MvT     // 各分区各子块 L0 运动向量差分
}

// ResidualT 残差解码数据(C: h264bsd_macroblock_layer.h 140-150 行 residual_t,
// 非 H264DEC_OMXDL 配置路径)。
type ResidualT struct {
	TotalCoeff [27]i16     // 各块非零系数个数
	Level      [26][16]i32 // 各块反量化前系数电平
	CoeffMap   [24]u32     // 各块系数位置位图
}

// MacroblockLayerT 完整宏块层语法结构(C: h264bsd_macroblock_layer.h 152-160 行 macroblockLayer_t)。
type MacroblockLayerT struct {
	MbType            MbTypeE    // 宏块类型
	CodedBlockPattern u32        // 编码块模式
	MbQpDelta         i32        // QP 增量
	MbPred            MbPredT    // 宏块预测数据
	SubMbPred         SubMbPredT // 子分区预测数据
	Residual          ResidualT  // 残差数据
}

// MbStorageT 单个宏块的持久解码状态(C: h264bsd_macroblock_layer.h 162-185 行 mbStorage_t,
// 非 H264DEC_OMXDL 配置路径)。
type MbStorageT struct {
	MbType                     MbTypeE     // 宏块类型
	SliceId                    u32         // 所属 slice ID
	DisableDeblockingFilterIdc u32         // 去块滤波禁用指示
	FilterOffsetA              i32         // 滤波偏移 A(alpha)
	FilterOffsetB              i32         // 滤波偏移 B(beta)
	QpY                        u32         // 亮度 QP
	ChromaQpIndexOffset        i32         // 色度 QP 偏移
	TotalCoeff                 [27]i16     // 各块非零系数个数
	Intra4x4PredMode           [16]u8      // 4x4 帧内预测模式
	RefPic                     [4]u32      // 分区参考图像索引
	RefAddr                    [4][]u8     // 分区参考图像数据地址
	Mv                         [16]MvT     // 4x4 子块运动向量
	Decoded                    u32         // 已解码标志
	MbA                        *MbStorageT // 左邻宏块
	MbB                        *MbStorageT // 上邻宏块
	MbC                        *MbStorageT // 右上邻宏块
	MbD                        *MbStorageT // 左上邻宏块
}

// ---------------------------------------------------------------------------
// 邻居宏块(C: h264bsd_neighbour.h)
// ---------------------------------------------------------------------------

// NeighbourMbE 邻居宏块方位标识(C: h264bsd_neighbour.h 43-50 行 neighbourMb_e)。
type NeighbourMbE = u32

const (
	MB_A    NeighbourMbE = 0    // 左邻
	MB_B    NeighbourMbE = 1    // 上邻
	MB_C    NeighbourMbE = 2    // 右上邻
	MB_D    NeighbourMbE = 3    // 左上邻
	MB_CURR NeighbourMbE = 4    // 当前宏块
	MB_NA   NeighbourMbE = 0xFF // 无可用邻居
)

// NeighbourT 4x4 块邻居定位(C: h264bsd_neighbour.h 56-60 行 neighbour_t)。
type NeighbourT struct {
	Mb    NeighbourMbE // 邻居宏块方位
	Index u8           // 邻居宏块内 4x4 块索引
}

// ---------------------------------------------------------------------------
// 解码图像缓冲区 DPB(C: h264bsd_dpb.h)
// ---------------------------------------------------------------------------

// DpbPictureStatusE 缓冲图像状态(C: h264bsd_dpb.h 49-54 行 dpbPictureStatus_e)。
type DpbPictureStatusE = u32

const (
	UNUSED       DpbPictureStatusE = iota // 0: 空闲槽位
	NON_EXISTING                          // 1: 已丢失的标记占位图像
	SHORT_TERM                            // 2: 短期参考
	LONG_TERM                             // 3: 长期参考
)

// DpbPictureT 缓冲区中的一帧图像(C: h264bsd_dpb.h 57-68 行 dpbPicture_t)。
type DpbPictureT struct {
	Data           []u8              // 像素数据(pAllocatedData 的 16 字节对齐视图)
	PAllocatedData []u8              // 实际分配的缓冲区(size+15 字节)
	PicNum         i32               // 图像序号
	FrameNum       u32               // 帧号
	PicOrderCnt    i32               // POC
	Status         DpbPictureStatusE // 参考状态
	ToBeDisplayed  u32               // 待输出标志
	PicId          u32               // 应用层图像 ID
	NumErrMbs      u32               // 错误宏块数
	IsIdr          u32               // IDR 标志
}

// DpbOutPictureT DPB 输出图像描述(C: h264bsd_dpb.h 71-76 行 dpbOutPicture_t)。
type DpbOutPictureT struct {
	Data      []u8 // 像素数据
	PicId     u32  // 应用层图像 ID
	NumErrMbs u32  // 错误宏块数
	IsIdr     u32  // IDR 标志
}

// DpbStorageT 解码图像缓冲区(C: h264bsd_dpb.h 79-96 行 dpbStorage_t)。
type DpbStorageT struct {
	Buffer              []DpbPictureT    // 图像槽位数组(动态分配 dpbSize+1)
	List                []*DpbPictureT   // 参考列表(指向 Buffer 元素,动态分配)
	CurrentOut          *DpbPictureT     // 当前输出图像
	OutBuf              []DpbOutPictureT // 输出队列(动态分配)
	NumOut              u32              // 输出队列长度
	OutIndex            u32              // 输出读取位置
	MaxRefFrames        u32              // 参考帧上限
	DpbSize             u32              // DPB 容量
	MaxFrameNum         u32              // frameNum 最大值
	MaxLongTermFrameIdx u32              // 长期帧索引上限
	NumRefFrames        u32              // 参考帧数
	Fullness            u32              // 当前缓冲占用
	PrevRefFrameNum     u32              // 上一参考帧号
	LastContainsMmco5   u32              // 上一帧含 MMCO5 标志
	NoReordering        u32              // 应用层禁止重排标志
	Flushed             u32              // 已冲刷标志
}

// ---------------------------------------------------------------------------
// 图像(C: h264bsd_image.h)
// ---------------------------------------------------------------------------

// ImageT 正在构建的输出图像(C: h264bsd_image.h 46-55 行 image_t)。
type ImageT struct {
	Data   []u8 // 像素缓冲区(YUV 平面连续存放)
	Width  u32  // 宽度(像素)
	Height u32  // 高度(像素)
	Luma   []u8 // 当前 MB 亮度分量游标(随 MB 推进)
	Cb     []u8 // 当前 MB 色度 Cb 游标
	Cr     []u8 // 当前 MB 色度 Cr 游标
}

// ---------------------------------------------------------------------------
// 图像顺序计数 POC(C: h264bsd_pic_order_cnt.h)
// ---------------------------------------------------------------------------

// PocStorageT 上一帧图像的 POC 计算状态,前两个字段用于 POC 类型 0,
// 后两个字段用于类型 1/2(C: h264bsd_pic_order_cnt.h 53-59 行 pocStorage_t)。
type PocStorageT struct {
	PrevPicOrderCntLsb u32 // 上一帧 POC 低位
	PrevPicOrderCntMsb i32 // 上一帧 POC 高位
	PrevFrameNum       u32 // 上一帧帧号
	PrevFrameNumOffset u32 // 上一帧帧号偏移
}

// ---------------------------------------------------------------------------
// 解码器存储(C: h264bsd_storage.h)
// ---------------------------------------------------------------------------

// SliceStorageT 单个 slice 的解码进度状态(C: h264bsd_storage.h 55-60 行 sliceStorage_t)。
type SliceStorageT struct {
	SliceId       u32 // 当前 slice ID
	NumDecodedMbs u32 // 本 slice 已解码 MB 数
	LastMbAddr    u32 // 本 slice 最后一个 MB 地址
}

// AubCheckT 访问单元边界检测所需的历史参数(C: h264bsd_storage.h 63-72 行 aubCheck_t)。
type AubCheckT struct {
	NuPrev                     [1]NalUnitT // 上一 NAL 单元头
	PrevFrameNum               u32         // 上一帧号
	PrevIdrPicId               u32         // 上一 IDR 图像 ID
	PrevPicOrderCntLsb         u32         // 上一 POC 低位
	PrevDeltaPicOrderCntBottom i32         // 上一底场 POC 差分
	PrevDeltaPicOrderCnt       [2]i32      // 上一 POC 差分
	FirstCallFlag              u32         // 首次调用标志
}

// StorageT 单个解码器实例的全部状态(C: h264bsd_storage.h 75-152 行 storage_t)。
type StorageT struct {
	// 活跃参数集 ID 与指针(C: 77-84 行)
	OldSpsId    u32
	ActivePpsId u32
	ActiveSpsId u32
	ActivePps   *PicParamSetT
	ActiveSps   *SeqParamSetT
	Sps         [MAX_NUM_SEQ_PARAM_SETS]*SeqParamSetT // SPS 存储槽
	Pps         [MAX_NUM_PIC_PARAM_SETS]*PicParamSetT // PPS 存储槽

	// 当前 slice 组映射表,每个 slice 重新计算(C: 86-87 行)
	SliceGroupMap []u32

	PicSizeInMbs u32 // 图像大小(MB 数)

	// 整图所有 MB 成功解码后置位 → 冗余 slice 不再解码(C: 90-93 行)
	SkipRedundantSlices u32
	PicStarted          u32 // 当前图像已开始标志

	// 当前访问单元是否含有效 slice(C: 96-97 行)
	ValidSliceInAccessUnit u32

	// slice 解码进度信息(C: 99-100 行)
	Slice [1]SliceStorageT

	// 当前图像中被错误隐藏(concealed)的 MB 数(C: 102-103 行)
	NumConcealedMbs u32

	// 应用层给定的图像 ID(C: 105-106 行)
	CurrentPicId u32

	// 按 MB 的存储数组,大小由图像尺寸决定(C: 108-109 行)
	Mb []MbStorageT

	// 应用层设置的 noOutputReordering 标志(C: 111-112 行)
	NoReordering u32

	// DPB(C: 114-115 行)
	Dpb [1]DpbStorageT

	// POC 计算状态(C: 117-118 行)
	Poc [1]PocStorageT

	// 访问单元边界检测数据(C: 120-121 行)
	Aub [1]AubCheckT

	// 当前处理的图像(C: 123-124 行)
	CurrImage [1]ImageT

	// 最近一个有效 NAL 单元头(C: 126-127 行)
	PrevNalUnit [1]NalUnitT

	// slice 头:第一个存放最近成功解码的 slice 头,
	// 第二个仅在解码 slice 头过程中作临时存储(C: 129-132 行)
	SliceHeader [2]SliceHeaderT

	// 跨调用保留的旧流缓冲区信息,用于 h264bsdDecode 分段处理流缓冲区
	// (C: 134-139 行)
	PrevBufNotFinished u32
	PrevBufPointer     []u8
	PrevBytesConsumed  u32
	Strm               [1]StrmDataT

	// 宏块层工作结构:因体积过大不适合放栈上,改在堆上分配并挂在此处
	// (C: 141-144 行)
	MbLayer *MacroblockLayerT

	// 收到 HEADERS_RDY 返回后再激活参数集(C: 146-147 行)
	PendingActivation u32
	// 错误帧内隐藏策略:0 输出灰图,1 尽量复用前一帧(C: 148-149 行)
	IntraConcealmentFlag u32
	// YUV→RGBA 等格式转换的工作缓冲区(C: 150 行)
	ConversionBuffer []u32
	// 转换缓冲区大小(C: 151 行,C size_t)
	ConversionBufferSize int
}

// ---------------------------------------------------------------------------
// 解码容器(C: h264bsd_container.h)
// ---------------------------------------------------------------------------

// H264DEC_TRACE_STR_LEN trace 字符串长度上限(C: h264bsd_container.h 44 行);
// 仅 H264DEC_TRACE 调试构建使用,Go 版不启用,decContainer_t 不含对应 str 字段。
const H264DEC_TRACE_STR_LEN = 100

// decContainer_t.decStat 的匿名枚举值(C: h264bsd_container.h 52-56 行)。
const (
	UNINITIALIZED = 0 // 尚未初始化
	INITIALIZED   = 1 // 已初始化
	NEW_HEADERS   = 2 // 收到新参数集
)

// DecContainerT 解码器最外层容器(C: h264bsd_container.h 50-63 行 decContainer_t;
// H264DEC_TRACE 分支的 str 字段不启用)。
type DecContainerT struct {
	DecStat   u32      // 解码器状态(取 UNINITIALIZED/INITIALIZED/NEW_HEADERS)
	PicNumber u32      // 已输出图像计数
	Storage   StorageT // 核心解码状态
}

// ---------------------------------------------------------------------------
// SEI 补充增强信息结构(C: h264bsd_sei.h,仅结构体,函数由 sei.c 翻译代理处理)
// ---------------------------------------------------------------------------

const MAX_PAN_SCAN_CNT = 32        // 平移扫描矩形上限(C: h264bsd_sei.h 46 行)
const MAX_NUM_SPARE_PICS = 16      // 备用图像上限(C: h264bsd_sei.h 47 行)
const MAX_NUM_CLOCK_TS = 3         // 时间戳上限(C: h264bsd_sei.h 48 行)
const MAX_NUM_SUB_SEQ_LAYERS = 256 // 子序列层上限(C: h264bsd_sei.h 49 行)

// SeiBufferingPeriodT 缓冲周期 SEI(C: h264bsd_sei.h 55-60 行 seiBufferingPeriod_t)。
type SeiBufferingPeriodT struct {
	SeqParameterSetId            u32              // 引用的 SPS ID
	InitialCpbRemovalDelay       [MAX_CPB_CNT]u32 // 各 CPB 初始移除延迟
	InitialCpbRemovalDelayOffset [MAX_CPB_CNT]u32 // 各 CPB 初始移除延迟偏移
}

// SeiPicTimingT 图像时序 SEI(C: h264bsd_sei.h 62-83 行 seiPicTiming_t)。
type SeiPicTimingT struct {
	CpbRemovalDelay    u32                   // CPB 移除延迟
	DpbOutputDelay     u32                   // DPB 输出延迟
	PicStruct          u32                   // 图像结构
	ClockTimeStampFlag [MAX_NUM_CLOCK_TS]u32 // 各时间戳存在标志
	ClockTimeStamp     [MAX_NUM_CLOCK_TS]u32 // 时间戳
	CtType             [MAX_NUM_CLOCK_TS]u32 // 色度类型
	NuitFieldBasedFlag [MAX_NUM_CLOCK_TS]u32 // 场/帧单位标志
	CountingType       [MAX_NUM_CLOCK_TS]u32 // 计数类型
	FullTimeStampFlag  [MAX_NUM_CLOCK_TS]u32 // 完整时间戳标志
	DiscontinuityFlag  [MAX_NUM_CLOCK_TS]u32 // 不连续标志
	CntDroppedFlag     [MAX_NUM_CLOCK_TS]u32 // 计数丢失标志
	NFrames            [MAX_NUM_CLOCK_TS]u32 // 帧计数
	SecondsFlag        [MAX_NUM_CLOCK_TS]u32 // 秒存在标志
	SecondsValue       [MAX_NUM_CLOCK_TS]u32 // 秒值
	MinutesFlag        [MAX_NUM_CLOCK_TS]u32 // 分存在标志
	MinutesValue       [MAX_NUM_CLOCK_TS]u32 // 分值
	HoursFlag          [MAX_NUM_CLOCK_TS]u32 // 时存在标志
	HoursValue         [MAX_NUM_CLOCK_TS]u32 // 时值
	TimeOffset         [MAX_NUM_CLOCK_TS]i32 // 时间偏移
}

// SeiPanScanRectT 平移扫描矩形 SEI(C: h264bsd_sei.h 85-95 行 seiPanScanRect_t)。
type SeiPanScanRectT struct {
	PanScanRectId               u32                   // 矩形 ID
	PanScanRectCancelFlag       u32                   // 取消标志
	PanScanCnt                  u32                   // 矩形数量
	PanScanRectLeftOffset       [MAX_PAN_SCAN_CNT]i32 // 左偏移
	PanScanRectRightOffset      [MAX_PAN_SCAN_CNT]i32 // 右偏移
	PanScanRectTopOffset        [MAX_PAN_SCAN_CNT]i32 // 顶偏移
	PanScanRectBottomOffset     [MAX_PAN_SCAN_CNT]i32 // 底偏移
	PanScanRectRepetitionPeriod u32                   // 重复周期
}

// SeiUserDataRegisteredItuTT35T 注册用户数据 SEI(C: h264bsd_sei.h 97-103 行 seiUserDataRegisteredItuTT35_t)。
type SeiUserDataRegisteredItuTT35T struct {
	ItuTT35CountryCode              u32  // ITU-T T.35 国家码
	ItuTT35CountryCodeExtensionByte u32  // 国家码扩展字节
	ItuTT35PayloadByte              []u8 // 载荷字节
	NumPayloadBytes                 u32  // 载荷字节数
}

// SeiUserDataUnregisteredT 未注册用户数据 SEI(C: h264bsd_sei.h 105-110 行 seiUserDataUnregistered_t)。
type SeiUserDataUnregisteredT struct {
	UuidIsoIec11578     [4]u32 // UUID(128 位按 4×32 位拆分)
	UserDataPayloadByte []u8   // 载荷字节
	NumPayloadBytes     u32    // 载荷字节数
}

// SeiRecoveryPointT 恢复点 SEI(C: h264bsd_sei.h 112-118 行 seiRecoveryPoint_t)。
type SeiRecoveryPointT struct {
	RecoveryFrameCnt      u32 // 恢复帧计数
	ExactMatchFlag        u32 // 精确匹配标志
	BrokenLinkFlag        u32 // 断链标志
	ChangingSliceGroupIdc u32 // 变更 slice 组 ID
}

// SeiDecRefPicMarkingRepetitionT 参考图像标记重复 SEI(C: h264bsd_sei.h 120-125 行 seiDecRefPicMarkingRepetition_t)。
type SeiDecRefPicMarkingRepetitionT struct {
	OriginalIdrFlag  u32               // 原 IDR 标志
	OriginalFrameNum u32               // 原帧号
	DecRefPicMarking DecRefPicMarkingT // 重复的标记数据
}

// SeiSparePicT 备用图像 SEI(C: h264bsd_sei.h 127-138 行 seiSparePic_t)。
type SeiSparePicT struct {
	TargetFrameNum        u32                       // 目标帧号
	SpareFieldFlag        u32                       // 场级备用标志
	TargetBottomFieldFlag u32                       // 目标底场标志
	NumSparePics          u32                       // 备用图像数量
	DeltaSpareFrameNum    [MAX_NUM_SPARE_PICS]u32   // 备用帧号差分
	SpareBottomFieldFlag  [MAX_NUM_SPARE_PICS]u32   // 备用底场标志
	SpareAreaIdc          [MAX_NUM_SPARE_PICS]u32   // 备用区域类型
	SpareUnitFlag         [MAX_NUM_SPARE_PICS][]u32 // 各图备用单元标志位图
	ZeroRunLength         [MAX_NUM_SPARE_PICS][]u32 // 各图零游程位图
}

// SeiSceneInfoT 场景信息 SEI(C: h264bsd_sei.h 140-146 行 seiSceneInfo_t)。
type SeiSceneInfoT struct {
	SceneInfoPresentFlag u32 // 场景信息存在标志
	SceneId              u32 // 场景 ID
	SceneTransitionType  u32 // 场景切换类型
	SecondSceneId        u32 // 第二场景 ID
}

// SeiSubSeqInfoT 子序列信息 SEI(C: h264bsd_sei.h 148-157 行 seiSubSeqInfo_t)。
type SeiSubSeqInfoT struct {
	SubSeqLayerNum       u32 // 子序列层号
	SubSeqId             u32 // 子序列 ID
	FirstRefPicFlag      u32 // 首参考图标志
	LeadingNonRefPicFlag u32 // 前导非参考图标志
	LastPicFlag          u32 // 末图标志
	SubSeqFrameNumFlag   u32 // 子序列帧号存在标志
	SubSeqFrameNum       u32 // 子序列帧号
}

// SeiSubSeqLayerCharacteristicsT 子序列层特性 SEI(C: h264bsd_sei.h 159-165 行 seiSubSeqLayerCharacteristics_t)。
type SeiSubSeqLayerCharacteristicsT struct {
	NumSubSeqLayers        u32                         // 层数
	AccurateStatisticsFlag [MAX_NUM_SUB_SEQ_LAYERS]u32 // 精确统计标志
	AverageBitRate         [MAX_NUM_SUB_SEQ_LAYERS]u32 // 平均码率
	AverageFrameRate       [MAX_NUM_SUB_SEQ_LAYERS]u32 // 平均帧率
}

// SeiSubSeqCharacteristicsT 子序列特性 SEI(C: h264bsd_sei.h 167-181 行 seiSubSeqCharacteristics_t)。
type SeiSubSeqCharacteristicsT struct {
	SubSeqLayerNum         u32                         // 子序列层号
	SubSeqId               u32                         // 子序列 ID
	DurationFlag           u32                         // 时长存在标志
	SubSeqDuration         u32                         // 时长
	AverageRateFlag        u32                         // 平均速率存在标志
	AccurateStatisticsFlag u32                         // 精确统计标志
	AverageBitRate         u32                         // 平均码率
	AverageFrameRate       u32                         // 平均帧率
	NumReferencedSubseqs   u32                         // 引用子序列数
	RefSubSeqLayerNum      [MAX_NUM_SUB_SEQ_LAYERS]u32 // 引用层号
	RefSubSeqId            [MAX_NUM_SUB_SEQ_LAYERS]u32 // 引用子序列 ID
	RefSubSeqDirection     [MAX_NUM_SUB_SEQ_LAYERS]u32 // 引用方向
}

// SeiFullFrameFreezeT 全帧冻结 SEI(C: h264bsd_sei.h 183-186 行 seiFullFrameFreeze_t)。
type SeiFullFrameFreezeT struct {
	FullFrameFreezeRepetitionPeriod u32 // 冻结重复周期
}

// SeiFullFrameSnapshotT 全帧快照 SEI(C: h264bsd_sei.h 188-191 行 seiFullFrameSnapshot_t)。
type SeiFullFrameSnapshotT struct {
	SnapShotId u32 // 快照 ID
}

// SeiProgressiveRefinementSegmentStartT 渐进精化段起始 SEI(C: h264bsd_sei.h 193-197 行 seiProgressiveRefinementSegmentStart_t)。
type SeiProgressiveRefinementSegmentStartT struct {
	ProgressiveRefinementId u32 // 渐进精化 ID
	NumRefinementSteps      u32 // 精化步数
}

// SeiProgressiveRefinementSegmentEndT 渐进精化段结束 SEI(C: h264bsd_sei.h 199-202 行 seiProgressiveRefinementSegmentEnd_t)。
type SeiProgressiveRefinementSegmentEndT struct {
	ProgressiveRefinementId u32 // 渐进精化 ID
}

// SeiMotionConstrainedSliceGroupSetT 运动受限 slice 组集 SEI(C: h264bsd_sei.h 204-211 行 seiMotionConstrainedSliceGroupSet_t)。
type SeiMotionConstrainedSliceGroupSetT struct {
	NumSliceGroupsInSet       u32                       // 集内 slice 组数
	SliceGroupId              [MAX_NUM_SLICE_GROUPS]u32 // 组 ID 列表
	ExactSampleValueMatchFlag u32                       // 精确采样匹配标志
	PanScanRectFlag           u32                       // 平移扫描矩形标志
	PanScanRectId             u32                       // 矩形 ID
}

// SeiReservedSeiMessageT 保留 SEI 消息(C: h264bsd_sei.h 213-217 行 seiReservedSeiMessage_t)。
type SeiReservedSeiMessageT struct {
	ReservedSeiMessagePayloadByte []u8 // 载荷字节
	NumPayloadBytes               u32  // 载荷字节数
}

// SeiMessageT SEI 消息总结构,按 payloadType 取用对应成员
// (C: h264bsd_sei.h 219-240 行 seiMessage_t)。
type SeiMessageT struct {
	PayloadType                       u32                                   // SEI 载荷类型
	BufferingPeriod                   SeiBufferingPeriodT                   // 缓冲周期
	PicTiming                         SeiPicTimingT                         // 图像时序
	PanScanRect                       SeiPanScanRectT                       // 平移扫描矩形
	UserDataRegisteredItuTT35         SeiUserDataRegisteredItuTT35T         // 注册用户数据
	UserDataUnregistered              SeiUserDataUnregisteredT              // 未注册用户数据
	RecoveryPoint                     SeiRecoveryPointT                     // 恢复点
	DecRefPicMarkingRepetition        SeiDecRefPicMarkingRepetitionT        // 标记重复
	SparePic                          SeiSparePicT                          // 备用图像
	SceneInfo                         SeiSceneInfoT                         // 场景信息
	SubSeqInfo                        SeiSubSeqInfoT                        // 子序列信息
	SubSeqLayerCharacteristics        SeiSubSeqLayerCharacteristicsT        // 子序列层特性
	SubSeqCharacteristics             SeiSubSeqCharacteristicsT             // 子序列特性
	FullFrameFreeze                   SeiFullFrameFreezeT                   // 全帧冻结
	FullFrameSnapshot                 SeiFullFrameSnapshotT                 // 全帧快照
	ProgressiveRefinementSegmentStart SeiProgressiveRefinementSegmentStartT // 精化段起始
	ProgressiveRefinementSegmentEnd   SeiProgressiveRefinementSegmentEndT   // 精化段结束
	MotionConstrainedSliceGroupSet    SeiMotionConstrainedSliceGroupSetT    // 运动受限组集
	ReservedSeiMessage                SeiReservedSeiMessageT                // 保留消息
}

// ---------------------------------------------------------------------------
// 工具常量(C: h264bsd_util.h)
// ---------------------------------------------------------------------------

const HANTRO_OK = 0  // 成功返回值(C: h264bsd_util.h 54 行)
const HANTRO_NOK = 1 // 失败返回值(C: h264bsd_util.h 55 行)

const HANTRO_TRUE = 1  // 布尔真(C: h264bsd_util.h 57 行)
const HANTRO_FALSE = 0 // 布尔假(C: h264bsd_util.h 58 行)

const MEMORY_ALLOCATION_ERROR = 0xFFFF // 内存分配错误码(C: h264bsd_util.h 64 行)
const PARAM_SET_ERROR = 0xFFF0         // 参数集错误码(C: h264bsd_util.h 65 行)

// END_OF_STREAM 位流耗尽时 GetBits 的返回值(C: h264bsd_util.h 68 行)。
const END_OF_STREAM = 0xFFFFFFFF

// EMPTY_RESIDUAL_INDICATOR 残差块为空的哨兵值(C: h264bsd_util.h 70 行)。
const EMPTY_RESIDUAL_INDICATOR = 0xFFFFFF

// ---------------------------------------------------------------------------
// 头文件简单宏的 Go 内联函数(C 宏 → Go,供各模块翻译直接调用)
// ---------------------------------------------------------------------------

// IsIdrNalUnit 判断 NAL 单元是否为 IDR slice。
// C: h264bsd_nal_unit.h 44-45 行 IS_IDR_NAL_UNIT 宏。
func IsIdrNalUnit(pNalUnit *NalUnitT) bool {
	return pNalUnit.NalUnitType == NAL_CODED_SLICE_IDR
}

// IsPSlice 判断 sliceType 是否为帧间(P)slice(类型 0 与 5)。
// C: h264bsd_slice_header.h 55-56 行 IS_P_SLICE 宏。
func IsPSlice(sliceType u32) bool {
	return sliceType == P_SLICE || sliceType == P_SLICE+5
}

// IsISlice 判断 sliceType 是否为帧内(I)slice(类型 2 与 7)。
// C: h264bsd_slice_header.h 59-60 行 IS_I_SLICE 宏。
func IsISlice(sliceType u32) bool {
	return sliceType == I_SLICE || sliceType == I_SLICE+5
}

// IsIntraMb 判断宏块类型是否为帧内宏块(mbType > 5)。
// C: h264bsd_macroblock_layer.h 46 行 IS_INTRA_MB 宏,传入 a.MbType。
func IsIntraMb(mbType MbTypeE) bool {
	return mbType > 5
}

// IsIPcmMb 判断宏块类型是否为 I_PCM(mbType == 31)。
// C: h264bsd_macroblock_layer.h 49 行 IS_I_PCM_MB 宏,传入 a.MbType。
func IsIPcmMb(mbType MbTypeE) bool {
	return mbType == I_PCM
}

// MarkResidualEmpty 标记残差块为空(零系数)。
// C: h264bsd_util.h 73 行 MARK_RESIDUAL_EMPTY 宏。
func MarkResidualEmpty(residual []i32) {
	residual[0] = EMPTY_RESIDUAL_INDICATOR
}

// IsResidualEmpty 检查残差块是否为空。
// C: h264bsd_util.h 75 行 IS_RESIDUAL_EMPTY 宏。
func IsResidualEmpty(residual []i32) bool {
	return residual[0] == EMPTY_RESIDUAL_INDICATOR
}

// numT 有序数值类型约束,限定 MIN/MAX/CLIP3 可用的 C 数值类型范围。
type numT interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64 |
		~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64 | ~uintptr |
		~float32 | ~float64
}

// signedT 带符号数值类型约束,限定 ABS/CLIP1 可用类型范围;
// 不含 ~int8,因 CLIP1 的像素上界 255 无法用 int8 表示。
type signedT interface {
	~int | ~int16 | ~int32 | ~int64 | ~float32 | ~float64
}

// MIN 返回两值中较小者。C: h264bsd_util.h 127 行 MIN 宏。
func MIN[T numT](a, b T) T {
	if a < b {
		return a
	}
	return b
}

// MAX 返回两值中较大者。C: h264bsd_util.h 130 行 MAX 宏。
func MAX[T numT](a, b T) T {
	if a > b {
		return a
	}
	return b
}

// ABS 返回绝对值。C: h264bsd_util.h 133 行 ABS 宏。
func ABS[T signedT](a T) T {
	if a < 0 {
		return -a
	}
	return a
}

// CLIP3 将 z 裁剪到闭区间 [x, y]。C: h264bsd_util.h 136 行 CLIP3 宏。
func CLIP3[T numT](x, y, z T) T {
	if z < x {
		return x
	}
	if z > y {
		return y
	}
	return z
}

// CLIP1 将 z 裁剪到像素范围 [0, 255]。C: h264bsd_util.h 139 行 CLIP1 宏。
func CLIP1[T signedT](z T) T {
	if z < 0 {
		return 0
	}
	if z > 255 {
		return 255
	}
	return z
}

// ---------------------------------------------------------------------------
// 不翻译的 C 宏说明(避免后续代理误找):
//   - ASSERT / RANGE_CHECK / RANGE_CHECK_ARRAY / DEBUG / EPRINT:仅调试编译
//     启用的空实现宏(C: h264bsd_util.h 78-124 行),Go 版不提供;
//   - ALLOCATE / FREE / ALIGN:内存分配与指针对齐宏(C: h264bsd_util.h 142-154 行),
//     Go 由 GC 与分配器接管,翻译时直接 make()/切片即可;
//   - VOLATILE(C: basetype.h 23-27 行)与 NULL:Go 无对应概念,分别省略、用 nil;
//   - h264bsdQpC[52](C: h264bsd_util.h 156 行 extern 常量表):定义于
//     h264bsd_util.c,由该模块的翻译代理负责。
// ---------------------------------------------------------------------------
