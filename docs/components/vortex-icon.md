# 三翼旋涡应用图标组件（Vortex Icon & Tray Status）

`internal/assets.Vortex` 与 `internal/assets.TrayFrame` 提供 **Sable** 的三翼旋涡（Vortex）桌面三态动效品牌组件及 macOS 右上角菜单栏（Tray）旋转与多色状态圆点渲染。

- 图标源文件：`/Users/jericho/Dev/btw/vortex-icon.svg`（`resources/icon.svg`）
- 微动效参考原型：`/Users/jericho/Downloads/code_artifact.html`
- 设计 Token 出处：`internal/theme/tokens.go`（`VortexFrameInterval`、`VortexPressDuration`、`VortexRippleDuration`、`VortexSheenDuration`、`VortexIdleSheenInterval`、`VortexWorkingVelocity`、`VortexHoverVelocity`、`TrayRotateInterval`、`TrayRotationSteps`）及 `PaletteFor` 中的 `VortexRipple`、`VortexSheen`、`VortexSheenWarm`、`VortexRim`。

## 桌面端组件 API

```go
assets.Vortex(c.Key("welcome-vortex"), assets.VortexOptions{
    Size:        theme.VortexHeroSize,
    State:       assets.VortexWorking, // VortexIdle | VortexWorking
    Interactive: true,
    Label:       "Sable 旋涡图标",
})
```

当嵌套在已有父级 `ui.ButtonBase` 内（如侧栏顶部 `workspace-brand` 按钮）时，保持 `Interactive: false` 并通过递增 `PulseEpoch` 触发点击脉冲动效，避免按钮嵌套。

## 桌面端状态矩阵

| 状态 / 输入 | 视觉与动效表现 | 帧调度策略 |
| --- | --- | --- |
| `default / VortexIdle`（静止态） | 珊瑚红径向渐变圆角底 + 居中 `(256, 256)` 黑曜石三翼旋涡 + 边缘玻璃内高光；从工作态切回时角速度按 `0.08 * dt` 平滑衰减归零 | 完全静止后不调用 `Painter.After`（零空闲开销） |
| `hover`（`Interactive: true`） | 悬停进入时触发一次 `850ms` `26°` 斜向高光扫过，并以 `1.05°/frame` 平滑加速旋转；移出后平滑减速归零 | 悬停期间按 `VortexFrameInterval`（60fps）刷新 |
| `press / click`（点击触发动效） | 1. 弹性按压缩放（`520ms`：`1.0 → 0.935 → 1.032 → 1.0`）<br>2. `+120°` 顺滑爆发旋转脉冲（连续点击最多叠加至 `360°`，按 `0.115 * dt` 指数衰减落回 `120°` 对称位）<br>3. 正中心内圈脉冲波纹扩散（`780ms`：`cubic-bezier(0.16, 1, 0.3, 1)`，半径 `62 → 198`，线宽 `9 → 1.5`，`#ffadaa` 透明度 `0.92 → 0`）<br>4. `850ms` 斜向高光束扫过 | 脉冲期间 60fps 刷新，收尾后自动停止 |
| `VortexWorking`（工作态） | 当有 Agent 运行时以 `0.65°/frame` 持续平滑旋转，叠加呼吸微缩放 `1 + sin(t * 0.0018) * 0.022`，每 `4.6s` 自动触发一次柔和扫光 | 工作态期间 60fps 刷新 |
| `focus` | `Interactive: true` 时使用原生 `ui.ButtonBase` 焦点环；支持 `Enter` / `Space` 键盘触发脉冲动效 | 由原生焦点环承载 |
| `disabled / ReduceMotion` | 冻结所有旋转、呼吸、波纹与扫光层，保持静态渲染，不响应点击动效 | 不请求自驱动重绘 |

## macOS 菜单栏（Tray）与底部 Dock 状态矩阵

- **macOS 底部 Dock 图标（`assets.DockIcon` / `assets.DockPulseFrames`）**：
  - 严格遵循 Apple macOS HIG 图标网格规范（`1024×1024` 画布内居中 `824×824` squircle，四周 `100px` 透明边距 + 柔和底部环境投影），确保与 macOS Dock 中其他原生应用图标尺寸 100% 一致。
  - 点击 macOS Dock 图标（`mygo.App.OnActivate`）或应用内品牌图标时，通过 `mygo.App.Dock.SetIcon` 实时播放 `16` 帧（`28ms/帧`）的弹性按压 + `+120°` 旋转脉冲 + 内圈光波 + 斜向高光扫过动画。
- **macOS 顶部状态栏图标（`assets.TrayFrame(step, dark, badge)`）**：
  - 生成 `44×44`（`@2x` Retina，`0.90` 标准 `15pt` 菜单栏视觉比例）图标帧，利用三翼旋涡 `120°` 对称性将旋转周期划分为 `30` 步（每步 `4°`），并按 `(step, dark, badge)` 固定数组缓存 PNG 字节。
  - 点击顶部状态栏图标时，触发 `a.triggerTrayClickPulse()`，以 `18ms/步` 播放一次 `+120°` 缓动旋转脉冲动效：

| 业务状态 | 旋转状态 | 圆点枚举 (`TrayBadge`) | 圆点颜色 | 渲染模式 |
| --- | --- | --- | --- | --- |
| 空闲待机（已连接） | 静止 (`step = 0`) | `TrayBadgeNone` | 无圆点 | `isTemplate = true`（系统原生着色） |
| Agent 运行中（无阻塞告警） | 缓慢旋转（`80ms/step`） | `TrayBadgeNone` | 无圆点 | `isTemplate = true` |
| 任务完成（未读完成） | 静止（若无其他运行中任务） | `TrayBadgeCompleted` | 绿色 `#22C55E` | `isTemplate = false`，旋涡随 `tray.Dark()` 黑白自适应 + 右下角隔离环绿点 |
| 需要用户操作（权限确认 / 提问 / 密钥 / 待介入） | 随是否有运行中任务旋转或静止 | `TrayBadgeAction`（最高优先级） | 红色 `#EF4444` | `isTemplate = false`，自适应旋涡 + 右下角隔离环红点 |
| 运行失败 / 连接失败 | 静止或随其他任务旋转 | `TrayBadgeError` | 橙/琥珀色 `#F59E0B` | `isTemplate = false`，自适应旋涡 + 右下角隔离环橙点 |
| Sidecar 离线 / 连接中 | 静止 | `TrayBadgeOffline` | 灰色 `#8E8E93` | `isTemplate = false`，自适应旋涡 + 右下角隔离环灰点 |
