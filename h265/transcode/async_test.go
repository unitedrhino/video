// 文件说明：跨 Feed 异步编码原型(AsyncEncode)的验收：真实素材逐 AU
// 对比同步字节码流与 Tag 顺序、90AU 短测墙钟/CPU、Close 取消回收、
// 解码错误/编码错误传播、DecoderThreads 默认值与 WPP 多线程一致性。
package transcode

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"
	"weak"

	"github.com/unitedrhino/video/h265/hevc"
)

// loadAUs 把真实码流按访问单元切分并重新封包，供逐 AU 喂入；
// 切分规则与 tagged_test 一致：首个 slice NAL 开启新 AU。
func loadAUs(t *testing.T, name string) [][]byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "hevc", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	var aus [][]byte
	var cur []hevc.NALUnit
	hasPicture := false
	for _, nal := range hevc.SplitAnnexB(data) {
		if nal.Type.IsVCL() && len(nal.RBSP) > 0 && nal.RBSP[0]&0x80 != 0 {
			if hasPicture {
				aus = append(aus, hevc.MarshalAnnexB(cur))
				cur = nil
			}
			hasPicture = true
		}
		cur = append(cur, nal)
	}
	if hasPicture {
		aus = append(aus, hevc.MarshalAnnexB(cur))
	}
	if len(aus) == 0 {
		t.Fatalf("素材 %s 未切出访问单元", name)
	}
	return aus
}

// closeMetadataToken 用于观察解码器是否仍持有调用方元数据。
type closeMetadataToken struct{ payload [1024]byte }

// transcoderWithMetadata 创建持有真实 B 帧图片及调用方元数据的异步转码器。
func transcoderWithMetadata(t *testing.T) (*Transcoder, weak.Pointer[closeMetadataToken]) {
	t.Helper()
	aus := loadAUs(t, "bframes3_128x128.h265")
	tr := New(Options{GOP: 30, AsyncEncode: true})
	metadata := &closeMetadataToken{}
	metadata.payload[0] = 42
	ref := weak.Make(metadata)
	nals := hevc.SplitAnnexB(aus[0])
	for i := range nals {
		nals[i].Opaque = metadata
	}
	if _, err := tr.FeedAU(nals, 1); err != nil {
		t.Fatal(err)
	}
	return tr, ref
}

// TestAsyncCloseReleasesDecoderMetadata 验证关闭转码器后解码器不再持有图片元数据。
func TestAsyncCloseReleasesDecoderMetadata(t *testing.T) {
	for _, failEncode := range []bool{false, true} {
		name := "success"
		if failEncode {
			name = "encoding_error"
		}
		t.Run(name, func(t *testing.T) {
			tr, ref := transcoderWithMetadata(t)
			runtime.GC()
			if ref.Value() == nil {
				t.Fatal("解码器未持有元数据，无法验证关闭后的释放")
			}
			if failEncode {
				tr.pipeDone = make(chan encodeResult, 1)
				tr.pipeDone <- encodeResult{err: ErrEncodeBad}
			}
			err := tr.Close()
			if failEncode && !errors.Is(err, ErrEncodeBad) || !failEncode && err != nil {
				t.Fatalf("关闭错误不符: failEncode=%t err=%v", failEncode, err)
			}
			runtime.GC()
			if ref.Value() != nil {
				t.Fatal("关闭后的转码器仍持有解码图片元数据")
			}
			runtime.KeepAlive(tr)
		})
	}
}

// refDecode 用参考解码器逐 AU 解码，返回图片显示 Tag 序列与
// 每个 AU 会启动流水线编码的图片数(CropW/CropH 均为正且像素达标)。
func refDecode(t *testing.T, aus [][]byte) ([]uint64, []int) {
	t.Helper()
	d := &hevc.Decoder{}
	var tags []uint64
	launch := make([]int, len(aus))
	for i, au := range aus {
		for _, nal := range hevc.SplitAnnexB(au) {
			nal.Tag = uint64(i + 1)
			pics, err := d.DecodeNAL(nal)
			if err != nil {
				t.Fatal(err)
			}
			for _, p := range pics {
				tags = append(tags, p.Tag)
				if p.CropW > 0 && p.CropH > 0 && p.CropW*p.CropH >= pipelineMinPixels {
					launch[i]++
				}
				p.Release()
			}
		}
	}
	for _, p := range d.Flush() {
		tags = append(tags, p.Tag)
		p.Release()
	}
	return tags, launch
}

