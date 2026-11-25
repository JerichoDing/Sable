# PP-13 Obsidian Vault 只读能力实施计划

**Goal:** 配置 Vault 根目录后，让新 Agent 会话通过只读 `vault_list/vault_read` 工具引用 Vault 笔记，并在设置页提供安全的 Vault 配置与打开入口。

**Architecture:** Vault 根目录作为 additive `SessionRequest.vaultRoot` 注入 sidecar；sidecar 工具只允许根目录内的 Markdown 读取，使用 realpath 防止 `..` 与 symlink 越界，不写回 Vault。Go 设置页保存根目录并提供 Obsidian URI/文件夹打开入口；checkpoint、记忆和 Vault 原文保持独立。

**Scope:** 首版不做自动沉淀、双链图谱、写回、全库索引或 Obsidian 插件通信。

---

### Task 1: settings/session 协议与 Vault 工具

- 修改 `internal/services/settings/settings.go` 增加 `VaultRoot`。
- 修改 `internal/protocol/protocol.go` / `sidecar/src/protocol.ts` 增加 `SessionRequest.VaultRoot`。
- 新建 `sidecar/src/runtime/vault-tools.ts`：`vault_list`、`vault_read`，只读、Markdown、路径边界和 symlink 校验。
- 修改 `sidecar/src/runtime/toolchain.ts`、`sidecar/src/session.ts` 注入工具。
- 新建工具测试和协议 roundtrip 测试。

### Task 2: Chat/App 会话注入

- Chat 增加 VaultRoot 设置入口与字段。
- 新建/恢复会话时透传 `VaultRoot`。
- App 从 settings store 读取并注入每个 Chat（包括 split Chat）。
- 增加 Chat/session request 测试。

### Task 3: 设置页 UI

- 数据与存储 tab 增加 Vault 根目录输入、保存按钮和打开按钮。
- macOS 优先使用 `obsidian://open?path=...`，失败/非 macOS 仍可打开 `file://` 路径。
- 使用现有 settings row/token/a11y 规范，补 UI 测试。

### Task 4: 全量回归与交接

- Go 全量、sidecar 全量、typecheck/build、DMG/codesign。
- 写 `docs/handoff/PP-13-vault.md`，更新批次三状态、矩阵与执行计划。
