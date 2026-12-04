# Search（业务组件 #10）

## 1. 目的、适用场景与边界

实现 Beautiful UI 的 **Search** 命令与内容搜索面板：IME 保护输入框、分组结果列表、加载/空态/报错反馈、完整键盘导航（`↑`/`↓`/`Enter`/`Escape`），以及防止迟到异步结果覆盖新查询的 `QueryGuard` 代次守卫。

- **适用**：全局/会话命令搜索面板、快速跳转弹窗、异步历史检索。
- **不适用**：简单表内过滤文本框（请用 `input.TextField`）。
- **基础组件依赖与边界**：仅依赖 `internal/components/{feedback,input,motion,audio}`、`internal/icons` 与 `internal/theme`；实际索引查询与动作路由留在宿主层。

## Go API

[查看包定义](../../../internal/business/components/search/)。


## 3. 最小可运行示例与异步隔离约定

```go
// 异步查询代次隔离示例（生产/Fixture 通用模式）
token := guard.Next()
go func(q string, tok uint64) {
    res, err := queryBackend(q)
    onMain(func() {
        if !guard.Current(tok) {
            return // 丢弃迟到结果，不覆盖新查询
        }
        items, loadErr = res, err
    })
}(q, token)

// 渲染完整面板（Gallery / 弹窗示例）
search.View(c, search.Props{
    Model:         search.Model{Key: "cmd-search", Items: items, Loading: busy, AutoFocus: true},
    Query:         &query,
    SelectedIndex: &selIdx,
    Sound:         soundSvc,
    OnQueryChange: triggerSearch,
    OnSelect:      runItem,
    OnClose:       closePalette,
})
```

## 4. 状态矩阵、明暗 Token、动效、无障碍与音效

- **状态矩阵**：`default` / `loading`（搜索图标切为 `Spinner`）/ `empty`（`EmptyState` 居中提示）/ `error`（`DangerTint` 报错横幅）/ `selected`（`AccentTint` + `AccentInk` + `Checked(true)`）/ `hover`（`ColorFade`）/ `disabled`（跳过选中执行）。
- **IME 与键盘**：输入框自动应用 `input.ProtectIMEEscape`；`↑`/`↓` 循环移动选中项，`Enter` 激活，`Escape` 关闭并触发 `OnClose`。
- **音效**：上下移动 `EventTick`，选中执行 `EventPress`，清空或 Escape 关闭 `EventRelease`。

## 5. 异步、生命周期、安全与性能边界

- `QueryGuard` 在每次查询变更或面板关闭（`Cancel()`）时递增代次，彻底杜绝 ABA/迟到异步回填错乱。
- 生产中绝不在无结果时预填假“推荐搜索项”。

## 6. 使用页面、数据映射、差异与来源许可

- **生产使用点**：`internal/chat/chat_search_palette.go`（接入 `search.EmptyState` 与 `input.ProtectIMEEscape` + `audio`，并保留其虚拟化长列表 `ui.List` 与历史分页代次机制）。
- **参考与许可**：[Beautiful UI `#search`](https://www.beautifului.dev/#search)（MIT License）；截图见 `docs/references/beautifului/screenshots/search-{light,dark}.png`。

## 7. 测试与验证命令

```bash
go test ./internal/business/components/gallery/... ./internal/chat -run "TestNavigationSearch|TestSearchGlide" -count=5
```