// transcodeAUsSync 同步模式逐 AU 转码，返回全部输出并校验帧数与 Tag 序列。
func transcodeAUsSync(t *testing.T, aus [][]byte, opts Options, tags []uint64) [][]byte {
	t.Helper()
	tr := New(opts)
	var got []TaggedAU
	for i, au := range aus {
		out, err := tr.FeedTagged(au, uint64(i+1))
		if err != nil {
			t.Fatalf("同步 Feed AU%d: %v", i, err)
		}
		if tr.pipeDone != nil || len(tr.pendingOut) != 0 {
			t.Fatalf("同步 Feed AU%d 返回后仍有在途编码", i)
		}
		got = append(got, out...)
	}
	got = append(got, tr.FlushTagged()...)
	if tr.Err() != nil {
		t.Fatal(tr.Err())
	}
	if tr.pipeDone != nil || len(tr.pendingOut) != 0 {
		t.Fatal("同步 Flush 后仍有遗留")
	}
	requireTags(t, got, tags)
	return taggedDatas(got)
}

// requireTags 校验输出 TaggedAU 的 Tag 序列与参考解码器期望一致。
func requireTags(t *testing.T, got []TaggedAU, want []uint64) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("帧数不符: %d vs 期望 %d", len(got), len(want))
	}
	for i := range want {
		if got[i].Tag != want[i] {
			t.Fatalf("显示帧 %d Tag 错配: %d/期望 %d", i, got[i].Tag, want[i])
		}
		if len(got[i].Data) == 0 {
			t.Fatalf("第 %d 帧空输出", i)
		}
	}
}

// taggedDatas 提取 TaggedAU 的码流数据列表。
func taggedDatas(aus []TaggedAU) [][]byte {
	out := make([][]byte, len(aus))
	for i, au := range aus {
		out[i] = au.Data
	}
	return out
}

// transcodeAUsAsync 异步模式逐 AU 转码：按参考解码的累计图片数断言
// 在途边界（首幅图片在途时缓存 0 帧，其后每批缓存恰好 1 帧），最终
// 字节/Tag 一致；返回码流供字节级对比。
func transcodeAUsAsync(t *testing.T, aus [][]byte, opts Options, wantTags []uint64) [][]byte {
	t.Helper()
	_, launch := refDecode(t, aus)
	tr := New(opts)
	var got []TaggedAU
	deferred := 0
	cumLaunch := 0
	for i, au := range aus {
		out, err := tr.FeedTagged(au, uint64(i+1))
		if err != nil {
			t.Fatalf("异步 Feed AU%d: %v", i, err)
		}
		got = append(got, out...)
		// 交付边界:每批末尾交付全部已完成帧,唯一跨批的是末帧在途任务。
		// 累计交付 = 启动数-1;pendingOut 在 Feed 返回时恒为空。
		cumLaunch += launch[i]
		if cumLaunch == 0 {
			if tr.pipeDone != nil || len(tr.pendingOut) != 0 {
				t.Fatalf("AU%d 无编码启动,不应有在途状态: pipe=%v pending=%d", i, tr.pipeDone != nil, len(tr.pendingOut))
			}
		} else if tr.pipeDone == nil || len(tr.pendingOut) != 0 || len(got) != cumLaunch-1 {
			t.Fatalf("异步 Feed AU%d 边界不符: 启动数=%d pipe=%v pending=%d 交付=%d 期望交付=%d",
				i, cumLaunch, tr.pipeDone != nil, len(tr.pendingOut), len(got), cumLaunch-1)
		}
		if cumLaunch >= 2 {
			deferred++
		}
	}
	if deferred == 0 {
		t.Fatal("异步模式未实际产生跨 Feed 在途任务")
	}
	got = append(got, tr.FlushTagged()...)
	if tr.Err() != nil {
		t.Fatal(tr.Err())
	}
	if tr.pipeDone != nil || len(tr.pendingOut) != 0 {
		t.Fatal("异步 Flush 后仍有在途任务或缓存帧")
	}
	requireTags(t, got, wantTags)
	return taggedDatas(got)
}

