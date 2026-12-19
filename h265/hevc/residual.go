package hevc

import (
	"math/bits"
	"unsafe"
)

const numSbCoeff = 16

// Table 9-43, the sig_coeff_flag context map for 4x4 blocks.
var sigCtxMap4x4 = [16]uint8{0, 1, 4, 5, 2, 3, 4, 5, 6, 6, 8, 8, 7, 7, 8, 8}

// scanIndex is the derivation in 7.4.9.11: only small intra blocks depart from
// the diagonal scan, and then only for near-horizontal or near-vertical modes.
func scanIndex(log2Size, cIdx, predModeIntra int, intra bool, chromaArrayType uint32) int {
	if !intra {
		return scanDiag
	}

	if log2Size != 2 && !(log2Size == 3 && (cIdx == 0 || chromaArrayType == 3)) {
		return scanDiag
	}

	switch {
	case predModeIntra >= 6 && predModeIntra <= 14:
		return scanVer
	case predModeIntra >= 22 && predModeIntra <= 30:
		return scanHor
	default:
		return scanDiag
	}
}

// lastSigCoeffPrefix is the truncated Rice prefix of 9.3.3.2 with the context
// derivation of 9.3.4.2.3.
func lastSigCoeffCtx(log2Size, cIdx, binIdx int) int {
	if cIdx == 0 {
		return binIdx>>((log2Size+1)>>2) + 3*(log2Size-2) + (log2Size-1)>>2
	}

	return binIdx>>(log2Size-2) + 15
}

func (c *cabac) lastSigCoeffPrefix(base, log2Size, cIdx int) int {
	cMax := log2Size<<1 - 1
	v := 0
	low, crng := c.low, c.rng
	var ctx int
	var shift uint
	if cIdx == 0 {
		shift = uint((log2Size + 1) >> 2)
		ctx = base + 3*(log2Size-2) + (log2Size-1)>>2
	} else {
		ctx = base + 15
		shift = uint(log2Size - 2)
	}
	for v < cMax {
		sp := (*uint8)(unsafe.Add(unsafe.Pointer(&c.state[0]), (ctx + v>>shift)))
		s := *sp
		next := binNext[crng>>6&3][s]
		lps := next & 0xff
		rr := crng - lps
		mask := uint32(int32(rr<<(cabacBits+1)-low) >> 31)
		low -= rr << (cabacBits + 1) & mask
		crng = rr + (lps-rr)&mask
		*sp = uint8(next >> (8 + mask&7) & 0x7f)
		shift := renormShift[crng&511]
		crng <<= shift
		low <<= shift
		if low&cabacMask == 0 {
			c.low = low
			c.refillShifted()
			low = c.low
		}
		bin := uint32(int32(s)^int32(mask)) & 1
		if bin == 0 {
			break
		}
		v++
	}
	c.low, c.rng = low, crng
	return v
}

func (c *cabac) lastSigCoeffSuffix(prefix int) int {
	if prefix <= 3 {
		return prefix
	}

	n := prefix>>1 - 1
	suffix := int(c.decodeBypassBits(n))

	return (1<<n)*(2+prefix&1) + suffix
}

// coeffAbsLevelRemaining is the binarization of 9.3.3.11. rng selects the
// limited form of 9.3.3.4 and is zero otherwise.
func (c *cabac) coeffAbsLevelRemaining(rice, rng int) int32 {
	limit := 32
	if rng > 0 {
		limit = 32 - rng
	}

	prefix := 0
	if limit > 0 {
		low, r := c.low, c.rng<<(cabacBits+1)
		for prefix < limit {
			low <<= 1
			if low&cabacMask == 0 {
				c.low = low
				c.refill()
				low = c.low
			}
			if low < r {
				break
			}
			low -= r
			prefix++
		}
		c.low = low
	}

	if prefix < 3 {
		return int32(prefix<<rice) + int32(c.decodeBypassBits(rice))
	}

	k := prefix - 3

	if rng > 0 && prefix == limit {
		return int32((1<<k+2)<<rice) + int32(c.decodeBypassBits(rng))
	}

	return int32((1<<k+2)<<rice) + int32(c.decodeBypassBits(k+rice))
}

