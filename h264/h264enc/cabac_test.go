package h264enc

import (
	"bytes"
	"encoding/hex"
	"testing"
)

// cabacTestPrefix 模拟 slice header 尾部字节,用于验证 prefix 复制与 carry 回写。
var cabacTestPrefix = []byte{0x65, 0x88, 0x84}

// cabacGoldenCase 是来自 x264 参考实现的黄金向量。
//
// 期望字节由开发期从 x264 cabac.c 抽取的 C 参考程序生成,使用相同的
// prefix、上下文序列、旁路/UE 序列和 frameNum,不引入 cgo 或外部依赖。
type cabacGoldenCase struct {
	name    string
	sliceI  bool
	qp      int
	frame   int
	initFNV uint32
	posBits int
	hex     string
	encode  func(*cabacEncoder)
}

// encodeFixedI 复现 C 参考程序 fixed_i 的编码序列。
func encodeFixedI(c *cabacEncoder) {
	ctxs := [...]int{0, 0, 1, 1, 24, 60, 200, 300, 459}
	bits := [...]bool{true, false, true, false, false, true, true, false, true}
	for i := range ctxs {
		c.Decision(ctxs[i], bits[i])
	}
	for _, b := range [...]bool{true, false, true, true, false} {
		c.Bypass(b)
	}
	c.UEBypass(0, 5)
	c.UEBypass(2, 3)
	c.UEBypass(1, 0)
}

// encodeFixedP 复现 C 参考程序 fixed_p 的编码序列。
func encodeFixedP(c *cabacEncoder) {
	ctxs := [...]int{0, 3, 70, 105, 459}
	bits := [...]bool{false, true, true, false, false}
	for i := range ctxs {
		c.Decision(ctxs[i], bits[i])
	}
	c.Bypass(false)
	c.Bypass(true)
	c.UEBypass(3, 7)
}

// encodeRandom 复现 C 参考程序 random_case 的确定性伪随机序列。
func encodeRandom(iters int) func(*cabacEncoder) {
	return func(c *cabacEncoder) {
		rng := uint32(123456789)
		for i := 0; i < iters; i++ {
			rng = rng*1664525 + 1013904223
			ctx := int((rng >> 8) % cabacNumContexts)
			bit := (rng>>20)&1 != 0
			c.Decision(ctx, bit)
			if i%5 == 0 {
				c.Bypass((rng>>3)&1 != 0)
			}
			if i%17 == 0 {
				c.UEBypass(i%4, int(rng&15))
			}
		}
	}
}

// cabacGoldenCases 汇总固定与随机序列的黄金向量。
var cabacGoldenCases = []cabacGoldenCase{
	{
		name: "FIXED-I", sliceI: true, qp: 26, frame: 7,
		initFNV: 0xe6581153, posBits: 20,
		hex:    "658884fc98b0a4c5",
		encode: encodeFixedI,
	},
	{
		name: "FIXED-P", sliceI: false, qp: 32, frame: 0,
		initFNV: 0x50f96e42, posBits: 10,
		hex:    "658884ee7d7fd9",
		encode: encodeFixedP,
	},
	{
		name: "QP0-I", sliceI: true, qp: 0, frame: 31,
		initFNV: 0xfacca517, posBits: 23,
		hex:    "658884fe3104d50b80",
		encode: encodeFixedI,
	},
	{
		name: "RAND-I", sliceI: true, qp: 26, frame: 7,
		initFNV: 0xe6581153, posBits: 940,
		hex: "658884a7f7d0555877677050d658944bffbc45edebf4e03a143d0044483759" +
			"5af8c797194254f3ebcd1825dd7eb39510d3670410f4d46c23090c7ac88a8c" +
			"1cd1cb8a0f6bc5579a1904a5395b5b1fdfad27977114278e6b66b90f2fe86" +
			"b4efdd08f3fdaad0bd7e784e90ffc18a387630ff3f286ede09e389be4084d",
		encode: encodeRandom(500),
	},
	{
		name: "RAND-P", sliceI: false, qp: 32, frame: 0,
		initFNV: 0x50f96e42, posBits: 878,
		hex: "65888409e1c745f97d08cb8e99c91efdcee047acc37e0d8e9c546709177343" +
			"95e7d6439ffaabc05ff328baea77d88479ca0a163e1ec8e1ee3ebf48f53baf" +
			"78a057758831df15a4c04a84fb334ec33029ba4e00fcf0072b4e3315501ade" +
			"ee2cbdd052e952b61c688b01bf2fb77ed890ebd9e95d",
		encode: encodeRandom(500),
	},
}

// cabacStateFNV 计算 460 个上下文状态的 FNV-1a 校验值,用于整体比对初始化表。
func cabacStateFNV(c *cabacEncoder) uint32 {
	h := uint32(2166136261)
	for _, s := range c.state {
		h ^= uint32(s)
		h *= 16777619
	}
	return h
}

