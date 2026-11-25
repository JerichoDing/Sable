# 记忆文件格式规范 v1

> PP-01 冻结（2026-11-09）。本文件是 mygo-pilot 记忆系统的格式权威；实现见 `sidecar/src/memory/store.ts`，UI 见 `internal/app/ui_memory.go`。
> 演进纪律：加可选字段 = 兼容；改语义/删字段 = 升 v2 并写迁移。

## 1. 路径约定

| 层 | 路径 | 说明 |
|---|---|---|
| 全局画像 | `~/.pilot/memory/user_profile.md` | 跨项目个人事实（≤5000 字符） |
| 项目索引 | `<projectRoot>/.pilot/memory/MEMORY.md` | 纯路由索引（≤3500 字符） |
| 项目专题 | `<projectRoot>/.pilot/memory/<topic>.md` | 按需读取的正文 |
| 归档 | `<projectRoot>/.pilot/memory/archive/<topic>-<ts>.md` | 已过期/已合并专题（可恢复） |
| 历史快照 | `<所在层>/history/<文件名去扩展名>/<yyyyMMdd-HHmmss>.md` | 每次 write 前自动落一份（同秒追加 -2/-3…） |

文件名安全规则：`[a-zA-Z0-9_-]+(\.md)?`，拒绝 `..`、绝对路径、路径分隔符。

## 2. schema 标记

- 正文件首行 HTML 注释：`<!-- pilot-memory v1 -->`。
- 读侧容错：缺标记按 v1 解析（不报错，不自动补写）。
- 写侧：memory 工具与 RPC 写入时若原文有标记则保留；无标记不强制注入。

## 3. 预算与警告（不阻断写入）

| 文件 | 预算 | 超限行为 |
|---|---|---|
| user_profile.md | 5000 字符（UTF-16 码元） | Write 返回 warn，UI 红点 badge |
| MEMORY.md | 3500 字符 | 同上；且归档入口提示 |

## 4. 索引行格式

`MEMORY.md` 主题区每条一行（≤1 行，禁止塞结论摘要）：

```markdown
- [主题名](topic.md) — 什么场景下读取
```

索引行超长（>120 字符）时 write 返回 warn，不阻断。

## 5. 条目风格（画像与专题正文）

- 每条一个 `- ` 单行条目；相邻记录来源/核验日期（如 `（2026-11-09 核验）`）。
- `memory_write` 工具的 appendLine 模式只接受单行条目（以 `- ` 开头），多行输入拒绝。
- 临时事实在行内标注有效期（如 `有效期至 2026-12-01`）。

## 6. 归档语义

- 归档动作 = 移动正文件到 `archive/`（文件名加时间戳）+ 从 `MEMORY.md` 移除该入口行。
- 索引不存在或无该入口时归档照常执行（幂等）。
- 归档不删历史快照；恢复 = 把归档文件写回正文件路径（走普通 write）。
