package chat

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"sable/internal/protocol"
)

func TestChatTurnRailWideVsNarrowAndJump(t *testing.T) {
	ch := New("")
	ch.messages = []*message{
		{id: 1, mine: true, text: "第一轮提问：梳理架构", done: true},
		{id: 2, mine: false, text: "这是第一轮的详细回答。", done: true},
		{id: 3, mine: true, text: "第二轮提问：集成设计亮点", done: true},
		{id: 4, mine: false, text: "这是第二轮的集成总结。", done: true},
	}

	// Narrow chat column hides Turn Rail to preserve reading width.
	narrow := ui.NewTester(func(c *ui.Context) { ch.ViewInShell(c, false) }, 480, 600)
	narrow.Frame()
	if _, ok := narrow.Find("消息轮次导航"); ok {
		t.Fatal("Turn Rail should hide on narrow chat column")
	}

	// Wide chat column renders Turn Rail and exposes turn preview on interaction.
	wide := ui.NewTester(func(c *ui.Context) { ch.ViewInShell(c, false) }, 960, 640)
	wide.Frame()
	if _, ok := wide.Find("消息轮次导航"); !ok {
		t.Fatal("Turn Rail should render on wide chat column with >=2 turns")
	}
	if err := wide.Click("第 2 轮：第二轮提问：集成设计亮点"); err != nil {
		t.Fatalf("click turn 2 mark failed: %v", err)
	}
	wide.Frame()
	if _, ok := wide.Find("轮次预览"); !ok {
		t.Fatal("Turn Rail preview card should show after clicking mark")
	}
}

func TestQueueUpdateBannerAndClearOnAgentEnd(t *testing.T) {
	ch := New("")
	ch.handleEvent(protocol.Event{
		Type:     protocol.EventQueueUpdate,
		Steering: 1,
		FollowUp: 2,
	})
	tt := ui.NewTester(func(c *ui.Context) { ch.ViewInShell(c, false) }, 840, 600)
	tt.Frame()
	if _, ok := tt.Find("排队状态提示"); !ok {
		t.Fatal("expected queue status banner when steering/followUp > 0")
	}
	if !tt.HasText("插队指令 1 条") || !tt.HasText("排队跟进 2 条") {
		t.Fatal("expected exact steering and followUp counts in queue banner")
	}

	ch.handleEvent(protocol.Event{Type: protocol.EventAgentEnd})
	tt.Frame()
	if _, ok := tt.Find("排队状态提示"); ok {
		t.Fatal("queue status banner should clear on EventAgentEnd")
	}
}

func TestToolHumanLabelsDurationAndSlowHint(t *testing.T) {
	now := time.Date(2026, 11, 24, 18, 0, 0, 0, time.UTC)
	ch := New("")
	ch.clock = func() time.Time { return now }
	ch.messages = []*message{
		{id: 1, mine: true, text: "检查代码", done: true},
		{id: 2, mine: false, done: false},
	}

	ch.handleEvent(protocol.Event{
		Type:       protocol.EventToolStart,
		ToolCallID: "tc-1",
		ToolName:   "read_file",
		ToolInput:  `{"path":"internal/app/app.go"}`,
	})
	now = now.Add(2 * time.Second)
	ch.handleEvent(protocol.Event{
		Type:       protocol.EventToolEnd,
		ToolCallID: "tc-1",
		ToolName:   "read_file",
		ToolResult: "ok",
	})
	ch.handleEvent(protocol.Event{
		Type:       protocol.EventToolStart,
		ToolCallID: "tc-2",
		ToolName:   "bash",
		ToolInput:  `{"command":"go test ./..."}`,
	})
	// Advance deterministic clock past slowToolThreshold (45s).
	now = now.Add(50 * time.Second)

	tt := ui.NewTester(func(c *ui.Context) { ch.ViewInShell(c, false) }, 900, 620)
	tt.Frame()

	if err := tt.Click("2 次工具调用"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, want := range []string{"读取文件", "2.0s", "运行命令", "已运行超过 45 秒"} {
		if !tt.HasText(want) {
			t.Fatalf("expected %q in rendered chat tool block", want)
		}
	}
}
