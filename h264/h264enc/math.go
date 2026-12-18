package h264enc

// math.go 实现编码器的数学工具与运动向量算术(全部为无状态纯函数)。
// 对应 minih264e.h 的 udiv32/clip/__clz/Golomb 位宽估算/Q16 定点乘除,
// 以及 point_t 的加、减、裁剪、四分之一像素取整和中值预测等操作。
// 移植裁剪:
//   - __clz 仅翻译纯 C 回退分支(与 __builtin_clz 在 v!=0 时结果一致,v==0 时返回 32);
//   - mv_add/mv_sub/point_median_of_3 删除 ARM 饱和(__sadd16/__ssub16)与 SSE2 intrinsic
//     分支,统一采用标量回绕分支(x86 构建的实际路径),int16 运算天然按 2^16 回绕;
//   - SVC 下采样/上采样相关调用方不在本文件,本文件仅提供其依赖的定点除法原语。

// udiv32 无符号 32 位逐位试减除法(对应 C udiv32,行 7557-7570)。
// 从第 15 位向第 0 位逐位判定:若部分余数 r 的高位段 (r>>N) 不小于除数 d,
// 则减去 d<<N 并在商的对应位记 1;C 的 do-while 展开为先执行后判断。
func udiv32(n, d uint32) uint32 {
	var q uint32 = 0
	var r uint32 = n
	var N uint32 = 16
	for {
		N--
		if (r >> N) >= d {
			r -= (d << N)
			q += (1 << N)
		}
		if N == 0 {
			break
		}
	}
	return q
}

// clip 将 val 限制到 [0, max] 区间(对应 C clip,行 7655-7660)。
func clip(val int, max int) int {
	if val < 0 {
		return 0
	}
	if val > max {
		return max
	}
	return val
}

// clz32 统计 32 位无符号值的前导零个数(对应 C __clz,行 8156-8173)。
// 仅保留纯 C 回退实现:do-while 先减后移,v==0 时循环体仍执行一次返回 31
// (C 对该输入有 assert(v) 前提,GNU 内建分支为未定义行为,此处取回退分支的确定行为);
// v!=0 时与 __builtin_clz 结果一致。
func clz32(v uint32) int {
	clz := 32
	for {
		clz--
		v >>= 1
		if v == 0 {
			break
		}
	}
	return clz
}

// bitsizeUe 计算无符号 Golomb 码的比特宽度(对应 C bitsize_ue,行 8179-8182)。
// 码宽 = 2*(前导零个数 of (v+1)) - 1,与 exp-Golomb 的 1+2*floor(log2(v+1)) 一致。
func bitsizeUe(v int) int {
	return 2*(32-clz32(uint32(v+1))) - 1
}

// bitsSe 计算有符号 Golomb 码的比特宽度(对应 C bits_se,行 8187-8192)。
// 先做 zigzag 映射:v=2v-1,再按符号位取补(v^=v>>31,C int 为 32 位,
// 故显式使用 int32 保证 v>>31 是算术移位取符号位),最后按无符号码宽计算。
func bitsSe(v int) int {
	sv := int32(2*int32(v) - 1)
	sv ^= sv >> 31
	return bitsizeUe(int(sv))
}

// mul32x32shr16 两个 32 位数的 Q16 定点乘法并右移 16 位(对应 C mul32x32shr16,行 8197-8202)。
// 全程按 uint32 回绕拆分计算,避免 64 位中间量,与 C 的无符号溢出语义逐位一致。
func mul32x32shr16(x, y uint32) uint32 {
	r := (x>>16)*(y&0xFFFF) + x*(y>>16) + (((y & 0xFFFF) * (x & 0xFFFF)) >> 16)
	return r
}

