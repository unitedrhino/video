// cavlc_slicedata.go —— h264bsd 的 CAVLC 残差解码、Exp-Golomb VLC 解码与 slice 数据解码。
//
// 来源:Ported from h264bsd (Android Open Source Project, Apache 2.0) via oneam/h264bsd
//
// 本文件对应的 C 文件清单:
//   - h264bsd_cavlc.c:coeff_token / total_zeros / run_before VLC 常量表、
//     CAVLC 信息域解码函数与 h264bsdDecodeResidualBlockCavlc
//   - h264bsd_vlc.c:Exp-Golomb 无符号/有符号/映射/截断四种解码
//   - h264bsd_slice_data.c:slice 数据解码主循环、SetMbParams、h264bsdMarkSliceCorrupted
//
// 说明:DecodeCoeffToken / DecodeLevelPrefix / DecodeTotalZeros / DecodeRunBefore /
// SetMbParams 在 C 定义处漏写 static,但同文件 "Local function prototypes" 区块
// 已声明为 static(编译器按内部链接处理),故按约定译为小写包内函数。
package h264dec

import ()

import ()

import ()

// ---------------------------------------------------------------------------
// h264bsd_cavlc.c:信息域组合宏(C: h264bsd_cavlc.c 57-67 行)
// ---------------------------------------------------------------------------

// lengthTc 取 coeff_token 信息域的码长段(位 [0,4])。
// C: h264bsd_cavlc.c 57 行 LENGTH_TC 宏。
func lengthTc(vlc u32) u32 { return vlc & 0x1F }

// length 取 total_zeros / run_before 信息域的码长段(位 [0,3])。
// C: h264bsd_cavlc.c 59 行 LENGTH 宏。
func length(vlc u32) u32 { return vlc & 0xF }

// info 取信息域的解码值段(位 [4,7])。
// C: h264bsd_cavlc.c 61 行 INFO 宏。
func info(vlc u32) u32 { return (vlc >> 4) & 0xF }

// trailingOnes 取 coeff_token 信息域中的拖尾 1 个数(位 [5,10])。
// C: h264bsd_cavlc.c 64 行 TRAILING_ONES 宏。
func trailingOnes(coeffToken u32) u32 { return (coeffToken >> 5) & 0x3F }

// totalCoeff 取 coeff_token 信息域中的非零系数总数(位 [11,15])。
// C: h264bsd_cavlc.c 67 行 TOTAL_COEFF 宏。
func totalCoeff(coeffToken u32) u32 { return (coeffToken >> 11) & 0x1F }

// VLC_NOT_FOUND level_prefix 解码失败的哨兵值(C: h264bsd_cavlc.c 69 行)。
const VLC_NOT_FOUND u32 = 0xFFFFFFFE

// ---------------------------------------------------------------------------
// coeff_token VLC 表(C: h264bsd_cavlc.c 71-194 行)
//
// 表元素结构:[5 位 total_coeff][6 位 trailing_ones][5 位 VLC 码长];
// 0x0000 表示该索引无对应码字。
// ---------------------------------------------------------------------------

// coeffToken0_0 coeff_token VLC 表:码长至 6 位,0 <= nC < 2。
// C: h264bsd_cavlc.c 79 行
var coeffToken0_0 = [32]u16{
	0x0000, 0x0000, 0x0000, 0x2066, 0x1026, 0x0806, 0x1865, 0x1865,
	0x1043, 0x1043, 0x1043, 0x1043, 0x1043, 0x1043, 0x1043, 0x1043,
	0x0822, 0x0822, 0x0822, 0x0822, 0x0822, 0x0822, 0x0822, 0x0822,
	0x0822, 0x0822, 0x0822, 0x0822, 0x0822, 0x0822, 0x0822, 0x0822}

// coeffToken0_1 coeff_token VLC 表:码长至 10 位,0 <= nC < 2。
// C: h264bsd_cavlc.c 86 行
var coeffToken0_1 = [48]u16{
	0x0000, 0x0000, 0x0000, 0x0000, 0x406a, 0x304a, 0x282a, 0x200a,
	0x3869, 0x3869, 0x2849, 0x2849, 0x2029, 0x2029, 0x1809, 0x1809,
	0x3068, 0x3068, 0x3068, 0x3068, 0x2048, 0x2048, 0x2048, 0x2048,
	0x1828, 0x1828, 0x1828, 0x1828, 0x1008, 0x1008, 0x1008, 0x1008,
	0x2867, 0x2867, 0x2867, 0x2867, 0x2867, 0x2867, 0x2867, 0x2867,
	0x1847, 0x1847, 0x1847, 0x1847, 0x1847, 0x1847, 0x1847, 0x1847}

// coeffToken0_2 coeff_token VLC 表:码长至 14 位,0 <= nC < 2。
// C: h264bsd_cavlc.c 95 行
var coeffToken0_2 = [56]u16{
	0x606e, 0x584e, 0x502e, 0x500e, 0x586e, 0x504e, 0x482e, 0x480e,
	0x400d, 0x400d, 0x484d, 0x484d, 0x402d, 0x402d, 0x380d, 0x380d,
	0x506d, 0x506d, 0x404d, 0x404d, 0x382d, 0x382d, 0x300d, 0x300d,
	0x486b, 0x486b, 0x486b, 0x486b, 0x486b, 0x486b, 0x486b, 0x486b,
	0x384b, 0x384b, 0x384b, 0x384b, 0x384b, 0x384b, 0x384b, 0x384b,
	0x302b, 0x302b, 0x302b, 0x302b, 0x302b, 0x302b, 0x302b, 0x302b,
	0x280b, 0x280b, 0x280b, 0x280b, 0x280b, 0x280b, 0x280b, 0x280b}

// coeffToken0_3 coeff_token VLC 表:码长至 16 位,0 <= nC < 2。
// C: h264bsd_cavlc.c 105 行
var coeffToken0_3 = [32]u16{
	0x0000, 0x0000, 0x682f, 0x682f, 0x8010, 0x8050, 0x8030, 0x7810,
	0x8070, 0x7850, 0x7830, 0x7010, 0x7870, 0x7050, 0x7030, 0x6810,
	0x706f, 0x706f, 0x684f, 0x684f, 0x602f, 0x602f, 0x600f, 0x600f,
	0x686f, 0x686f, 0x604f, 0x604f, 0x582f, 0x582f, 0x580f, 0x580f}

// coeffToken2_0 coeff_token VLC 表:码长至 6 位,2 <= nC < 4。
// C: h264bsd_cavlc.c 112 行
var coeffToken2_0 = [32]u16{
	0x0000, 0x0000, 0x0000, 0x0000, 0x3866, 0x2046, 0x2026, 0x1006,
	0x3066, 0x1846, 0x1826, 0x0806, 0x2865, 0x2865, 0x1025, 0x1025,
	0x2064, 0x2064, 0x2064, 0x2064, 0x1864, 0x1864, 0x1864, 0x1864,
	0x1043, 0x1043, 0x1043, 0x1043, 0x1043, 0x1043, 0x1043, 0x1043}

// coeffToken2_1 coeff_token VLC 表:码长至 9 位,2 <= nC < 4。
// C: h264bsd_cavlc.c 119 行
var coeffToken2_1 = [32]u16{
	0x0000, 0x0000, 0x0000, 0x0000, 0x4869, 0x3849, 0x3829, 0x3009,
	0x2808, 0x2808, 0x3048, 0x3048, 0x3028, 0x3028, 0x2008, 0x2008,
	0x4067, 0x4067, 0x4067, 0x4067, 0x2847, 0x2847, 0x2847, 0x2847,
	0x2827, 0x2827, 0x2827, 0x2827, 0x1807, 0x1807, 0x1807, 0x1807}

