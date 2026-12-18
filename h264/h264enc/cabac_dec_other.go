//go:build !amd64 || noasm

package h264enc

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
