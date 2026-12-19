package h264enc

import (
	"testing"
	"unsafe"
)

// TestCABACEncoderAsmLayout 固定 CABAC 批处理汇编使用的字段偏移，
// 防止 cabacEncoder 布局变化导致汇编读写错位。
func TestCABACEncoderAsmLayout(t *testing.T) {
	var c cabacEncoder
	if unsafe.Offsetof(c.low) != 0 || unsafe.Offsetof(c.rng) != 8 ||
		unsafe.Offsetof(c.queue) != 16 || unsafe.Offsetof(c.outstanding) != 24 ||
		unsafe.Offsetof(c.buf) != 32 || unsafe.Offsetof(c.pos) != 56 ||
		unsafe.Offsetof(c.state) != 72 {
		t.Fatalf("cabacEncoder 布局变化：low=%d rng=%d queue=%d outstanding=%d buf=%d pos=%d state=%d",
			unsafe.Offsetof(c.low), unsafe.Offsetof(c.rng), unsafe.Offsetof(c.queue),
			unsafe.Offsetof(c.outstanding), unsafe.Offsetof(c.buf),
			unsafe.Offsetof(c.pos), unsafe.Offsetof(c.state))
	}
	// 切片头 ptr/len/cap 位于 buf 偏移 0/8/16，汇编按 32/40/48 直接访问。
	c.buf = make([]byte, 3, 7)
	base := unsafe.Pointer(&c)
	if got := *(*unsafe.Pointer)(unsafe.Add(base, 32)); got != unsafe.Pointer(&c.buf[0]) {
		t.Fatalf("buf.ptr 偏移不符: %p != %p", got, &c.buf[0])
	}
	if got := *(*int)(unsafe.Add(base, 40)); got != 3 {
		t.Fatalf("buf.len 偏移不符: %d", got)
	}
	if got := *(*int)(unsafe.Add(base, 48)); got != 7 {
		t.Fatalf("buf.cap 偏移不符: %d", got)
	}
}
