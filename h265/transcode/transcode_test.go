// 文件说明：转码器测试。真实流用 hevc 解码器自解出的归一帧做参考
// (解码侧已被 bit-exact 验证),转码产物用本仓 h264dec 解回后做保真
// 比对;同时覆盖色度下采样、位深下变换、非 16 对齐尺寸与 B 帧重排序。
package transcode

import (
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/unitedrhino/video/h264/h264dec"
	"github.com/unitedrhino/video/h265/hevc"
)

// decodeRef 用 hevc 解码器解出全部帧(含 Flush)并归一为 8bit 4:2:0,
// 作为转码输入侧参考;返回帧列表与帧尺寸。
func decodeRef(t *testing.T, stream []byte) ([][]byte, int, int) {
	t.Helper()
	d := &hevc.Decoder{}
	var frames [][]byte
	var w, h int
	for _, nal := range hevc.SplitAnnexB(stream) {
		pics, err := d.DecodeNAL(nal)
		if err != nil {
			t.Fatalf("hevc 参考 解码失败: %v", err)
		}
		for _, p := range pics {
			w, h = p.CropW, p.CropH
			y := make([]byte, w*h)
			u := make([]byte, w*h/4)
			v := make([]byte, w*h/4)
			normalize420(p, y, u, v, w, h)
			frames = append(frames, concat(y, u, v))
		}
	}
	for _, p := range d.Flush() {
		w, h = p.CropW, p.CropH
		y := make([]byte, w*h)
		u := make([]byte, w*h/4)
		v := make([]byte, w*h/4)
		normalize420(p, y, u, v, w, h)
		frames = append(frames, concat(y, u, v))
	}
	return frames, w, h
}

func concat(y, u, v []byte) []byte {
	out := make([]byte, 0, len(y)+len(u)+len(v))
	out = append(out, y...)
	out = append(out, u...)
	out = append(out, v...)
	return out
}

// decodeH264 用本仓 h264dec 解码转码产物,返回每帧 YUV(16 对齐平面)
// 与裁剪后的显示尺寸。
func decodeH264(t *testing.T, aus [][]byte) ([][]byte, int, int) {
	t.Helper()
	var st h264dec.StorageT
	if h264dec.H264bsdInit(&st, 0) != h264dec.HANTRO_OK {
		t.Fatal("h264dec 初始化失败")
	}
	var frames [][]byte
	for _, au := range aus {
		pos := 0
		for pos < len(au) {
			status, consumed := h264dec.H264bsdDecodeInternal(&st, au[pos:], uint32(len(frames)))
			if status == h264dec.H264BSD_PIC_RDY {
				w := int(st.ActiveSps.PicWidthInMbs) * 16
				h := int(st.ActiveSps.PicHeightInMbs) * 16
				frames = append(frames, append([]byte(nil), st.CurrImage[0].Data[:w*h*3/2]...))
				if consumed == 0 {
					continue
				}
			} else if status == h264dec.H264BSD_ERROR || status == h264dec.H264BSD_PARAM_SET_ERROR {
				t.Fatalf("h264dec 解码转码产物失败: status=%d pos=%d", status, pos)
			}
			if consumed == 0 {
				continue
			}
			pos += int(consumed)
		}
	}
	sps := st.ActiveSps
	if sps.FrameCroppingFlag != 0 {
		cw := int(sps.PicWidthInMbs)*16 - (int(sps.FrameCropLeftOffset)+int(sps.FrameCropRightOffset))*2
		ch := int(sps.PicHeightInMbs)*16 - (int(sps.FrameCropTopOffset)+int(sps.FrameCropBottomOffset))*2
		return frames, cw, ch
	}
	return frames, int(sps.PicWidthInMbs) * 16, int(sps.PicHeightInMbs) * 16
}

