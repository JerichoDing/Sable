# Loading State — Drive（业务组件 #01）

## 1. 目的、适用场景与边界

实现 Beautiful UI 的 **Loading State（默认 `ModeDrive`）**：3×3 像素网格波前动画 + 简洁状态标签 + 可选外部耗时显示，以及运行/暂停/完成/错误态与取消/重试回调。

- **适用**：会话流式首帧等待、侧边问答读取、用量分页读取、文件/日志/回顾异步加载。
- **不适用**：已有具体多步工具或思考链的展示（应切换到 `thinking` / `toolchips`）。
- **基础组件依赖与边界**：仅依赖 `internal/components/{feedback,button,audio}`、`internal/icons` 与 `internal/theme`；**组件绝不自建内部计时器**，耗时由调用方会话/任务时钟传入。

## 2. 文件路径与公开 Go API

- 源码：`internal/business/components/loading/loading.go`
- 包路径：`mygo-pilot/internal/business/components/loading`

```go
type Mode int
const (
    ModeDrive Mode = iota // 必交默认模式：3×3 方格折线波前 (650ms)
    ModeDots              // 3×3 圆点折线波前
    ModeOrbit             // 3×3 外圈环绕
)

type Status int
const (
    StatusRunning Status = iota
    StatusPaused
    StatusDone
    StatusError
)

type Model struct {
    Key         string        // 推荐传入稳定 key（如 "chat-loading-<id>"）
    Mode        Mode          // 默认 ModeDrive
    Status      Status        // 默认 StatusRunning
    Label       string        // 主状态文案（如 "正在思考…"）
    Elapsed     time.Duration // 外部传入已耗时；<=0 且 ShowElapsed=false 时隐藏
    ShowElapsed bool          // true 时渲染 FormatElapsed(Elapsed)
    ErrorText   string        // StatusError 时展示错误文本
    RetryLabel  string        // 可选，默认 "重试"
    CancelLabel string        // 可选，默认 "停止"
}

type Props struct {
    Model    Model
    Sound    *audio.Service
    OnRetry  func() // StatusError 时显示重试按钮
    OnCancel func() // StatusRunning 时显示停止按钮
}

func FormatElapsed(d time.Duration) string
func View(c *ui.Context, props Props) ui.Element
```

## 3. 最小可运行示例与受控约定

```go
// 生产接线示例（internal/chat/chat_view.go streamIndicator）
loading.View(c, loading.Props{
    Model: loading.Model{
        Key:         fmt.Sprintf("chat-loading-%d", m.id),
        Mode:        loading.ModeDrive,
        Status:      loading.StatusRunning,
        Label:       "正在思考…",
        Elapsed:     time.Since(m.at),
        ShowElapsed: !m.at.IsZero(),
    },
    Sound: ch.Sound,
})

// 模式切换（Fixture / Gallery 示例）：修改 Model.Mode 在 ModeDrive / ModeDots / ModeOrbit 间受控切换；
// 错误态置 Status: loading.StatusError + ErrorText + OnRetry，失败回调由调用方重新发起异步任务。
```

## 4. 状态矩阵、明暗 Token、动效、无障碍与音效

| 状态 | 表现 | 动画帧 |
|---|---|---|
| `StatusRunning` | 3×3 `PixelLoader(Active: true)` + `Label`（`Text`）+ 可选等宽计时（`Muted`）+ 可选停止按钮 | 30fps（`ReduceMotion` 静态定格） |
| `StatusPaused` | `PixelLoader(Active: false)` 静态暗格 + 暂停标签 | 0 帧 |
| `StatusDone` | 绿勾图标（`Success`）+ 完成文本 | 0 帧 |
| `StatusError` | 告警图标（`Danger`）+ `ErrorText`（`Danger`）+ 可选重试按钮 | 0 帧 |

- **音效**：仅在用户主动点击重试（`EventPress`）或停止（`EventRelease`）时发声；加载状态变化与动画帧绝不发声。

## 5. 异步、生命周期、安全与性能边界

- 不启动任何 goroutine 或 `time.Ticker`，组件销毁即停止一切重绘调度。
- 耗时字符串由调用方决定，避免墙钟漂移与后台泄漏；长标签自动单行省略不撑破窄窗。

## 6. 使用页面、数据映射、差异与来源许可

- **生产使用点**：`internal/chat/chat_view.go`、`internal/chat/side_panel.go`、`internal/chat/usage_panel.go`、`internal/app/ui_files.go`、`internal/app/ui_settings_usage.go`、`internal/app/ui_session_logs.go`、`internal/app/ui_autohistory.go`、`internal/app/ui_review.go`。
- **数据缺口**：无（生产已全量接线）。
- **参考与差异**：参考 [Beautiful UI `#loading-state`](https://www.beautifului.dev/#loading-state)（MIT License），截图见 `docs/references/beautifului/screenshots/loading-state-drive-{light,dark}.png`；MyGo 无 CSS `background-clip: text` 扫光，改用 3×3 像素波前 + 清晰静态高对比文案。

## 7. 测试与验证命令

```bash
go test ./internal/business/components/gallery/... ./internal/chat -run "TestSidePanel|TestUsagePanel" -count=5
```
