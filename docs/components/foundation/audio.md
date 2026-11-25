# Audio（应用级 UI 点击音效服务）

## 1. 目的、适用场景与边界

提供与 UI 与业务完全解耦的应用级语义点击音效服务（`press` / `tick` / `release` / `page` / `pulse`），内置**默认关闭**、即时启停、并发安全去重限流、无设备降级与资源释放能力。

- **适用**：用户主动点击或键盘激活按钮、开关、分段、导航、发送/提交等交互的轻触听觉反馈。
- **不适用**：悬停（hover）、焦点移动、禁用/忙态控件、后台任务事件、流式 token、界面重绘、失败未执行的动作以及任务结束长提示音（后者由 `internal/notification` 负责）。
- **依赖与边界**：仅依赖 Go 标准库与 `github.com/egoist/mygo/audio`；不依赖任何 UI 或业务包；播放器通过 `Player` 接口可注入测试 fake。

## 2. 文件路径与公开 Go API

- 源码：`internal/components/audio/audio.go`（测试：`internal/components/audio/audio_test.go`）
- 包路径：`mygo-pilot/internal/components/audio`

```go
type Event string
const (
    EventPress   Event = "press"   // 常规按钮点击/激活
    EventTick    Event = "tick"    // 开关/复选/单选/Tab/分段切换
    EventRelease Event = "release" // 关闭/取消/删除/收起
    EventPage    Event = "page"    // 导航/路由切换
    EventPulse   Event = "pulse"   // 主提交：发送/保存/提交/创建
)
func (e Event) Valid() bool

type Player interface {
    Play(event Event) error
    Close() error
}

type Options struct {
    Enabled     bool          // 默认 false（关闭）
    MinInterval time.Duration // 并发去重/限流窗口，默认 35ms
    Now         func() time.Time
}

type Service struct{ /* unexported */ }
func New(player Player, opts Options) *Service
func (s *Service) SetEnabled(enabled bool)
func (s *Service) Enabled() bool
func (s *Service) Play(event Event) error
func (s *Service) Audition(event Event) error
func (s *Service) LastError() error
func (s *Service) Close() error

type NativePlayer struct{ /* unexported */ }
func NewNativePlayer() *NativePlayer
func (p *NativePlayer) Play(event Event) error
func (p *NativePlayer) Close() error

func Bind(s *Service)
func Emit(explicit *Service, event Event)
```

## 3. 最小可运行示例与受控约定

```go
// 生产初始化（internal/app/app.go & ui_sounds.go）
svc := audio.New(audio.NewNativePlayer(), audio.Options{
    Enabled: loadedSettings.ClickSounds, // 默认 false
})
audio.Bind(svc)
defer svc.Close()

// 设置页开启/关闭（开关本身静默，避免与显式试听重复发声）
svc.SetEnabled(true)
_ = svc.Audition(audio.EventPress) // 用户点击「试听」按钮时显式播放

// 单测注入 fake Player（零音频设备依赖）
svc := audio.New(fakePlayer, audio.Options{Enabled: false, MinInterval: 35 * time.Millisecond})
```

## 4. 状态矩阵、动效/无障碍关系与触发规则

- **状态**：`Disabled`（默认，所有 `Play` 零阻塞静默返回 nil） / `Enabled`（有效事件在去重窗口外触发一次） / `Audition`（设置页显式试听，受 `Close` 约束） / `Error`（设备不可用记录 `LastError()`，不阻塞 UI） / `Closed`（释放缓存并屏蔽后续所有播放）。
- **与 ReduceMotion 独立**：点击音效由设置项 `ClickSounds` 独立控制，不受系统减少动态效果影响，也不互相联动。
- **一次动作最多一次**：35ms 最小间隔限流防止快速连点或父子叠层重复发声。

## 5. 异步、生命周期、安全与性能边界

- **本地预合成与缓存**：`NativePlayer` 首次播放时按固定数学波形离线合成 5 段 44.1kHz 单声道短 PCM（30ms–145ms，主增益 `0.32`）并缓存在内存中，不访问网络或磁盘音频文件。
- **线程安全与非阻塞**：所有方法持有轻量互斥锁并在调用 `player.Play` 前释放锁，避免设备异常阻塞主线程或产生死锁。
- **持久化与兼容**：配置字段 `settings.Settings.ClickSounds` 默认 `false`，旧配置文件缺该字段时反序列化安全回退为 `false`；窗口退出时调用 `closeClickAudio()` 释放资源。

## 6. 使用页面、差异与来源许可

- **生产使用点**：`internal/app/app.go`、`internal/app/ui_sounds.go`、`internal/app/ui_kit.go`、`internal/app/ui_sidebar.go`、`internal/app/ui_settings_controls.go`、`internal/chat/chat*.go` 及全部基础/业务交互组件。
- **来源与近似说明**：合成波形参数参考 Beautiful UI `InteractionSounds` 实测规格（MIT License），使用 Go 本地 DSP 波形近似合成，**明确标为近似实现而非原声采样复刻**；无第三方音频素材版权问题。

## 7. 测试与验证命令

```bash
go test ./internal/components/audio/... -count=5
go test ./internal/app -run "TestUIClickSound" -count=5
```

- **验收范围与实机边界**：单元测试已验证默认关闭、立即启停、持久化与旧配置回退、显式试听不双响、35ms 去重限流、无设备错误降级、并发安全及 `Close()` 释放；真实物理扬声器/蓝牙设备切换听感属于本机实机窗口验证边界。
