// 文件说明：验证解码帧的只读视图、布局回退及异步所有权。
package transcode

import (
	"bytes"
	"errors"
	"testing"

	"github.com/unitedrhino/video/h265/hevc"
)

func TestTask166BorrowTight420Layout(t *testing.T) {
	const w, h, codedH = 32, 24, 32
	p := hevc.Picture{Width: w, Height: codedH, CropW: w, CropH: h, StrideY: w, StrideC: w / 2,
		WidthC: w / 2, HeightC: codedH / 2, ChromaFormat: 1, BitDepth: 8, BitDepthC: 8,
		Y: make([]byte, w*codedH), Cb: make([]byte, w*codedH/4), Cr: make([]byte, w*codedH/4)}
	for i := range p.Y {
		p.Y[i] = byte(i*23 + 1)
	}
	for i := range p.Cb {
		p.Cb[i], p.Cr[i] = byte(i*31+3), byte(i*17+5)
	}
	y, u, v := make([]byte, w*h), make([]byte, w*h/4), make([]byte, w*h/4)
	normalize420(&p, y, u, v, w, h)
	f, ok := borrowTight420(&p, w, h)
	if !ok || !bytes.Equal(f.y, y) || !bytes.Equal(f.u, u) || !bytes.Equal(f.v, v) {
		t.Fatal("bottom-cropped 8-bit planes differ from normalization")
	}
	for _, alter := range []func(*hevc.Picture){
		func(p *hevc.Picture) { p.CropY = 2 },
		func(p *hevc.Picture) { p.StrideY += 16 },
		func(p *hevc.Picture) { p.StrideC += 8 },
		func(p *hevc.Picture) { p.ChromaFormat = 2 },
		func(p *hevc.Picture) { p.BitDepthC = 10 },
		func(p *hevc.Picture) { p.Y16 = []uint16{1} },
		func(p *hevc.Picture) { p.Cr = p.Cr[:w*h/4-1] },
	} {
		changed := p
		alter(&changed)
		if _, ok := borrowTight420(&changed, w, h); ok {
			t.Fatalf("unsupported plane layout borrowed: bit depths %d/%d, format %d, strides %d/%d, cropY %d",
				changed.BitDepth, changed.BitDepthC, changed.ChromaFormat, changed.StrideY, changed.StrideC, changed.CropY)
		}
	}
}

func TestTask166BorrowedPictureIsHeldUntilDrain(t *testing.T) {
	for _, fail := range []bool{false, true} {
		const w, h = 640, 368
		p := &hevc.Picture{Width: w, Height: h, CropW: w, CropH: h, StrideY: w, StrideC: w / 2, WidthC: w / 2, HeightC: h / 2,
			ChromaFormat: 1, BitDepth: 8, BitDepthC: 8, Y: make([]uint8, w*h), Cb: make([]uint8, w*h/4), Cr: make([]uint8, w*h/4)}
		tr := New(Options{AsyncEncode: true})
		started, finish := make(chan bool, 1), make(chan struct{})
		released := false
		t.Cleanup(func() {
			if !released {
				close(finish)
			}
			_ = tr.Close()
		})
		errFixture := errors.New("encoding failed")
		tr.encodeHook = func(f yuvFrame, _, _ int) ([]byte, error) {
			started <- &f.y[0] == &p.Y[0] && &f.u[0] == &p.Cb[0] && &f.v[0] == &p.Cr[0]
			<-finish
			if fail {
				return nil, errFixture
			}
			return []byte{1}, nil
		}
		if out, err := tr.transcodePictures([]*hevc.Picture{p}); err != nil || len(out) != 0 {
			t.Fatalf("async input: output=%d err=%v", len(out), err)
		}
		if !<-started || tr.pipePicture != p {
			t.Fatal("asynchronous encoder did not borrow and hold the input")
		}
		close(finish)
		released = true
		err := tr.Close()
		if (fail && err != errFixture) || (!fail && err != nil) || tr.pipePicture != nil || tr.pipeDone != nil {
			t.Fatalf("close: fail=%v err=%v pending picture=%t channel=%t", fail, err, tr.pipePicture != nil, tr.pipeDone != nil)
		}
	}
}
