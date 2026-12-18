package hevc

import (
	"math"
	"math/bits"
	"unsafe"
)

const nContexts = 179

const (
	cabacBits = 16
	cabacMask = 1<<cabacBits - 1
)

// rateShift is the fraction of a bit the rate estimates count in.
const rateShift = 15

var (
	lpsRange   [4][128]uint8
	transState [256]uint8

	// entropyBits is what one bin costs, indexed by the state with its low bit
	// set when the bin is not the most probable symbol. Derived from
	// rangeTabLPS, mid-range in each of its four buckets.
	entropyBits [128]uint32

	// binNext 打包 decodeBin 热路径所需的查表结果：bits 0-7 LPS 区间，
	// bits 8-14 MPS 路径新状态，bits 15-21 LPS 路径新状态；按区间桶与状态索引。
	binNext [4][256]uint32

	// renormShift 按区间 rng 逐值索引重归一化移位量，替代 bits.Len32 调用。
	renormShift [512]uint8

	// renormVal 为 renormShift 对应的归一化结果 (i << renormShift[i])，省去
	// decodeBin 中对 rng 的变长移位。
	renormVal [512]uint16
)

func init() {
	for g := range lpsRange {
		for st := range 64 {
			lpsRange[g][2*st] = rangeTabLPS[st][g]
			lpsRange[g][2*st+1] = rangeTabLPS[st][g]
		}
	}

	for st := range 64 {
		var mps, lps float64

		for g := range 4 {
			r := float64(256+64*g) + 31.5
			l := float64(rangeTabLPS[st][g])
			mps -= math.Log2((r - l) / r)
			lps -= math.Log2(l / r)
		}

		entropyBits[2*st] = uint32(math.Round(mps / 4 * (1 << rateShift)))
		entropyBits[2*st+1] = uint32(math.Round(lps / 4 * (1 << rateShift)))
	}

	for st := range 64 {
		mps := st + 1
		if st >= 62 {
			mps = st
		}

		lps := int(transIdxLPS[st])

		for v := range 2 {
			s := 2*st + v

			transState[128+s] = uint8(2*mps + v)

			flipped := v
			if st == 0 {
				flipped = 1 - v
			}

			transState[127-s] = uint8(2*lps + flipped)
		}
	}

	// binNext 把 decodeBin 需要的 LPS 区间与两条转移路径的新状态打包成单个
	// 表项，热路径上一次查表即可拿到全部结果，省去 transState 二次查表。
	// 位布局：bits 0-7 LPS 区间；bits 8-14 MPS 路径新状态；bits 15-21 LPS 路径新状态。
	for g := range 4 {
		for st := range 64 {
			mps := st + 1
			if st >= 62 {
				mps = st
			}

			lps := int(transIdxLPS[st])

			for v := range 2 {
				s := 2*st + v

				flipped := v
				if st == 0 {
					flipped = 1 - v
				}

				binNext[g][s] = uint32(rangeTabLPS[st][g]) |
					uint32(2*mps+v)<<8 |
					uint32(2*lps+flipped)<<15
			}
		}
	}

	// renormShift 按区间 rng 逐值索引重归一化移位量（9-bitLen），替代
	// bits.Len32；解码中 rng' ∈ [2,510]，小值区间移位量不随桶恒定，须逐值。
	for i := 1; i < 512; i++ {
		renormShift[i] = uint8(9 - bits.Len32(uint32(i)))
		renormVal[i] = uint16(uint32(i) << renormShift[i])
	}
}

func normShift(r uint32) uint {
	return uint(9 - bits.Len32(r))
}

type cabac struct {
	low   uint32
	rng   uint32
	data  []byte
	pos   int
	state [nContexts]uint8
}

func (c *cabac) init(data []byte, off int) error {
	if off < 0 || off+2 > len(data) {
		return ErrInvalid
	}

	c.data = data
	c.low = uint32(data[off])<<18 + uint32(data[off+1])<<10 + 1<<9
	c.rng = 0x1fe
	c.pos = off + 2

	return nil
}

func (c *cabac) initContexts(qp int32, t sliceType, cabacInit bool) {
	row := &initValues[initType(t, cabacInit)]

	for i := 0; i < nContexts; i++ {
		c.state[i] = initState(row[i], qp)
	}
}