// TestAsyncEncodeMatchesSync 真实 720p 素材逐 AU 对比：异步(跨 Feed)
// 与同步串行、同步流水线的输出字节完全一致，Tag 顺序与参考解码器一致。
func TestAsyncEncodeMatchesSync(t *testing.T) {
	aus := loadAUs(t, "realworld_720p.h265")
	wantTags, _ := refDecode(t, aus)
	serial := transcodeAUsSync(t, aus, Options{GOP: 30, QP: 28, EncodeSpeed: 8, PipelineSet: true, Pipeline: false}, wantTags)
	pipelined := transcodeAUsSync(t, aus, Options{GOP: 30, QP: 28, EncodeSpeed: 8, PipelineSet: true, Pipeline: true}, wantTags)
	defaultOut := transcodeAUsSync(t, aus, Options{GOP: 30, QP: 28, EncodeSpeed: 8}, wantTags)
	for i := range serial {
		if !bytes.Equal(serial[i], pipelined[i]) {
			t.Fatalf("同步流水线第 %d 帧与串行不一致", i)
		}
		if !bytes.Equal(serial[i], defaultOut[i]) {
			t.Fatalf("默认配置第 %d 帧与串行不一致", i)
		}
	}
	async := transcodeAUsAsync(t, aus, Options{GOP: 30, QP: 28, EncodeSpeed: 8, AsyncEncode: true}, wantTags)
	if len(async) != len(serial) {
		t.Fatalf("异步 %d 帧, 同步 %d 帧", len(async), len(serial))
	}
	for i := range serial {
		if !bytes.Equal(serial[i], async[i]) {
			t.Fatalf("异步第 %d 帧与同步不一致", i)
		}
	}
}

// TestAsyncTagOrderCrossFeed 验证异步跨 Feed 交付时 Tag 仍与图片绑定：
// B 帧流逐 AU 喂入，输出 Tag 序列必须等于参考解码顺序，尾帧由 Flush 排出。
func TestAsyncTagOrderCrossFeed(t *testing.T) {
	aus := loadAUs(t, "bframes3_128x128.h265")
	wantTags, _ := refDecode(t, aus)
	tr := New(Options{GOP: 3, AsyncEncode: true})
	// 128x128 低于流水线阈值,强制走异步流水线路径覆盖 Tag 交接。
	var got []uint64
	var frames int
	for i, au := range aus {
		if i == 1 {
			tr.pipeline = true
		}
		out, err := tr.FeedTagged(au, uint64(i+1))
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range out {
			got = append(got, a.Tag)
			frames++
		}
	}
	tail := tr.FlushTagged()
	if tr.Err() != nil {
		t.Fatal(tr.Err())
	}
	for _, a := range tail {
		got = append(got, a.Tag)
		frames++
	}
	if frames != len(wantTags) {
		t.Fatalf("帧数不符: %d vs %d", frames, len(wantTags))
	}
	for i := range wantTags {
		if got[i] != wantTags[i] {
			t.Fatalf("显示帧 %d Tag 错配: %d/%d", i, got[i], wantTags[i])
		}
	}
}

// TestAsyncCloseReclaimsInFlight 验证 Close 取消：等待在途编码回收、
// 丢弃未交付输出、goroutine 无泄漏、之后 Feed/Flush 返回 ErrClosed。
func TestAsyncCloseReclaimsInFlight(t *testing.T) {
	aus := loadAUs(t, "realworld_720p.h265")
	tr := New(Options{GOP: 30, AsyncEncode: true})
	// 先喂参数集 AU 再喂首图 AU,使首个编码任务在途。
	if _, err := tr.FeedTagged(aus[0], 1); err != nil {
		t.Fatal(err)
	}
	before := runtime.NumGoroutine()
	out, err := tr.FeedTagged(aus[1], 2)
	if err != nil {
		t.Fatal(err)
	}
	// 首幅流水线图片在途:无缓存帧,输出延迟到下一批。
	if len(out) != 0 || tr.pipeDone == nil || len(tr.pendingOut) != 0 {
		t.Fatalf("首图片 AU 应首帧在途: out=%d pipe=%v pending=%d", len(out), tr.pipeDone != nil, len(tr.pendingOut))
	}
	if err := tr.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if tr.pipeDone != nil || len(tr.pendingOut) != 0 {
		t.Fatal("Close 后仍有在途任务或缓存帧")
	}
	if _, err := tr.FeedTagged(aus[0], 2); !errors.Is(err, ErrClosed) {
		t.Fatalf("关闭后 Feed 应返回 ErrClosed, 得到 %v", err)
	}
	if tail := tr.FlushTagged(); len(tail) != 0 {
		t.Fatal("关闭后 Flush 应无输出")
	}
	if !errors.Is(tr.Err(), ErrClosed) {
		t.Fatalf("关闭后 Err 应为 ErrClosed, 得到 %v", tr.Err())
	}
	// 编码 goroutine 已随收割结束,允许调度器短暂收敛。
	deadline := time.Now().Add(time.Second)
	for runtime.NumGoroutine() > before && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if now := runtime.NumGoroutine(); now > before {
		t.Fatalf("Close 后 goroutine 未回收: %d > %d", now, before)
	}
	if err := tr.Close(); !errors.Is(err, ErrClosed) {
		t.Fatalf("重复 Close 应返回 ErrClosed, 得到 %v", err)
	}
}

