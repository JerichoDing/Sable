# PP-04 上下文管理 交接（2026-11-10）

## 状态与验收

- ✅ 协议 additive：`SessionRequest.AttachedDirs []string`（omitempty；旧客户端不受影响；双侧类型测试）
- ✅ sidecar 路径边界：`allowedRootsFor`（去尾斜杠/去重/保序）+ PermissionGate 三参构造（roots 空数组=旧行为）；路径型工具（read/edit/write/grep/ls/find）入参逐一校验（path + grep 的 filePath），`~` 展开、相对路径按 projectRoot 解析、`..` 逃逸拦截，越界 block 且 reason 含「未授权目录」+ 允许范围；边界检查先于确认策略（8 项测试）
- ✅ 会话工作台（Go）：`internal/workspace`——Slugify（清洗+sha256 前 6 位，稳定可区分）、Ensure 幂等骨架（plans/ generated/ handoff.md 模板，不覆盖用户编辑）、List（mtime 降序 + exists 闭包孤儿标记）
- ✅ `.context/` 注入：`readProjectContext`（README.md 优先→一层目录清单回落；8KB 截断标注）异步预取进 `PromptOptions.contextBlock`，`convergeSystemPrompt` 保持纯函数（注入位：规范段后、cwd 行前；5 项测试）
- ✅ 设置页「数据与存储」tab：附加目录分区（列表/TextInput 添加（绝对路径+存在性校验+~ 展开+去重）/移除；Tester 交互测试）；settings 增 `AttachedDirs` + `NormalizeAttachedDirs` + `NewStore(path)`（测试注入用）
- ✅ chat 头部工作台入口：`OnSessionStarted` 回调 → App `workbench.Ensure` → `SetWorkbench` → 头部短路径（末两段）+「打开」（Finder/`file://`）；Chat 的两处 `CreateSession`（新建/恢复）均传 `AttachedDirs` 并回调
- ⚠️ **真实链路 e2e 未跑（渠道阻塞，同 PP-01/02）**：脚本 `sidecar/scripts/e2e-attached.ts`（读 attached 复述/越界拒绝/.context 冷知识引用三断言）；渠道恢复后直接跑

## 与计划的偏差

- 目录选择对话框：mygo v0.7.1 无原生目录选择器，添加改用 TextInput+校验（sidecarPathRow 同款输入惯例）；后续框架有 picker 再升级。
- 孤儿工作台标记的 exists 闭包暂未接 sidecar listSessions（List API 已支持；UI 侧工作台浏览列表未做——本轮只做 chat 头部入口，浏览页留给需要时再说）。
- 新增 `settings.NewStore(path)` 导出构造器（原 Default 固定 home，测试需要路径注入）。

## 遗留与风险

- e2e 待补跑（见上）；补跑前边界行为以 gate 级 8 项单测为准。
- 附加目录是**会话创建时固化**的快照：设置页改动只对下一会话生效（UI 文案已注明）；运行期增删不热更新（升级点：会话级 roots 热更 RPC）。
- `.context` 每回合注入（before_agent_start），内容变化即时生效，但 8KB 截断不告警模型截断原因之外的细节。

## 下一计划前置确认

- PP-03（规划模块）可开工；D-PP3 决策点（数据落 sidecar 域）需开工首日确认。
- PP-11（压缩交接，批次二）复用工作台目录：`~/.pilot/workspaces/<slug>/<shortID>/`（见 workspace.go 头注释）；PP-14 媒体白名单同。
- 基线：go 全绿（workspace/settings/app/chat 新增 5 测试）、sidecar 137 tests、DMG 正常。

## 关键提交（pp-04-context 分支，栈于 pp-02-askuser）

- e91efe5 feat(protocol): attached dirs on session request
- 7bd2688 feat(sidecar): attached dirs permission roots
- 5da8dcb feat(go): session workbench directories
- 8d08301 feat(sidecar): project .context injection
- 30c2182 feat(ui): attached dirs management in settings
- 6cf0df3 feat(ui): workbench entry in chat header
- 09babf2 test(e2e): attached dirs and context injection script
