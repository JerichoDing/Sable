# PP-14 视觉与媒体能力交接（2026-11-10）

## 状态

- ✅ 会话工作台自动创建 `generated/media/` 目录。
- ✅ Chat 复用 MyGo `ui/markdown` 的 `LoadImage` 能力，图片根目录限制为当前会话工作台的 `generated/media`。
- ✅ 允许工作台媒体目录内的相对本地图片引用；拒绝远程 URL、data URL、绝对路径、`..` 越界和 symlink 逃逸。
- ✅ Chat 头部增加媒体目录打开入口。
- ✅ 本轮未接入真实图像生成 provider；图像生成渠道和 generated-media 任务流保留后续增量。

## 设计边界

当前支持 Markdown 中类似：

```markdown
![diagram](diagram.png)
```

图片只会从：

```text
~/.mygo-pilot/workspaces/<project>/<session>/generated/media/
```

读取。`markdown.FileImages` 负责格式解码，Chat 外层 loader 负责路径安全。Vault、项目根目录、临时目录和远程网络资源不会被图片 loader 读取。

## 不做范围

- 不自动下载远程图片。
- 不渲染 `data:` 图片。
- 不实现图像生成 API/provider。
- 不实现媒体上传、媒体列表页、播放器或灯箱。
- 不把媒体文件写入聊天 JSONL；媒体文件归当前会话工作台管理。

## 验证

- `go test ./internal/chat ./internal/workspace ./internal/app -count=1`：通过。
- `go vet ./internal/...`：通过。
- `cd sidecar && bun run typecheck`：通过。
- 图片路径拒绝、symlink 逃逸和工作台目录行为已有回归测试。