// TestCABACGoldenVectors 对照 x264 参考输出验证完整字节序列、初始化表和位计数。
func TestCABACGoldenVectors(t *testing.T) {
	for _, tc := range cabacGoldenCases {
		t.Run(tc.name, func(t *testing.T) {
			var c cabacEncoder
			c.Init(cabacTestPrefix, tc.sliceI, tc.qp)
			if got := cabacStateFNV(&c); got != tc.initFNV {
				t.Fatalf("初始化状态校验值 = %08x, want %08x", got, tc.initFNV)
			}
			tc.encode(&c)
			if got := c.PosBits(); got != tc.posBits {
				t.Fatalf("Terminal 前 PosBits = %d, want %d", got, tc.posBits)
			}
			c.Terminal()
			got := hex.EncodeToString(c.Flush(tc.frame))
			if got != tc.hex {
				t.Fatalf("输出字节不一致\n got %s\nwant %s", got, tc.hex)
			}
		})
	}
}

// TestCABACReuseAcrossSlices 验证跨 slice 复用会完整重置上下文、算术状态和输出缓冲。
func TestCABACReuseAcrossSlices(t *testing.T) {
	var c cabacEncoder
	for _, tc := range cabacGoldenCases {
		c.Init(cabacTestPrefix, tc.sliceI, tc.qp)
		tc.encode(&c)
		c.Terminal()
		if got := hex.EncodeToString(c.Flush(tc.frame)); got != tc.hex {
			t.Fatalf("%s 复用后输出不一致\n got %s\nwant %s", tc.name, got, tc.hex)
		}
	}
}

// TestCABACInitContexts 检查初始化映射、QP 截断和 prefix 复制行为。
func TestCABACInitContexts(t *testing.T) {
	cases := []struct {
		name   string
		sliceI bool
		qp     int
		ctx    int
		want   uint8
	}{
		{"I-qp26-ctx0", true, 26, 0, 34},
		{"I-qp26-ctx6", true, 26, 6, 93},
		{"P-qp32-ctx0", false, 32, 0, 50},
		{"P-qp32-ctx6", false, 32, 6, 113},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var c cabacEncoder
			c.Init(nil, tc.sliceI, tc.qp)
			if got := c.state[tc.ctx]; got != tc.want {
				t.Fatalf("state[%d] = %d, want %d", tc.ctx, got, tc.want)
			}
		})
	}

	var low, high, clampLow, clampHigh cabacEncoder
	low.Init(nil, false, -5)
	clampLow.Init(nil, false, 0)
	if low.state != clampLow.state {
		t.Fatal("负 QP 未按 0 截断")
	}
	high.Init(nil, false, 99)
	clampHigh.Init(nil, false, cabacMaxQP)
	if high.state != clampHigh.state {
		t.Fatalf("超出上限的 QP 未按 %d 截断", cabacMaxQP)
	}

	prefix := []byte{0x65, 0x88, 0x84}
	var c cabacEncoder
	c.Init(prefix, true, 26)
	prefix[2] = 0
	c.Terminal()
	got := c.Flush(0)
	if !bytes.Equal(got[:3], []byte{0x65, 0x88, 0x84}) {
		t.Fatalf("Init 未复制 prefix: %x", got[:3])
	}
}

// TestCABACDecisionNoUpdate 验证 DecisionNoUpdate 与 Decision 行为一致,
// 两者都必须更新上下文状态,否则解码端会与编码端漂移。
func TestCABACDecisionNoUpdate(t *testing.T) {
	var a, b cabacEncoder
	a.Init(nil, true, 26)
	b.Init(nil, true, 26)
	a.Decision(24, true)
	b.DecisionNoUpdate(24, true)
	if a.state != b.state {
		t.Fatal("DecisionNoUpdate 与 Decision 的上下文状态不一致")
	}
	if a.PosBits() != b.PosBits() {
		t.Fatalf("PosBits 不一致: %d != %d", a.PosBits(), b.PosBits())
	}
}

// TestCABACFlushDeterministic 验证相同输入输出稳定,且重复 Flush 不追加数据。
func TestCABACFlushDeterministic(t *testing.T) {
	var a, b cabacEncoder
	a.Init(cabacTestPrefix, true, 26)
	b.Init(cabacTestPrefix, true, 26)
	encodeFixedI(&a)
	encodeFixedI(&b)
	a.Terminal()
	b.Terminal()
	first := append([]byte(nil), a.Flush(7)...)
	second := append([]byte(nil), b.Flush(7)...)
	if !bytes.Equal(first, second) {
		t.Fatalf("相同输入输出不一致\n%x\n%x", first, second)
	}
	again := a.Flush(7)
	if !bytes.Equal(first, again) {
		t.Fatalf("重复 Flush 改写了输出\n%x\n%x", first, again)
	}
}