// coeffToken2_2 coeff_token VLC 表:码长至 14 位,2 <= nC < 4。
// C: h264bsd_cavlc.c 126 行
var coeffToken2_2 = [128]u16{
	0x0000, 0x0000, 0x786d, 0x786d, 0x806e, 0x804e, 0x802e, 0x800e,
	0x782e, 0x780e, 0x784e, 0x702e, 0x704d, 0x704d, 0x700d, 0x700d,
	0x706d, 0x706d, 0x684d, 0x684d, 0x682d, 0x682d, 0x680d, 0x680d,
	0x686d, 0x686d, 0x604d, 0x604d, 0x602d, 0x602d, 0x600d, 0x600d,
	0x580c, 0x580c, 0x580c, 0x580c, 0x584c, 0x584c, 0x584c, 0x584c,
	0x582c, 0x582c, 0x582c, 0x582c, 0x500c, 0x500c, 0x500c, 0x500c,
	0x606c, 0x606c, 0x606c, 0x606c, 0x504c, 0x504c, 0x504c, 0x504c,
	0x502c, 0x502c, 0x502c, 0x502c, 0x480c, 0x480c, 0x480c, 0x480c,
	0x586b, 0x586b, 0x586b, 0x586b, 0x586b, 0x586b, 0x586b, 0x586b,
	0x484b, 0x484b, 0x484b, 0x484b, 0x484b, 0x484b, 0x484b, 0x484b,
	0x482b, 0x482b, 0x482b, 0x482b, 0x482b, 0x482b, 0x482b, 0x482b,
	0x400b, 0x400b, 0x400b, 0x400b, 0x400b, 0x400b, 0x400b, 0x400b,
	0x506b, 0x506b, 0x506b, 0x506b, 0x506b, 0x506b, 0x506b, 0x506b,
	0x404b, 0x404b, 0x404b, 0x404b, 0x404b, 0x404b, 0x404b, 0x404b,
	0x402b, 0x402b, 0x402b, 0x402b, 0x402b, 0x402b, 0x402b, 0x402b,
	0x380b, 0x380b, 0x380b, 0x380b, 0x380b, 0x380b, 0x380b, 0x380b}

// coeffToken4_0 coeff_token VLC 表:码长至 6 位,4 <= nC < 8。
// C: h264bsd_cavlc.c 145 行
var coeffToken4_0 = [64]u16{
	0x0000, 0x0000, 0x0000, 0x0000, 0x0000, 0x0000, 0x0000, 0x0000,
	0x1806, 0x3846, 0x3826, 0x1006, 0x4866, 0x3046, 0x3026, 0x0806,
	0x2825, 0x2825, 0x2845, 0x2845, 0x2025, 0x2025, 0x2045, 0x2045,
	0x1825, 0x1825, 0x4065, 0x4065, 0x1845, 0x1845, 0x1025, 0x1025,
	0x3864, 0x3864, 0x3864, 0x3864, 0x3064, 0x3064, 0x3064, 0x3064,
	0x2864, 0x2864, 0x2864, 0x2864, 0x2064, 0x2064, 0x2064, 0x2064,
	0x1864, 0x1864, 0x1864, 0x1864, 0x1044, 0x1044, 0x1044, 0x1044,
	0x0824, 0x0824, 0x0824, 0x0824, 0x0004, 0x0004, 0x0004, 0x0004}

// coeffToken4_1 coeff_token VLC 表:码长至 10 位,4 <= nC < 8。
// C: h264bsd_cavlc.c 156 行
var coeffToken4_1 = [128]u16{
	0x0000, 0x800a, 0x806a, 0x804a, 0x802a, 0x780a, 0x786a, 0x784a,
	0x782a, 0x700a, 0x706a, 0x704a, 0x702a, 0x680a, 0x6829, 0x6829,
	0x6009, 0x6009, 0x6849, 0x6849, 0x6029, 0x6029, 0x5809, 0x5809,
	0x6869, 0x6869, 0x6049, 0x6049, 0x5829, 0x5829, 0x5009, 0x5009,
	0x6068, 0x6068, 0x6068, 0x6068, 0x5848, 0x5848, 0x5848, 0x5848,
	0x5028, 0x5028, 0x5028, 0x5028, 0x4808, 0x4808, 0x4808, 0x4808,
	0x5868, 0x5868, 0x5868, 0x5868, 0x5048, 0x5048, 0x5048, 0x5048,
	0x4828, 0x4828, 0x4828, 0x4828, 0x4008, 0x4008, 0x4008, 0x4008,
	0x3807, 0x3807, 0x3807, 0x3807, 0x3807, 0x3807, 0x3807, 0x3807,
	0x3007, 0x3007, 0x3007, 0x3007, 0x3007, 0x3007, 0x3007, 0x3007,
	0x4847, 0x4847, 0x4847, 0x4847, 0x4847, 0x4847, 0x4847, 0x4847,
	0x2807, 0x2807, 0x2807, 0x2807, 0x2807, 0x2807, 0x2807, 0x2807,
	0x5067, 0x5067, 0x5067, 0x5067, 0x5067, 0x5067, 0x5067, 0x5067,
	0x4047, 0x4047, 0x4047, 0x4047, 0x4047, 0x4047, 0x4047, 0x4047,
	0x4027, 0x4027, 0x4027, 0x4027, 0x4027, 0x4027, 0x4027, 0x4027,
	0x2007, 0x2007, 0x2007, 0x2007, 0x2007, 0x2007, 0x2007, 0x2007}

// coeffToken8 coeff_token 定长 6 位 VLC 表,nC <= 8。
// C: h264bsd_cavlc.c 175 行
var coeffToken8 = [64]u16{
	0x0806, 0x0826, 0x0000, 0x0006, 0x1006, 0x1026, 0x1046, 0x0000,
	0x1806, 0x1826, 0x1846, 0x1866, 0x2006, 0x2026, 0x2046, 0x2066,
	0x2806, 0x2826, 0x2846, 0x2866, 0x3006, 0x3026, 0x3046, 0x3066,
	0x3806, 0x3826, 0x3846, 0x3866, 0x4006, 0x4026, 0x4046, 0x4066,
	0x4806, 0x4826, 0x4846, 0x4866, 0x5006, 0x5026, 0x5046, 0x5066,
	0x5806, 0x5826, 0x5846, 0x5866, 0x6006, 0x6026, 0x6046, 0x6066,
	0x6806, 0x6826, 0x6846, 0x6866, 0x7006, 0x7026, 0x7046, 0x7066,
	0x7806, 0x7826, 0x7846, 0x7866, 0x8006, 0x8026, 0x8046, 0x8066}

// coeffTokenMinus1_0 coeff_token VLC 表:码长至 3 位,nC == -1(色度 DC)。
// C: h264bsd_cavlc.c 186 行
var coeffTokenMinus1_0 = [8]u16{
	0x0000, 0x1043, 0x0002, 0x0002, 0x0821, 0x0821, 0x0821, 0x0821}

// coeffTokenMinus1_1 coeff_token VLC 表:码长至 8 位,nC == -1(色度 DC)。
// C: h264bsd_cavlc.c 190 行
var coeffTokenMinus1_1 = [32]u16{
	0x2067, 0x2067, 0x2048, 0x2028, 0x1847, 0x1847, 0x1827, 0x1827,
	0x2006, 0x2006, 0x2006, 0x2006, 0x1806, 0x1806, 0x1806, 0x1806,
	0x1006, 0x1006, 0x1006, 0x1006, 0x1866, 0x1866, 0x1866, 0x1866,
	0x1026, 0x1026, 0x1026, 0x1026, 0x0806, 0x0806, 0x0806, 0x0806}

