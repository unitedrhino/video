// 文件说明：在没有 RK 设备的环境里验证后端选择、硬件初始化失败的资源回收和软件输出。
package rkmpp

import (
	"errors"
	"os"
	"testing"

	"github.com/unitedrhino/video/h265/hevc"
	"github.com/unitedrhino/video/h265/transcode"
)

// busyBackend 模拟探测已经通过，但实际分配本路硬件会话时资源不足。
type busyBackend struct{ fakeBackend }

// prepare 将请求的尺寸记入模拟后端，返回指定的初始化错误。
func (b *busyBackend) prepare(w, h int) error {
	b.preparedW, b.preparedH = w, h
	return b.errValue
}

// TestAutoSelectMPP 验证预分配成功时继续使用硬件，未知尺寸时保留惰性初始化。
func TestAutoSelectMPP(t *testing.T) {
	for _, size := range [][2]int{{1920, 1080}, {0, 0}} {
		fake := &fakeBackend{preparedW: -1, preparedH: -1}
		hw := &Transcoder{impl: fake}
		tc, err := prepareAuto(hw, transcode.Options{}, size[0], size[1])
		if err != nil {
			t.Fatal(err)
		}
		if tc.Stream != hw || tc.FallbackReason != nil || fake.discarded {
			t.Fatalf("unexpected MPP selection: %+v", tc)
		}
		if size[0] == 0 {
			size = [2]int{-1, -1}
		}
		if fake.preparedW != size[0] || fake.preparedH != size[1] {
			t.Fatalf("prepared %dx%d, want %v", fake.preparedW, fake.preparedH, size)
		}
		if err := tc.Discard(); err != nil || !fake.discarded {
			t.Fatalf("discard: %v", err)
		}
	}
}

// TestAutoPrepareFallback 验证预分配失败后释放硬件、保留软件配置并按图片身份交付真实输出。
func TestAutoPrepareFallback(t *testing.T) {
	busy := errors.New("no free MPP session")
	fake := &busyBackend{fakeBackend{errValue: busy}}
	opts := transcode.Options{GOP: 30, QP: 23, AsyncEncode: true, NotifyCompletion: true}
	tc, err := prepareAuto(&Transcoder{impl: fake}, opts, 64, 64)
	if err != nil {
		t.Fatal(err)
	}
	defer tc.Discard()
	if !fake.discarded || !errors.Is(tc.FallbackReason, busy) || tc.AsyncCompletion() == nil {
		t.Fatalf("fallback: discarded=%v reason=%v completion=%v", fake.discarded, tc.FallbackReason, tc.AsyncCompletion())
	}
	data, err := os.ReadFile("../hevc/testdata/flat64.h265")
	if err != nil {
		t.Fatal(err)
	}
	nals := hevc.SplitAnnexB(data)
	for i := range nals {
		nals[i].Opaque = "frame"
	}
	out, err := tc.FeedAU(nals, 42)
	if err != nil {
		t.Fatal(err)
	}
	out = append(out, tc.FlushTagged()...)
	if tc.Err() != nil || len(out) != 1 || out[0].Tag != 42 || out[0].Meta != "frame" {
		t.Fatalf("wrong picture identity or output count: len=%d err=%v", len(out), tc.Err())
	}
	if _, ok := tc.Stream.(*transcode.Transcoder); !ok {
		t.Fatalf("expected software, got %T", tc.Stream)
	}
	if err := verifyH264IDR(out[0].Data); err != nil {
		t.Fatal(err)
	}
}

// TestAutoBothFail 验证硬件初始化后软件也拒绝尺寸时，不返回不可用的会话。
func TestAutoBothFail(t *testing.T) {
	fake := &busyBackend{fakeBackend{errValue: ErrUnsupported}}
	tc, err := prepareAuto(&Transcoder{impl: fake}, transcode.Options{}, 1920, 0)
	if !fake.discarded || tc != nil || !errors.Is(err, transcode.ErrEncodeBad) {
		t.Fatalf("discarded=%v tc=%v err=%v", fake.discarded, tc, err)
	}
}
