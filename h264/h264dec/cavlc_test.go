package h264dec

// 文件说明:CAVLC 残差块解码的边界安全与合法性回归测试(TASK-171 审计修复)。
//
// H264bsdDecodeResidualBlockCavlc 的 coeffLevel 输出缓冲按调用契约需要容纳
// maxNumCoeff 个系数。仓内解码链固定传 16 级冲存的块切片,契约自洽;但对
// 外部直接传入"短缓冲 + 过大 maxNumCoeff"的场景,修复前组合阶段会按位流
// 内容写到缓冲之外(实证:8 项缓冲 + maxNumCoeff=16 时 index out of range
// panic)。修复口径:缓冲容量不足 maxNumCoeff 时按非法入参返回 HANTRO_NOK,
// 不改变任何合法码流的解码结果。

import "testing"

// TestDecodeResidualBlockCavlcShortBufferRejected 固化短缓冲防护:同一条
// totalCoeff=6 的码流在 8 项缓冲上必须被拒绝而非越界写,在 16 项缓冲上
// 正常解出且与合法期望一致。
func TestDecodeResidualBlockCavlcShortBufferRejected(t *testing.T) {
	// nC∈[2,4) 的 coeff_token(4,3) 起步:totalCoeff=4、trailingOnes=3,
	// 后接 3 个电平与 total_zeros(12)、3 个 run_before(0),
	// 最终 totalCoeff=6,覆盖电平/零游程/组合写回全链路。
	data := []byte{0x21, 0x07, 0xE0}

	// 短缓冲:修复前 panic(index out of range [10] with length 8)
	short := make([]i32, 8)
	strm := &StrmDataT{PStrmBuffStart: data, PStrmCurrPos: data, StrmBuffSize: u32(len(data))}
	if r := H264bsdDecodeResidualBlockCavlc(strm, short, 2, 16); r&0xF != HANTRO_NOK {
		t.Fatalf("短缓冲应返回 HANTRO_NOK,实际 %#x", r)
	}

	// 完整缓冲:合法解码期望(由修复前合法路径实测冻结)
	full := make([]i32, 16)
	strm = &StrmDataT{PStrmBuffStart: data, PStrmCurrPos: data, StrmBuffSize: u32(len(data))}
	r := H264bsdDecodeResidualBlockCavlc(strm, full, 2, 16)
	if r&0xF != HANTRO_OK {
		t.Fatalf("完整缓冲应解码成功,实际 %#x", r)
	}
	if numCoeffs := (r >> 4) & 0xFF; numCoeffs != 6 {
		t.Fatalf("numCoeffs 期望 6,实际 %d", numCoeffs)
	}
	wantLevels := []struct {
		idx int
		val i32
	}{{0, -1}, {1, -1}, {2, 3}, {3, 1}, {4, -1}, {10, 1}}
	for _, wl := range wantLevels {
		if full[wl.idx] != wl.val {
			t.Fatalf("coeffLevel[%d] 期望 %d,实际 %d", wl.idx, wl.val, full[wl.idx])
		}
	}
	for i, v := range full {
		if i == 0 || i == 1 || i == 2 || i == 3 || i == 4 || i == 10 {
			continue
		}
		if v != 0 {
			t.Fatalf("coeffLevel[%d] 应保持 0,实际 %d", i, v)
		}
	}
}

// TestDecodeResidualBlockCavlcShortBufferChromaDc 固化色度 DC 场景:该块
// maxNumCoeff=4,按调用契约 4 项缓冲即应可用(子切片 [4:] 的仓内用法),
// 短于 maxNumCoeff 的缓冲仍拒绝。
func TestDecodeResidualBlockCavlcShortBufferChromaDc(t *testing.T) {
	// nC=-1(2^32-1)色度 DC,coeff_token(0,0) 对应码字 "10"(码长 2),
	// totalCoeff=0,无后续语法元素。
	ncChromaDC := -i32(1)
	data := []byte{0x40, 0x00, 0x00, 0x00}

	exact := make([]i32, 4)
	strm := &StrmDataT{PStrmBuffStart: data, PStrmCurrPos: data, StrmBuffSize: u32(len(data))}
	r := H264bsdDecodeResidualBlockCavlc(strm, exact, ncChromaDC, 4)
	if r&0xF != HANTRO_OK {
		t.Fatalf("容量恰为 maxNumCoeff 的缓冲应可用,实际 %#x", r)
	}
	if numCoeffs := (r >> 4) & 0xFF; numCoeffs != 0 {
		t.Fatalf("totalCoeff 期望 0,实际 %d", numCoeffs)
	}

	short := make([]i32, 2)
	strm = &StrmDataT{PStrmBuffStart: data, PStrmCurrPos: data, StrmBuffSize: u32(len(data))}
	if r := H264bsdDecodeResidualBlockCavlc(strm, short, ncChromaDC, 4); r&0xF != HANTRO_NOK {
		t.Fatalf("容量 2 < maxNumCoeff=4 应拒绝,实际 %#x", r)
	}
}