// sigCtxSet is 9.3.4.2.5 with everything that is fixed for a sub-block already
// resolved, so a coefficient costs one table lookup and an add.
type sigCtxSet struct {
	base     int
	dc       int
	small    int
	prevCsbf int
	is4x4    bool
	sbDC     bool

	// 9.3.4.2.5 gives a skipped block one context for every position.
	flat bool
}

func newSigCtxSet(xS, yS, log2Size, cIdx, scanIdx, prevCsbf int, flat bool) sigCtxSet {
	c := sigCtxSet{
		prevCsbf: prevCsbf,
		is4x4:    log2Size == 2,
		sbDC:     xS|yS == 0,
		flat:     flat,
	}

	if flat {
		c.base = 42
		if cIdx != 0 {
			c.base = 27 + 16
		}

		return c
	}

	if cIdx != 0 {
		c.dc, c.small = 27, 27
		c.base = 27 + 12

		if log2Size == 3 {
			c.base = 27 + 9
		}

		return c
	}

	if xS+yS > 0 {
		c.base = 3
	}

	switch {
	case log2Size == 3 && scanIdx == scanDiag:
		c.base += 9
	case log2Size == 3:
		c.base += 15
	default:
		c.base += 21
	}

	return c
}

func (c sigCtxSet) at(x, y int) int {
	switch {
	case c.flat:
		return c.base
	case c.is4x4:
		return c.small + int(sigCtxMap4x4[y<<2+x])
	case c.sbDC && x|y == 0:
		return c.dc
	}

	return c.base + int(sigCtxByCsbf[c.prevCsbf][y&3<<2|x&3])
}

// sigCoeffCtx is 9.3.4.2.5 transcribed, which sigCtxSet is held to by
// TestSigCtxSetMatchesDerivation.
func sigCoeffCtx(xC, yC, log2Size, cIdx, scanIdx int, prevCsbf int) int {
	var sig int

	switch {
	case log2Size == 2:
		sig = int(sigCtxMap4x4[yC<<2+xC])
	case xC+yC == 0:
		sig = 0
	default:
		sig = int(sigCtxByCsbf[prevCsbf][yC&3<<2|xC&3])

		if cIdx == 0 {
			if xC>>2+yC>>2 > 0 {
				sig += 3
			}

			if log2Size == 3 {
				if scanIdx == scanDiag {
					sig += 9
				} else {
					sig += 15
				}
			} else {
				sig += 21
			}
		} else {
			if log2Size == 3 {
				sig += 9
			} else {
				sig += 12
			}
		}
	}

	if cIdx == 0 {
		return sig
	}

	return 27 + sig
}

type residualBlock struct {
	log2Size         int
	cIdx             int
	predModeIntra    int
	intra            bool
	transquantBypass bool
}

// lastScanPosEntry 记录一个栅格位置的扫描下标：sb 为子块扫描序 i，pos 为
// 4x4 子块内扫描位 k。
type lastScanPosEntry struct {
	sb  uint8
	pos uint8
}

// lastScanTable 把末系数的栅格位置 (lastY*n+lastX) 直接映射到其扫描序下标，
// 按块尺寸与扫描方向索引；统一按 1024 项开表（小块只占前缀），替代
// decodeResidual 里沿扫描逆序的线性回退搜索（大块最坏 O(全块系数)）。
// 直接调用 build 函数构建而不是引用 scanOrder：scanOrder 的内容在 init()
// 中填充，包级变量初始化不保证晚于它，自包含构建无初始化顺序依赖。
var lastScanTable = func() (t [4][nScanOrders][1024]lastScanPosEntry) {
	for li := range t {
		n := 1 << (li + 2)

		var scans [nScanOrders][]scanPos
		scans[scanDiag] = buildDiagScan(1 << li)
		scans[scanHor] = buildHorScan(1 << li)
		scans[scanVer] = buildVerScan(1 << li)

		var coeffScans [nScanOrders][]scanPos
		coeffScans[scanDiag] = buildDiagScan(4)
		coeffScans[scanHor] = buildHorScan(4)
		coeffScans[scanVer] = buildVerScan(4)

		for sc := range nScanOrders {
			for i, sb := range scans[sc] {
				for k, pos := range coeffScans[sc] {
					t[li][sc][(int(sb.y)<<2+int(pos.y))*n+
						(int(sb.x)<<2+int(pos.x))] = lastScanPosEntry{uint8(i), uint8(k)}
				}
			}
		}
	}

	return t
}()

