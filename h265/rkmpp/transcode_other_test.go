//go:build !linux || !arm64

// 文件说明：确认非目标平台的转码 API 明确返回 unsupported 且关闭幂等。
package rkmpp

import (
	"errors"
	"testing"
)

func TestUnsupportedPlatformContract(t *testing.T) {
	tc := New(Options{})
	if err := tc.PrepareEncoder(1920, 1080); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("PrepareEncoder error=%v", err)
	}
	if tc.AsyncCompletion() != nil {
		t.Fatal("unsupported implementation unexpectedly has completion channel")
	}
	if err := tc.Discard(); err != nil {
		t.Fatalf("first Discard: %v", err)
	}
	if err := tc.Discard(); err != nil {
		t.Fatalf("repeated Discard: %v", err)
	}
}
