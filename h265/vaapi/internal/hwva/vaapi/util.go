// 本文件裁剪自 github.com/shibukawa/hwmediacodec v0.6.0（Apache-2.0，详见 h265/vaapi/NOTICE.md），
// import 路径已重写为本模块 internal/hwva 下；相对路径 vaapi/util.go。
package vaapi

// Name is the backend identifier reported in Capability.Backend.
const Name = "vaapi"

func b2u(b bool) uint32 {
	if b {
		return 1
	}
	return 0
}
