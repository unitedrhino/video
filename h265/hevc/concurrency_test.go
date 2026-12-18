// 文件说明：验证视频库并行任务异常会唤醒波前依赖者，滤波异常可回到同步调用方。
package hevc

import (
	"errors"
	"fmt"
	"sync"
	"testing"
)

// TestCodecTaskPanicCancelsWave 验证异常分支会先广播失败，令依赖上一行的任务退出。
func TestCodecTaskPanicCancelsWave(t *testing.T) {
	v := newWave(2, 0)
	var wg sync.WaitGroup
	wg.Add(2)
	go runCodecTask(&wg, v.fail, func() { panic("模拟损坏码流触发的行异常") })
	go runCodecTask(&wg, v.fail, func() {
		if v.await(0, 2) {
			v.fail(errors.New("失败后不应继续解码下一行"))
		}
	})
	wg.Wait()
	if !errors.Is(v.err, ErrInvalid) {
		t.Fatalf("异常应返回 ErrInvalid，得到 %v", v.err)
	}
}

// TestOverRowsPanicReturnsError 验证串行与并行滤波使用相同异常语义，且所有任务最终退出。
func TestOverRowsPanicReturnsError(t *testing.T) {
	for _, threads := range []int{1, 2} {
		t.Run(fmt.Sprintf("threads%d", threads), func(t *testing.T) {
			d := &ctuDecoder{threads: threads}
			err := d.overRows(64, func(r0, r1 int) { panic("模拟滤波行异常") })
			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("滤波异常应返回 ErrInvalid，得到 %v", err)
			}
		})
	}
}
