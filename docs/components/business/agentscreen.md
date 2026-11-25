# Agent Screen — Working / Loading（业务组件 #16）

## 1. 目的、适用场景与边界

实现 Beautiful UI 的 **Agent Screen** 全部两种必交模式：`ModeWorking`（展示调用方传入的真实授权桌面或托管浏览器画面）与 `ModeLoading`（画面捕获/导航期间的骨架与像素加载占位），并显式区分 `Available` / `Unauthorized` / `Empty` / `Failed` 状态。

- **适用**：电脑操控（Computer Use）实时截屏预览、内置托管浏览器当前标签页截图预览。
- **严禁事项**：**绝不伪造实时视频流、录屏红点（REC）或教学演示画面**；未授权或尚未捕获时必须诚实展示对应状态。
- **基础组件依赖与边界**：仅依赖 `internal/components/{button,feedback,typography,audio}`、`internal/icons` 与 `internal/theme`；屏幕捕获权限检测与 CDP 截图完全留在宿主层。

## 2. 文件路径与公开 Go API

- 源码：`internal/business/components/agentscreen/agentscreen.go`
- 包路径：`mygo-pilot/internal/business/components/agentscreen`

```go
type Mode int
const (
    ModeWorking Mode = iota // 必交模式 1：展示真实画面（ScreenSlot）或明确不可用态
    ModeLoading             // 必交模式 2：初始化/捕获中占位与像素动效
)
func (m Mode) String() string

type Availability int
const (
    Available    Availability = iota // 已获授权且已有真实画面
    Unauthorized                     // 缺少系统屏幕录制/辅助权限
    Empty                            // 尚未捕获画面
    Failed                           // 捕获或连接失败
)

type Model struct {
    Key          string
    Mode         Mode
    Availability Availability
    Title        string  // 如 "桌面实时预览" / "托管浏览器画面"
    StatusText   string  // 如当前 URL、目标名或状态说明
    OpenLabel    string  // 可选打开按钮文案，默认 "打开"
    Height       float32 // 预览区高度（<=0 取默认 16:10 高度）
    ErrorText    string  // Availability==Failed 时展示
}

type Props struct {
    Model      Model
    ScreenSlot func() // Available + ModeWorking 时由调用方渲染真实 ui.Image
    Sound      *audio.Service
    OnOpen     func() // 可选：聚焦/打开目标窗口回调
    OnRefresh  func() // 可选：重新捕获画面回调
}

func View(c *ui.Context, props Props) ui.Element
```

## 3. 最小可运行示例

```go
// 生产接线示例（internal/app/ui_computer.go & ui_browser.go）
agentscreen.View(c, agentscreen.Props{
    Model: agentscreen.Model{
        Key:          "computer-agent-screen",
        Mode:         screenMode,   // ModeLoading when busy, else ModeWorking
        Availability: screenAvail,  // Unauthorized / Empty / Available
        Title:        "桌面实时预览",
        StatusText:   screenStatus,
        Height:       theme.ComputerPreviewHeight,
    },
    ScreenSlot: func() {
        ui.Image(c, bmp).Fill().Fit(ui.Contain).Label("computer-preview-image")
    },
    Sound:     a.clickAudioService(),
    OnRefresh: onRefresh,
})
```

## 4. 状态矩阵、明暗 Token、动效、无障碍与音效

| 模式 / 可用性 | 视觉表现 | 动效 |
|---|---|---|
| `ModeWorking` + `Available` | `ScreenSlot` 真实画面 + 顶部状态栏 + 可选 `OnOpen`/`OnRefresh` 按钮 | 静态，零后台重绘 |
| `ModeLoading` | 骨架占位 `feedback.Skeleton` + `PixelDrive` 加载提示 | 尊重 `ReduceMotion`（开启时定格） |
| `Unauthorized` | 锁图标 + `Warning` 权限说明，不展示伪画面 | 0 帧 |
| `Empty` | 居中提示“尚未捕获画面” + 可选刷新按钮 | 0 帧 |
| `Failed` | `Danger` 错误图标 + `ErrorText` + 可选重试/刷新 | 0 帧 |

- **音效**：点击打开或刷新按钮触发 `EventPress`；模式切换或加载动画不发声。

## 5. 异步、生命周期、安全与性能边界

- 不持有屏幕捕获句柄或 WebView 实例；图像解码与旧帧释放由 `ui_computer.go` / `ui_browser.go` 管理，且仅在当前激活目标匹配时写回预览图。

## 6. 使用页面、数据映射、差异与来源许可

- **生产使用点**：`internal/app/ui_computer.go`（真实桌面目标权限检测与画面捕获）、`internal/app/ui_browser.go`（托管浏览器截图画面与忙碌加载态）。
- **参考与许可**：[Beautiful UI `#agent-screen`](https://www.beautifului.dev/#agent-screen)（MIT License）；截图见 `docs/references/beautifului/screenshots/agent-screen-{working,loading}-{light,dark}.png`。

## 7. 测试与验证命令

```bash
go test ./internal/business/components/gallery/... ./internal/app -run "TestComputer|TestBrowser" -count=5
```
