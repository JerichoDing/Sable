# Feedback（PixelLoader / Spinner / StatusPulseDot / Progress / Skeleton / ListRowsSkeleton）

## 1. 目的、适用场景与边界

提供 Beautiful UI 标志性的 3×3 像素网格加载器（`PixelDrive` / `PixelDots` / `PixelOrbit`）、紧凑旋转指示器 `Spinner`、进度条 `Progress` 及骨架占位 `Skeleton`。全部动效原语严格尊重 `ReduceMotion`，非活跃时零帧调度。

- **适用**：Agent 运行等待、异步读取、长任务进度展示、画面加载骨架占位。
- **不适用**：静态错误提醒或确认操作（请用 `typography.Badge` 或 `approval`）。
- **依赖与边界**：仅依赖 `internal/theme`、`internal/components/audio` 与 MyGo `ui`；不持有业务计时器。

## 2. 文件路径与公开 Go API

- 源码：`internal/components/feedback/feedback.go`
- 包路径：`mygo-pilot/internal/components/feedback`

```go
type PixelVariant int
const (
    PixelDrive PixelVariant = iota // 4px 方格, 1.5px 间距, 折线波前 (650ms)
    PixelDots                      // 4px 圆点, 折线波前 (650ms)
    PixelOrbit                     // 3×3 外圈彗星环绕 (950ms)
)

type PixelLoaderOptions struct {
    Key     string
    Variant PixelVariant // 默认 PixelDrive
    Active  bool         // false 时渲染静态暗格，零动画帧
    Color   ui.Color     // 零值回退 p.Text
    Label   string       // 可选无障碍标签
}

type ProgressOptions struct {
    Key           string
    Label         string
    Value         float32 // Determinate=true 时 0..1
    Determinate   bool
    Indeterminate bool
    CancelLabel   string
    Sound         *audio.Service
    OnCancel      func()
}

type StatusPulseOptions struct {
    Key   string
    Size  float32  // 默认 8 DIP
    Color ui.Color // 零值回退 p.Accent
    Live  bool     // true 时执行 1.1s 呼吸脉冲
    Halo  bool     // true 时绘制柔和外圈光晕
    Label string
}

func PixelLoader(c *ui.Context, opts PixelLoaderOptions) ui.Element
func Spinner(c *ui.Context, size float32, active bool, color ui.Color) ui.Element
func StatusPulseDot(c *ui.Context, opts StatusPulseOptions) ui.Element
func EqualizerBars(c *ui.Context, active bool, color ui.Color) ui.Element
func StreamCaret(c *ui.Context, active bool, color ui.Color) ui.Element
func SignalMeter(c *ui.Context, opts SignalMeterOptions) ui.Element
func Progress(c *ui.Context, opts ProgressOptions) ui.Element
func Skeleton(c *ui.Context, width, height, radius float32) ui.Element
func ListRowsSkeleton(c *ui.Context, key string, count int) ui.Element
```

## 3. 最小可运行示例

```go
// Fixture / 业务组件内部复用示例
feedback.PixelLoader(c.Key("drive"), feedback.PixelLoaderOptions{
    Variant: feedback.PixelDrive,
    Active:  running,
    Label:   "运行中",
})

feedback.Progress(c, feedback.ProgressOptions{
    Key: "dl", Label: "下载中", Value: 0.6, Determinate: true,
    CancelLabel: "取消", OnCancel: cancelFn,
})
```

## 4. 状态矩阵、明暗 Token、动效、无障碍与音效

- **PixelDrive 波前规格**：精确复现 Beautiful UI 3×3 网格（4px 单元、1.5px 间隙、总尺寸 `15×15 DIP`），波前延迟 `delay(r,c) = (c + |r - 1|) * 90ms`，周期 `theme.MotionPixelDrive (650ms)`，关键帧透明度 `0.15 → 1.0 → 0.15`。
- **ReduceMotion 与非活跃**：`c.Preferences().ReduceMotion == true` 或 `Active == false` 时立即渲染静态可辨图形且**不调用 `AnimationFrameRate`**（保证 0 后台重绘）。
| 组件 | 正常动态 | 减少动态 / 静止 | 输入与音效 |
|---|---|---|---|
| `ListRowsSkeleton` | 按 `SessionRowHeight` 分行，每行一枚头像和两条文本；各行共用横跨窗口的 `ShimmerSweep`，休止段只预约下次扫光 | 减少动态时只画 `ShimmerBase`；`count <= 0` 不占行高且不预约帧 | 展示占位，无 hover / press / focus / selected / disabled，不可误触，不发声 |
| `StatusPulseDot` | 仅 `Live: true` 且允许动态时使用时钟绘制呼吸波 | `Live: false` 或减少动态时为原生静态圆点；可选静态光晕，无动画帧、计时器和绘制回调 | 不抢焦点，不发声；需要名称时传 `Label` |

- **Progress 取消**：仅在点击取消按钮时触发 `EventRelease`；加载动画本身绝不发声。

## 5. 异步、生命周期、安全与性能边界

- `PixelLoader` / `Spinner` / `Skeleton` 在活跃且未开启 `ReduceMotion` 时限制帧率（30fps），停止或离屏销毁即刻停止调度。
- 不依赖墙钟模拟真实进度：调用方仅在拥有真实进度比例时传 `Determinate: true`。

## 6. 使用页面、差异与来源许可

- 设置页的多行载入占位使用 `ListRowsSkeleton`；聊天流式尾标使用 `StatusPulseDot(Live: false)`，不增加长消息重绘。
- **生产使用点**：通过 `loading`、`thinking`、`streaming`、`toolchips`、`taskrows`、`search`、`agentscreen` 接入聊天、侧边问答、用量、文件、回顾、日志、电脑操控与托管浏览器页面。
- **参考与许可**：参考 Beautiful UI `#loading-state`（MIT License）；MyGo `Painter` 原生实现。

## 7. 测试与验证命令

```bash
go test ./internal/components/gallery/... ./internal/business/components/gallery/... -count=5
```