// ---------------------------------------------------------------------------
// total_zeros VLC 表(C: h264bsd_cavlc.c 196-303 行)
//
// 表元素结构:[4 位信息值][4 位 VLC 码长]。
// ---------------------------------------------------------------------------

// totalZeros_1_0 total_zeros VLC 表:码长至 5 位(totalCoeff==1 拆表前半)。
// C: h264bsd_cavlc.c 202 行
var totalZeros_1_0 = [32]u8{
	0x00, 0x00, 0x65, 0x55, 0x44, 0x44, 0x34, 0x34,
	0x23, 0x23, 0x23, 0x23, 0x13, 0x13, 0x13, 0x13,
	0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01,
	0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01}

// totalZeros_1_1 total_zeros VLC 表:码长至 9 位(totalCoeff==1 拆表后半)。
// C: h264bsd_cavlc.c 209 行
var totalZeros_1_1 = [32]u8{
	0x00, 0xf9, 0xe9, 0xd9, 0xc8, 0xc8, 0xb8, 0xb8,
	0xa7, 0xa7, 0xa7, 0xa7, 0x97, 0x97, 0x97, 0x97,
	0x86, 0x86, 0x86, 0x86, 0x86, 0x86, 0x86, 0x86,
	0x76, 0x76, 0x76, 0x76, 0x76, 0x76, 0x76, 0x76}

// totalZeros_2 total_zeros VLC 表(totalCoeff==2)。C: h264bsd_cavlc.c 215 行
var totalZeros_2 = [64]u8{
	0xe6, 0xd6, 0xc6, 0xb6, 0xa5, 0xa5, 0x95, 0x95,
	0x84, 0x84, 0x84, 0x84, 0x74, 0x74, 0x74, 0x74,
	0x64, 0x64, 0x64, 0x64, 0x54, 0x54, 0x54, 0x54,
	0x43, 0x43, 0x43, 0x43, 0x43, 0x43, 0x43, 0x43,
	0x33, 0x33, 0x33, 0x33, 0x33, 0x33, 0x33, 0x33,
	0x23, 0x23, 0x23, 0x23, 0x23, 0x23, 0x23, 0x23,
	0x13, 0x13, 0x13, 0x13, 0x13, 0x13, 0x13, 0x13,
	0x03, 0x03, 0x03, 0x03, 0x03, 0x03, 0x03, 0x03}

// totalZeros_3 total_zeros VLC 表(totalCoeff==3)。C: h264bsd_cavlc.c 225 行
var totalZeros_3 = [64]u8{
	0xd6, 0xb6, 0xc5, 0xc5, 0xa5, 0xa5, 0x95, 0x95,
	0x84, 0x84, 0x84, 0x84, 0x54, 0x54, 0x54, 0x54,
	0x44, 0x44, 0x44, 0x44, 0x04, 0x04, 0x04, 0x04,
	0x73, 0x73, 0x73, 0x73, 0x73, 0x73, 0x73, 0x73,
	0x63, 0x63, 0x63, 0x63, 0x63, 0x63, 0x63, 0x63,
	0x33, 0x33, 0x33, 0x33, 0x33, 0x33, 0x33, 0x33,
	0x23, 0x23, 0x23, 0x23, 0x23, 0x23, 0x23, 0x23,
	0x13, 0x13, 0x13, 0x13, 0x13, 0x13, 0x13, 0x13}

// totalZeros_4 total_zeros VLC 表(totalCoeff==4)。C: h264bsd_cavlc.c 235 行
var totalZeros_4 = [32]u8{
	0xc5, 0xb5, 0xa5, 0x05, 0x94, 0x94, 0x74, 0x74,
	0x34, 0x34, 0x24, 0x24, 0x83, 0x83, 0x83, 0x83,
	0x63, 0x63, 0x63, 0x63, 0x53, 0x53, 0x53, 0x53,
	0x43, 0x43, 0x43, 0x43, 0x13, 0x13, 0x13, 0x13}

// totalZeros_5 total_zeros VLC 表(totalCoeff==5)。C: h264bsd_cavlc.c 241 行
var totalZeros_5 = [32]u8{
	0xb5, 0x95, 0xa4, 0xa4, 0x84, 0x84, 0x24, 0x24,
	0x14, 0x14, 0x04, 0x04, 0x73, 0x73, 0x73, 0x73,
	0x63, 0x63, 0x63, 0x63, 0x53, 0x53, 0x53, 0x53,
	0x43, 0x43, 0x43, 0x43, 0x33, 0x33, 0x33, 0x33}

// totalZeros_6 total_zeros VLC 表(totalCoeff==6)。C: h264bsd_cavlc.c 247 行
var totalZeros_6 = [64]u8{
	0xa6, 0x06, 0x15, 0x15, 0x84, 0x84, 0x84, 0x84,
	0x93, 0x93, 0x93, 0x93, 0x93, 0x93, 0x93, 0x93,
	0x73, 0x73, 0x73, 0x73, 0x73, 0x73, 0x73, 0x73,
	0x63, 0x63, 0x63, 0x63, 0x63, 0x63, 0x63, 0x63,
	0x53, 0x53, 0x53, 0x53, 0x53, 0x53, 0x53, 0x53,
	0x43, 0x43, 0x43, 0x43, 0x43, 0x43, 0x43, 0x43,
	0x33, 0x33, 0x33, 0x33, 0x33, 0x33, 0x33, 0x33,
	0x23, 0x23, 0x23, 0x23, 0x23, 0x23, 0x23, 0x23}

// totalZeros_7 total_zeros VLC 表(totalCoeff==7)。C: h264bsd_cavlc.c 257 行
var totalZeros_7 = [64]u8{
	0x96, 0x06, 0x15, 0x15, 0x74, 0x74, 0x74, 0x74,
	0x83, 0x83, 0x83, 0x83, 0x83, 0x83, 0x83, 0x83,
	0x63, 0x63, 0x63, 0x63, 0x63, 0x63, 0x63, 0x63,
	0x43, 0x43, 0x43, 0x43, 0x43, 0x43, 0x43, 0x43,
	0x33, 0x33, 0x33, 0x33, 0x33, 0x33, 0x33, 0x33,
	0x23, 0x23, 0x23, 0x23, 0x23, 0x23, 0x23, 0x23,
	0x52, 0x52, 0x52, 0x52, 0x52, 0x52, 0x52, 0x52,
	0x52, 0x52, 0x52, 0x52, 0x52, 0x52, 0x52, 0x52}

// totalZeros_8 total_zeros VLC 表(totalCoeff==8)。C: h264bsd_cavlc.c 267 行
var totalZeros_8 = [64]u8{
	0x86, 0x06, 0x25, 0x25, 0x14, 0x14, 0x14, 0x14,
	0x73, 0x73, 0x73, 0x73, 0x73, 0x73, 0x73, 0x73,
	0x63, 0x63, 0x63, 0x63, 0x63, 0x63, 0x63, 0x63,
	0x33, 0x33, 0x33, 0x33, 0x33, 0x33, 0x33, 0x33,
	0x52, 0x52, 0x52, 0x52, 0x52, 0x52, 0x52, 0x52,
	0x52, 0x52, 0x52, 0x52, 0x52, 0x52, 0x52, 0x52,
	0x42, 0x42, 0x42, 0x42, 0x42, 0x42, 0x42, 0x42,
	0x42, 0x42, 0x42, 0x42, 0x42, 0x42, 0x42, 0x42}

