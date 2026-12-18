//go:build amd64 && !noasm

package h264enc

// cabacDecisionAsm 是 Decision 的 amd64 汇编实现；c 指针、上下文与 bin 值
// 经 ABI0 栈传递，内部直接更新 context/rng/low/queue/buf，语义与
// encodeDecision 逐位一致。
func cabacDecisionAsm(c *cabacEncoder, ctx int, bit bool)

// Decision 按上下文 ctx 编码一个常规 bin 并更新状态；薄包装便于调用点内联。
func (c *cabacEncoder) Decision(ctx int, bit bool) {
	cabacDecisionAsm(c, ctx, bit)
}

// DecisionNoUpdate 与 Decision 完全一致（x264 _noup 调用点）。
func (c *cabacEncoder) DecisionNoUpdate(ctx int, bit bool) {
	cabacDecisionAsm(c, ctx, bit)
}
