// 文件说明：逐 NAL/逐 AU 的真实图片 Tag、B 帧缓存尾帧及旧接口兼容回归。
package transcode

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/unitedrhino/video/h265/hevc"
)

// TestTaggedMetadataJSONCompatibility 验证调用方元数据不改变共享类型的 JSON 字段，也不影响序列化。
func TestTaggedMetadataJSONCompatibility(t *testing.T) {
	metadata := func() {}
	for _, tc := range []struct {
		name  string
		value any
		field string
	}{
		{name: "nal", value: hevc.NALUnit{Opaque: metadata}, field: "Opaque"},
		{name: "picture", value: hevc.Picture{Opaque: metadata}, field: "Opaque"},
		{name: "tagged", value: TaggedAU{Meta: metadata}, field: "Meta"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal(tc.value)
			if err != nil {
				t.Fatalf("调用方元数据不应影响 JSON: %v", err)
			}
			if bytes.Contains(raw, []byte(`"`+tc.field+`"`)) {
				t.Fatalf("调用方元数据不应出现在 JSON 中: %s", raw)
			}
		})
	}
}

// TestTaggedBFramesAndFlush 验证重排后按图片自身 Tag 输出，且真正持有的 B 帧尾帧由 FlushTagged 排出。
func TestTaggedBFramesAndFlush(t *testing.T) {
	for _, tc := range []struct {
		name       string
		sliceCount int
	}{
		{name: "default_single_slice"},
		{name: "two_slices", sliceCount: 2},
		{name: "four_slices", sliceCount: 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Run("serial", func(t *testing.T) { checkTaggedBFramesAndFlush(t, false, tc.sliceCount) })
			t.Run("pipeline", func(t *testing.T) { checkTaggedBFramesAndFlush(t, true, tc.sliceCount) })
		})
	}
}

// checkTaggedBFramesAndFlush 用低分辨率真实 B 帧验证不同 slice 配置下同步与流水线输出及尾帧标签。
func checkTaggedBFramesAndFlush(t *testing.T, pipeline bool, sliceCount int) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "hevc", "testdata", "bframes3_128x128.h265"))
	if err != nil {
		t.Fatal(err)
	}
	ref := &hevc.Decoder{}
	tr := New(Options{GOP: 3, SliceCount: sliceCount})
	wantSliceCount := sliceCount
	if wantSliceCount < 2 {
		wantSliceCount = 1
	}
	var want, got []uint64
	tag := uint64(100)
	for _, nal := range hevc.SplitAnnexB(data) {
		if nal.Type.IsVCL() && len(nal.RBSP) > 0 && nal.RBSP[0]&128 != 0 {
			tag++
		}
		nal.Tag = tag
		pics, decodeErr := ref.DecodeNAL(nal)
		if decodeErr != nil {
			t.Fatal(decodeErr)
		}
		for _, p := range pics {
			want = append(want, p.Tag)
			p.Release()
		}
		// 首帧初始化缓冲后强制小图走流水线，同时覆盖 Flush 一次排出多幅不同 Tag 的图片。
		if pipeline && tr.enc != nil {
			tr.pipeline = true
		}
		out, feedErr := tr.FeedTagged(hevc.MarshalAnnexB([]hevc.NALUnit{nal}), tag)
		if feedErr != nil {
			t.Fatal(feedErr)
		}
		for _, au := range out {
			if len(au.Data) == 0 {
				t.Fatal("空输出")
			}
			if slices := countH264SliceNals(au.Data); slices != wantSliceCount {
				t.Fatalf("slice 数量错误: %d, 期望 %d", slices, wantSliceCount)
			}
			got = append(got, au.Tag)
		}
	}
	for _, p := range ref.Flush() {
		want = append(want, p.Tag)
		p.Release()
	}
	tail := tr.FlushTagged()
	if tr.Err() != nil {
		t.Fatal(tr.Err())
	}
	if len(tail) == 0 {
		t.Fatal("样本未实际覆盖 B 帧尾帧缓存")
	}
	for _, au := range tail {
		if slices := countH264SliceNals(au.Data); slices != wantSliceCount {
			t.Fatalf("Flush slice 数量错误: %d, 期望 %d", slices, wantSliceCount)
		}
		got = append(got, au.Tag)
	}
	if len(got) != len(want) {
		t.Fatalf("帧数不符: %d/%d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("显示帧 %d Tag错配: %d/%d", i, got[i], want[i])
		}
	}
	if len(tr.pendingOut) != 0 || tr.pipeDone != nil {
		t.Fatal("Flush后遗留元数据或后台编码")
	}
}

// countH264SliceNals 统计 Annex-B 访问单元中的 H.264 I/P slice NAL 数。
func countH264SliceNals(data []byte) int {
	count := 0
	for i := 0; i < len(data); {
		start := -1
		if i+4 <= len(data) && data[i] == 0 && data[i+1] == 0 && data[i+2] == 0 && data[i+3] == 1 {
			start = i + 4
		} else if i+3 <= len(data) && data[i] == 0 && data[i+1] == 0 && data[i+2] == 1 {
			start = i + 3
		}
		if start < 0 {
			i++
			continue
		}
		if start < len(data) {
			typ := data[start] & 0x1f
			if typ == 1 || typ == 5 {
				count++
			}
		}
		i = start
	}
	return count
}

