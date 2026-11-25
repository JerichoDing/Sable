# PP-07 Git/Worktree 执行计划

> **For Executor:** 配合 executing-plans 流程执行；先读 [../batch-1/00-总控与交接.md](../batch-1/00-总控与交接.md) §3/§4。批次二第二项（PP-06 已完成合入）。

**Goal:** ① Changes 面板（Chat 页侧挂）：status/diff 实时可见，改文件即见；② Worktree：列表/创建/绑定，会话绑 worktree 后 Agent cwd 切换且不串扰主 checkout。

**Architecture:** Go 纯侧服务 `internal/git`（shell out 到 git 二进制——不引 go-git 依赖，理由：读多写少、输出解析面窄、无网络操作场景）；Changes 面板是 Chat 域侧挂视图（非新导航页）；worktree 数据在 `internal/workspace` 旁新增 `worktree.go`（`git worktree list --porcelain` 解析 + add/remove）；会话绑定 = SessionRequest.projectRoot 指向 worktree 路径（协议不变——复用 PP-04 的 attachedDirs/边界机制）。

**Tech Stack:** `internal/git/git.go`（Status/Diff/Log/Branch/WorktreeList/WorktreeAdd/WorktreeRemove）；`internal/app/ui_changes.go`（面板）；`internal/app/ui_worktree.go`（管理 Modal）；chat 头部绑定入口。

**前置交接:** PP-04 的会话工作台/边界校验复用（attachedDirs 机制不用改——worktree 是 projectRoot 变体）。

## §0 架构决策点（开工首日确认）

**D-PP7a shell out 而非 go-git**：只读 status/diff/log 与 worktree 增删；无 .git 内部结构依赖；git 二进制 macOS 必有（构建目标仅 darwin/arm64 首版）。风险：版本差异输出格式——锁定 `--porcelain`/`-z` 机器可读输出。
**D-PP7b Changes 面板不做暂存/提交**：首版只读（status+diff 浏览）。add/commit 走终端页（用户自己 git）。理由：写操作需要确认流与凭证边界，价值密度低于只读可见性；Proma 的 Changes 面板有 add/commit 但我们 MVP 收敛。
**D-PP7c worktree 绑定会话粒度**：新会话创建时可选 worktree（chat 头部下拉）；已存在会话不切（避免运行中 cwd 漂移）。SelectWorktree 对齐 Proma 语义但首版仅「新建会话时绑定」。
**D-PP7d diff 无 hunk 拆分**：整文件 diff 单块渲染（mygo 的 Text 无语法高亮，拆 hunk 无信息增益）；大 diff 截断（>200 行折叠「展开全文」走外部编辑器？首版直接截断+计数）。

**验收标准：**
1. 修改项目文件 → Chat 页 Changes 面板 30s 内自动刷新（或手动刷新）可见 modified 状态与 diff；
2. 分组正确：Changes（unstaged）/Staged 列表，行显示文件路径与增删统计；
3. worktree 列表可见（路径/分支/干净度）；创建新 worktree（分支名）成功落盘；
4. 新会话绑定 worktree：projectRoot 切到 worktree 路径，Agent 文件操作在 worktree 内（sidecar 边界校验生效——PP-04 回归）；
5. UI 测试用 ui.NewTester 按无障碍标签（changes-tab、worktree-item-<name> 等）。

---

## Task 1: internal/git 服务（status/diff/log/branch） ✅

**Files:**
- Create: `internal/git/git.go`
- Test: `internal/git/git_test.go`（真实临时仓库：init+commit+modify 序列）

API：
```go
type FileStatus struct {
    Path   string // 相对仓库根
    X, Y   string // porcelain 两列状态码
    Staged bool   // X != ' ' && X != '?'
}
func Status(root string) ([]FileStatus, error)      // git status --porcelain=v1 -z
func Diff(root, path string) (string, error)        // git diff -- <path>（unstaged）
func DiffStaged(root, path string) (string, error)  // git diff --cached -- <path>
func StatLine(root string) (string, error)          // "±N files · +A −B" 摘要行
func Branch(root string) (string, error)            // 当前分支名（HEAD detached → "HEAD detached"）
func IsRepo(root string) bool                       // .git 存在（向上查找）
```

