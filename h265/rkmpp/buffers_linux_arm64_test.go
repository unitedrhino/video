//go:build linux && arm64

// 文件说明：不依赖设备，验证 MPP 归还已消费的输入并在切换到软件前清空剩余原生缓冲。
package rkmpp

import "testing"

// TestDiscardRetainedInput 验证释放按输入序号推进，终止时即使 PTS 映射已清空也能回收剩余输入。
func TestDiscardRetainedInput(t *testing.T) {
	b := newBackend(Options{}).(*nativeBackend)
	first, second := new(byte), new(byte)
	b.nextInputID = 2
	b.inputBuffers[1], b.inputBuffers[2] = first, second
	b.inputSizes[1], b.inputSizes[2], b.inputBytes = 3, 4, 7
	b.inputSeqByPTS[99], b.inputSeqByPTS[11] = 1, 2
	freed := make(map[*byte]int)
	b.sym.free = func(ptr *byte) { freed[ptr]++ }

	b.releaseInputBuffers(b.inputSeqByPTS[99])
	if freed[first] != 1 || freed[second] != 0 || b.inputBytes != 4 {
		t.Fatalf("partial release: freed=%v bytes=%d", freed, b.inputBytes)
	}
	for range 2 {
		if err := b.discard(); err != nil {
			t.Fatal(err)
		}
	}
	if freed[first] != 1 || freed[second] != 1 || len(b.inputBuffers) != 0 || len(b.inputSizes) != 0 || b.inputBytes != 0 {
		t.Fatalf("discard: freed=%v retained=%d bytes=%d", freed, len(b.inputBuffers), b.inputBytes)
	}
}
