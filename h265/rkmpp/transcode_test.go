// 文件说明：验证 H.264 输出约束及不依赖实体 MPP 设备的转码接口适配。
package rkmpp

import (
	"errors"
	"testing"

	"github.com/unitedrhino/video/h265/hevc"
	"github.com/unitedrhino/video/h265/transcode"
)

type fakeBackend struct {
	preparedW, preparedH int
	feedNals             []hevc.NALUnit
	feedTag              uint64
	output               []transcode.TaggedAU
	errValue             error
	ready                chan struct{}
	discarded            bool
}

func (f *fakeBackend) prepare(w, h int) error { f.preparedW, f.preparedH = w, h; return nil }
func (f *fakeBackend) feed(nals []hevc.NALUnit, tag uint64) ([]transcode.TaggedAU, error) {
	f.feedNals, f.feedTag = nals, tag
	return f.output, nil
}
func (f *fakeBackend) reap() ([]transcode.TaggedAU, error) { return f.output, nil }
func (f *fakeBackend) flush() []transcode.TaggedAU         { return f.output }
func (f *fakeBackend) discard() error                      { f.discarded = true; return nil }
func (f *fakeBackend) err() error                          { return f.errValue }
func (f *fakeBackend) completion() <-chan struct{}         { return f.ready }

func TestTranscoderDelegatesToBackend(t *testing.T) {
	meta := new(int)
	want := []transcode.TaggedAU{{Data: []byte{0, 0, 1, 0x65}, Tag: 73, Meta: meta}}
	fake := &fakeBackend{output: want, errValue: errors.New("tail failure"), ready: make(chan struct{})}
	tc := &Transcoder{impl: fake}
	if err := tc.PrepareEncoder(1920, 1080); err != nil || fake.preparedW != 1920 || fake.preparedH != 1080 {
		t.Fatalf("PrepareEncoder delegation: dimensions=%dx%d err=%v", fake.preparedW, fake.preparedH, err)
	}
	nals := []hevc.NALUnit{{Type: hevc.NALTrailR, RBSP: []byte{1}, Opaque: meta}}
	got, err := tc.FeedAU(nals, 73)
	if err != nil || len(got) != 1 || got[0].Tag != want[0].Tag || got[0].Meta != meta || fake.feedTag != 73 || len(fake.feedNals) != 1 {
		t.Fatalf("FeedAU delegation: got=%+v nals=%d tag=%d err=%v", got, len(fake.feedNals), fake.feedTag, err)
	}
	if got, err = tc.TryReapTagged(); err != nil || len(got) != 1 {
		t.Fatalf("TryReapTagged: got=%v err=%v", got, err)
	}
	if got = tc.FlushTagged(); len(got) != 1 {
		t.Fatalf("FlushTagged: got=%v", got)
	}
	if tc.AsyncCompletion() != fake.ready || tc.Err() != fake.errValue {
		t.Fatal("completion/error delegation failed")
	}
	if err = tc.Discard(); err != nil || !fake.discarded {
		t.Fatalf("Discard delegation: discarded=%t err=%v", fake.discarded, err)
	}
}

func TestVerifyH264BaselineAccessUnit(t *testing.T) {
	validIDR := []byte{0, 0, 0, 1, 0x67, 66, 0, 30, 0, 0, 1, 0x68, 0, 0, 0, 1, 0x65, 1}
	if err := verifyH264IDR(validIDR); err != nil {
		t.Fatalf("valid Baseline IDR rejected: %v", err)
	}
	if err := verifyH264IDR([]byte{0, 0, 1, 0x65, 1}); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("IDR without SPS/PPS: got %v", err)
	}
	if err := verifyH264IDR([]byte{0, 0, 1, 0x67, 100, 0, 30, 0, 0, 1, 0x65, 1}); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("non-Baseline SPS: got %v", err)
	}
	if err := verifyH264IDR([]byte{0, 0, 1, 0x68, 0}); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("non-VCL AU: got %v", err)
	}
}
