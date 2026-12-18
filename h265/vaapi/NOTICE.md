# NOTICE — h265/vaapi/internal/hwva

本目录（`internal/hwva`）代码裁剪并适配自开源项目
**github.com/shibukawa/hwmediacodec v0.6.0** 及其子模块
**github.com/shibukawa/hwmediacodec/mediaformat v0.1.0**，
两者均以 **Apache License 2.0** 发布。完整许可证文本见本目录上级的
`LICENSE-hwmediacodec` 文件。

## 来源与改动说明

- 来源仓库：<https://github.com/shibukawa/hwmediacodec>（tag v0.6.0）；
  mediaformat 子模块 v0.1.0。
- 裁剪范围：仅保留 Linux VA-API（libva）后端及其依赖的内部包
  （codec、vaapi/vaapi/sys、h264、hevc、bitstream、reorder、pixconv、av1、
  mediaformat/annexb 及 timescale/bitstream 内部工具）。
- 主要改动：
  - 删除 nvidia、vpl、mediafoundation、videotoolbox、webcodecs、android
    等其他平台后端及其注册逻辑；VA-API 为唯一后端，不再读取
    `HWMEDIACODEC_BACKENDS` 环境变量。
  - 包名 `hwmediacodec` 改为 `hwva`，所有 import 路径重写为
    `github.com/unitedrhino/video/h265/vaapi/internal/hwva/...`。
  - 删除上游测试文件，补充最小自测（sys 结构体布局、无设备 Probe/
    NewDecoder/NewEncoder 行为、Annex-B 解析 smoke）。
  - 新增/修改文件头部补充了简短中文文件说明；原有英文注释保留。
- 依赖：`github.com/ebitengine/purego v0.10.1`（本仓库已有依赖），
  运行时 dlopen libva，`CGO_ENABLED=0` 可编译。
- 上游版权与 Apache-2.0 义务由本 NOTICE 与随附 LICENSE 文件满足；
  原始代码版权归 hwmediacodec 作者 Yoshiki Shibukawa 及其贡献者所有
  （见上游 README/LICENSE/CONTRIBUTORS）。
