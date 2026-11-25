# Approval Card（业务组件 #04）

## 1. 目的、适用场景与边界

实现 Beautiful UI 的 **Approval Card**，并在类型与视觉上**显式隔离**两类高风险场景：
- `KindAuthorization`：危险工具/命令执行权限确认（带锁形 `Warning` 徽标与 `VariantDanger` 拒绝按钮）。
- `KindQuestion`：Agent 发起的 AskUser 结构化提问（单选/多选/自定义输入/多步分页）。

绝不把工具执行授权混同于普通问答，亦不削弱现有权限门控（遮罩点击/Escape 关闭保守按阻止/取消解析）。

- **基础组件依赖与边界**：仅依赖 `internal/components/{surface,button,input,typography,audio}`、`internal/icons` 与 `internal/theme`；权限落盘与取消信号由调用方（`chat_view.go` / `chat_question_view.go`）处理。

## 2. 文件路径与公开 Go API

- 源码：`internal/business/components/approval/approval.go`
- 包路径：`mygo-pilot/internal/business/components/approval`

```go
type Kind int
const (
    KindAuthorization Kind = iota // 执行授权
    KindQuestion                  // 交互提问
)

type Option struct {
    ID          string
    Label       string
    Description string
    Disabled    bool
}

type DetailLine struct {
    Label string
    Value string
    Mono  bool
}

type Model struct {
    Key              string
    Kind             Kind
    Badge            string       // 可选，默认按 Kind 取 "执行授权" / "需要确认"
    Title            string
    Summary          string
    Details          []DetailLine // 只读命令/路径/参数详情（已脱敏）
    DetailsMaxHeight float32      // >0 时放入独立滚动区，防止底部按钮被顶出视口
    DetailsLabel     string       // 可选滚动区无障碍名称
    Options          []Option
    MultiSelect      bool         // true=方框复选，false=圆点单选
    AllowCustom      bool
    CustomHint       string
    StepIndex        int          // 0-based
    StepTotal        int          // >1 时显示 "1 / N" 步骤分页器
    SelectedIDs      map[string]bool
    Busy             bool         // 提交中禁用所有选项与按钮，防重复提交
    ErrorText        string
    ConfirmLabel     string
    ConfirmAriaLabel string       // 可选无障碍名覆盖（兼容既有测试标签）
    RejectLabel      string
    RejectAriaLabel  string       // 可选无障碍名覆盖
    SkipLabel        string
    CanConfirm       bool         // 调用方控制的提交门控
}

type Props struct {
    Model          Model
    CustomText     *string
    BodySlot       func() // 可选结构化自定义内容（如多题 AskUser 滚动区）
    Sound          *audio.Service
    OnToggleOption func(id string)
    OnStepChange   func(nextIndex int)
    OnConfirm      func()
    OnReject       func()
    OnSkip         func()
}

func View(c *ui.Context, props Props) ui.Element
```

## 3. 最小可运行示例与受控约定

```go
// 生产接线 1（internal/chat/chat_view.go permissionModal — KindAuthorization）
approval.View(c, approval.Props{
    Model: approval.Model{
        Key:              "perm-approval-card",
        Kind:             approval.KindAuthorization,
        Badge:            "执行授权",
        Title:            "工具执行确认",
        Summary:          "Agent 请求执行以下操作：",
        Details:          []approval.DetailLine{{Label: p.toolName, Value: shown, Mono: true}},
        DetailsMaxHeight: max(float32(120), height-14*theme.Space5),
        DetailsLabel:     "操作详情",
        ConfirmLabel:     "允许",
        RejectLabel:      "阻止",
        CanConfirm:       true,
    },
    Sound:     ch.Sound,
    OnConfirm: func() { ch.resolvePermission(true) },
    OnReject:  func() { ch.resolvePermission(false) },
})

// 生产接线 2（internal/chat/chat_question_view.go questionModal — KindQuestion）
// 使用 BodySlot 渲染多题单/多选滚动区，CanConfirm 绑定 ch.allAnswered(q.questions)。
```

## 4. 状态矩阵、明暗 Token、动效、无障碍与音效

- **单选 vs 多选语义**：`MultiSelect=false` 使用 `RoleRadio` + 圆形实心点；`MultiSelect=true` 使用 `RoleCheckBox` + 方形勾号，视觉与无障碍角色严格一致。
- **状态矩阵**：`default` / `hover` / `press` / `selected`（`AccentTint` + `Accent` 边框 + 勾选图标）/ `disabled`（`Busy` 或单项禁用）/ `error`（`Danger` 提示）/ `CanConfirm=false`（确认按钮禁用）。
- **音效**：切换选项/翻页 `EventTick`，拒绝/跳过 `EventRelease`，允许/提交 `EventPulse`。

## 5. 异步、生命周期、安全与性能边界

- 超长参数通过 `DetailsMaxHeight` 独立滚动，确保「允许/阻止」或「提交/取消」始终钉在弹窗底部可视区内。
- 提交过程中置 `Busy: true` 防止重复发送权限决策；失败时由调用方保留弹窗并显示 `ErrorText`。
- 详情文本只做可选中只读展示，保留完整未知字段与后端脱敏结果。

## 6. 使用页面、数据映射、差异与来源许可

- **生产使用点**：`internal/chat/chat_view.go`（`permissionModal`）与 `internal/chat/chat_question_view.go`（`questionModal`）。
- **参考与许可**：[Beautiful UI `#approval-card`](https://www.beautifului.dev/#approval-card)（MIT License）；截图见 `docs/references/beautifului/screenshots/approval-card-{light,dark}.png`。

## 7. 测试与验证命令

```bash
go test ./internal/business/components/gallery/... ./internal/chat -run "TestQuestion|TestPermission|TestChat" -count=5
```
