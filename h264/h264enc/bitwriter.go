// Package h264enc 是 minih264(lieff/minih264,CC0)标量编码核心的纯 Go 复刻。
//
// 移植范围:仅 baseline profile(66)、CAVLC、I/P 帧;剥离 SVC、SIMD、多线程。
// 输出为 H.264 Annex-B 裸流,验证目标:与 C 版在同输入同配置下产生 bit-exact 的比特流。
//
// 主要模块划分(对应 C 源码段):
//   - bitwriter.go  比特流写器(对应 h264e_bs_*)
//   - nal.go        NAL 封装:起始码、stop bit、emulation prevention(对应 nal_start/nal_end/nal_put_esc)
//   - 其余模块(tables/params/encoder/slice/mb_write/intra/transform/inter/deblock/rc/pixel)按里程碑逐步移植
package h264enc

import "math/bits"

// BitWriter 按大端序(MSB first)逐位写入码流。
//
// 与 minih264 的 32 位字缓冲实现不同,这里直接按字节输出,
// 两者产出的比特序列等价(移植验证以最终比特流 bit-exact 为准)。
type BitWriter struct {
	buf   []byte // 已写出的完整字节
	cache uint64 // 尚未凑满字节的位,低 nbits 位有效,高位为 0
	nbits int    // cache 中的有效位数,始终 < 8
}

// NewBitWriter 创建比特流写器。
func NewBitWriter() *BitWriter { return &BitWriter{} }

// Reset 清空写器并复用底层缓冲,避免每帧分配。
func (w *BitWriter) Reset() {
	w.cache = 0
	w.nbits = 0
	w.buf = w.buf[:0]
}

// Bytes 返回已写出的字节切片,仅在下次写入前有效。
func (w *BitWriter) Bytes() []byte { return w.buf }

// PosBits 返回已写入的总位数(等价 minih264 的 bs_get_pos_bits)。
func (w *BitWriter) PosBits() int { return len(w.buf)*8 + w.nbits }

// PutBits 写入 n 位,val 高于 n 的位被忽略;n 取值 [0,32]。
func (w *BitWriter) PutBits(n int, val uint32) {
	if n <= 0 {
		return
	}
	if n < 32 {
		val &= (1 << uint(n)) - 1
	}
	w.cache = w.cache<<uint(n) | uint64(val)
	w.nbits += n
	for w.nbits >= 8 {
		w.nbits -= 8
		w.buf = append(w.buf, byte(w.cache>>uint(w.nbits)))
	}
	w.cache &= (uint64(1) << uint(w.nbits)) - 1
}

// PutU1 写入 1 位。
func (w *BitWriter) PutU1(b uint32) { w.PutBits(1, b) }

// PutGolomb 写入无符号 Exp-Golomb 码。
//
//	0 => 1          3 => 00100
//	1 => 010        4 => 00101
//	2 => 011        5 => 00110
func (w *BitWriter) PutGolomb(val uint32) {
	size := bits.Len32(val + 1)
	w.PutBits(2*size-1, val+1)
}

// PutSGolomb 写入有符号 Exp-Golomb 码(映射:0=>0, 1=>1, -1=>2, 2=>3, -2=>4)。
func (w *BitWriter) PutSGolomb(val int32) {
	v := int32(2*val - 1)
	v ^= v >> 31 // zigzag:与 minih264 的 val ^= val>>31 一致
	w.PutGolomb(uint32(v))
}

// ByteAlign 补零到字节边界,返回对齐后的总位数(等价 bs_byte_align)。
func (w *BitWriter) ByteAlign() int {
	pos := w.PosBits()
	if pad := -pos & 7; pad != 0 {
		w.PutBits(pad, 0)
	}
	return pos + (-pos & 7)
}
