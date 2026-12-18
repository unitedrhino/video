// 文件说明：H.264 对角半像素插值的可移植逐像素实现。
package h264enc

// diagRow8Scalar 对六行中间结果执行对角六抽头滤波，并输出八个饱和像素。
func diagRow8Scalar(s0, s1, s2, s3, s4, s5 []int16, dst []uint8) {
	for x := 0; x < 8; x++ {
		half := int(s0[x]) - 5*int(s1[x]) + 20*int(s2[x]) +
			20*int(s3[x]) - 5*int(s4[x]) + int(s5[x])
		dst[x] = byteclip((half + 512) >> 10)
	}
}
