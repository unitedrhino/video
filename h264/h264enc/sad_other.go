//go:build !amd64 || noasm

// 文件说明：非 amd64 或 -tags noasm 构建下的汇编函数兜底实现,
// 与 amd64 汇编版数值语义完全一致(纯 Go 计算)。
package h264enc

import "unsafe"

// sadRow 以指针与行距取一行 16 字节像素。
func sadRow(p *uint8, stride uintptr, r int) []uint8 {
	return unsafe.Slice((*uint8)(unsafe.Add(unsafe.Pointer(p), uintptr(r)*stride)), 16)
}

// avgRowsAsm 兜底:纯 Go 逐字节 (a+b+1)>>1,与 PAVGB 版数值一致。
func avgRowsAsm(a, b, dst *uint8, rows int, aStride, bStride uintptr) {
	for y := 0; y < rows; y++ {
		ar := sadRow(a, aStride, y)
		br := sadRow(b, bStride, y)
		dr := sadRow(dst, 16, y)
		for x := range dr {
			dr[x] = uint8((uint32(ar[x]) + uint32(br[x]) + 1) >> 1)
		}
	}
}

// hpelHorRowRawAsm 计算 16 像素水平六抽头滤波的未舍入 int16 中间值。
// src 指向含滤波窗口的行窗口起点,dst 接收连续 16 个结果。
func hpelHorRowRawAsm(src *uint8, dst *int16) {
	row := unsafe.Slice(src, 21)
	d := unsafe.Slice(dst, 16)
	for x := range d {
		d[x] = int16(int(row[x]) + int(row[x+5]) -
			5*(int(row[x+1])+int(row[x+4])) +
			20*(int(row[x+2])+int(row[x+3])))
	}
}

// hpelHorRowAsm 兜底:纯 Go 水平半像素行(6 抽头+舍入右移+饱和截断),
// 与 sad_amd64.s 汇编版数值一致。
func hpelHorRowAsm(src *uint8, dst *uint8) {
	row := unsafe.Slice(src, 21)
	d := unsafe.Slice(dst, 16)
	for x := range d {
		v := int(row[x]) - 5*int(row[x+1]) + 20*int(row[x+2]) +
			20*int(row[x+3]) - 5*int(row[x+4]) + int(row[x+5])
		d[x] = byteclip((v + 16) >> 5)
	}
}

// hpelVerRowAsm 兜底:纯 Go 垂直半像素行,与汇编版数值一致。
func hpelVerRowAsm(r0, r1, r2, r3, r4, r5, dst *uint8) {
	a, b, c, e, f, g := unsafe.Slice(r0, 16), unsafe.Slice(r1, 16), unsafe.Slice(r2, 16),
		unsafe.Slice(r3, 16), unsafe.Slice(r4, 16), unsafe.Slice(r5, 16)
	d := unsafe.Slice(dst, 16)
	for x := range d {
		v := int(a[x]) - 5*int(b[x]) + 20*int(c[x]) +
			20*int(e[x]) - 5*int(f[x]) + int(g[x])
		d[x] = byteclip((v + 16) >> 5)
	}
}

// hpelVerRowRawAsm 兜底:从 6 条 int16 未舍入水平滤波行计算 16 像素垂直
// 六抽头半像素((+512)>>10 饱和截断),与 sad_amd64.s 汇编版数值一致。
func hpelVerRowRawAsm(r0, r1, r2, r3, r4, r5 *int16, dst *uint8) {
	a := unsafe.Slice(r0, 16)
	b := unsafe.Slice(r1, 16)
	c := unsafe.Slice(r2, 16)
	e := unsafe.Slice(r3, 16)
	f := unsafe.Slice(r4, 16)
	g := unsafe.Slice(r5, 16)
	d := unsafe.Slice(dst, 16)
	for x := 0; x < 16; x++ {
		half := int(a[x]) - 5*int(b[x]) + 20*int(c[x]) +
			20*int(e[x]) - 5*int(f[x]) + int(g[x])
		d[x] = byteclip((half + 512) >> 10)
	}
}
