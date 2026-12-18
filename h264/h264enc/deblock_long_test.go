package h264enc

import (
	"bytes"
	"testing"

	"github.com/unitedrhino/video/h264/h264dec"
)

// TestDeblockReconLongSequence 开去块编码 300 帧(GOP60)小分辨率序列,
// 验证 h264dec 全序列解码无误且最后一帧编码器重建与解码输出逐像素一致。
func TestDeblockReconLongSequence(t *testing.T) {
	width, height, frames := 64, 48, 300
	enc, err := NewEncoder(CreateParam{Width: width, Height: height, GOP: 60, ConstInputFlag: 1})
	if err != nil {
		t.Fatal(err)
	}
	var all []byte
	for f := 0; f < frames; f++ {
		au, err := enc.EncodeFrame(RunParam{EncodeSpeed: 5, QPMin: 24, QPMax: 24, Deblock: true}, parallelTestFrame(width, height, f))
		if err != nil {
			t.Fatalf("第 %d 帧: %v", f, err)
		}
		all = append(all, au...)
	}
	var st h264dec.StorageT
	if h264dec.H264bsdInit(&st, 0) != h264dec.HANTRO_OK {
		t.Fatal("init")
	}
	var decFrames [][]byte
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
			t.Fatalf("解码失败 status=%d pos=%d", status, pos)
		}
		if consumed == 0 {
			continue
		}
		pos += int(consumed)
	}
	if len(decFrames) != frames {
		t.Fatalf("解码帧数 %d != %d", len(decFrames), frames)
	}
	// 编码器参考缓冲与最后一帧解码输出比对
	w16, h16 := width, height
	recon := make([]byte, 0, w16*h16*3/2)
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
	last := decFrames[len(decFrames)-1]
	if !bytes.Equal(recon, last) {
		diff := 0
		for i := range recon {
			if recon[i] != last[i] {
				diff++
			}
		}
		t.Fatalf("300 帧后编码器重建与解码不一致: %d 像素", diff)
	}
}
