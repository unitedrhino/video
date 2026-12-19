package h264enc

import (
	"math/bits"
	"unsafe"
)

// 本文件实现独立的纯 Go H.264 CABAC 算术编码引擎(ITU-T H.264 9.3 节),
// 供后续 CABAC 宏块编码接入。引擎只负责上下文状态与 CABAC 字节输出,
// 不写 slice header、NAL 头和 emulation prevention 字节。
//
// 关键约定:
//   - Init 的 prefix 是 CABAC 数据之前的完整字节(slice header 已按
//     cabac_alignment_one_bit 补齐到字节边界);引擎复制 prefix,carry 会回写
//     其最后一个字节,Flush 返回 prefix+CABAC 的完整 slice 字节序列。
//   - 内部 queue 从 -9 起步,与 x264 一致:首个输出字节含一片被丢弃的位,
//     因此首个输出字节之前不会出现非零 carry。
//   - low 的量级恒低于 2^21:重归一化后 range∈[256,511],bypass 至多再叠加
//     8*range≤4080,输出掩码恒把 low 压回 21 位内,移位/加法不会触碰符号位,
//     故移位路径无需 int32 截断(Flush 的终值同样落在该界内);
//   - Flush 已包含 rbsp_slice_trailing_bits 的终止与字节对齐,调用方不得再追加
//     rbsp_stop_one_bit。
//   - 上下文状态按 (pStateIdx<<1)|valMPS 打包,与 cabacTransition 表一致;
//     调用方只通过 ctx 下标使用,不感知内部打包方式。

const (
	// cabacNumContexts 是 4:2:0 8bit 编码所需的上下文数量(H.264 9.3.1.2)。
	cabacNumContexts = 460
	// cabacMaxQP 是 8bit 4:2:0 的 QP 上限,超出时 Init 按边界截断。
	cabacMaxQP = 51
	// cabacRangeInit 是算术编码器的初始区间宽度(H.264 9.3.4.2)。
	cabacRangeInit = 0x01FE
	// cabacQueueInit 是初始队列计数,-9 表示最早 9 位只参与进位、不直接输出。
	cabacQueueInit = -9
	// cabacFlushPattern 是 x264 兼容的终止字节填充位序列,按 frameNum 取其中一位,
	// 避免所有 slice 使用相同的固定尾部模式。
	cabacFlushPattern = 0x35a4e4f5
)

// cabacEncoder 是 H.264 CABAC 算术编码器状态。
//
// 使用顺序:Init → 若干 Decision/DecisionNoUpdate/Bypass/UEBypass → Flush;
// 宏块之间需要写 end_of_slice_flag=0 时先调用 Terminal,Flush 自带最终 flag=1。
// 非并发安全;Flush 返回的切片在下次 Init 前有效。
type cabacEncoder struct {
	low         int                     // 算术编码器的区间下界 low
	rng         int                     // 当前区间宽度 range
	queue       int                     // 尚未对齐到输出位置的位数,初始 -9,每输出一字节减 8
	outstanding int                     // 待回补的 0xFF 字节数量,遇 carry 时统一改成 carry-1
	buf         []byte                  // 完整输出缓冲,前段为 Init 复制的 prefix
	pos         int                     // 已输出字节数,恒等于 len(buf)(buf 只在 putByte/Flush 追加)
	start       int                     // CABAC 数据在 buf 中的起始下标,即 prefix 长度
	state       [cabacNumContexts]uint8 // 460 个上下文的打包状态
	flushed     bool                    // 是否已执行 Flush,避免重复终止
}

