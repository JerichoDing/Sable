package chat

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"sable/internal/protocol"
	"sable/internal/theme"
)

func TestStreamingThinkingVisibility(t *testing.T) {
	ch := New("")
	ch.handleEvent(protocol.Event{Type: protocol.EventMessageStart, Role: "assistant"})
	tt := ui.NewTester(ch.ViewCompact, 420, 580)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true, TextScale: 1})
	const thought = "先核对数据"
	ch.handleEvent(protocol.Event{Type: protocol.EventThinkingDelta, Text: thought})
	tt.Frame()
	if !tt.HasText("正在思考…") || tt.HasText(thought) {
		t.Fatal("hidden reasoning left the active reply blank or exposed its contents")
	}
	ch.SetDisplayPreferences(DisplayPreferences{ShowThinking: true})
	tt.Frame()
	if _, ok := tt.Find("思考过程"); !ok || tt.HasText(thought) {
		t.Fatal("streaming reasoning must start as a closed disclosure")
	}
	ch.handleEvent(protocol.Event{Type: protocol.EventMessageDelta, Text: "核对结果"})
	tt.Frame()
	if tt.HasText(thought) || !tt.HasText("核对结果") {
		t.Fatal("streaming answer changed the closed disclosure")
	}
	if err := tt.Click("思考过程"); err != nil {
		t.Fatal(err)
	}
	ch.handleEvent(protocol.Event{Type: protocol.EventSessionEnd})
	tt.Frame()
	if !tt.HasText(thought) || !tt.HasText("核对结果") {
		t.Fatal("completion lost the manually reopened disclosure or answer")
	}
}

func TestReplyIndicatorDoesNotDriveFramesAfterFirstText(t *testing.T) {
	ch := New("")
	at := time.Unix(1000, 0)
	clockReads := 0
	ch.clock = func() time.Time { clockReads++; return at.Add(time.Second) }
	m := &message{id: 1, at: at, text: "流式正文"}
	ch.messages = []*message{m}
	tt := ui.NewTester(func(c *ui.Context) {
		ch.pal = theme.PaletteFor(c.Theme())
		ch.streamIndicator(c, m)
	}, 320, 80)
	tt.Frame()
	if clockReads != 0 || tt.FramePending() {
		t.Fatal("text-only stream consulted the activity clock or scheduled an animation frame")
	}
	m.text, m.thinking = "", "隐藏的思考"
	tt.Frame()
	if clockReads == 0 || !tt.HasText("正在思考…") {
		t.Fatal("hiding the reasoning also hid the live first-token indicator")
	}
}

func TestStreamingMarkdownSelectionSurvivesCompletion(t *testing.T) {
	for _, style := range []string{"bubble", "flat"} {
		t.Run(style, func(t *testing.T) {
			ch := New("")
			ch.SetMessageStyle(style)
			ch.handleEvent(protocol.Event{Type: protocol.EventMessageStart, Role: "assistant"})
			ch.handleEvent(protocol.Event{Type: protocol.EventMessageDelta, Text: "**已核对**"})
			tt := ui.NewTester(ch.ViewCompact, 420, 580)
			if err := tt.Click("已核对"); err != nil {
				t.Fatal(err)
			}
			tt.Command("selectAll")
			tt.Command("copy")
			if tt.Clipboard() != "已核对" {
				t.Fatalf("streaming selection = %q", tt.Clipboard())
			}
			tt.SetClipboard("")
			ch.handleEvent(protocol.Event{Type: protocol.EventSessionEnd})
			tt.Frame()
			tt.Command("copy")
			if tt.Clipboard() != "已核对" {
				t.Fatalf("selection after completion = %q", tt.Clipboard())
			}
		})
	}
}

