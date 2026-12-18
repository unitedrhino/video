//go:build linux && (amd64 || arm64)

// 文件说明：扫描 DRM render node 并经 libva-drm 建立真实 VA 会话，验证 HEVC VLD 与 H.264 EncSlice。
// 探测是只读的：打开设备、查询能力、创建并销毁会话，不修改设备状态或系统配置。
package vaapi

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"github.com/ebitengine/purego"
)

var (
	probeOnce sync.Once
	probeInfo Info
	probeErr  error

	callbackOnce sync.Once
	probeInfoCB  uintptr
	probeErrCB   uintptr
)

// probeIgnoreInfo/Error 与 libva 的 VAInfoCallback/VAErrorCallback 参数一致；
// 探测期间静默库日志，失败信息由 VAStatus 返回码与脱敏文案提供。
func probeIgnoreInfo(uintptr, *byte) uintptr  { return 0 }
func probeIgnoreError(uintptr, *byte) uintptr { return 0 }

// installProbeCallbacks 在 vaInitialize 前安装空回调，个别版本缺少回调符号时静默跳过。
func installProbeCallbacks(va boundVA, dpy uintptr) {
	if va.setInfoCB == nil || va.setErrorCB == nil {
		return
	}
	callbackOnce.Do(func() {
		probeInfoCB = purego.NewCallback(probeIgnoreInfo)
		probeErrCB = purego.NewCallback(probeIgnoreError)
	})
	va.setInfoCB(dpy, probeInfoCB, 0)
	va.setErrorCB(dpy, probeErrCB, 0)
}

// vaGetDisplayDRM 的 libva-drm 原型：VADisplay vaGetDisplayDRM(int fd)。
// libva 以 RTLD_GLOBAL 加载，使后续打开的 vaGetDisplayDRM 等接口共享同一份全局状态。
// 若 libva 已被进程内其他组件加载，dlopen 返回同一句柄，进程内仍只有一个 VA 实例。
const (
	vaLib      = "libva.so.2"
	vaDrmLib   = "libva-drm.so.2"
	renderGlob = "/dev/dri/renderD*"
)

// probe 缓存默认发现结果；显式 VAAPI_DRM_DEVICE 指定设备时每次重新探测，
// 便于容器/测试隔离设备并在不污染默认发现缓存的前提下验证回退。
func probe() (Info, error) {
	if strings.TrimSpace(os.Getenv("VAAPI_DRM_DEVICE")) != "" {
		return runProbe()
	}
	probeOnce.Do(func() { probeInfo, probeErr = runProbe() })
	return probeInfo, probeErr
}