// divQ16 整数除法,结果为 Q16 定点格式(对应 C div_q16,行 8207-8217)。
// 牛顿迭代:先用 (1<<clz) 将除数归一到接近 0xFFFF 的 Q16 值,同步缩放被除数,
// 再以 f=2^17-denum 迭代逼近倒数,直到除数收敛为 0xFFFF;C 的 do-while 展开为先执行后判断。
func divQ16(numer, denum uint32) uint32 {
	f := uint32(1) << uint(clz32(denum))
	for {
		denum = denum * f >> 16
		numer = mul32x32shr16(numer, f)
		f = (1 << 17) - denum
		if denum == 0xFFFF {
			break
		}
	}
	return numer
}

// point 构造运动向量/坐标点(对应 C point,行 8223-8228)。
// C 版将 x、y 各截断为 16 位打包进 u32(小端);Go 版直接按字段构造,
// 经 uint16 截断再解释为 int16,与 C 的 16 位回绕语义一致。
func point(x int, y int) Point {
	return Point{
		X: int16(uint16(x)),
		Y: int16(uint16(y)),
	}
}

// mvIsZero 判断运动向量是否为零向量(对应 C mv_is_zero,行 8230-8233)。
// C 版以打包 u32==0 判定,等价于 X、Y 同时为 0。
func mvIsZero(p Point) bool {
	return p.X == 0 && p.Y == 0
}

// mvEqual 判断两个运动向量是否相等(对应 C mv_equal,行 8235-8238)。
func mvEqual(p0 Point, p1 Point) bool {
	return p0 == p1
}

// mvDiffers3 判断两个运动向量的任一分量差是否大于 3
// (对应 C mv_differs3,行 8243-8246),用于 MV 预测有效性与 skip 判定。
// ABS 宏内联展开;int16 差值先提升为 int 再取绝对值,与 C 的整型提升一致。
func mvDiffers3(p0 Point, p1 Point) bool {
	dx := int(p0.X) - int(p1.X)
	dy := int(p0.Y) - int(p1.Y)
	// |d|>3 等价于无符号区间 d∈[-2,4] 之外：d+3∈[0,6]。
	return uint32(dx+3) > 6 || uint32(dy+3) > 6
}

// mvAdd 运动向量逐分量相加(对应 C mv_add,行 8248-8259)。
// 裁剪说明:删除 ARM __sadd16 饱和分支与 SSE2 _mm_add_epi16 分支,
// 采用标量回绕分支;int16 加法按 Go 语义天然回绕,与 C 赋值截断结果一致。
func mvAdd(a Point, b Point) Point {
	a.X += b.X
	a.Y += b.Y
	return a
}

// mvSub 运动向量逐分量相减(对应 C mv_sub,行 8261-8272)。
// 裁剪说明:同 mvAdd,仅保留标量回绕分支。
func mvSub(a Point, b Point) Point {
	a.X -= b.X
	a.Y -= b.Y
	return a
}

// mvClip 将运动向量逐分量裁剪到给定矩形范围内(对应 C mv_clip,行 8274-8280)。
// MAX/MIN 宏内联展开,裁剪顺序(先下界后上界,先 x 后 y)与 C 一致。
func mvClip(p *Point, r *Rectangle) {
	if p.X < r.TL.X {
		p.X = r.TL.X
	}
	if p.X > r.BR.X {
		p.X = r.BR.X
	}
	if p.Y < r.TL.Y {
		p.Y = r.TL.Y
	}
	if p.Y > r.BR.Y {
		p.Y = r.BR.Y
	}
}

// mvInRect 判断运动向量是否位于闭矩形范围内(对应 C mv_in_rect,行 8282-8285)。
func mvInRect(p Point, r *Rectangle) bool {
	return p.Y >= r.TL.Y && p.Y <= r.BR.Y && p.X >= r.TL.X && p.X <= r.BR.X
}

// mvRoundQpel 将运动向量四舍五入到整像素(1/4 像素坐标清低 2 位)
// (对应 C mv_round_qpel,行 8287-8290)。先在 int 域加 1 再清低 2 位,
// 由 point() 做回 int16 的截断,与 C 的运算路径一致。
func mvRoundQpel(p Point) Point {
	return point((int(p.X)+1)&^3, (int(p.Y)+1)&^3)
}

