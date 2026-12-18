package h264enc

import (
	"bytes"
	"fmt"
	"os/exec"
	"strings"
	"testing"
)

// parallelSliceInfo 保存测试解析出的 slice 边界与去块滤波头字段。
type parallelSliceInfo struct {
	firstMB int  // 当前 slice 的首宏块编号
	idc     byte // disable_deblocking_filter_idc
	typ     byte // NAL unit type
}

// parallelTestFrame 生成确定性的 YUV420 帧，帧号变化用于覆盖帧间参考编码。
func parallelTestFrame(width int, height int, frame int) IoYuv {
	y := make([]byte, width*height)
	u := make([]byte, width*height/4)
	v := make([]byte, width*height/4)
	for row := 0; row < height; row++ {
		for col := 0; col < width; col++ {
			y[row*width+col] = byte((col*7 + row*13 + frame*((col+row)%17) + col*row%29) & 255)
		}
	}
	for row := 0; row < height/2; row++ {
		for col := 0; col < width/2; col++ {
			u[row*width/2+col] = byte((96 + col*3 + row*5 + frame*7) & 255)
			v[row*width/2+col] = byte((160 + col*5 + row*3 - frame*9) & 255)
		}
	}
	return IoYuv{Yuv: [3][]byte{y, u, v}, Stride: [3]int{width, width / 2, width / 2}}
}

// parallelTestFrameWithStride 生成末行仅含有效像素的带跨度 YUV420 测试帧。
func parallelTestFrameWithStride(width int, height int, yStride int, chromaStride int, frame int) IoYuv {
	y := make([]byte, (height-1)*yStride+width)
	u := make([]byte, (height/2-1)*chromaStride+width/2)
	v := make([]byte, (height/2-1)*chromaStride+width/2)
	for row := 0; row < height; row++ {
		for col := 0; col < width; col++ {
			y[row*yStride+col] = byte((col*7 + row*13 + frame*((col+row)%17) + col*row%29) & 255)
		}
	}
	for row := 0; row < height/2; row++ {
		for col := 0; col < width/2; col++ {
			u[row*chromaStride+col] = byte((96 + col*3 + row*5 + frame*7) & 255)
			v[row*chromaStride+col] = byte((160 + col*5 + row*3 - frame*9) & 255)
		}
	}
	return IoYuv{Yuv: [3][]byte{y, u, v}, Stride: [3]int{yStride, chromaStride, chromaStride}}
}

// parallelTestBoundaryMotionFrame 生成高对比移动块，使每帧运动穿过并行 slice 行边界。
func parallelTestBoundaryMotionFrame(width int, height int, frame int) IoYuv {
	const objectWidth, objectHeight = 64, 48
	y := make([]byte, width*height)
	u := make([]byte, width*height/4)
	v := make([]byte, width*height/4)
	objectX := frame * 16 % (width - objectWidth + 1)
	objectY := frame * 16 % (height - objectHeight + 1)
	for row := 0; row < height; row++ {
		for col := 0; col < width; col++ {
			value := 28 + (col*5+row*3+col*row%19)%32
			if col >= objectX && col < objectX+objectWidth && row >= objectY && row < objectY+objectHeight {
				value = 216 + (col+row+frame)%32
			}
			y[row*width+col] = byte(value)
		}
	}
	for row := 0; row < height/2; row++ {
		for col := 0; col < width/2; col++ {
			insideObject := col >= objectX/2 && col < (objectX+objectWidth)/2 &&
				row >= objectY/2 && row < (objectY+objectHeight)/2
			uValue := 80 + (col*3+row*7)%24
			vValue := 160 + (col*7+row*3)%24
			if insideObject {
				uValue = 192 + (col+row+frame)%32
				vValue = 32 + (col*3+row+frame)%32
			}
			u[row*width/2+col] = byte(uValue)
			v[row*width/2+col] = byte(vValue)
		}
	}
	return IoYuv{Yuv: [3][]byte{y, u, v}, Stride: [3]int{width, width / 2, width / 2}}
}

