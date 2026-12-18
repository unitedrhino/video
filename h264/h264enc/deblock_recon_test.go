package h264enc

// deblock_recon_test.go 去块滤波标准时序回归测试:
//
// 修复前编码器在每宏块写码流后立即滤波 enc.dec,后续宏块的帧内预测读取了
// 被滤波修改的邻块像素,与标准解码器(整帧重构后按光栅序滤波)不一致,
// 导致编码器本地参考与解码端参考逐帧漂移(P 帧误差累积,参考漂移)。
// 修复后:编码期仅记录每宏块滤波参数,帧尾 deblockPicture 重放。
//
// 本文件验证:
//  1. TestDeblockReconMatchesDecoder——开启去块编码 I/P 序列,enc.dec
//     (滤波后的重建参考)与 h264dec 逐像素一致;同时对照关闭去块路径;
//  2. TestDeblockOffBitExactUnchanged——关闭去块时输出码流与固定 SHA 一致
//     (默认路径零行为变化);
//  3. TestDeblockParallelSlicesRecon——并行 slice(2/4)开启去块时同样满足
//     编码器重建 == 解码器输出。
//
// h264dec 与 h264enc 无循环导入(h264dec 不依赖 h264enc),可直接引用。

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/unitedrhino/video/h264/h264dec"
)

// encodeDecodeWithDeblock 编码 frames 帧测试序列并解码,返回:
//   - encAUs: 每帧 Annex-B 码流;
//   - decFrames: 解码器输出帧(16 对齐平面,YUV 连续);
//   - encRecon: 编码器最终重建参考帧(YUV420 紧凑平面)。
func encodeDecodeWithDeblock(t *testing.T, width, height, frames, sliceCount int, deblock bool) ([][]byte, [][]byte, []byte) {
	t.Helper()
	enc, err := NewEncoder(CreateParam{
		Width: width, Height: height, GOP: 6, SliceCount: sliceCount, ConstInputFlag: 1,
	})
	if err != nil {
		t.Fatalf("创建编码器失败: %v", err)
	}
	var aus [][]byte
	for f := 0; f < frames; f++ {
		frame := parallelTestFrame(width, height, f)
		au, err := enc.EncodeFrame(RunParam{
			EncodeSpeed: 5, QPMin: 24, QPMax: 24, Deblock: deblock,
		}, frame)
		if err != nil {
			t.Fatalf("编码第 %d 帧失败: %v", f, err)
		}
		aus = append(aus, append([]byte(nil), au...))
	}
	// 取编码器最终重建参考(参考缓冲 = 最后一帧的 dec,已在 pixCopyReconPicToRef 交换)
	var recon []byte
	w16 := (width + 15) &^ 15
	h16 := (height + 15) &^ 15
	origin := planeOrigin(&enc.enc.ref, 0)
	for row := 0; row < h16; row++ {
		start := origin + row*enc.enc.ref.Stride[0]
		recon = append(recon, enc.enc.ref.Yuv[0][start:start+w16]...)
	}
	for c := 1; c < 3; c++ {
		originC := planeOrigin(&enc.enc.ref, c)
		for row := 0; row < h16/2; row++ {
			start := originC + row*enc.enc.ref.Stride[c]
			recon = append(recon, enc.enc.ref.Yuv[c][start:start+w16/2]...)
		}
	}

	// h264dec 解码(参考仓库内测试用法,过滤 AUD/SEI 等非 VCL NAL 由解码器内部处理)
	var st h264dec.StorageT
	if h264dec.H264bsdInit(&st, 0) != h264dec.HANTRO_OK {
		t.Fatal("h264dec 初始化失败")
	}
	var decFrames [][]byte
	var all []byte
	for _, au := range aus {
		all = append(all, au...)
	}
	pos := 0
	for pos < len(all) {
		status, consumed := h264dec.H264bsdDecodeInternal(&st, all[pos:], uint32(len(decFrames)))
		if status == h264dec.H264BSD_PIC_RDY {
			w := int(st.ActiveSps.PicWidthInMbs) * 16
			h := int(st.ActiveSps.PicHeightInMbs) * 16
			decFrames = append(decFrames, append([]byte(nil), st.CurrImage[0].Data[:w*h*3/2]...))
			if consumed == 0 {
				continue
			}
		} else if status == h264dec.H264BSD_ERROR || status == h264dec.H264BSD_PARAM_SET_ERROR {
			t.Fatalf("h264dec 解码失败: status=%d pos=%d", status, pos)
		}
		if consumed == 0 {
			continue
		}
		pos += int(consumed)
	}
	return aus, decFrames, recon
}

