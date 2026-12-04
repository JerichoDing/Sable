# Doc Editor（业务组件）

## 1. 目的、适用场景与边界

Obsidian 文档阅读与编辑双态组件：支持 `[[WikiLink#heading|alias]]` / `![[image]]` 预处理、保存态徽标、冲突横幅与引用到对话。

- **依赖方向**：严格单向依赖 `internal/theme ← internal/components ← internal/business/components/doceditor`，禁止反向依赖 `internal/app`、`internal/chat` 或 Sidecar。
- **源码**：`internal/business/components/doceditor/doceditor.go`
- **入口**：`doceditor.View(c, doceditor.Props{...})`

## 2. 状态矩阵

| 状态 | 视觉与交互表现 |
|---|---|
| `read` | `ui/markdown.View` 渲染，拦截 `sable-vault://wikilink` 锚点跳转与安全图片加载 |
| 元数据收起 / 展开 | 阅读时 YAML、TOML 默认折叠，展开可查看原文。元数据和代码块中的双链保持字面值，正文双链使用次品牌可读前景色，可跳转至笔记。 |
| `edit` | 多行编辑区 + 保存按钮与保存状态徽标（已保存/保存中/未保存/保存失败） |
| `conflict` | 外部/Agent 写入碰撞时展示 `p.WarningTint` 冲突横幅（复制草稿 / 丢弃重载） |
| `selection` | 存在选中摘录时展示 `p.AccentTint`「引用到对话」操作条 |
| `error / readonly / disabled` | 显示可读错误横幅或锁定编辑切换 |

## 3. 验证

```bash
go test ./internal/business/components/doceditor/... -count=5
```