// TestAsyncDiscardWithoutInFlight 验证未产生编码时 Discard 仍安全，之后拒绝输入。
func TestAsyncDiscardWithoutInFlight(t *testing.T) {
	tr := New(Options{AsyncEncode: true})
	if err := tr.Discard(); err != nil {
		t.Fatalf("空实例 Discard: %v", err)
	}
	if _, err := tr.Feed([]byte{0, 0, 1, 0x42, 0x01}); !errors.Is(err, ErrClosed) {
		t.Fatalf("丢弃后 Feed 应返回 ErrClosed, 得到 %v", err)
	}
}

// TestCloseOnSyncInstanceIsNoop 验证同步实例 Close 不改变行为，可继续转码。
func TestCloseOnSyncInstanceIsNoop(t *testing.T) {
	aus := loadAUs(t, "bframes3_128x128.h265")
	tr := New(Options{GOP: 3})
	if err := tr.Close(); err != nil {
		t.Fatalf("同步实例 Close 应为 nil, 得到 %v", err)
	}
	if _, err := tr.FeedTagged(aus[0], 1); err != nil {
		t.Fatalf("同步实例 Close 后仍可继续: %v", err)
	}
}

// TestAsyncDimensionChangeDrainsPreviousFrame 验证输入尺寸切换时：尚未交付的
// 在途帧先返回，流水线被回收，尺寸变化错误传播且不遗留双缓冲任务。
func TestAsyncDimensionChangeDrainsPreviousFrame(t *testing.T) {
	aus := loadAUs(t, "realworld_720p.h265")
	tr := New(Options{GOP: 30, AsyncEncode: true})
	if _, err := tr.FeedTagged(aus[0], 1); err != nil {
		t.Fatal(err)
	}
	if _, err := tr.FeedTagged(aus[1], 2); err != nil {
		t.Fatal(err)
	}
	if tr.pipeDone == nil {
		t.Fatal("前置条件不满足: 应有一个在途编码")
	}
	failed, err := tr.transcodePictures([]*hevc.Picture{{CropW: 320, CropH: 240, Tag: 3}})
	if !errors.Is(err, ErrStreamBad) {
		t.Fatalf("尺寸变化应返回 ErrStreamBad, 得到 %v", err)
	}
	out, err := tr.finishFeed(failed, err)
	if !errors.Is(err, ErrStreamBad) {
		t.Fatalf("Feed 收尾应保留尺寸错误, 得到 %v", err)
	}
	if len(out) != 1 {
		t.Fatalf("尺寸变化前的在途帧应交付 1 帧, 实际 %d", len(out))
	}
	if out[0].Tag != 1 || len(out[0].Data) == 0 {
		t.Fatalf("尺寸变化前的在途帧标签/数据错误: tag=%d bytes=%d", out[0].Tag, len(out[0].Data))
	}
	if tr.pipeDone != nil || len(tr.pendingOut) != 0 {
		t.Fatal("尺寸变化错误后仍有在途编码或双缓冲输出")
	}
	if err := tr.Close(); !errors.Is(err, ErrStreamBad) {
		t.Fatalf("错误态关闭应返回尺寸错误: %v", err)
	}
}

