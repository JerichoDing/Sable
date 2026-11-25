# PP-16 多工作区实施计划

**Goal:** 支持多个项目根目录的保存、切换和会话隔离，并让 Automation 任务可指定目标工作区执行。

**Architecture:** 设置文件保存 `projectRoots`；App 切换时重建项目绑定的 Chat、终端、文件树和 sidecar 会话，避免事件串线。Automation Task 增加可选 `projectRoot`，跨工作区任务使用临时 Chat + 共享 sidecar 连接执行，不改变当前用户工作区。

**Scope:** 首版不做跨工作区统一会话列表、跨项目文件搜索或工作区权限模板；每个项目仍拥有独立 session/memory/.context/workbench。
