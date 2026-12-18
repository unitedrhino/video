//go:build !amd64 || noasm

// 文件说明：其他架构使用 Go 填充每个预测块的网格索引。
package hevc

// tryFillMVOwners 返回 false，由 setMV 完成相同的索引填充。
func tryFillMVOwners(_ *ctuDecoder, _, _, _ int, _ uint32) bool { return false }