// runProbe 执行一次真实库加载、DRM 打开与双端会话验证。
func runProbe() (Info, error) {
	var info Info
	vaPath, err := findLibrary(vaLib)
	if err != nil {
		return info, err
	}
	drmPath, err := findLibrary(vaDrmLib)
	if err != nil {
		return info, err
	}
	info.LibraryPath = vaPath
	data, err := os.ReadFile(vaPath)
	if err != nil {
		return info, fmt.Errorf("vaapi: read library failed")
	}
	info.LibrarySHA256 = fmt.Sprintf("%x", sha256.Sum256(data))
	// RTLD_GLOBAL 让 libva-drm 能解析 libva 的内部符号；探测结束后不 dlclose，
	// 避免驱动线程持有库句柄时卸载引发崩溃，进程退出时统一回收。
	vaHandle, err := purego.Dlopen(vaPath, purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if err != nil || vaHandle == 0 {
		return info, fmt.Errorf("vaapi: dlopen %s failed", filepath.Base(vaLib))
	}
	drmHandle, err := purego.Dlopen(drmPath, purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if err != nil || drmHandle == 0 {
		return info, fmt.Errorf("vaapi: dlopen %s failed", filepath.Base(vaDrmLib))
	}
	va, err := bindVA(vaHandle, drmHandle)
	if err != nil {
		return info, err
	}
	devices, err := drmDevices()
	if err != nil {
		return info, err
	}
	var lastErr error
	for _, dev := range devices {
		if err := probeDevice(&info, va, dev); err != nil {
			lastErr = err
			continue
		}
		return info, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("%w: no usable VA-API device", ErrUnsupported)
	}
	return info, lastErr
}

// findLibrary 只接受系统安装的标准 SONAME，不从工作目录或用户输入加载动态库。
// 额外接受 LD_LIBRARY_PATH 目录，便于容器/无 root 场景把库挂载到非标准路径验证。
func findLibrary(name string) (string, error) {
	dirs := []string{"/usr/lib/x86_64-linux-gnu", "/usr/lib/aarch64-linux-gnu", "/usr/lib", "/usr/lib64"}
	if lp := os.Getenv("LD_LIBRARY_PATH"); lp != "" {
		for _, d := range strings.Split(lp, ":") {
			if d != "" {
				dirs = append([]string{d}, dirs...)
			}
		}
	}
	for _, dir := range dirs {
		path := filepath.Join(dir, name)
		if _, err := os.Stat(path); err == nil {
			return path, nil
		}
	}
	return "", fmt.Errorf("vaapi: %s not installed", name)
}

// drmDevices 返回待尝试的 DRM render node 列表：显式环境变量优先，否则按节点号排序扫描。
func drmDevices() ([]string, error) {
	if dev := strings.TrimSpace(os.Getenv("VAAPI_DRM_DEVICE")); dev != "" {
		return []string{dev}, nil
	}
	paths, err := filepath.Glob(renderGlob)
	if err != nil {
		return nil, fmt.Errorf("vaapi: scan %s failed", renderGlob)
	}
	// renderD128 < renderD129 按数字排序，保证多卡时顺序稳定可复现。
	sortRenderNodes(paths)
	if len(paths) == 0 {
		return nil, fmt.Errorf("%w: no DRM render node under /dev/dri", ErrUnsupported)
	}
	return paths, nil
}

// sortRenderNodes 提取 renderD 后缀数字升序排序；无数字后缀的路径保持原相对顺序。
func sortRenderNodes(paths []string) {
	num := func(p string) int {
		base := filepath.Base(p)
		n, _ := strconv.Atoi(strings.TrimPrefix(base, "renderD"))
		return n
	}
	for i := 1; i < len(paths); i++ {
		for j := i; j > 0 && num(paths[j]) < num(paths[j-1]); j-- {
			paths[j], paths[j-1] = paths[j-1], paths[j]
		}
	}
}

// probeDevice 在单个 render node 上完成 VA display 初始化与能力验证。
// 任一步骤失败都会关闭 fd 并返回错误，由调用方继续尝试下一个设备。
func probeDevice(info *Info, va boundVA, dev string) error {
	fd, err := syscall.Open(dev, syscall.O_RDWR|syscall.O_CLOEXEC, 0)
	if err != nil {
		// 设备不存在或不可访问归为平台不支持；权限问题与缺失对上层回退语义一致。
		return fmt.Errorf("%w: DRM device %s unavailable", ErrUnsupported, dev)
	}
	// 打开失败或能力不足时统一跳到这里释放 fd；display 生命周期见下方各返回点。
	defer func() {
		if fd >= 0 {
			_ = syscall.Close(fd)
		}
	}()
	dpy := va.getDisplayDRM(int32(fd))
	if dpy == 0 {
		return fmt.Errorf("vaapi: vaGetDisplayDRM failed on %s", dev)
	}
	installProbeCallbacks(va, dpy)
	var major, minor int32
	if st := va.initialize(dpy, &major, &minor); st != vaStatusSuccess {
		_ = va.terminate(dpy)
		return va.vaStatusErr("vaInitialize on "+dev, st)
	}
	// 初始化成功后 display 由 libva 托管；后续任何退出路径都必须 vaTerminate 再关闭 fd。
	fd = -1
	defer func() {
		_ = va.terminate(dpy)
	}()
	info.DRMDevice = dev
	info.Version = fmt.Sprintf("%d.%d", major, minor)
	if info.Vendor == "" {
		if s := va.queryVendor(dpy); s != "" {
			info.Vendor = s
		}
	}
	// 驱动名不直接暴露 API，但从厂商串首段提取足够识别 radeonsi/iHD 等常见驱动。
	if info.DriverName == "" {
		info.DriverName = driverFromVendor(info.Vendor)
	}
	if err := verifyCodec(info, va, dpy, "HEVCMain", vaProfileHEVCMain, vaEntrypointVLD); err != nil {
		return err
	}
	if err := verifyCodec(info, va, dpy, "H264Main", vaProfileH264Main, vaEntrypointEncSlice); err != nil {
		return err
	}
	return nil
}

// verifyCodec 查询 profile/entrypoint 并创建真实 config/surface/context 会话。
// 能力查询通过但会话创建失败说明驱动虽列出入口却不可用，按设备失败处理。
func verifyCodec(info *Info, va boundVA, dpy uintptr, name string, profile, entrypoint int32) error {
	supported, err := hasEntrypoint(va, dpy, profile, entrypoint)
	if err != nil {
		return err
	}
	info.Capabilities = append(info.Capabilities, Capability{
		Profile: name, Entrypoint: entrypointName(entrypoint), Session: false,
	})
	if !supported {
		return fmt.Errorf("%w: %s %s not available", ErrUnsupported, name, entrypointName(entrypoint))
	}
	if err := createProbeSession(va, dpy, profile, entrypoint); err != nil {
		return err
	}
	// 会话创建成功，回写能力列表最后一项的 Session 标记。
	info.Capabilities[len(info.Capabilities)-1].Session = true
	return nil
}

// hasEntrypoint 检查指定 profile 是否声明了目标 entrypoint。
func hasEntrypoint(va boundVA, dpy uintptr, profile, entrypoint int32) (bool, error) {
	max := va.maxNumEntrypts(dpy)
	if max <= 0 {
		return false, va.vaStatusErr("vaMaxNumEntrypoints", max)
	}
	list := make([]int32, max)
	var num int32
	if st := va.queryEntrypts(dpy, profile, &list[0], &num); st != vaStatusSuccess {
		// 驱动不支持该 profile 时返回 UNSUPPORTED_PROFILE，视为能力缺失而非探测失败。
		return false, nil
	}
	for i := 0; i < int(num) && i < len(list); i++ {
		if list[i] == entrypoint {
			return true, nil
		}
	}
	return false, nil
}

// createProbeSession 建立 config + 1920x1080 表面 + context 并立即全部销毁，
// 使用验收目标分辨率证明驱动可真实分配会话，而不是只在能力表里列出入口。
func createProbeSession(va boundVA, dpy uintptr, profile, entrypoint int32) error {
	// attrib type 0 = VAConfigAttribRTFormat，声明会话使用 8bit 4:2:0 表面格式。
	attrib := configAttrib{typ: 0, value: vaRTFormatYUV420}
	var config uint32
	if st := va.createConfig(dpy, profile, entrypoint, &attrib, 1, &config); st != vaStatusSuccess {
		return va.vaStatusErr("vaCreateConfig", st)
	}
	const w, h = 1920, 1080
	var surfaces [1]uint32
	if st := va.createSurfaces(dpy, vaRTFormatYUV420, w, h, &surfaces[0], 1, 0, 0); st != vaStatusSuccess {
		_ = va.destroyConfig(dpy, config)
		return va.vaStatusErr("vaCreateSurfaces", st)
	}
	var ctx uint32
	if st := va.createContext(dpy, config, w, h, vaProgressive, &surfaces[0], 1, &ctx); st != vaStatusSuccess {
		_ = va.destroySurfaces(dpy, &surfaces[0], 1)
		_ = va.destroyConfig(dpy, config)
		return va.vaStatusErr("vaCreateContext", st)
	}
	// 按依赖逆序销毁：context 先于 surfaces，surfaces 先于 config。
	_ = va.destroyContext(dpy, ctx)
	_ = va.destroySurfaces(dpy, &surfaces[0], 1)
	_ = va.destroyConfig(dpy, config)
	return nil
}

// driverFromVendor 从厂商串提取驱动标识；无法识别时返回 unknown，只作展示用途。
func driverFromVendor(vendor string) string {
	lower := strings.ToLower(vendor)
	for _, name := range []string{"radeonsi", "iris", "ihd", "i965", "nouveau", "r600", "virtio", "vpl"} {
		if strings.Contains(lower, name) {
			return name
		}
	}
	fields := strings.Fields(vendor)
	if len(fields) == 0 {
		return "unknown"
	}
	return strings.ToLower(strings.Trim(fields[0], ",;"))
}

// entrypointName 把探测用 entrypoint 值转为 Info 中的稳定名称。
func entrypointName(e int32) string {
	switch e {
	case vaEntrypointVLD:
		return "VLD"
	case vaEntrypointEncSlice:
		return "EncSlice"
	}
	return strconv.Itoa(int(e))
}
