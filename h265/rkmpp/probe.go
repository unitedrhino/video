// 文件说明：提供 Rockchip MPP 的 ARM64 PureGo ABI 探测入口，验证库、函数表与双端会话能力。
package rkmpp

// Info 保存一次成功探测的库、设备与编解码会话结果，不包含凭据或媒体内容。
type Info struct {
	SOC           string // 设备树型号或 RKMPP_SOC 声明的型号。
	LibraryPath   string // 实际加载的共享库路径。
	LibrarySHA256 string // 共享库 SHA-256，供调用方识别版本，探测器不按指纹过滤。
	APISize       uint32 // MppApi 结构体字节数。
	APIVersion    uint32 // MppApi 版本。
	DecodeHEVC    bool   // HEVC 解码会话是否实际创建成功。
	EncodeH264    bool   // H.264 编码会话是否实际创建成功。
}

// Probe 按需加载 MPP 并创建、销毁 HEVC 解码和 H.264 编码会话；失败时返回分类明确且脱敏的错误。
func Probe() (Info, error) { return probe() }
