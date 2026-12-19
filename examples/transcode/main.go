// 文件说明：从标准输入流式读取 HEVC Annex-B 样本，用固定软件参数转码并向标准输出即时写 H.264。
// 按完整 NAL 边界分块提交并即时写出，适配长文件对照且限制输出缓冲；短样本与整段读入逐字节一致。
package main

import (
	"bufio"
	"io"
	"log"
	"os"

	"github.com/unitedrhino/video/h265/transcode"
)

// chunkTarget 是单次 Feed 的输入块目标字节数；块过大累积输出内存，过小增加流水线边界等待。
const chunkTarget = 512 << 10

// lastAnnexBStart 返回 buf[from:] 中最后一个完整 Annex-B 起始码的起点，包含其前导零字节；没有返回 -1。
func lastAnnexBStart(buf []byte, from int) int {
	for i := len(buf) - 3; i >= from; i-- {
		if buf[i] == 0 && buf[i+1] == 0 && buf[i+2] == 1 {
			start := i
			for start > from && buf[start-1] == 0 {
				start--
			}
			return start
		}
	}
	return -1
}

// writeAccessUnits 立即写出一次 Feed/Flush 返回的 H.264 访问单元，避免在进程中累积整段输出。
func writeAccessUnits(out *bufio.Writer, aus [][]byte) {
	for _, au := range aus {
		if _, err := out.Write(au); err != nil {
			log.Fatal(err)
		}
	}
}

// main 流式读取输入并按 NAL 边界分块转码，保持与整段 Feed 相同的编码参数和输出字节。
func main() {
	t := transcode.New(transcode.Options{
		GOP: 60, QP: 20, QPInter: 27, CABAC: true,
		EncodeSpeed: 8, PreferSkip: true, SkipSAD: true, SliceCount: 4,
	})
	in := bufio.NewReaderSize(os.Stdin, 1<<20)
	out := bufio.NewWriterSize(os.Stdout, 1<<20)
	buf := make([]byte, 0, chunkTarget*2) // 只保存当前未提交的完整 NAL 与下一块输入。
	tmp := make([]byte, 64<<10)
	for {
		n, readErr := in.Read(tmp)
		if n > 0 {
			buf = append(buf, tmp[:n]...)
			for len(buf) > chunkTarget {
				// 切点位于起始码前，保证本块是若干完整 NAL，剩余从下一 NAL 起始码开始。
				cut := lastAnnexBStart(buf, chunkTarget/2)
				if cut <= 0 {
					// 未有足够远的第二个起始码，继续累积直到完整 NAL 边界。
					break
				}
				aus, err := t.Feed(buf[:cut])
				if err != nil {
					log.Fatal(err)
				}
				writeAccessUnits(out, aus)
				copy(buf, buf[cut:])
				buf = buf[:len(buf)-cut]
			}
		}
		if readErr != nil {
			if readErr != io.EOF {
				log.Fatal(readErr)
			}
			break
		}
	}
	if len(buf) > 0 {
		aus, err := t.Feed(buf)
		if err != nil {
			log.Fatal(err)
		}
		writeAccessUnits(out, aus)
	}
	writeAccessUnits(out, t.Flush())
	if err := t.Err(); err != nil {
		log.Fatal(err)
	}
	if err := out.Flush(); err != nil {
		log.Fatal(err)
	}
}
