// 文件说明：从标准输入读取短 HEVC Annex-B 样本，用固定软件参数转码并向标准输出写 H.264。
// 本例整段读入以复现 PERFORMANCE.md 的文件对照，直播应按访问单元持续提交。
package main

import (
	"io"
	"log"
	"os"

	"github.com/unitedrhino/video/h265/transcode"
)

// main 使用相同的编码参数完成一次文件对照，出错时输出诊断并以非零状态退出。
func main() {
	data, err := io.ReadAll(os.Stdin)
	if err != nil {
		log.Fatal(err)
	}
	t := transcode.New(transcode.Options{
		GOP: 60, QP: 20, QPInter: 27, CABAC: true,
		EncodeSpeed: 8, PreferSkip: true, SkipSAD: true, SliceCount: 4,
	})
	out, err := t.Feed(data)
	if err != nil {
		log.Fatal(err)
	}
	out = append(out, t.Flush()...)
	if err := t.Err(); err != nil {
		log.Fatal(err)
	}
	if len(out) == 0 {
		log.Fatal("no decoded pictures")
	}
	for _, au := range out {
		if _, err := os.Stdout.Write(au); err != nil {
			log.Fatal(err)
		}
	}
}
