package h264enc

import "testing"

// bitsStr 将 []byte 渲染为二进制位串,便于与手算黄金值比对。
func bitsStr(t *testing.T, b []byte, nbits int) string {
	t.Helper()
	s := ""
	for i := 0; i < nbits; i++ {
		if b[i/8]&(1<<(7-uint(i%8))) != 0 {
			s += "1"
		} else {
			s += "0"
		}
	}
	return s
}

// mustBitsStr 渲染已写位串(先落盘 cache 中未满字节的位),只含有效码位、不含对齐补零。
func mustBitsStr(t *testing.T, w *BitWriter) string {
	t.Helper()
	pos := w.PosBits()
	w.ByteAlign()
	return bitsStr(t, w.Bytes(), pos)
}

// TestPutBits 验证跨字节的位拼接顺序(MSB first)。
func TestPutBits(t *testing.T) {
	w := NewBitWriter()
	w.PutBits(3, 0b101)
	w.PutBits(5, 0b00111)
	if w.PosBits() != 8 {
		t.Fatalf("PosBits = %d, want 8", w.PosBits())
	}
	got := w.Bytes()
	if len(got) != 1 || got[0] != 0xA7 {
		t.Fatalf("bytes = %X, want A7", got)
	}
}

// TestPutGolomb 验证 Exp-Golomb 编码,黄金值手算并与 minih264 注释一致:
// [0]=>1, [1..2]=>01x, [3..6]=>001xx, [7..14]=>0001xxx。
func TestPutGolomb(t *testing.T) {
	cases := []struct {
		val  uint32
		want string
	}{
		{0, "1"},
		{1, "010"},
		{2, "011"},
		{3, "00100"},
		{4, "00101"},
		{5, "00110"},
		{6, "00111"},
		{7, "0001000"},
		{14, "0001111"},
	}
	for _, c := range cases {
		w := NewBitWriter()
		w.PutGolomb(c.val)
		if got := mustBitsStr(t, w); got != c.want {
			t.Errorf("PutGolomb(%d) = %s, want %s", c.val, got, c.want)
		}
	}
}

// TestPutSGolomb 验证有符号映射:0=>0, 1=>1, -1=>2, 2=>3, -2=>4, 3=>5, -3=>6。
func TestPutSGolomb(t *testing.T) {
	cases := []struct {
		val  int32
		want string
	}{
		{0, "1"},
		{1, "010"},
		{-1, "011"},
		{2, "00100"},
		{-2, "00101"},
		{3, "00110"},
		{-3, "00111"},
	}
	for _, c := range cases {
		w := NewBitWriter()
		w.PutSGolomb(c.val)
		if got := mustBitsStr(t, w); got != c.want {
			t.Errorf("PutSGolomb(%d) = %s, want %s", c.val, got, c.want)
		}
	}
}

// TestByteAlign 验证补零对齐后的位数与内容。
func TestByteAlign(t *testing.T) {
	w := NewBitWriter()
	w.PutBits(3, 0b101)
	pos := w.ByteAlign()
	if pos != 8 || w.PosBits() != 8 {
		t.Fatalf("align pos = %d/%d, want 8/8", pos, w.PosBits())
	}
	if got := w.Bytes(); len(got) != 1 || got[0] != 0xA0 {
		t.Fatalf("bytes = %X, want A0", got)
	}
}
