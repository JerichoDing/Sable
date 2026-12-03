# Prompt Bar — Pill（业务组件 #07）

## 1. 目的、适用场景与边界

实现 Beautiful UI 的 **Prompt Bar（规定默认 `ModePill` 外形）**：单行紧凑胶囊随多行文本与附件自然延展，支持附件/上下文芯片、`/` 与 `@` 快捷触发插槽、模型选择器插槽、中文 IME 组合保护、Enter/Shift+Enter 发送策略以及发送/停止按钮。**语音按钮仅在调用方提供真实 `OnVoice` 回调时渲染，绝不暴露无后端假语音入口**。

- **适用**：主会话底部消息输入区、独立 AI 问答输入框。
- **不适用**：简单设置项文本表单（请用 `input.TextField` / `input.TextArea`）。
- **基础组件依赖与边界**：仅依赖 `internal/components/{button,input,typography,audio}`、`internal/icons` 与 `internal/theme`；草稿所有权、附件读取校验与模型列表均留在宿主会话层。

## 2. 文件路径与公开 Go API

- 源码：`internal/business/components/promptbar/promptbar.go`
- 包路径：`sable/internal/business/components/promptbar`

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
    Sound              *components.AudioService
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
// 生产接线示例（internal/chat/chat_view_input.go inputRow 复用 Pill Shell）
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

- **状态矩阵**：`default`（`Card` + `Hairline` 描边 + 轻阴影）/ `hover`（`LineStrong`）/ `focus`（`FocusRing` 描边）/ `multiline & attachments`（保持 8 DIP 圆角并随内容自然长高）/ `streaming`（主按钮切换为停止按钮）/ `disabled`（半透明并屏蔽发送）。
- **IME 保护**：调用 `input.ProtectIMEEscape(editor)`，中文拼音组合期间按 Enter 确认候选不误发送、按 Escape 退出候选不误关弹层。
- **音效**：发送 `EventPulse`，停止 `EventRelease`，附件/@/命令/模型触发 `EventPress`，移除附件 `EventRelease`；空输入禁用态不发声。

## 5. 异步、生命周期、安全与性能边界

- 独立 `View` 的 `*Text` 由调用方控制。生产 composer 的未提交草稿（含附件）归所属 Chat；入队成功才清稿，入队失败则显示原因并保留原样。直接发送时转入本地消息；Bot Host 在持久接受前拒绝会恢复草稿，这不是通用的网络失败自动重试。
- 不引入参考站 WebGL `glimm` 彩虹光晕，以原生主题焦点描边代替，确保低功耗与零 GPU 泄漏。

## 6. 使用页面、数据映射、差异与来源许可

