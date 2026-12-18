//go:build goexperiment.simd && go1.27 && amd64 && !noasm

// 文件说明：8 位 SAO Band/Edge 行处理的 SIMD 路径(GOEXPERIMENT=simd 构建
// 时启用,由 sao.go 的 saoPlaneRows8 门控)。全部使用 AVX2 特性(本库
// hasAVX512 在 Ice Lake 全集缺失时为 false):样本经 VPMOVZXBW 扩展到
// 16 位无符号域,Band 用 VPMULHUW 魔数乘法完成 v>>shift(AVX2 无 16 位
// 变量移位),逐 band 用 Equal 掩码 + Merge 选择;Edge 用 Greater/Less/
// Equal 组合 5 类方向掩码,偏移经 VADDUSW/VSUBUSW 饱和加减天然截断,
// 末尾统一 Min(255) 后写回。数值与 sao.go 逐像素标量路径一致;未命中
// band 或 cat==0 的样本写回源值(平面内等价于保持原值)。非 SIMD 构建
// 由 sao_simd_noasm.go 提供同名标量兜底。
package hevc

import "simd/archsimd"

// SAO SIMD 常量向量:band 判定与 16 位钳位上限。
var (
	saoK0   = [16]uint16{}
	saoK1   = [16]uint16{1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1}
	saoK2   = [16]uint16{2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2}
	saoK3   = [16]uint16{3, 3, 3, 3, 3, 3, 3, 3, 3, 3, 3, 3, 3, 3, 3, 3}
	saoB31  = [16]uint16{31, 31, 31, 31, 31, 31, 31, 31, 31, 31, 31, 31, 31, 31, 31, 31}
	saoC255 = [16]uint16{255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}
)

// saoUseSIMD8 报告当前构建与 CPU 是否可走 8 位 SIMD 行内核,并要求
// 位深移位落在魔数乘法可表达的 1..15。
func saoUseSIMD8(shift int) bool {
	return hasAVX2 && shift >= 1 && shift <= 15
}

// saoPlaneRows8 判断该次行调用是否可走 8 位 SIMD 内核;16 位平面、
// 移位越界或非 255 上限时返回 false 保持标量路径。
func saoPlaneRows8[P pixel](dst, src []P, shift int, maxV int32) ([]uint8, []uint8, bool) {
	if !saoUseSIMD8(shift) || maxV != 255 {
		return nil, nil, false
	}

	d, ok := any(dst).([]uint8)
	if !ok {
		return nil, nil, false
	}

	s, ok := any(src).([]uint8)
	if !ok {
		return nil, nil, false
	}

	return d, s, true
}

// saoEdgeRows8 是 Edge 行的 8 位视图提取,语义同 saoPlaneRows8。
func saoEdgeRows8[P pixel](dst, src, na, nb []P, maxV int32) ([]uint8, []uint8, []uint8, []uint8, bool) {
	if !hasAVX2 || maxV != 255 {
		return nil, nil, nil, nil, false
	}

	d, ok := any(dst).([]uint8)
	if !ok {
		return nil, nil, nil, nil, false
	}

	s, ok := any(src).([]uint8)
	if !ok {
		return nil, nil, nil, nil, false
	}

	a, ok := any(na).([]uint8)
	if !ok {
		return nil, nil, nil, nil, false
	}

	b, ok := any(nb).([]uint8)
	if !ok {
		return nil, nil, nil, nil, false
	}

	return d, s, a, b, true
}

// saoBandPlan 保存一个 Band 参数组的预计算表,同一 CTB 的多行复用,
// 避免每行重复构造偏移表与标量绝对值。
type saoBandPlan struct {
	band   int
	shift  int
	mul    uint16
	offset [4]int32
	mag    [4]uint16
	neg    [4]bool
	table  [32]int16
}

