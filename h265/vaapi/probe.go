// 文件说明：定义 VA-API 探测结果 Info 与已验证能力 Capability，平台细节由各后端文件实现。
package vaapi

// Capability 描述单个 DRM render node 上一种 profile/entrypoint 组合的能力，
// 会话字段表示是否真实创建过 config/surface/context 并成功销毁。
type Capability struct {
	Profile    string // VAProfile 名称，如 HEVCMain、H264Main。
	Entrypoint string // VAEntrypoint 名称，如 VLD、EncSlice。
	Session    bool   // 是否成功创建并销毁真实 config/context/surface 会话。
}

// Info 保存一次成功探测的库、DRM 设备与编解码能力，不包含凭据或媒体内容。
type Info struct {
	LibraryPath   string       // 实际加载的 libva.so.2 路径。
	LibrarySHA256 string       // libva 库文件 SHA-256，供调用方识别版本，探测器不按指纹过滤。
	DRMDevice     string       // 打开的 DRM render node 路径。
	DriverName    string       // VA-API 驱动名，如 radeonsi、iHD；由厂商串提取。
	Vendor        string       // vaQueryVendorString 返回的厂商描述。
	Version       string       // libva "major.minor" 版本字符串。
	Capabilities  []Capability // 本次设备上确认的 profile/entrypoint 能力列表。
}

// HasHEVCDecode 返回 HEVC Main VLD 解码是否经过真实会话验证。
func (i Info) HasHEVCDecode() bool {
	return i.find("HEVCMain", "VLD")
}

// HasH264Encode 返回 H.264 Main EncSlice 编码是否经过真实会话验证。
func (i Info) HasH264Encode() bool {
	return i.find("H264Main", "EncSlice")
}

// find 按名称查找已验证能力；仅统计 Session 为真的条目。
func (i Info) find(profile, entrypoint string) bool {
	for _, c := range i.Capabilities {
		if c.Profile == profile && c.Entrypoint == entrypoint && c.Session {
			return true
		}
	}
	return false
}