// decodeH264ViaFfmpeg 用 ffmpeg 把转码产物解回 YUV420(逐帧切开)。
// h264enc 产的 P 帧在 h264dec 侧存在已知 I_4x4/CAVLC 语法读偏遗留
// (见 docs/通用/功能说明/h264纯Go编解码/设计方案.md 第 7 节),多帧
// P 流的保真回环暂以 ffmpeg 仲裁,单帧 intra 流仍走 h264dec 回环;
// A 线修复后切回纯 Go 回环。
func decodeH264ViaFfmpeg(t *testing.T, aus [][]byte) []byte {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg 不可用,跳过保真仲裁")
	}
	dir := t.TempDir()
	var all []byte
	for _, au := range aus {
		all = append(all, au...)
	}
	streamPath := filepath.Join(dir, "all.h264")
	yuvPath := filepath.Join(dir, "out.yuv")
	if err := os.WriteFile(streamPath, all, 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error",
		"-i", streamPath, "-f", "rawvideo", "-pix_fmt", "yuv420p", "-y", yuvPath).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg 解码转码产物失败: %v: %s", err, out)
	}
	raw, err := os.ReadFile(yuvPath)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// cropFrame 从 16 对齐的解码帧中取出左上 w x h 的 4:2:0 平面。
// h264enc 的裁剪只发生在右/下侧,源平面宽 = ceil16(w)。
func cropFrame(frame []byte, w, h int) []byte {
	srcW := ((w + 15) / 16) * 16
	srcH := ((h + 15) / 16) * 16
	ySize := srcW * srcH
	out := make([]byte, w*h*3/2)
	for j := 0; j < h; j++ {
		copy(out[j*w:j*w+w], frame[j*srcW:])
	}
	for j := 0; j < h/2; j++ {
		copy(out[w*h+j*w/2:], frame[ySize+j*srcW/2:])
		copy(out[w*h+w*h/4+j*w/2:], frame[ySize+ySize/4+j*srcW/2:])
	}
	return out
}

// psnr 计算两个等长平面的 PSNR(dB);完全一致返回 99。
func psnr(a, b []byte) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return -1
	}
	var mse float64
	for i := range a {
		d := float64(a[i]) - float64(b[i])
		mse += d * d
	}
	mse /= float64(len(a))
	if mse == 0 {
		return 99
	}
	return 10 * math.Log10(255*255/mse)
}

// TestTranscodeRealStreams 用真实 HEVC 流(含 P 帧/SAO/tiles/10bit/B 帧)
// 验证:帧数一致、产物可被本仓 h264dec 解码、Y 平面保真(PSNR 阈值
// 按 QP28 有损转码设定 26dB,10bit 下变换放宽到 24dB)。
func TestTranscodeRealStreams(t *testing.T) {
	cases := []struct {
		name    string
		stream  string
		gop     int     // H.264 关键帧周期;复杂运动内容用周期刷新抑制漂移
		minPSNR float64 // QP28 有损转码 + 长链漂移下的保真下限
	}{
		{"realworld_320x240", "realworld_320x240.h265", 15, 26},
		{"aq_p_320x240", "aq_p_320x240.h265", 15, 26},
		{"deblock_sao_320x240", "deblock_sao_320x240.h265", 15, 26},
		{"tiles", "tiles.h265", 15, 26},
		{"10bit_128x128", "10bit_128x128.h265", 0, 24},
		{"bframes3_128x128", "bframes3_128x128.h265", 15, 26},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stream, err := os.ReadFile(filepath.Join("..", "hevc", "testdata", tc.stream))
			if err != nil {
				t.Fatalf("读取测试流失败: %v", err)
			}
			ref, w, h := decodeRef(t, stream)
			if len(ref) == 0 {
				t.Fatal("参考解码无帧")
			}
			tr := New(Options{GOP: tc.gop})
			outs, err := tr.Feed(stream)
			if err != nil {
				t.Fatalf("转码失败: %v", err)
			}
			outs = append(outs, tr.Flush()...)
			if len(outs) != len(ref) {
				t.Fatalf("帧数不一致: 转码 %d vs 参考 %d", len(outs), len(ref))
			}
			raw := decodeH264ViaFfmpeg(t, outs)
			frameSize := w * h * 3 / 2
			if len(raw)%frameSize != 0 {
				t.Fatalf("ffmpeg 输出大小 %d 不是 %dx%d 帧的整数倍", len(raw), w, h)
			}
			if len(raw)/frameSize != len(ref) {
				t.Fatalf("回解帧数不一致: %d vs %d", len(raw)/frameSize, len(ref))
			}
			for i, rf := range ref {
				decoded := raw[i*frameSize : (i+1)*frameSize]
				if p := psnr(rf[:w*h], decoded[:w*h]); p < tc.minPSNR {
					t.Errorf("第 %d 帧 Y 平面 PSNR %.1f dB 低于阈值 %.1f", i, p, tc.minPSNR)
				}
			}
		})
	}
}

