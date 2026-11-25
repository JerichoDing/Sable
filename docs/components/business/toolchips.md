# Tool Chips（业务组件 #05）

## 1. 目的、适用场景与边界

实现 Beautiful UI 的 **Tool Chips**：紧凑可展开的工具调用汇总条 + 结构化单条工具 Chip（工具名、运行/成功/失败/取消状态、摘要、耗时、只读脱敏详情）。**折叠态强制在标题行保留失败计数徽标，确保错误绝不因折叠而被隐藏**。

- **适用**：聊天消息流中的真实工具调用记录（读写文件、执行命令、网页检索等）。
- **不适用**：模型纯文字思维链（请用 `thinking`）或独立任务队列（请用 `taskrows`）。
- **基础组件依赖与边界**：仅依赖 `internal/components/{feedback,motion,typography,audio}`、`internal/icons` 与 `internal/theme`；工具入参/输出脱敏与截断策略由上游协议/聊天层保障。

## 2. 文件路径与公开 Go API

- 源码：`internal/business/components/toolchips/toolchips.go`
- 包路径：`mygo-pilot/internal/business/components/toolchips`

```go
type Status int
const (
    StatusRunning Status = iota
    StatusSuccess
    StatusFailed
    StatusCancelled
)

type ToolItem struct {
    ID       string        // 稳定工具调用 ID
    Name     string        // 工具名，如 "read" / "bash" / "edit"
    Summary  string        // 简短参数/目标摘要
    Detail   string        // 可选已脱敏只读输入/输出详情
    Status   Status
    Duration time.Duration // 可选耗时
}

type Model struct {
    Key          string
    SummaryTitle string // 可选覆盖，默认 "N 次工具调用"
    MessageCount int    // 可选伴随消息计数
    Items        []ToolItem
}

type Props struct {
    Model          Model
    Expanded       *bool          // 汇总区受控展开态
    ExpandedItemID *string        // 可选：当前展开详情的单个 ToolItem.ID
    Sound          *audio.Service
    OnToggle       func(expanded bool)
    OnSelectItem   func(item ToolItem)
}

func View(c *ui.Context, props Props) ui.Element
```

## 3. 最小可运行示例

```go
// 生产接线示例（internal/chat/chat_view.go toolsBlock）
toolchips.View(c, toolchips.Props{
    Model: toolchips.Model{
        Key:   fmt.Sprintf("tools-%d", m.id),
        Items: items,
    },
    Expanded:       &open,
    ExpandedItemID: &m.expandedToolID,
    Sound:          ch.Sound,
    OnToggle:       func(next bool) { m.toolsExpanded, m.toolsExpandedSet = next, true },
})
```

## 4. 状态矩阵、明暗 Token、动效、无障碍与音效

- **状态矩阵**：`StatusRunning`（`Spinner` + `AccentInk`）/ `StatusSuccess`（`CheckCircle` + `Success`）/ `StatusFailed`（`AlertCircle` + `Danger` + 折叠头强显 `N 失败` 危险徽标）/ `StatusCancelled`（`Stop` + `Muted`）。
- **展开/折叠**：头部与带 `Detail` 的子项均设置 `RoleDisclosure` + `Expanded(...)`；详情面板使用 `Inset` 表面 + 等宽可选中文本并限制最大高度可滚动。
- **音效**：展开 `EventPress`，收起 `EventRelease`。

## 5. 异步、生命周期、安全与性能边界

- 工具状态随上游流式事件增量更新，以 `ToolItem.ID` 为稳定 Key；大输出文本须由上游截断并附带“输出已截断”提示；所有文本纯只读不执行。

## 6. 使用页面、数据映射、差异与来源许可

- **生产使用点**：`internal/chat/chat_view.go`（`toolsBlock`，真实绑定 `m.tools`）。
- **参考与许可**：[Beautiful UI `#tool-chips`](https://www.beautifului.dev/#tool-chips)（MIT License）；截图见 `docs/references/beautifului/screenshots/tool-chips-{light,dark}.png` 与 `tool-chips-expanded-{light,dark}.png`。

## 7. 测试与验证命令

```bash
go test ./internal/business/components/gallery/... ./internal/chat -run "TestToolOutput|TestChat" -count=5
```