// parallelTestReconstruction 提取编码器重建平面的可见像素，便于比较不同存储模式。
func parallelTestReconstruction(enc *Encoder, width int, height int) [3][]byte {
	var reconstruction [3][]byte
	for plane := range reconstruction {
		planeWidth, planeHeight := width, height
		if plane != 0 {
			planeWidth, planeHeight = width/2, height/2
		}
		storage := &enc.enc.dec
		if enc.enc.param.ConstInputFlag != 0 {
			storage = &enc.enc.ref
		}
		data := storage.Yuv[plane]
		if enc.enc.param.ConstInputFlag != 0 {
			data = data[planeOrigin(storage, plane):]
		}
		stride := storage.Stride[plane]
		reconstruction[plane] = make([]byte, planeWidth*planeHeight)
		for row := 0; row < planeHeight; row++ {
			copy(reconstruction[plane][row*planeWidth:(row+1)*planeWidth], data[row*stride:row*stride+planeWidth])
		}
	}
	return reconstruction
}

// splitParallelNALs 按 Annex-B 起始码提取 NAL 单元，NAL 本体不含起始码。
func splitParallelNALs(stream []byte) [][]byte {
	var starts []int
	for i := 0; i+3 < len(stream); {
		if i+4 <= len(stream) && bytes.Equal(stream[i:i+4], StartCode[:]) {
			starts = append(starts, i)
			i += 4
			continue
		}
		if stream[i] == 0 && stream[i+1] == 0 && stream[i+2] == 1 {
			starts = append(starts, i)
			i += 3
			continue
		}
		i++
	}
	nals := make([][]byte, 0, len(starts))
	for i, start := range starts {
		prefix := 4
		if start+4 > len(stream) || !bytes.Equal(stream[start:start+4], StartCode[:]) {
			prefix = 3
		}
		end := len(stream)
		if i+1 < len(starts) {
			end = starts[i+1]
		}
		nals = append(nals, stream[start+prefix:end])
	}
	return nals
}

// parallelNALSliceInfo 提取 slice NAL 的 first_mb_in_slice、nal_ref_idc 和类型。
func parallelNALSliceInfo(nal []byte) (parallelSliceInfo, bool) {
	if len(nal) < 2 {
		return parallelSliceInfo{}, false
	}
	typ := nal[0] & 31
	if typ != 1 && typ != 5 {
		return parallelSliceInfo{}, false
	}
	rbsp := make([]byte, 0, len(nal)-1)
	zeroes := 0
	for _, b := range nal[1:] {
		if zeroes == 2 && b == 3 {
			zeroes = 0
			continue
		}
		rbsp = append(rbsp, b)
		if b == 0 {
			zeroes++
		} else {
			zeroes = 0
		}
	}
	bitPos := 0
	firstMB, ok := parallelReadUE(rbsp, &bitPos)
	if !ok {
		return parallelSliceInfo{}, false
	}
	sliceType, ok := parallelReadUE(rbsp, &bitPos)
	if !ok {
		return parallelSliceInfo{}, false
	}
	if _, ok = parallelReadUE(rbsp, &bitPos); !ok { // pic_parameter_set_id
		return parallelSliceInfo{}, false
	}
	if _, ok = parallelReadBits(rbsp, &bitPos, 5); !ok { // frame_num
		return parallelSliceInfo{}, false
	}
	if typ == 5 {
		if _, ok = parallelReadUE(rbsp, &bitPos); !ok { // idr_pic_id
			return parallelSliceInfo{}, false
		}
	}
	if sliceType%5 == 0 {
		if _, ok = parallelReadBits(rbsp, &bitPos, 2); !ok { // P slice ref-list flags
			return parallelSliceInfo{}, false
		}
	}
	if typ == 5 {
		if _, ok = parallelReadBits(rbsp, &bitPos, 2); !ok { // IDR dec_ref_pic_marking
			return parallelSliceInfo{}, false
		}
	} else if _, ok = parallelReadBits(rbsp, &bitPos, 1); !ok { // adaptive_ref_pic_marking_mode_flag
		return parallelSliceInfo{}, false
	}
	if _, ok = parallelReadSE(rbsp, &bitPos); !ok { // slice_qp_delta
		return parallelSliceInfo{}, false
	}
	deblockIDC, ok := parallelReadUE(rbsp, &bitPos)
	if !ok {
		return parallelSliceInfo{}, false
	}
	return parallelSliceInfo{firstMB: int(firstMB), idc: byte(deblockIDC), typ: typ}, true
}