// decodeResidual is the residual_coding syntax of 7.3.8.11. coef receives the
// transform coefficient levels in raster order and must be zeroed by the
// caller.
func decodeResidual(c *cabac, s *sps, p *pps, sh *sliceHeader, coef []int32,
	b residualBlock, statCoeff *[4]uint8,
) (transformSkip bool, err error) {
	n := 1 << b.log2Size

	if p.transformSkipEnabled && !b.transquantBypass &&
		b.log2Size <= int(p.log2MaxTransformSkipSize) {
		transformSkip = c.decodeBin(ctxTransformSkipFlag+min(b.cIdx, 1)) != 0
	}

	// 9.3.4.2.5 gives a block that skips the transform one significance
	// context throughout, rather than one derived from the position.
	flatCtx := s.transformSkipContext && (transformSkip || b.transquantBypass)

	scanIdx := scanIndex(b.log2Size, b.cIdx, b.predModeIntra, b.intra, s.chromaArrayType())

	xPrefix := c.lastSigCoeffPrefix(ctxLastSignificantCoeffXPrefix, b.log2Size, b.cIdx)
	yPrefix := c.lastSigCoeffPrefix(ctxLastSignificantCoeffYPrefix, b.log2Size, b.cIdx)

	lastX := c.lastSigCoeffSuffix(xPrefix)
	lastY := c.lastSigCoeffSuffix(yPrefix)

	if scanIdx == scanVer {
		lastX, lastY = lastY, lastX
	}

	if lastX >= n || lastY >= n {
		return transformSkip, ErrInvalid
	}

	sbLog2 := b.log2Size - 2
	sbScan := scanOrder[sbLog2][scanIdx]

	// 末系数定位一次查表（TestLastScanTableMatchesSBScan 差分把关），替代
	// 沿扫描逆序的线性回退搜索；栅格 key = lastY*n + lastX。
	entry := lastScanTable[b.log2Size-2][scanIdx][lastY<<uint(b.log2Size)+lastX]
	lastSubBlock, lastScanPos := int(entry.sb), int(entry.pos)

	// csbf 位图：位 (yS<<3)+xS 置位表示对应子块显著；sbWidth≤8 保证索引
	// 不越界，位运算替代 bool 数组的每次边界检查与内存读写。
	var csbfMask uint64

	var st residualState

	sbWidth := 1 << sbLog2

	for i := lastSubBlock; i >= 0; i-- {
		sb := sbScan[i]
		xS, yS := int(sb.x), int(sb.y)

		sbBit := uint64(1) << uint((yS<<3)+xS)
		inferSbDcSig := false

		if i < lastSubBlock && i > 0 {
			ctx := 0
			if xS+1 < sbWidth && csbfMask&(uint64(1)<<uint((yS<<3)+xS+1)) != 0 {
				ctx++
			}

			if yS+1 < sbWidth && csbfMask&(uint64(1)<<uint(((yS+1)<<3)+xS)) != 0 {
				ctx++
			}

			base := ctxSignificantCoeffGroupFlag
			if b.cIdx > 0 {
				base += 2
			}

			if c.decodeBin(base+min(ctx, 1)) != 0 {
				csbfMask |= sbBit
			}
			inferSbDcSig = true
		} else {
			csbfMask |= sbBit
		}

		if csbfMask&sbBit == 0 {
			continue
		}

		prevCsbf := 0
		if xS+1 < sbWidth && csbfMask&(uint64(1)<<uint((yS<<3)+xS+1)) != 0 {
			prevCsbf++
		}

		if yS+1 < sbWidth && csbfMask&(uint64(1)<<uint(((yS+1)<<3)+xS)) != 0 {
			prevCsbf += 2
		}

		start := numSbCoeff - 1
		if i == lastSubBlock {
			start = lastScanPos - 1
		}

		var sigBits uint16

		if i == lastSubBlock {
			sigBits = uint16(1) << uint(lastScanPos)
		}

		// sig_coeff_flag 上下文整行预计算（TestSigCtxScanFullMatchesSet
		// 差分把关）：形状折叠一次选定，16 个上下文已含基址与 DC 覆盖；
		// xS|yS 合成判断子块 DC，热循环只做一次无边界检查的字节寻址。
		caseIdx := sigResidualCase(flatCtx, b.log2Size, b.cIdx, scanIdx)
		dc := 0
		if xS|yS == 0 {
			dc = 1
		}
		ctxRow := &sigCtxScanFull[caseIdx][dc][scanIdx][prevCsbf]
		state0 := unsafe.Pointer(&c.state[0])

		low, crng := c.low, c.rng
		for k := start; k >= 0; k-- {
			if k == 0 && inferSbDcSig && sigBits&^1 == 0 {
				// DC 推断：扫描序 k=0 且已编码位（bits 1..15）全零时，
				// sig_coeff_flag[0] 不编码、推断为 1。
				sigBits |= 1

				continue
			}

			sp := (*uint8)(unsafe.Add(state0, ctxRow[k]))
			s := *sp
			next := binNext[crng>>6&3][s]
			lps := next & 0xff
			rr := crng - lps
			mask := uint32(int32(rr<<(cabacBits+1)-low) >> 31)
			low -= rr << (cabacBits + 1) & mask
			crng = rr + (lps-rr)&mask
			*sp = uint8(next >> (8 + mask&7) & 0x7f)
			shift := renormShift[crng&511]
			crng <<= shift
			low <<= shift
			if low&cabacMask == 0 {
				c.low = low
				c.refillShifted()
				low = c.low
			}
			bin := uint32(int32(s)^int32(mask)) & 1
			if bin != 0 {
				sigBits |= uint16(1) << uint(k)
			}
		}
		c.low, c.rng = low, crng

		decodeSubBlockLevels(c, s, p, coef, b, sbScan[i], sigBits,
			i, scanIdx, n, statCoeff, &st)
	}

	return transformSkip, nil
}

