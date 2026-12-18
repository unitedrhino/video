package h264enc

import (
	"errors"
	"fmt"
	"sync"
)

// runSliceWorker 在新协程执行单个行 slice 编码，并兜底恢复 panic；
// 编码任务内部由 encodeSliceSafely 将 panic 转为错误返回，此处仅防止进程退出。
func runSliceWorker(fn func()) {
	go func() {
		defer func() { _ = recover() }()
		fn()
	}()
}

// resetSliceStorage 将 buffer 调整为 length 个零值元素，容量不足时分配新数组；返回已清零的切片。
func resetSliceStorage[T any](buffer []T, length int) []T {
	if cap(buffer) < length {
		return make([]T, length)
	}
	buffer = buffer[:length]
	clear(buffer)
	return buffer
}

// reuseSliceCapacity 保留 buffer 的底层数组并返回空切片，容量不足时分配指定容量。
func reuseSliceCapacity[T any](buffer []T, capacity int) []T {
	if cap(buffer) < capacity {
		return make([]T, 0, capacity)
	}
	return buffer[:0]
}

// parallelSliceCount 返回当前帧实际并行的固定行 slice 数；码控和 NAL 限制不兼容时退回单 slice。
func parallelSliceCount(enc *encoderT) int {
	count := enc.param.SliceCount
	if count < 2 || enc.param.CABAC || enc.param.FineRateControlFlag != 0 || enc.runParam.DesiredNaluBytes != 0 {
		return 1
	}
	if count > enc.frame.nmby {
		return 1
	}
	return count
}

// resetSliceEncoder 从 enc 重建 [startRow,endRow) 行的 worker，同时保留 worker 私有切片容量并清除跨帧状态。
// enc 为父编码器，worker 为池中槽位，sliceCount 用于分摊当前帧的码控预算。
func resetSliceEncoder(enc *encoderT, worker *encoderT, startRow int, endRow int, sliceCount int) {
	nnz := worker.nnz
	mvPred := worker.mvPred
	i4x4mode := worker.i4x4mode
	topLine := worker.topLine
	dfQP := worker.df.dfQP
	mbType := worker.df.mbType
	dfNzflag := worker.df.dfNzflag
	mvClusterUpdates := worker.slice.mvClusterUpdates
	nal := worker.nal

	*worker = *enc
	worker.sliceWorkers = nil
	worker.sliceWorkerErrs = nil
	worker.slice.parallel = true
	worker.slice.startRow = startRow
	worker.slice.decBand = true
	worker.slice.startMbNum = startRow * enc.frame.nmbx
	worker.frame.nmby = endRow
	worker.frame.nmb = (endRow - startRow) * enc.frame.nmbx
	worker.slice.mvClusterUpdates = reuseSliceCapacity(mvClusterUpdates, worker.frame.nmb)
	worker.mb.x = 0
	worker.mb.y = startRow
	worker.mb.num = worker.slice.startMbNum
	worker.mb.skipRun = 0
	worker.rc.bitBudget = enc.rc.bitBudget / sliceCount

	worker.nnz = resetSliceStorage(nnz, len(enc.nnz))
	worker.mvPred = resetSliceStorage(mvPred, len(enc.mvPred))
	worker.i4x4mode = resetSliceStorage(i4x4mode, len(enc.i4x4mode))
	for i := range worker.i4x4mode {
		worker.i4x4mode[i] = -1
	}
	worker.topLine = resetSliceStorage(topLine, len(enc.topLine))
	worker.df.dfQP = resetSliceStorage(dfQP, len(enc.df.dfQP))
	worker.df.mbType = resetSliceStorage(mbType, len(enc.df.mbType))
	worker.df.dfNzflag = resetSliceStorage(dfNzflag, len(enc.df.dfNzflag))
	worker.pbest = worker.scratch.mbPixStore[:256]
	worker.ptest = worker.scratch.mbPixStore[256:512]
	worker.out = nil
	nal.out = reuseSliceCapacity(nal.out, max(1024, len(enc.out)/sliceCount))
	nal.nalStart = 0
	nal.bw.Reset()
	worker.nal = nal

	for plane := range worker.dec.Yuv {
		rowsPerMb := 16
		if plane != 0 {
			rowsPerMb = 8
		}
		base := 0
		if enc.param.ConstInputFlag != 0 {
			base = planeOrigin(&enc.dec, plane)
		}
		start := base + startRow*rowsPerMb*enc.dec.Stride[plane]
		end := base + endRow*rowsPerMb*enc.dec.Stride[plane]
		planeData := enc.dec.Yuv[plane]
		// 输入复用模式的有效末行可只含图像宽度；短平面由 worker 原有读写路径报错。
		if start > len(planeData) {
			start = len(planeData)
		}
		if end > len(planeData) {
			end = len(planeData)
		}
		worker.dec.Yuv[plane] = planeData[start:end]
	}
}

