# Selection（Tabs / Segmented / Switch / Checkbox / RadioGroup）

## 1. 目的、适用场景与边界

提供受控单选/多选/开关/分段切换原语，严格区分单选（`RadioGroup` / `Segmented` / `Tabs`）与多选（`Checkbox`），绝不把多选伪装为单选。

- **适用**：模式切换（如 `Code / Diff`、`LayoutMode`）、开关设置（点击音效/任务提醒）、多选过滤、单选配置组。
- **不适用**：超过 8 项的搜索式选项列表（请用 `input.Select` 或 `search`）。
- **依赖与边界**：仅依赖 `internal/theme`、`internal/icons`、`internal/components/motion`、`internal/components/audio` 与 MyGo `ui`。

## Go API

[查看包定义](../../../internal/components/selection/)。


## 3. 最小可运行示例与受控约定

```go
// 生产示例（ui_sounds.go 点击音效开关）
enabled := a.clickSounds
if selection.Switch(c, &enabled, selection.SwitchOptions{
    Key:   "click-sounds-toggle",
    Label: "界面点击音效开关",
}).Changed() {
    a.setClickSounds(enabled)
}

// 生产示例（ui_kit.go segmented 委托）
selection.Segmented(c, &planTab, selection.SegmentedOptions{
    Labels: []string{"清单", "日程", "提醒"},
    Sound:  soundSvc,
})
```

- **受控所有权**：选中值均由调用方持有并持久化；若保存失败，调用方应回滚该值并提示错误。

## 4. 状态矩阵、明暗 Token、动效、无障碍与音效

- **状态矩阵**：全部 5 个控件覆盖 `default` / `hover` / `press` / `focus` / `selected(checked)` / `disabled`。
- **凹槽轨道与浮起滑块**：`Tabs` 与 `Segmented` 均采用 `Field` 凹槽底 + `LineSoft` 描边，激活项采用 `Card` 浮起胶囊 + `--shadow-btn`（浅色 `LineStrong` / 深色 `Hairline` 描边 + `0 1px 2px` 阴影）。
- 分段选中指示与开关滑块在当帧到达新位置，点击、方向键和 Space 使用相同的选中状态。
- **无障碍**：`Tabs` 使用 `RoleTab`；`Checkbox` 使用勾选图标 + 方框；`RadioGroup` 使用圆点 + 圆形框；`Switch` 使用原生 `SwitchBase`。
- **音效**：状态真实变化时触发一次 `EventTick`；禁用或重复点击当前已选单选项不发声。

## 5. 异步、生命周期、安全与性能边界

- 无后台任务；动画状态通过 `ui.Local` 绑定到控件生命周期，静止时 `moving == false` 不请求重绘帧。

## 6. 使用页面、差异与来源许可

- **生产使用点**：`ui_kit.go`（`segmented`、`namedCheckbox`：保留原标签、完整名称 tooltip、键盘切换及单次 `EventTick`）、`ui_sounds.go`（点击音效与任务提醒开关）、`codeblock`（Code/Diff 切换）、`finetune`（Layout 切换）。
- **参考与许可**：Beautiful UI（MIT License）；MyGo 原生实现。

## 7. 测试与验证命令

```bash
go test ./internal/components/gallery/... ./internal/app -run "TestFoundationSegmented|TestUIClickSound|TestUICompletionSound" -count=5
```
