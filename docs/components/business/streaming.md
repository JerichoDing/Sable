# Streaming Text（业务组件 #03）

## 目的、适用场景与边界

实现 Beautiful UI 的 **Streaming Text** 响应体容器：支持增量流式文本或调用方自定义富 Markdown 插槽（`BodySlot`）、可选已核实来源胶囊、紧凑底部操作栏（复制/重试/停止/扩展操作）以及可选后续追问列表。

- **适用**：主聊天助手回复流、侧边问答回答流、任何流式 AI 文本输出块。
- **不适用**：纯代码或统一 diff 块（请用 `codeblock`）、不可信原始审计日志（应用纯只读文本）。
- 不直接连接 sidecar，流控与取消由调用方 `OnCancel`/`OnRetry` 执行。

[查看包定义](../../../internal/business/components/streaming/)。

## 调用示例

[Gallery 中的实际调用](../../../internal/business/components/gallery/gallery.go)。

## 状态矩阵、明暗 Token、动效、无障碍与音效

- **状态矩阵**：`StatusStreaming`（正文 + 流式指示或空首帧 `PixelDrive` + 可选停止按钮）/ `StatusDone`（完整正文 + 复制/重发/扩展操作 + 可选来源与追问）/ `StatusError`（`DangerTint` 错误条 + `Danger` 文本 + 可选重试）/ `StatusCancelled`（中性已停止胶囊，保留已生成文本不丢失）。
- **性能与动效**：不使用逐词 blur 重绘滤镜，保留 MyGo `markdown.Stream` 的 60fps 帧预算与完整原生文本选择；复制确认使用 `motion.CopyFeedback`。
- **音效**：复制/重试触发 `EventPress`，停止触发 `EventRelease`，点击来源/追问触发 `EventPage`；流式 token 到达绝不发声。

## 异步、生命周期、安全与性能边界

- 增量追加文本与取消信号由调用方驱动；流式中断后保留已有正文。
- 来源链接点击仅回调 `OnOpenSource(src)`，不在组件内私自调用系统浏览器，确保 URL 安全检查留在应用层。

## 使用页面、数据映射、缺口与来源许可

- **生产使用点**：`internal/chat/chat_view.go`（主会话助手消息）、`internal/chat/side_panel.go`（侧边问答回复）。
- **真实数据说明**：主会话当前无后端返回的结构化 `Sources` / `FollowUps` 字段，因此生产中二者保持为空并自动隐藏，绝不伪造引用或假追问；完整来源与追问交互在业务 Gallery 中验证。
- **参考与许可**：[Beautiful UI `#streaming-text`](https://www.beautifului.dev/#streaming-text)（MIT License）；截图见 `docs/references/beautifului/screenshots/streaming-text-{light,dark}.png`。

## 测试与验证命令

```bash
go test ./internal/business/components/gallery/... ./internal/chat -run "TestChatMain|TestSidePanel|TestStream" -count=5
```
