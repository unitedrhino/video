// 文件说明：视频库内部并发任务的本地异常恢复，避免耦合业务层工具和遗留等待者。
package hevc

import (
	"fmt"
	"sync"
)

// codecCall 同步执行任务，把异常转换为 ErrInvalid，保证异常仍由当前调用方处理。
func codecCall(fn func()) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("%w: 编解码任务异常: %v", ErrInvalid, recovered)
		}
	}()
	fn()
	return nil
}

// runCodecTask 完成受控并发任务，异常先唤醒依赖者，再通知等待组，防止 wavefront 永久等待。
func runCodecTask(wg *sync.WaitGroup, fail func(error), fn func()) {
	defer wg.Done()
	if err := codecCall(fn); err != nil {
		fail(err)
	}
}