func anyTrue(v []bool) bool {
	for _, b := range v {
		if b {
			return true
		}
	}

	return false
}

// residualState carries the greater1 context across the sub-blocks of one
// transform block, as 9.3.4.2.6 requires.
type residualState struct {
	started      bool
	greater1Ctx  int
	lastGreater1 bool
}

func decodeSubBlockLevels(c *cabac, s *sps, p *pps, coef []int32,
	b residualBlock, sb scanPos, sigBits uint16,
	subBlock, scanIdx, n int, statCoeff *[4]uint8, st *residualState,
) {
	xS, yS := int(sb.x), int(sb.y)

	// 子块扫描表按 16 项定长指针化访问，消除每系数切片边界检查。
	coeffScan := (*[numSbCoeff]scanPos)(unsafe.Pointer(unsafe.SliceData(scanOrder[2][scanIdx])))

	ctxSet := 0
	if subBlock > 0 && b.cIdx == 0 {
		ctxSet = 2
	}

	lastCtx := 1

	if st.started {
		lastCtx = st.greater1Ctx
		if lastCtx > 0 {
			if st.lastGreater1 {
				lastCtx = 0
			} else {
				lastCtx++
			}
		}
	}

	if lastCtx == 0 {
		ctxSet++
	}

	// 与旧实现一致：即使本子块没有任何显著系数，started 也要置位，后续
	// 子块的 greater1 上下文仍沿用它。
	st.started = true

	if sigBits == 0 {
		return
	}

	// 位图直接给出扫描序首尾：firstSig 是最小扫描位（TrailingZeros），
	// lastSig 是最大扫描位，替代旧实现逐位收集 posBuf 再取两端。
	firstSig, lastSig := bits.TrailingZeros16(sigBits), 15-bits.LeadingZeros16(sigBits)
	lastGreater1 := -1

	// greater1 判定与等级回读共用一次降序遍历：判定结果即时落入 g1Bits
	// 第 j 位（j 为处理序），回读端按同一顺序弹出。
	var g1Bits uint16

	numGreater1 := 0
	greater1Ctx := 1
	ctxBase := ctxSet * 4
	if b.cIdx > 0 {
		ctxBase += 16
	}

	low, crng := c.low, c.rng
	state0 := unsafe.Pointer(&c.state[0])
	var lastCtxUsed int
	var lastG1 bool
	for rem := sigBits; rem != 0; {
		if numGreater1 >= 8 {
			break
		}
		// 直接取剩余位图的最高位，替代 Reverse16 每轮两次查表；与
		// 原扫描序列（扫描序从大到小）完全一致。
		k := 15 - bits.LeadingZeros16(rem)
		rem &^= 1 << uint(k)

		sp := (*uint8)(unsafe.Add(state0,
			uintptr(ctxCoeffAbsLevelGreater1Flag+ctxBase+min(3, greater1Ctx))))
		s := *sp
		next := binNext[crng>>6&3][s]
		lps := next & 0xff
		rr := crng - lps
		mask := uint32(int32(rr<<(cabacBits+1)-low) >> 31)
		low -= rr << (cabacBits + 1) & mask
		crng = rr + (lps-rr)&mask
		*sp = uint8(next >> (8 + mask&7) & 0x7f)
		shift := renormShift[crng&511]
		crng <<= shift
		low <<= shift
		if low&cabacMask == 0 {
			c.low = low
			c.refillShifted()
			low = c.low
		}
		bin := uint32(int32(s)^int32(mask)) & 1
		g1 := bin != 0
		if g1 {
			g1Bits |= uint16(1) << uint(numGreater1)
		}
		numGreater1++

		// 循环内只保留最后一轮的上下文状态，循环结束后统一写回。
		lastCtxUsed = greater1Ctx
		lastG1 = g1

		if g1 {
			greater1Ctx = 0

			if lastGreater1 < 0 {
				lastGreater1 = k
			}
		} else if greater1Ctx > 0 {
			greater1Ctx++
		}
	}
	st.greater1Ctx = lastCtxUsed
	st.lastGreater1 = lastG1
	c.low, c.rng = low, crng

	var greater2 bool

	if lastGreater1 >= 0 {
		ctx := ctxSet
		if b.cIdx > 0 {
			ctx += 4
		}

		greater2 = c.decodeBin(ctxCoeffAbsLevelGreater2Flag+ctx) != 0
	}

	hidden := p.signDataHidingEnabled && lastSig-firstSig > 3 && !b.transquantBypass

	// 符号位按扫描下标 k 直接存位，后续按 k 读取，省去 popcount 对齐与
	// 逐系数移位；隐藏符号位保持为 0，由下方 sumAbs 奇偶推回。
	var signBits uint16

	{
		low, rngBits := c.low, c.rng<<(cabacBits+1)
		for rem := sigBits; rem != 0; {
			k := 15 - bits.LeadingZeros16(rem)
			rem &^= 1 << uint(k)

			if !(hidden && k == firstSig) {
				low <<= 1
				if low&cabacMask == 0 {
					c.low = low
					c.refill()
					low = c.low
				}
				if low >= rngBits {
					low -= rngBits
					signBits |= 1 << uint(k)
				}
			}
		}
		c.low = low
	}

	rice := 0
	if s.persistentRiceAdaptation {
		rice = int(statCoeff[riceStatIndex(b)] / 4)
	}

	rng := s.coeffRange(b.cIdx)

	// coef 写回地址定长指针化：xS<<2/yS<<2 加上扫描位偏移一次算好，
	// 循环内只做指针加法，消除 coef[yC*n+xC] 的乘法与边界检查。
	coefBase := unsafe.Pointer(unsafe.SliceData(coef))
	rowStride := uintptr(n)
	colBase := uintptr(xS<<2) + uintptr(yS<<2)*rowStride

	numSig := 0

	var sumAbs int32

	firstRemaining := true
	g1Remain := g1Bits

	for rem := sigBits; rem != 0; {
		k := 15 - bits.LeadingZeros16(rem)
		rem &^= 1 << uint(k)

		g1b := g1Remain & 1
		g1Remain >>= 1
		lastG1 := k == lastGreater1

		var base int32
		readRem := false
		if numSig < 8 {
			base = 1 + int32(g1b)
			if lastG1 {
				if greater2 {
					base++
					readRem = g1b != 0
				}
			} else {
				readRem = g1b != 0
			}
		} else if lastG1 && greater2 {
			base = 2
		} else {
			base = 1
			readRem = true
		}

		level := base
		if readRem {
			rem := c.coeffAbsLevelRemaining(rice, rng)
			level = base + rem

			if s.persistentRiceAdaptation && firstRemaining {
				updateStatCoeff(statCoeff, riceStatIndex(b), rem)
				firstRemaining = false
			}

			if level > 3<<rice {
				rice = min(rice+1, 4)
			}
		}

		sumAbs += level

		signMask := -int32((signBits >> uint(k)) & 1)
		level = (level ^ signMask) - signMask

		if hidden && k == firstSig && sumAbs&1 != 0 {
			level = -level
		}

		pos := &coeffScan[k]
		*(*int32)(unsafe.Add(coefBase,
			(colBase+uintptr(pos.y)*rowStride+uintptr(pos.x))*4)) = level

		numSig++
	}
}

