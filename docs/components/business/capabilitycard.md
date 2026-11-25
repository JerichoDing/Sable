# Capability Card（业务组件）

## 1. 目的、适用场景与边界

统一能力中心卡片（MCP / Skill / CLI）：脉冲健康点、作用域/更新/核心徽标、工具与用量计数、启停 Switch 与试连/编辑/更新/晋升动作。

- **依赖方向**：严格单向依赖 `internal/theme ← internal/components ← internal/business/components/capabilitycard`，禁止反向依赖 `internal/app`、`internal/chat` 或 Sidecar。
- **源码**：`internal/business/components/capabilitycard/capabilitycard.go`
- **入口**：`capabilitycard.View(c, capabilitycard.Props{...})`

## 2. 状态矩阵

| 状态 | 视觉与交互表现 |
|---|---|
| `ok / error / needs_auth / disabled` | 脉冲点分别映射 `p.Success` / `p.Danger` / `p.Warning` / `p.Muted` |
| `busy` | 试连按钮呈现加载态并禁用启停与删除 |
| `core-protected` | 展示「核心」徽标，锁定 Switch 与隐藏删除按钮 |
| `has-update` | 展示「有更新」徽标与「更新」主按钮 |
| `hover / press / focus` | 遵循 `components.Button` 与 `components.Switch` 规范 |

## 3. 验证

```bash
go test ./internal/business/components/capabilitycard/... -count=5
```