// parallelReadBits 从位流中读取固定位宽的无符号值。
func parallelReadBits(data []byte, bitPos *int, count int) (uint32, bool) {
	if count < 0 || *bitPos+count > len(data)*8 {
		return 0, false
	}
	var value uint32
	for i := 0; i < count; i++ {
		value = value<<1 | uint32(data[*bitPos/8]>>uint(7-*bitPos%8)&1)
		(*bitPos)++
	}
	return value, true
}

// parallelReadSE 从位流中读取一个有符号 Exp-Golomb 值。
func parallelReadSE(data []byte, bitPos *int) (int32, bool) {
	codeNum, ok := parallelReadUE(data, bitPos)
	if !ok {
		return 0, false
	}
	if codeNum&1 == 0 {
		return -int32(codeNum / 2), true
	}
	return int32((codeNum + 1) / 2), true
}

// parallelReadUE 从位流中读取一个无符号 Exp-Golomb 值。
func parallelReadUE(data []byte, bitPos *int) (uint32, bool) {
	leadingZeroes := 0
	for {
		if *bitPos >= len(data)*8 {
			return 0, false
		}
		bit := data[*bitPos/8] >> uint(7-*bitPos%8) & 1
		(*bitPos)++
		if bit != 0 {
			break
		}
		leadingZeroes++
		if leadingZeroes > 31 {
			return 0, false
		}
	}
	value := uint32(1)
	for i := 0; i < leadingZeroes; i++ {
		if *bitPos >= len(data)*8 {
			return 0, false
		}
		bit := data[*bitPos/8] >> uint(7-*bitPos%8) & 1
		(*bitPos)++
		value = value<<1 | uint32(bit)
	}
	return value - 1, true
}

// parallelSliceInfos 返回 access unit 中所有 slice NAL 的头字段。
func parallelSliceInfos(stream []byte) []parallelSliceInfo {
	var infos []parallelSliceInfo
	for _, nal := range splitParallelNALs(stream) {
		if info, ok := parallelNALSliceInfo(nal); ok {
			infos = append(infos, info)
		}
	}
	return infos
}

// encodeParallelTestSequence 使用同一输入序列编码并返回完整 Annex-B 码流及每帧的 slice 头。
func encodeParallelTestSequence(t testing.TB, sliceCount int, constInput int, width int, height int, frames int, fineRateControl int, desiredNALUBytes int) ([]byte, [][]parallelSliceInfo) {
	t.Helper()
	enc, err := NewEncoder(CreateParam{
		Width: width, Height: height, GOP: 30, ConstInputFlag: constInput,
		FineRateControlFlag: fineRateControl, SliceCount: sliceCount,
	})
	if err != nil {
		t.Fatal(err)
	}
	stream := make([]byte, 0, width*height*frames/8)
	infos := make([][]parallelSliceInfo, 0, frames)
	run := RunParam{EncodeSpeed: 5, QPMin: 24, QPMax: 24, DesiredNaluBytes: desiredNALUBytes}
	for frame := 0; frame < frames; frame++ {
		yuv := parallelTestFrame(width, height, frame)
		au, err := enc.EncodeFrame(run, yuv)
		if err != nil {
			t.Fatalf("frame %d: %v", frame, err)
		}
		stream = append(stream, au...)
		infos = append(infos, parallelSliceInfos(au))
	}
	return stream, infos
}

// assertParallelSliceHeaders 验证 slice 数量、first_mb_in_slice 边界及 deblock idc。
func assertParallelSliceHeaders(t testing.TB, infos [][]parallelSliceInfo, width int, height int, sliceCount int, idc byte) {
	t.Helper()
	nmbx := (width + 15) / 16
	rowsPerSlice := ((height + 15) / 16) / sliceCount
	for frame, slices := range infos {
		if len(slices) != sliceCount {
			t.Fatalf("frame %d: got %d slices, want %d", frame, len(slices), sliceCount)
		}
		for i, slice := range slices {
			wantFirstMB := i * nmbx * rowsPerSlice
			if slice.firstMB != wantFirstMB {
				t.Fatalf("frame %d slice %d: first_mb_in_slice=%d, want %d", frame, i, slice.firstMB, wantFirstMB)
			}
			if slice.idc != idc {
				t.Fatalf("frame %d slice %d: disable_deblocking_filter_idc=%d, want %d", frame, i, slice.idc, idc)
			}
		}
	}
}

