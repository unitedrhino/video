//go:build linux && (amd64 || arm64)

// 文件说明：按 libva 2.x 头文件（va.h/va_drm.h）封装 PureGo ABI；x86_64 与 arm64 布局一致。
// 探测仅使用 display/config/surface/context 生命周期接口，不触及编解码数据面。
package vaapi

import (
	"fmt"

	"github.com/ebitengine/purego"
)

// VA-API 状态码、profile 与 entrypoint 取值来自 va.h，本期只声明探测用到的常量。
const (
	vaStatusSuccess      int32 = 0x00
	vaProfileH264Main    int32 = 6
	vaProfileHEVCMain    int32 = 17
	vaEntrypointVLD      int32 = 1
	vaEntrypointEncSlice int32 = 6
	// vaRTFormatYUV420 为 8bit 4:2:0 运行时格式；vaProgressive 标记逐行帧上下文。
	vaRTFormatYUV420 uint32 = 0x00000001
	vaProgressive    int32  = 0x1
)

// configAttrib 对应 VAConfigAttrib：探测用 RTFormat 声明目标表面格式。
type configAttrib struct {
	typ   int32
	value uint32
}

// boundVA 保存探测所需的最小 libva/libva-drm 符号绑定；字段顺序与声明无关。
// VADisplay 是不透明指针，统一用 uintptr 传递，避免 Go 指针语义误用。
type boundVA struct {
	getDisplayDRM func(fd int32) uintptr
	initialize    func(dpy uintptr, major, minor *int32) int32
	terminate     func(dpy uintptr) int32
	errorStr      func(status int32) string
	queryVendor   func(dpy uintptr) string
	setInfoCB     func(dpy uintptr, callback uintptr, userContext uintptr) uintptr
	setErrorCB    func(dpy uintptr, callback uintptr, userContext uintptr) uintptr

	maxNumProfiles  func(dpy uintptr) int32
	maxNumEntrypts  func(dpy uintptr) int32
	queryProfiles   func(dpy uintptr, profiles *int32, num *int32) int32
	queryEntrypts   func(dpy uintptr, profile int32, entrypoints *int32, num *int32) int32
	createConfig    func(dpy uintptr, profile, entrypoint int32, attribs *configAttrib, num int32, config *uint32) int32
	destroyConfig   func(dpy uintptr, config uint32) int32
	createSurfaces  func(dpy uintptr, format, width, height uint32, surfaces *uint32, num uint32, attribs uintptr, numAttribs uint32) int32
	destroySurfaces func(dpy uintptr, surfaces *uint32, num int32) int32
	createContext   func(dpy uintptr, config uint32, width, height, flag int32, renderTargets *uint32, num int32, context *uint32) int32
	destroyContext  func(dpy uintptr, context uint32) int32
}

// bindVA 解析实际导出符号；任一探测必需符号缺失都视为库不完整，整体失败。
func bindVA(vaHandle, drmHandle uintptr) (boundVA, error) {
	var b boundVA
	bindings := []struct {
		handle uintptr
		name   string
		fn     any
	}{
		{drmHandle, "vaGetDisplayDRM", &b.getDisplayDRM},
		{vaHandle, "vaInitialize", &b.initialize},
		{vaHandle, "vaTerminate", &b.terminate},
		{vaHandle, "vaErrorStr", &b.errorStr},
		{vaHandle, "vaQueryVendorString", &b.queryVendor},
		{vaHandle, "vaMaxNumProfiles", &b.maxNumProfiles},
		{vaHandle, "vaMaxNumEntrypoints", &b.maxNumEntrypts},
		{vaHandle, "vaQueryConfigProfiles", &b.queryProfiles},
		{vaHandle, "vaQueryConfigEntrypoints", &b.queryEntrypts},
		{vaHandle, "vaCreateConfig", &b.createConfig},
		{vaHandle, "vaDestroyConfig", &b.destroyConfig},
		{vaHandle, "vaCreateSurfaces", &b.createSurfaces},
		{vaHandle, "vaDestroySurfaces", &b.destroySurfaces},
		{vaHandle, "vaCreateContext", &b.createContext},
		{vaHandle, "vaDestroyContext", &b.destroyContext},
	}
	for _, item := range bindings {
		addr, err := purego.Dlsym(item.handle, item.name)
		if err != nil {
			return b, fmt.Errorf("vaapi: missing ABI symbol %s", item.name)
		}
		purego.RegisterFunc(item.fn, addr)
	}
	// 消息回调为 libva 2.x 可选导出；存在时安装空回调，避免库直接向 stderr 打印。
	if addr, err := purego.Dlsym(vaHandle, "vaSetInfoCallback"); err == nil {
		purego.RegisterFunc(&b.setInfoCB, addr)
	}
	if addr, err := purego.Dlsym(vaHandle, "vaSetErrorCallback"); err == nil {
		purego.RegisterFunc(&b.setErrorCB, addr)
	}
	return b, nil
}

// vaStatusText 把 VAStatus 转为稳定的脱敏描述；库侧文案不携带设备或路径信息。
func (b boundVA) vaStatusText(status int32) string {
	if b.errorStr != nil {
		if s := b.errorStr(status); s != "" {
			return s
		}
	}
	return fmt.Sprintf("VAStatus %#x", uint32(status))
}

// vaStatusErr 组合操作名与 VAStatus 描述，供探测错误统一脱敏输出。
func (b boundVA) vaStatusErr(op string, status int32) error {
	return fmt.Errorf("vaapi: %s failed: %s", op, b.vaStatusText(status))
}
