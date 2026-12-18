//go:build linux && !(amd64 || arm64)

// 文件说明：确认非目标平台的 VA-API API 明确返回 unsupported 且关闭幂等。
package vaapi

import (
	"errors"
	"testing"
)

// TestUnsupportedPlatformContract 核对占位平台每个入口都返回 ErrUnsupported。
func TestUnsupportedPlatformContract(t *testing.T) {
	if _, err := Probe(); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("Probe error=%v", err)
	}
	tc := New(Options{})
	if err := tc.PrepareEncoder(1920, 1080); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("PrepareEncoder error=%v", err)
	}
	if _, err := tc.FeedAU(nil, 1); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("FeedAU error=%v", err)
	}
	if _, err := tc.TryReapTagged(); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("TryReapTagged error=%v", err)
	}
	if tc.FlushTagged() != nil || tc.AsyncCompletion() != nil {
		t.Fatal("unsupported implementation unexpectedly produces output or completion")
	}
	if err := tc.Discard(); err != nil {
		t.Fatalf("first Discard: %v", err)
	}
	if err := tc.Discard(); err != nil {
		t.Fatalf("repeated Discard: %v", err)
	}
}
