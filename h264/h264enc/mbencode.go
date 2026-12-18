package h264enc

// mbencode.go 宏块编码总入口,对应 C minih264e.h 10515-10609 行 "Macroblock encoding" 段。
//
// 单宏块编码流程(与 C mb_encode 一致):
//  1. 裁剪亮度块先补齐；完整输入块直接用于 skip 比较，仅在需要帧内／残差时缓存;
//  2. P slice 先做帧间模式决策 interChooseMode(skip/划分搜索,内部维护
//     pbest/ptest 交换与 mb.typ/mb.cost);
//  3. 类型仍未决(>= 0)时做帧内 16x16 与 4x4 模式决策;
//  4. 按最终类型生成或复用色度预测;
//  5. mbWrite 完成变换量化、重建与码流写出(slice.go 任务交付);
//  6. 未禁用时记录本宏块去块参数,帧级统一滤波(标准 H.264 时序)。
//
// 移植裁剪:
//   - H264E_SVC_API:inter-layer 预测的 base_mode 分支与 _WRITE_MB 跳转删除,
//     base_mode 恒 0,C 形参 enc_type/base_mode 随之消失(mbWrite 单参签名);
//   - 固定行 slice:worker 的局部重建坐标使首行去块滤波自然屏蔽上一 slice。

// mbSliceTypeP P slice 类型常量(C SLICE_TYPE_P = 0,7807 行)。
// 模块本地命名,避免与 rc/slice 模块任务的常量定义冲突。
const mbSliceTypeP = 0

// mbEncode 编码单个宏块:模式决策、色度预测、码流写出与去块参数记录
// (对应 C mb_encode,行 10521-10609)。
// 裁剪说明:C 形参 enc_type 仅服务 SVC 分支,SVC 删除后省略;
// 去块滤波改在帧级重放(见 deblock.go deblockPicture),本函数只记录参数。
func mbEncode(enc *encoderT) {
	// top_line 缓冲布局:前 48 字节为左邻像素与 guard,其后每宏块列 32 字节
	// (亮度 16 + 色度 U8+V8 16);left 指向缓冲首字节,top 指向本宏块列
	top := enc.topLine[48+enc.mb.x*32:]
	left := enc.topLine
	avail := mbAvailFlag(enc)
	enc.mb.avail = avail
	if enc.param.CABAC {
		for i := 0; i < 4; i++ {
			enc.mb.i4x4Left[i] = int8(enc.i4x4mode[0] >> uint(8*i))
			enc.mb.i4x4Top[i] = int8(enc.i4x4mode[enc.mb.x+1] >> uint(8*i))
		}
	}

	input, inpStride := mbInputLuma(enc), enc.inp.Stride[0]
	cropped := enc.frame.croppingFlag != 0 && ((enc.mb.x+1)*16 > enc.param.Width || (enc.mb.y+1)*16 > enc.param.Height)
	if cropped {
		pixCopyCroppedMb(enc.scratch.mbPixInp[:], 16, input, inpStride,
			min(16, enc.param.Width-enc.mb.x*16),
			min(16, enc.param.Height-enc.mb.y*16))
		input, inpStride = enc.scratch.mbPixInp[:], 16
	}

	// 邻块不可用时置 nil,对应 C 置 NULL(C 中 NULL+16 仍满足 IS_NULL(<32),
	// 下游 intraPredictChroma 以"仅非 nil 才 reslice"等价处理)
	if avail&availL == 0 {
		left = nil
	}
	if avail&availT == 0 {
		top = nil
	}

	// pbest/ptest 指向暂存区前两个 256 字节段,模式决策通过交换二者滚动比较
	enc.pbest = enc.scratch.mbPixStore[:256]
	enc.ptest = enc.scratch.mbPixStore[256:512]
	enc.mb.typ = 0 // 0 = P16x16 兜底:所有决策路径失败时仍可编码
	enc.mb.cost = 0x7FFFFFFF

	skipRefOff, chromaReady := -1, false
	chromaRef := [2]int{-1, -1}
	if enc.slice.typ == mbSliceTypeP {
		skipRefOff, chromaReady, chromaRef = interChooseMode(enc, input, inpStride, cropped)
	} else if !cropped {
		copy16x16(enc.scratch.mbPixInp[:], 16, input, inpStride)
	}
	// SVC 裁剪:C 10551-10562 inter-layer 预测的 base_mode 分支删除

	if enc.mb.typ >= 0 { // 帧间决策未定成 skip(-1)时尝试帧内
		intraChoose16x16(enc, left, top, avail)
		if enc.runParam.EncodeSpeed < 2 || enc.slice.typ != mbSliceTypeP { // P slice 高速档(>=2)跳过 intra4x4
			intraChoose4x4(enc)
		}
	}

	if enc.mb.typ < 5 { // 帧间(含 skip):把最终 MV 并入聚类,供后续宏块候选
		mv := enc.mb.mv[0]
		mvClustersUpdate(enc, mv)
		if enc.slice.parallel {
			enc.slice.mvClusterUpdates = append(enc.slice.mvClusterUpdates, mv)
		}
	}

	if enc.mb.typ >= 5 {
		// 帧内:色度预测写入 ptest 色度区(前 8 字节/行为 U、后 8 字节为 V);
		// left+16/top+16 取邻像素色度段,不可用方向保持 nil
		var chromaLeft, chromaTop []uint8
		if left != nil {
			chromaLeft = left[16:]
		}
		if top != nil {
			chromaTop = top[16:]
		}
		intraPredictChroma(enc.ptest, chromaLeft, chromaTop, enc.mb.i16.predModeLuma)
	} else if !chromaReady {
		// 未保留完整预测的帧间宏块需重新插值色度。
		interpolateChroma(enc, mbAbsMv(enc, enc.mb.mv[0]))
	}
	// SVC 裁剪:C 10587-10589 _WRITE_MB 标签删除

	mbWrite(enc, skipRefOff, chromaRef)

	if enc.speed.disableDeblock == 0 {
		// 标准时序修复:编码期只记录本宏块去块参数(强度/QP/alpha/beta/tc0),
		// 不修改重建像素;一帧全部宏块重构后由帧级 deblockPicture 光栅序重放,
		// 保证帧内预测读到的邻块与标准解码器一致(未滤波)。
		// mby 传 slice 局部行号:slice 首行清顶边界强度,与并行 slice 语义一致。
		deblockY := enc.mb.y
		if enc.slice.decBand {
			deblockY -= enc.slice.startRow
		}
		dfRecordParams(&enc.df, enc.mb.typ, enc.rc.prevQP, enc.mb.x, deblockY, enc.mb.num)
	}
}
