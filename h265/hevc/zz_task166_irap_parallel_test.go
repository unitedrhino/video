// 文件说明：无前导图IDR首图提前交付的显示顺序和像素一致性回归。
package hevc

import (
	"crypto/sha256"
	"os"
	"reflect"
	"testing"
)

// TestTask166ParallelIRAPNoLeading 验证明确无前导图且重排序的码流提前交付首图，其余输出完全一致。
func TestTask166ParallelIRAPNoLeading(t *testing.T) {
	type pictureResult struct {
		POC     int
		Tag     uint64
		Hash    [32]byte
		Corrupt bool
	}
	for _, name := range []string{"bframes3_128x128.h265", "multi_slice.h265", "realworld_720p.h265"} {
		data, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		for _, allowLeading := range []bool{false, true} {
			decode := func(early bool) ([]pictureResult, int) {
				var d Decoder
				d.Threads(1)
				d.EarlyNoLeadingOutput(early)
				d.ParallelIRAP(early)
				var result []pictureResult
				first := -1
				appendPictures := func(pics []*Picture, i int) {
					for _, p := range pics {
						if first < 0 {
							first = i
						}
						h := sha256.New()
						h.Write(p.Y)
						h.Write(p.Cb)
						h.Write(p.Cr)
						var hash [32]byte
						copy(hash[:], h.Sum(nil))
						result = append(result, pictureResult{p.POC, p.Tag, hash, p.Corrupt})
						p.Release()
					}
				}
				nals := SplitAnnexB(data)
				for i, n := range nals {
					if allowLeading && n.Type == NALIdrNLP {
						n.Type = NALIdrWRadl
					}
					n.Tag = uint64(i + 1)
					pics, err := d.DecodeNAL(n)
					if err != nil {
						t.Fatal(err)
					}
					appendPictures(pics, i)
				}
				appendPictures(d.Flush(), len(nals))
				return result, first
			}
			want, wf := decode(false)
			got, gf := decode(true)
			if len(want) == 0 || !reflect.DeepEqual(want, got) {
				t.Fatalf("%s leading=%t output differs", name, allowLeading)
			}
			if allowLeading && gf != wf {
				t.Fatalf("%s changed IDR_W_RADL output timing", name)
			}
			if !allowLeading && name == "bframes3_128x128.h265" && gf >= wf {
				t.Fatalf("%s first picture did not advance: %d >= %d", name, gf, wf)
			}
			t.Logf("%s leading=%t first NAL %d -> %d frames=%d", name, allowLeading, wf, gf, len(got))
		}
	}
}
