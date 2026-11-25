# Skill Tree Editor（业务组件）

## 1. 目的、适用场景与边界

双栏多文件 Skill 编辑器：左侧文件树（`SKILL.md` 置顶 + 新增/删除保护）+ 右侧文本编辑与乐观锁修订保存。

- **依赖方向**：严格单向依赖 `internal/theme ← internal/components ← internal/business/components/skilltreeeditor`，禁止反向依赖 `internal/app`、`internal/chat` 或 Sidecar。
- **源码**：`internal/business/components/skilltreeeditor/skilltreeeditor.go`
- **入口**：`skilltreeeditor.View(c, skilltreeeditor.Props{...})`

## 2. 状态矩阵

| 状态 | 视觉与交互表现 |
|---|---|
| `default` | 双栏布局，`SKILL.md` 恒排首位且禁止文件级删除 |
| `selected` | 当前文件项高亮为 `VariantPrimary` |
| `dirty` | 顶栏显示「未保存」`BadgeWarning` |
| `readonly` | 内置默认 Skill 展示「只读」徽标并禁用编辑与保存 |
| `binary` | 非文本文件右侧展示不可内联编辑提示 |
| `error / disabled` | 乐观锁冲突或 I/O 失败展示 `p.DangerTint` 横幅 |

## 3. 验证

```bash
go test ./internal/business/components/skilltreeeditor/... -count=5
```
