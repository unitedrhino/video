//go:build linux && (amd64 || arm64)

// 文件说明：验证 VA-API NV12 解码帧转换为紧凑 YCbCr420 的平面布局。

package vaapi

import (
	"testing"

	"github.com/unitedrhino/video/h265/vaapi/internal/hwva"
)

// TestNV12ToYCbCr 验证 NV12 的 Y 平面与 UV 交错平面按尺寸和步长复制正确。
func TestNV12ToYCbCr(t *testing.T) {
	frame := &hwva.Frame{
		Width:  3,
		Height: 2,
		Format: hwva.NV12,
		Planes: [][]byte{
			{10, 20, 30, 40, 50, 60, 70, 80},
			{100, 110, 120, 130, 140, 150, 160, 170},
		},
		Strides: []int{4, 4},
	}
	img, err := nv12ToYCbCr(frame)
	if err != nil {
		t.Fatalf("转换 NV12 失败: %v", err)
	}
	if img.Rect.Dx() != 3 || img.Rect.Dy() != 2 || img.YStride != 3 || img.CStride != 2 {
		t.Fatalf("尺寸/strides=%dx%d y=%d c=%d", img.Rect.Dx(), img.Rect.Dy(), img.YStride, img.CStride)
	}
	wantY := []byte{10, 20, 30, 50, 60, 70}
	for i := range wantY {
		if img.Y[i] != wantY[i] {
			t.Fatalf("Y[%d]=%d 期望 %d", i, img.Y[i], wantY[i])
		}
	}
	if img.Cb[0] != 100 || img.Cr[0] != 110 || img.Cb[1] != 120 || img.Cr[1] != 130 {
		t.Fatalf("色度采样错误 cb=%v cr=%v", img.Cb, img.Cr)
	}
}
