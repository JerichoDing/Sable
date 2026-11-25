# PP-14 视觉与媒体能力实施计划

**Goal:** 在现有 Markdown Chat 上补齐工作台 `generated/media` 的安全本地图片回显与媒体入口，确保 Markdown 图片只加载白名单目录；图像 provider/真实生成 API 维持后续增量。

**Architecture:** 复用 MyGo `ui/markdown` 的 `LoadImage`/`FileImages` 能力，Chat 将工作台 `generated/media` 作为唯一图片根目录，并在 loader 层做 realpath 边界校验。工作台补建 `generated/media` 目录和「打开媒体目录」入口；不新增未经验证的图像 provider，不把远程 URL、data URL 或 Vault 路径直接加载进 UI。

**Scope:** 首版完成媒体目录、白名单图片回显、路径穿越/远程地址拒绝、设置/工作台入口；实际图像生成渠道留后续 PP-14b。
