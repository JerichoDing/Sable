# R-M2.1 交接文档：权限确认（Approval 通路）

> 交接对象：R-M2.2（文件栏）负责人
> 完成时间：2026-11-07 · 验收状态：**通过**（真实链路双向验证）

## 验收结果

| 验收项 | 结果 |
|---|---|
| 工具执行前弹确认 | ✅ 真实 GLM 写文件任务：`write` 执行前收到 `permission-request`（`e2e-permission.ts`） |
| 阻止生效 | ✅ 裁决 allow=false → 文件未创建、Agent 收到阻止原因 |
| 允许生效 | ✅ 裁决 allow=true → 文件创建成功 |
| Go UI | ✅ Chat 弹窗（工具名 + 输入预览 + 允许/阻止；backdrop 关闭=阻止）；单测覆盖挂起/裁决/渲染 |

## 实现内容

- **协议 v1 权限组落地**（双侧）：`Event{type:"permission-request", requestId, toolName, toolInput}` + RPC `resolvePermission{sessionId, requestId, allow, reason}`。
- **sidecar**（`permissions.ts`）：
  - `PermissionGate`：requestId → 挂起 Promise 表；`resolve` 裁决；`flush`（abort/closeSession 时放行全部，防死等）。
  - `buildPermissionExtension`：InlineExtension `on("tool_call")` 拦截——**写操作/命令确认**（bash/edit/write/powershell + 自定义工具），只读（read/grep/ls/find）直接放行。
  - `PiSession.create` 经 `DefaultResourceLoader({extensionFactories})` 注入（这是 SDK 运行时扩展的正规入口，**后续 AskUser/计划模式同路径**）。
- **Go**：`pi.Client.ResolvePermission`；Chat `perm *permissionRequest` 状态（同时至多一条——SDK 顺序执行工具）+ Modal 弹窗 + 裁决下发。

## 设计要点（R-M2 后续必读）

1. **挂起式确认**：SDK 的 `tool_call` handler 返回 Promise 即挂起（agent 等待），这是权限/AskUser 类交互的统一模式。超时策略：v1 无超时（UI 不裁决就一直等），abort 兜底 flush。
2. **确认策略在 sidecar**（`CONFIRM_TOOLS` 集合）——R-M2.x 做「会话级策略配置」（协议加 setting 或 createSession 参数：全部确认/仅写操作/全自动）。
3. **backdrop 关闭=阻止**（保守默认）；「本次允许后不再问」未做（需要策略状态，同上条一起）。
4. `permission-request` 复用 Event 的 toolName/toolInput 字段，Go 侧事件循环已按 type 分发，无侵入。

## 给 R-M2.2 的接入指引（文件栏）

目标：「文件」导航页——项目树 + 文件预览，纯 Go 侧。

1. **导航**：`internal/app` 侧栏加 navItem（iconFile，24pt 网格）；`filesView`。
2. **项目树**：`ui.Outline`（框架自带，懒加载见 api_gen 注释）；数据 = `internal/app` 持有 `fileTree` 状态（root=Chat 的 projectRoot 即 cwd；目录懒展开 `os.ReadDir`；gitignore 过滤可后置——先隐藏 `.git/node_modules/build/dist`）。
3. **预览**：三档——markdown（`markdown.View` 只读）、代码/文本（`ui/editor` 只读模式或 `ui.Text` + 等宽；查 editor 的只读 API）、图片（`ui.Image`/ImageSource 读文件）。大文件（>1MB）只显前 64KB + 提示。
4. **布局**：左树（240px，同 Chat 会话栏模式）+ 右预览区；点树节点载入。
5. 测试：树构建/懒加载纯逻辑测试；预览渲染用 NewTester（markdown/文本路径）。AGENTS.md 口径：不测框架、不测文件系统本身。
6. 与 Chat 联动（R-M2.x）：文件右键「让 Agent 读这个文件」→ 填 prompt——需要跨页状态（App 级共享），可后置。

## 遗留

- 确认策略固定（写+命令）；「记住选择/白名单」未做。
- permission-request 无队列（SDK 串行执行工具，同时至多一条成立；并行工具批次出现时需改列表——SDK 当前语义下安全）。
- pi 包集成测试偶发失败（重跑稳定；并行 spawn sidecar 的资源竞争嫌疑，CI 建议单跑该包或串行 `-p 1`）。
