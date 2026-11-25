# Selection Actions（业务组件 #14）

## 1. 目的、适用场景与边界

实现 Beautiful UI 的 **Selection Actions**：受控浮动选区操作条，针对用户显式选中的文本提供预设改写动作（Explain / Improve / Shorten / Tone / Grammar）、自定义改写指令输入，以及**强制的预览 + Apply / Cancel 确认步骤，绝不静默覆盖用户原文**。

- **适用**：具备真实可读文本选区范围与明确撤销/应用管线的文档编辑场景。
- **不适用**：无法准确获取用户选区起止偏移的只读文本流（不得伪造“选中整段”并静默替换）。
- **基础组件依赖与边界**：仅依赖 `internal/components/{button,input,surface,typography,audio}`、`internal/icons` 与 `internal/theme`；模型改写调用与文本写回完全由调用方负责。

## 2. 文件路径与公开 Go API

- 源码：`internal/business/components/selection/selection.go`
- 包路径：`mygo-pilot/internal/business/components/selection`

```go
type Action struct {
    ID       string
    Label    string
    Icon     *ui.SVG
    Disabled bool
}
func DefaultActions() []Action // 返回标准预设动作集

type Model struct {
    Key          string
    SelectedText string   // 当前选中文本只读摘录
    Actions      []Action // 为空时默认使用 DefaultActions()
    Placeholder  string
    Busy         bool     // 改写生成中禁用重复触发
    ProposedText string   // 非空时切入显式预览 + Apply/Discard 模式
    ErrorText    string
}

type Props struct {
    Model          Model
    CustomPrompt   *string
    Sound          *audio.Service
    OnAction       func(actionID string)
    OnSubmitCustom func(instruction string)
    OnApply        func(proposed string)
    OnDiscard      func()
    OnClose        func()
}

func View(c *ui.Context, props Props) ui.Element
```

## 3. 最小可运行示例（Fixture 契约）

```go
// 离线 Fixture / Gallery 示例（非生产接线）
selection.View(c, selection.Props{
    Model: selection.Model{
        Key:          "sel-demo",
        SelectedText: "需要精简的段落原文",
        ProposedText: proposed, // 生成结果返回后进入预览确认态
        Busy:         generating,
    },
    CustomPrompt:   &customPrompt,
    Sound:          soundSvc,
    OnAction:       func(id string) { /* 请求模型生成 proposed，绝不直接改原文 */ },
    OnSubmitCustom: func(inst string) { /* 提交自定义改写指令 */ },
    OnApply:        func(next string) { /* 用户显式点击应用后才替换选区 */ },
    OnDiscard:      func() { proposed = "" },
    OnClose:        func() { visible = false },
})
```

## 4. 状态矩阵、明暗 Token、动效、无障碍与音效

- **状态矩阵**：`toolbar`（选中摘录 + 预设按钮 + 自定义指令输入）/ `busy`（禁用操作防重复生成）/ `preview`（展示 `ProposedText` 对比预览 + 显式「应用」`VariantPrimary` 与「放弃」`VariantGhost`）/ `error`（`Danger` 错误信息，保留指令草稿）。
- **键盘与 IME**：自定义输入框带 `input.ProtectIMEEscape`，Escape 关闭浮层并由调用方归还编辑器焦点。
- **音效**：预设动作 `EventPress`，应用改写 `EventPulse`，放弃/关闭 `EventRelease`。

## 5. 异步、生命周期、安全与性能边界

- 生成期间如用户取消或选区变化，调用方须校验请求代次并丢弃过期改写建议，确保绝不误改当前文档。

## 6. 生产接线状态、数据缺口与来源许可

- **当前状态**：**仅组件 + 离线 Fixture/Gallery + 接线契约交付（生产未挂载）**。
- **真实数据缺口**：当前锁定版本的 MyGo 原生文本选区 API 尚未在通用只读/编辑视图提供任意跨段落选区锚点坐标与原子区间重写管线；按计划诚实交付可复用组件、预览确认契约与 Gallery 验证，不在生产中伪造选区行为。
- **参考与许可**：[Beautiful UI `#selection-actions`](https://www.beautifului.dev/#selection-actions)（MIT License）；截图见 `docs/references/beautifului/screenshots/selection-actions-{light,dark}.png`。

## 7. 测试与验证命令

```bash
go test ./internal/business/components/gallery/... -count=5
```
