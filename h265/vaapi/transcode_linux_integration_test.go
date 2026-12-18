//go:build linux && (amd64 || arm64)

// 文件说明：在授权的 VA-API 设备上以真实 HEVC 文件执行有限帧数硬件转码并保存 H.264 结果。
// 默认跳过；设置 VAAPI_TRANSCODE=1 及 VAAPI_INPUT/VAAPI_OUTPUT 后在带 /dev/dri 的容器/主机运行。
package vaapi

import (
	"bytes"
	"fmt"
	"os"
	"strconv"
	"testing"

	"github.com/unitedrhino/video/h265/hevc"
	"github.com/unitedrhino/video/h265/transcode"
)

// TestTranscodeHardwareIntegration 验证真实 HEVC→H.264 硬件链路、帧身份和帧数。
func TestTranscodeHardwareIntegration(t *testing.T) {
	if os.Getenv("VAAPI_TRANSCODE") != "1" {
		t.Skip("set VAAPI_TRANSCODE=1 on the authorized VA-API device")
	}
	inputPath := os.Getenv("VAAPI_INPUT")
	outputPath := os.Getenv("VAAPI_OUTPUT")
	if inputPath == "" || outputPath == "" {
		t.Fatal("VAAPI_INPUT and VAAPI_OUTPUT are required")
	}
	limit := 300
	if raw := os.Getenv("VAAPI_LIMIT"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			t.Fatalf("invalid VAAPI_LIMIT %q", raw)
		}
		limit = n
	}
	data, err := os.ReadFile(inputPath)
	if err != nil {
		t.Fatal(err)
	}
	nals := hevc.SplitAnnexB(data)
	selected, err := NewAuto(transcode.Options{GOP: 60, QP: 27}, 1920, 1080)
	if err != nil {
		t.Fatal(err)
	}
	defer selected.Discard()
	backend, ok := selected.Stream.(*Transcoder)
	if !ok {
		t.Fatalf("NewAuto fell back to software: %v", selected.FallbackReason)
	}
	var output bytes.Buffer
	var fed, produced int
	var au []hevc.NALUnit
	hasVCL := false
	feed := func() error {
		if len(au) == 0 {
			return nil
		}
		fed++
		meta := fed
		for i := range au {
			if au[i].Type.IsVCL() {
				au[i].Opaque = &meta
				break
			}
		}
		out, feedErr := backend.FeedAU(au, uint64(fed))
		au = nil
		hasVCL = false
		for _, item := range out {
			stamp, ok := item.Meta.(*int)
			if !ok || stamp == nil || *stamp < 1 || *stamp > fed {
				return fmt.Errorf("invalid output identity %#v after input %d", item.Meta, fed)
			}
			if item.Tag != uint64(*stamp) {
				return fmt.Errorf("tag/meta mismatch tag=%d meta=%d", item.Tag, *stamp)
			}
			produced++
			output.Write(item.Data)
		}
		return feedErr
	}
	for _, nal := range nals {
		if nal.Type == hevc.NALAUD && len(au) > 0 {
			if err := feed(); err != nil {
				t.Fatalf("FeedAU %d: %v", fed, err)
			}
		}
		if nal.Type.IsVCL() && hasVCL {
			if err := feed(); err != nil {
				t.Fatalf("FeedAU %d: %v", fed, err)
			}
			if fed >= limit {
				au = nil
				hasVCL = false
				break
			}
		}
		au = append(au, nal)
		if nal.Type.IsVCL() {
			hasVCL = true
		}
	}
	if fed < limit && len(au) > 0 {
		if err := feed(); err != nil {
			t.Fatalf("final FeedAU %d: %v", fed, err)
		}
	}
	for _, item := range backend.FlushTagged() {
		stamp, ok := item.Meta.(*int)
		if !ok || stamp == nil || *stamp < 1 || *stamp > fed {
			t.Fatalf("invalid flushed identity %#v", item.Meta)
		}
		produced++
		output.Write(item.Data)
	}
	if err := backend.Err(); err != nil {
		t.Fatalf("transcode error: %v", err)
	}
	if fed < limit {
		t.Fatalf("input only contains %d access units, want %d", fed, limit)
	}
	if produced != fed {
		t.Fatalf("produced %d frames, fed %d", produced, fed)
	}
	if err := os.WriteFile(outputPath, output.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	t.Logf("input_aus=%d output_frames=%d output_bytes=%d", fed, produced, output.Len())
}