// totalZeros_9 total_zeros VLC 表(totalCoeff==9)。C: h264bsd_cavlc.c 277 行
var totalZeros_9 = [64]u8{
	0x16, 0x06, 0x75, 0x75, 0x24, 0x24, 0x24, 0x24,
	0x53, 0x53, 0x53, 0x53, 0x53, 0x53, 0x53, 0x53,
	0x62, 0x62, 0x62, 0x62, 0x62, 0x62, 0x62, 0x62,
	0x62, 0x62, 0x62, 0x62, 0x62, 0x62, 0x62, 0x62,
	0x42, 0x42, 0x42, 0x42, 0x42, 0x42, 0x42, 0x42,
	0x42, 0x42, 0x42, 0x42, 0x42, 0x42, 0x42, 0x42,
	0x32, 0x32, 0x32, 0x32, 0x32, 0x32, 0x32, 0x32,
	0x32, 0x32, 0x32, 0x32, 0x32, 0x32, 0x32, 0x32}

// totalZeros_10 total_zeros VLC 表(totalCoeff==10)。C: h264bsd_cavlc.c 287 行
var totalZeros_10 = [32]u8{
	0x15, 0x05, 0x64, 0x64, 0x23, 0x23, 0x23, 0x23,
	0x52, 0x52, 0x52, 0x52, 0x52, 0x52, 0x52, 0x52,
	0x42, 0x42, 0x42, 0x42, 0x42, 0x42, 0x42, 0x42,
	0x32, 0x32, 0x32, 0x32, 0x32, 0x32, 0x32, 0x32}

// totalZeros_11 total_zeros VLC 表(totalCoeff==11)。C: h264bsd_cavlc.c 293 行
var totalZeros_11 = [16]u8{
	0x04, 0x14, 0x23, 0x23, 0x33, 0x33, 0x53, 0x53,
	0x41, 0x41, 0x41, 0x41, 0x41, 0x41, 0x41, 0x41}

// totalZeros_12 total_zeros VLC 表(totalCoeff==12)。C: h264bsd_cavlc.c 297 行
var totalZeros_12 = [16]u8{
	0x04, 0x14, 0x43, 0x43, 0x22, 0x22, 0x22, 0x22,
	0x31, 0x31, 0x31, 0x31, 0x31, 0x31, 0x31, 0x31}

// totalZeros_13 total_zeros VLC 表(totalCoeff==13)。C: h264bsd_cavlc.c 301 行
var totalZeros_13 = [8]u8{0x03, 0x13, 0x32, 0x32, 0x21, 0x21, 0x21, 0x21}

// totalZeros_14 total_zeros VLC 表(totalCoeff==14)。C: h264bsd_cavlc.c 303 行
var totalZeros_14 = [4]u8{0x02, 0x12, 0x21, 0x21}

// ---------------------------------------------------------------------------
// run_before VLC 表(C: h264bsd_cavlc.c 305-319 行)
//
// 表元素结构:[4 位信息值][4 位 VLC 码长]。
// ---------------------------------------------------------------------------

// runBefore_6 run_before VLC 表(zerosLeft==6)。C: h264bsd_cavlc.c 309 行
var runBefore_6 = [8]u8{0x13, 0x23, 0x43, 0x33, 0x63, 0x53, 0x02, 0x02}

// runBefore_5 run_before VLC 表(zerosLeft==5)。C: h264bsd_cavlc.c 311 行
var runBefore_5 = [8]u8{0x53, 0x43, 0x33, 0x23, 0x12, 0x12, 0x02, 0x02}

// runBefore_4 run_before VLC 表(zerosLeft==4)。C: h264bsd_cavlc.c 313 行
var runBefore_4 = [8]u8{0x43, 0x33, 0x22, 0x22, 0x12, 0x12, 0x02, 0x02}

// runBefore_3 run_before VLC 表(zerosLeft==3)。C: h264bsd_cavlc.c 315 行
var runBefore_3 = [4]u8{0x32, 0x22, 0x12, 0x02}

// runBefore_2 run_before VLC 表(zerosLeft==2)。C: h264bsd_cavlc.c 317 行
var runBefore_2 = [4]u8{0x22, 0x12, 0x01, 0x01}

// runBefore_1 run_before VLC 表(zerosLeft==1)。C: h264bsd_cavlc.c 319 行
var runBefore_1 = [2]u8{0x11, 0x01}

// ---------------------------------------------------------------------------
// 位流缓存宏(C: h264bsd_cavlc.c 321-366 行 BUFFER_INIT/BUFFER_SHOW/
// BUFFER_FLUSH/BUFFER_GET)的 Go helper
//
// C 宏通过形参直改外层变量并可能直接 return,Go 无法照搬,改为返回
// (新缓存值, 新剩余位数, 取出位, 是否成功) 的函数;ok==false 对应
// 宏内 h264bsdFlushBits 返回 END_OF_STREAM 后外层函数 return HANTRO_NOK。
// ---------------------------------------------------------------------------

// bufferShow 展示缓存中接下来 numBits 位(不足 32 位缓存时先回填位流)。
// C: h264bsd_cavlc.c 333-343 行 BUFFER_SHOW 宏。
func bufferShow(pStrmData *StrmDataT, bufferValue u32, bufferBits u32, numBits u32) (u32, u32, u32, bool) {
	if bufferBits < numBits {
		if H264bsdFlushBits(pStrmData, 32-bufferBits) == END_OF_STREAM {
			return bufferValue, bufferBits, 0, false
		}
		bufferValue = H264bsdShowBits32(pStrmData)
		bufferBits = 32
	}
	return bufferValue, bufferBits, bufferValue >> (32 - numBits), true
}

// bufferGet 读取并丢弃缓存中接下来 numBits 位(不足 32 位缓存时先回填位流)。
// C: h264bsd_cavlc.c 354-366 行 BUFFER_GET 宏。
func bufferGet(pStrmData *StrmDataT, bufferValue u32, bufferBits u32, numBits u32) (u32, u32, u32, bool) {
	if bufferBits < numBits {
		if H264bsdFlushBits(pStrmData, 32-bufferBits) == END_OF_STREAM {
			return bufferValue, bufferBits, 0, false
		}
		bufferValue = H264bsdShowBits32(pStrmData)
		bufferBits = 32
	}
	outVal := bufferValue >> (32 - numBits)
	bufferValue <<= numBits
	bufferBits -= numBits
	return bufferValue, bufferBits, outVal, true
}

// ---------------------------------------------------------------------------
// h264bsd_cavlc.c 函数
// ---------------------------------------------------------------------------

// decodeCoeffToken 从位流接下来 16 位中解码 coeff_token 信息域。
// 返回信息域:位 [0,4] 码长、位 [5,10] 拖尾 1 个数、位 [11,15] 非零系数总数;
// 无对应码字时返回 0。nc 为 nC 值,色度 DC 时以 u32 表示的 -1(2^32-1)传入。
// C: h264bsd_cavlc.c 396 行 DecodeCoeffToken
func decodeCoeffToken(bits u32, nc u32) u32 {
	var value u32

	// 标准 define 中色度 DC 解码的 nc 为 -1,此处以 u32 表示 -> -1 映射为 2^32-1
	// (ASSERT(nc <= 16 || nc == (u32)(-1)) 调试检查已删除)

	if nc < 2 {
		if bits >= 0x8000 {
			value = 0x0001
		} else if bits >= 0x0C00 {
			value = u32(coeffToken0_0[bits>>10])
		} else if bits >= 0x0100 {
			value = u32(coeffToken0_1[bits>>6])
		} else if bits >= 0x0020 {
			value = u32(coeffToken0_2[(bits>>2)-8])
		} else {
			value = u32(coeffToken0_3[bits])
		}
	} else if nc < 4 {
		if bits >= 0x8000 {
			if bits&0x4000 != 0 {
				value = 0x0002
			} else {
				value = 0x0822
			}
		} else if bits >= 0x1000 {
			value = u32(coeffToken2_0[bits>>10])
		} else if bits >= 0x0200 {
			value = u32(coeffToken2_1[bits>>7])
		} else {
			value = u32(coeffToken2_2[bits>>2])
		}
	} else if nc < 8 {
		value = u32(coeffToken4_0[bits>>10])
		if value == 0 {
			value = u32(coeffToken4_1[bits>>6])
		}
	} else if nc <= 16 {
		value = u32(coeffToken8[bits>>10])
	} else {
		value = u32(coeffTokenMinus1_0[bits>>13])
		if value == 0 {
			value = u32(coeffTokenMinus1_1[bits>>8])
		}
	}

	return value
}