- **生产使用点**：`internal/chat/chat_view_input.go`（主会话使用 `promptbar.Shell` 的圆角容器，同时完整保留 `@` 文件/成员补全、拖放/粘贴附件与快捷键行为）。
- **缺口说明**：当前无语音输入后端，`OnVoice` 保持 `nil`（不显示假麦克风按钮）。
- **参考与许可**：[Beautiful UI `#prompt-bar`](https://www.beautifului.dev/#prompt-bar)（MIT License）；截图见 `docs/references/beautifului/screenshots/prompt-bar-pill-{light,dark}.png`。

### 生产 composer 的提交规则

下表针对会话宿主，不是独立 `promptbar.View` 的 API。普通聊天和 Bot 私聊使用同一编辑器；群聊、自动化绑定会话及只读历史不显示这个编辑器。

| 会话或草稿状态 | 用户能做什么 |
|---|---|
| 空闲，空白或仅空格 | 发送禁用，不创建空消息；仅附文件或引用也需要输入正文。 |
| 空闲，可发送 | 点击发送或默认 Enter 直接提交。Shift+Enter 换行；开启 Enter 换行偏好后，可用 ⌘Enter 或 Ctrl+Enter 提交。 |
| 输入法组合 / 引用候选 | IME 先处理确认键。非组合状态下，普通 Enter/Tab 先补全候选；Escape 收起候选，不发送。 |
| 选择或读取附件中、压缩中、受管会话尚未就绪或已断连 | 不提交、不清稿，不将仍在读取的文件和文字拆成两条。附件移除只影响选中的文件。 |
| 运行中，可排队 | 「排队」和「停止」是不同动作；点击排队或提交快捷键都只追加到本会话 FIFO。Bot 私聊须为 Host 已接受的当前运行；尚未确认或正在核对时不允许追加。 |
| 停止 / 队列暂停 | 停止只针对当前运行，保留正在输入的草稿和排队项。还有排队项时，新草稿追加在队尾，不会越过，手动「恢复发送」后继续。 |
| 队列较长 | 队列在输入卡上方独立滚动，底部编辑器和停止钮保持可触达。队列支持上移、移除和清空；普通会话另有引导、插队。Bot 不显示绕过 Host 的 SDK 操作。 |
| hover / press / focus / disabled | 排队按钮沿用会话操作按钮的悬停、按压和原生键盘焦点；草稿不可提交时，仍可停止当前回合。 |

**参考观察**：本机 Orca 1.4.277（macOS）的空闲 Bot 输入区分为编辑区与附件/发送操作行。通过辅助功能写入 `@` 后，「发送」从禁用变为可用；另写入两行草稿，切换会话时原会话仍为空，再回 Bot 两行均在。清空测试草稿后占位提示回来，发送再次禁用。未向 Orca 发送消息；上表的运行时状态是 Sable 的 Host/队列行为，而非推断的 Orca 行为。Sable 的两种主会话布局共享同一个原生编辑器。

### 执行模式

| 状态 | 操作与反馈 |
|---|---|
| 自动 | 常规读取和明确无副作用的命令直接执行；文件修改、删除及无法判定安全性的工具调用请求权限。 |
| 完全访问 | 工具权限不再逐次询问；仍遵守已授权目录、只读文档库、私密 Bot 目录及电脑控制等独立授权边界。 |
| 计划模式 | 使用只读工具，不执行写入操作。 |
| 需求不明确 | 三种模式均可使用带选项的问题向用户澄清；问题与工具权限审批互不替代。 |
| 切换 / 运行中 | 空闲时切换保留当前会话与草稿；运行、排队或读取附件期间禁用切换。Bot 私聊的模式在下一次运行生效。 |

### Bot 引用与群聊收件人

| 状态 | 操作与反馈 |
|---|---|
| 输入 `@` 或从 `+` 选择引用 | 用上下键选择候选，Enter、Tab 或点击确认。中文输入法选词期间，确认键交给输入法。 |
| 主会话、Bot 私聊 | 候选中的 Bot 在光标处变成带主题底色的 `@名字` 区块，保留前后文。左右键跨过整个名字，退格、向前删除和剪切均整块生效。撤销恢复引用。文件候选保留为可编辑路径。 |
| 复制与发送 | 普通复制向其他应用提供 `@名字` 文本，粘回 Sable 输入框可恢复区块。发送、排队和重发均按原顺序输出完整文字。 |
| 草稿搬移或恢复 | 空会话切换模型或进入计划模式时，文字、引用与附件一起转移。Bot 私聊的提交被 Host 拒绝时，原引用和随后输入的草稿一起恢复。 |
| 群聊 | 点名按钮或 `@` 候选把成员加入输入卡内的收件人行。每项可单独移除，空正文时退格移除最后一项。发送后按成员身份去重投递，`@all` 可单独提交。 |

主会话使用上下两行。新会话最低 152 DIP，对话中最低 104 DIP。附件和权限入口在左，模型、麦克风和发送／停止固定在右。状态切换时编辑器保留草稿、选区和焦点。会话的 SDK 估算费用及上下文占比显示在卡片下方。可用档位和生效时机见[会话模型选择器](model-selector.md)。

### 主会话附件

| 状态 | 操作与反馈 |
|---|---|
| 打开添加菜单 | 文件和图片入口显示格式与单项上限。可选择 UTF-8 文本或 PNG、JPEG、GIF、WebP 图片，也可拖入文件或粘贴截图。 |
| 已添加 | 附件在一行中横向滚动。图片等比缩略图、文件名、格式和大小帮助辨认每一项。下方显示已用项数和总大小。原编辑器保留插入位置。 |
| 预览 / 关闭 | 点击附件或聚焦后按 Enter 打开原生弹窗。图片按原比例显示，文本可选择、滚动；超过 4096 个字符会标明截断，「复制全文」仍复制整个文件。空文本显示「空文件」。Esc 或关闭按钮退出预览。 |
| hover / press / focus | 预览与移除各有独立焦点和包含完整文件名的读屏名称。键盘聚焦会将卡片滚入可视区。 |
| 满额 | 每条消息最多 8 项，单文本 256 KiB，单图 2 MiB 且最多 2400 万像素，全部附件合计 2 MiB。选满后可继续编辑、引用和移除。读取器另检查编码后 3 MiB 上限，为会话历史中的正文与元数据预留空间。 |
| 部分失败 | 同批合规附件保留。格式不支持或超限时提示具体原因。普通文字粘贴仍写入编辑器。 |
| 纯文本模型 | 草稿含图时提示当前模型不支持图片，并禁用发送与排队。移除图片即可继续发送其余内容。 |
| 加载 / 移除 | 选择或读取期间，涉及搬移草稿的模型与计划模式切换会提示等待。移除按钮支持键盘操作，读屏名称包含文件名，移除后焦点回到编辑器。 |

## 7. 测试与验证命令

```bash
go test ./internal/chat -run 'TestComposer|TestUIAuditComposer|TestEnterPreference|TestTeamManagerUncertainRun' -count=5
go test ./internal/business/components/messagequeue ./internal/business/domain/chatcore ./internal/orchestration/queue
```