// boolToUint 把布尔值展开成 0/1，避免分支。
func boolToUint(v bool) uint16 {
	if v {
		return 1
	}

	return 0
}

func riceStatIndex(b residualBlock) int {
	if b.cIdx == 0 {
		return 0
	}

	return 2
}

func updateStatCoeff(stat *[4]uint8, i int, rem int32) {
	switch {
	case rem >= 3<<(stat[i]/4):
		stat[i]++
	case 2*rem < 1<<(stat[i]/4) && stat[i] > 0:
		stat[i]--
	}
}

// sigCtxByCsbf is the position part of 9.3.4.2.5, which depends only on the
// coefficient's place within its sub-block and on the two neighbouring
// sub-block flags. Built from the derivation rather than transcribed.
var sigCtxByCsbf = func() [4][numSbCoeff]uint8 {
	var t [4][numSbCoeff]uint8

	for csbf := range 4 {
		for yP := range 4 {
			for xP := range 4 {
				var sig uint8

				switch csbf {
				case 0:
					switch {
					case xP+yP == 0:
						sig = 2
					case xP+yP < 3:
						sig = 1
					}
				case 1:
					switch {
					case yP == 0:
						sig = 2
					case yP == 1:
						sig = 1
					}
				case 2:
					switch {
					case xP == 0:
						sig = 2
					case xP == 1:
						sig = 1
					}
				default:
					sig = 2
				}

				t[csbf][yP<<2|xP] = sig
			}
		}
	}

	return t
}()