// encodeSliceSafely 编码单个 slice，并把意外 panic 转成可由帧调用方处理的错误。
func encodeSliceSafely(enc *encoderT) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("slice worker panic: %v", recovered)
		}
	}()
	encodeSlice(enc)
	return nil
}

// mergeParallelMVClusters 按帧内宏块顺序重放 worker 收集的 MV 更新。
// 两个聚类的分组阈值与整数平滑都依赖前一步状态，无法把各 slice 的最终中心可靠压成固定数量的合并操作；
// 收集并重放实际 MV 需要 O(N) 临时空间和时间，但可确定地传播本帧状态且不共享 worker 写入。
func mergeParallelMVClusters(enc *encoderT, workers []encoderT) {
	for i := range workers {
		for _, mv := range workers[i].slice.mvClusterUpdates {
			mvClustersUpdate(enc, mv)
		}
	}
}

// encodeSlicesParallel 按宏块行切分帧，等待所有 worker 完成后按行序归并状态并拼接独立 NAL 流。
func encodeSlicesParallel(enc *encoderT, sliceCount int) error {
	workers := enc.sliceWorkers
	if cap(workers) < sliceCount {
		workers = make([]encoderT, sliceCount)
	} else {
		workers = workers[:sliceCount]
	}
	enc.sliceWorkers = workers
	workerErrs := enc.sliceWorkerErrs
	if cap(workerErrs) < sliceCount {
		workerErrs = make([]error, sliceCount)
	} else {
		workerErrs = workerErrs[:sliceCount]
		clear(workerErrs)
	}
	enc.sliceWorkerErrs = workerErrs

	startRow := 0
	for i := range workers {
		endRow := startRow + (enc.frame.nmby-startRow)/(sliceCount-i)
		resetSliceEncoder(enc, &workers[i], startRow, endRow, sliceCount)
		startRow = endRow
	}

	var wg sync.WaitGroup
	wg.Add(sliceCount)
	for i := range workers {
		i := i
		// runSliceWorker 提供 defer 恢复，encodeSliceSafely 负责把 panic 作为 slice 错误返回。
		runSliceWorker(func() {
			defer wg.Done()
			workerErrs[i] = encodeSliceSafely(&workers[i])
		})
	}
	wg.Wait()

	allSkipped := true
	var sliceErrs []error
	for i := range workers {
		if workerErrs[i] != nil {
			sliceErrs = append(sliceErrs, fmt.Errorf("slice %d: %w", i, workerErrs[i]))
			continue
		}
		if workers[i].mb.skipRun != workers[i].frame.nmb {
			allSkipped = false
		}
	}
	if err := errors.Join(sliceErrs...); err != nil {
		return err
	}
	mergeParallelMVClusters(enc, workers)
	for i := range workers {
		enc.nal.out = append(enc.nal.out, workers[i].nal.out...)
	}
	enc.mb.skipRun = 0
	if allSkipped {
		enc.mb.skipRun = enc.frame.nmb
	}
	enc.outPos = len(enc.nal.out)
	return nil
}
