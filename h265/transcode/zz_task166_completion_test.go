// 文件说明：异步编码完成通知在没有后续输入时的交付及错误合同。
package transcode

import (
	"bytes"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/unitedrhino/video/h265/hevc"
)

// TestAsyncCompletionWithoutNextInput 通过受控编码任务验证无需额外 Feed 即可取出结果，且旧通知不能丢失下一次完成。
func TestAsyncCompletionWithoutNextInput(t *testing.T) {
	aus := loadAUs(t, "realworld_720p.h265")
	for _, name := range []string{"success", "error", "panic"} {
		t.Run(name, func(t *testing.T) {
			tr := New(Options{GOP: 30, AsyncEncode: true, NotifyCompletion: true})
			gate := make(chan struct{})
			var once sync.Once
			release := func() { once.Do(func() { close(gate) }) }
			t.Cleanup(func() { release(); _ = tr.Close() })
			tr.encodeHook = func(yuvFrame, int, int) ([]byte, error) {
				<-gate
				switch name {
				case "error":
					return nil, ErrEncodeBad
				case "panic":
					panic("controlled encoding failure")
				default:
					return []byte{1, 2, 3}, nil
				}
			}
			for i := 0; i < 2; i++ {
				nals := hevc.SplitAnnexB(aus[i])
				for j := range nals {
					nals[j].Opaque = i + 100
				}
				if out, err := tr.FeedAU(nals, uint64(i+1)); len(out) != 0 || err != nil {
					t.Fatalf("Feed before completion: out=%d err=%v", len(out), err)
				}
			}
			if tr.pipeDone == nil || tr.AsyncCompletion() == nil {
				t.Fatal("expected one in-flight encode and completion channel")
			}
			tr.pipeReady <- struct{}{}
			<-tr.AsyncCompletion()
			if out, err := tr.TryReapTagged(); len(out) != 0 || err != nil {
				t.Fatalf("stale wake reaped unfinished result: out=%d err=%v", len(out), err)
			}
			release()
			select {
			case <-tr.AsyncCompletion():
			case <-time.After(3 * time.Second):
				t.Fatal("no completion without next Feed")
			}
			out, err := tr.TryReapTagged()
			if name == "success" {
				if err != nil || len(out) != 1 || out[0].Tag != 1 || out[0].Meta != 100 || !bytes.Equal(out[0].Data, []byte{1, 2, 3}) {
					t.Fatalf("wrong result: %+v %v", out, err)
				}
				if again, err := tr.TryReapTagged(); len(again) != 0 || err != nil {
					t.Fatalf("duplicate result: %v %v", again, err)
				}
			} else if len(out) != 0 || !errors.Is(err, ErrEncodeBad) || !errors.Is(tr.Err(), ErrEncodeBad) {
				t.Fatalf("encoding failure not propagated: %v %v", out, err)
			}
			if tr.pipeDone != nil || tr.pipePicture != nil {
				t.Fatal("completion did not reclaim in-flight picture")
			}
		})
	}
}

// TestAsyncCompletionOptIn 验证旧同步及无通知异步接口不产生通知通道。
func TestAsyncCompletionOptIn(t *testing.T) {
	for _, opts := range []Options{{}, {NotifyCompletion: true}, {AsyncEncode: true}} {
		tr := New(opts)
		if tr.AsyncCompletion() != nil {
			t.Fatal("unexpected completion channel")
		}
		if out, err := tr.TryReapTagged(); len(out) != 0 || err != nil {
			t.Fatalf("idle reap: %v %v", out, err)
		}
		_ = tr.Close()
	}
}