// Pi emits a separate assistant message per tool step. Replay and live updates
// must feed the same turn disclosure without hiding intermediate answer bodies.
func TestTurnTraceGroupsReplayAndStreamingSteps(t *testing.T) {
	ch := New("")
	ch.manager = NewManager(nil, nil, nil)
	ch.history.only = true
	ch.SetDisplayPreferences(DisplayPreferences{ShowThinking: true})
	replay := func(ev protocol.Event) {
		ev.Replay = true
		applyHistoryEvent(ch, ev)
	}
	replay(protocol.Event{Type: protocol.EventMessageEnd, Role: "user", Text: "检查网页"})
	replay(protocol.Event{Type: protocol.EventThinkingDelta, Text: "检查导航"})
	replay(protocol.Event{Type: protocol.EventToolStart, ToolName: "browser_open", ToolCallID: "first", ToolInput: "首页"})
	replay(protocol.Event{Type: protocol.EventMessageEnd, Role: "assistant", EntryID: "a"})
	replay(protocol.Event{Type: protocol.EventToolEnd, ToolCallID: "first", ToolResult: "已打开"})
	replay(protocol.Event{Type: protocol.EventThinkingDelta, Text: "读取页面"})
	replay(protocol.Event{Type: protocol.EventToolStart, ToolName: "browser_read", ToolCallID: "second", ToolInput: "标题"})
	replay(protocol.Event{Type: protocol.EventToolEnd, ToolCallID: "second", ToolResult: "未找到标题", ToolIsError: true})
	replay(protocol.Event{Type: protocol.EventMessageEnd, Role: "assistant", EntryID: "b"})
	replay(protocol.Event{Type: protocol.EventMessageEnd, Role: "assistant", Text: "页面已打开"})
	tt := ui.NewTester(ch.ViewCompact, 780, 1000)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	title := "思考过程 · 2 次工具调用"
	tt.Frame()
	if !tt.HasText("页面已打开") || !tt.HasText("1 失败") || tt.HasText("检查导航") || tt.HasText("browser_open") || tt.HasText("1 次工具调用") {
		t.Fatal("collapsed trace exposed steps or hid the answer/failure")
	}
	if len(ch.transcriptRows) != 3 || ch.msgFirstRow[1] != ch.msgFirstRow[2] {
		t.Fatalf("bodyless steps reserved their own rows: %v", ch.msgFirstRow)
	}
	if err := ch.LocateMessage("b"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("链接消息"); !ok || ch.messageLink.scroll {
		t.Fatal("link to folded step did not resolve to its trace")
	}
	click(title)
	for _, label := range []string{"检查导航", "读取页面", "browser_open", "browser_read", "页面已打开"} {
		if !tt.HasText(label) {
			t.Fatalf("missing %s after expanding the turn", label)
		}
	}
	click("browser_read 标题")
	if !tt.HasText("未找到标题") {
		t.Fatal("tool detail missing")
	}
	click(title)
	if tt.HasText("未找到标题") || tt.HasText("读取页面") {
		t.Fatal("closing the turn left detail rows visible")
	}

	ch.history.only = false
	ch.handleEvent(protocol.Event{Type: protocol.EventMessageStart, Role: "assistant"})
	ch.handleEvent(protocol.Event{Type: protocol.EventToolStart, ToolName: "browser_refresh", ToolCallID: "third"})
	tt.Frame()
	if tt.HasText("browser_refresh") || !tt.HasText("1 运行中") {
		t.Fatal("stream reopened folded turn or concealed active tool")
	}
	click("思考过程 · 3 次工具调用")
	ch.handleEvent(protocol.Event{Type: protocol.EventToolEnd, ToolCallID: "third", ToolResult: "刷新成功"})
	ch.handleEvent(protocol.Event{Type: protocol.EventMessageEnd, Role: "assistant", Text: "刷新完成"})
	replay(protocol.Event{Type: protocol.EventMessageEnd, Role: "user", Text: "下一轮"})
	replay(protocol.Event{Type: protocol.EventThinkingDelta, Text: "独立思考"})
	replay(protocol.Event{Type: protocol.EventMessageEnd, Role: "assistant", Text: "下一轮答复"})
	tt.Frame()
	if !tt.HasText("刷新完成") || !tt.HasText("检查导航") || tt.HasText("独立思考") || !tt.HasText("下一轮答复") {
		t.Fatal("a new turn inherited the previous disclosure or closed it")
	}
	click("思考过程")
	if !tt.HasText("独立思考") {
		t.Fatal("second turn cannot expand independently")
	}
	ch.SetDisplayPreferences(DisplayPreferences{HideToolCalls: true})
	tt.Frame()
	if tt.HasText("检查导航") || tt.HasText("browser_open") || tt.HasText("次工具调用") || !tt.HasText("刷新完成") {
		t.Fatal("hidden detail preferences leaked steps or hid a reply body")
	}
	for _, row := range ch.transcriptRows {
		if !row.msg.mine && row.msg.done && row.chunkText == "" {
			t.Fatal("hidden step reserved a blank transcript row")
		}
	}
}
