# PP-13 Obsidian Vault 只读能力实施计划

配置 Vault 根目录后，让新 Agent 会话通过只读 `vault_list/vault_read` 工具引用 Vault 笔记，并在设置页提供安全的 Vault 配置与打开入口。

本计划已归档。实际交付、偏差及未验项目见[当轮交接](../../handoff/PP-13-vault.md)。现行实现可从[相关源码或测试](../../../sidecar/src/runtime/vault-tools.test.ts)追溯。

当轮范围：首版不做自动沉淀、双链图谱、写回、全库索引或 Obsidian 插件通信。
