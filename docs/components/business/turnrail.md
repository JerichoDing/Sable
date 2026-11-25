# Turn Rail（对话轮次导航轨）

> 包路径：`internal/business/components/turnrail`\
> 设计来源：Proma `.turn-rail` / `.turn-rail-mark` 左侧极简轮次导航轨，按 Sable Beautiful UI 令牌体系原生实现。\
> 依赖方向：`internal/business/components/turnrail` → `internal/components/{audio,motion}`、`internal/theme`、`github.com/egoist/mygo/ui`（零业务层反向依赖，零硬编码颜色）。

---

## 职责与适用边界

- 为包含 **≥ 2 轮**真实对话的消息流提供左侧极简刻度导航轨，单轮或空会话自动隐藏。
- 与 MyGo `ui.ListState` 的 `Visible()` / `ScrollTo(row, ui.Start)` 配合：高亮当前视口所在轮次，悬停或键盘聚焦任意刻度时弹出轮次预览卡（用户提问 + 助手摘要 + 流式状态），点击或回车精准跳转。
- 窄窗（聊天主区 `< theme.TurnRailMinChatWidth = 560 DIP`）由宿主自动隐藏，避免挤压消息正文宽度。

---

## 核心 API

```go
type Turn struct {
    ID           string
    TurnNumber   int
    MessageIndex int
    Prompt       string
    Detail       string
    Busy         bool
}

type Model struct {
    Key         string
    Turns       []Turn
    ActiveIndex int
}

type State struct {
    PreviewIndex int
    FocusIndex   int
    Scroll       ui.ScrollState
}

func NewState() State

type Props struct {
    Model  Model
    State  *State
    Sound  *audio.Service
    OnJump func(turn Turn)
}

func View(c *ui.Context, props Props) ui.Element
```

---

## 状态矩阵

| 状态 | 视觉表现（全部经 `theme.PaletteFor`） | 交互与无障碍行为 |
|---|---|---|
| **default**（静息刻度） | `12×2 DIP` 胶囊线，`LineStrong` 填充 | `RoleButton`，无障碍标签为 `第 N 轮：<提问前 60 字>` |
| **hover / preview**（悬停预览） | `18×2 DIP` 胶囊线，`Muted` 填充；右侧弹出 `264 DIP` 预览卡（`PopoverFill` + `PopoverEdge` + `PopoverShadow`） | `ColorFade` 120ms 颜色过渡；预览卡展示轮次号、提问与回复摘要 |
| **active / selected**（当前视口轮次） | `20×2 DIP` 满宽胶囊线，`AccentInk` 填充 | `Checked(true)` 语义与长度变化双重非颜色提示 |
| **busy**（末轮流式生成） | `Accent` 填充，按 `TurnRailBusyPeriod`（1000ms）呼吸透明度；预览卡标注 `回复中…` | 系统开启 `ReduceMotion` 时保持静态，不驱动动画帧 |
| **focus**（键盘焦点） | `20×2 DIP` `AccentInk` 线 + `1 DIP FocusRing` 替代焦点描边（`FocusRing(false)` 具备清晰可见替代环） | 支持 `ArrowUp` / `ArrowDown` / `Home` / `End` 跨轮次切换并同步更新预览卡，`Enter`/`Space` 跳转 |
| **press**（按下跳转） | 触发 `audio.EventPress` 并回调 `OnJump` | 调用方执行 `ListState.ScrollTo(turn.MessageIndex, ui.Start)` |
| **empty / single-turn** | `< 2` 轮时返回空容器，不渲染占位轨 | 自动重置 `PreviewIndex = -1` |
| **disabled** | 不适用（每轮均为只读跳转锚点，无需禁用态） | — |

---

## 设计令牌引用

- `theme.TurnRailWidth` (`28`)、`theme.TurnRailRowHeight` (`16`)
- `theme.TurnRailMarkIdleWidth` (`12`)、`theme.TurnRailMarkHoverWidth` (`18`)、`theme.TurnRailMarkWidth` (`20`)、`theme.TurnRailMarkHeight` (`2`)
- `theme.TurnRailPreviewWidth` (`264`)、`theme.TurnRailMinChatWidth` (`560`)
- `theme.TurnRailBusyPeriod` (`1000ms`)、`theme.ColorFade` (`120ms`)
