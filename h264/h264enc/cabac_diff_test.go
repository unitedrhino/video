package h264enc

import (
	"bytes"
	"encoding/hex"
	"math/rand"
	"testing"
)

// cabacDiffRef 是与优化前实现逐语句等价的差分参考模型:
// 独立查 cabacRangeLPS/cabacTransition,renorm/putByte 不做任何内联合并。
// 任何合并决策表、内联快路径改动若产生语义漂移,本测试都会检出。
type cabacDiffRef struct {
	low, rng, queue, outstanding int
	buf                          []byte
	pos                          int
	state                        [cabacNumContexts]uint8
}

// refDecision 按优化前的原始语句顺序执行一次常规 bin 编码。
func (r *cabacDiffRef) refDecision(ctx int, bit bool) {
	st := r.state[ctx]
	rangeLPS := int(cabacRangeLPS[st>>1][(r.rng>>6)-4])
	r.rng -= rangeLPS
	b := 0
	if bit {
		b = 1
	}
	if b != int(st&1) {
		r.low += r.rng
		r.low = int(int32(r.low))
		r.rng = rangeLPS
	}
	r.state[ctx] = cabacTransition[st][b]
	shift := int(cabacRenormShift[r.rng>>3])
	r.rng <<= shift
	r.low = int(int32(r.low << shift))
	r.queue += shift
	if r.queue < 0 {
		return
	}
	out := r.low >> uint(r.queue+10)
	r.low &= (1 << uint(r.queue+10)) - 1
	r.queue -= 8
	if out&0xff == 0xff {
		r.outstanding++
		return
	}
	carry := out >> 8
	if r.pos > 0 {
		r.buf[r.pos-1] += byte(carry)
	}
	for ; r.outstanding > 0; r.outstanding-- {
		r.buf = append(r.buf, byte(carry-1))
		r.pos++
	}
	r.buf = append(r.buf, byte(out))
	r.pos++
}

// refBypass 按优化前的原始语句顺序执行一个旁路 bin。
func (r *cabacDiffRef) refBypass(bit bool) {
	r.low = int(int32(r.low << 1))
	if bit {
		r.low += r.rng
		r.low = int(int32(r.low))
	}
	r.queue++
	if r.queue < 0 {
		return
	}
	out := r.low >> uint(r.queue+10)
	r.low &= (1 << uint(r.queue+10)) - 1
	r.queue -= 8
	if out&0xff == 0xff {
		r.outstanding++
		return
	}
	carry := out >> 8
	if r.pos > 0 {
		r.buf[r.pos-1] += byte(carry)
	}
	for ; r.outstanding > 0; r.outstanding-- {
		r.buf = append(r.buf, byte(carry-1))
		r.pos++
	}
	r.buf = append(r.buf, byte(out))
	r.pos++
}

// refUEBypass 按优化前的原始语句顺序执行 UEGk 旁路后缀。
func (r *cabacDiffRef) refUEBypass(expBits int, val int) {
	v := uint32(val) + (1 << uint(expBits))
	k := 31 - leadingZeros32(v)
	x := (cabacBypassLUT[k-expBits] << uint(expBits)) + v
	k = 2*k + 1 - expBits
	for i := ((k - 1) & 7) + 1; ; i = 8 {
		k -= i
		r.low = int(int32(r.low << uint(i)))
		r.low = int(int32(r.low + int(((x>>uint(k))&0xff)*uint32(r.rng))))
		r.queue += i
		if r.queue < 0 {
			if k <= 0 {
				break
			}
			continue
		}
		out := r.low >> uint(r.queue+10)
		r.low &= (1 << uint(r.queue+10)) - 1
		r.queue -= 8
		if out&0xff == 0xff {
			r.outstanding++
		} else {
			carry := out >> 8
			if r.pos > 0 {
				r.buf[r.pos-1] += byte(carry)
			}
			for ; r.outstanding > 0; r.outstanding-- {
				r.buf = append(r.buf, byte(carry-1))
				r.pos++
			}
			r.buf = append(r.buf, byte(out))
			r.pos++
		}
		if k <= 0 {
			break
		}
	}
}

// leadingZeros32 供参考模型使用,避免重复引入 math/bits 语义分歧。
func leadingZeros32(v uint32) int {
	n := 0
	for v != 0 {
		v >>= 1
		n++
	}
	return 32 - n
}

