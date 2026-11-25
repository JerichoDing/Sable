# Vault Tree（业务组件）

## 1. 目的、适用场景与边界

Obsidian Vault 目录树：文件/文件夹展开与新建删除、底部 Vault 切换器、Agent 写入开关（默认关闭）与不可访问错误横幅。

- **依赖方向**：严格单向依赖 `internal/theme ← internal/components ← internal/business/components/vaulttree`，禁止反向依赖 `internal/app`、`internal/chat` 或 Sidecar。
- **源码**：`internal/business/components/vaulttree/vaulttree.go`
- **入口**：`vaulttree.View(c, vaulttree.Props{...})`

## 2. 状态矩阵

| 状态 | 视觉与交互表现 |
|---|---|
| `default` | `p.Sidebar` 表面 + 缩进目录树与只读保护提示 |
| `hover` | 目录/文档行呈现 `p.Hover` |
| `selected` | 当前打开文档采用 `p.AccentTint` + `p.AccentInk` |
| `error` | 库不存在/无权限/符号链接被拦截时展示 `p.DangerTint` 明确错误提示 |
| `switcher-open` | 展开可用 Vault 列表与「打开本地文件夹…」入口 |
| `disabled` | 禁用树导航、文件操作与切换器 |

## 3. 验证

```bash
go test ./internal/business/components/vaulttree/... -count=5
```
