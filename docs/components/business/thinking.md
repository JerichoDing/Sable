# Thinking — Steps / Reasoning / Search / Coding（业务组件 #02）

## 1. 目的、适用场景与边界

实现 Beautiful UI 的 **Thinking** 全部 4 种必交模式：`ModeSteps`（步骤列表）、`ModeReasoning`（思考散文）、`ModeSearch`（检索查询与阅读来源）与 `ModeCoding`（文件读写/编辑增删行数/命令执行轨迹）。

- **适用**：展示 Agent 真实上报的推理链、搜索来源、代码编辑轨迹或多步执行进展。
- **不适用**：模型未返回思考内容或工具事件时的占位装饰（**严禁编造推理文本、伪造搜索来源或虚构改动行数**）。
- **基础组件依赖与边界**：仅依赖 `internal/components/{feedback,motion,typography,audio}`、`internal/icons` 与 `internal/theme`；严格只读受控展示。

## 2. 文件路径与公开 Go API

- 源码：`internal/business/components/thinking/thinking.go`
- 包路径：`mygo-pilot/internal/business/components/thinking`

```go
type Mode int
const (
    ModeSteps Mode = iota
    ModeReasoning
    ModeSearch
    ModeCoding
)
func (m Mode) String() string

type Status int
const (
    StatusRunning Status = iota
    StatusDone
    StatusFailed
)

type StepItem struct {
    ID     string
    Title  string
    Detail string
    Status Status
}

type SearchSource struct {
    ID     string
    Title  string
    Domain string
    URL    string
}

type CodingAction string
const (
    CodingRead    CodingAction = "read"
    CodingEdit    CodingAction = "edit"
    CodingCommand CodingAction = "command"
)

type CodingEvent struct {
    ID      string
    Action  CodingAction
    Target  string // 文件路径或命令摘要
    Added   int    // >0 时展示 +N（Success 色）
    Removed int    // >0 时展示 -N（Danger 色）
    Detail  string
    Status  Status
}

type Model struct {
    Key           string
    Mode          Mode
    Status        Status
    Title         string        // 可选头部标题覆盖（如 "思考过程"）
    Duration      time.Duration // 可选耗时
    Steps         []StepItem
    Reasoning     string
    SearchQueries []string
    SearchSources []SearchSource
    CodingEvents  []CodingEvent
    ErrorText     string
    EmptyHint     string
}
func (m Model) HasContent() bool

type Props struct {
    Model        Model
    Expanded     *bool                  // 受控展开状态指针
    Sound        *audio.Service
    OnToggle     func(expanded bool)    // 用户点击折叠头时回调
    OnOpenSource func(src SearchSource) // ModeSearch 来源点击回调
}

func View(c *ui.Context, props Props) ui.Element
```

## 3. 最小可运行示例与模式切换

```go
// 生产接线示例（internal/chat/chat_view.go thinkingBlock — ModeReasoning）
open := m.thinkingOpen
thinking.View(c, thinking.Props{
    Model: thinking.Model{
        Key:       fmt.Sprintf("thinking-%d", m.id),
        Mode:      thinking.ModeReasoning,
        Status:    st,
        Title:     "思考过程",
        Reasoning: m.thinking,
    },
    Expanded: &open,
    Sound:    ch.Sound,
    OnToggle: func(next bool) { m.thinkingOpen, m.thinkingOpenSet = next, true },
})

// 四模式切换（Fixture / Gallery 示例）：通过切换 Model.Mode 为
// ModeSteps / ModeReasoning / ModeSearch / ModeCoding 并填入对应真实切片即可无状态切换。
```

## 4. 状态矩阵、明暗 Token、动效、无障碍与音效

- **状态矩阵**：`Running`（`Spinner` + 可展开实时内容）/ `Done`（静态图标 + 默认可折叠）/ `Failed`（`Danger` 图标与错误横幅）/ `Expanded` vs `Collapsed`（`RoleDisclosure` + `Expanded(*props.Expanded)` + 箭头切换）/ `Empty`（`HasContent() == false` 且展开时显示 `EmptyHint`）。
- **颜色与非颜色区分**：`CodingEvent` 同时使用 `+N`/`-N` 符号与 `Success`/`Danger` 语义色，绝不单靠颜色区分。
- **音效**：展开触发 `EventPress`，收起触发 `EventRelease`，点击搜索来源触发 `EventPage`。

## 5. 异步、生命周期、安全与性能边界

- 不发起网络请求或打开任意 URL：`OnOpenSource` 交由应用层做协议与安全校验；长文本支持可选中复制并自动换行。

## 6. 使用页面、数据映射、缺口与来源许可

- **生产使用点**：`internal/chat/chat_view.go`（`ModeReasoning` 真实绑定 `m.thinking`，展开状态归消息字段 `m.thinkingOpen` 所有）。
- **真实数据缺口说明**：当前 Pi sidecar 协议将模型思维链以 `thinking` 文本流上报，其余工具事件由 `toolchips` 展示；尚无独立结构化 `Search`/`Coding`/`Steps` 专用思维流事件，因此在生产中仅在 `m.thinking != ""` 时挂载 `ModeReasoning`，其余三种模式（`Steps`/`Search`/`Coding`）完整实现并通过业务 Gallery 与自动化测试验收，待后续协议提供对应结构化轨迹后直接映射字段即可接入。
- **参考与许可**：[Beautiful UI `#thinking-state`](https://www.beautifului.dev/#thinking-state)（MIT License）；截图见 `docs/references/beautifului/screenshots/thinking-state-{steps,reasoning,search,coding}-{light,dark}.png`。

## 7. 测试与验证命令

```bash
go test ./internal/business/components/gallery/... ./internal/chat -run "TestChat|TestStream" -count=5
```
