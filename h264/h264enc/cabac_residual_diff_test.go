package h264enc

import (
	"bytes"
	"math/rand"
	"testing"
)

// 本文件守护 cabacResidualBlock 的单趟扫描重写:
// 参考模型按基线 commit 1ee56c4 的旧实现逐语句重建
// (cabacResidualBlock 的 nnz 预扫 + cabacResidualData 的
// "收集/sig+last 重读/level 逆序"三段),两套实现各自驱动一个
// 初始状态完全相同的 cabacEncoder,逐块比对全部内部状态与输出字节。

// refCabacCoeffAt 按基线 cabacCoeffAt 的分派语义读取转置量化布局。
func refCabacCoeffAt(quant []int16, count, scan int) int {
	if count == 4 {
		return int(quant[scan])
	}
	if count == 15 {
		return int(quant[cabacScanLuma15[scan]])
	}
	return int(quant[cabacScanLuma16[scan]])
}

// refResidualBlock 按基线旧路径写出 coded_block_flag 与完整块。
func refResidualBlock(cb *cabacEncoder, quant []int16, count, cbfBase, sigBase, lastBase, levelBase int, nza, nzb uint8) int {
	nnz := 0
	for i := 0; i < count; i++ {
		if refCabacCoeffAt(quant, count, i) != 0 {
			nnz++
		}
	}
	ctx := cbfBase + 2*boolInt(nzb != 0) + boolInt(nza != 0)
	cb.Decision(ctx, nnz != 0)
	if nnz == 0 {
		return 0
	}
	var coeffs [16]int
	coeffCount := 0
	last := -1
	for i := 0; i < count; i++ {
		coeff := refCabacCoeffAt(quant, count, i)
		if coeff != 0 {
			coeffs[coeffCount] = coeff
			coeffCount++
			last = i
		}
	}
	// 块末尾非零系数由解码端推断,不写 significant/last。
	for i := 0; i <= last; i++ {
		if i == count-1 {
			break
		}
		if refCabacCoeffAt(quant, count, i) == 0 {
			cb.Decision(sigBase+i, false)
			continue
		}
		cb.Decision(sigBase+i, true)
		if i == last {
			cb.Decision(lastBase+i, true)
			break
		}
		cb.Decision(lastBase+i, false)
	}

	node := 0
	for i := coeffCount - 1; i >= 0; i-- {
		coeff := coeffs[i]
		value := absInt(coeff)
		lctx := levelBase + absLevel1Tab[node]
		if value > 1 {
			cb.Decision(lctx, true)
			lctx = levelBase + absLevelGT1Tab[node]
			for j := min(value, 15) - 2; j > 0; j-- {
				cb.Decision(lctx, true)
			}
			if value < 15 {
				cb.Decision(lctx, false)
			} else {
				cb.UEBypass(0, value-15)
			}
			node = transitionGT1Tab[node]
		} else {
			cb.Decision(lctx, false)
			node = transitionOneTab[node]
		}
		cb.Bypass(coeff < 0)
	}
	return nnz
}

// residualPair 是新旧两套实现各自绑定的编码器对。
type residualPair struct {
	got, ref cabacEncoder
}

// check compares 全部内部状态与输出字节,任何漂移立即报错并给出块号。
func (p *residualPair) check(t *testing.T, block int) {
	t.Helper()
	if p.got.low != p.ref.low || p.got.rng != p.ref.rng || p.got.queue != p.ref.queue ||
		p.got.outstanding != p.ref.outstanding || p.got.pos != p.ref.pos ||
		p.got.state != p.ref.state || !bytes.Equal(p.got.buf, p.ref.buf) {
		t.Fatalf("块 %d 状态漂移\n新 low=%d rng=%d queue=%d out=%d pos=%d len(buf)=%d\n参考 low=%d rng=%d queue=%d out=%d pos=%d len(buf)=%d",
			block, p.got.low, p.got.rng, p.got.queue, p.got.outstanding, p.got.pos, len(p.got.buf),
			p.ref.low, p.ref.rng, p.ref.queue, p.ref.outstanding, p.ref.pos, len(p.ref.buf))
	}
}

