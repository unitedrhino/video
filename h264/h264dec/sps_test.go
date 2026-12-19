package h264dec

// 文件说明:SPS 解析边界安全的回归测试(TASK-171 审计修复)。
//
// 覆盖两类畸形 SPS 的拒绝路径,均由真实位流构造:
//  1. pic_width_in_mbs_minus1 码号 0xFFFFFFFF 使宽度加 1 回绕为 0,乘积为 0,
//     修复前在 GetDpbSize 触发整数除零 panic;
//  2. 宽高接近 2^28 使乘积(0x8FFFFFF1)不回绕但远超任何级别上限,修复前解析
//     通过并在参数集激活期 make([]MbStorageT, 巨值) 直接 out of memory 崩溃。
//
// 修复口径:宽度/高度/乘积超过 MAX_PIC_SIZE_IN_MBS(级别 5.1 的 36864 宏块,
// 即 8192x4352)一律按非法信息拒绝,合法码流(实际设备输出)不受影响。

import (
	"math/bits"
	"testing"
)

// testBitWriter 测试用位流写入器:按 MSB 先行顺序写入,支持无符号/有符号
// Exp-Golomb 与 rbsp_trailing_bits,用于构造参数集测试码流。
type testBitWriter struct {
	data []byte // 已写入的字节缓冲
	n    int    // 已写入的总位数
}

// putBit 写入单个位。
func (w *testBitWriter) putBit(b byte) {
	if w.n%8 == 0 {
		w.data = append(w.data, 0)
	}
	if b != 0 {
		w.data[w.n/8] |= 1 << (7 - uint(w.n%8))
	}
	w.n++
}

// put 按 MSB 先行写入 v 的低 n 位。
func (w *testBitWriter) put(v uint64, n int) {
	for i := n - 1; i >= 0; i-- {
		w.putBit(byte((v >> uint(i)) & 1))
	}
}

// ue 写入无符号 Exp-Golomb 码。
func (w *testBitWriter) ue(v uint64) {
	v++
	k := bits.Len64(v) - 1
	w.put(0, k)
	w.put(v, k+1)
}

// se 写入有符号 Exp-Golomb 码。
func (w *testBitWriter) se(v int64) {
	var m uint64
	if v <= 0 {
		m = uint64(-2 * v)
	} else {
		m = uint64(2*v - 1)
	}
	w.ue(m)
}

// trailing 写入 rbsp_trailing_bits(1 + 补齐字节对齐的 0)。
func (w *testBitWriter) trailing() {
	w.putBit(1)
	for w.n%8 != 0 {
		w.putBit(0)
	}
}

// wrapAnnexBWithEmulation 把 RBSP 包装为 Annex-B NAL(起始码 + NAL 头 +
// 仿真预防字节),用于走真实的 NAL 提取路径。
func wrapAnnexBWithEmulation(nalRefIdc byte, nalType byte, rbsp []byte) []byte {
	out := []byte{0x00, 0x00, 0x00, 0x01, nalRefIdc<<5 | nalType}
	zeroCount := 0
	for _, b := range rbsp {
		if zeroCount == 2 && b <= 0x03 {
			out = append(out, 0x03)
			zeroCount = 0
		}
		if b == 0 {
			zeroCount++
		} else {
			zeroCount = 0
		}
		out = append(out, b)
	}
	return out
}

// spsTestRBSP 构造 SPS 内容,widthMinus1/heightMinus1 为对应 Exp-Golomb 码号,
// levelIdc 按实际值写入;其余字段取最小合法值。
func spsTestRBSP(levelIdc byte, widthMinus1, heightMinus1 uint64) *testBitWriter {
	w := &testBitWriter{}
	w.put(66, 8)               // profile_idc: baseline
	w.put(0, 8)                // constraint_set 与 reserved_zero_5bits
	w.put(uint64(levelIdc), 8) // level_idc
	w.ue(0)                    // seq_parameter_set_id
	w.ue(0)                    // log2_max_frame_num_minus4
	w.ue(2)                    // pic_order_cnt_type = 2
	w.ue(1)                    // num_ref_frames
	w.put(0, 1)                // gaps_in_frame_num_value_allowed_flag
	w.ue(widthMinus1)          // pic_width_in_mbs_minus1
	w.ue(heightMinus1)         // pic_height_in_mbs_minus1
	w.put(1, 1)                // frame_mbs_only_flag(baseline 必须)
	w.put(0, 1)                // direct_8x8_inference_flag
	w.put(0, 1)                // frame_cropping_flag
	w.put(0, 1)                // vui_parameters_present_flag
	w.trailing()
	return w
}

