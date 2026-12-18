//go:build amd64 && !noasm

// 文件说明：SSE2 广播每个 4×4 网格的单一 PU 记录索引。
package hevc

// tryFillMVOwners 对完整四列组写入同一记录索引，余数留给 Go 路径。
func tryFillMVOwners(d *ctuDecoder, first, cols, rows int, owner uint32) bool {
	if cols < 4 || cols&3 != 0 || rows < 2 {
		return false
	}
	end := first + (rows-1)*d.mvWidth + cols - 1
	_ = d.mvOwner[end]
	fillMVOwnersSSE2(&d.mvOwner[first], d.mvWidth, rows, cols, owner)
	return true
}

// fillMVOwnersSSE2 按独立网格行距填充 cols×rows 个索引。
//
//go:noescape
func fillMVOwnersSSE2(first *uint32, stride, rows, cols int, owner uint32)
