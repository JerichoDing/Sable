package teamcore

import (
	"fmt"
	"time"

	"mygo-pilot/internal/team"
)

var usageWindows = [...]struct {
	label string
	span  time.Duration
}{
	{"全部", 0}, {"24 小时", 24 * time.Hour}, {"7 天", 7 * 24 * time.Hour}, {"30 天", 30 * 24 * time.Hour},
}

func UsageWindowLabels() []string {
	labels := make([]string, len(usageWindows))
	for i, w := range usageWindows {
		labels[i] = w.label
	}
	return labels
}

func usageWindow(rangeIdx int) time.Duration {
	if rangeIdx < 0 || rangeIdx >= len(usageWindows) {
		return 0
	}
	return usageWindows[rangeIdx].span
}

// UsageSinceMillis uses a rolling duration, not the start of a calendar day.
func UsageSinceMillis(rangeIdx int, now time.Time) int64 {
	if span := usageWindow(rangeIdx); span > 0 {
		return now.Add(-span).UnixMilli()
	}
	return 0
}

func UndatedUsageNotice(rangeIdx int, undated int64) string {
	if usageWindow(rangeIdx) == 0 || undated <= 0 {
		return ""
	}
	return fmt.Sprintf("另有 %d 条历史 Run 缺少时间戳，未计入此范围。", undated)
}

// UsageFormat keeps cards, totals and per-source rows consistent. Unknown
// evidence is never presented as zero tokens (or as a price estimate).
type UsageFormat struct {
	Metric, Records, Evidence, Breakdown string
}

func (f UsageFormat) Summary() string { return f.Records + " · " + f.Evidence }

func usageMetric(t team.UsageTotals, prefix string) string {
	if t.Known == 0 && t.Unknown > 0 {
		return "用量未知"
	}
	return fmt.Sprintf("%s%d tokens", prefix, t.Tokens)
}

func FormatUsageTotals(t team.UsageTotals) UsageFormat {
	f := UsageFormat{
		Metric: usageMetric(t, ""), Records: fmt.Sprintf("%d 条记录", t.Records),
		Evidence: fmt.Sprintf("已记录 %d 项证据 · 未知 %d 项", t.Known, t.Unknown),
	}
	if t.Known > 0 {
		f.Breakdown = fmt.Sprintf("已记录分项：输入 %d · 输出 %d\n缓存读取 %d · 缓存写入 %d", t.Input, t.Output, t.CacheRead, t.CacheWrite)
	}
	return f
}

type UsageRowFormat struct{ Name, Main, Side string }

func FormatUsageRow(r team.UsageOverviewRow) UsageRowFormat {
	name := r.Name
	if name == "" {
		name = "模型未知"
	}
	source := func(label string, t team.UsageTotals) string {
		return fmt.Sprintf("%s：%s · 未知 %d 项", label, usageMetric(t, "已记录 "), t.Unknown)
	}
	return UsageRowFormat{Name: name, Main: source("主 Run", r.Main), Side: source("侧边问答", r.Side)}
}
