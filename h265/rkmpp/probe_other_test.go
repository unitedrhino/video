//go:build !linux || !arm64

// 文件说明：验证非 Linux ARM64 平台不会加载 RK 动态库，缺库不影响软件转码。
package rkmpp

import (
	"errors"
	"testing"

	"github.com/unitedrhino/video/h265/transcode"
)

// TestNewAutoUnsupportedPlatform 验证不支持 MPP 的平台可直接创建已准备好的软件转码器。
func TestNewAutoUnsupportedPlatform(t *testing.T) {
	tc, err := NewAuto(transcode.Options{}, 64, 64)
	if err != nil {
		t.Fatal(err)
	}
	defer tc.Discard()
	if _, ok := tc.Stream.(*transcode.Transcoder); !ok || !errors.Is(tc.FallbackReason, ErrUnsupported) {
		t.Fatalf("selected %T, reason=%v", tc.Stream, tc.FallbackReason)
	}
}

// TestProbeUnsupportedPlatform 确认 x64 等平台只返回明确的 unsupported，不访问厂商库或设备。
func TestProbeUnsupportedPlatform(t *testing.T) {
	if _, err := Probe(); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("Probe error=%v want ErrUnsupported", err)
	}
}