// decodeParallelStream 通过独立 ffmpeg 子进程解码完整的多帧 Annex-B 码流。
func decodeParallelStream(t testing.TB, stream []byte) {
	t.Helper()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg 不可用，跳过独立解码验证")
	}
	cmd := exec.Command(ffmpeg, "-v", "error", "-xerror", "-err_detect", "explode", "-f", "h264", "-i", "pipe:0", "-f", "null", "-")
	cmd.Stdin = bytes.NewReader(stream)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg 解码失败: %v: %s", err, output)
	}
}

// decodeParallelYUV420Frames 使用独立 ffmpeg 解码码流，并按帧拆分紧凑的 YUV420 平面。
func decodeParallelYUV420Frames(t testing.TB, stream []byte, width int, height int) [][3][]byte {
	t.Helper()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg 不可用，跳过重建逐像素比较")
	}
	cmd := exec.Command(ffmpeg, "-v", "error", "-xerror", "-err_detect", "explode", "-threads", "1",
		"-f", "h264", "-i", "pipe:0", "-f", "rawvideo", "-pix_fmt", "yuv420p", "pipe:1")
	cmd.Stdin = bytes.NewReader(stream)
	var decoded, ffmpegErr bytes.Buffer
	cmd.Stdout = &decoded
	cmd.Stderr = &ffmpegErr
	if err := cmd.Run(); err != nil {
		t.Fatalf("ffmpeg 重建帧解码失败: %v: %s", err, ffmpegErr.Bytes())
	}

	frameSize := width * height * 3 / 2
	if len(decoded.Bytes())%frameSize != 0 {
		t.Fatalf("ffmpeg 输出字节数 %d 不是整帧大小 %d 的倍数", len(decoded.Bytes()), frameSize)
	}
	planeSizes := [3]int{width * height, width * height / 4, width * height / 4}
	frameCount := len(decoded.Bytes()) / frameSize
	frames := make([][3][]byte, frameCount)
	for frame := range frames {
		offset := frame * frameSize
		for plane, planeSize := range planeSizes {
			frames[frame][plane] = append([]byte(nil), decoded.Bytes()[offset:offset+planeSize]...)
			offset += planeSize
		}
	}
	return frames
}

// TestParallelSlicesDecodeAndDeterministic 验证 2/4 slice 的多帧边界、确定性与独立 ffmpeg 解码。
func TestParallelSlicesDecodeAndDeterministic(t *testing.T) {
	for _, count := range []int{2, 4} {
		t.Run(fmt.Sprintf("slices_%d", count), func(t *testing.T) {
			stream, infos := encodeParallelTestSequence(t, count, 1, 128, 128, 5, 0, 0)
			assertParallelSliceHeaders(t, infos, 128, 128, count, 2)
			again, _ := encodeParallelTestSequence(t, count, 1, 128, 128, 5, 0, 0)
			if !bytes.Equal(stream, again) {
				t.Fatal("相同输入的并行编码结果不确定")
			}
			decodeParallelStream(t, stream)
		})
	}
}

// TestParallelSlicesBoundaries 验证请求行数不足时回退单 slice，并验证可分区的最小有效尺寸。
func TestParallelSlicesBoundaries(t *testing.T) {
	for _, test := range []struct {
		name       string
		height     int
		count      int
		wantSlices int
		wantIDc    byte
	}{
		{name: "one_row_fallback", height: 16, count: 4, wantSlices: 1, wantIDc: 0},
		{name: "three_rows_fallback", height: 48, count: 4, wantSlices: 1, wantIDc: 0},
		{name: "two_rows_two_slices", height: 32, count: 2, wantSlices: 2, wantIDc: 2},
		{name: "four_rows_four_slices", height: 64, count: 4, wantSlices: 4, wantIDc: 2},
		{name: "uneven_five_rows_four_slices", height: 80, count: 4, wantSlices: 4, wantIDc: 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, infos := encodeParallelTestSequence(t, test.count, 1, 64, test.height, 2, 0, 0)
			assertParallelSliceHeaders(t, infos, 64, test.height, test.wantSlices, test.wantIDc)
		})
	}
	if _, err := NewEncoder(CreateParam{Width: 64, Height: 64, SliceCount: 3}); err == nil {
		t.Fatal("SliceCount=3 should be rejected")
	}
}