- 解析 porcelain -z：NUL 分隔条目（重命名是 `XY new\0old` 两段——处理）。
- 超时防御：context.WithTimeout 5s 每命令。
- Commit: `feat(git): status diff branch service (shell out)`

## Task 2: worktree 服务 ✅

**Files:**
- Modify: `internal/git/git.go`（或独立 `internal/git/worktree.go`）
- Test: `internal/git/worktree_test.go`（真实临时仓库 worktree add/list/remove）

API：
```go
type Worktree struct {
    Path     string
    HEAD     string // 分支名或 commit
    Branch   string // 检出分支（detached 空）
    Bare     bool
}
func WorktreeList(root string) ([]Worktree, error)      // git worktree list --porcelain
func WorktreeAdd(root, path, branch string) error       // git worktree add [-b branch] path [commit]
func WorktreeRemove(root, path string, force bool) error
```

Commit: `feat(git): worktree list add remove`

## Task 3: Chat 域接线——Changes 数据源 ✅

**Files:**
- Modify: `internal/chat/chat.go`（projectRoot 已有；加 changes 快照缓存 + 刷新）
- Create: `internal/chat/chat_changes.go`（LoadChanges/ChangesSnapshot；无副作用——UI 拉取模式，不自动轮询；UI 层可见性驱动刷新）

要点：Chat 持 projectRoot（会话域）；Changes 面板打开时 Load（goroutine + onMain 回填）；刷新按钮重拉。快照结构直接用 protocol？——**不进协议**：Changes 是 Go 本地视图（git 在主进程侧，不经 sidecar），不需要 RPC。ui 层直接调 internal/git。

**修正**：Task 3 缩水为 App 层直调 internal/git（chat 不参与——projectRoot 在 App 域可取）。Chat 只提供当前会话 projectRoot getter。

Commit: `feat(chat): expose project root for changes panel`

## Task 4: Changes 面板 UI（Chat 页侧挂） ✅

**Files:**
- Create: `internal/app/ui_changes.go`
- Modify: `internal/app/ui_chat.go` 或 chat_view.go（侧挂入口——SplitView 右侧？查现有 chat 布局后定）
- Test: `internal/app/ui_changes_test.go`

UI 契约：
- 入口：chat 工具栏「Changes」按钮（Label: changes-toggle；非 repo 时禁用+提示）。
- 面板：上下两组（Staged / Changes），各文件行（状态码 chip + 路径 + ±统计可后置），点击文件 → diff 视图（Staged 用 DiffStaged）。刷新按钮（Label: changes-refresh）。
- a11y：`changes-panel`、`changes-file-<path>`、`changes-diff-<path>`。
- 状态矩阵记文件头注释。

Commit: `feat(ui): changes side panel`

## Task 5: Worktree 管理 + 会话绑定 ✅

**Files:**
- Create: `internal/app/ui_worktree.go`（管理 Modal：列表/创建/删除）
- Modify: `internal/app/ui_changes.go`（面板头部 worktree 入口按钮）或 chat 头部
- Modify: 会话创建流程（新会话时 projectRoot 可选 worktree——查 NewSession 流程后接线）
- Test: `internal/app/ui_worktree_test.go`

UI 契约：Modal 列表行（路径缩写/分支/主仓标记 Label: worktree-item-<basename>）；创建表单（路径默认 `<repo>/../<repo>-<name>`、新分支名）；创建后提示「新会话将绑定」。绑定：新会话对话框加 worktree 下拉（无 worktree 时隐藏）。

Commit: `feat(ui): worktree manager and session binding`

## Task 6: 回归与交接 ✅

全量回归 + DMG；handoff `docs/handoff/PP-07-git.md`；更新 batch-2 总控、`docs/执行计划.md`、对标矩阵行 10。

---

## 执行注记

（执行会话追加，不改上文）

### 执行注记（2026-11-10，执行会话）

- macOS 符号链接陷阱：t.TempDir() 返回 /var/folders 但 git porcelain 输出 /private/var/...——测试比较路径必须 EvalSymlinks，且在 worktree 存在后算（不存在时 EvalSymlinks 报错返回原值）。
- AttachClient 自带初始 NewSession——绑定断言用「前后计数差」而非绝对值。
- UI 异步回填测试模式：waitText 轮询（25ms×40）替代单次 Frame。
- git env 隔离：GIT_CONFIG_GLOBAL=/dev/null 防用户全局配置干扰（运行环境同理安全）。
