# PP-16 多工作区交接（2026-11-10）

## 状态

- ✅ 设置页「数据与存储」增加项目工作区列表、添加和切换入口。
- ✅ 工作区列表持久化在 `settings.json` 的 `projectRoots` 字段。
- ✅ 切换工作区时重建主 Chat、终端、文件树和项目绑定状态，避免跨项目 session/event 串线。
- ✅ 每个工作区继续复用既有 projectRoot 隔离：sidecar session、memory、`.context`、Skills、Vault 会按项目传入。
- ✅ Automation Task 增加可选 `projectRoot`；跨工作区任务使用临时 Chat 执行，不切换用户当前工作区。

## 关键边界

- 当前工作区仍由 App 单选维护，切换属于显式用户操作。
- 不做跨工作区统一会话列表、跨项目搜索、权限模板继承或 managed project 创建。
- Automation 任务 `projectRoot` 为空时沿用当前工作区；填写后必须是可访问目录。
- 跨工作区 Automation 复用 sidecar 连接，但新建独立 session，不复用当前 Chat session。

## 验证

- `go test ./internal/... -count=1`：通过。
- `go vet ./internal/...`：通过。
- Automation 现有测试全量通过。
- 工作区切换核心逻辑复用已有 Chat Attach/AttachClient 和 Workbench/Settings 测试边界。
