# PP-13 Obsidian Vault 只读能力交接（2026-11-10）

## 状态与验收

- ✅ 设置页「数据与存储」增加 Obsidian Vault 根目录配置、保存和打开入口。
- ✅ VaultRoot 通过 additive `SessionRequest.vaultRoot` 注入新建/恢复的 Agent 会话。
- ✅ sidecar 新增只读 `vault_list` 与 `vault_read` 工具。
- ✅ `vault_read` 只允许 Vault 根目录内 Markdown，使用 `realpath` 防止 `..` 与 symlink 越界。
- ✅ 笔记超过 1MB、非 Markdown、不存在或 Vault 未配置时返回工具错误，不产生写操作。
- ✅ sidecar 全量回归：205 pass / 0 fail；Go 全量、vet、build、sidecar bundle/typecheck 均通过。

## 设计边界

Vault 根目录保存在应用设置：

```text
~/.mygo-pilot/mygopilot/settings.json
```

字段：

```json
{
  "vaultRoot": "/Users/example/Notes"
}
```

新会话收到：

```json
{
  "vaultRoot": "/Users/example/Notes"
}
```

sidecar 只在该根目录上挂载两个 custom tool：

- `vault_list(query?)`：递归列出最多 100 个 Markdown 路径，最大深度 5。
- `vault_read(path)`：读取相对 Vault 根目录的 `.md/.markdown` 文件，最大 1MB。

读取前先解析 Vault root 和目标文件的真实路径，再确认目标真实路径仍位于 Vault root 内；符号链接跳出根目录会被拒绝。

## 调用与生命周期

- Vault 配置变更对**新建/恢复会话**生效。
- 已运行会话的工具面不动态重载，避免中途改变 Agent 能看到的资源。
- Vault 原文不复制到工作台、不写入 checkpoint、不进入记忆系统。
- 设置页打开按钮使用 `file://` 路径打开 Vault 根目录；不会经过 shell。

## 已知边界

- 首版不做 Obsidian 插件通信、双链图谱、Properties 解析、引用 chip、自动沉淀或写回。
- `vault_list` 不是全库持久化索引，每次调用按深度/数量上限扫描。
- 当前 UI 只提供 Vault 根目录打开，不提供笔记选择器；Agent 使用 `vault_list` 后再调用 `vault_read`。
- 当前实现不会自动把 VaultRoot 加入项目 `@` 文件补全；Vault 访问通过 Agent 工具完成。
