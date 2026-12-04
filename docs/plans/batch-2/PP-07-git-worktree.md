# PP-07 Git/Worktree 执行计划

① Changes 面板（Chat 页侧挂）：status/diff 实时可见，改文件即见；② Worktree：列表/创建/绑定，会话绑 worktree 后 Agent cwd 切换且不串扰主 checkout。

本计划已归档。实际交付、偏差及未验项目见[当轮交接](../../handoff/PP-07-git.md)。现行实现可从[相关源码或测试](../../../internal/git/worktree_test.go)追溯。

## 原定验收条件

1. 修改项目文件 → Chat 页 Changes 面板 30s 内自动刷新（或手动刷新）可见 modified 状态与 diff；
2. 分组正确：Changes（unstaged）/Staged 列表，行显示文件路径与增删统计；
3. worktree 列表可见（路径/分支/干净度）；创建新 worktree（分支名）成功落盘；
4. 新会话绑定 worktree：projectRoot 切到 worktree 路径，Agent 文件操作在 worktree 内（sidecar 边界校验生效——PP-04 回归）；
5. UI 测试用 ui.NewTester 按无障碍标签（changes-tab、worktree-item-<name> 等）。
