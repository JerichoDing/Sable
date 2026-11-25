# Code Block — Code / Diff（业务组件 #15）

## 1. 目的、适用场景与边界

实现 Beautiful UI 的 **Code Block** 全部两种必交模式：`ModeCode`（带行号、文件名与一键复制的代码卡）与 `ModeDiff`（双行号、语义底色、左色条与显式 `+`/`-`/` ` 符号的统一 Diff 卡），并在两者载荷均存在时支持受控 `Code / Diff` 模式切换。

- **适用**：文件浏览器代码预览、会话变更面板 Git Diff、格式化 JSON 调用日志查看。
- **不适用**：可编辑代码缓冲区（请用 `input.TextArea`）；不可信的 Markdown 渲染。
- **基础组件依赖与边界**：仅依赖 `internal/components/{code,selection,audio}` 与 `internal/theme`；**永不执行代码**，超大文本默认受 `code.DefaultMaxLines`（400 行）保护。

## 2. 文件路径与公开 Go API

- 源码：`internal/business/components/codeblock/codeblock.go`
- 包路径：`mygo-pilot/internal/business/components/codeblock`

```go
type Mode int
const (
    ModeCode Mode = iota // 必交模式 1：行号代码视图
    ModeDiff             // 必交模式 2：双行号统一 Diff 视图
)
func (m Mode) String() string

type Model struct {
    Key         string
    Filename    string
    Language    string
    Mode        Mode
    Source      string  // ModeCode 源码文本
    Unified     string  // ModeDiff 统一 diff 文本
    AllowSwitch bool    // true 且同时具备 Source/Unified 时显示 Code/Diff 切换条
    MaxLines    int     // <=0 默认 400
    MaxHeight   float32 // >0 限制滚动视口最大高度
    ShowCopy    bool
}

type Props struct {
    Model        Model
    Sound        *audio.Service
    OnModeChange func(mode Mode)
    OnCopy       func(raw string)
}

func View(c *ui.Context, props Props) ui.Element
```

## 3. 最小可运行示例

```go
// 生产接线 1（internal/chat/chat_changes.go — ModeDiff）
codeblock.View(c, codeblock.Props{
    Model: codeblock.Model{
        Key:      "change-diff-" + path,
        Filename: path,
        Mode:     codeblock.ModeDiff,
        Unified:  patch,
        ShowCopy: true,
    },
    Sound: ch.Sound,
})

// 生产接线 2（internal/app/ui_files.go & ui_session_logs.go — ModeCode）
codeblock.View(c, codeblock.Props{
    Model: codeblock.Model{
        Key:       "plugin-call-detail",
        Filename:  filename,
        Language:  "json",
        Mode:      codeblock.ModeCode,
        Source:    s.detail,
        ShowCopy:  true,
        MaxHeight: theme.PluginLogDetailHeight,
    },
    Sound: a.clickAudioService(),
})

// 双模式切换示例：设 AllowSwitch: true 并传入 Source + Unified + OnModeChange 回调。
```

## 4. 状态矩阵、明暗 Token、动效、无障碍与音效

- **非颜色依赖**：Diff 每一行同时提供旧/新行号、左色条（`DiffAddBar`/`DiffDelBar`）、柔和底色（`DiffAddBg`/`DiffDelBg`）及显式 `+` / `-` / ` ` 前缀符，红绿色盲与高对比模式下均完全可辨。
- **对比度与排版**：`DiffAddText` / `DiffDelText` 经 `internal/theme/dsbot_test.go` 校验在对应底色上均 ≥ 4.5:1；超长代码行横向滚动不折断缩进。
- **音效**：复制 `EventPress`，切换 Code/Diff 模式 `EventTick`。

## 5. 异步、生命周期、安全与性能边界

- 纯只读渲染，不执行任何嵌入脚本；大文件按 `MaxLines` 截断并显式标注截断行数，保障 60fps。

## 6. 使用页面、数据映射、差异与来源许可

- **生产使用点**：`internal/chat/chat_changes.go`（真实 git unified diff，`ModeDiff`）、`internal/app/ui_files.go`（工作区代码文件预览，`ModeCode`）、`internal/app/ui_session_logs.go`（会话调用 JSON 日志，`ModeCode`）。
- **参考与许可**：[Beautiful UI `#code-block`](https://www.beautifului.dev/#code-block)（MIT License）；截图见 `docs/references/beautifului/screenshots/code-block-{code,diff}-{light,dark}.png`。

## 7. 测试与验证命令

```bash
go test ./internal/business/components/gallery/... ./internal/chat -run "TestChanges" ./internal/app -run "TestFiles|TestTransportPlugin" -count=5
```
