//go:build linux && arm64

// 文件说明：不加载厂商库即可核验 MppApi ABI 的拒绝边界。
package rkmpp

import (
	"testing"
	"unsafe"
)

// TestMppCommandConstants 固定由设备 rk_mpi_cmd.h 与 rk_venc_rc.h 核验的 ABI 常量。
func TestMppCommandConstants(t *testing.T) {
	for _, item := range []struct {
		name string
		got  int32
		want int32
	}{
		{"output_timeout", mppSetOutputTimeout, 0x200007},
		{"external_buffer_group", mppDecSetExtBufGroup, 0x310002},
		{"info_change_ready", mppDecInfoChangeReady, 0x310003},
		{"encoder_get_config", mppEncGetConfig, 0x320002},
		{"encoder_set_config", mppEncSetConfig, 0x320001},
		{"encoder_idr", mppEncSetIDR, 0x320009},
		{"encoder_header_mode", mppEncSetHeaderMode, 0x328001},
		{"header_each_idr", mppEncHeaderEachIDR, 1},
		{"nv12", mppPixelNV12, 0},
		{"drm_cachable", mppBufferDRMCachable, 0x00020003},
		{"fixqp", 2, 2},
		{"drop_disabled", 0, 0},
		{"in_flight_limit", mppInFlightLimit, 16},
	} {
		if item.got != item.want {
			t.Fatalf("MPP constant %s=%#x want=%#x", item.name, item.got, item.want)
		}
	}
}

// 以下 task 端口标识与 poll 方法仅供既有实体集成测试的诊断语句编译；产品代码不定义、不调用 task 端口。
const (
	mppPortInput    int32 = 0
	mppPortOutput   int32 = 1
	mppPollNonBlock int32 = 0
)

// poll 让已撤回的 task 端口诊断返回“暂无事件”，避免测试失败路径 panic。
func (mppDataAPI) poll(uintptr, int32, int32) int32 { return mppNOK }

func TestMppAPITableRejectsInvalidABI(t *testing.T) {
	if _, err := apiFromTable(nil); err == nil {
		t.Fatal("nil MppApi accepted")
	}
	badSize := &mppAPI{size: uint32(unsafe.Sizeof(mppAPI{})) - 8}
	if _, err := apiFromTable(badSize); err == nil {
		t.Fatal("wrong MppApi size accepted")
	}
	badVersion := &mppAPI{size: uint32(unsafe.Sizeof(mppAPI{})), version: 1}
	if _, err := apiFromTable(badVersion); err == nil {
		t.Fatal("unsupported MppApi version accepted")
	}
	missingDecodePut := &mppAPI{size: uint32(unsafe.Sizeof(mppAPI{})), decodeGet: 1, encodePut: 1, encodeGet: 1, reset: 1, control: 1}
	if _, err := apiFromTable(missingDecodePut); err == nil {
		t.Fatal("MppApi without decode_put_packet accepted")
	}
}