// TestParallelSlicesFallbackAndDefaultRegression 验证不安全选项回退及默认单 slice 输出不变。
func TestParallelSlicesFallbackAndDefaultRegression(t *testing.T) {
	defaultStream, defaultInfos := encodeParallelTestSequence(t, 0, 1, 64, 64, 3, 0, 0)
	singleStream, singleInfos := encodeParallelTestSequence(t, 1, 1, 64, 64, 3, 0, 0)
	if !bytes.Equal(defaultStream, singleStream) {
		t.Fatal("默认单 slice 与显式单 slice 输出不一致")
	}
	assertParallelSliceHeaders(t, defaultInfos, 64, 64, 1, 0)
	assertParallelSliceHeaders(t, singleInfos, 64, 64, 1, 0)

	_, fineInfos := encodeParallelTestSequence(t, 2, 1, 64, 64, 2, 1, 0)
	assertParallelSliceHeaders(t, fineInfos, 64, 64, 1, 0)

	_, naluInfos := encodeParallelTestSequence(t, 4, 1, 64, 64, 2, 0, 96)
	for frame, slices := range naluInfos {
		if len(slices) == 0 {
			t.Fatalf("frame %d: no slice NAL emitted", frame)
		}
		for i, slice := range slices {
			if slice.idc != 0 {
				t.Fatalf("frame %d slice %d: unsafe NAL-size option used parallel deblock idc %d", frame, i, slice.idc)
			}
		}
	}
}

// TestParallelSlicesInPlaceReconstruction 验证分区去块重建在输入复用与独立缓冲模式下一致。
func TestParallelSlicesInPlaceReconstruction(t *testing.T) {
	const width, height = 128, 128
	param := CreateParam{Width: width, Height: height, GOP: 30, SliceCount: 4}
	inPlace, err := NewEncoder(param)
	if err != nil {
		t.Fatal(err)
	}
	param.ConstInputFlag = 1
	buffered, err := NewEncoder(param)
	if err != nil {
		t.Fatal(err)
	}

	run := RunParam{EncodeSpeed: 5, QPMin: 24, QPMax: 24}
	infos := make([][]parallelSliceInfo, 0, 4)
	for frame := 0; frame < 4; frame++ {
		inPlaceAU, err := inPlace.EncodeFrame(run, parallelTestFrame(width, height, frame))
		if err != nil {
			t.Fatalf("in-place frame %d: %v", frame, err)
		}
		bufferedAU, err := buffered.EncodeFrame(run, parallelTestFrame(width, height, frame))
		if err != nil {
			t.Fatalf("buffered frame %d: %v", frame, err)
		}
		if !bytes.Equal(inPlaceAU, bufferedAU) {
			t.Fatalf("frame %d: input reuse changed encoded output", frame)
		}
		infos = append(infos, parallelSliceInfos(inPlaceAU))

		inPlaceRecon := parallelTestReconstruction(inPlace, width, height)
		bufferedRecon := parallelTestReconstruction(buffered, width, height)
		for plane := range inPlaceRecon {
			if !bytes.Equal(inPlaceRecon[plane], bufferedRecon[plane]) {
				t.Fatalf("frame %d plane %d: deblock reconstruction differs", frame, plane)
			}
		}
	}
	assertParallelSliceHeaders(t, infos, width, height, 4, 2)
}

