//go:build linux && arm64

// 文件说明：在授权的 RK3576 设备上对真实 HEVC 文件执行有限帧数的 MPP 转码并保存 H.264 结果。
package rkmpp

import (
	"bytes"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"testing"
	"unsafe"

	"github.com/unitedrhino/video/h265/hevc"
	"github.com/unitedrhino/video/h265/transcode"
)

// TestEncoderSyntheticIntegration 用合成的 NV12 图像验证硬件编码器，设置 RKMPP_ENCODER 后执行。
func TestEncoderSyntheticIntegration(t *testing.T) {
	if os.Getenv("RKMPP_ENCODER") != "1" {
		t.Skip("set RKMPP_ENCODER=1 on the authorized RK3576 device")
	}
	b := newBackend(Options{Width: 1920, Height: 1080, GOP: 60, QP: 28}).(*nativeBackend)
	if err := b.load(); err != nil {
		t.Fatal(err)
	}
	if err := b.openEncoder(); err != nil {
		t.Fatal(err)
	}
	defer b.discard()
	var group uintptr
	if r := b.getBufferGroup(&group, mppBufferDRMCachable); r != mppOK {
		t.Fatalf("frame group: %d", r)
	}
	defer b.sym.bufferGroupPut(group)
	var buf uintptr
	if r := b.getBuffer(group, &buf, 1984*1088*3/2); r != mppOK {
		t.Fatalf("frame buffer: %d", r)
	}
	ptr := b.bufferPointer(buf)
	if ptr == nil {
		t.Fatal("frame buffer is not CPU mapped")
	}
	clear(unsafe.Slice(ptr, 1984*1088*3/2))
	for i := int64(1); i <= 3; i++ {
		var frame uintptr
		if r := b.sym.frameInit(&frame); r != mppOK {
			t.Fatal(r)
		}
		b.sym.frameSetWidth(frame, 1920)
		b.sym.frameSetHeight(frame, 1080)
		b.sym.frameSetHStride(frame, 1984)
		b.sym.frameSetVStride(frame, 1088)
		b.sym.frameSetFormat(frame, mppPixelNV12)
		b.sym.frameSetPTS(frame, i)
		b.sym.frameSetBuffer(frame, buf)
		b.encFrames[i] = frame
		if err := b.submitEncoderFrame(i); err != nil {
			t.Fatalf("encode put: %v", err)
		}
		var packet uintptr
		r := b.encAPI.encodeGet(b.enc, &packet)
		if r < mppOK || packet == 0 {
			t.Fatalf("encode get: %d packet=%d", r, packet)
		}
		t.Logf("packet=%d length=%d", i, b.sym.packetLength(packet))
		_ = b.sym.packetDeinit(&packet)
	}
	_ = b.putBuffer(buf)
}

// TestTranscoderFileIntegration 用单 slice 的 1080p 文件验证自动选择与硬件转码，回退软件也判失败。
func TestTranscoderFileIntegration(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	inputPath := os.Getenv("RKMPP_INPUT")
	outputPath := os.Getenv("RKMPP_OUTPUT")
	if inputPath == "" || outputPath == "" {
		t.Skip("set RKMPP_INPUT and RKMPP_OUTPUT on the authorized RK3576 device")
	}
	limit := 300
	if raw := os.Getenv("RKMPP_FRAMES"); raw != "" {
		var err error
		limit, err = strconv.Atoi(raw)
		if err != nil || limit <= 0 {
			t.Fatal("RKMPP_FRAMES must be a positive integer")
		}
	}
	data, err := os.ReadFile(inputPath)
	if err != nil {
		t.Fatal(err)
	}
	var sourcePTS []uint64
	if raw, err := os.ReadFile(inputPath + ".pts90k"); err == nil {
		for _, field := range bytes.Fields(raw) {
			value, err := strconv.ParseUint(string(field), 10, 64)
			if err != nil {
				t.Fatal(err)
			}
			sourcePTS = append(sourcePTS, value)
		}
	}
	nals := hevc.SplitAnnexB(data)
	selected, err := NewAuto(transcode.Options{GOP: 60, QP: 28}, 1920, 1080)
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
			}
		}
		tag := uint64(fed)
		if len(sourcePTS) >= fed {
			tag = sourcePTS[fed-1]
		}
		outs, err := backend.FeedAU(au, tag)
		for _, out := range outs {
			stamp, ok := out.Meta.(*int)
			if !ok || stamp == nil || *stamp < 1 || *stamp > fed {
				return fmt.Errorf("invalid output identity %#v after input %d", out.Meta, fed)
			}
			produced++
			output.Write(out.Data)
		}
		au = nil
		hasVCL = false
		return err
	}
	for _, nal := range nals {
		if nal.Type.IsVCL() && hasVCL {
			if err := feed(); err != nil {
				t.Fatalf("FeedAU %d: %v", fed, err)
			}
			if fed >= limit {
				break
			}
		}
		au = append(au, nal)
		if nal.Type.IsVCL() {
			hasVCL = true
		}
	}
	// 文件恰好包含 limit 幅图片时，末尾没有下一个 VCL 触发提交。
	if fed < limit && hasVCL {
		if err := feed(); err != nil {
			t.Fatalf("final FeedAU %d: %v", fed, err)
		}
	}
	if fed < limit {
		t.Fatalf("input only contains %d single-slice access units, want %d", fed, limit)
	}
	for _, out := range backend.FlushTagged() {
		stamp, ok := out.Meta.(*int)
		if !ok || stamp == nil || *stamp < 1 || *stamp > fed {
			t.Fatalf("invalid flushed identity %#v", out.Meta)
		}
		produced++
		output.Write(out.Data)
	}
	if err := backend.Err(); err != nil {
		if native, ok := backend.impl.(*nativeBackend); ok {
			t.Logf("native state pending_inputs=%d identities=%d encoder_pending=%d encoder_frames=%d decoder_frames=%d decoded_frames=%d", len(native.pendingPackets), len(native.ids), len(native.encPending), len(native.encFrames), len(native.decFrames), native.frames)
		}
		t.Fatalf("transcode error: %v", err)
	}
	if produced != fed {
		t.Fatalf("produced %d frames, fed %d", produced, fed)
	}
	if err := os.WriteFile(outputPath, output.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	t.Logf("input_aus=%d output_frames=%d output_bytes=%d", fed, produced, output.Len())
}