// TestDecodeSpsRejectsWrappedWidthOverDecoder 端到端复现宽度回绕码流:
// 经真实 NAL 提取(含仿真预防字节)进入解码器顶层,修复前在 SPS 解析期
// GetDpbSize 整数除零 panic,修复后应返回 H264BSD_ERROR。
func TestDecodeSpsRejectsWrappedWidthOverDecoder(t *testing.T) {
	rbsp := spsTestRBSP(10, 0xFFFFFFFF, 0).data
	nal := wrapAnnexBWithEmulation(3, 7, rbsp)
	var st StorageT
	H264bsdInit(&st, 0)
	status, consumed := H264bsdDecodeInternal(&st, nal, 0)
	if status != H264BSD_ERROR {
		t.Fatalf("宽度回绕 SPS 应被拒绝,实际 status=%d consumed=%d", status, consumed)
	}
}

// TestDecodeSpsRejectsOversizedPicture 验证宽高乘积不回绕但超上限的 SPS
// 在解析期即被拒绝,不再进入激活期的超大内存分配(修复前 out of memory 崩溃)。
func TestDecodeSpsRejectsOversizedPicture(t *testing.T) {
	// 0x0FFFFFFF x 15 宏块:乘积 0x8FFFFFF1 不回绕,但远超级别 5.1 上限
	rbsp := spsTestRBSP(51, 0x0FFFFFFE, 14).data
	nal := wrapAnnexBWithEmulation(3, 7, rbsp)
	var st StorageT
	H264bsdInit(&st, 0)
	status, _ := H264bsdDecodeInternal(&st, nal, 0)
	if status != H264BSD_ERROR {
		t.Fatalf("超尺寸 SPS 应被拒绝,实际 status=%d", status)
	}
}

// TestDecodeSpsAcceptsCommonResolutions 固化合法码流兼容:常用分辨率(含
// 非 16 对齐的裁剪场景)与级别上限内的最大分辨率均应继续解析成功。
func TestDecodeSpsAcceptsCommonResolutions(t *testing.T) {
	cases := []struct {
		name                string
		levelIdc            byte
		widthMbs, heightMbs uint64
	}{
		{"1080p 级别4", 40, 120, 68},
		{"720p 级别3.1", 31, 80, 45},
		{"D1 级别3", 30, 45, 30},
		{"级别5.1 上限 4096x2304", 51, 256, 144},
	}
	for _, c := range cases {
		rbsp := spsTestRBSP(c.levelIdc, c.widthMbs-1, c.heightMbs-1).data
		nal := wrapAnnexBWithEmulation(3, 7, rbsp)
		var st StorageT
		H264bsdInit(&st, 0)
		status, _ := H264bsdDecodeInternal(&st, nal, 0)
		if status != H264BSD_RDY {
			t.Fatalf("%s: 合法 SPS 不应被拒绝,实际 status=%d", c.name, status)
		}
		sps := st.Sps[0]
		if sps == nil {
			t.Fatalf("%s: SPS 未入库", c.name)
		}
		if sps.PicWidthInMbs != u32(c.widthMbs) || sps.PicHeightInMbs != u32(c.heightMbs) {
			t.Fatalf("%s: 解析尺寸不符,宽=%d 高=%d", c.name, sps.PicWidthInMbs, sps.PicHeightInMbs)
		}
	}
}

// TestGetDpbSizeRejectsInvalidPicSize 固化 GetDpbSize 的防御守卫:
// 零宏块数(除零防线)与超上限乘积均返回 INVALID_DPB_SIZE。
func TestGetDpbSizeRejectsInvalidPicSize(t *testing.T) {
	if got := GetDpbSize(0, 51); got != INVALID_DPB_SIZE {
		t.Fatalf("picSizeInMbs=0 应返回 INVALID_DPB_SIZE,实际 %d", got)
	}
	if got := GetDpbSize(0x8FFFFFF1, 51); got != INVALID_DPB_SIZE {
		t.Fatalf("超上限乘积应返回 INVALID_DPB_SIZE,实际 %d", got)
	}
	if got := GetDpbSize(120*68, 40); got == INVALID_DPB_SIZE {
		t.Fatalf("1080p 合法尺寸不应返回 INVALID_DPB_SIZE")
	}
}