// TestParallelSlicesReconstructionMatchesFFmpeg 比较不同 slice 与输入存储模式下的连续重建帧。
func TestParallelSlicesReconstructionMatchesFFmpeg(t *testing.T) {
	const width, height, frameCount = 128, 128, 5
	const vbvSizeBytes, desiredFrameBytes = 1 << 20, 768
	for _, sliceCount := range []int{2, 4} {
		for _, constInput := range []int{0, 1} {
			t.Run(fmt.Sprintf("slices_%d/const_input_%d", sliceCount, constInput), func(t *testing.T) {
				enc, err := NewEncoder(CreateParam{
					Width: width, Height: height, GOP: 30, SliceCount: sliceCount,
					ConstInputFlag: constInput, FineRateControlFlag: 0, VBVSizeBytes: vbvSizeBytes,
				})
				if err != nil {
					t.Fatal(err)
				}
				run := RunParam{EncodeSpeed: 5, QPMin: 24, QPMax: 40, DesiredFrameBytes: desiredFrameBytes}
				var stream bytes.Buffer
				reconstructions := make([][3][]byte, 0, frameCount)
				infos := make([][]parallelSliceInfo, 0, frameCount)
				wantVBVBits := 0
				for frame := 0; frame < frameCount; frame++ {
					au, err := enc.EncodeFrame(run, parallelTestBoundaryMotionFrame(width, height, frame))
					if err != nil {
						t.Fatalf("frame %d: %v", frame, err)
					}
					stream.Write(au)
					reconstructions = append(reconstructions, parallelTestReconstruction(enc, width, height))
					infos = append(infos, parallelSliceInfos(au))
					if enc.enc.speed.disableDeblock != 0 {
						t.Fatalf("frame %d: deblocking unexpectedly disabled", frame)
					}

					wantVBVBits += (len(au) - desiredFrameBytes) * 8
					if wantVBVBits < 0 {
						wantVBVBits = 0
					}
					if wantVBVBits > vbvSizeBytes*8 {
						wantVBVBits = vbvSizeBytes * 8
					}
					if enc.enc.rc.vbvBits != wantVBVBits {
						t.Fatalf("frame %d: vbvBits=%d, want frame-level %d", frame, enc.enc.rc.vbvBits, wantVBVBits)
					}
				}

				assertParallelSliceHeaders(t, infos, width, height, sliceCount, 2)
				decoded := decodeParallelYUV420Frames(t, stream.Bytes(), width, height)
				if len(decoded) != frameCount {
					t.Fatalf("ffmpeg decoded %d frames, want %d", len(decoded), frameCount)
				}
				for frame := range reconstructions {
					for plane := range reconstructions[frame] {
						want := reconstructions[frame][plane]
						got := decoded[frame][plane]
						if !bytes.Equal(got, want) {
							if len(got) != len(want) {
								t.Fatalf("frame %d plane %d: ffmpeg length=%d, encoder reconstruction length=%d", frame, plane, len(got), len(want))
							}
							for pixel := range want {
								if got[pixel] != want[pixel] {
									t.Fatalf("frame %d plane %d pixel %d: ffmpeg=%d, encoder reconstruction=%d", frame, plane, pixel, got[pixel], want[pixel])
								}
							}
						}
					}
				}
			})
		}
	}
}

// TestParallelSlicesFrameRateControlSummary 验证并行输出按整帧字节数只结算一次 VBV 水位。
func TestParallelSlicesFrameRateControlSummary(t *testing.T) {
	const desiredFrameBytes = 32
	const vbvSizeBytes = 1 << 20
	enc, err := NewEncoder(CreateParam{
		Width: 128, Height: 128, GOP: 30, ConstInputFlag: 1,
		VBVSizeBytes: vbvSizeBytes, SliceCount: 4,
	})
	if err != nil {
		t.Fatal(err)
	}
	run := RunParam{EncodeSpeed: 5, QPMin: 24, QPMax: 24, DesiredFrameBytes: desiredFrameBytes}
	wantVBVBits := 0
	for frame := 0; frame < 3; frame++ {
		au, err := enc.EncodeFrame(run, parallelTestFrame(128, 128, frame))
		if err != nil {
			t.Fatalf("frame %d: %v", frame, err)
		}
		wantVBVBits += (len(au) - desiredFrameBytes) * 8
		if wantVBVBits < 0 {
			wantVBVBits = 0
		}
		if wantVBVBits > vbvSizeBytes*8 {
			wantVBVBits = vbvSizeBytes * 8
		}
		if enc.enc.rc.vbvBits != wantVBVBits {
			t.Fatalf("frame %d: vbvBits=%d, want frame-summed %d", frame, enc.enc.rc.vbvBits, wantVBVBits)
		}
	}
}

