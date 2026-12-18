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

// saoBandRowSIMD8 处理一行 Band 偏移:n 为样本数(src/dst 为行尾切片,
// 长度可能大于 n),band 为 bandPosition,offset 为 4 个 band 偏移,
// shift 为位深-5(1..15),maxV 恒为 255(越界由调用方回标量)。
func saoBandRowSIMD8(dst, src []uint8, n, band int, offset *[4]int32, shift int, maxV int32) {
	if n == 0 {
		return
	}

	// 魔数乘法要求 shift∈[1,15]:shift=0 时 1<<16 溢出,越界回标量。
	if maxV != 255 || shift < 1 || shift > 15 {
		saoBandRowScalar8(dst, src[:n], band, offset, shift, maxV)

		return
	}

	// v>>shift 用魔数乘法:magic=1<<(16-shift),mulhu(v,magic)>>16 恰为
	// v>>shift,规避 AVX2 缺失的 16 位变量移位。
	magic := [16]uint16{}
	bandV := [16]uint16{}
	mOff := [4][16]uint16{}
	mul := uint16(1) << uint(16-shift)
	for i := range magic {
		magic[i] = mul
		bandV[i] = uint16(band)
	}

	for j, o := range offset {
		v := uint16(o)
		if o < 0 {
			v = uint16(-o)
		}

		for i := range mOff[j] {
			mOff[j][i] = v
		}
	}

	mv := archsimd.LoadUint16x16Array(&magic)
	bv := archsimd.LoadUint16x16Array(&bandV)
	b31 := archsimd.LoadUint16x16Array(&saoB31)
	c255 := archsimd.LoadUint16x16Array(&saoC255)
	ks := [4]archsimd.Uint16x16{
		archsimd.LoadUint16x16Array(&saoK0),
		archsimd.LoadUint16x16Array(&saoK1),
		archsimd.LoadUint16x16Array(&saoK2),
		archsimd.LoadUint16x16Array(&saoK3),
	}
	offs := [4]archsimd.Uint16x16{
		archsimd.LoadUint16x16Array(&mOff[0]),
		archsimd.LoadUint16x16Array(&mOff[1]),
		archsimd.LoadUint16x16Array(&mOff[2]),
		archsimd.LoadUint16x16Array(&mOff[3]),
	}
	neg := [4]bool{offset[0] < 0, offset[1] < 0, offset[2] < 0, offset[3] < 0}

	// 行切片是平面尾部视图,长度只保证覆盖 n 个样本;固定向量读按 n/写按 len(dst) 收尾。
	m := min(n, len(dst), len(src))
	x := 0
	if archsimd.X86.AVX512() {
		// 32 像素 AVX-512 路径：常量广播后主循环省去每批构造与掩码数组装载。
		mv32 := archsimd.BroadcastUint16x32(mul)
		bv32 := archsimd.BroadcastUint16x32(uint16(band))
		b3132 := archsimd.BroadcastUint16x32(31)
		c25532 := archsimd.BroadcastUint16x32(255)
		var ks32 [4]archsimd.Uint16x32
		var offs32 [4]archsimd.Uint16x32
		for j := range 4 {
			ks32[j] = archsimd.BroadcastUint16x32(uint16(j))
			o := uint16(offset[j])
			if offset[j] < 0 {
				o = uint16(-offset[j])
			}
			offs32[j] = archsimd.BroadcastUint16x32(o)
		}
		for ; x+32 <= m; x += 32 {
			v := archsimd.LoadUint8x32(src[x : x+32]).ExtendToUint16()
			k := v.MulHigh(mv32).Sub(bv32).And(b3132)
			out := v
			for j := range 4 {
				var sel archsimd.Uint16x32
				if neg[j] {
					sel = v.SubSaturated(offs32[j])
				} else {
					sel = v.AddSaturated(offs32[j])
				}
				out = sel.Merge(out, k.Equal(ks32[j]))
			}
			out = v.Merge(out, k.Greater(ks32[3])).Min(c25532)
			out.SaturateToUint8().Store(dst[x : x+32])
		}
	}
	for ; x+16 <= m; x += 16 {
		v := archsimd.LoadUint8x16(src[x : x+16]).ExtendToUint16()

		// k=(v>>shift-band)&31:差值按 2^16 环绕后低 5 位与标量一致。
		k := v.MulHigh(mv).Sub(bv).And(b31)

		out := v
		for j := range 4 {
			sel := v // 偏移按符号走饱和加/减,天然保持 16 位不回绕。
			if neg[j] {
				sel = v.SubSaturated(offs[j])
			} else {
				sel = v.AddSaturated(offs[j])
			}

			out = sel.Merge(out, k.Equal(ks[j]))
		}

		// 未命中 band 的样本保持源值。
		out = v.Merge(out, k.Greater(ks[3])).Min(c255)

		out.SaturateToUint8().Store(dst[x : x+16])
	}

	if x < n {
		end := min(n, len(dst), len(src))
		if x < end {
			saoBandRowScalar8(dst[x:end], src[x:end], band, offset, shift, maxV)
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

	// 符号异常(理论不可达)时按 n 回标量,切片只保证 n 个样本可用。
	if maxV != 255 || offset[0] < 0 || offset[1] < 0 || offset[2] > 0 || offset[3] > 0 {
		saoEdgeRowScalar8(dst, src[:n], na[:n], nb[:n], offset, maxV)

		return
	}

	mOff := [4][16]uint16{}
	for j, o := range offset {
		v := uint16(o)
		if o < 0 {
			v = uint16(-o)
		}

		for i := range mOff[j] {
			mOff[j][i] = v
		}
	}

	c255 := archsimd.LoadUint16x16Array(&saoC255)
	offs := [4]archsimd.Uint16x16{
		archsimd.LoadUint16x16Array(&mOff[0]),
		archsimd.LoadUint16x16Array(&mOff[1]),
		archsimd.LoadUint16x16Array(&mOff[2]),
		archsimd.LoadUint16x16Array(&mOff[3]),
	}

	// 行切片只保证 n 个样本可用,固定向量读以源/邻居/写侧最短切片收尾,避免越界;残段交标量。
	m := min(n, len(dst), len(src), len(na), len(nb))

	x := 0
	if archsimd.X86.AVX512() {
		c25532 := archsimd.BroadcastUint16x32(255)
		var offs32 [4]archsimd.Uint16x32
		for j := range 4 {
			o := uint16(offset[j])
			if offset[j] < 0 {
				o = uint16(-offset[j])
			}
			offs32[j] = archsimd.BroadcastUint16x32(o)
		}
		for ; x+32 <= m; x += 32 {
			v := archsimd.LoadUint8x32(src[x : x+32]).ExtendToUint16()
			va := archsimd.LoadUint8x32(na[x : x+32]).ExtendToUint16()
			vb := archsimd.LoadUint8x32(nb[x : x+32]).ExtendToUint16()
			ltA, gtA, eqA := v.Less(va), v.Greater(va), v.Equal(va)
			ltB, gtB, eqB := v.Less(vb), v.Greater(vb), v.Equal(vb)
			out := v
			out = v.AddSaturated(offs32[0]).Merge(out, ltA.And(ltB))
			out = v.AddSaturated(offs32[1]).Merge(out, ltA.And(eqB).Or(eqA.And(ltB)))
			out = v.SubSaturated(offs32[2]).Merge(out, gtA.And(eqB).Or(eqA.And(gtB)))
			out = v.SubSaturated(offs32[3]).Merge(out, gtA.And(gtB))
			out = out.Min(c25532)
			out.SaturateToUint8().Store(dst[x : x+32])
		}
	}
	for ; x+16 <= m; x += 16 {
		v := archsimd.LoadUint8x16(src[x : x+16]).ExtendToUint16()
		va := archsimd.LoadUint8x16(na[x : x+16]).ExtendToUint16()
		vb := archsimd.LoadUint8x16(nb[x : x+16]).ExtendToUint16()

		// cat=sign(v-na)+sign(v-vb) 展开为 4 个互斥掩码:
		// -2=双小于,-1=一小于一相等,+1=一大于一相等,+2=双大于。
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

	if x < n {
		end := min(n, len(dst), len(src), len(na), len(nb))
		if x < end {
			saoEdgeRowScalar8(dst[x:end], src[x:end], na[x:end], nb[x:end], offset, maxV)
		}
	}
}