// TestAsyncDecodeErrorDeliversPendingAndReclaims 验证异步模式下解码失败：
// 缓存帧按序交付、在途任务强制回收、错误向本批及后续调用传播。
func TestAsyncDecodeErrorDeliversPendingAndReclaims(t *testing.T) {
	aus := loadAUs(t, "realworld_720p.h265")
	tr := New(Options{GOP: 30, AsyncEncode: true})
	if _, err := tr.FeedTagged(aus[0], 1); err != nil {
		t.Fatal(err)
	}
	if _, err := tr.FeedTagged(aus[1], 2); err != nil {
		t.Fatal(err)
	}
	if tr.pipeDone == nil {
		t.Fatal("前置条件不满足: 首帧应在途")
	}
	out, err := tr.Feed([]byte{0, 0, 1, 0x42, 0x01})
	if !errors.Is(err, ErrStreamBad) {
		t.Fatalf("解码失败应返回 ErrStreamBad, 得到 %v", err)
	}
	if len(out) != 1 {
		t.Fatalf("失败前缓存帧应交付, 实际 %d 帧", len(out))
	}
	if tr.pipeDone != nil || len(tr.pendingOut) != 0 {
		t.Fatal("解码失败未回收在途编码")
	}
	if _, err := tr.Feed(nil); err == nil {
		t.Fatal("失败后继续 Feed 应返回错误")
	}
	if err := tr.Close(); !errors.Is(err, ErrStreamBad) {
		t.Fatalf("失败后 Close 应返回原始失败并回收,得到 %v", err)
	}
}

