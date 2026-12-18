// 文件说明：校验硬件/软件后端返回的 H.264 Annex-B 访问单元及 Baseline/Main SPS/IDR 参数集。
package vaapi

import "fmt"

// verifyH264IDR 拒绝非 Annex-B/VCL 数据、非 Baseline/Main SPS 和缺少参数集的 IDR。
// 本文件与 rkmpp.annexb.go 保持同一校验口径，供两个硬件后端的测试与验收复用。
func verifyH264IDR(data []byte) error {
	var idr, sps, pps, vcl bool
	for _, n := range splitH264NAL(data) {
		if len(n) == 0 {
			continue
		}
		switch typ := n[0] & 0x1f; typ {
		case 1, 2, 3, 4, 5:
			vcl = true
			if typ == 5 {
				idr = true
			}
		case 7:
			if len(n) < 4 || (n[1] != 66 && n[1] != 77) {
				return fmt.Errorf("%w: H.264 SPS is not Baseline/Main profile_idc=66/77", ErrUnsupported)
			}
			sps = true
		case 8:
			pps = true
		}
	}
	if !vcl {
		return fmt.Errorf("%w: encoder returned no H.264 VCL NAL", ErrUnsupported)
	}
	if idr && (!sps || !pps) {
		return fmt.Errorf("%w: IDR access unit missing SPS/PPS", ErrUnsupported)
	}
	return nil
}

// splitH264NAL 按 Annex-B 起始码切分 NAL，去除起始码和尾部零填充。
func splitH264NAL(data []byte) [][]byte {
	var out [][]byte
	start := -1
	for i := 0; i+2 < len(data); {
		sc := 0
		if data[i] == 0 && data[i+1] == 0 && data[i+2] == 1 {
			sc = 3
		} else if i+3 < len(data) && data[i] == 0 && data[i+1] == 0 && data[i+2] == 0 && data[i+3] == 1 {
			sc = 4
		}
		if sc == 0 {
			i++
			continue
		}
		if start >= 0 {
			end := i
			for end > start && data[end-1] == 0 {
				end--
			}
			if end > start {
				out = append(out, data[start:end])
			}
		}
		start = i + sc
		i = start
	}
	if start >= 0 && start < len(data) {
		end := len(data)
		for end > start && data[end-1] == 0 {
			end--
		}
		if end > start {
			out = append(out, data[start:end])
		}
	}
	return out
}
