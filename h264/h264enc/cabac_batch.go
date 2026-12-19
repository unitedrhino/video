package h264enc

import (
	"math/bits"
	"unsafe"
)

// 本文件把残差编码中连续调用 Decision/Bypass/UEBypass 的循环改为在函数内
// 驻留 low/rng/queue/outstanding 的批处理版本，逐 bin 算术决策与 cabac.go
// 的单独方法完全一致，输出逐字节相同；仅实际输出字节时写回切片缓冲。
// 状态数组仍逐 bin 读写，因为上下文状态由后续 bin 立即读取。

// writeSigLastBatched 是 cabacWriteSigLast 的局部状态批处理版。
func (c *cabacEncoder) writeSigLastBatchedLegacy(sigMask uint16, last, count, sigBase, lastBase int) {
	end := last
	if end > count-2 {
		end = count - 2
	}
	low, rng, queue, outstanding := c.low, c.rng, c.queue, c.outstanding
	buf := c.buf
	for i := 0; i < end; i++ {
		if sigMask&(1<<uint(i)) != 0 {
			{
				ctx := sigBase + i
				var b uint32
				if true {
					b = 1
				}
				sp := (*uint8)(unsafe.Add(unsafe.Pointer(&c.state[0]), ctx))
				st := *sp
				row := cabacDecisionRowFlat[(uint32(st)<<2|uint32(rng>>6)&3)&511]
				lps := int(row & 0xff)
				rng -= lps
				if b != uint32(st&1) {
					low += rng
					rng = lps
				}
				*sp = uint8(row >> (8 + 8*b))
				pack := cabacRenormPack[rng&511]
				shift := int(pack & 7)
				rng = int(pack >> 3)
				low <<= uint(shift)
				queue += shift
				if queue >= 0 {
					out := low >> uint(queue+10)
					low &= cabacLowMask[(queue+10)&31]
					queue -= 8
					if out&0xff == 0xff {
						outstanding++
					} else {
						carry := out >> 8
						p := len(buf)
						if p > 0 {
							buf[p-1] += byte(carry)
						}
						for ; outstanding > 0; outstanding-- {
							buf = append(buf, byte(carry-1))
						}
						buf = append(buf, byte(out))
					}
				}
			}
			{
				ctx := lastBase + i
				var b uint32
				if false {
					b = 1
				}
				sp := (*uint8)(unsafe.Add(unsafe.Pointer(&c.state[0]), ctx))
				st := *sp
				row := cabacDecisionRowFlat[(uint32(st)<<2|uint32(rng>>6)&3)&511]
				lps := int(row & 0xff)
				rng -= lps
				if b != uint32(st&1) {
					low += rng
					rng = lps
				}
				*sp = uint8(row >> (8 + 8*b))
				pack := cabacRenormPack[rng&511]
				shift := int(pack & 7)
				rng = int(pack >> 3)
				low <<= uint(shift)
				queue += shift
				if queue >= 0 {
					out := low >> uint(queue+10)
					low &= cabacLowMask[(queue+10)&31]
					queue -= 8
					if out&0xff == 0xff {
						outstanding++
					} else {
						carry := out >> 8
						p := len(buf)
						if p > 0 {
							buf[p-1] += byte(carry)
						}
						for ; outstanding > 0; outstanding-- {
							buf = append(buf, byte(carry-1))
						}
						buf = append(buf, byte(out))
					}
				}
			}
		} else {
			{
				ctx := sigBase + i
				var b uint32
				if false {
					b = 1
				}
				sp := (*uint8)(unsafe.Add(unsafe.Pointer(&c.state[0]), ctx))
				st := *sp
				row := cabacDecisionRowFlat[(uint32(st)<<2|uint32(rng>>6)&3)&511]
				lps := int(row & 0xff)
				rng -= lps
				if b != uint32(st&1) {
					low += rng
					rng = lps
				}
				*sp = uint8(row >> (8 + 8*b))
				pack := cabacRenormPack[rng&511]
				shift := int(pack & 7)
				rng = int(pack >> 3)
				low <<= uint(shift)
				queue += shift
				if queue >= 0 {
					out := low >> uint(queue+10)
					low &= cabacLowMask[(queue+10)&31]
					queue -= 8
					if out&0xff == 0xff {
						outstanding++
					} else {
						carry := out >> 8
						p := len(buf)
						if p > 0 {
							buf[p-1] += byte(carry)
						}
						for ; outstanding > 0; outstanding-- {
							buf = append(buf, byte(carry-1))
						}
						buf = append(buf, byte(out))
					}
				}
			}
		}
	}
	sig := sigMask&(1<<uint(end)) != 0
	{
		ctx := sigBase + end
		var b uint32
		if sig {
			b = 1
		}
		sp := (*uint8)(unsafe.Add(unsafe.Pointer(&c.state[0]), ctx))
		st := *sp
		row := cabacDecisionRowFlat[(uint32(st)<<2|uint32(rng>>6)&3)&511]
		lps := int(row & 0xff)
		rng -= lps
		if b != uint32(st&1) {
			low += rng
			rng = lps
		}
		*sp = uint8(row >> (8 + 8*b))
		pack := cabacRenormPack[rng&511]
		shift := int(pack & 7)
		rng = int(pack >> 3)
		low <<= uint(shift)
		queue += shift
		if queue >= 0 {
			out := low >> uint(queue+10)
			low &= cabacLowMask[(queue+10)&31]
			queue -= 8
			if out&0xff == 0xff {
				outstanding++
			} else {
				carry := out >> 8
				p := len(buf)
				if p > 0 {
					buf[p-1] += byte(carry)
				}
				for ; outstanding > 0; outstanding-- {
					buf = append(buf, byte(carry-1))
				}
				buf = append(buf, byte(out))
			}
		}
	}
	if last < count-1 {
		{
			ctx := lastBase + end
			var b uint32
			if true {
				b = 1
			}
			sp := (*uint8)(unsafe.Add(unsafe.Pointer(&c.state[0]), ctx))
			st := *sp
			row := cabacDecisionRowFlat[(uint32(st)<<2|uint32(rng>>6)&3)&511]
			lps := int(row & 0xff)
			rng -= lps
			if b != uint32(st&1) {
				low += rng
				rng = lps
			}
			*sp = uint8(row >> (8 + 8*b))
			pack := cabacRenormPack[rng&511]
			shift := int(pack & 7)
			rng = int(pack >> 3)
			low <<= uint(shift)
			queue += shift
			if queue >= 0 {
				out := low >> uint(queue+10)
				low &= cabacLowMask[(queue+10)&31]
				queue -= 8
				if out&0xff == 0xff {
					outstanding++
				} else {
					carry := out >> 8
					p := len(buf)
					if p > 0 {
						buf[p-1] += byte(carry)
					}
					for ; outstanding > 0; outstanding-- {
						buf = append(buf, byte(carry-1))
					}
					buf = append(buf, byte(out))
				}
			}
		}
	} else if sig {
		// last 推断为 count-1 时,end 处的 last=0 终止前缀仍须写出。
		{
			ctx := lastBase + end
			var b uint32
			if false {
				b = 1
			}
			sp := (*uint8)(unsafe.Add(unsafe.Pointer(&c.state[0]), ctx))
			st := *sp
			row := cabacDecisionRowFlat[(uint32(st)<<2|uint32(rng>>6)&3)&511]
			lps := int(row & 0xff)
			rng -= lps
			if b != uint32(st&1) {
				low += rng
				rng = lps
			}
			*sp = uint8(row >> (8 + 8*b))
			pack := cabacRenormPack[rng&511]
			shift := int(pack & 7)
			rng = int(pack >> 3)
			low <<= uint(shift)
			queue += shift
			if queue >= 0 {
				out := low >> uint(queue+10)
				low &= cabacLowMask[(queue+10)&31]
				queue -= 8
				if out&0xff == 0xff {
					outstanding++
				} else {
					carry := out >> 8
					p := len(buf)
					if p > 0 {
						buf[p-1] += byte(carry)
					}
					for ; outstanding > 0; outstanding-- {
						buf = append(buf, byte(carry-1))
					}
					buf = append(buf, byte(out))
				}
			}
		}
	}
	c.low, c.rng, c.queue, c.outstanding = low, rng, queue, outstanding
	c.buf = buf
	c.pos = len(buf)
}

