package h264enc

// levelsAsmIO 为 writeLevelsBatched 汇编内核的参数与状态块；全 int64/指针
// 字段按偏移 0..72 顺序排列，供汇编直接访问。
type levelsAsmIO struct {
	state       *uint8
	data        *uint8
	bufLen      int64
	low         int64
	rng         int64
	queue       int64
	outstanding int64
	coeffs      *int16
	coeffLen    int64
	levelBase   int64
}
