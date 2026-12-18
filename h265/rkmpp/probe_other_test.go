//go:build !linux || !arm64

// 文件说明：验证非 Linux ARM64 平台不会加载 RK 动态库，缺库不影响软件转码。
package rkmpp

import (
	"errors"
	"testing"
)

// TestProbeUnsupportedPlatform 确认 x64 等平台只返回明确的 unsupported，不访问厂商库或设备。
func TestProbeUnsupportedPlatform(t *testing.T) {
	if _, err := Probe(); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("Probe error=%v want ErrUnsupported", err)
	}
}