// compareReconToDecoder 逐像素比较编码器重建参考与解码输出。
// 编码器参考缓冲按帧交换,最后一帧的 dec == ref,与解码器最后一帧对应。
func compareReconToDecoder(t *testing.T, label string, decFrames [][]byte, recon []byte, w16, h16 int) {
	t.Helper()
	if len(decFrames) == 0 {
		t.Fatal("解码器无输出帧")
	}
	last := decFrames[len(decFrames)-1]
	want := make([]byte, 0, w16*h16*3/2)
	want = append(want, last[:w16*h16]...)
	want = append(want, last[w16*h16:w16*h16+w16*h16/4]...)
	want = append(want, last[w16*h16+w16*h16/4:]...)
	if !bytes.Equal(recon, want) {
		// 定位第一个差异像素并统计差异总数
		diff, first := 0, -1
		minLen := min(len(recon), len(want))
		for i := 0; i < minLen; i++ {
			if recon[i] != want[i] {
				diff++
				if first < 0 {
					first = i
				}
			}
		}
		if len(recon) != len(want) {
			t.Fatalf("[%s] 重建缓冲长度不一致: enc=%d dec=%d", label, len(recon), len(want))
		}
		t.Fatalf("[%s] 编码器重建与解码输出不一致: 首个差异偏移=%d 差异像素=%d/%d",
			label, first, diff, minLen)
	}
}

// TestDeblockReconMatchesDecoder 开启去块时编码器本地重建必须与解码器输出逐像素一致。
// GOP=6 的 I/P 序列覆盖:P 帧帧内模式、帧间预测、intra 边界读取被滤波邻块等路径。
func TestDeblockReconMatchesDecoder(t *testing.T) {
	cases := []struct {
		name          string
		width, height int
		sliceCount    int
		frames        int
	}{
		{"single-64x48", 64, 48, 1, 8},
		{"single-96x64", 96, 64, 1, 8},
		{"parallel2-64x64", 64, 64, 2, 8},
		{"parallel4-64x64", 64, 64, 4, 8},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			w16 := (tc.width + 15) &^ 15
			h16 := (tc.height + 15) &^ 15
			_, decFrames, recon := encodeDecodeWithDeblock(t, tc.width, tc.height, tc.frames, tc.sliceCount, true)
			compareReconToDecoder(t, tc.name, decFrames, recon, w16, h16)
		})
	}
}

// TestDeblockOffReconMatchesDecoder 关闭去块(默认路径)同样校验回环一致,
// 保证测试框架本身对两种路径都有效。
func TestDeblockOffReconMatchesDecoder(t *testing.T) {
	w16, h16 := 64, 48
	_, decFrames, recon := encodeDecodeWithDeblock(t, w16, h16, 8, 1, false)
	compareReconToDecoder(t, "deblock-off", decFrames, recon, w16, h16)
}

// TestDeblockOffBitExactUnchanged 关闭去块(速度档 8)时码流必须与修复前一致。
// 期望 SHA 取自修复前 HEAD(4837ffc)在相同输入下的输出,
// 保证标准时序修复对默认路径零行为变化。
func TestDeblockOffBitExactUnchanged(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		width, height, frames int
		wantSHA               string
	}{
		{"speed8-64x48", 64, 48, 8, "cc718091a67d210b9361b0f4b2b7c7408434336d3772532d16bdcbef475a16ae"},
		{"speed8-96x64", 96, 64, 8, "363a8e5b5147465817b8276b0b97b6f322dd4cb53491b3ad2686481de96363af"},
	} {
		enc, err := NewEncoder(CreateParam{Width: tc.width, Height: tc.height, GOP: 6, ConstInputFlag: 1})
		if err != nil {
			t.Fatal(err)
		}
		var stream []byte
		for f := 0; f < tc.frames; f++ {
			au, err := enc.EncodeFrame(RunParam{EncodeSpeed: 8, QPMin: 24, QPMax: 24}, parallelTestFrame(tc.width, tc.height, f))
			if err != nil {
				t.Fatal(err)
			}
			stream = append(stream, au...)
		}
		sum := sha256.Sum256(stream)
		if got := hex.EncodeToString(sum[:]); got != tc.wantSHA {
			t.Fatalf("[%s] 关闭去块码流 SHA 变化: got=%s want=%s(默认路径必须零变化;有意修改时须更新基准并说明)", tc.name, got, tc.wantSHA)
		}
	}
}
