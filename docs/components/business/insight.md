# Insight Cards（业务组件 #12）

## 1. 目的、适用场景与边界

实现 Beautiful UI 的 **Insight Cards**：分页式数据摘要卡片，支持大号等宽指标、可选真实变化率徽标、可选趋势折线图（**仅当调用方传入至少 2 个真实 `Series` 观测点时渲染，绝不从汇总值虚构趋势曲线**）、键盘步进探查数据点（配深色 `TooltipBox`），以及后续分析动作。

- **适用**：用量汇总卡片、多日真实统计序列洞察、分页指标概览。
- **不适用**：仅有单条汇总数据时强行画折线图，或将未核对的 SDK token 估算呈现为真实账单。
- **基础组件依赖与边界**：仅依赖 `internal/components/{button,overlay,surface,typography,audio}`、`internal/icons` 与 `internal/theme`。

## 2. 文件路径与公开 Go API

- 源码：`internal/business/components/insight/insight.go`
- 包路径：`mygo-pilot/internal/business/components/insight`

```go
type DataPoint struct {
    Label string
    Value float64
    Unit  string
}

type Card struct {
    ID            string
    Title         string
    Metric        string      // 主指标（如 "12,480 tokens" 或 "用量未知"）
    Delta         string      // 可选变化率（如 "+14%"），为空时隐藏
    DeltaPositive bool
    Summary       string
    Series        []DataPoint // 真实序列；len(Series) < 2 时整洁省略图表
    FollowUpLabel string      // 可选后续问题按钮文案
}

type Model struct {
    Key        string
    Header     string // 如 "用量概览"
    Cards      []Card
    ErrorText  string
    EmptyTitle string
    EmptyHint  string
}

type Props struct {
    Model         Model
    PageIndex     *int              // 受控分页下标
    SelectedPoint *int              // 可选键盘探查数据点下标
    Sound         *audio.Service
    OnPageChange  func(index int)
    OnFollowUp    func(card Card)
    OnRetry       func()
}

func View(c *ui.Context, props Props) ui.Element
```

## 3. 最小可运行示例

```go
// 生产接线示例（internal/app/ui_settings_usage.go — 仅真实持久化汇总，不虚构折线）
insight.View(c, insight.Props{
    Model: insight.Model{
        Key:    "settings-usage-insight",
        Header: "用量概览",
        Cards: []insight.Card{
            {
                ID:      "main",
                Title:   "主 Run 持久化用量",
                Metric:  mainMetric,
                Summary: fmt.Sprintf("%d 条记录 · 已记录 %d 项证据 · 未知 %d 项", m.Records, m.Known, m.Unknown),
            },
        },
    },
    PageIndex: &p.insightPage,
    Sound:     a.clickAudioService(),
})

// 带真实 Series 折线与键盘探查（Gallery 示例见 internal/business/components/gallery/gallery.go）
```

## 4. 状态矩阵、明暗 Token、动效、无障碍与音效

- **状态矩阵**：`summary-only`（无折线）/ `with-series`（原生 `Painter` 绘制 `ChartLine`/`ChartFill`/`ChartGrid` + 选中点高亮圆点 + 深色 `TooltipBox`）/ `empty`（居中空态）/ `error`（`Danger` 提示 + 可选重试）。
- **无障碍与键盘**：翻页按钮 `‹`/`›` 边界自动禁用；有图表时支持左右步进按钮键盘探查每个数据点。
- **音效**：翻页与探查数据点 `EventTick`，点击后续追问 `EventPage`，重试 `EventPress`。

## 5. 异步、生命周期、安全与性能边界

- 无后台线程；分页加载失败或空数据诚实展示，绝不把未加载状态算成 `0`。

## 6. 使用页面、数据映射、缺口与来源许可

- **生产使用点**：`internal/app/ui_settings_usage.go`（持久化用量汇总）与 `internal/chat/usage_panel.go`（当前分页真实记录数，显式注明“不作为全量总计或账单估算”）。
- **数据缺口说明**：当前统计聚合接口返回按维度汇总，不返回按日时间序列桶，因此生产中 `Series` 留空以保持诚实；时间序列图表已在组件与 Gallery 中完整实现并验收。
- **参考与许可**：[Beautiful UI `#insight-cards`](https://www.beautifului.dev/#insight-cards)（MIT License）；截图见 `docs/references/beautifului/screenshots/insight-cards-{light,dark}.png`。

## 7. 测试与验证命令

```bash
go test ./internal/business/components/gallery/... ./internal/app -run "TestSettingsUsage" ./internal/chat -run "TestUsagePanel" -count=5
```