func initType(t sliceType, cabacInit bool) int {
	n := 2 - int(t)
	if cabacInit && t != sliceI {
		n ^= 3
	}

	return n
}

func initState(v uint8, qp int32) uint8 {
	m := int32(v>>4)*5 - 45
	n := int32(v&0x0f)<<3 - 16

	if qp < 0 {
		qp = 0
	} else if qp > 51 {
		qp = 51
	}

	s := 2*((m*qp>>4)+n) - 127
	s ^= s >> 31

	if s > 124 {
		s = 124 + s&1
	}

	return uint8(s)
}

func (c *cabac) byteAt(i int) uint32 {
	if i < len(c.data) {
		return uint32(c.data[i])
	}

	return 0
}

// nextTwo 一次读取 pos/pos+1 两字节的窗口贡献（大端式 9/1 位移），
// 常用路径只做一次长度检查；越界位置保持原 byteAt 补零语义。
func (c *cabac) nextTwo() uint32 {
	i := c.pos
	if i+1 < len(c.data) {
		return uint32(c.data[i])<<9 + uint32(c.data[i+1])<<1
	}
	return c.byteAt(i)<<9 + c.byteAt(i+1)<<1
}

// refill 用 18 位窗口补齐 low 的低 15 位并前进两个字节；流尾部由 nextTwo 补零。
func (c *cabac) refill() {
	c.low += c.nextTwo() - cabacMask
	c.pos += 2
}

func (c *cabac) refillShifted() {
	i := uint(bits.TrailingZeros32(c.low) - cabacBits)
	x := c.nextTwo() - cabacMask
	c.low += x << i
	c.pos += 2
}

func (c *cabac) decodeBin(ctx int) uint32 {
	// 调用方上下文恒位于 [0,nContexts-1]；按字节地址访问消除每 bin 两次边界检查。
	sp := (*uint8)(unsafe.Add(unsafe.Pointer(&c.state[0]), ctx))
	s := *sp
	next := binNext[c.rng>>6&3][s]

	// 拆包：LPS 区间与两条转移路径的新状态一次查表全部拿到。
	lps := next & 0xff
	c.rng -= lps

	mask := uint32(int32(c.rng<<(cabacBits+1)-c.low) >> 31)

	c.low -= c.rng << (cabacBits + 1) & mask
	c.rng += (lps - c.rng) & mask

	// mask 全 1 走 LPS 路径（bits 15-21），全 0 走 MPS 路径（bits 8-14）：
	// mask∈{0,~0} 时 mask&7∈{0,7}，一次变长移位即完成状态选择。
	*sp = uint8(next >> (8 + mask&7) & 0x7f)

	idx := c.rng & 511
	shift := renormShift[idx]
	c.rng = uint32(renormVal[idx])
	c.low <<= shift

	if c.low&cabacMask == 0 {
		c.refillShifted()
	}

	return uint32(int32(s)^int32(mask)) & 1
}

func (c *cabac) decodeBypass() uint32 {
	c.low += c.low
	if c.low&cabacMask == 0 {
		c.refill()
	}

	r := c.rng << (cabacBits + 1)
	if c.low < r {
		return 0
	}

	c.low -= r

	return 1
}

func (c *cabac) decodeBypassBits(n int) uint32 {
	var v uint32
	if n <= 0 {
		return 0
	}
	// 旁路位不改变 rng；low 在循环内驻留局部变量，仅在跨窗口重填时经
	// c.low 交给 refill，避免每位移位都读写结构体。
	low, r := c.low, c.rng<<(cabacBits+1)
	for range n {
		low <<= 1
		if low&cabacMask == 0 {
			c.low = low
			c.refill()
			low = c.low
		}
		v <<= 1
		if low >= r {
			low -= r
			v |= 1
		}
	}
	c.low = low
	return v
}

func (c *cabac) decodeTerminate() uint32 {
	c.rng -= 2

	if c.low >= c.rng<<(cabacBits+1) {
		return 1
	}

	if c.rng < 256 {
		c.rng <<= 1
		c.low <<= 1

		if c.low&cabacMask == 0 {
			c.refill()
		}
	}

	return 0
}

func (c *cabac) pcmOffset() int {
	n := c.pos

	if c.low&0x1 != 0 {
		n--
	}

	if c.low&0x1ff != 0 {
		n--
	}

	return n
}