// writeLevelsBatched 是 cabacWriteLevels 的局部状态批处理版。
func (c *cabacEncoder) writeLevelsBatchedLegacy(coeffs []int16, levelBase int) {
	low, rng, queue, outstanding := c.low, c.rng, c.queue, c.outstanding
	buf := c.buf
	node := 0
	for i := len(coeffs) - 1; i >= 0; i-- {
		coeff := int(coeffs[i])
		value := absInt(coeff)
		ctx0 := levelBase + absLevel1Tab[node]
		if value > 1 {
			{
				ctx := ctx0
				var b uint32
				if true {
					b = 1
				}
				sp := (*uint8)(unsafe.Add(unsafe.Pointer(&c.state[0]), ctx))
				st := *sp
				row := cabacDecisionRowFlat[(uint32(st)<<2|uint32(rng>>6)&3)&511]
				lps := int(row & 0xff)
				rng -= lps
				if b != uint32(st&1) {
					low += rng
					rng = lps
				}
				*sp = uint8(row >> (8 + 8*b))
				pack := cabacRenormPack[rng&511]
				shift := int(pack & 7)
				rng = int(pack >> 3)
				low <<= uint(shift)
				queue += shift
				if queue >= 0 {
					out := low >> uint(queue+10)
					low &= cabacLowMask[(queue+10)&31]
					queue -= 8
					if out&0xff == 0xff {
						outstanding++
					} else {
						carry := out >> 8
						p := len(buf)
						if p > 0 {
							buf[p-1] += byte(carry)
						}
						for ; outstanding > 0; outstanding-- {
							buf = append(buf, byte(carry-1))
						}
						buf = append(buf, byte(out))
					}
				}
			}
			ctx1 := levelBase + absLevelGT1Tab[node]
			for j := min(value, 15) - 2; j > 0; j-- {
				{
					ctx := ctx1
					var b uint32
					if true {
						b = 1
					}
					sp := (*uint8)(unsafe.Add(unsafe.Pointer(&c.state[0]), ctx))
					st := *sp
					row := cabacDecisionRowFlat[(uint32(st)<<2|uint32(rng>>6)&3)&511]
					lps := int(row & 0xff)
					rng -= lps
					if b != uint32(st&1) {
						low += rng
						rng = lps
					}
					*sp = uint8(row >> (8 + 8*b))
					pack := cabacRenormPack[rng&511]
					shift := int(pack & 7)
					rng = int(pack >> 3)
					low <<= uint(shift)
					queue += shift
					if queue >= 0 {
						out := low >> uint(queue+10)
						low &= cabacLowMask[(queue+10)&31]
						queue -= 8
						if out&0xff == 0xff {
							outstanding++
						} else {
							carry := out >> 8
							p := len(buf)
							if p > 0 {
								buf[p-1] += byte(carry)
							}
							for ; outstanding > 0; outstanding-- {
								buf = append(buf, byte(carry-1))
							}
							buf = append(buf, byte(out))
						}
					}
				}
			}
			if value < 15 {
				{
					ctx := ctx1
					var b uint32
					if false {
						b = 1
					}
					sp := (*uint8)(unsafe.Add(unsafe.Pointer(&c.state[0]), ctx))
					st := *sp
					row := cabacDecisionRowFlat[(uint32(st)<<2|uint32(rng>>6)&3)&511]
					lps := int(row & 0xff)
					rng -= lps
					if b != uint32(st&1) {
						low += rng
						rng = lps
					}
					*sp = uint8(row >> (8 + 8*b))
					pack := cabacRenormPack[rng&511]
					shift := int(pack & 7)
					rng = int(pack >> 3)
					low <<= uint(shift)
					queue += shift
					if queue >= 0 {
						out := low >> uint(queue+10)
						low &= cabacLowMask[(queue+10)&31]
						queue -= 8
						if out&0xff == 0xff {
							outstanding++
						} else {
							carry := out >> 8
							p := len(buf)
							if p > 0 {
								buf[p-1] += byte(carry)
							}
							for ; outstanding > 0; outstanding-- {
								buf = append(buf, byte(carry-1))
							}
							buf = append(buf, byte(out))
						}
					}
				}
			} else {
				v := uint32(value-15) + 1
				k := 31 - bits.LeadingZeros32(v)
				x := (cabacBypassLUT[k] << 0) + v
				k = 2*k + 1
				for i := ((k - 1) & 7) + 1; ; i = 8 {
					k -= i
					low <<= uint(i)
					low += int(((x >> uint(k)) & 0xff) * uint32(rng))
					q := queue + i
					if q < 0 {
						queue = q
						if k <= 0 {
							break
						}
						continue
					}
					out := low >> uint(q+10)
					low &= cabacLowMask[(q+10)&31]
					queue = q - 8
					if out&0xff == 0xff {
						outstanding++
					} else {
						carry := out >> 8
						p := len(buf)
						if p > 0 {
							buf[p-1] += byte(carry)
						}
						for ; outstanding > 0; outstanding-- {
							buf = append(buf, byte(carry-1))
						}
						buf = append(buf, byte(out))
					}
					if k <= 0 {
						break
					}
				}
			}
			node = transitionGT1Tab[node]
		} else {
			{
				ctx := ctx0
				var b uint32
				if false {
					b = 1
				}
				sp := (*uint8)(unsafe.Add(unsafe.Pointer(&c.state[0]), ctx))
				st := *sp
				row := cabacDecisionRowFlat[(uint32(st)<<2|uint32(rng>>6)&3)&511]
				lps := int(row & 0xff)
				rng -= lps
				if b != uint32(st&1) {
					low += rng
					rng = lps
				}
				*sp = uint8(row >> (8 + 8*b))
				pack := cabacRenormPack[rng&511]
				shift := int(pack & 7)
				rng = int(pack >> 3)
				low <<= uint(shift)
				queue += shift
				if queue >= 0 {
					out := low >> uint(queue+10)
					low &= cabacLowMask[(queue+10)&31]
					queue -= 8
					if out&0xff == 0xff {
						outstanding++
					} else {
						carry := out >> 8
						p := len(buf)
						if p > 0 {
							buf[p-1] += byte(carry)
						}
						for ; outstanding > 0; outstanding-- {
							buf = append(buf, byte(carry-1))
						}
						buf = append(buf, byte(out))
					}
				}
			}
			node = transitionOneTab[node]
		}
		low <<= 1
		if coeff < 0 {
			low += rng
		}
		queue++
		if queue >= 0 {
			out := low >> uint(queue+10)
			low &= cabacLowMask[(queue+10)&31]
			queue -= 8
			if out&0xff == 0xff {
				outstanding++
			} else {
				carry := out >> 8
				p := len(buf)
				if p > 0 {
					buf[p-1] += byte(carry)
				}
				for ; outstanding > 0; outstanding-- {
					buf = append(buf, byte(carry-1))
				}
				buf = append(buf, byte(out))
			}
		}
	}
	c.low, c.rng, c.queue, c.outstanding = low, rng, queue, outstanding
	c.buf = buf
	c.pos = len(buf)
}
