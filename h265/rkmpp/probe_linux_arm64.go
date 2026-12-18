//go:build linux && arm64

// 文件说明：按 Rockchip MPP 1.3.9 头文件布局探测函数表、格式支持与真实双端会话。
package rkmpp

import (
	"crypto/sha256"
	"fmt"
	"os"
	"strings"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

const (
	mppOK         int32 = 0
	mppCtxDec           = 0
	mppCtxEnc           = 1
	mppCodingHEVC       = 0x01000004
	mppCodingAVC        = 7
)

// mppAPI 对应 rk_mpi.h 的 MppApi；保留完整保留区，避免按偏移读取越界。
type mppAPI struct {
	size      uint32
	version   uint32
	decode    uintptr
	decodePut uintptr
	decodeGet uintptr
	encode    uintptr
	encodePut uintptr
	encodeGet uintptr
	isp       uintptr
	ispPut    uintptr
	ispGet    uintptr
	poll      uintptr
	dequeue   uintptr
	enqueue   uintptr
	reset     uintptr
	control   uintptr
	reserved  [16]uint32
}

type boundAPI struct {
	create  func(*uintptr, **mppAPI) int32
	init    func(uintptr, int32, int32) int32
	destroy func(uintptr) int32
	check   func(int32, int32) int32
}

var (
	probeOnce sync.Once
	probeInfo Info
	probeErr  error
)

// probe 缓存进程级结果；本路会话容量仍由上层按实际创建结果判断。
func probe() (Info, error) {
	probeOnce.Do(func() { probeInfo, probeErr = runProbe() })
	return probeInfo, probeErr
}

// runProbe 执行一次真实库加载和双端会话创建，不读取设备配置或修改系统状态。
func runProbe() (Info, error) {
	var info Info
	soc, err := readSOC()
	if err != nil {
		return info, err
	}
	info.SOC = soc
	path, err := findLibrary()
	if err != nil {
		return info, err
	}
	info.LibraryPath = path
	data, err := os.ReadFile(path)
	if err != nil {
		return info, fmt.Errorf("rkmpp: read library failed")
	}
	info.LibrarySHA256 = fmt.Sprintf("%x", sha256.Sum256(data))
	handle, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil || handle == 0 {
		return info, fmt.Errorf("rkmpp: dlopen failed")
	}
	api, err := bindAPI(handle)
	if err != nil {
		return info, err
	}
	var ctx uintptr
	var table *mppAPI
	if ret := api.create(&ctx, &table); ret != mppOK || ctx == 0 || table == nil {
		return info, fmt.Errorf("rkmpp: mpp_create failed: %d", ret)
	}
	// 函数表只在探测上下文存活时有效。检查结束后先归还该上下文，再试建双端会话。
	if table.size != uint32(unsafe.Sizeof(mppAPI{})) {
		size := table.size
		_ = api.destroy(ctx)
		return info, fmt.Errorf("rkmpp: MppApi size mismatch: got %d want %d", size, unsafe.Sizeof(mppAPI{}))
	}
	info.APISize, info.APIVersion = table.size, table.version
	if table.decodePut == 0 || table.decodeGet == 0 || table.encodePut == 0 || table.encodeGet == 0 || table.control == 0 {
		_ = api.destroy(ctx)
		return info, fmt.Errorf("rkmpp: MppApi function table incomplete")
	}
	if ret := api.destroy(ctx); ret != mppOK {
		return info, fmt.Errorf("rkmpp: probe context destroy failed: %d", ret)
	}
	if ret := api.check(mppCtxDec, mppCodingHEVC); ret != mppOK {
		return info, fmt.Errorf("rkmpp: HEVC decode unsupported: %d", ret)
	}
	if ret := api.check(mppCtxEnc, mppCodingAVC); ret != mppOK {
		return info, fmt.Errorf("rkmpp: H264 encode unsupported: %d", ret)
	}
	info.DecodeHEVC, err = createSession(api, mppCtxDec, mppCodingHEVC)
	if err != nil {
		return info, err
	}
	info.EncodeH264, err = createSession(api, mppCtxEnc, mppCodingAVC)
	if err != nil {
		return info, err
	}
	return info, nil
}

// readSOC 读取设备树型号并拒绝非 RK3576 平台，避免把 ARM64 误当成 Rockchip。
func readSOC() (string, error) {
	// 容器可能无法挂载 proc 设备树；部署侧仅在已确认 RK3576 时显式声明，仍须通过后续库和双端会话探测。
	if soc := strings.TrimSpace(os.Getenv("RKMPP_SOC")); soc != "" {
		if !isRK3576SOC(soc) {
			return soc, fmt.Errorf("%w: SoC %q is not RK3576", ErrUnsupported, soc)
		}
		return soc, nil
	}
	raw, err := os.ReadFile("/proc/device-tree/model")
	if err != nil {
		return "", fmt.Errorf("%w: device tree model unavailable", ErrUnsupported)
	}
	soc := strings.TrimRight(string(raw), "\x00\n ")
	if !isRK3576SOC(soc) {
		return soc, fmt.Errorf("%w: SoC %q is not RK3576", ErrUnsupported, soc)
	}
	return soc, nil
}

// isRK3576SOC 按设备树型号精确匹配首期支持的 RK3576，不接受其他 ARM64 或 RK 型号。
func isRK3576SOC(model string) bool {
	return strings.Contains(strings.ToLower(model), "rk3576")
}

// findLibrary 仅接受系统安装的 MPP SONAME，不从工作目录或用户输入加载动态库。
func findLibrary() (string, error) {
	for _, name := range []string{"librockchip_mpp.so.1", "librockchip_mpp.so"} {
		if _, err := os.Stat("/usr/lib/aarch64-linux-gnu/" + name); err == nil {
			return "/usr/lib/aarch64-linux-gnu/" + name, nil
		}
		if _, err := os.Stat("/usr/lib/" + name); err == nil {
			return "/usr/lib/" + name, nil
		}
	}
	return "", fmt.Errorf("rkmpp: librockchip_mpp.so.1 not installed")
}

// bindAPI 绑定实际导出符号；MppApi 数据函数通过 mpp_create 返回的函数表访问。
func bindAPI(handle uintptr) (boundAPI, error) {
	var api boundAPI
	for _, symbol := range []struct {
		name string
		fn   any
	}{
		{"mpp_create", &api.create},
		{"mpp_init", &api.init},
		{"mpp_destroy", &api.destroy},
		{"mpp_check_support_format", &api.check},
	} {
		addr, err := purego.Dlsym(handle, symbol.name)
		if err != nil {
			return api, fmt.Errorf("rkmpp: missing symbol %s", symbol.name)
		}
		purego.RegisterFunc(symbol.fn, addr)
	}
	return api, nil
}

// createSession 实际初始化并立即销毁一个编解码会话，证明设备访问和两端 ABI 均可用。
func createSession(api boundAPI, kind, coding int32) (bool, error) {
	var ctx uintptr
	var table *mppAPI
	if ret := api.create(&ctx, &table); ret != mppOK || ctx == 0 || table == nil {
		return false, fmt.Errorf("rkmpp: session create failed: %d", ret)
	}
	if ret := api.init(ctx, kind, coding); ret != mppOK {
		_ = api.destroy(ctx)
		return false, fmt.Errorf("rkmpp: session init kind=%d failed: %d", kind, ret)
	}
	if ret := api.destroy(ctx); ret != mppOK {
		return false, fmt.Errorf("rkmpp: session destroy kind=%d failed: %d", kind, ret)
	}
	return true, nil
}
