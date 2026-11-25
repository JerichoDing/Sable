# 模型设置 UI 回归（2026-11-11）

本轮统一设置 → 模型与独立渠道页共用的表单、厂商下拉、已配置厂商、展开模型、默认模型、连通性/拉取结果，以及移除确认框。规范以 [design-tokens.md](design-tokens.md#模型设置控件) 为准，组件集中在 `internal/app/ui_settings_controls.go`。

## 发现与修复

| 问题 | 调整 |
|---|---|
| 表单、列表、按钮混用字号与粗字重 | 常规文字/操作 13/400，说明/ID 12/400，分组标题 13/600，渠道及确认标题 17/500 |
| 控件高度和留白不一致、自定义字段依赖 placeholder | 输入/选择触发器 32、操作 28；字段常驻标签；自定义等宽双列，URL 全宽；分组间距 20 |
| 默认模型列表重复强调色操作 | 中性“设为默认”，已选项以底色、勾号和文字共同表示；保存/添加保留主操作强调色 |
| 品牌身份位置不一致 | 厂商下拉每项及触发器显示对应 Logo；管理/模型/拉取结果的 Logo 统一在名称左侧 |
| 拉取模型挤成小字长行 | 名称与 ID 分层、省略与 tooltip、固定开关宽度；空名称回退 ID；无匹配时明确提示 |
| 悬停移出立即跳回底色 | 对最终合成颜色做双向 120ms 动画；保留按压弹簧、原生焦点、真实禁用态 |
| 菜单/确认/展开动效不统一 | 共用菜单表面与阴影、120ms 进出场；展开箭头旋转，列表宽高不插值，避免命中区域漂移 |

## 验证

- `go test ./internal/app -run 'TestModelSettings|TestProviderInspection' -count=5` 通过。
- `go build ./...`、`go test -p 1 ./internal/...`、`git diff --check` 通过。
- Tester 覆盖明暗主题、880×580 与 1180×780 窗口、紧凑独立内容；发送真实点击/按键验证厂商切换清空旧密钥、Escape 分层关闭、失败保留草稿、保存期间不可修改默认项、搜索与开关、折叠/展开及取消移除。
- 长名称几何验证保证按钮/开关可达；悬停像素回归使用注入时钟，检查 hover 终点、移出中间帧和 idle 恢复，不依赖墙钟等待。
- 已观察运行中的 MyGo Pilot Dev 浅色模型设置和厂商下拉；深色、窄窗和拉取清单通过离线 Tester 截图检查。未使用真实 API Key 外发请求，也未保存或删除用户配置；不将这些结果视作真实厂商接口验收。

重建截图：

```sh
PILOT_MODEL_REGRESSION_DIR=/tmp/mygo-models-regression \
PROVIDER_INSPECTION_SNAPSHOT_DIR=/tmp/mygo-models-regression \
go test ./internal/app -run 'TestModelSettings|TestProviderInspection' -count=1
```

## 预览

窄窗预设表单：

![窄窗预设表单](previews/models-form-false-880.png)

深色厂商下拉：

![深色厂商下拉](previews/models-dropdown-true-1180.png)

自定义表单与管理列表：

![自定义表单](previews/models-custom-true.png)

![管理和默认模型](previews/models-management-false.png)

长名称拉取结果与移除确认：

![拉取结果](previews/models-fetched-true.png)

![移除确认](previews/models-remove-false-880.png)
