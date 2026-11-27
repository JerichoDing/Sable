# Motion（ColorFade / Rotation / EdgeShown / Entrance / CopyFeedback / GlideTrack）

## 1. 目的、适用场景与边界

集中封装 Beautiful UI 动效原语：主题感知颜色微过渡、浮层/弹窗柔和入场、复制成功短暂确认状态，以及导航列表平滑悬停高亮轨（`GlideTrack`）。全部能力统一遵守系统 `ReduceMotion` 偏好与 `internal/theme` 时长档位。

- **适用**：按钮/列表行 hover 过渡、浮层入场、复制按钮短时勾号反馈（`theme.CopyFeedbackHold`）、侧栏/搜索滑动高亮。
- **不适用**：选中态背景（选中态须在点击当帧即时绘制，不得经 `ColorFade` 延迟）。
- **依赖与边界**：仅依赖 `internal/theme`、Go 标准库 `time` 与 MyGo `ui`。

## 2. 文件路径与公开 Go API

- 源码：`internal/components/motion/motion.go`
- 包路径：`sable/internal/components/motion`

```go
func ColorFade(c *ui.Context, el ui.Element, key string, target ui.Color) ui.Color
func Rotation(c *ui.Context, el ui.Element, key string, target float32) float32
func EdgeShown(c *ui.Context, el ui.Element, shown bool) float32
func IconEntrance(c *ui.Context, icon ui.Element)
func PopupEntrance(c *ui.Context, panel ui.Element, offsetY float32)
func DialogEntrance(c *ui.Context, panel ui.Element, offsetY float32)

type CopyFeedback struct{ /* unexported */ }
func (f *CopyFeedback) Trigger(now time.Time)
func (f *CopyFeedback) Active(now time.Time) bool
func (f *CopyFeedback) Mark(c *ui.Context)
func (f *CopyFeedback) ActiveIn(c *ui.Context) bool

type GlideTrack struct {
    Visible  bool
    TargetY  float32
    TargetH  float32
    CurrentY float32
    CurrentH float32
    Last     time.Time
}
func (g *GlideTrack) Install(c *ui.Context, container ui.Element, color ui.Color, radius float32)
func (g *GlideTrack) ObserveRow(row ui.Element, index int, active bool)
func (g *GlideTrack) Reset()
func (g *GlideTrack) SetTarget(y, h float32)
func (g *GlideTrack) Step(now time.Time, reduced bool) bool
```

## 3. 最小可运行示例

```go
// 组件内部常用模式
bg := ui.Transparent
if btn.Hovered() {
    bg = p.Hover
}
btn.Background(motion.ColorFade(c, btn, "row-bg", bg))

copyFB := ui.Local(card, "copy-fb", func() motion.CopyFeedback { return motion.CopyFeedback{} })
if copyBtn.Clicked() {
    copyFB.Mark(c)
}
copied := copyFB.ActiveIn(c)
```

## 4. 状态矩阵、明暗 Token、动效、无障碍与音效

| 原语 | 触发 / 运行 | 静止 / 边界 |
|---|---|---|
| `ColorFade` | hover 目标变化时按 `theme.ColorFade` 插值 | 深浅主题或 `ReduceMotion` 改变即换 epoch；不恢复旧的中间色 |
| `Rotation` / `EdgeShown` | 披露箭头转向 / 滚动边缘显示与隐藏 | 减少动态时跳到目标，不留下待恢复的渐变 |
| `PopupEntrance` / `DialogEntrance` / `IconEntrance` | 每次真正挂载时入场一次 | 停稳不请求帧；已显示时恢复动效不重播，不接管焦点 |
| `CopyFeedback` | `Mark` 记录截止、播报一次“已复制”并唤醒 UI；重复复制延长截止 | `ActiveIn` 只预约剩余时长，截止返回 false；不持续刷帧，减弱动效下仍可确认 |

这些原语不定义按钮的 press / focus / selected / disabled 语义，由所属控件保留。

- **ReduceMotion**：视觉过渡立即直达目标（零过渡帧、零位移动画），但不会缩短可读的复制确认时长。
- **音效**：动效原语本身不触发任何音效。

## 5. 异步、生命周期、安全与性能边界

- `Trigger(time.Time)` / `Active(time.Time)` 是纯时钟 API；视图使用 `Mark` / `ActiveIn` 才会主动重绘并按时退回。
- `CopyFeedback` 与 `GlideTrack` 完全由帧时钟 `c.Now()` 驱动，不启动 goroutine 或 `time.Timer`，单测可通过 `tt.Advance(...)` 确定性推进。
- `GlideTrack.Step` 在到达阈值后返回 `false`，停止申请动画帧。

## 6. 使用页面、差异与来源许可

- **生产使用点**：全部 `internal/components/*` 与 `internal/business/components/*`（如 `button`、`list`、`overlay`、`code`、`sidebarnav`、`streaming`、`contextcards`、`taskrows`、`toolchips`）。
- **参考与许可**：Beautiful UI（MIT License）；MyGo 原生实现。

## 7. 测试与验证命令

```bash
go test ./internal/components/motion ./internal/components/gallery -count=5
```