// Init 初始化上下文状态和算术编码器。
//
// prefix 为 slice header 的完整字节(须已按 cabac_alignment_one_bit 对齐);
// 引擎会复制 prefix,后续 carry 可回写其最后一个字节,Flush 返回完整 slice。
// sliceTypeI 为 true 时使用 I 片初始化表,否则使用 P 片 cabac_init_idc=0 表;
// qp 超出 [0,51] 时按边界截断。Init 可复用同一编码器对象,内部缓冲不重新分配。
func (c *cabacEncoder) Init(prefix []byte, sliceTypeI bool, qp int) {
	if qp < 0 {
		qp = 0
	} else if qp > cabacMaxQP {
		qp = cabacMaxQP
	}
	initTab := &cabacInitP
	if sliceTypeI {
		initTab = &cabacInitI
	}
	for i := range c.state {
		// H.264 9.3.1.2: preCtxState = Clip3(1,126,((m*qp)>>4)+n),
		// 再映射为 (pStateIdx<<1)|valMPS。
		pre := (int(initTab[i][0])*qp)>>4 + int(initTab[i][1])
		if pre < 1 {
			pre = 1
		} else if pre > 126 {
			pre = 126
		}
		c.state[i] = uint8((min(pre, 127-pre) << 1) | (pre >> 6))
	}

	c.buf = append(c.buf[:0], prefix...)
	c.pos = len(prefix)
	c.start = len(prefix)
	c.low = 0
	c.rng = cabacRangeInit
	c.queue = cabacQueueInit
	c.outstanding = 0
	c.flushed = false
}

// Decision 按上下文 ctx 编码一个常规 bin,并更新该上下文状态。
// ctx 必须位于 [0,459];bit 为 true 表示 bin=1。
// 主体内联自 encodeDecision;body 内联预算在 Decision 上声明,
// 使 mbWriteCABAC/cabacResidualData 等调用点可以把决策热路径
// 直接嵌入调用方循环,消除逐 bin 的函数调用开销。
func (c *cabacEncoder) Decision(ctx int, bit bool) {
	c.encodeDecision(ctx, bit)
}

// DecisionNoUpdate 与 Decision 完全一致,保留该名字是为了对齐 x264 的
// x264_cabac_encode_decision_noup 调用点。
//
// x264 的 _noup 只表示调用方不会读取更新后的上下文(通常该上下文会在下一个宏块
// 重新初始化),编码器仍必须更新状态,否则解码端上下文会漂移并使码流不可解。
func (c *cabacEncoder) DecisionNoUpdate(ctx int, bit bool) {
	c.encodeDecision(ctx, bit)
}

// encodeDecision 是决策 bin 编码的实现,语义见 Decision。
//
// H.264 9.3.4.3.2:先按当前状态取 rangeLPS,再根据 bin 是否为 MPS 决定是否切换到
// LPS 子区间,更新上下文状态,最后按 range 大小重归一化并输出字节。
// 为降低热点开销,renorm 与 putByte 快路径手工内联到本函数,区间查表与状态
// 转移合并为 cabacDecisionRowFlat 的一次读取;语义与原先独立查表完全一致,
// 由 TestCABACDecisionRowDerived 与差分参考模型测试守护。
//
// 位宽说明:low 的量级始终低于 2^21(区间/重归一化/输出掩码共同约束,见
// 类型注释),移位路径无需 32 位符号截断,由差分模型逐步比对守护。
// 字节输出走共享的 emitByte 慢路径,热路径只保留 queue<0 的延后分支。
func (c *cabacEncoder) encodeDecision(ctx int, bit bool) {
	// 索引取值论证:ctx∈[0,459] 由调用方约定保证(state 定长 460);
	// st≤127、rng∈[2,511],st<<2|col 恒 <512。用 uint 掩码索引,
	// 编译器可据此消除 panicBounds 检查。
	// 调用方 ctx 恒位于 [0,459]；字节地址访问省去读写两次边界检查。
	sp := (*uint8)(unsafe.Add(unsafe.Pointer(&c.state[0]), ctx))
	st := *sp
	row := cabacDecisionRowFlat[(uint32(st)<<2|uint32(c.rng>>6)&3)&511]
	// 在 row 装载延迟内并行准备 bin 位与 MPS 比较，减少后续依赖停顿。
	var b uint32
	if bit {
		b = 1
	}
	lps := int(row & 0xff)
	rng := c.rng - lps
	low := c.low
	// bin 与 MPS 不同取 LPS 子区间;转移列按 bin 值选择,与原
	// cabacTransition[st][b] 语义逐位一致(表列已按 mps 位交换)。
	// 用掩码选择代替分支，消除熵编码随机 bit 导致的分支预测失败。
	lpsMask := -int(b ^ uint32(st&1))
	low += rng & lpsMask
	rng += (lps - rng) & lpsMask
	// 局部量完成状态与区间更新，只在结束时一次写回，避免 struct 字段
	// 因慢路径 inlined 存储而被编译器反复溢出/重载。
	*sp = uint8(row >> (8 + 8*b))
	pack := cabacRenormPack[rng&511]
	shift := int(pack & 7)
	rng = int(pack >> 3)
	low <<= uint(shift)
	c.rng = rng
	c.low = low

	// 内联 putByte:queue 为负时本字节延后输出。
	q := c.queue + shift
	if q < 0 {
		c.queue = q
		return
	}
	out := low >> uint(q+10)
	c.low = low & cabacLowMask[(q+10)&31]
	c.queue = q - 8
	if out&0xff != 0xff {
		// 非 0xFF 字节明确无挂起 carry，回写 carry 并补写挂起的 0xFF。
		c.emitByte(out)
		return
	}
	// 该字节可能被后续 carry 改变,先计入 outstanding 延后补写。
	c.outstanding++
}