// decodeLevelPrefix 从位流接下来 16 位中解码 level_prefix 信息域,
// 返回前导零个数;超过 15 个前导零(非法码字)时返回 VLC_NOT_FOUND。
// C: h264bsd_cavlc.c 473 行 DecodeLevelPrefix
func decodeLevelPrefix(bits u32) u32 {
	var numZeros u32

	if bits >= 0x8000 {
		numZeros = 0
	} else if bits >= 0x4000 {
		numZeros = 1
	} else if bits >= 0x2000 {
		numZeros = 2
	} else if bits >= 0x1000 {
		numZeros = 3
	} else if bits >= 0x0800 {
		numZeros = 4
	} else if bits >= 0x0400 {
		numZeros = 5
	} else if bits >= 0x0200 {
		numZeros = 6
	} else if bits >= 0x0100 {
		numZeros = 7
	} else if bits >= 0x0080 {
		numZeros = 8
	} else if bits >= 0x0040 {
		numZeros = 9
	} else if bits >= 0x0020 {
		numZeros = 10
	} else if bits >= 0x0010 {
		numZeros = 11
	} else if bits >= 0x0008 {
		numZeros = 12
	} else if bits >= 0x0004 {
		numZeros = 13
	} else if bits >= 0x0002 {
		numZeros = 14
	} else if bits >= 0x0001 {
		numZeros = 15
	} else {
		// 遇到超过 15 个零,属于错误
		return VLC_NOT_FOUND
	}

	return numZeros
}

// decodeTotalZeros 从位流接下来 9 位中解码 total_zeros 信息域,
// 返回信息域:位 [0,3] 码长、位 [4,7] 零个数;查表失败返回 0。
// isChromaDC 非 0 表示色度 DC 块(走专用判定而非查表)。
// C: h264bsd_cavlc.c 539 行 DecodeTotalZeros
func decodeTotalZeros(bits u32, totalCoeffV u32, isChromaDC u32) u32 {
	var value u32 = 0x0

	// (ASSERT(totalCoeff) 等调试检查已删除)

	if isChromaDC == 0 {
		switch totalCoeffV {
		case 1:
			value = u32(totalZeros_1_0[bits>>4])
			if value == 0 {
				value = u32(totalZeros_1_1[bits])
			}
		case 2:
			value = u32(totalZeros_2[bits>>3])
		case 3:
			value = u32(totalZeros_3[bits>>3])
		case 4:
			value = u32(totalZeros_4[bits>>4])
		case 5:
			value = u32(totalZeros_5[bits>>4])
		case 6:
			value = u32(totalZeros_6[bits>>3])
		case 7:
			value = u32(totalZeros_7[bits>>3])
		case 8:
			value = u32(totalZeros_8[bits>>3])
		case 9:
			value = u32(totalZeros_9[bits>>3])
		case 10:
			value = u32(totalZeros_10[bits>>4])
		case 11:
			value = u32(totalZeros_11[bits>>5])
		case 12:
			value = u32(totalZeros_12[bits>>5])
		case 13:
			value = u32(totalZeros_13[bits>>6])
		case 14:
			value = u32(totalZeros_14[bits>>7])
		default: // case 15
			if bits>>8 != 0 {
				value = 0x11
			} else {
				value = 0x01
			}
		}
	} else {
		bits >>= 6
		if bits > 3 {
			value = 0x01
		} else {
			if totalCoeffV == 3 {
				value = 0x11
			} else if bits > 1 {
				value = 0x12
			} else if totalCoeffV == 2 {
				value = 0x22
			} else if bits != 0 {
				value = 0x23
			} else {
				value = 0x33
			}
		}
	}

	return value
}

// decodeRunBefore 从位流接下来 11 位中解码 run_before 信息域,
// 返回信息域:位 [0,3] 码长、位 [4,7] 游程值;查表失败返回 0。
// zerosLeft 为当前块剩余的零系数个数。
// C: h264bsd_cavlc.c 661 行 DecodeRunBefore
func decodeRunBefore(bits u32, zerosLeft u32) u32 {
	var value u32 = 0x0

	switch zerosLeft {
	case 1:
		value = u32(runBefore_1[bits>>10])
	case 2:
		value = u32(runBefore_2[bits>>9])
	case 3:
		value = u32(runBefore_3[bits>>9])
	case 4:
		value = u32(runBefore_4[bits>>8])
	case 5:
		value = u32(runBefore_5[bits>>8])
	case 6:
		value = u32(runBefore_6[bits>>8])
	default:
		if bits >= 0x100 {
			value = ((7 - (bits >> 8)) << 4) + 0x3
		} else if bits >= 0x80 {
			value = 0x74
		} else if bits >= 0x40 {
			value = 0x85
		} else if bits >= 0x20 {
			value = 0x96
		} else if bits >= 0x10 {
			value = 0xa7
		} else if bits >= 0x8 {
			value = 0xb8
		} else if bits >= 0x4 {
			value = 0xc9
		} else if bits >= 0x2 {
			value = 0xdA
		} else if bits != 0 {
			value = 0xeB
		}
		if info(value) > zerosLeft {
			value = 0
		}
	}

	return value
}

