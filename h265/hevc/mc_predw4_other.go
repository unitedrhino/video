//go:build !amd64 || noasm

// 文件说明：非 amd64 或 noasm 构建下宽 4 收尾挂钩为空，保持标量回退。
package hevc

func init() {
	predUni4Hook, predBi4Hook = nil, nil
}