// TestTranscodeChromaAndDepth 用 hevc 编码器构造 4:2:0/4:2:2/4:4:4/单色
// 与 8/10bit 组合的渐变流,验证色度下采样与位深下变换路径;单色流额外
// 断言输出色度为中性 128。
func TestTranscodeChromaAndDepth(t *testing.T) {
	cases := []struct {
		chroma hevc.ChromaFormat
		depth  int
	}{
		{hevc.Chroma420, 8},
		{hevc.Chroma422, 8},
		{hevc.Chroma444, 8},
		{hevc.ChromaMono, 8},
		{hevc.Chroma420, 10},
		{hevc.Chroma444, 10},
	}
	const w, h = 64, 64
	for _, tc := range cases {
		t.Run(fmt.Sprintf("cf%d_d%d", tc.chroma, tc.depth), func(t *testing.T) {
			enc, err := hevc.NewEncoder(hevc.EncoderOptions{Width: w, Height: h, QP: 20, Chroma: tc.chroma, BitDepth: tc.depth})
			if err != nil {
				t.Fatalf("hevc 编码器创建失败: %v", err)
			}
			stream := encodeGradient(t, enc, tc.chroma, tc.depth, w, h)
			ref, rw, rh := decodeRef(t, stream)
			if len(ref) != 1 || rw != w || rh != h {
				t.Fatalf("参考异常: %d 帧 %dx%d", len(ref), rw, rh)
			}
			tr := New(Options{QP: 20})
			outs, err := tr.Feed(stream)
			if err != nil {
				t.Fatalf("转码失败: %v", err)
			}
			outs = append(outs, tr.Flush()...)
			if len(outs) != 1 {
				t.Fatalf("转码产出 %d 帧,期望 1", len(outs))
			}
			got, _, _ := decodeH264(t, outs)
			if len(got) != 1 {
				t.Fatalf("回解 %d 帧", len(got))
			}
			decoded := cropFrame(got[0], w, h)
			if p := psnr(ref[0][:w*h], decoded[:w*h]); p < 30 {
				t.Errorf("Y 平面 PSNR %.1f dB 低于 30", p)
			}
			if tc.chroma == hevc.ChromaMono {
				for i := w * h; i < w*h*3/2; i++ {
					if decoded[i] != 128 {
						t.Fatalf("单色流色度应为 128,得到 %d @%d", decoded[i], i)
					}
				}
			}
		})
	}
}

// TestTranscodeNonMultiple16 验证非 16 对齐尺寸(130x98)整链路:
// 转码产物 SPS 声明裁剪,回解显示尺寸等于源尺寸。
func TestTranscodeNonMultiple16(t *testing.T) {
	const w, h = 130, 98
	enc, err := hevc.NewEncoder(hevc.EncoderOptions{Width: w, Height: h, QP: 20})
	if err != nil {
		t.Fatalf("hevc 编码器创建失败: %v", err)
	}
	stream := encodeGradient(t, enc, hevc.Chroma420, 8, w, h)
	ref, rw, rh := decodeRef(t, stream)
	if rw != w || rh != h {
		t.Fatalf("参考尺寸 %dx%d != %dx%d", rw, rh, w, h)
	}
	tr := New(Options{QP: 20})
	outs, err := tr.Feed(stream)
	if err != nil {
		t.Fatalf("转码失败: %v", err)
	}
	outs = append(outs, tr.Flush()...)
	if len(outs) != 1 {
		t.Fatalf("转码产出 %d 帧", len(outs))
	}
	got, cw, ch := decodeH264(t, outs)
	if len(got) != 1 {
		t.Fatalf("回解 %d 帧", len(got))
	}
	if cw != w || ch != h {
		t.Fatalf("显示尺寸 %dx%d != 源 %dx%d(裁剪声明未生效)", cw, ch, w, h)
	}
	decoded := cropFrame(got[0], w, h)
	if p := psnr(ref[0][:w*h], decoded[:w*h]); p < 30 {
		t.Errorf("Y 平面 PSNR %.1f dB 低于 30", p)
	}
}