// TestParallelSlicesConstInputZeroMinimumPlaneLengths 验证最末行只含有效像素时串行与并行均可编码。
func TestParallelSlicesConstInputZeroMinimumPlaneLengths(t *testing.T) {
	const width = 64
	for _, test := range []struct {
		name       string
		height     int
		sliceCount int
	}{
		{name: "serial", height: 64, sliceCount: 1},
		{name: "two_slices", height: 32, sliceCount: 2},
		{name: "uneven_four_slices", height: 80, sliceCount: 4},
	} {
		t.Run(test.name, func(t *testing.T) {
			enc, err := NewEncoder(CreateParam{Width: width, Height: test.height, GOP: 30, ConstInputFlag: 0, SliceCount: test.sliceCount})
			if err != nil {
				t.Fatal(err)
			}
			frame := parallelTestFrameWithStride(width, test.height, 80, 40, 0)
			au, err := enc.EncodeFrame(RunParam{EncodeSpeed: 5, QPMin: 24, QPMax: 24}, frame)
			if err != nil {
				t.Fatalf("EncodeFrame: %v", err)
			}
			if len(au) == 0 {
				t.Fatal("编码结果为空")
			}
			tight, err := NewEncoder(CreateParam{Width: width, Height: test.height, GOP: 30, ConstInputFlag: 0, SliceCount: test.sliceCount})
			if err != nil {
				t.Fatal(err)
			}
			tightAU, err := tight.EncodeFrame(RunParam{EncodeSpeed: 5, QPMin: 24, QPMax: 24}, parallelTestFrame(width, test.height, 0))
			if err != nil {
				t.Fatalf("tight EncodeFrame: %v", err)
			}
			if !bytes.Equal(au, tightAU) {
				t.Fatal("最小长度输入与完整 stride 输入的码流不一致")
			}
		})
	}
}

// TestParallelSlicesConstInputZeroShortPlanesPreserveFailureSemantics 验证短平面仍按原串行读写路径失败，worker panic 转为错误。
func TestParallelSlicesConstInputZeroShortPlanesPreserveFailureSemantics(t *testing.T) {
	const width, height = 64, 64
	for plane := range 3 {
		for _, short := range []struct {
			name   string
			length int
		}{
			{name: "one_byte_short", length: -1},
			{name: "empty", length: 0},
		} {
			t.Run(fmt.Sprintf("plane_%d/%s", plane, short.name), func(t *testing.T) {
				serialFrame := parallelTestFrameWithStride(width, height, 80, 40, 0)
				parallelFrame := parallelTestFrameWithStride(width, height, 80, 40, 0)
				if short.length < 0 {
					serialFrame.Yuv[plane] = serialFrame.Yuv[plane][:len(serialFrame.Yuv[plane])-1]
					parallelFrame.Yuv[plane] = parallelFrame.Yuv[plane][:len(parallelFrame.Yuv[plane])-1]
				} else {
					serialFrame.Yuv[plane] = serialFrame.Yuv[plane][:short.length]
					parallelFrame.Yuv[plane] = parallelFrame.Yuv[plane][:short.length]
				}

				serial, err := NewEncoder(CreateParam{Width: width, Height: height, GOP: 30, ConstInputFlag: 0, SliceCount: 1})
				if err != nil {
					t.Fatal(err)
				}
				var serialPanicked any
				func() {
					defer func() { serialPanicked = recover() }()
					_, _ = serial.EncodeFrame(RunParam{EncodeSpeed: 5, QPMin: 24, QPMax: 24}, serialFrame)
				}()
				if serialPanicked == nil {
					t.Fatal("短平面不再触发原串行读写失败")
				}

				parallel, err := NewEncoder(CreateParam{Width: width, Height: height, GOP: 30, ConstInputFlag: 0, SliceCount: 4})
				if err != nil {
					t.Fatal(err)
				}
				_, err = parallel.EncodeFrame(RunParam{EncodeSpeed: 5, QPMin: 24, QPMax: 24}, parallelFrame)
				if err == nil || !strings.Contains(err.Error(), "slice worker panic") {
					t.Fatalf("短平面错误=%v，期望 worker panic 错误", err)
				}
			})
		}
	}
}