// H264bsdDecodeResidualBlockCavlc 解码一个 CAVLC 编码块,对应标准的
// residual_block_cavlc() 语法元素。
//
// 参数:coeffLevel 为调用方"已清零"的系数电平输出缓冲(按位流内位置写入);
// nc 为 nC 值;maxNumCoeff 为该块最大系数个数(4/15/16)。
// 返回:成功时位 [4,11] 为 numCoeffs、位 [16,31] 为 coeffMap(各位指示对应
// 系数为 0 或非 0);流耗尽或码流非法返回 HANTRO_NOK。
// C: h264bsd_cavlc.c 749 行 h264bsdDecodeResidualBlockCavlc
func H264bsdDecodeResidualBlockCavlc(pStrmData *StrmDataT, coeffLevel []i32, nc i32, maxNumCoeff u32) u32 {
	var i, tmp, totalCoeffV, trailingOnesV, suffixLength, levelPrefix u32
	var levelSuffix, zerosLeft, bit u32
	var ok bool
	var level [16]i32
	var run [16]u32
	// 位流"缓存"
	var bufferValue u32
	var bufferBits u32

	// (ASSERT(pStrmData)/ASSERT(coeffLevel)/ASSERT(nc > -2)/
	// ASSERT(maxNumCoeff == 4 || maxNumCoeff == 15 || maxNumCoeff == 16)/
	// ASSERT(VLC_NOT_FOUND != END_OF_STREAM) 调试检查已删除)

	// 假定调用方已把 coeffLevel 清零;长度不足 maxNumCoeff 的缓冲按非法入参
	// 拒绝(仓内调用固定传 16 级冲存的块切片,此守卫兜底外部直接调用,防止
	// 组合阶段按位流写入 coeffLevel[>len-1] 越界)
	if u32(len(coeffLevel)) < maxNumCoeff {
		return HANTRO_NOK
	}

	// BUFFER_INIT 宏展开(C: 325-329 行)
	bufferBits = 32
	bufferValue = H264bsdShowBits32(pStrmData)

	bufferValue, bufferBits, bit, ok = bufferShow(pStrmData, bufferValue, bufferBits, 16)
	if !ok {
		return HANTRO_NOK
	}
	tmp = decodeCoeffToken(bit, u32(nc))
	if tmp == 0 {
		return HANTRO_NOK
	}
	// BUFFER_FLUSH 宏展开(C: 346-350 行)
	bufferValue <<= lengthTc(tmp)
	bufferBits -= lengthTc(tmp)

	totalCoeffV = totalCoeff(tmp)
	if totalCoeffV > maxNumCoeff {
		return HANTRO_NOK
	}
	trailingOnesV = trailingOnes(tmp)

	if totalCoeffV != 0 {
		i = 0
		// 非零系数中的拖尾 ±1
		if trailingOnesV != 0 {
			bufferValue, bufferBits, bit, ok = bufferGet(pStrmData, bufferValue, bufferBits, trailingOnesV)
			if !ok {
				return HANTRO_NOK
			}
			tmp = 1 << (trailingOnesV - 1)
			for tmp != 0 {
				if bit&tmp != 0 {
					level[i] = -1
				} else {
					level[i] = 1
				}
				tmp >>= 1
				i++
			}
		}

		// 其余电平
		if totalCoeffV > 10 && trailingOnesV < 3 {
			suffixLength = 1
		} else {
			suffixLength = 0
		}

		for ; i < totalCoeffV; i++ {
			bufferValue, bufferBits, bit, ok = bufferShow(pStrmData, bufferValue, bufferBits, 16)
			if !ok {
				return HANTRO_NOK
			}
			levelPrefix = decodeLevelPrefix(bit)
			if levelPrefix == VLC_NOT_FOUND {
				return HANTRO_NOK
			}
			// BUFFER_FLUSH 宏展开
			bufferValue <<= levelPrefix + 1
			bufferBits -= levelPrefix + 1

			if levelPrefix < 14 {
				tmp = suffixLength
			} else if levelPrefix == 14 {
				if suffixLength != 0 {
					tmp = suffixLength
				} else {
					tmp = 4
				}
			} else {
				// 此处把 suffixLength 置 1,对应 levelPrefix==15 且 suffixLength==0
				// 时给 levelCode 加 15
				if suffixLength == 0 {
					suffixLength = 1
				}
				tmp = 12
			}

			if suffixLength != 0 {
				levelPrefix <<= suffixLength
			}

			if tmp != 0 {
				bufferValue, bufferBits, levelSuffix, ok = bufferGet(pStrmData, bufferValue, bufferBits, tmp)
				if !ok {
					return HANTRO_NOK
				}
				levelPrefix += levelSuffix
			}

			tmp = levelPrefix

			if i == trailingOnesV && trailingOnesV < 3 {
				tmp += 2
			}

			level[i] = i32((tmp + 2) >> 1)

			if suffixLength == 0 {
				suffixLength = 1
			}

			if level[i] > i32(3)<<(suffixLength-1) && suffixLength < 6 {
				suffixLength++
			}

			if tmp&0x1 != 0 {
				level[i] = -level[i]
			}
		}

		// 零游程
		if totalCoeffV < maxNumCoeff {
			bufferValue, bufferBits, bit, ok = bufferShow(pStrmData, bufferValue, bufferBits, 9)
			if !ok {
				return HANTRO_NOK
			}
			// (u32)(maxNumCoeff == 4) 的布尔转 u32
			if maxNumCoeff == 4 {
				zerosLeft = decodeTotalZeros(bit, totalCoeffV, 1)
			} else {
				zerosLeft = decodeTotalZeros(bit, totalCoeffV, 0)
			}
			if zerosLeft == 0 {
				return HANTRO_NOK
			}
			// BUFFER_FLUSH 宏展开
			bufferValue <<= length(zerosLeft)
			bufferBits -= length(zerosLeft)
			zerosLeft = info(zerosLeft)
		} else {
			zerosLeft = 0
		}

		for i = 0; i < totalCoeffV-1; i++ {
			if zerosLeft > 0 {
				bufferValue, bufferBits, bit, ok = bufferShow(pStrmData, bufferValue, bufferBits, 11)
				if !ok {
					return HANTRO_NOK
				}
				tmp = decodeRunBefore(bit, zerosLeft)
				if tmp == 0 {
					return HANTRO_NOK
				}
				// BUFFER_FLUSH 宏展开
				bufferValue <<= length(tmp)
				bufferBits -= length(tmp)
				run[i] = info(tmp)
				// C: zerosLeft -= run[i]++(先取旧值相减,再自增)
				zerosLeft -= run[i]
				run[i]++
			} else {
				run[i] = 1
			}
		}

		// 组合电平与游程;levelSuffix 复用作 coeffMap,即指示哪些位置
		// 系数非零的位图(C: 894-906 行)

		// C: for (i = totalCoeff-1; i--;)
		// 循环条件先取 i 判断非零再自减,循环体内使用的是减 1 后的 i
		tmp = zerosLeft
		coeffLevel[tmp] = level[totalCoeffV-1]
		levelSuffix = 1 << tmp
		for i = totalCoeffV - 1; i != 0; {
			i--
			tmp += run[i]
			levelSuffix |= 1 << tmp
			coeffLevel[tmp] = level[i]
		}

	} else {
		levelSuffix = 0
	}

	if H264bsdFlushBits(pStrmData, 32-bufferBits) != HANTRO_OK {
		return HANTRO_NOK
	}

	return (totalCoeffV << 4) | (levelSuffix << 16)
}

// ---------------------------------------------------------------------------
// h264bsd_vlc.c
// ---------------------------------------------------------------------------

// BIG_CODE_NUM Exp-Golomb 特大码号哨兵:配合返回值区分码号 2^32-1
// (配 HANTRO_OK)与 2^32(配 HANTRO_NOK)(C: h264bsd_vlc.c 55 行)。
const BIG_CODE_NUM u32 = 0xFFFFFFFF

// codedBlockPatternIntra4x4 mapped Exp-Golomb 映射表:帧内 4x4 宏块的
// coded_block_pattern(C: h264bsd_vlc.c 59 行)。
var codedBlockPatternIntra4x4 = [48]u8{
	47, 31, 15, 0, 23, 27, 29, 30, 7, 11, 13, 14, 39, 43, 45, 46, 16, 3, 5, 10, 12, 19, 21, 26, 28, 35,
	37, 42, 44, 1, 2, 4, 8, 17, 18, 20, 24, 6, 9, 22, 25, 32, 33, 34, 36, 40, 38, 41}

// codedBlockPatternInter mapped Exp-Golomb 映射表:帧间宏块的
// coded_block_pattern(C: h264bsd_vlc.c 63 行)。
var codedBlockPatternInter = [48]u8{
	0, 16, 1, 2, 4, 8, 32, 3, 5, 10, 12, 15, 47, 7, 11, 13, 14, 6, 9, 31, 35, 37, 42, 44, 33, 34, 36, 40,
	39, 43, 45, 46, 17, 18, 20, 24, 19, 21, 26, 28, 23, 27, 29, 30, 22, 25, 38, 41}