// Bypass 编码一个旁路 bin,不涉及上下文状态。
// bit 为 true 表示 bin=1;旁路 bin 使用等概率区间,只做一次移位。
// renorm 后 queue 必为负,故 putByte 快路径手工内联;非 0xFF 的慢速
// 字节写出收敛到 emitByte(其内联展开后不再二次调用),0xFF 仅计挂起。
func (c *cabacEncoder) Bypass(bit bool) {
	c.low <<= 1
	if bit {
		c.low += c.rng
	}
	q := c.queue + 1
	if q < 0 {
		c.queue = q
		return
	}
	out := c.low >> uint(q+10)
	c.low &= cabacLowMask[(q+10)&31]
	c.queue = q - 8
	// 非快路径字节写出收敛到 emitByte;成本计满后由编译器保持外呼。
	c.emitByte(out)
}

// emitByte 输出 out 的低 9 位所含字节并处理 carry/0xFF 挂起,是
// encodeDecision/Bypass/putByte/Flush 的统一慢路径收敛点。
// out&0xff==0xff 时仅计挂起;否则把 carry 回写前一字节,挂起的 0xFF
// 统一改为 carry-1 后按序补写,最后追加本字节。
//
//go:noinline
func (c *cabacEncoder) emitByte(out int) {
	if out&0xff == 0xff {
		c.outstanding++
		return
	}
	carry := out >> 8
	p := len(c.buf)
	if p > 0 {
		c.buf[p-1] += byte(carry)
	}
	for ; c.outstanding > 0; c.outstanding-- {
		c.buf = append(c.buf, byte(carry-1))
	}
	c.buf = append(c.buf, byte(out))
	c.pos = len(c.buf)
}

// Terminal 编码终止 bin(H.264 9.3.4.3.5),供 end_of_slice_flag 使用。
// 调用后仍须执行 Flush 才能得到字节对齐的完整输出。
func (c *cabacEncoder) Terminal() {
	c.rng -= 2
	c.renorm()
}

// cabacBypassLUT 保存 x264 的 UEGk 旁路前缀查找表,用于一次写入最多 8 个旁路位。
var cabacBypassLUT = [16]uint32{
	0xffffffff, 0x2, 0x14, 0x68, 0x1d0, 0x7a0, 0x1f40, 0x7e80,
	0x1fd00, 0x7fa00, 0x1ff400, 0x7fe800, 0x1ffd000, 0x7ffa000, 0x1fff4000, 0x7ffe8000,
}

