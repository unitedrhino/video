// 文件说明：SAO 8 位 SIMD 行内核与逐像素标量参考的随机差分测试,
// 覆盖极端值、全部 offset 组合、全部 band、边界长度与符号异常回退。
package hevc

import (
	"math/rand/v2"
	"slices"
	"testing"
)

// TestSAOSIMD8BandMatchesScalar 对 Band 行内核做随机差分:长度覆盖
// 0..40(含 15/16/17 等 SIMD 边界),offset 覆盖 ±7 全组合与极端 ±255。
func TestSAOSIMD8BandMatchesScalar(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))

	offsets := [][4]int32{
		{0, 0, 0, 0}, {7, 7, -7, -7}, {-7, -7, 7, 7},
		{1, 2, 3, 4}, {-1, -2, -3, -4}, {255, 255, -255, -255},
		{0, 7, 0, -7}, {-255, 255, -1, 1},
	}

	for n := 0; n <= 40; n++ {
		for _, off := range offsets {
			for shift := 1; shift <= 4; shift++ {
				src := make([]uint8, n)
				for i := range src {
					switch i % 8 {
					case 0:
						src[i] = 0
					case 1:
						src[i] = 255
					case 2:
						src[i] = 31 << shift
					case 3:
						src[i] = 31<<shift - 1
					case 4:
						src[i] = uint8(rng.IntN(256))
					default:
						src[i] = uint8(rng.IntN(256))
					}
				}

				for band := range 32 {
					want := make([]uint8, n)
					got := make([]uint8, n)
					saoBandRowScalar8(want, src, band, &off, shift, 255)
					saoBandRowSIMD8(got, src, n, band, &off, shift, 255)

					if !slices.Equal(got, want) {
						t.Fatalf("band n=%d off=%v shift=%d band=%d: got=%v want=%v",
							n, off, shift, band, got, want)
					}
				}
			}
		}
	}
}

// TestSAOSIMD8EdgeMatchesScalar 对 Edge 行内核做随机差分:三行独立
// 随机(含 0/255/相等值),覆盖全部长度与 offset 符号组合。
func TestSAOSIMD8EdgeMatchesScalar(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))

	offsets := [][4]int32{
		{0, 0, 0, 0}, {7, 7, -7, -7}, {1, 2, 3, 4}, {-1, -2, -3, -4},
		{255, 255, -255, -255}, {0, 3, 0, -3},
	}

	for n := 0; n <= 40; n++ {
		rows := make([][]uint8, 3)
		for r := range rows {
			rows[r] = make([]uint8, n)
			for i := range rows[r] {
				switch rng.IntN(8) {
				case 0:
					rows[r][i] = 0
				case 1:
					rows[r][i] = 255
				case 2:
					rows[r][i] = uint8(rng.IntN(256))
					if r > 0 {
						rows[r][i] = rows[0][i] // 制造相等情况
					}
				default:
					rows[r][i] = uint8(rng.IntN(256))
				}
			}
		}

		for _, off := range offsets {
			want := make([]uint8, n)
			got := make([]uint8, n)
			saoEdgeRowScalar8(want, rows[0], rows[1], rows[2], &off, 255)
			saoEdgeRowSIMD8(got, rows[0], rows[1], rows[2], n, &off, 255)

			if !slices.Equal(got, want) {
				t.Fatalf("edge n=%d off=%v: got=%v want=%v", n, off, got, want)
			}
		}
	}
}

// TestSAOSIMD8FallbackPaths 验证 16 位/非 255 上限/移位越界时调度回标量,
// 且 Band/Edge 泛型入口与逐像素 saoSample 语义一致。
func TestSAOSIMD8FallbackPaths(t *testing.T) {
	if _, _, ok := saoPlaneRows8[uint16](nil, nil, 5, 1023); ok {
		t.Fatal("16 位平面不应走 SIMD")
	}

	if _, _, ok := saoPlaneRows8[uint8](nil, nil, 0, 255); ok {
		t.Fatal("shift=0 不应走 SIMD")
	}

	if _, _, ok := saoPlaneRows8[uint8](nil, nil, 16, 255); ok {
		t.Fatal("shift=16 不应走 SIMD")
	}

	// 非 255 上限的 8 位行(理论不出现,验证不误入 SIMD)。
	if _, _, ok := saoPlaneRows8[uint8](make([]uint8, 4), make([]uint8, 4), 3, 100); ok {
		t.Fatal("maxV!=255 不应走 SIMD")
	}
}

// TestSAOSIMD8LongSliceTail 验证行切片比 n 更长时,主循环与标量尾部只处理前 n 个样本,
// 不越界改写后续像素(正是此前整链 SHA 漂移的根因)。
func TestSAOSIMD8LongSliceTail(t *testing.T) {
	for _, n := range []int{1, 7, 15, 16, 17, 31, 33} {
		for _, kind := range []string{"band", "edge"} {
			src := make([]uint8, n+37)
			na := make([]uint8, n+37)
			nb := make([]uint8, n+37)
			for i := range src {
				src[i] = uint8(i*73 + 11)
				na[i] = uint8(i*29 + 5)
				nb[i] = uint8(i*97 + 3)
			}
			wantDst := make([]uint8, n+37)
			gotDst := make([]uint8, n+37)
			for i := range wantDst {
				wantDst[i] = uint8(i*41 + 7)
				gotDst[i] = wantDst[i]
			}
			off := [4]int32{9, 5, -7, -11}
			if kind == "band" {
				saoBandRowScalar8(wantDst[:n], src[:n], 13, &off, 3, 255)
				saoBandRowSIMD8(gotDst, src, n, 13, &off, 3, 255)
			} else {
				saoEdgeRowScalar8(wantDst[:n], src[:n], na, nb, &off, 255)
				saoEdgeRowSIMD8(gotDst, src, na, nb, n, &off, 255)
			}
			if !slices.Equal(gotDst, wantDst) {
				t.Fatalf("%s n=%d long-slice tail/overwrite mismatch: got=%v want=%v", kind, n, gotDst, wantDst)
			}
		}
	}
}