// H264bsdDecodeExpGolombUnsigned 解码无符号 Exp-Golomb 码:
// codeNum = 2^leadingZeros - 1 + GetBits(leadingZeros)。
// 正常符号范围 [0, 2^32-2];codeNum 输出 BIG_CODE_NUM 且返回 HANTRO_OK 表示
// 符号 2^32-1,输出 BIG_CODE_NUM 且返回 HANTRO_NOK 表示符号 2^32(码长 65 的
// 特例,供有符号映射表达 -2^31)。
// C: h264bsd_vlc.c 105 行 h264bsdDecodeExpGolombUnsigned
func H264bsdDecodeExpGolombUnsigned(pStrmData *StrmDataT, codeNum *u32) u32 {
	var bits, numZeros u32

	// (ASSERT 调试检查已删除)

	bits = H264bsdShowBits32(pStrmData)

	// 首位为 1 -> 码长 1
	if bits >= 0x80000000 {
		H264bsdFlushBits(pStrmData, 1)
		*codeNum = 0
		return HANTRO_OK
	} else if bits >= 0x40000000 {
		// 第二位为 1 -> 码长 3
		if H264bsdFlushBits(pStrmData, 3) == END_OF_STREAM {
			return HANTRO_NOK
		}
		*codeNum = 1 + ((bits >> 29) & 0x1)
		return HANTRO_OK
	} else if bits >= 0x20000000 {
		// 第三位为 1 -> 码长 5
		if H264bsdFlushBits(pStrmData, 5) == END_OF_STREAM {
			return HANTRO_NOK
		}
		*codeNum = 3 + ((bits >> 27) & 0x3)
		return HANTRO_OK
	} else if bits >= 0x10000000 {
		// 第四位为 1 -> 码长 7
		if H264bsdFlushBits(pStrmData, 7) == END_OF_STREAM {
			return HANTRO_NOK
		}
		*codeNum = 7 + ((bits >> 25) & 0x7)
		return HANTRO_OK
	} else {
		// 其余码长(非 H264DEC_NEON 默认构建分支)
		numZeros = 4 + H264bsdCountLeadingZeros(bits, 28)
		// 32 位全零
		if numZeros == 32 {
			*codeNum = 0
			H264bsdFlushBits(pStrmData, 32)
			bits = H264bsdGetBits(pStrmData, 1)
			// 检查第 33 位,必须为 1
			if bits == 1 {
				// 不能用 H264bsdGetBits(限 31 位),改用 Show+Flush
				bits = H264bsdShowBits32(pStrmData)
				if H264bsdFlushBits(pStrmData, 32) == END_OF_STREAM {
					return HANTRO_NOK
				}
				// 码号 2^32 - 1,无符号映射所需
				if bits == 0 {
					*codeNum = BIG_CODE_NUM
					return HANTRO_OK
				} else if bits == 1 {
					// 码号 2^32,无符号映射所需(结果为 -2^31)
					*codeNum = BIG_CODE_NUM
					return HANTRO_NOK
				}
			}
			// 零的个数超过 32,属于错误
			return HANTRO_NOK
		} else {
			H264bsdFlushBits(pStrmData, numZeros+1)
		}

		bits = H264bsdGetBits(pStrmData, numZeros)
		if bits == END_OF_STREAM {
			return HANTRO_NOK
		}

		*codeNum = (1 << numZeros) - 1 + bits

	}

	return HANTRO_OK
}

// H264bsdDecodeExpGolombSigned 解码有符号 Exp-Golomb 码,按
// symbol = (-1)^(codeNum+1) * (codeNum+1)/2 把无符号码号映射为有符号值,
// 符号范围 [-2^31, 2^31-1]。C: h264bsd_vlc.c 232 行 h264bsdDecodeExpGolombSigned
func H264bsdDecodeExpGolombSigned(pStrmData *StrmDataT, value *i32) u32 {
	var status u32
	var codeNum u32

	// (ASSERT 调试检查已删除)

	status = H264bsdDecodeExpGolombUnsigned(pStrmData, &codeNum)

	if codeNum == BIG_CODE_NUM {
		// BIG_CODE_NUM + HANTRO_OK 表示码号 2^32-1,映射后有符号值为 2^31,
		// 超出 32 位有符号整数范围
		if status == HANTRO_OK {
			return HANTRO_NOK
		} else {
			// BIG_CODE_NUM + HANTRO_NOK 表示码号 2^32,映射后有符号值为 -2^31
			// C: *value = (i32)(2147483648U);Go 常量链式转换拒绝溢出,
			// 经变量按位重解释为 -2147483648,与 C 语义一致
			bigVal := u32(2147483648)
			*value = i32(bigVal)
			return HANTRO_OK
		}
	} else if status == HANTRO_OK {
		// (-1)^(codeNum+1):codeNum 为奇时取正,偶时取负;
		// (codeNum+1)/2 正值用 (codeNum+1)>>1,负值用 -((codeNum+1)>>1)
		if codeNum&0x1 != 0 {
			*value = i32((codeNum + 1) >> 1)
		} else {
			*value = -i32((codeNum + 1) >> 1)
		}
		return HANTRO_OK
	}

	return HANTRO_NOK
}

// H264bsdDecodeExpGolombMapped 解码映射 Exp-Golomb 码:先取无符号码号,
// 再按 isIntra 查 intra/inter 的 coded_block_pattern 映射表;合法码号
// 范围 [0,47]。C: h264bsd_vlc.c 302 行 h264bsdDecodeExpGolombMapped
func H264bsdDecodeExpGolombMapped(pStrmData *StrmDataT, value *u32, isIntra u32) u32 {
	var status, codeNum u32

	// (ASSERT 调试检查已删除)

	status = H264bsdDecodeExpGolombUnsigned(pStrmData, &codeNum)

	if status != HANTRO_OK {
		return HANTRO_NOK
	} else {
		// 合法码号范围 [0,47]
		if codeNum > 47 {
			return HANTRO_NOK
		}
		if isIntra != 0 {
			*value = u32(codedBlockPatternIntra4x4[codeNum])
		} else {
			*value = u32(codedBlockPatternInter[codeNum])
		}
		return HANTRO_OK
	}
}

// H264bsdDecodeExpGolombTruncated 解码截断 Exp-Golomb 码。greaterThanOne
// 指示符号范围:false -> [0,1](读 1 位,bit 异或取反);true -> [0,2^32-1]
// (等同无符号解码)。C: h264bsd_vlc.c 365 行 h264bsdDecodeExpGolombTruncated
func H264bsdDecodeExpGolombTruncated(pStrmData *StrmDataT, value *u32, greaterThanOne u32) u32 {
	// (ASSERT 调试检查已删除)

	if greaterThanOne != 0 {
		return H264bsdDecodeExpGolombUnsigned(pStrmData, value)
	} else {
		*value = H264bsdGetBits(pStrmData, 1)
		if *value == END_OF_STREAM {
			return HANTRO_NOK
		}
		*value ^= 0x1
	}

	return HANTRO_OK
}

// ---------------------------------------------------------------------------
// h264bsd_slice_data.c
// ---------------------------------------------------------------------------

