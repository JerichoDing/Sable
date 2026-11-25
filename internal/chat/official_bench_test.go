package chat

// 对照组：官方 ui/markdown 基准口径（50KB llm.md、16B/帧、AtOnce、
// ui.Scroll 容器），用于隔离「框架基线」与「Chat 视图实现」的开销。

import (
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

func llm(b *testing.B) string {
	data, err := os.ReadFile("testdata/llm.md")
	if err != nil {
		b.Fatal(err)
	}
	return string(data)
}

func BenchmarkOfficialViewStream(b *testing.B) {
	src := llm(b)
	o := &markdown.Options{Reveal: &markdown.Reveal{Unit: markdown.AtOnce}}
	n := 0
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Scroll(c).Fill().Children(func() { markdown.Stream(c, src[:n], o) })
	}, 800, 1000)
	b.ReportAllocs()
	for b.Loop() {
		n += 16
		if n > len(src) {
			n = 16
		}
		tt.Frame()
	}
}

// ByWord reveal 单独对照。
func BenchmarkOfficialStreamByWord(b *testing.B) {
	src := llm(b)
	o := &markdown.Options{Reveal: &markdown.Reveal{Unit: markdown.ByWord}}
	n := 0
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Scroll(c).Fill().Children(func() { markdown.Stream(c, src[:n], o) })
	}, 800, 1000)
	b.ReportAllocs()
	for b.Loop() {
		n += 256
		if n > len(src) {
			n = 256
		}
		tt.Frame()
	}
}

// List 容器对照（同 Chat 结构，无跟随动画）。
func BenchmarkOfficialStreamInList(b *testing.B) {
	src := llm(b)
	o := &markdown.Options{Reveal: &markdown.Reveal{Unit: markdown.ByWord}}
	n := 0
	var list ui.ListState
	type msg struct {
		id   int
		text string
	}
	m := &msg{id: 1}
	list.Key = func(i int) any { return i }
	list.FollowEnd = true
	tt := ui.NewTester(func(c *ui.Context) {
		list.Key = func(i int) any { return m.id }
		ui.List(c, &list, 1, func(i int) {
			markdown.Stream(c, m.text, o)
		}).Grow(1).Padding(16, 20).Justify(ui.End)
	}, 900, 640)
	b.ReportAllocs()
	for b.Loop() {
		n += 256
		if n > len(src) {
			n = 256
		}
		m.text = src[:n]
		tt.Frame()
	}
}

// 完整复刻 Chat 条件：List + FollowEnd + Smooth + Advance 时间推进。
func BenchmarkChatConditionReplica(b *testing.B) {
	src := llm(b)
	o := &markdown.Options{Reveal: &markdown.Reveal{Unit: markdown.ByWord}}
	n := 0
	var list ui.ListState
	type msg struct {
		id   int
		text string
	}
	m := &msg{id: 1}
	tt := ui.NewTester(func(c *ui.Context) {
		list.Key = func(i int) any { return m.id }
		list.FollowEnd = true
		list.FollowAnimation = &ui.Smooth
		ui.List(c, &list, 1, func(i int) {
			markdown.Stream(c, m.text, o)
		}).Grow(1).Padding(16, 20).Justify(ui.End)
	}, 900, 640)
	b.ReportAllocs()
	for b.Loop() {
		n += 256
		if n > len(src) {
			n = 256
		}
		m.text = src[:n]
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
}

// stressDoc 内容对照（无 List）：隔离文档内容差异。
func BenchmarkStressDocScroll(b *testing.B) {
	o := &markdown.Options{Reveal: &markdown.Reveal{Unit: markdown.ByWord}}
	n := 0
	text := ""
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Scroll(c).Fill().Children(func() { markdown.Stream(c, text, o) })
	}, 800, 1000)
	b.ReportAllocs()
	for b.Loop() {
		n += 256
		if n > len(stressDoc) {
			n = 256
		}
		text = stressDoc[:n]
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
}

func BenchmarkLlmScrollWithAdvance(b *testing.B) {
	src := llm(b)
	o := &markdown.Options{Reveal: &markdown.Reveal{Unit: markdown.ByWord}}
	n := 0
	text := ""
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Scroll(c).Fill().Children(func() { markdown.Stream(c, text, o) })
	}, 800, 1000)
	b.ReportAllocs()
	for b.Loop() {
		n += 256
		if n > len(src) {
			n = 256
		}
		text = src[:n]
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
}

func BenchmarkStressDocScrollNoAdvance(b *testing.B) {
	o := &markdown.Options{Reveal: &markdown.Reveal{Unit: markdown.ByWord}}
	n := 0
	text := ""
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Scroll(c).Fill().Children(func() { markdown.Stream(c, text, o) })
	}, 800, 1000)
	b.ReportAllocs()
	for b.Loop() {
		n += 256
		if n > len(stressDoc) {
			n = 256
		}
		text = stressDoc[:n]
		tt.Frame()
	}
}

// 真实流速口径：16B/帧（官方基准步长）+ Advance + stressDoc。
func BenchmarkRealPaceStressDoc(b *testing.B) {
	o := &markdown.Options{Reveal: &markdown.Reveal{Unit: markdown.ByWord}}
	n := 0
	text := ""
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Scroll(c).Fill().Children(func() { markdown.Stream(c, text, o) })
	}, 800, 1000)
	b.ReportAllocs()
	for b.Loop() {
		n += 16
		if n > len(stressDoc) {
			n = 16
		}
		text = stressDoc[:n]
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
}

// 官方稳态基准：50KB 完整显示，每帧无变化。
func BenchmarkOfficialViewSteady(b *testing.B) {
	src := llm(b)
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Scroll(c).Fill().Children(func() { markdown.View(c, src, nil) })
	}, 800, 1000)
	b.ReportAllocs()
	for b.Loop() {
		tt.Frame()
	}
}
