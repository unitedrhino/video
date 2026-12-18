// 文件说明：编码器预分配不会改变实际帧输入、码流或输出标签。
package transcode

import (
	"bytes"
	"testing"
)

// TestTask166PrepareEncoderPreservesOutput 对同一完整真实流比较惰性与预分配编码器输出。
func TestTask166PrepareEncoderPreservesOutput(t *testing.T) {
	aus := loadAUs(t, "realworld_720p.h265")
	run := func(prepared bool) []TaggedAU {
		tr := New(Options{GOP: 30, SliceCount: 2, AsyncEncode: true, EarlyNoLeadingOutput: true})
		if prepared {
			if err := tr.PrepareEncoder(1280, 720); err != nil {
				t.Fatal(err)
			}
			if tr.decInited || tr.pipeDone != nil || tr.enc == nil {
				t.Fatal("preparation started media processing or failed to initialize encoder")
			}
		}
		var out []TaggedAU
		for i, au := range aus {
			frames, err := tr.FeedTagged(au, uint64(i+1))
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, frames...)
		}
		out = append(out, tr.FlushTagged()...)
		if tr.Err() != nil {
			t.Fatal(tr.Err())
		}
		return out
	}
	want, got := run(false), run(true)
	if len(want) == 0 || len(want) != len(got) {
		t.Fatalf("counts %d/%d", len(want), len(got))
	}
	for i := range want {
		if want[i].Tag != got[i].Tag || !bytes.Equal(want[i].Data, got[i].Data) {
			t.Fatalf("output %d differs", i)
		}
	}
	tr := New(Options{})
	if tr.PrepareEncoder(1920, 1082) == nil || tr.enc != nil {
		t.Fatal("invalid size must not allocate encoder")
	}
}
