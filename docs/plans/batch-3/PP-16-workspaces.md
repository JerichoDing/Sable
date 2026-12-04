# PP-16 多工作区实施计划

支持多个项目根目录的保存、切换和会话隔离，并让 Automation 任务可指定目标工作区执行。

本计划已归档。实际交付、偏差及未验项目见[当轮交接](../../handoff/PP-16-workspaces.md)。现行实现可从[相关源码或测试](../../../internal/workspace/workspace_test.go)追溯。

当轮范围：首版不做跨工作区统一会话列表、跨项目文件搜索或工作区权限模板；每个项目仍拥有独立 session/memory/.context/workbench。