// makeSaoBandPlan 由 Band 参数构造预计算计划;offset 长度固定 4。
func makeSaoBandPlan(band int, offset *[4]int32, shift int) saoBandPlan {
	p := saoBandPlan{band: band, shift: shift, offset: *offset}
	p.mul = uint16(1) << uint(16-shift)
	for j := range 4 {
		p.neg[j] = offset[j] < 0
		v := uint16(offset[j])
		if p.neg[j] {
			v = uint16(-offset[j])
			p.table[j] = -int16(v)
		} else {
			p.table[j] = int16(v)
		}
		p.mag[j] = v
	}
	return p
}

// saoBandRowSIMD8 处理一行 Band 偏移:n 为样本数(src/dst 为行尾切片,
// 长度可能大于 n),band 为 bandPosition,offset 为 4 个 band 偏移,
// shift 为位深-5(1..15),maxV 恒为 255(越界由调用方回标量)。
func saoBandRowSIMD8(dst, src []uint8, n, band int, offset *[4]int32, shift int, maxV int32) {
	if n == 0 {
		return
	}
	if maxV != 255 || shift < 1 || shift > 15 {
		saoBandRowScalar8(dst, src[:n], band, offset, shift, maxV)
		return
	}
	plan := makeSaoBandPlan(band, offset, shift)
	saoBandRowSIMD8Plan(dst, src, n, &plan, maxV)
}

// saoBandRowSIMD8Plan 使用预计算计划处理一行 Band 偏移。
func saoBandRowSIMD8Plan(dst, src []uint8, n int, plan *saoBandPlan, maxV int32) {
	if n == 0 {
		return
	}
	if maxV != 255 || plan.shift < 1 || plan.shift > 15 {
		saoBandRowScalar8(dst, src[:n], plan.band, &plan.offset, plan.shift, maxV)
		return
	}
	m := min(n, len(dst), len(src))
	x := 0
	// 32 像素 AVX-512 主循环：32 项带符号偏移表 + VPERMW 一次查表，
	// k∈[0,3] 取对应偏移、k≥4 取 0，再饱和加减并夹到 [0,255]。
	if m >= 32 && archsimd.X86.AVX512() {
		mv := archsimd.BroadcastUint16x32(plan.mul)
		bv := archsimd.BroadcastUint16x32(uint16(plan.band))
		b31 := archsimd.BroadcastUint16x32(31)
		tab := archsimd.LoadInt16x32Array(&plan.table)
		c255 := archsimd.BroadcastInt16x32(255)
		for ; x+32 <= m; x += 32 {
			vu := archsimd.LoadUint8x32(src[x : x+32]).ExtendToUint16()
			k := vu.MulHigh(mv).Sub(bv).And(b31)
			out := vu.AsInt16x32().Add(tab.Permute(k)).Max(archsimd.BroadcastInt16x32(0)).Min(c255)
			out.AsUint16x32().SaturateToUint8().Store(dst[x : x+32])
		}
	}
	// 16 像素 AVX2 主循环（旧 CPU 或不足 32 的尾段）。
	if x+16 <= m {
		mv := archsimd.BroadcastUint16x16(plan.mul)
		bv := archsimd.BroadcastUint16x16(uint16(plan.band))
		b31 := archsimd.BroadcastUint16x16(31)
		c255 := archsimd.BroadcastUint16x16(255)
		ks := [4]archsimd.Uint16x16{
			archsimd.BroadcastUint16x16(0), archsimd.BroadcastUint16x16(1),
			archsimd.BroadcastUint16x16(2), archsimd.BroadcastUint16x16(3),
		}
		offs := [4]archsimd.Uint16x16{
			archsimd.BroadcastUint16x16(plan.mag[0]), archsimd.BroadcastUint16x16(plan.mag[1]),
			archsimd.BroadcastUint16x16(plan.mag[2]), archsimd.BroadcastUint16x16(plan.mag[3]),
		}
		for ; x+16 <= m; x += 16 {
			v := archsimd.LoadUint8x16(src[x : x+16]).ExtendToUint16()
			k := v.MulHigh(mv).Sub(bv).And(b31)
			out := v
			for j := range 4 {
				var sel archsimd.Uint16x16
				if plan.neg[j] {
					sel = v.SubSaturated(offs[j])
				} else {
					sel = v.AddSaturated(offs[j])
				}
				out = sel.Merge(out, k.Equal(ks[j]))
			}
			out = v.Merge(out, k.Greater(ks[3])).Min(c255)
			out.SaturateToUint8().Store(dst[x : x+16])
		}
	}
	if x < m && m-x >= 8 {
		// 8..15 样本尾段:一次 16 通道掩码加载/写回,避免逐像素标量分类。
		mv := archsimd.BroadcastUint16x16(plan.mul)
		bv := archsimd.BroadcastUint16x16(uint16(plan.band))
		b31 := archsimd.BroadcastUint16x16(31)
		c255 := archsimd.BroadcastUint16x16(255)
		ks := [4]archsimd.Uint16x16{
			archsimd.BroadcastUint16x16(0), archsimd.BroadcastUint16x16(1),
			archsimd.BroadcastUint16x16(2), archsimd.BroadcastUint16x16(3),
		}
		offs := [4]archsimd.Uint16x16{
			archsimd.BroadcastUint16x16(plan.mag[0]), archsimd.BroadcastUint16x16(plan.mag[1]),
			archsimd.BroadcastUint16x16(plan.mag[2]), archsimd.BroadcastUint16x16(plan.mag[3]),
		}
		v8, _ := archsimd.LoadUint8x16Part(src[x:m])
		v := v8.ExtendToUint16()
		k := v.MulHigh(mv).Sub(bv).And(b31)
		out := v
		for j := range 4 {
			var sel archsimd.Uint16x16
			if plan.neg[j] {
				sel = v.SubSaturated(offs[j])
			} else {
				sel = v.AddSaturated(offs[j])
			}
			out = sel.Merge(out, k.Equal(ks[j]))
		}
		out = v.Merge(out, k.Greater(ks[3])).Min(c255)
		out.SaturateToUint8().StorePart(dst[x:m])
		x = m
	}
	if x < n {
		end := min(n, len(dst), len(src))
		if x < end {
			saoBandRowScalar8(dst[x:end], src[x:end], plan.band, &plan.offset, plan.shift, maxV)
		}
	}
}

