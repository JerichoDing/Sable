# Streaming Text（业务组件 #03）

## 1. 目的、适用场景与边界

实现 Beautiful UI 的 **Streaming Text** 响应体容器：支持增量流式文本或调用方自定义富 Markdown 插槽（`BodySlot`）、可选已核实来源胶囊、紧凑底部操作栏（复制/重试/停止/扩展操作）以及可选后续追问列表。

- **适用**：主聊天助手回复流、侧边问答回答流、任何流式 AI 文本输出块。
- **不适用**：纯代码或统一 diff 块（请用 `codeblock`）、不可信原始审计日志（应用纯只读文本）。
- **基础组件依赖与边界**：仅依赖 `internal/components/{button,feedback,motion,typography,audio}`、`internal/icons` 与 `internal/theme`；不直接连接 sidecar，流控与取消由调用方 `OnCancel`/`OnRetry` 执行。

## 2. 文件路径与公开 Go API

- 源码：`internal/business/components/streaming/streaming.go`
- 包路径：`mygo-pilot/internal/business/components/streaming`

```go
type Status int
const (
    StatusStreaming Status = iota
    StatusDone
    StatusError
    StatusCancelled
)

type Source struct {
    ID     string
    Title  string
    Domain string
    URL    string
}

type Action struct {
    ID      string
    Label   string
    Icon    *ui.SVG
    Active  bool
    OnClick func()
}

type Model struct {
    Key       string
    Status    Status
    Text      string   // BodySlot == nil 时直接渲染的纯文本/流式段落
    ErrorText string   // StatusError 时展示错误横幅
    Sources   []Source // 可选，为空时自动隐藏（不伪造引用）
    FollowUps []string // 可选，仅 StatusDone 且非空时展示
    ShowCopy  bool     // Status != StatusStreaming 且 Text 非空时显示复制按钮
}

type Props struct {
    Model        Model
    BodySlot     func() // 可选富 Markdown/代码块自定义插槽（非 nil 时保持气泡紧凑宽度）
    ExtraActions []Action
    Sound        *audio.Service
    OnCopy       func(raw string)
    OnRetry      func()
    OnCancel     func()
    OnOpenSource func(Source)
    OnFollowUp   func(prompt string)
}

func View(c *ui.Context, props Props) ui.Element
```

## 3. 最小可运行示例与受控约定

```go
// 生产接线示例（internal/chat/chat_view.go messageView & side_panel.go）
streaming.View(c, streaming.Props{
    Model: streaming.Model{
        Key:      "side-stream-" + q.ID,
        Status:   st,
        Text:     q.Result.Answer,
        ShowCopy: q.State == "done",
    },
    BodySlot: func() {
        if q.State == "answering" {
            markdown.Stream(c, q.Result.Answer, opts)
        } else {
            markdown.View(c, q.Result.Answer, opts)
        }
    },
    Sound: p.ch.Sound,
})
```

## 4. 状态矩阵、明暗 Token、动效、无障碍与音效

- **状态矩阵**：`StatusStreaming`（正文 + 流式指示或空首帧 `PixelDrive` + 可选停止按钮）/ `StatusDone`（完整正文 + 复制/重发/扩展操作 + 可选来源与追问）/ `StatusError`（`DangerTint` 错误条 + `Danger` 文本 + 可选重试）/ `StatusCancelled`（中性已停止胶囊，保留已生成文本不丢失）。
- **性能与动效**：不使用逐词 blur 重绘滤镜，保留 MyGo `markdown.Stream` 的 60fps 帧预算与完整原生文本选择；复制确认使用 `motion.CopyFeedback`。
- **音效**：复制/重试触发 `EventPress`，停止触发 `EventRelease`，点击来源/追问触发 `EventPage`；流式 token 到达绝不发声。

## 5. 异步、生命周期、安全与性能边界

- 增量追加文本与取消信号由调用方驱动；流式中断后保留已有正文。
- 来源链接点击仅回调 `OnOpenSource(src)`，不在组件内私自调用系统浏览器，确保 URL 安全检查留在应用层。

## 6. 使用页面、数据映射、缺口与来源许可

- **生产使用点**：`internal/chat/chat_view.go`（主会话助手消息）、`internal/chat/side_panel.go`（侧边问答回复）。
- **真实数据说明**：主会话当前无后端返回的结构化 `Sources` / `FollowUps` 字段，因此生产中二者保持为空并自动隐藏，绝不伪造引用或假追问；完整来源与追问交互在业务 Gallery 中验证。
- **参考与许可**：[Beautiful UI `#streaming-text`](https://www.beautifului.dev/#streaming-text)（MIT License）；截图见 `docs/references/beautifului/screenshots/streaming-text-{light,dark}.png`。

## 7. 测试与验证命令

```bash
go test ./internal/business/components/gallery/... ./internal/chat -run "TestChatMain|TestSidePanel|TestStream" -count=5
```