// cabacDiffFeed 以同一伪随机序列驱动编码器与参考模型,并逐步比对内部状态。
func cabacDiffFeed(t *testing.T, c *cabacEncoder, r *cabacDiffRef, steps int, seed uint32) {
	t.Helper()
	rng := rand.New(rand.NewSource(int64(seed)))
	for i := 0; i < steps; i++ {
		switch rng.Intn(8) {
		case 0, 1, 2, 3:
			ctx := rng.Intn(cabacNumContexts)
			bit := rng.Intn(2) == 1
			c.Decision(ctx, bit)
			r.refDecision(ctx, bit)
		case 4:
			ctx := rng.Intn(cabacNumContexts)
			bit := rng.Intn(2) == 1
			c.DecisionNoUpdate(ctx, bit)
			r.refDecision(ctx, bit)
		case 5:
			bit := rng.Intn(2) == 1
			c.Bypass(bit)
			r.refBypass(bit)
		case 6:
			c.Terminal()
			r.rng -= 2
			shift := int(cabacRenormShift[r.rng>>3])
			r.rng <<= shift
			r.low = int(int32(r.low << shift))
			r.queue += shift
			if r.queue >= 0 {
				out := r.low >> uint(r.queue+10)
				r.low &= (1 << uint(r.queue+10)) - 1
				r.queue -= 8
				if out&0xff == 0xff {
					r.outstanding++
				} else {
					carry := out >> 8
					if r.pos > 0 {
						r.buf[r.pos-1] += byte(carry)
					}
					for ; r.outstanding > 0; r.outstanding-- {
						r.buf = append(r.buf, byte(carry-1))
						r.pos++
					}
					r.buf = append(r.buf, byte(out))
					r.pos++
				}
			}
		case 7:
			expBits := rng.Intn(4)
			val := rng.Intn(64)
			c.UEBypass(expBits, val)
			r.refUEBypass(expBits, val)
		}
		if c.low != r.low || c.rng != r.rng || c.queue != r.queue ||
			c.outstanding != r.outstanding || c.pos != r.pos ||
			c.state != r.state || !bytes.Equal(c.buf, r.buf) {
			t.Fatalf("第 %d 步状态漂移\n编码器 low=%d rng=%d queue=%d out=%d pos=%d\n参考   low=%d rng=%d queue=%d out=%d pos=%d",
				i, c.low, c.rng, c.queue, c.outstanding, c.pos, r.low, r.rng, r.queue, r.outstanding, r.pos)
		}
	}
}

// TestCABACDiffAgainstReference 用多组伪随机序列差分验证内联路径与参考模型一致。
func TestCABACDiffAgainstReference(t *testing.T) {
	for _, seed := range []uint32{1, 42, 777, 20260218} {
		t.Run("seed"+hex.EncodeToString([]byte{byte(seed)}), func(t *testing.T) {
			var c cabacEncoder
			var r cabacDiffRef
			qp := int(seed % 52)
			c.Init(cabacTestPrefix, seed%2 == 0, qp)
			r.buf = append(r.buf, cabacTestPrefix...)
			r.pos = len(cabacTestPrefix)
			r.rng = cabacRangeInit
			r.queue = cabacQueueInit
			for i := range r.state {
				r.state[i] = c.state[i]
			}
			cabacDiffFeed(t, &c, &r, 2000, seed)
			c.Terminal()
			c.Flush(int(seed) & 31)
		})
	}
}

// TestCABACDecisionRowDerived 验证合并决策表与原始 rangeLPS/transition 查表逐项一致。
func TestCABACDecisionRowDerived(t *testing.T) {
	for st := 0; st < 128; st++ {
		for col := 0; col < 4; col++ {
			row := cabacDecisionRow[st][col]
			if int(row&0xff) != int(cabacRangeLPS[st>>1][col]) {
				t.Fatalf("cabacDecisionRow[%d][%d] LPS = %d, want %d", st, col, row&0xff, cabacRangeLPS[st>>1][col])
			}
			// 编码器按 bin 值取 row>>(8+8*b);b=0 列须等于 trans[st][0],
			// b=1 列须等于 trans[st][1],即语义上与原查表完全一致。
			if int(row>>8)&0xff != int(cabacTransition[st][0]) {
				t.Fatalf("cabacDecisionRow[%d][%d] bin0 转移 = %d, want %d", st, col, (row>>8)&0xff, cabacTransition[st][0])
			}
			if int(row>>16)&0xff != int(cabacTransition[st][1]) {
				t.Fatalf("cabacDecisionRow[%d][%d] bin1 转移 = %d, want %d", st, col, (row>>16)&0xff, cabacTransition[st][1])
			}
		}
	}
}

// TestCABACRenormBoundary 校验移位表:表值为使该 range 档位最大值(8i+7)
// 左移后进入 [256,511] 的最小移位数。档位 0 的 rng=2..3 按表值 6 左移后
// 仍小于 256,是基线固有的欠移位特例,必须原样保持,由差分参考模型兜底。
func TestCABACRenormBoundary(t *testing.T) {
	for i := 0; i < 64; i++ {
		want := 0
		for (8*i+7)<<uint(want) < 256 {
			want++
		}
		if got := int(cabacRenormShift[i]); got != want {
			t.Fatalf("cabacRenormShift[%d] = %d, want %d", i, got, want)
		}
	}
}
