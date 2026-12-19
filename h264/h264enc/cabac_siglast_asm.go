package h264enc

// sigLastAsmIO 为 writeSigLastBatched 汇编内核的参数与状态块；全 int64 字段
// 的顺序即汇编访问偏移（0..96，步长 8）。
type sigLastAsmIO struct {
	state       *uint8
	data        *uint8
	bufLen      int64
	low         int64
	rng         int64
	queue       int64
	outstanding int64
	sigMask     int64
	end         int64
	last        int64
	count       int64
	sigBase     int64
	lastBase    int64
}
