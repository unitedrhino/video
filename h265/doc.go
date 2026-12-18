// Package h265 汇集纯 Go 的 HEVC(H.265) 视频与 HEIC 图像编解码能力，
// 与 h264 包平级，供服务端在零 cgo、零外部进程约束下处理 H.265 媒体。
//
// 本目录源码于 2026-10 完整复刻自 github.com/gen2brain/h265（MIT 许可，
// 上游说明见 README-upstream.md，许可证见 LICENSE），import 路径已统一为
// github.com/unitedrhino/video/h265，未做任何能力裁剪：
//
//   - hevc：H.265 解码（8–16bit、4:2:0/4:2:2/4:4:4/单色、tiles、
//     wavefront、PCM、无损、scaling lists、Range Extensions，JCT-VC
//     一致性套件 byte-exact）与 intra-only 编码（IDR，含去块/SAO/PCM）
//   - heic：HEIC/HEIF 图像解码与编码（含 alpha、grid、缩略图）
//   - SIMD：amd64(AVX2/AVX-512)、arm64(NEON)、riscv64(RVV) 汇编，
//     可用 -tags noasm 回退纯标量
//
// 已知限制（继承上游，截至复刻时点）：hevc 编码器在 4:4:4 + PCM +
// 10/12bit 组合下 TestEncodeBitDepth 有 16 例失败（ffmpeg 仲裁像素
// 不符）；解码方向与 8bit 编码不受影响。
//
// 典型用法见 hevc 与 heic 包文档；H.265→H.264 纯 Go 转码管线见
// h265/transcode，硬件转码后端见 h265/rkmpp（RK3576 MPP）与 h265/vaapi（Linux VA-API）。
package h265