// H264bsdDecodeSliceData 解码一个 slice:循环解码宏块层并调用
// h264bsdDecodeMacroblock 完成宏块级处理,其间处理 skip_run 跳过宏块;
// 下一个处理宏块由 slice 组映射决定(h264bsdNextMbAddress)。
// 返回 HANTRO_OK 成功,否则为非法码流(原样透传内部函数错误码)。
// C: h264bsd_slice_data.c 86 行 h264bsdDecodeSliceData
func H264bsdDecodeSliceData(pStrmData *StrmDataT, pStorage *StorageT, currImage *ImageT, pSliceHeader *SliceHeaderT) u32 {
	// C: u8 mbData[384+15+32]; data = ALIGN(mbData, 16) 的 16 字节对齐处理,
	// Go 切片由运行时分配对齐,直接分配整块缓冲并整体传入(可用空间只增不减)
	data := make([]u8, 384+15+32)
	var tmp u32
	var skipRun u32
	var prevSkipped u32
	var currMbAddr u32
	var moreMbs u32
	var mbCount u32
	var qpY i32
	mbLayer := pStorage.MbLayer

	// (ASSERT(pStrmData)/ASSERT(pSliceHeader)/ASSERT(pStorage)/
	// ASSERT(pSliceHeader->firstMbInSlice < pStorage->picSizeInMbs) 调试检查已删除)

	currMbAddr = pSliceHeader.FirstMbInSlice
	skipRun = 0
	prevSkipped = HANTRO_FALSE

	// slice 索引自增:解码图像第一个 slice 时值为 1
	pStorage.Slice[0].SliceId++

	// lastMbAddr 记录最近成功解码的宏块地址,供错误处理使用
	pStorage.Slice[0].LastMbAddr = 0

	mbCount = 0
	// slice 初始量化参数 = 图像初始 QP(PPS) + 当前 slice 的 sliceQpDelta
	qpY = i32(pStorage.ActivePps.PicInitQp) + pSliceHeader.SliceQpDelta
	for {
		// 主图像且宏块已解码 -> 错误
		// (EPRINT("Primary and already decoded") 调试输出已删除)
		if pSliceHeader.RedundantPicCnt == 0 && pStorage.Mb[currMbAddr].Decoded != 0 {
			return HANTRO_NOK
		}

		setMbParams(&pStorage.Mb[currMbAddr], pSliceHeader,
			pStorage.Slice[0].SliceId, pStorage.ActivePps.ChromaQpIndexOffset)

		if !IsISlice(pSliceHeader.SliceType) {
			if prevSkipped == 0 {
				tmp = H264bsdDecodeExpGolombUnsigned(pStrmData, &skipRun)
				if tmp != HANTRO_OK {
					return tmp
				}
				// skip_run 不得超过剩余宏块数
				// (EPRINT("skip_run") 调试输出已删除)
				if skipRun > (pStorage.PicSizeInMbs - currMbAddr) {
					return HANTRO_NOK
				}
				if skipRun != 0 {
					prevSkipped = HANTRO_TRUE
					// C: memset(&mbLayer->mbPred, 0, sizeof(mbPred_t))
					mbLayer.MbPred = MbPredT{}
					// 标记当前宏块为跳过
					mbLayer.MbType = P_Skip
				}
			}
		}

		if skipRun != 0 {
			// (DEBUG(("Skipping macroblock %d\n", currMbAddr)) 调试输出已删除)
			skipRun--
		} else {
			prevSkipped = HANTRO_FALSE
			tmp = H264bsdDecodeMacroblockLayer(pStrmData, mbLayer,
				&pStorage.Mb[currMbAddr], pSliceHeader.SliceType,
				pSliceHeader.NumRefIdxL0Active)
			if tmp != HANTRO_OK {
				// (EPRINT("macroblock_layer") 调试输出已删除)
				return tmp
			}
		}

		tmp = H264bsdDecodeMacroblock(&pStorage.Mb[currMbAddr], mbLayer,
			currImage, &pStorage.Dpb[0], &qpY, currMbAddr,
			pStorage.ActivePps.ConstrainedIntraPredFlag, data)
		if tmp != HANTRO_OK {
			// (EPRINT("MACRO_BLOCK") 调试输出已删除)
			return tmp
		}

		// 只对首次解码的宏块计数(冗余 slice 的重复宏块不计)
		if pStorage.Mb[currMbAddr].Decoded == 1 {
			mbCount++
		}

		// 位流仍有数据或最后一个 skipRun 尚未消费完时继续处理
		if H264bsdMoreRbspData(pStrmData) != 0 || skipRun != 0 {
			moreMbs = HANTRO_TRUE
		} else {
			moreMbs = HANTRO_FALSE
		}

		// lastMbAddr 只对帧内 slice 更新(帧间 slice 出错时全部宏块都会丢失)
		if IsISlice(pSliceHeader.SliceType) {
			pStorage.Slice[0].LastMbAddr = currMbAddr
		}

		currMbAddr = H264bsdNextMbAddress(pStorage.SliceGroupMap,
			pStorage.PicSizeInMbs, currMbAddr)
		// 位流有数据但当前 slice 组已无更多宏块 -> 错误
		// (EPRINT("Next mb address") 调试输出已删除)
		if moreMbs != 0 && currMbAddr == 0 {
			return HANTRO_NOK
		}

		if moreMbs == HANTRO_FALSE {
			break
		}
	}

	// (EPRINT("Num decoded mbs") 调试输出已删除)
	if (pStorage.Slice[0].NumDecodedMbs + mbCount) > pStorage.PicSizeInMbs {
		return HANTRO_NOK
	}

	pStorage.Slice[0].NumDecodedMbs += mbCount
	return HANTRO_OK
}

// setMbParams 设置当前 slice 内保持不变的宏块参数:去块滤波指示与偏移、
// 色度 QP 偏移及所属 slice ID。C: h264bsd_slice_data.c 254 行 SetMbParams
func setMbParams(pMb *MbStorageT, pSlice *SliceHeaderT, sliceId u32, chromaQpIndexOffset i32) {
	tmp1 := pSlice.DisableDeblockingFilterIdc
	tmp2 := pSlice.SliceAlphaC0Offset
	tmp3 := pSlice.SliceBetaOffset
	pMb.SliceId = sliceId
	pMb.DisableDeblockingFilterIdc = tmp1
	pMb.FilterOffsetA = tmp2
	pMb.FilterOffsetB = tmp3
	pMb.ChromaQpIndexOffset = chromaQpIndexOffset
}

// H264bsdMarkSliceCorrupted 把指定 slice 的宏块标记为损坏(decoded 计数回退)。
// 若 slice 存储的 lastMbAddr 已设置,则从 lastMbAddr 往回 MAX(picWidthInMbs, 10)
// 个宏块处开始标记;否则标记 slice 全部宏块。
// C: h264bsd_slice_data.c 298 行 h264bsdMarkSliceCorrupted
func H264bsdMarkSliceCorrupted(pStorage *StorageT, firstMbInSlice u32) {
	var tmp, i u32
	var sliceId u32
	var currMbAddr u32

	// (ASSERT 调试检查已删除)

	currMbAddr = firstMbInSlice

	sliceId = pStorage.Slice[0].SliceId

	// DecodeSliceData 只为 I slice 设置 lastMbAddr -> 若已设置,从
	// MAX(picWidthInMbs, 10) 个宏块之前开始标记
	if pStorage.Slice[0].LastMbAddr != 0 {
		// (ASSERT(pStorage->mb[pStorage->slice->lastMbAddr].sliceId == sliceId)
		// 调试检查已删除)
		i = pStorage.Slice[0].LastMbAddr - 1
		tmp = 0
		for i > currMbAddr {
			if pStorage.Mb[i].SliceId == sliceId {
				tmp++
				if tmp >= MAX(pStorage.ActiveSps.PicWidthInMbs, u32(10)) {
					break
				}
			}
			i--
		}
		currMbAddr = i
	}

	for {
		if pStorage.Mb[currMbAddr].SliceId == sliceId &&
			pStorage.Mb[currMbAddr].Decoded != 0 {
			pStorage.Mb[currMbAddr].Decoded--
		} else {
			break
		}

		currMbAddr = H264bsdNextMbAddress(pStorage.SliceGroupMap,
			pStorage.PicSizeInMbs, currMbAddr)

		if currMbAddr == 0 {
			break
		}
	}
}
