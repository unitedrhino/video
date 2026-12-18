package h264enc

import (
	"bytes"
	"testing"
)

// TestAppendEP3B 验证 emulation prevention:连续两个 0x00 后跟 ≤0x03 时插入 0x03,
// 与 minih264 的 nal_count_esc/nal_put_esc 行为逐例对齐。
func TestAppendEP3B(t *testing.T) {
	cases := []struct {
		in  []byte
		out []byte
	}{
		{[]byte{0, 0, 0}, []byte{0, 0, 3, 0}},
		{[]byte{0, 0, 1}, []byte{0, 0, 3, 1}},
		{[]byte{0, 0, 2}, []byte{0, 0, 3, 2}},
		{[]byte{0, 0, 3}, []byte{0, 0, 3, 3}},
		{[]byte{0, 0, 4}, []byte{0, 0, 4}},
		{[]byte{0, 0}, []byte{0, 0}},
		{[]byte{1, 0, 0, 2}, []byte{1, 0, 0, 3, 2}},
		{[]byte{0, 0, 0, 0}, []byte{0, 0, 3, 0, 0}},
	}
	for i, c := range cases {
		got := appendEP3B(nil, c.in)
		if !bytes.Equal(got, c.out) {
			t.Errorf("case %d: EP3B(% X) = % X, want % X", i, c.in, got, c.out)
		}
	}
}

// TestNALWriter 验证端到端 NAL 组装:起始码 + header + 内容含 00 00 01 的转义。
//
// 手算:写 4 字节 {12,00,00,01} 后 stop bit 另起第 5 字节并补零 → rbsp = {12,00,00,01,80};
// EP3B 在 00 00 01 处插入 3 → {12,00,00,03,01,80}。
func TestNALWriter(t *testing.T) {
	w := NewNALWriter(nil)
	w.Start(0x67)
	bw := w.Bits()
	bw.PutBits(8, 0x12)
	bw.PutBits(8, 0x00)
	bw.PutBits(8, 0x00)
	bw.PutBits(8, 0x01)
	w.End()

	want := []byte{0, 0, 0, 1, 0x67, 0x12, 0x00, 0x00, 0x03, 0x01, 0x80}
	if got := w.Bytes(); !bytes.Equal(got, want) {
		t.Fatalf("nal = % X, want % X", got, want)
	}
	if got := w.CurNAL(); !bytes.Equal(got, want) {
		t.Fatalf("cur nal = % X, want % X", got, want)
	}

	// 第二个 NAL 应接在流尾且起始码正确。
	w.Start(0x68)
	w.Bits().PutBits(8, 0xFF)
	w.End()
	want2 := append(append([]byte{}, want...), 0, 0, 0, 1, 0x68, 0xFF, 0x80)
	if got := w.Bytes(); !bytes.Equal(got, want2) {
		t.Fatalf("stream = % X, want % X", got, want2)
	}
}