// TestAsyncEncodeErrorDeliveredOnReap 验证异步在途编码失败在下一批收割点
// 返回给调用方：失败前缓存帧先交付、实例进入持续失败状态、Close 仍可安全回收。
func TestAsyncEncodeErrorDeliveredOnReap(t *testing.T) {
	aus := loadAUs(t, "realworld_720p.h265")
	tr := New(Options{GOP: 30, AsyncEncode: true})
	gate := make(chan struct{})
	released := false
	defer func() {
		if !released {
			close(gate)
		}
		_ = tr.Close()
	}()
	tr.encodeHook = func(f yuvFrame, w, h int) ([]byte, error) {
		<-gate
		return nil, ErrEncodeBad
	}
	if _, err := tr.FeedTagged(aus[0], 1); err != nil {
		t.Fatal(err)
	}
	if _, err := tr.FeedTagged(aus[1], 2); err != nil {
		t.Fatal(err)
	}
	if tr.pipeDone == nil {
		t.Fatal("前置条件不满足: 首帧应在途")
	}
	// 首帧提交后才允许后台返回错误，固定下一批收割的测试时序。
	close(gate)
	released = true
	out, err := tr.FeedTagged(aus[2], 3)
	if !errors.Is(err, ErrEncodeBad) {
		t.Fatalf("收割点应返回 ErrEncodeBad, 得到 %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("失败前无成功缓存帧, 实际 %d 帧", len(out))
	}
	if tr.pipeDone != nil || len(tr.pendingOut) != 0 {
		t.Fatal("错误收割后仍有遗留")
	}
	if _, err := tr.FeedTagged(aus[2], 4); !errors.Is(err, ErrEncodeBad) {
		t.Fatalf("后续 Feed 应保留错误, 得到 %v", err)
	}
	if err := tr.Close(); !errors.Is(err, ErrEncodeBad) {
		t.Fatalf("错误态 Close 应返回原始编码错误: %v", err)
	}
}

// TestAsyncCompletedEncodeWithoutPicture 验证无输出图片的输入仍能及时交付已完成编码或错误。
func TestAsyncCompletedEncodeWithoutPicture(t *testing.T) {
	for _, failed := range []bool{false, true} {
		tr := New(Options{AsyncEncode: true})
		tr.pipeDone = make(chan encodeResult, 1)
		result := encodeResult{au: []byte{1, 2, 3}, tag: 42, meta: "frame"}
		if failed {
			result.err = ErrEncodeBad
		}
		tr.pipeDone <- result
		nal := hevc.NALUnit{Type: hevc.NALAUD}
		var out []TaggedAU
		var err error
		if failed {
			out, err = tr.FeedTagged(hevc.MarshalAnnexB([]hevc.NALUnit{nal}), 7)
		} else {
			out, err = tr.FeedAU([]hevc.NALUnit{nal}, 7)
		}
		if failed {
			if !errors.Is(err, ErrEncodeBad) || len(out) != 0 {
				t.Fatalf("无图片输入应返回已完成的编码错误: out=%v err=%v", out, err)
			}
		} else if err != nil || len(out) != 1 || out[0].Tag != 42 || out[0].Meta != "frame" || !bytes.Equal(out[0].Data, result.au) {
			t.Fatalf("无图片输入应交付已完成的编码及元数据: out=%v err=%v", out, err)
		}
		if tr.pipeDone != nil {
			t.Fatal("已完成的编码未收割")
		}
	}
}

// TestAsyncEncodePanicRecovered 验证后台编码 panic 被 encodePipeline 恢复
// 并转为 ErrEncodeBad 交付，不杀进程、不使收割方永久等待。
func TestAsyncEncodePanicRecovered(t *testing.T) {
	aus := loadAUs(t, "realworld_720p.h265")
	tr := New(Options{GOP: 30, AsyncEncode: true})
	tr.encodeHook = func(f yuvFrame, w, h int) ([]byte, error) {
		panic("编码器内部异常")
	}
	var err error
	for i := 0; i < 3; i++ {
		_, err = tr.FeedTagged(aus[i], uint64(i+1))
		if err != nil {
			break
		}
	}
	if !errors.Is(err, ErrEncodeBad) {
		t.Fatalf("panic 应转为 ErrEncodeBad, 得到 %v", err)
	}
	if err := tr.Close(); !errors.Is(err, ErrEncodeBad) {
		t.Fatalf("panic 后 Close 应返回编码异常: %v", err)
	}
}

// TestDecoderThreadsNorm 验证 DecoderThreads 归一：默认/非法值取 1，正值保留。
func TestDecoderThreadsNorm(t *testing.T) {
	cases := []struct{ in, want int }{
		{0, 1}, {-3, 1}, {1, 1}, {4, 4},
	}
	for _, tc := range cases {
		o := Options{DecoderThreads: tc.in}
		o.norm()
		if o.DecoderThreads != tc.want {
			t.Fatalf("DecoderThreads %d 归一为 %d, 期望 %d", tc.in, o.DecoderThreads, tc.want)
		}
	}
}

// TestDecoderThreadsWPPSameOutput 验证真实 WPP 码流在 1/4 解码线程下
// 转码产物逐字节一致(多线程仅重叠执行,不改变解码结果)。
func TestDecoderThreadsWPPSameOutput(t *testing.T) {
	run := func(threads int) [][]byte {
		tr := New(Options{GOP: 15, DecoderThreads: threads})
		stream, err := os.ReadFile(filepath.Join("..", "hevc", "testdata", "wpp_ctu16.h265"))
		if err != nil {
			t.Fatal(err)
		}
		out, err := tr.Feed(stream)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, tr.Flush()...)
		if tr.Err() != nil {
			t.Fatal(tr.Err())
		}
		if len(out) == 0 {
			t.Fatal("WPP 素材无输出帧")
		}
		return out
	}
	serial, parallel := run(1), run(4)
	if len(serial) != len(parallel) {
		t.Fatalf("帧数不符: %d vs %d", len(serial), len(parallel))
	}
	for i := range serial {
		if !bytes.Equal(serial[i], parallel[i]) {
			t.Fatalf("4 线程解码第 %d 帧与串行不一致", i)
		}
	}
}

// usage 进程级资源用量(墙钟 + CPU)。
type usage struct {
	wall time.Duration
	cpu  time.Duration
}

// measure 执行 fn 并返回其墙钟与进程 CPU 时间(用户+内核)。
func measure(fn func()) usage {
	var ru0, ru1 syscall.Rusage
	syscall.Getrusage(syscall.RUSAGE_SELF, &ru0)
	start := time.Now()
	fn()
	u := usage{wall: time.Since(start)}
	syscall.Getrusage(syscall.RUSAGE_SELF, &ru1)
	cpuOf := func(r syscall.Rusage) time.Duration {
		return time.Duration(r.Utime.Sec)*time.Second + time.Duration(r.Utime.Usec)*time.Microsecond +
			time.Duration(r.Stime.Sec)*time.Second + time.Duration(r.Stime.Usec)*time.Microsecond
	}
	u.cpu = cpuOf(ru1) - cpuOf(ru0)
	return u
}

