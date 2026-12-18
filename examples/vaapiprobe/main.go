// 文件说明：独立 Probe 小工具，输出 VA-API 探测结果 JSON，供真实硬件验收和容器内验证使用。
// 只读探测：打开 DRM 设备、查询能力、创建销毁会话，不修改设备状态。
package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/unitedrhino/video/h265/vaapi"
)

// main 运行一次 Probe 并打印 Info；探测失败时输出错误并以非零状态退出。
func main() {
	info, err := vaapi.Probe()
	if err != nil {
		fmt.Fprintf(os.Stderr, "probe failed: %v\n", err)
		os.Exit(1)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(info); err != nil {
		fmt.Fprintf(os.Stderr, "encode info: %v\n", err)
		os.Exit(1)
	}
	if !info.HasHEVCDecode() || !info.HasH264Encode() {
		fmt.Fprintf(os.Stderr, "required capabilities missing: HEVC VLD=%t H264 EncSlice=%t\n",
			info.HasHEVCDecode(), info.HasH264Encode())
		os.Exit(2)
	}
}