// TestTaggedMultiplePicturesKeepSameOpaque verifies multiple pictures in one FeedAU can share a Tag without losing per-picture metadata.
func TestTaggedMultiplePicturesKeepSameOpaque(t *testing.T) {
	for _, tc := range []struct {
		name   string
		stream string
		async  bool
	}{
		{name: "small synchronous", stream: "bframes3_128x128.h265"},
		{name: "1080p asynchronous", stream: "1080p.h265", async: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			aus := loadAUs(t, tc.stream)
			wantTags, _ := refDecode(t, aus)
			var nals []hevc.NALUnit
			token := &struct{ id int }{id: 7}
			for _, au := range aus {
				for _, nal := range hevc.SplitAnnexB(au) {
					nal.Opaque = token
					nals = append(nals, nal)
				}
			}
			tr := New(Options{GOP: 3, AsyncEncode: tc.async, DecoderThreads: 4})
			out, err := tr.FeedAU(nals, 777)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, tr.FlushTagged()...)
			if tr.Err() != nil || len(out) != len(wantTags) {
				t.Fatalf("单次 FeedAU 多图片数量错误: got=%d want=%d err=%v", len(out), len(wantTags), tr.Err())
			}
			for i, au := range out {
				if au.Tag != 777 || au.Meta != token {
					t.Fatalf("多图片输出 %d 丢失共享 tag 或图片元数据: tag=%d meta=%v", i, au.Tag, au.Meta)
				}
			}
		})
	}
}

// TestTaggedSamePTSImagesKeepDistinctOpaque verifies B-frame reorder cannot confuse two pictures with the same Tag.
func TestTaggedSamePTSImagesKeepDistinctOpaque(t *testing.T) {
	for _, tc := range []struct {
		name   string
		stream string
		async  bool
	}{
		{name: "small synchronous", stream: "bframes3_128x128.h265"},
		{name: "1080p asynchronous", stream: "1080p.h265", async: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			aus := loadAUs(t, tc.stream)
			type pictureMeta struct{ index int }
			tokens := make([]*pictureMeta, len(aus))
			for i := range tokens {
				tokens[i] = &pictureMeta{index: i}
			}
			ref := &hevc.Decoder{}
			var want []*pictureMeta
			for i, au := range aus {
				for _, nal := range hevc.SplitAnnexB(au) {
					nal.Tag = uint64(i + 1)
					nal.Opaque = tokens[i]
					pics, err := ref.DecodeNAL(nal)
					if err != nil {
						t.Fatal(err)
					}
					for _, pic := range pics {
						meta, ok := pic.Opaque.(*pictureMeta)
						if !ok {
							t.Fatalf("参考解码图片缺少 Opaque: %v", pic.Opaque)
						}
						want = append(want, meta)
						pic.Release()
					}
				}
			}
			for _, pic := range ref.Flush() {
				meta, ok := pic.Opaque.(*pictureMeta)
				if !ok {
					t.Fatalf("参考 Flush 图片缺少 Opaque: %v", pic.Opaque)
				}
				want = append(want, meta)
				pic.Release()
			}

			tr := New(Options{GOP: 3, SliceCount: 4, AsyncEncode: tc.async, DecoderThreads: 4})
			var got []TaggedAU
			for i, au := range aus {
				nals := hevc.SplitAnnexB(au)
				for j := range nals {
					nals[j].Opaque = tokens[i]
				}
				out, err := tr.FeedAU(nals, 777) // 所有图片故意共享相同 PTS tag。
				if err != nil {
					t.Fatalf("Feed AU%d: %v", i, err)
				}
				got = append(got, out...)
			}
			got = append(got, tr.FlushTagged()...)
			if tr.Err() != nil || len(got) != len(want) {
				t.Fatalf("同 tag 图片数量错误: got=%d want=%d err=%v", len(got), len(want), tr.Err())
			}
			for i, out := range got {
				if out.Tag != 777 || out.Meta != want[i] {
					t.Fatalf("重排图片 %d 元数据错配: tag=%d meta=%v want=%v", i, out.Tag, out.Meta, want[i])
				}
			}
		})
	}
}

// TestSliceCountZeroMatchesOneSlice 验证默认零值与显式单 slice 输出保持一致。
func TestSliceCountZeroMatchesOneSlice(t *testing.T) {
	stream, err := os.ReadFile(filepath.Join("..", "hevc", "testdata", "bframes3_128x128.h265"))
	if err != nil {
		t.Fatal(err)
	}
	transcode := func(sliceCount int) [][]byte {
		t.Helper()
		tr := New(Options{GOP: 3, SliceCount: sliceCount})
		out, feedErr := tr.Feed(stream)
		if feedErr != nil {
			t.Fatal(feedErr)
		}
		out = append(out, tr.Flush()...)
		if flushErr := tr.Err(); flushErr != nil {
			t.Fatal(flushErr)
		}
		return out
	}
	defaultOut := transcode(0)
	singleOut := transcode(1)
	if len(defaultOut) != len(singleOut) {
		t.Fatalf("默认输出 %d 帧，显式单 slice 输出 %d 帧", len(defaultOut), len(singleOut))
	}
	for i := range defaultOut {
		if !bytes.Equal(defaultOut[i], singleOut[i]) {
			t.Fatalf("默认输出第 %d 帧与显式单 slice 不一致", i)
		}
	}
}

