# Code（CodeView / DiffView / ParseUnifiedDiff）

## 1. 目的、适用场景与边界

提供只读、带行号、可横向滚动与一键复制的代码展示视图（`CodeView`），以及双行号列 + 语义底色 + 左色条 + 显式 `+`/`-`/` ` 符号的统一 Diff 视图（`DiffView`）。**永不执行代码，且绝不单靠红绿色表达增删**。

- **适用**：文件代码预览、Git 变更统一 diff、格式化 JSON 调用日志、只读代码片段。
- **不适用**：可编辑源码编辑器（请用 `input.TextArea` 或专业编辑器集成）。
- **依赖与边界**：仅依赖 `internal/theme`、`internal/icons`、`internal/components/motion`、`internal/components/audio` 与 MyGo `ui`。

## 2. 文件路径与公开 Go API

- 源码：`internal/components/code/code.go`
- 包路径：`mygo-pilot/internal/components/code`

```go
const DefaultMaxLines = 400 // 超大输入默认截断保护，保障帧时间

type CodeOptions struct {
    Key       string
    Filename  string
    Language  string
    Source    string
    MaxLines  int     // <=0 时使用 DefaultMaxLines
    MaxHeight float32
    ShowCopy  bool
    Sound     *audio.Service
    OnCopy    func(raw string) // 可选自定义复制；nil 时写系统剪贴板
}

type DiffKind int
const (
    DiffContext DiffKind = iota
    DiffAdd
    DiffDel
    DiffHunk
)

type DiffLine struct {
    OldLine int // 0 表示该侧无行号
    NewLine int
    Kind    DiffKind
    Text    string
}

type DiffOptions struct {
    Key       string
    Filename  string
    Unified   string
    Lines     []DiffLine // 非空时优先于 Unified
    MaxLines  int
    MaxHeight float32
    ShowCopy  bool
    Sound     *audio.Service
    OnCopy    func(raw string)
}

func ParseUnifiedDiff(raw string) (lines []DiffLine, additions int, deletions int)
func CodeView(c *ui.Context, opts CodeOptions) ui.Element
func DiffView(c *ui.Context, opts DiffOptions) ui.Element
```

## 3. 最小可运行示例

```go
// 业务组件 codeblock 内部直接委托此基础组件
code.DiffView(c, code.DiffOptions{
    Key:      "chg-1",
    Filename: "internal/theme/tokens.go",
    Unified:  patchText,
    ShowCopy: true,
    Sound:    soundSvc,
})
```

## 4. 状态矩阵、明暗 Token、动效、无障碍与音效

- **明暗 Token**：背景 `CodeBg`、边框 `CodeBorder`；新增行 `DiffAddBg` + `DiffAddBar` + `DiffAddText` + `+`；删除行 `DiffDelBg` + `DiffDelBar` + `DiffDelText` + `-`（已在 `internal/theme/dsbot_test.go` 通过 AA 对比度测试）。
- **超长与大文件**：`CodeView` 与 `DiffView` 均支持 `ui.ScrollBoth` 双向滚动，单行过长可横向滚动不折断缩进；超过 `MaxLines` 明确显示已截断行数提示，不静默截断。
- **复制反馈与音效**：`CodeView` 与 `DiffView` 使用一致的图标复制按钮（`Copy`→`Check` + `Success` 语义色反馈）；激活复制按钮触发一次 `EventPress`，优先调用 `OnCopy`，否则将未截断的原文写入当前窗口剪贴板。`CopyFeedback.Mark` 播报一次“已复制”，`ActiveIn` 在截止时自动清除确认；无需移动鼠标或持续申请帧。

## 5. 异步、生命周期、安全与性能边界

- 纯只读静态文本渲染，不解析 HTML/Markdown、不执行任意脚本。
- 行数上限保护（`DefaultMaxLines = 400`）防止超大文件卡死主线程布局。

## 6. 使用页面、差异与来源许可

- **生产使用点**：经由业务组件 `codeblock` 接入 `ui_files.go`、`ui_session_logs.go`、`chat_changes.go`。
- **参考与许可**：参考 Beautiful UI `#code-block`（MIT License）；MyGo 原生重新实现。

## 7. 测试与验证命令

```bash
go test ./internal/components/gallery/... ./internal/business/components/gallery/... ./internal/chat -run "TestCodeCopy|TestChanges" -count=5
```
