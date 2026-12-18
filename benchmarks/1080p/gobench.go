// 文件说明：逐 HEVC 访问单元读取 Annex-B 输入并并行转码为 H.264 文件，供公开复测。
// 每路流独立打开输入、维护转码器状态并立即写出产物，避免缓存整段文件。
package main

import (
	"bufio"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"

	"github.com/unitedrhino/video/h265/transcode"
)

// maxAccessUnitSize 限制单个访问单元的最大扫描缓冲，防止异常输入无限占用内存。
const maxAccessUnitSize = 256 << 20

// accessUnitSplit 按 Annex-B 中下一枚 HEVC AUD 分割扫描器输入。
// 返回的每个 token 从 AUD 开始；Scanner 会在缓冲区不足时保留未决尾部。
func accessUnitSplit(data []byte, atEOF bool) (advance int, token []byte, err error) {
	firstAUD := -1
	for i := 0; i+5 < len(data); i++ {
		start := 0
		if data[i] == 0 && data[i+1] == 0 && data[i+2] == 0 && data[i+3] == 1 {
			start = 4
		} else if data[i] == 0 && data[i+1] == 0 && data[i+2] == 1 {
			start = 3
		} else {
			continue
		}
		if i+start+1 >= len(data) {
			continue
		}
		// HEVC NAL unit type 位于首字节的 bit 1..6，AUD 的类型值为 35。
		if (data[i+start]>>1)&0x3f != 35 || data[i+start+1]&7 == 0 {
			continue
		}
		if firstAUD < 0 {
			firstAUD = i
			// 四字节起始码的后三字节也能匹配，跳过已确认的头部。
			i += start + 1
			continue
		}
		return i, data[firstAUD:i], nil
	}
	if atEOF {
		if firstAUD >= 0 && len(data) > firstAUD {
			return len(data), data[firstAUD:], nil
		}
		if len(data) != 0 {
			return len(data), nil, errors.New("输入尾部存在不属于 AUD 访问单元的数据")
		}
		return 0, nil, nil
	}
	if firstAUD > 0 {
		return firstAUD, nil, nil
	}
	if firstAUD == 0 {
		// 保留当前 AU，并让 Scanner 按需扩大缓冲区，直到发现下一枚 AUD。
		return 0, nil, nil
	}
	// 仅保留可能构成跨缓冲区起始码和 AUD 头的尾部字节。
	if len(data) > 6 {
		return len(data) - 6, nil, nil
	}
	return 0, nil, nil
}

// runTranscode 独立处理一路输入输出，返回输入与输出访问单元数。
func runTranscode(inputPath, outputPath string) (inputFrames, outputFrames int, err error) {
	input, err := os.Open(inputPath)
	if err != nil {
		return 0, 0, fmt.Errorf("打开输入 %q: %w", inputPath, err)
	}
	defer func() {
		if closeErr := input.Close(); err == nil && closeErr != nil {
			err = fmt.Errorf("关闭输入 %q: %w", inputPath, closeErr)
		}
	}()

	output, err := os.Create(outputPath)
	if err != nil {
		return 0, 0, fmt.Errorf("创建输出 %q: %w", outputPath, err)
	}
	defer func() {
		if closeErr := output.Close(); err == nil && closeErr != nil {
			err = fmt.Errorf("关闭输出 %q: %w", outputPath, closeErr)
		}
	}()

	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 64*1024), maxAccessUnitSize)
	scanner.Split(accessUnitSplit)
	converter := transcode.New(transcode.Options{
		GOP: 60, QP: 20, QPInter: 27, CABAC: true,
		EncodeSpeed: 8, PreferSkip: true, SkipSAD: true, SliceCount: 1,
		DecoderThreads: 1, PipelineSet: true, Pipeline: false,
	})

	write := func(accessUnits [][]byte) error {
		for _, accessUnit := range accessUnits {
			n, writeErr := output.Write(accessUnit)
			if writeErr != nil {
				return fmt.Errorf("写输出 %q: %w", outputPath, writeErr)
			}
			if n != len(accessUnit) {
				return fmt.Errorf("写输出 %q: 短写 %d/%d 字节", outputPath, n, len(accessUnit))
			}
			outputFrames++
		}
		return nil
	}

	for scanner.Scan() {
		inputFrames++
		accessUnits, feedErr := converter.Feed(scanner.Bytes())
		if feedErr != nil {
			return inputFrames, outputFrames, fmt.Errorf("处理第 %d 个输入 AU: %w", inputFrames, feedErr)
		}
		if err = write(accessUnits); err != nil {
			return inputFrames, outputFrames, err
		}
	}
	if scanErr := scanner.Err(); scanErr != nil {
		return inputFrames, outputFrames, fmt.Errorf("读取输入 %q: %w", inputPath, scanErr)
	}
	if inputFrames == 0 {
		return 0, 0, errors.New("输入中没有找到 AUD 访问单元")
	}
	if err = write(converter.Flush()); err != nil {
		return inputFrames, outputFrames, err
	}
	if transcodeErr := converter.Err(); transcodeErr != nil {
		return inputFrames, outputFrames, fmt.Errorf("刷新转码器: %w", transcodeErr)
	}
	if inputFrames != outputFrames {
		return inputFrames, outputFrames, fmt.Errorf("输入输出帧数不一致: %d != %d", inputFrames, outputFrames)
	}
	return inputFrames, outputFrames, nil
}

// main 为每个输出路径启动一路并行转码，任一路失败或帧数不一致时以非零状态退出。
func main() {
	if len(os.Args) < 3 {
		log.Fatalf("用法: %s input.h265 output1.h264 [output2.h264 ...]", filepath.Base(os.Args[0]))
	}

	inputPath := os.Args[1]
	outputs := os.Args[2:]
	inputAbs, err := filepath.Abs(inputPath)
	if err != nil {
		log.Fatalf("解析输入路径: %v", err)
	}
	seen := map[string]bool{inputAbs: true}
	for _, outputPath := range outputs {
		outputAbs, absErr := filepath.Abs(outputPath)
		if absErr != nil {
			log.Fatalf("解析输出路径 %q: %v", outputPath, absErr)
		}
		if seen[outputAbs] {
			log.Fatalf("输入与输出路径必须互异，且输出路径不能重复: %q", outputPath)
		}
		seen[outputAbs] = true
	}

	type result struct {
		path          string
		input, output int
		err           error
	}
	results := make(chan result, len(outputs))
	var workers sync.WaitGroup
	for _, outputPath := range outputs {
		outputPath := outputPath
		workers.Add(1)
		go func() {
			defer workers.Done()
			inFrames, outFrames, runErr := runTranscode(inputPath, outputPath)
			results <- result{path: outputPath, input: inFrames, output: outFrames, err: runErr}
		}()
	}
	workers.Wait()
	close(results)

	failed := false
	for item := range results {
		fmt.Fprintf(os.Stderr, "%s: 输入帧数=%d 输出帧数=%d\n", item.path, item.input, item.output)
		if item.err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", item.path, item.err)
			failed = true
		}
	}
	if failed {
		os.Exit(1)
	}
}