// TestAsync90AURealMaterialShortTest 真实素材 90AU 短测：逐 AU 对比
// 异步与同步字节码流,并量化墙钟/CPU 收益(默认跑,-short 跳过计时部分)。
func TestAsync90AURealMaterialShortTest(t *testing.T) {
	base := loadAUs(t, "realworld_720p.h265")
	var aus [][]byte
	for round := 0; round < 9; round++ {
		aus = append(aus, base...)
	}
	if len(aus) != 90 {
		t.Fatalf("素材构造错误: %d AU", len(aus))
	}
	wantTags, _ := refDecode(t, aus)
	// 字节一致性:90AU 全量对比同步与异步。
	serial := transcodeAUsSync(t, aus, Options{GOP: 60, QP: 28, EncodeSpeed: 8}, wantTags)
	async := transcodeAUsAsync(t, aus, Options{GOP: 60, QP: 28, EncodeSpeed: 8, AsyncEncode: true}, wantTags)
	if len(async) != len(serial) {
		t.Fatalf("90AU 帧数不符: 异步 %d vs 同步 %d", len(async), len(serial))
	}
	for i := range serial {
		if !bytes.Equal(serial[i], async[i]) {
			t.Fatalf("90AU 异步第 %d 帧与同步不一致", i)
		}
	}
	if testing.Short() {
		t.Skip("short 模式跳过计时")
	}
	// 计时对比:串行编码为最重路径,异步与同步流水线对比跨 Feed 重叠收益。
	runAsync := func() {
		tr := New(Options{GOP: 60, QP: 28, EncodeSpeed: 8, AsyncEncode: true})
		for _, au := range aus {
			if _, err := tr.Feed(au); err != nil {
				t.Fatal(err)
			}
		}
		tr.Flush()
		if tr.Err() != nil {
			t.Fatal(tr.Err())
		}
	}
	runSync := func() {
		tr := New(Options{GOP: 60, QP: 28, EncodeSpeed: 8, PipelineSet: true, Pipeline: true})
		for _, au := range aus {
			if _, err := tr.Feed(au); err != nil {
				t.Fatal(err)
			}
		}
		tr.Flush()
		if tr.Err() != nil {
			t.Fatal(tr.Err())
		}
	}
	// 预热一次,消除首帧编码器初始化与页错误的噪声。
	runAsync()
	const rounds = 3
	var syncU, asyncU usage
	for i := 0; i < rounds; i++ {
		syncU = measure(runSync)
		asyncU = measure(runAsync)
		t.Logf("round %d: sync wall=%v cpu=%v | async wall=%v cpu=%v | wall 比=%.2f cpu 比=%.2f",
			i, syncU.wall, syncU.cpu, asyncU.wall, asyncU.cpu,
			float64(asyncU.wall)/float64(syncU.wall), float64(asyncU.cpu)/float64(syncU.cpu))
	}
}

// TestDecoderThreadsWPPRealMaterialTiming 量化 384x216、60 帧真实 WPP
// 素材在 1/4 解码线程下的墙钟与 CPU 用量；不将特定机器的收益设为断言。
func TestDecoderThreadsWPPRealMaterialTiming(t *testing.T) {
	if testing.Short() {
		t.Skip("short 模式跳过计时")
	}
	stream, err := os.ReadFile(filepath.Join("..", "hevc", "testdata", "wpp_ctu16.h265"))
	if err != nil {
		t.Fatal(err)
	}
	const runs = 8
	run := func(threads int) usage {
		return measure(func() {
			for i := 0; i < runs; i++ {
				d := &hevc.Decoder{}
				d.Threads(threads)
				for _, nal := range hevc.SplitAnnexB(stream) {
					pics, decodeErr := d.DecodeNAL(nal)
					if decodeErr != nil {
						t.Fatal(decodeErr)
					}
					for _, p := range pics {
						p.Release()
					}
				}
				for _, p := range d.Flush() {
					p.Release()
				}
			}
		})
	}
	run(1) // 预热
	for i := 0; i < 3; i++ {
		u1, u4 := run(1), run(4)
		t.Logf("round %d (%d runs): WPP threads=1 wall=%v cpu=%v | threads=4 wall=%v cpu=%v | wall 比=%.2f cpu 比=%.2f",
			i, runs, u1.wall, u1.cpu, u4.wall, u4.cpu,
			float64(u4.wall)/float64(u1.wall), float64(u4.cpu)/float64(u1.cpu))
	}
}