// UEBypass 以旁路方式编码 CABAC 的 UEGk 后缀(阶数为 expBits,值为 val)。
//
// 该后缀采用 H.264 CABAC 的二值化约定:先写 (k-expBits) 个 1,再写 1 个 0,
// 最后写 v 的低 k 位,其中 v=val+2^expBits、k=floor(log2(v))。
// 实现按 x264 每批最多 8 位写入,避免逐位 Bypass 的重复进位与函数开销。
func (c *cabacEncoder) UEBypass(expBits int, val int) {
	v := uint32(val) + (1 << uint(expBits))
	k := 31 - bits.LeadingZeros32(v)
	x := (cabacBypassLUT[k-expBits] << uint(expBits)) + v
	k = 2*k + 1 - expBits
	for i := ((k - 1) & 7) + 1; ; i = 8 {
		k -= i
		c.low <<= uint(i)
		c.low += int(((x >> uint(k)) & 0xff) * uint32(c.rng))
		// renorm 之后 queue 必为负,先走延后路径;字节输出收敛到 emitByte。
		q := c.queue + i
		if q < 0 {
			c.queue = q
			if k <= 0 {
				break
			}
			continue
		}
		out := c.low >> uint(q+10)
		c.low &= cabacLowMask[(q+10)&31]
		c.queue = q - 8
		c.emitByte(out)
		if k <= 0 {
			break
		}
	}
}

// PosBits 返回已编码的 CABAC 位数(等价 x264 的 x264_cabac_pos)。
//
// 首个字节输出前可能为负值(初始为 -9),调用方应按两次采样的差值统计码率,
// 与 x264 的用法保持一致。
func (c *cabacEncoder) PosBits() int {
	return (c.pos-c.start+c.outstanding)*8 + c.queue
}

// Flush 终止算术编码并完成字节对齐,返回 prefix+CABAC 的完整 slice 字节序列。
//
// frameNum 参与选择终止字节的填充位(与 x264 相同),调用方传入当前帧序号即可。
// 返回值已包含 rbsp_slice_trailing_bits,调用方不得再写 rbsp_stop_one_bit。
// 重复调用返回同一结果。返回切片在下次 Init 前有效。
func (c *cabacEncoder) Flush(frameNum int) []byte {
	if c.flushed {
		return c.buf
	}
	c.low += c.rng - 2
	c.low |= 1
	c.low <<= 9
	c.queue += 9
	c.putByte()
	c.putByte()
	// 两次 putByte 后 queue 必为负,左移把剩余位对到输出位置。
	if c.queue < 0 {
		c.low <<= uint(-c.queue)
	}
	c.low |= ((cabacFlushPattern >> uint(frameNum&31)) & 1) << 10
	c.queue = 0
	c.putByte()
	for ; c.outstanding > 0; c.outstanding-- {
		c.buf = append(c.buf, 0xff)
	}
	c.flushed = true
	return c.buf
}

// renorm 按 range 大小执行重归一化(H.264 9.3.3.2.3):
// range 左移到 [256,511],low 与 queue 同步左移,并尝试输出完整字节。
// 完整字节输出统一走 emitByte;Decision/Bypass/UEBypass 的热路径各自内联快路径,
// 慢路径(0xFF 挂起、carry 回写)仍收敛到同一实现以保证行为一致。
func (c *cabacEncoder) renorm() {
	shift := int(cabacRenormShift[c.rng>>3])
	c.rng <<= shift
	c.low <<= uint(shift)
	c.queue += shift
	c.putByte()
}

// putByte 在 queue 足够时输出一个 CABAC 字节(等价 x264 的 cabac_putbyte)。
//
// 输出值为 low 的高字节,低 10+queue 位保留;字节写出与 carry/0xFF 处理
// 收敛到共享的 emitByte 慢路径。首个输出字节前不会有非零 carry
// (此时 low<range≤511),故 buf 为空时跳过回写。
func (c *cabacEncoder) putByte() {
	if c.queue < 0 {
		return
	}
	out := c.low >> uint(c.queue+10)
	c.low &= (1 << uint(c.queue+10)) - 1
	c.queue -= 8
	c.emitByte(out)
}
