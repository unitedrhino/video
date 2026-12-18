//go:build linux && arm64

// 文件说明：按 MPP 1.3.9 真实导出符号封装 PureGo ABI；数据面只经 MppApi 函数表调用。
package rkmpp

import (
	"fmt"
	"runtime"
	"unsafe"

	"github.com/ebitengine/purego"
)

// mppDataAPI 保存由 mpp_create 返回的官方简单数据流、复位与控制函数表。
type mppDataAPI struct {
	decodePut func(uintptr, uintptr) int32
	decodeGet func(uintptr, *uintptr) int32
	encodePut func(uintptr, uintptr) int32
	encodeGet func(uintptr, *uintptr) int32
	reset     func(uintptr) int32
	control   func(uintptr, int32, uintptr) int32
}

// mppSymbols 按真实头文件导出的符号声明会话、frame、packet 与 buffer 函数。
type mppSymbols struct {
	create             func(*uintptr, **mppAPI) int32
	init               func(uintptr, int32, int32) int32
	destroy            func(uintptr) int32
	check              func(int32, int32) int32
	malloc             func(uintptr) uintptr
	free               func(uintptr)
	bufferGroupGet     func(*uintptr, int32, int32, uintptr, uintptr) int32
	bufferGroupPut     func(uintptr) int32
	bufferGroupUsage   func(uintptr) uintptr
	bufferGet          func(uintptr, *uintptr, uintptr, uintptr, uintptr) int32
	bufferPut          func(uintptr, uintptr) int32
	bufferPtr          func(uintptr, uintptr) uintptr
	bufferIncRef       func(uintptr, uintptr) int32
	packetInit         func(*uintptr, uintptr, uintptr) int32
	packetInitBuffer   func(*uintptr, uintptr) int32
	packetDeinit       func(*uintptr) int32
	packetSetPTS       func(uintptr, int64)
	packetGetPTS       func(uintptr) int64
	packetSetEOS       func(uintptr) int32
	packetGetEOS       func(uintptr) uint32
	packetPos          func(uintptr) uintptr
	packetLength       func(uintptr) uintptr
	packetIsEOI        func(uintptr) uint32
	packetIsPartition  func(uintptr) uint32
	frameInit          func(*uintptr) int32
	frameDeinit        func(*uintptr) int32
	frameSetWidth      func(uintptr, uint32)
	frameSetHeight     func(uintptr, uint32)
	frameSetHStride    func(uintptr, uint32)
	frameSetVStride    func(uintptr, uint32)
	frameSetPTS        func(uintptr, int64)
	frameSetEOS        func(uintptr, uint32)
	frameSetFormat     func(uintptr, int32)
	frameSetBuffer     func(uintptr, uintptr)
	frameSetBufSize    func(uintptr, uintptr)
	frameGetBufSize    func(uintptr) uintptr
	frameGetWidth      func(uintptr) uint32
	frameGetHeight     func(uintptr) uint32
	frameGetHStride    func(uintptr) uint32
	frameGetVStride    func(uintptr) uint32
	frameGetPTS        func(uintptr) int64
	frameGetError      func(uintptr) uint32
	frameGetEOS        func(uintptr) uint32
	frameGetInfoChange func(uintptr) uint32
	frameGetFormat     func(uintptr) int32
	frameGetBuffer     func(uintptr) uintptr
	encCfgInit         func(*uintptr) int32
	encCfgDeinit       func(uintptr) int32
	encCfgSetS32       func(uintptr, uintptr, int32) int32
}

