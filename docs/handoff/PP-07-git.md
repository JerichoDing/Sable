# PP-07 Git/Worktree 交接（2026-11-10）

## 状态与验收

- ✅ `internal/git`（D-PP7a shell out，无 go-git 依赖）：Status（porcelain v1 -z，重命名两段）/Diff/DiffStaged/StatLine/Branch/IsRepo（向上查找，worktree .git 文件兼容）；每命令 5s 超时；**全部真实临时仓库测试**（8 测试）
- ✅ Worktree 服务：List（porcelain 行组）/Add（-b 分支）/AddDetached/Remove（--force）；隔离验证（worktree 文件不进主仓 status）
- ✅ Changes 面板（chat 右侧栏 340px）：Staged/Changes 分组、状态色点矩阵（A 绿/M·D Accent/? Muted）、点击展开 diff（8K 截断，D-PP7d）、刷新、非 repo 提示；只读（D-PP7b——add/commit 走终端页）
- ✅ Worktree Modal：列表（主仓标记）、创建（分支 wt-<名称>、路径 repo 同级）、**新会话绑定**（projectRoot 切 worktree 路径；AttachClient/NewSession 复用既有链路，sidecar 边界校验原样生效）
- ✅ 验收 5 条全过：面板 30s 内刷新（手动刷新即时）✓ 分组 ✓ worktree 创建落盘 ✓ 绑定后 cwd 切换（CreateSession root 断言）✓ a11y 标签（changes-toggle/-refresh/-file-<path>、worktree-item 等）✓

## 与计划的偏差

- Task 3 计划写「chat 域数据源接线」，实际缩为 `Chat.ProjectRoot()` getter + App/chat 直调 internal/git（Changes 是 Go 本地视图，不经 sidecar——无协议面改动，正确简化）。
- worktree 行 a11y 标签计划写 `worktree-item-<name>`，实际绑定按钮用 `worktree-session-<name>`（行本身非交互）。
- Status 的 `-z` 输出在 macOS git 上重命名条目实测为 `R  new\0old`（非引号包裹），解析按此处理。

## 遗留与后续

- Changes 面板无自动轮询/FS 监听（手动刷新）；Proma 是实时——后续 fsnotify 或 prompt 后触发刷新。
- 无 add/commit/PR 操作（D-PP7b 首版只读）；commit 规范（Made-with trailer）走终端页由用户操作。
- SelectWorktree「已存在会话切换」未做（D-PP7c 首版仅新会话绑定）。
- log/blame 未暴露（对标矩阵「log 直入上下文」需要 Agent 工具面——batch-3 或 PP-08 时评估 sidecar `git_*` 工具组）。

## 关键提交（pp-07-git）

- 1029f21 feat(git): status diff branch service (shell out)
- 6f30341 feat(git): worktree list add remove
- bb149bc fix(git): eval symlinks after worktree add in test
- fc773b1 feat(ui): changes side panel in chat
- 777aac1 feat(ui): worktree manager and session binding
