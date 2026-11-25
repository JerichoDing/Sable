# Prompt Bar — Pill（业务组件 #07）

## 1. 目的、适用场景与边界

实现 Beautiful UI 的 **Prompt Bar（规定默认 `ModePill` 外形）**：单行紧凑胶囊随多行文本与附件自然延展，支持附件/上下文芯片、`/` 与 `@` 快捷触发插槽、模型选择器插槽、中文 IME 组合保护、Enter/Shift+Enter 发送策略以及发送/停止按钮。**语音按钮仅在调用方提供真实 `OnVoice` 回调时渲染，绝不暴露无后端假语音入口**。

- **适用**：主会话底部消息输入区、独立 AI 问答输入框。
- **不适用**：简单设置项文本表单（请用 `input.TextField` / `input.TextArea`）。
- **基础组件依赖与边界**：仅依赖 `internal/components/{button,input,typography,audio}`、`internal/icons` 与 `internal/theme`；草稿所有权、附件读取校验与模型列表均留在宿主会话层。

## 2. 文件路径与公开 Go API

- 源码：`internal/business/components/promptbar/promptbar.go`
- 包路径：`mygo-pilot/internal/business/components/promptbar`

```go
type Mode int
const (
    ModePill Mode = iota // 必交默认外形：单行胶囊，多行自动延展
    ModeRounded
)

type AttachmentChip struct {
    ID    string
    Label string
    Kind  string // 可选标签，如 "图片" / "文件"
}

type Model struct {
    Key            string
    Mode           Mode
    Placeholder    string
    AriaLabel      string
    ModelLabel     string           // 可选模型触发器文案
    Attachments    []AttachmentChip
    Streaming      bool             // true 时显示停止按钮替代发送按钮
    Disabled       bool
    SendWithEnter  bool             // Enter 发送 / Shift+Enter 换行
    SendDisabled   bool             // 额外发送门控（如断连）
    ShowMentionBtn bool
    ShowCommandBtn bool
    AutoFocus      bool
}

type Props struct {
    Model              Model
    Text               *string
    Sound              *audio.Service
    HeaderSlot         func() // 可选顶部横幅（引用回复/排队提示）
    LeadingSlot        func() // 可选自定义左侧动作插槽
    ModelSlot          func() // 可选自定义模型选择器插槽
    OnChange           func(text string)
    OnSend             func(text string)
    OnStop             func()
    OnAttach           func()
    OnRemoveAttachment func(id string)
    OnOpenMention      func()
    OnOpenCommand      func()
    OnOpenModel        func()
    OnVoice            func() // 仅当非 nil 时渲染语音按钮
    OnTextKey          func(k ui.TextKey) bool
}

type ShellOptions struct {
    Key       string
    Label     string
    Mode      Mode
    Multiline bool
    MaxWidth  float32
    MinHeight float32
    Padding   float32
    Gap       float32
    Focused   bool
    Disabled  bool
}

func Shell(c *ui.Context, opts ShellOptions, content func()) ui.Element
func View(c *ui.Context, props Props) ui.Element
```

## 3. 最小可运行示例与受控约定

```go
// 生产接线示例（internal/chat/chat_view.go inputRow 复用 Pill Shell）
card := promptbar.Shell(c, promptbar.ShellOptions{
    Label:     "composer-card",
    Mode:      promptbar.ModePill,
    Multiline: len(ch.pending) > 0 || strings.Contains(ch.input, "\n"),
    MaxWidth:  theme.ComposerMaxWidth,
    MinHeight: theme.ComposerMinHeight,
    Focused:   ch.composer.editorFocused,
}, func() { /* 宿主附件芯片 + 编辑器 + @ 补全弹层 + 发送/停止按钮 */ })

// 独立完整组件调用示例（Fixture / Gallery）
promptbar.View(c, promptbar.Props{
    Model: promptbar.Model{
        Key: "demo-pb", Mode: promptbar.ModePill, SendWithEnter: true,
        ModelLabel: "Claude", ShowMentionBtn: true, ShowCommandBtn: true,
    },
    Text:   &draft,
    Sound:  soundSvc,
    OnSend: func(text string) { /* 发送成功后由调用方清空 draft；失败则保留 draft */ },
})
```

## 4. 状态矩阵、明暗 Token、动效、无障碍与音效

- **状态矩阵**：`default`（`Card` + `Hairline` 描边 + 轻阴影）/ `hover`（`LineStrong`）/ `focus`（`FocusRing` 描边）/ `multiline & attachments`（圆角平滑从全胶囊 `RadiusComposerCompact` 过渡到 `RadiusBubble` 并自然长高）/ `streaming`（主按钮切换为停止按钮）/ `disabled`（半透明并屏蔽发送）。
- **IME 保护**：调用 `input.ProtectIMEEscape(editor)`，中文拼音组合期间按 Enter 确认候选不误发送、按 Escape 退出候选不误关弹层。
- **音效**：发送 `EventPulse`，停止 `EventRelease`，附件/@/命令/模型触发 `EventPress`，移除附件 `EventRelease`；空输入禁用态不发声。

## 5. 异步、生命周期、安全与性能边界

- 发送失败或断连时绝不自动清空 `*Text` 草稿；拖放/粘贴附件的安全校验与异步读取留在宿主层。
- 不引入参考站 WebGL `glimm` 彩虹光晕，以原生主题焦点描边代替，确保低功耗与零 GPU 泄漏。

## 6. 使用页面、数据映射、差异与来源许可

- **生产使用点**：`internal/chat/chat_view.go`（主会话 Pill Composer，通过 `promptbar.Shell` 复用 Pill 形态，同时完整保留 `@` 文件/成员补全、拖放/粘贴附件与快捷键行为）。
- **缺口说明**：当前无语音输入后端，`OnVoice` 保持 `nil`（不显示假麦克风按钮）。
- **参考与许可**：[Beautiful UI `#prompt-bar`](https://www.beautifului.dev/#prompt-bar)（MIT License）；截图见 `docs/references/beautifului/screenshots/prompt-bar-pill-{light,dark}.png`。

## 7. 测试与验证命令

```bash
go test ./internal/business/components/gallery/... ./internal/chat -run "TestComposer|TestChatMain" -count=5
```