// sigCtxScan 为每个扫描序、邻子块标志与 4x4 内扫描下标预计算 sigCtxByCsbf
// 偏移；sigCtxScan4x4 对应 4x4 变换块直接使用的 sigCtxMap4x4。
var sigCtxScan = func() [nScanOrders][4][numSbCoeff]uint8 {
	var t [nScanOrders][4][numSbCoeff]uint8
	scans := [nScanOrders][]scanPos{buildDiagScan(4), buildHorScan(4), buildVerScan(4)}
	for sc := range nScanOrders {
		for k, p := range scans[sc] {
			idx := int(p.y)<<2 | int(p.x)
			for csbf := range 4 {
				t[sc][csbf][k] = sigCtxByCsbf[csbf][idx]
			}
		}
	}
	return t
}()

var sigCtxScan4x4 = func() [nScanOrders][numSbCoeff]uint8 {
	var t [nScanOrders][numSbCoeff]uint8
	scans := [nScanOrders][]scanPos{buildDiagScan(4), buildHorScan(4), buildVerScan(4)}
	for sc := range nScanOrders {
		for k, p := range scans[sc] {
			t[sc][k] = sigCtxMap4x4[int(p.y)<<2|int(p.x)]
		}
	}
	return t
}()

// sigResidualCase 残差 sig_coeff_flag 上下文行的形状类别：一个变换块内
// 行内容只随（平坦上下文、块尺寸、通道、扫描序）变化。
const (
	sigCaseFlatLuma = iota
	sigCaseFlatChroma
	sigCase4x4Luma
	sigCase4x4Chroma
	sigCaseLuma3Diag
	sigCaseLuma3Off
	sigCaseLumaBig
	sigCaseChroma3
	sigCaseChromaBig
	nSigCases
)

// sigResidualCase 把 newSigCtxSet 的形状分支折叠成一个表类别的下标；
// 分支顺序与 sigCtxSet.at 的 flat → is4x4 → 默认一致。
func sigResidualCase(flat bool, log2Size, cIdx, scanIdx int) int {
	switch {
	case flat:
		if cIdx == 0 {
			return sigCaseFlatLuma
		}

		return sigCaseFlatChroma
	case log2Size == 2:
		if cIdx == 0 {
			return sigCase4x4Luma
		}

		return sigCase4x4Chroma
	case cIdx == 0:
		if log2Size == 3 {
			if scanIdx == scanDiag {
				return sigCaseLuma3Diag
			}

			return sigCaseLuma3Off
		}

		return sigCaseLumaBig
	default:
		if log2Size == 3 {
			return sigCaseChroma3
		}
	}

	return sigCaseChromaBig
}