// mbAbsMv 将当前宏块的差分坐标系 MV 加上宏块原点偏移,得到帧级绝对 MV
// (对应 C mb_abs_mv,行 8314-8317)。宏块原点偏移为 (mb.x*64, mb.y*64),
// 即 16 像素宏块尺寸的 1/4 像素坐标(16*4)。
func mbAbsMv(enc *encoderT, mv Point) Point {
	return mvAdd(mv, point(enc.mb.x*64, enc.mb.y*64))
}

// mbAvailFlag 计算当前宏块的邻块可用性标志(对应 C mb_avail_flag,行 8394-8411)。
// 位定义:1=上邻可用,2=左邻可用,4=左上邻可用,8=右上邻可用(见 common.go avail 常量)。
// 分支依据:上邻要求宏块编号越过本行行首;右上邻要求上一行右侧宏块存在且当前
// 宏块不在帧最右列;左邻要求不是 slice 首宏块且不在帧最左列;左上邻要求越过
// 上一行行首之后且不在最左列。首项 C 中以布尔值 0/1 累加,等价于 availT(=1)。
func mbAvailFlag(enc *encoderT) int {
	nmb := enc.mb.num
	flag := 0
	if nmb >= enc.slice.startMbNum+enc.frame.nmbx {
		flag++
	}
	if nmb >= enc.slice.startMbNum+enc.frame.nmbx-1 && enc.mb.x != enc.frame.nmbx-1 {
		flag += availTR
	}
	if nmb != enc.slice.startMbNum && enc.mb.x != 0 {
		flag += availL
	}
	if nmb > enc.slice.startMbNum+enc.frame.nmbx && enc.mb.x != 0 {
		flag += availTL
	}
	return flag
}

// meMedianOf3 返回三个整数的中间值(对应 C me_median_of_3,行 8417-8420)。
// MAX/MIN 宏按原表达式 MAX(MIN(MAX(a,b),c), MIN(a,b)) 内联展开;
// C 中该函数的 SSE2 条件编译只影响 x86 配置,标量版始终可用。
func meMedianOf3(a int, b int, c int) int {
	// MAX(a, b)
	maxAB := b
	if a > b {
		maxAB = a
	}
	// MIN(a, b)
	minAB := b
	if a < b {
		minAB = a
	}
	// MIN(MAX(a,b), c),再与 MIN(a,b) 取大
	v := maxAB
	if c < v {
		v = c
	}
	if minAB > v {
		v = minAB
	}
	return v
}

// pointMedianOf3 返回三个运动向量的逐分量中值(对应 C point_median_of_3,行 8426-8438)。
// 裁剪说明:删除 SSE2 intrinsic 分支,采用标量实现(逐分量 meMedianOf3),
// 与 C 的非 SSE2 分支一致。
func pointMedianOf3(a Point, b Point, c Point) Point {
	// int16 分量显式提升为 int 后取中值,与 C 的整型默认提升一致
	return point(meMedianOf3(int(a.X), int(b.X), int(c.X)),
		meMedianOf3(int(a.Y), int(b.Y), int(c.Y)))
}

// mbInputLuma 返回当前宏块的输入亮度像素起点切片。
// 对应 C mb_input_luma(行 8296-8302);inp 为无 guard 的紧凑缓冲,原点即切片起点。
func mbInputLuma(enc *encoderT) []uint8 {
	return enc.inp.Yuv[0][(enc.mb.x+enc.mb.y*enc.inp.Stride[0])*16:]
}

// mbInputChroma 返回当前宏块的输入色度像素起点切片,uv 取 1/2 对应 U/V。
// 对应 C mb_input_chroma(行 8306-8310)。
func mbInputChroma(enc *encoderT, uv int) []uint8 {
	return enc.inp.Yuv[uv][(enc.mb.x+enc.mb.y*enc.inp.Stride[uv])*8:]
}