// saoEdgeRowSIMD8 处理一行 Edge 偏移:src/na/nb 为当前行与两邻居行的
// 行尾切片,n 为样本数(切片长度可能大于 n);分类与截断同 8.7.3,
// 要求 offset[0..1]>=0、offset[2..3]<=0。
func saoEdgeRowSIMD8(dst, src, na, nb []uint8, n int, offset *[4]int32, maxV int32) {
	if n == 0 {
		return
	}
	if maxV != 255 || offset[0] < 0 || offset[1] < 0 || offset[2] > 0 || offset[3] > 0 {
		saoEdgeRowScalar8(dst, src[:n], na[:n], nb[:n], offset, maxV)
		return
	}
	m := min(n, len(dst), len(src), len(na), len(nb))
	x := 0
	var mag [4]uint16
	for j := range 4 {
		v := uint16(offset[j])
		if offset[j] < 0 {
			v = uint16(-offset[j])
		}
		mag[j] = v
	}
	if m >= 32 && archsimd.X86.AVX512() {
		c255 := archsimd.BroadcastUint16x32(255)
		offs := [4]archsimd.Uint16x32{
			archsimd.BroadcastUint16x32(mag[0]), archsimd.BroadcastUint16x32(mag[1]),
			archsimd.BroadcastUint16x32(mag[2]), archsimd.BroadcastUint16x32(mag[3]),
		}
		for ; x+32 <= m; x += 32 {
			v := archsimd.LoadUint8x32(src[x : x+32]).ExtendToUint16()
			va := archsimd.LoadUint8x32(na[x : x+32]).ExtendToUint16()
			vb := archsimd.LoadUint8x32(nb[x : x+32]).ExtendToUint16()
			ltA, gtA, eqA := v.Less(va), v.Greater(va), v.Equal(va)
			ltB, gtB, eqB := v.Less(vb), v.Greater(vb), v.Equal(vb)
			out := v
			out = v.AddSaturated(offs[0]).Merge(out, ltA.And(ltB))
			out = v.AddSaturated(offs[1]).Merge(out, ltA.And(eqB).Or(eqA.And(ltB)))
			out = v.SubSaturated(offs[2]).Merge(out, gtA.And(eqB).Or(eqA.And(gtB)))
			out = v.SubSaturated(offs[3]).Merge(out, gtA.And(gtB))
			out = out.Min(c255)
			out.SaturateToUint8().Store(dst[x : x+32])
		}
	}
	if x+16 <= m {
		c255 := archsimd.BroadcastUint16x16(255)
		offs := [4]archsimd.Uint16x16{
			archsimd.BroadcastUint16x16(mag[0]), archsimd.BroadcastUint16x16(mag[1]),
			archsimd.BroadcastUint16x16(mag[2]), archsimd.BroadcastUint16x16(mag[3]),
		}
		for ; x+16 <= m; x += 16 {
			v := archsimd.LoadUint8x16(src[x : x+16]).ExtendToUint16()
			va := archsimd.LoadUint8x16(na[x : x+16]).ExtendToUint16()
			vb := archsimd.LoadUint8x16(nb[x : x+16]).ExtendToUint16()
			ltA, gtA, eqA := v.Less(va), v.Greater(va), v.Equal(va)
			ltB, gtB, eqB := v.Less(vb), v.Greater(vb), v.Equal(vb)
			out := v
			out = v.AddSaturated(offs[0]).Merge(out, ltA.And(ltB))
			out = v.AddSaturated(offs[1]).Merge(out, ltA.And(eqB).Or(eqA.And(ltB)))
			out = v.SubSaturated(offs[2]).Merge(out, gtA.And(eqB).Or(eqA.And(gtB)))
			out = v.SubSaturated(offs[3]).Merge(out, gtA.And(gtB))
			out = out.Min(c255)
			out.SaturateToUint8().Store(dst[x : x+16])
		}
	}
	if x < m && m-x >= 8 {
		c255 := archsimd.BroadcastUint16x16(255)
		offs := [4]archsimd.Uint16x16{
			archsimd.BroadcastUint16x16(mag[0]), archsimd.BroadcastUint16x16(mag[1]),
			archsimd.BroadcastUint16x16(mag[2]), archsimd.BroadcastUint16x16(mag[3]),
		}
		v8, _ := archsimd.LoadUint8x16Part(src[x:m])
		v := v8.ExtendToUint16()
		va8, _ := archsimd.LoadUint8x16Part(na[x:m])
		va := va8.ExtendToUint16()
		vb8, _ := archsimd.LoadUint8x16Part(nb[x:m])
		vb := vb8.ExtendToUint16()
		ltA, gtA, eqA := v.Less(va), v.Greater(va), v.Equal(va)
		ltB, gtB, eqB := v.Less(vb), v.Greater(vb), v.Equal(vb)
		out := v
		out = v.AddSaturated(offs[0]).Merge(out, ltA.And(ltB))
		out = v.AddSaturated(offs[1]).Merge(out, ltA.And(eqB).Or(eqA.And(ltB)))
		out = v.SubSaturated(offs[2]).Merge(out, gtA.And(eqB).Or(eqA.And(gtB)))
		out = v.SubSaturated(offs[3]).Merge(out, gtA.And(gtB))
		out = out.Min(c255)
		out.SaturateToUint8().StorePart(dst[x:m])
		x = m
	}
	if x < n {
		end := min(n, len(dst), len(src), len(na), len(nb))
		if x < end {
			saoEdgeRowScalar8(dst[x:end], src[x:end], na[x:end], nb[x:end], offset, maxV)
		}
	}
}
