//go:build linux && !android

// 本文件裁剪自 github.com/shibukawa/hwmediacodec v0.6.0（Apache-2.0，详见 h265/vaapi/NOTICE.md），
// import 路径已重写为本模块 internal/hwva 下；相对路径 hwva_test.go。
// hwva_test.go 验证 hwva 包在无 libva/无渲染节点环境下的行为：Probe、
// NewDecoder、NewEncoder 必须返回明确错误或空能力列表，不得 panic。
package hwva

import (
	"context"
	"errors"
	"testing"
)

// TestProbeNoPanic 无显示环境 Probe 应返回空能力或明确错误。
func TestProbeNoPanic(t *testing.T) {
	caps, err := Probe(context.Background())
	if err != nil && !errors.Is(err, ErrUnsupported) {
		t.Fatalf("Probe 返回非预期错误: %v", err)
	}
	t.Logf("Probe: caps=%d err=%v", len(caps), err)
}

// TestNewDecoderNoPanic 无 libva 环境 NewDecoder 应返回 ErrUnsupported 类错误而非 panic。
func TestNewDecoderNoPanic(t *testing.T) {
	for _, c := range []Codec{H264, HEVC} {
		d, err := NewDecoder(context.Background(), c)
		if err == nil {
			t.Logf("环境具备 %s 解码能力，跳过错误断言", c)
			continue
		}
		if !errors.Is(err, ErrUnsupported) {
			t.Fatalf("NewDecoder(%s) 返回非预期错误: %v", c, err)
		}
		if d != nil {
			d.Close()
		}
	}
}

// TestNewEncoderNoPanic 无 libva 环境 NewEncoder 应返回 ErrUnsupported 类错误而非 panic。
func TestNewEncoderNoPanic(t *testing.T) {
	for _, c := range []Codec{H264, HEVC} {
		e, err := NewEncoder(context.Background(), c, 1920, 1080, WithQuality(0.6), WithFrameRate(30))
		if err == nil {
			t.Logf("环境具备 %s 编码能力，跳过错误断言", c)
			continue
		}
		if !errors.Is(err, ErrUnsupported) {
			t.Fatalf("NewEncoder(%s) 返回非预期错误: %v", c, err)
		}
		if e != nil {
			e.Close()
		}
	}
}