// TestTaggedNonOutputPictures 不输出的合法图片不能占用调用方标签队列或挤占后续可见图片的 PTS。
func TestTaggedNonOutputPictures(t *testing.T) {
	enc, err := hevc.NewEncoder(hevc.EncoderOptions{Width: 32, Height: 32, QP: 26})
	if err != nil {
		t.Fatal(err)
	}
	nals, err := enc.Encode(hevc.Frame{Y: make([]byte, 32*32), Cb: make([]byte, 16*16), Cr: make([]byte, 16*16), StrideY: 32, StrideC: 16})
	if err != nil {
		t.Fatal(err)
	}
	var params []hevc.NALUnit
	var hidden, visible hevc.NALUnit
	for _, nal := range nals {
		if nal.Type == hevc.NALPPS {
			nal.RBSP = append([]byte(nil), nal.RBSP...)
			nal.RBSP[0] |= 0x10
		}
		if nal.Type.IsVCL() {
			// 本仓 QP26、无SAO/WPP编码器的 slice_header 为 AF80；新增 pic_output_flag 后头部仍占两字节。
			if len(nal.RBSP) < 2 || nal.RBSP[0] != 0xaf || nal.RBSP[1] != 0x80 {
				t.Fatalf("生成器头部变化: %x", nal.RBSP[:min(2, len(nal.RBSP))])
			}
			hidden = nal
			hidden.RBSP = append([]byte(nil), nal.RBSP...)
			hidden.RBSP[0] = 0xad
			hidden.RBSP[1] = 0xc0
			visible = nal
			visible.RBSP = append([]byte(nil), nal.RBSP...)
			visible.RBSP[1] = 0xc0
		} else {
			params = append(params, nal)
		}
	}
	tr := New(Options{GOP: 3})
	if _, err = tr.FeedAU(params, 0); err != nil {
		t.Fatal(err)
	}
	for i := uint64(1); i <= 300; i++ {
		hiddenNAL := hidden
		hiddenNAL.Tag = i
		hiddenNAL.Opaque = i // 隐藏图携带元数据也不得进入输出或内部待收割队列。
		out, feedErr := tr.FeedAU([]hevc.NALUnit{hiddenNAL}, i)
		if feedErr != nil || len(out) != 0 {
			t.Fatalf("隐藏图片 %d 不应输出: %d %v", i, len(out), feedErr)
		}
		if tr.pipeDone != nil || len(tr.pendingOut) != 0 {
			t.Fatal("隐藏图片遗留编码标签")
		}
	}
	visibleNAL := visible
	visibleNAL.Tag = 999
	visibleNAL.Opaque = "visible"
	out, err := tr.FeedAU([]hevc.NALUnit{visibleNAL}, 999)
	if err != nil {
		t.Fatal(err)
	}
	out = append(out, tr.FlushTagged()...)
	if tr.Err() != nil || len(out) != 1 || out[0].Tag != 999 {
		t.Fatalf("可见图片错配: %+v err=%v", out, tr.Err())
	}
	if out[0].Meta != "visible" {
		t.Fatalf("可见图片 Opaque 未按图片身份返回: %v", out[0].Meta)
	}
	// 低分辨率强制走内部流水线以覆盖 Tag 交接，不进行 720p 性能测试。
	pipeline := New(Options{GOP: 1})
	if _, err = pipeline.FeedAU(params, 0); err != nil {
		t.Fatal(err)
	}
	firstNAL := visible
	firstNAL.Tag = 1000
	firstNAL.Opaque = 1000
	first, err := pipeline.FeedAU([]hevc.NALUnit{firstNAL}, 1000)
	if err != nil || len(first) != 1 || first[0].Tag != 1000 || first[0].Meta != 1000 {
		t.Fatalf("首帧标签错误: %+v %v", first, err)
	}
	pipeline.pipeline = true
	for tag := uint64(1001); tag < 1005; tag++ {
		seqNAL := visible
		seqNAL.Tag = tag
		seqNAL.Opaque = tag
		out, feedErr := pipeline.FeedAU([]hevc.NALUnit{seqNAL}, tag)
		if feedErr != nil || len(out) != 1 || out[0].Tag != tag || out[0].Meta != tag {
			t.Fatalf("流水线图片 Tag 错配: %+v %v", out, feedErr)
		}
	}
	tail := pipeline.FlushTagged()
	if pipeline.Err() != nil || len(tail) > 1 {
		t.Fatalf("流水线尾帧异常: %+v %v", tail, pipeline.Err())
	}
	if len(tail) == 1 && (tail[0].Tag != 1004 || tail[0].Meta != uint64(1004)) {
		t.Fatalf("流水线尾帧元数据错配: %+v", tail[0])
	}
}