// TestCABACResidualDiffAgainstReference 以随机残差块差分验证
// 单趟扫描重写与基线三段实现逐位一致。
// 覆盖 count∈{16,15,4}、全零、单非零(含首/末扫描位)、全非零、
// |level|≥15 的 UEBypass 溢出、负系数与邻接 nnz 四种组合。
func TestCABACResidualDiffAgainstReference(t *testing.T) {
	// 块参数表与 mbWriteCABAC 的真实调用点一致(Y DC、Y 全块、Y AC、
	// 色度 DC、色度 AC),保证上下文基址覆盖实际取值范围。
	cases := []struct {
		count                                 int
		cbfBase, sigBase, lastBase, levelBase int
	}{
		{16, 85, 105, 166, 227},
		{15, 89, 120, 181, 237},
		{16, 93, 134, 195, 247},
		{4, 97, 149, 210, 257},
		{15, 101, 152, 213, 266},
	}
	magnitudes := []int{0, 1, 1, 1, 1, 2, 2, 3, 5, 8, 14, 15, 16, 30, 100}
	for _, seed := range []uint32{7, 99, 424242} {
		t.Run("seed"+itoa32(seed), func(t *testing.T) {
			rng := rand.New(rand.NewSource(int64(seed)))
			var p residualPair
			prefix := []byte{0x41, 0xB2, 0x03}
			p.got.Init(prefix, seed%2 == 0, int(seed)%52)
			p.ref.Init(prefix, seed%2 == 0, int(seed)%52)
			for block := 0; block < 3000; block++ {
				count := cases[rng.Intn(len(cases))]
				quant := make([]int16, 16)
				// 按稀疏/稠密/极性三类分布生成,覆盖 last 边界与溢出路径。
				mode := rng.Intn(6)
				for i := 0; i < count.count; i++ {
					switch mode {
					case 0: // 全零
					case 1: // 全非零
						quant[i] = int16(magnitudes[rng.Intn(len(magnitudes))]) * signRand(rng)
					case 2: // 稀疏
						if rng.Intn(8) == 0 {
							quant[i] = int16(magnitudes[rng.Intn(len(magnitudes))]) * signRand(rng)
						}
					case 3: // 仅首扫描位非零
						if i == 0 {
							quant[i] = int16(1 + rng.Intn(20)) * signRand(rng)
						}
					case 4: // 仅末扫描位非零
						if i == count.count-1 {
							quant[i] = int16(1 + rng.Intn(20)) * signRand(rng)
						}
					default: // 末扫描位恒非零的稠密块
						if i == count.count-1 || rng.Intn(3) == 0 {
							quant[i] = int16(magnitudes[rng.Intn(len(magnitudes))]) * signRand(rng)
						}
					}
				}
				nza, nzb := uint8(rng.Intn(2)), uint8(rng.Intn(2))
				gotNNZ := cabacResidualBlock(&p.got, quant, count.count, count.cbfBase, count.sigBase, count.lastBase, count.levelBase, nza, nzb)
				refNNZ := refResidualBlock(&p.ref, quant, count.count, count.cbfBase, count.sigBase, count.lastBase, count.levelBase, nza, nzb)
				if gotNNZ != refNNZ {
					t.Fatalf("块 %d nnz=%d want=%d", block, gotNNZ, refNNZ)
				}
				p.check(t, block)
			}
			p.got.Terminal()
			p.ref.Terminal()
			p.check(t, -1)
			p.got.Flush(0)
			p.ref.Flush(0)
			p.check(t, -2)
		})
	}
}

// signRand 以约一半概率返回 -1,否则 1。
func signRand(rng *rand.Rand) int16 {
	if rng.Intn(2) == 0 {
		return -1
	}
	return 1
}

// itoa32 供子测试命名,避免引入 strconv。
func itoa32(v uint32) string {
	if v == 0 {
		return "0"
	}
	var buf [10]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}

// TestCABACDecisionRowFlatMatches2D 验证平铺决策表与二维表逐项一致,
// 且掩码索引 (st<<2)|(rng>>6)&3 与原 (st, (rng>>6)-4) 下标等价。
func TestCABACDecisionRowFlatMatches2D(t *testing.T) {
	for st := 0; st < 128; st++ {
		for col := 0; col < 4; col++ {
			flat := cabacDecisionRowFlat[st<<2|col]
			if flat != cabacDecisionRow[st][col] {
				t.Fatalf("cabacDecisionRowFlat[%d] = %#x, want %#x", st<<2|col, flat, cabacDecisionRow[st][col])
			}
		}
	}
	for rngQ := 4; rngQ < 8; rngQ++ {
		masked := (rngQ - 4) & 3
		if masked != rngQ-4 {
			t.Fatalf("掩码列 %d 与原下标 %d 不一致", masked, rngQ-4)
		}
	}
}

// TestCABACResidualBoundaryBlocks 用手工构造的边界块核对单趟重写:
// last 位于 count-1(末位标志不写入)、last=0、last 位于 count-2 等。
func TestCABACResidualBoundaryBlocks(t *testing.T) {
	type blk struct {
		count int
		q     []int16
	}
	// 16 系数扫描序下位置 15 是 count-1,位置 0 是首扫描位。
	blocks := []blk{
		{16, []int16{1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}},                              // last=0
		{16, []int16{0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1}},                              // last=15(count-1)
		{16, []int16{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 0}},                              // last=14(count-2)
		{16, []int16{1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1}},                              // 全非零,last=15
		{15, []int16{0, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}},                              // AC,last=0(布局位 4)
		{15, []int16{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 0}},                              // AC,last=14
		{4, []int16{0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}},                               // 色度 DC,last=3(count-1)
		{4, []int16{2, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}},                               // 色度 DC,last=0
		{16, []int16{-15, -16, 100, -1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, -15}},                     // 溢出/负值,last=15
		{15, []int16{0, 16, 0, 0, 15, 0, 0, -30, 0, 0, 0, 0, 0, 0, 0, 1}},                          // AC 溢出
	}
	for _, bases := range []struct{ cbf, sig, last, level int }{
		{85, 105, 166, 227}, {93, 134, 195, 247}, {89, 120, 181, 237},
	} {
		for bi, b := range blocks {
			var p residualPair
			prefix := []byte{0x65, 0x88, 0x84}
			p.got.Init(prefix, true, 26)
			p.ref.Init(prefix, true, 26)
			quant := make([]int16, 16)
			copy(quant, b.q)
			got := cabacResidualBlock(&p.got, quant, b.count, bases.cbf, bases.sig, bases.last, bases.level, 1, 1)
			want := refResidualBlock(&p.ref, quant, b.count, bases.cbf, bases.sig, bases.last, bases.level, 1, 1)
			if got != want {
				t.Fatalf("bases=%v 块 %d nnz=%d want=%d", bases, bi, got, want)
			}
			p.got.Flush(3)
			p.ref.Flush(3)
			p.check(t, bi)
		}
	}
}
