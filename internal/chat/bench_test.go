// R-M0.4 历史渲染预算（详见 docs/handoff/R-M0.4）。保留原50KB、
// 16B步长的分布基准；按 AGENTS.md 不以墙钟时间决定单测成败。
// Tester.Frame 会 settle 1–20 个框架帧，Advance 也可能执行到期工作；
// 以下计时仅是 Frame 调用的墙钟时间。模拟时间推进不等于实际1KB/s。
// Markdown 增量解析不代表 List 长行只布局新增内容，纯 Scroll benchmark
// 的稳态数字不能直接外推到这里。ByWord 与 Smooth follow 已在产品中禁用。
package chat

import (
	"sort"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func newStreamBenchmarkFixture() (*Chat, *ui.Tester, *message) {
	ch := New("")
	tt := ui.NewTester(ch.View, 900, 640)
	ch.messages = append(ch.messages,
		&message{id: 1, mine: true, text: "写一个长回答", done: true}, &message{id: 2})
	return ch, tt, ch.messages[1]
}

// BenchmarkChatStream50K 报数（极端灌入口径，非验收）：256B/步。
func BenchmarkChatStream50K(b *testing.B) {
	_, tt, m := newStreamBenchmarkFixture()
	n := 0
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		n += 256
		if n > len(stressDoc) {
			n = 256
		}
		m.text = stressDoc[:n]
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
}

// BenchmarkChatStream50KRealPace 报数（与验收相同步长）：16B/步。
func BenchmarkChatStream50KRealPace(b *testing.B) {
	_, tt, m := newStreamBenchmarkFixture()
	n := 0
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		n += 16
		if n > len(stressDoc) {
			n = 16
		}
		m.text = stressDoc[:n]
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
}

// BenchmarkChatStreamFrameDistribution retains the full historical workload
// and reports its distribution separately from correctness tests. Tester.Frame
// is a batch of simulated frames, not an individual native display frame.
// Run alone with -run '^$' -bench '^BenchmarkChatStreamFrameDistribution$' -benchtime=1x.
func BenchmarkChatStreamFrameDistribution(b *testing.B) {
	for b.Loop() {
		ch := New("")
		tt := ui.NewTester(ch.View, 900, 640)
		ch.messages = append(ch.messages,
			&message{id: 1, mine: true, text: "写一个长回答", done: true}, &message{id: 2})
		m := ch.messages[1] // assistant 流式占位（markdown.Stream 路径）

		var frames []time.Duration
		for n := 0; n < len(stressDoc); {
			n += 16 // 1KB/s：真实模型流式速率的高位（实测 GLM≈0.1KB/s）
			if n > len(stressDoc) {
				n = len(stressDoc)
			}
			m.text = stressDoc[:n]
			tt.Advance(16 * time.Millisecond)
			start := time.Now()
			tt.Frame()
			frames = append(frames, time.Since(start))
		}
		// 完成态也测（同位置 View 延续 parse state，并非强制全量重解析）。
		m.done = true
		tt.Advance(16 * time.Millisecond)
		start := time.Now()
		tt.Frame()
		completion := time.Since(start)
		frames = append(frames, completion)
		b.ReportMetric(float64(completion.Nanoseconds()), "completion-ns/batch")

		sort.Slice(frames, func(i, j int) bool { return frames[i] < frames[j] })
		p99 := frames[int(float64(len(frames)-1)*0.99)]
		worst := frames[len(frames)-1]
		// p98 只描述样本分布，不等于已识别/剔除了 GC。
		p98 := frames[int(float64(len(frames)-1)*0.98)]
		b.ReportMetric(float64(p98.Nanoseconds()), "p98-ns/batch")
		b.ReportMetric(float64(p99.Nanoseconds()), "p99-ns/batch")
		b.ReportMetric(float64(worst.Nanoseconds()), "worst-ns/batch")
	}
}

// BenchmarkChatStream100KSteadyTail measures per-frame streaming cost once an
// assistant message has already reached ~100KB of rich Markdown (headings,
// fenced Go code blocks, tables, lists) and receives 64B streaming deltas.
func BenchmarkChatStream100KSteadyTail(b *testing.B) {
	_, tt, m := newStreamBenchmarkFixture()
	base := 96 * 1024
	if base >= len(stressDoc100K)-2048 {
		base = len(stressDoc100K) - 4096
	}
	m.text = stressDoc100K[:base]
	tt.Advance(16 * time.Millisecond)
	tt.Frame()

	n := base
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		n += 64
		if n > len(stressDoc100K) {
			n = base + 64
		}
		m.text = stressDoc100K[:n]
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
}

// BenchmarkChatStream100KDistribution streams a 100KB+ rich Markdown reply
// (code blocks + tables + lists) from 0 to completion and reports p98/p99/worst
// and completion-frame timings.
func BenchmarkChatStream100KDistribution(b *testing.B) {
	for b.Loop() {
		_, tt, m := newStreamBenchmarkFixture()
		var frames []time.Duration
		for n := 0; n < len(stressDoc100K); {
			n += 256
			if n > len(stressDoc100K) {
				n = len(stressDoc100K)
			}
			m.text = stressDoc100K[:n]
			tt.Advance(16 * time.Millisecond)
			start := time.Now()
			tt.Frame()
			frames = append(frames, time.Since(start))
		}
		m.done = true
		tt.Advance(16 * time.Millisecond)
		start := time.Now()
		tt.Frame()
		completion := time.Since(start)
		frames = append(frames, completion)
		b.ReportMetric(float64(completion.Nanoseconds()), "completion-ns/batch")

		sort.Slice(frames, func(i, j int) bool { return frames[i] < frames[j] })
		p98 := frames[int(float64(len(frames)-1)*0.98)]
		p99 := frames[int(float64(len(frames)-1)*0.99)]
		worst := frames[len(frames)-1]
		b.ReportMetric(float64(p98.Nanoseconds()), "p98-ns/batch")
		b.ReportMetric(float64(p99.Nanoseconds()), "p99-ns/batch")
		b.ReportMetric(float64(worst.Nanoseconds()), "worst-ns/batch")
	}
}