// sigCtxScanFull 预计算每个子块 16 个扫描位的 sig_coeff_flag 完整上下文：
// 已并入 ctxSignificantCoeffFlag 基址、形状基址（base/small）与子块 DC 位
// （k=0）的 dc 覆盖。第二维按子块是否 DC（xS=yS=0）分两行：非 DC 的默认
// 形状基址额外 +3（newSigCtxSet 中 xS+yS>0），flat/4x4 形状不受影响，两行
// 内容一致。解码侧按（形状, 是否 DC, 扫描序, 邻子块标志）一次选中整行，
// 替代每子块 16 次分支构造；TestSigCtxScanFullMatchesSet 差分把关。
var sigCtxScanFull = func() [nSigCases][2][nScanOrders][4][numSbCoeff]uint8 {
	var t [nSigCases][2][nScanOrders][4][numSbCoeff]uint8
	scans := [nScanOrders][]scanPos{buildDiagScan(4), buildHorScan(4), buildVerScan(4)}

	for sc := range nScanOrders {
		for csbf := range 4 {
			for k, p := range scans[sc] {
				idx := int(p.y)<<2 | int(p.x)
				off := sigCtxByCsbf[csbf][idx]
				map4 := sigCtxMap4x4[idx]

				t[sigCaseFlatLuma][0][sc][csbf][k] = ctxSignificantCoeffFlag + 42
				t[sigCaseFlatLuma][1][sc][csbf][k] = ctxSignificantCoeffFlag + 42
				t[sigCaseFlatChroma][0][sc][csbf][k] = ctxSignificantCoeffFlag + 43
				t[sigCaseFlatChroma][1][sc][csbf][k] = ctxSignificantCoeffFlag + 43
				t[sigCase4x4Luma][0][sc][csbf][k] = ctxSignificantCoeffFlag + map4
				t[sigCase4x4Luma][1][sc][csbf][k] = ctxSignificantCoeffFlag + map4
				t[sigCase4x4Chroma][0][sc][csbf][k] = ctxSignificantCoeffFlag + 27 + map4
				t[sigCase4x4Chroma][1][sc][csbf][k] = ctxSignificantCoeffFlag + 27 + map4
				// 默认形状下 xS+yS>0 的子块基址额外 +3（newSigCtxSet），
				// 与 DC 子块（xS=yS=0）分开两行。
				t[sigCaseLuma3Diag][0][sc][csbf][k] = ctxSignificantCoeffFlag + 12 + off
				t[sigCaseLuma3Diag][1][sc][csbf][k] = ctxSignificantCoeffFlag + 9 + off
				t[sigCaseLuma3Off][0][sc][csbf][k] = ctxSignificantCoeffFlag + 18 + off
				t[sigCaseLuma3Off][1][sc][csbf][k] = ctxSignificantCoeffFlag + 15 + off
				t[sigCaseLumaBig][0][sc][csbf][k] = ctxSignificantCoeffFlag + 24 + off
				t[sigCaseLumaBig][1][sc][csbf][k] = ctxSignificantCoeffFlag + 21 + off
				t[sigCaseChroma3][0][sc][csbf][k] = ctxSignificantCoeffFlag + 36 + off
				t[sigCaseChroma3][1][sc][csbf][k] = ctxSignificantCoeffFlag + 36 + off
				t[sigCaseChromaBig][0][sc][csbf][k] = ctxSignificantCoeffFlag + 39 + off
				t[sigCaseChromaBig][1][sc][csbf][k] = ctxSignificantCoeffFlag + 39 + off
			}
		}

		// 默认形状 DC 子块的 k=0 覆盖（三种扫描序的 k=0 均为 (0,0)）：
		// luma 覆盖为 0，chroma 为 27；其余形状按 at() 顺序不受覆盖影响。
		for csbf := range 4 {
			t[sigCaseLuma3Diag][1][sc][csbf][0] = ctxSignificantCoeffFlag
			t[sigCaseLuma3Off][1][sc][csbf][0] = ctxSignificantCoeffFlag
			t[sigCaseLumaBig][1][sc][csbf][0] = ctxSignificantCoeffFlag
			t[sigCaseChroma3][1][sc][csbf][0] = ctxSignificantCoeffFlag + 27
			t[sigCaseChromaBig][1][sc][csbf][0] = ctxSignificantCoeffFlag + 27
		}
	}

	return t
}()
