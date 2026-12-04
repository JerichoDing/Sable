# PP-14 视觉与媒体能力实施计划

在现有 Markdown Chat 上补齐工作台 `generated/media` 的安全本地图片回显与媒体入口，确保 Markdown 图片只加载白名单目录；图像 provider/真实生成 API 维持后续增量。

本计划已归档。实际交付、偏差及未验项目见[当轮交接](../../handoff/PP-14-media.md)。现行实现可从[相关源码或测试](../../../internal/vault/media_test.go)追溯。

当轮范围：首版完成媒体目录、白名单图片回显、路径穿越/远程地址拒绝、设置/工作台入口；实际图像生成渠道留后续 PP-14b。
