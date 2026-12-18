package h264enc

// NAL 封装:把比特流组装为 H.264 Annex-B 裸流的 NAL 单元。
//
// 对应 minih264 的 nal_start/nal_end/nal_put_esc:
// 每个 NAL = 4 字节起始码 00 00 00 01 + 1 字节 NAL header + RBSP(EP3B 转义后)。
// C 版为对齐位缓冲在起始码后插入的填充字节不进入最终输出,Go 版按字节输出天然不存在该差异。

// StartCode Annex-B 起始码。
var StartCode = [4]byte{0, 0, 0, 1}

// NALWriter 负责把若干 NAL 依序写入同一条输出流。
//
// 使用顺序:Start(hdr) → 经 Bits() 写入码流内容 → End() 落盘当前 NAL;
// 可循环多次产出连续 NAL。
type NALWriter struct {
	out      []byte // 完整输出流(调用方持有起始容量,内部复用)
	nalStart int    // 当前 NAL 在 out 中的起始偏移
	bw       BitWriter
}

// NewNALWriter 创建 NAL 写器,dst 为初始输出缓冲(可为 nil),调用方可持有 dst 继续追加。
func NewNALWriter(dst []byte) *NALWriter {
	return &NALWriter{out: dst}
}

// Start 开始一个新 NAL:nalHdr 为 NAL header 单字节(如 SPS=0x67、PPS=0x68、IDR slice=0x65)。
func (w *NALWriter) Start(nalHdr byte) {
	w.nalStart = len(w.out)
	w.out = append(w.out, StartCode[:]...)
	w.out = append(w.out, nalHdr)
	w.bw.Reset()
}

// Bits 返回当前 NAL 的位流写器,上层通过它写入 U/UE/SE 等语法元素。
func (w *NALWriter) Bits() *BitWriter { return &w.bw }

// End 结束当前 NAL:写 rbsp_stop_one_bit、字节对齐,再做 emulation prevention 转义后落盘。
func (w *NALWriter) End() {
	w.bw.PutBits(1, 1) // rbsp_stop_one_bit,等价 C 的 U1(1)
	w.bw.ByteAlign()
	w.out = appendEP3B(w.out, w.bw.Bytes())
}

// AppendRBSP 追加已完成字节对齐的 RBSP，不再补写 rbsp_stop_one_bit。
// CABAC 的终止位由熵编码器负责，调用方在 Flush 后使用本方法落盘。
func (w *NALWriter) AppendRBSP(rbsp []byte) {
	w.out = appendEP3B(w.out, rbsp)
}

// Bytes 返回目前累计的完整 Annex-B 输出流。
func (w *NALWriter) Bytes() []byte { return w.out }

// CurNAL 返回当前(最近一次 Start 之后)的 NAL 字节范围,仅供回调/统计使用。
func (w *NALWriter) CurNAL() []byte { return w.out[w.nalStart:] }

// appendEP3B 把 RBSP 追加到 dst,插入 emulation prevention 字节:
// 连续两个 0x00 后紧跟 ≤0x03 的字节时,在其间插入 0x03,避免产出伪起始码。
// 逻辑与 minih264 的 nal_count_esc + nal_put_esc 一致(末尾独立的 00 00 不插)。
func appendEP3B(dst, rbsp []byte) []byte {
	cntz := 0
	for _, b := range rbsp {
		if cntz == 2 && b <= 3 {
			dst = append(dst, 3)
			cntz = 0
		}
		if b == 0 {
			cntz++
		} else {
			cntz = 0
		}
		dst = append(dst, b)
	}
	return dst
}
