# Context Cards（业务组件 #09）

## 目的、适用场景与边界

实现 Beautiful UI 的 **Context Cards**：以紧凑卡片集合展示检索到的记忆、知识库或文件上下文片段，包含总数徽标、来源类型标签、**缺来源时的诚实标注（“来源未知”）**、全文展开、复制确认及受授权保护的打开回调。

- **适用**：长期记忆片段总览、知识库/Vault 检索结果、会话引用的上下文文件清单。
- **不适用**：带行号的代码全文预览或 Git Diff（请用 `codeblock`）。
- 打开外部路径前必须由调用方校验授权（`CanOpen: true` + `OnOpen`）。

[查看包定义](../../../internal/business/components/contextcards/)。

## 调用示例

[Gallery 中的实际调用](../../../internal/business/components/gallery/gallery.go)。

## 状态矩阵、明暗 Token、动效、无障碍与音效

- **状态矩阵**：`default`（`Card` + `Hairline`）/ `expanded`（展开完整文本并启用 `.Selectable()`）/ `copied`（`motion.CopyFeedback` 短暂切为勾选图标）/ `missing-source`（`Location == ""` 时用 `Warning` 色显示“来源未知”，绝不编造路径）/ `empty`（`Inset` 居中空态卡）。
- **音效**：展开/收起按钮 `EventPress`，复制 `EventPress`，打开来源 `EventPress`。

## 异步、生命周期、安全与性能边界

- 组件不直接读取磁盘或调用系统打开文件；`OnOpen` 仅在 `CanOpen == true` 时显示并回调调用方做路径白名单检查。

## 使用页面、数据映射、差异与来源许可

- **生产使用点**：`internal/app/ui_memory.go`（未选中单文件时展示三层记忆片段总览卡片并支持一键直达编辑）。
- **参考与许可**：[Beautiful UI `#context-cards`](https://www.beautifului.dev/#context-cards)（MIT License）；截图见 `docs/references/beautifului/screenshots/context-cards-{light,dark}.png`。

## 测试与验证命令

```bash
go test ./internal/business/components/gallery/... ./internal/app -run "TestMemory" -count=5
```