// bindMPP 把所有会话/对象函数按真实导出符号解析；不会假设不存在的 mpi_decode 符号。
func bindMPP(handle uintptr) (mppSymbols, error) {
	var s mppSymbols
	bindings := []struct {
		name string
		fn   any
	}{
		{"mpp_create", &s.create}, {"mpp_init", &s.init}, {"mpp_destroy", &s.destroy},
		{"mpp_check_support_format", &s.check}, {"malloc", &s.malloc}, {"free", &s.free},
		{"mpp_buffer_group_get", &s.bufferGroupGet}, {"mpp_buffer_group_put", &s.bufferGroupPut},
		{"mpp_buffer_group_usage", &s.bufferGroupUsage}, {"mpp_buffer_get_with_tag", &s.bufferGet},
		{"mpp_buffer_put_with_caller", &s.bufferPut}, {"mpp_buffer_get_ptr_with_caller", &s.bufferPtr},
		{"mpp_buffer_inc_ref_with_caller", &s.bufferIncRef}, {"mpp_packet_init", &s.packetInit},
		{"mpp_packet_init_with_buffer", &s.packetInitBuffer}, {"mpp_packet_deinit", &s.packetDeinit},
		{"mpp_packet_set_pts", &s.packetSetPTS}, {"mpp_packet_get_pts", &s.packetGetPTS},
		{"mpp_packet_set_eos", &s.packetSetEOS}, {"mpp_packet_get_eos", &s.packetGetEOS},
		{"mpp_packet_get_pos", &s.packetPos}, {"mpp_packet_get_length", &s.packetLength},
		{"mpp_packet_is_eoi", &s.packetIsEOI}, {"mpp_packet_is_partition", &s.packetIsPartition}, {"mpp_frame_init", &s.frameInit},
		{"mpp_frame_deinit", &s.frameDeinit}, {"mpp_frame_set_width", &s.frameSetWidth},
		{"mpp_frame_set_height", &s.frameSetHeight}, {"mpp_frame_set_hor_stride", &s.frameSetHStride},
		{"mpp_frame_set_ver_stride", &s.frameSetVStride}, {"mpp_frame_set_pts", &s.frameSetPTS},
		{"mpp_frame_set_eos", &s.frameSetEOS}, {"mpp_frame_set_fmt", &s.frameSetFormat},
		{"mpp_frame_set_buffer", &s.frameSetBuffer}, {"mpp_frame_set_buf_size", &s.frameSetBufSize},
		{"mpp_frame_get_buf_size", &s.frameGetBufSize}, {"mpp_frame_get_width", &s.frameGetWidth},
		{"mpp_frame_get_height", &s.frameGetHeight}, {"mpp_frame_get_hor_stride", &s.frameGetHStride},
		{"mpp_frame_get_ver_stride", &s.frameGetVStride}, {"mpp_frame_get_pts", &s.frameGetPTS},
		{"mpp_frame_get_errinfo", &s.frameGetError}, {"mpp_frame_get_eos", &s.frameGetEOS},
		{"mpp_frame_get_info_change", &s.frameGetInfoChange}, {"mpp_frame_get_fmt", &s.frameGetFormat},
		{"mpp_frame_get_buffer", &s.frameGetBuffer}, {"mpp_enc_cfg_init", &s.encCfgInit},
		{"mpp_enc_cfg_deinit", &s.encCfgDeinit}, {"mpp_enc_cfg_set_s32", &s.encCfgSetS32},
	}
	for _, b := range bindings {
		addr, err := purego.Dlsym(handle, b.name)
		if err != nil {
			return s, fmt.Errorf("rkmpp: missing ABI symbol %s", b.name)
		}
		purego.RegisterFunc(b.fn, addr)
	}
	return s, nil
}

// apiFromTable 校验已由探测代码固定的 MppApi ABI 后绑定函数表中的异步数据接口。
func apiFromTable(table *mppAPI) (mppDataAPI, error) {
	var api mppDataAPI
	if table == nil || table.size != uint32(unsafe.Sizeof(mppAPI{})) || table.version != 0 ||
		table.decodePut == 0 || table.decodeGet == 0 || table.encodePut == 0 || table.encodeGet == 0 || table.reset == 0 || table.control == 0 {
		return api, fmt.Errorf("rkmpp: unsupported MppApi size/version or missing async entry")
	}
	purego.RegisterFunc(&api.decodePut, table.decodePut)
	purego.RegisterFunc(&api.decodeGet, table.decodeGet)
	purego.RegisterFunc(&api.encodePut, table.encodePut)
	purego.RegisterFunc(&api.encodeGet, table.encodeGet)
	purego.RegisterFunc(&api.reset, table.reset)
	purego.RegisterFunc(&api.control, table.control)
	return api, nil
}

// nativeString 为单次 PureGo 原生调用创建临时 NUL 结尾字符串及保活闭包。
func nativeString(s string) (uintptr, func()) {
	buf := append([]byte(s), 0)
	return uintptr(unsafe.Pointer(&buf[0])), func() { runtime.KeepAlive(buf) }
}
