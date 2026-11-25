# Task Rows — List（业务组件 #06）

## 1. 目的、适用场景与边界

实现 Beautiful UI 的 **Task Rows（规定 `List` 模式）**：以稳定 ID 为键的层次任务列表，支持真实运行/完成/失败/等待/取消状态、可选进度条、可展开子步骤及失败重试/运行中取消操作。

- **适用**：定时自动化运行历史、多步骤后台/团队任务、带子步骤的异步作业列表。
- **不适用**：简单无状态单行导航（请用 `sidebarnav` / `list.ListRow`）。
- **基础组件依赖与边界**：仅依赖 `internal/components/{button,feedback,motion,typography,audio}`、`internal/icons` 与 `internal/theme`；所有状态与进度严格来自上游真实数据，不伪造进度百分比。

## 2. 文件路径与公开 Go API

- 源码：`internal/business/components/taskrows/taskrows.go`
- 包路径：`mygo-pilot/internal/business/components/taskrows`

```go
type Status int
const (
    StatusRunning Status = iota
    StatusDone
    StatusFailed
    StatusWaiting
    StatusCancelled
)

type Step struct {
    ID     string
    Title  string
    Status Status
    Meta   string
}

type Row struct {
    ID          string  // 稳定唯一 ID（用于 ExpandedIDs 键，防重排错乱）
    Title       string
    Subtitle    string
    Meta        string  // 等宽元信息（如耗时 "1.4s"）
    Status      Status
    HasProgress bool    // 仅当调用方拥有真实进度时置 true
    Progress    float32 // 0..1
    ErrorText   string  // 失败详情（展开可见）
    Steps       []Step  // 可选子步骤
    CanRetry    bool
    CanCancel   bool
}

type Model struct {
    Key        string
    Title      string
    Rows       []Row
    EmptyTitle string
    EmptyHint  string
}

type Props struct {
    Model       Model
    ExpandedIDs map[string]bool // 受控展开集合（按 Row.ID 索引）
    Sound       *audio.Service
    OnToggle    func(id string, expanded bool)
    OnSelect    func(row Row)
    OnRetry     func(row Row)
    OnCancel    func(row Row)
}

func View(c *ui.Context, props Props) ui.Element
```

## 3. 最小可运行示例

```go
// 生产接线示例（internal/app/ui_autohistory.go autoHistoryList）
taskrows.View(c, taskrows.Props{
    Model: taskrows.Model{
        Key:  "auto-history-rows",
        Rows: rows, // 由 []automation.RunRecord 映射
    },
    Sound: a.clickAudioService(),
})

// 带子步骤与重试/取消（Fixture / Gallery 示例）：传入 ExpandedIDs map 与 OnRetry / OnCancel 回调。
```

## 4. 状态矩阵、明暗 Token、动效、无障碍与音效

- **状态矩阵**：`StatusRunning`（`Spinner` + `BadgeAccent`“运行中” + 可选取消）/ `StatusDone`（`CheckCircle` + `BadgeSuccess`“已完成”）/ `StatusFailed`（`AlertCircle` + `BadgeDanger`“失败” + `Danger` 错误展开 + 可选重试）/ `StatusWaiting`（`Clock` + `BadgeWarning`“等待中”）/ `StatusCancelled`（`Stop` + `BadgeNeutral`“已取消”）/ `Empty`（居中空态占位）。
- **无障碍与键盘**：可展开行采用外层容器拆分触发区与行尾操作区（禁止嵌套可点击按钮）：左侧触发区设 `RoleDisclosure` + `Expanded(expanded)` + 旋转箭头，右侧重试/取消按钮作为独立兄弟按钮可聚焦且不会误触发展开/收起；长标题/副标题单行省略并附 `Tooltip`，不挤掉状态与动作按钮。
- **音效**：展开/选中 `EventPress`，收起 `EventRelease`，重试 `EventPress`，取消 `EventRelease`。

## 5. 异步、生命周期、安全与性能边界

- `ExpandedIDs` 按 `Row.ID` 索引，异步刷新插入或重排任务行时展开态不会错位到错误行。
- 非运行行零动画帧调度；仅 `StatusRunning` 在未开启 `ReduceMotion` 时驱动 `Spinner`。

## 6. 使用页面、数据映射、差异与来源许可

- **生产使用点**：`internal/app/ui_autohistory.go`（自动化定时任务运行历史）；`ui_delegation.go`、`ui_planning.go` 与 `ui_team_automation.go` 的主列表保留其特有业务按钮与测试标签并对齐 Beautiful UI `Card`/`Badge` 视觉。
- **参考与许可**：[Beautiful UI `#task-rows`](https://www.beautifului.dev/#task-rows)（MIT License）；截图见 `docs/references/beautifului/screenshots/task-rows-list-{light,dark}.png`。

## 7. 测试与验证命令

```bash
go test ./internal/business/components/gallery/... ./internal/app -run "TestAutoHistory|TestDelegation|TestPlanning" -count=5
```