// TestParallelSlicesReuseAfterPanic 验证 slice worker panic 后复用缓冲与新分配缓冲的输出一致。
func TestParallelSlicesReuseAfterPanic(t *testing.T) {
	const width, height = 64, 64
	param := CreateParam{Width: width, Height: height, GOP: 30, SliceCount: 4}
	reused, err := NewEncoder(param)
	if err != nil {
		t.Fatal(err)
	}
	control, err := NewEncoder(param)
	if err != nil {
		t.Fatal(err)
	}
	run := RunParam{EncodeSpeed: 5, QPMin: 24, QPMax: 24}
	badReused := parallelTestFrameWithStride(width, height, 80, 40, 0)
	badControl := parallelTestFrameWithStride(width, height, 80, 40, 0)
	badReused.Yuv[1] = badReused.Yuv[1][:len(badReused.Yuv[1])-1]
	badControl.Yuv[1] = badControl.Yuv[1][:len(badControl.Yuv[1])-1]
	if _, err := reused.EncodeFrame(run, badReused); err == nil || !strings.Contains(err.Error(), "slice worker panic") {
		t.Fatalf("reuse encoder short-plane error=%v, want slice worker panic", err)
	}
	if _, err := control.EncodeFrame(run, badControl); err == nil || !strings.Contains(err.Error(), "slice worker panic") {
		t.Fatalf("control encoder short-plane error=%v, want slice worker panic", err)
	}

	var stream bytes.Buffer
	for frame := 0; frame < 2; frame++ {
		input := parallelTestFrame(width, height, frame)
		reusedAU, err := reused.EncodeFrame(run, input)
		if err != nil {
			t.Fatalf("reused encoder frame %d: %v", frame, err)
		}
		control.enc.sliceWorkers = nil
		control.enc.sliceWorkerErrs = nil
		controlAU, err := control.EncodeFrame(run, parallelTestFrame(width, height, frame))
		if err != nil {
			t.Fatalf("fresh-worker control frame %d: %v", frame, err)
		}
		if !bytes.Equal(reusedAU, controlAU) {
			t.Fatalf("frame %d: reused worker buffers changed output after panic", frame)
		}
		if slices := len(parallelSliceInfos(reusedAU)); slices != 4 {
			t.Fatalf("frame %d: got %d slices after panic, want 4", frame, slices)
		}
		stream.Write(reusedAU)
	}
	decodeParallelStream(t, stream.Bytes())
}

// TestParallelMVClustersReplayInRasterOrder 验证 worker 的逐宏块更新按 slice 行序重放到帧级状态。
func TestParallelMVClustersReplayInRasterOrder(t *testing.T) {
	initial := [2]Point{{X: 24, Y: -8}, {X: -72, Y: 16}}
	workers := make([]encoderT, 3)
	for worker := range workers {
		for i := 0; i < 96; i++ {
			workers[worker].slice.mvClusterUpdates = append(workers[worker].slice.mvClusterUpdates, Point{
				X: int16((worker-1)*48 + i%7*4),
				Y: int16((2-worker)*12 - i%5*4),
			})
		}
	}

	got := &encoderT{mvClusters: initial}
	mergeParallelMVClusters(got, workers)

	want := &encoderT{mvClusters: initial}
	for worker := range workers {
		for _, mv := range workers[worker].slice.mvClusterUpdates {
			mvClustersUpdate(want, mv)
		}
	}
	if got.mvClusters != want.mvClusters {
		t.Fatalf("merged MV clusters=%v, want raster replay %v", got.mvClusters, want.mvClusters)
	}
}

// BenchmarkEncode1080pSlices 对比 1080p 输入下单 slice 与 2/4 固定行 slice 编码吞吐。
func BenchmarkEncode1080pSlices(b *testing.B) {
	for _, count := range []int{1, 2, 4} {
		b.Run(fmt.Sprintf("slices_%d", count), func(b *testing.B) {
			const width, height = 1920, 1080
			enc, err := NewEncoder(CreateParam{Width: width, Height: height, GOP: 60, ConstInputFlag: 1, SliceCount: count})
			if err != nil {
				b.Fatal(err)
			}
			frames := []IoYuv{parallelTestFrame(width, height, 0), parallelTestFrame(width, height, 1)}
			run := RunParam{EncodeSpeed: 8, QPMin: 28, QPMax: 28}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := enc.EncodeFrame(run, frames[i&1]); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
