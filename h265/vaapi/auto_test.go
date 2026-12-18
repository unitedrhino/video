//go:build linux && (amd64 || arm64)

// 文件说明：在没有 libva 或 DRM 设备的环境里验证探测失败分类、NewAuto 软件回退和配置校验。
package vaapi

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/unitedrhino/video/h265/hevc"
	"github.com/unitedrhino/video/h265/transcode"
)

// TestValidateSize 核对尺寸校验拒绝奇数、过小、过大与非 4:2:0 可行尺寸。
func TestValidateSize(t *testing.T) {
	for _, item := range []struct {
		w, h int
		ok   bool
	}{
		{64, 64, true}, {2, 2, true}, {1920, 1080, true},
		{0, 0, false}, {1, 2, false}, {64, 1, false}, {3, 3, false},
		{8192, 8192, true}, {8192, 8194, false}, {8193, 64, false},
	} {
		err := validateSize(item.w, item.h)
		if item.ok && err != nil {
			t.Fatalf("validateSize(%d,%d) unexpected error %v", item.w, item.h, err)
		}
		if !item.ok && err == nil {
			t.Fatalf("validateSize(%d,%d) should fail", item.w, item.h)
		}
	}
}

// TestOptionsNormalized 确认零值配置落到与 rkmpp 相同的默认值。
func TestOptionsNormalized(t *testing.T) {
	o := Options{}.normalized()
	if o.GOP != 60 || o.QP != 28 || o.Bitrate != 4_000_000 {
		t.Fatalf("normalized defaults: %+v", o)
	}
	o = Options{GOP: 30, QP: 23, Bitrate: 8000}.normalized()
	if o.GOP != 30 || o.QP != 23 || o.Bitrate != 8000 {
		t.Fatalf("normalized keeps explicit values: %+v", o)
	}
}

// TestProbeWithoutDevice 验证无 DRM 设备时探测返回 ErrUnsupported 且错误脱敏。
func TestProbeWithoutDevice(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("VAAPI_DRM_DEVICE", filepath.Join(dir, "missing"))
	info, err := Probe()
	if err == nil {
		t.Skip("主机意外提供了可用的 VA-API 环境，跳过无设备用例")
	}
	if !errors.Is(err, ErrUnsupported) {
		t.Fatalf("expected ErrUnsupported, got %v", err)
	}
	if info.DRMDevice != "" && info.HasHEVCDecode() {
		t.Fatalf("failed probe must not claim capabilities: %+v", info)
	}
	// 进程级缓存：第二次调用返回同一结果。
	info2, err2 := Probe()
	if (err == nil) != (err2 == nil) || info.DRMDevice != info2.DRMDevice {
		t.Fatalf("probe result not cached: %v/%v", err, err2)
	}
}

// TestNewAutoFallsBackToSoftware 验证探测不可用时 NewAuto 返回可用的纯 Go 转码器，
// FallbackReason 保留探测错误，真实 HEVC 输入产出 H.264 IDR。
func TestNewAutoFallsBackToSoftware(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("VAAPI_DRM_DEVICE", filepath.Join(dir, "missing"))
	tc, err := NewAuto(transcode.Options{GOP: 30}, 64, 64)
	if err != nil {
		t.Fatalf("NewAuto: %v", err)
	}
	defer tc.Discard()
	if tc.FallbackReason == nil {
		t.Fatal("expected non-nil FallbackReason")
	}
	if _, ok := tc.Stream.(*transcode.Transcoder); !ok {
		t.Fatalf("expected software backend, got %T", tc.Stream)
	}
	if _, ok := tc.Stream.(*Transcoder); ok {
		t.Fatal("must not select hardware backend when probe failed")
	}
	data, err := os.ReadFile("../hevc/testdata/flat64.h265")
	if err != nil {
		t.Fatal(err)
	}
	nals := hevc.SplitAnnexB(data)
	for i := range nals {
		nals[i].Opaque = "frame"
	}
	out, err := tc.FeedAU(nals, 42)
	if err != nil {
		t.Fatal(err)
	}
	out = append(out, tc.FlushTagged()...)
	if tc.Err() != nil || len(out) != 1 || out[0].Tag != 42 || out[0].Meta != "frame" {
		t.Fatalf("wrong picture identity or output count: len=%d err=%v", len(out), tc.Err())
	}
	if err := verifyH264IDR(out[0].Data); err != nil {
		t.Fatal(err)
	}
}

// TestNewAutoLazyInitialization 验证零尺寸时 NewAuto 不预分配、不吞掉探测原因。
func TestNewAutoLazyInitialization(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("VAAPI_DRM_DEVICE", filepath.Join(dir, "missing"))
	tc, err := NewAuto(transcode.Options{}, 0, 0)
	if err != nil {
		t.Fatalf("NewAuto: %v", err)
	}
	defer tc.Discard()
	if tc.FallbackReason == nil {
		t.Fatal("expected FallbackReason when probing failed")
	}
}

// TestHardwareBackendWithoutDevice 验证无可用设备时硬件预分配明确返回 ErrUnsupported，
// 并确认关闭后实例拒绝复用。
func TestHardwareBackendWithoutDevice(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("VAAPI_DRM_DEVICE", filepath.Join(dir, "missing"))
	hw := New(Options{})
	err := hw.PrepareEncoder(64, 64)
	if !errors.Is(err, ErrUnsupported) {
		t.Fatalf("PrepareEncoder error=%v", err)
	}
	if _, err := hw.FeedAU(nil, 1); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("FeedAU error=%v", err)
	}
	if hw.AsyncCompletion() != nil {
		t.Fatal("hardware backend must not provide completion channel")
	}
	if err := hw.Discard(); err != nil {
		t.Fatalf("Discard: %v", err)
	}
	// 关闭后再 prepare 报 ErrClosed，避免复用已释放实例。
	if err := hw.PrepareEncoder(64, 64); !errors.Is(err, ErrClosed) {
		t.Fatalf("prepare after discard error=%v", err)
	}
}
