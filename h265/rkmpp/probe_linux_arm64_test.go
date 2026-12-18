//go:build linux && arm64

// 文件说明：固定 MppApi 1.3.9 的 ABI 布局，防止后续修改在无警告的情况下破坏函数表访问。
package rkmpp

import (
	"os"
	"testing"
	"unsafe"
)

// TestProbeIntegration 仅在显式授权的 RK3576 实体机执行真实库加载与双端会话创建。
func TestProbeIntegration(t *testing.T) {
	if os.Getenv("RKMPP_PROBE") != "1" {
		t.Skip("set RKMPP_PROBE=1 on the authorized RK3576 device")
	}
	info, err := Probe()
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if !info.DecodeHEVC || !info.EncodeH264 {
		t.Fatalf("incomplete sessions: %+v", info)
	}
	t.Logf("probe soc=%q api=%d/%d decode=%t encode=%t sha256=%s", info.SOC, info.APISize, info.APIVersion, info.DecodeHEVC, info.EncodeH264, info.LibrarySHA256)
}

// TestRK3576SOC 确认只有设备树明确为 RK3576 时才进入 MPP 平台路径。
func TestRK3576SOC(t *testing.T) {
	for _, item := range []struct {
		model string
		want  bool
	}{
		{"Rockchip RK3576 Neardi PI3 Board", true},
		{"rockchip rk3576", true},
		{"Rockchip RK3588", false},
		{"NVIDIA Orin", false},
		{"", false},
	} {
		if got := isRK3576SOC(item.model); got != item.want {
			t.Fatalf("isRK3576SOC(%q)=%t want=%t", item.model, got, item.want)
		}
	}
}

// TestReadSOCEnvironmentOverride 验证容器显式 SoC 声明仍只接受 RK3576。
func TestReadSOCEnvironmentOverride(t *testing.T) {
	t.Setenv("RKMPP_SOC", "Rockchip RK3576 Neardi PI3 Board")
	soc, err := readSOC()
	if err != nil || soc != "Rockchip RK3576 Neardi PI3 Board" {
		t.Fatalf("RK3576 声明未生效: soc=%q err=%v", soc, err)
	}
	t.Setenv("RKMPP_SOC", "Rockchip RK3588")
	if _, err := readSOC(); err == nil {
		t.Fatal("非 RK3576 显式声明应被拒绝")
	}
}

// TestMppAPILayout 核对 rk_mpi.h 的字段偏移与总大小，C 探针结果另在实体机验收记录。
func TestMppAPILayout(t *testing.T) {
	var api mppAPI
	if got, want := unsafe.Sizeof(api), uintptr(184); got != want {
		t.Fatalf("MppApi size=%d want=%d", got, want)
	}
	for _, item := range []struct {
		name string
		got  uintptr
		want uintptr
	}{
		{"decode", unsafe.Offsetof(api.decode), 8},
		{"decode_put_packet", unsafe.Offsetof(api.decodePut), 16},
		{"decode_get_frame", unsafe.Offsetof(api.decodeGet), 24},
		{"encode_put_frame", unsafe.Offsetof(api.encodePut), 40},
		{"encode_get_packet", unsafe.Offsetof(api.encodeGet), 48},
		{"control", unsafe.Offsetof(api.control), 112},
		{"reserved", unsafe.Offsetof(api.reserved), 120},
	} {
		if item.got != item.want {
			t.Fatalf("MppApi.%s offset=%d want=%d", item.name, item.got, item.want)
		}
	}
}