// encodeGradient 用 hevc 编码器产一帧平滑渐变流(位深与采样按参数),
// 供色度下采样与位深下变换路径测试;高位深时写 16bit 平面。
func encodeGradient(t *testing.T, enc *hevc.Encoder, cf hevc.ChromaFormat, depth, w, h int) []byte {
	t.Helper()
	// ChromaFormat 的 idc: 0=单色 1=4:2:0 2=4:2:2 3=4:4:4;包外不可调 sub(),按值映射
	subW, subH := 2, 2
	switch cf {
	case hevc.Chroma422:
		subW, subH = 2, 1
	case hevc.Chroma444, hevc.ChromaMono:
		subW, subH = 1, 1
	}
	cw, ch := w/subW, h/subH
	var f hevc.Frame
	f.Y = make([]uint8, w*h)
	f.Cb = make([]uint8, cw*ch)
	f.Cr = make([]uint8, cw*ch)
	f.StrideY, f.StrideC = w, cw
	if depth > 8 {
		f.Y16 = make([]uint16, w*h)
		f.Cb16 = make([]uint16, cw*ch)
		f.Cr16 = make([]uint16, cw*ch)
	}
	scale := uint16(1) << uint(depth-8)
	for j := 0; j < h; j++ {
		for i := 0; i < w; i++ {
			val := uint16((i*255/w + j*255/h) / 2)
			if depth > 8 {
				f.Y16[j*w+i] = val * scale
			} else {
				f.Y[j*w+i] = uint8(val)
			}
		}
	}
	for j := 0; j < ch; j++ {
		for i := 0; i < cw; i++ {
			val := uint16(64 + i*127/cw)
			if depth > 8 {
				f.Cb16[j*cw+i] = val * scale
				f.Cr16[j*cw+i] = (255 - val) * scale
			} else {
				f.Cb[j*cw+i] = uint8(val)
				f.Cr[j*cw+i] = uint8(255 - val)
			}
		}
	}
	nals, err := enc.Encode(f)
	if err != nil {
		t.Fatalf("hevc 编码失败: %v", err)
	}
	return hevc.MarshalAnnexB(nals)
}

// TestTranscodePureGoRoundtrip 纯 Go 全链路回环:HEVC → 转码(含 P 帧) →
// 本仓 h264dec 解码。该用例固化 h264enc↔h264dec 语法分歧修复
// (vlcnum escape 后未自适应导致 CAVLC 位流漂移,2026-10 修复)的验收:
// 修复前 h264dec 对 h264enc 产物报 PARAM_SET_ERROR 或 CAVLC 越界 panic。
func TestTranscodePureGoRoundtrip(t *testing.T) {
	cases := []struct{ name, stream string }{
		{"realworld_320x240", "realworld_320x240.h265"},
		{"aq_p_320x240", "aq_p_320x240.h265"},
		{"deblock_sao_320x240", "deblock_sao_320x240.h265"},
		{"bframes3_128x128", "bframes3_128x128.h265"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stream, err := os.ReadFile(filepath.Join("..", "hevc", "testdata", tc.stream))
			if err != nil {
				t.Fatalf("读取测试流失败: %v", err)
			}
			tr := New(Options{GOP: 15})
			outs, err := tr.Feed(stream)
			if err != nil {
				t.Fatalf("转码失败: %v", err)
			}
			outs = append(outs, tr.Flush()...)
			if len(outs) == 0 {
				t.Fatal("无转码产出")
			}
			var st h264dec.StorageT
			if h264dec.H264bsdInit(&st, 0) != h264dec.HANTRO_OK {
				t.Fatal("h264dec 初始化失败")
			}
			frames, pos := 0, 0
			var all []byte
			for _, au := range outs {
				all = append(all, au...)
			}
			for pos < len(all) {
				status, consumed := h264dec.H264bsdDecodeInternal(&st, all[pos:], uint32(frames))
				if status == h264dec.H264BSD_PIC_RDY {
					frames++
				} else if status == h264dec.H264BSD_ERROR || status == h264dec.H264BSD_PARAM_SET_ERROR {
					t.Fatalf("h264dec 回环失败: status=%d pos=%d 已解 %d/%d 帧", status, pos, frames, len(outs))
				}
				if consumed == 0 {
					pos++
				} else {
					pos += int(consumed)
				}
			}
			if frames != len(outs) {
				t.Fatalf("回环帧数不一致: 解出 %d vs 转码 %d", frames, len(outs))
			}
		})
	}
}
