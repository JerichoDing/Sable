# Insight Cards（业务组件 #12）

## 目的、适用场景与边界

实现 Beautiful UI 的 **Insight Cards**：分页式数据摘要卡片，支持大号等宽指标、可选真实变化率徽标、可选趋势折线图（**仅当调用方传入至少 2 个真实 `Series` 观测点时渲染，绝不从汇总值虚构趋势曲线**）、键盘步进探查数据点（配深色 `TooltipBox`），以及后续分析动作。

- **适用**：用量汇总卡片、多日真实统计序列洞察、分页指标概览。
- **不适用**：仅有单条汇总数据时强行画折线图，或将未核对的 SDK token 估算呈现为真实账单。

[查看包定义](../../../internal/business/components/insight/)。

## 调用示例

[Gallery 中的实际调用](../../../internal/business/components/gallery/gallery.go)。

## 状态矩阵、明暗 Token、动效、无障碍与音效

- **状态矩阵**：`summary-only`（无折线）/ `with-series`（原生 `Painter` 绘制 `ChartLine`/`ChartFill`/`ChartGrid` + 选中点高亮圆点 + 深色 `TooltipBox`）/ `empty`（居中空态）/ `error`（`Danger` 提示 + 可选重试）。
- **无障碍与键盘**：翻页按钮 `‹`/`›` 边界自动禁用；有图表时支持左右步进按钮键盘探查每个数据点。
- **音效**：翻页与探查数据点 `EventTick`，点击后续追问 `EventPage`，重试 `EventPress`。

## 异步、生命周期、安全与性能边界

- 无后台线程；分页加载失败或空数据诚实展示，绝不把未加载状态算成 `0`。

## 使用页面、数据映射、缺口与来源许可

- **生产使用点**：`internal/app/ui_settings_usage.go`（持久化用量汇总）与 `internal/chat/usage_panel.go`（当前分页真实记录数，显式注明“不作为全量总计或账单估算”）。
- **数据缺口说明**：当前统计聚合接口返回按维度汇总，不返回按日时间序列桶，因此生产中 `Series` 留空以保持诚实；时间序列图表已在组件与 Gallery 中完整实现并验收。
- **参考与许可**：[Beautiful UI `#insight-cards`](https://www.beautifului.dev/#insight-cards)（MIT License）；截图见 `docs/references/beautifului/screenshots/insight-cards-{light,dark}.png`。

## 测试与验证命令

```bash
go test ./internal/business/components/gallery/... ./internal/app -run "TestSettingsUsage" ./internal/chat -run "TestUsagePanel" -count=5
```
