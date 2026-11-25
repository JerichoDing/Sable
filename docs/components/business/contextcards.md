# Context Cards（业务组件 #09）

## 1. 目的、适用场景与边界

实现 Beautiful UI 的 **Context Cards**：以紧凑卡片集合展示检索到的记忆、知识库或文件上下文片段，包含总数徽标、来源类型标签、**缺来源时的诚实标注（“来源未知”）**、全文展开、复制确认及受授权保护的打开回调。

- **适用**：长期记忆片段总览、知识库/Vault 检索结果、会话引用的上下文文件清单。
- **不适用**：带行号的代码全文预览或 Git Diff（请用 `codeblock`）。
- **基础组件依赖与边界**：仅依赖 `internal/components/{button,motion,typography,audio}`、`internal/icons` 与 `internal/theme`；打开外部路径前必须由调用方校验授权（`CanOpen: true` + `OnOpen`）。

## 2. 文件路径与公开 Go API

- 源码：`internal/business/components/contextcards/contextcards.go`
- 包路径：`mygo-pilot/internal/business/components/contextcards`

```go
type CardItem struct {
    ID         string
    Title      string
    Excerpt    string
    FullText   string // 可选展开全文；与 Excerpt 不同时显示「展开/收起」按钮
    SourceType string // 如 "MEMORY" / "MD" / "GO" / "PDF"
    Location   string // 文件路径或记忆层级；为空时诚实渲染 Warning 色 "来源未知"
    Meta       string // 可选字数/字符数/时间戳
    CanOpen    bool   // 仅当调用方确认有权限打开时置 true
}

type Model struct {
    Key        string
    Header     string     // 默认 "上下文片段"
    TotalCount int        // <=0 时默认 len(Items)
    Items      []CardItem
    EmptyTitle string
    EmptyHint  string
}

type Props struct {
    Model       Model
    ExpandedIDs map[string]bool // 受控展开集合（按 CardItem.ID 索引）
    Sound       *audio.Service
    OnToggle    func(id string, expanded bool)
    OnCopy      func(item CardItem)
    OnOpen      func(item CardItem)
}

func View(c *ui.Context, props Props) ui.Element
```

## 3. 最小可运行示例

```go
// 生产接线示例（internal/app/ui_memory.go memoryView）
contextcards.View(c, contextcards.Props{
    Model: contextcards.Model{
        Key:    "memory-overview-cards",
        Header: "长期记忆片段",
        Items:  items, // 由 []protocol.MemoryFile 映射
    },
    Sound: a.clickAudioService(),
    OnOpen: func(item contextcards.CardItem) {
        // 打开对应层级记忆文件进编辑器
        a.openMemFile(scope, name)
    },
})
```

## 4. 状态矩阵、明暗 Token、动效、无障碍与音效

- **状态矩阵**：`default`（`Card` + `Hairline`）/ `expanded`（展开完整文本并启用 `.Selectable()`）/ `copied`（`motion.CopyFeedback` 短暂切为勾选图标）/ `missing-source`（`Location == ""` 时用 `Warning` 色显示“来源未知”，绝不编造路径）/ `empty`（`Inset` 居中空态卡）。
- **音效**：展开/收起按钮 `EventPress`，复制 `EventPress`，打开来源 `EventPress`。

## 5. 异步、生命周期、安全与性能边界

- 组件不直接读取磁盘或调用系统打开文件；`OnOpen` 仅在 `CanOpen == true` 时显示并回调调用方做路径白名单检查。

## 6. 使用页面、数据映射、差异与来源许可

- **生产使用点**：`internal/app/ui_memory.go`（未选中单文件时展示三层记忆片段总览卡片并支持一键直达编辑）。
- **参考与许可**：[Beautiful UI `#context-cards`](https://www.beautifului.dev/#context-cards)（MIT License）；截图见 `docs/references/beautifului/screenshots/context-cards-{light,dark}.png`。

## 7. 测试与验证命令

```bash
go test ./internal/business/components/gallery/... ./internal/app -run "TestMemory" -count=5
```
