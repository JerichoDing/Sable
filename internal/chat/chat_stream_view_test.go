package chat

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/theme"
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
	if !tt.HasText(thought) || tt.HasText("正在思考…") {
		t.Fatal("visible reasoning should replace the waiting indicator")
	}
	ch.handleEvent(protocol.Event{Type: protocol.EventMessageDelta, Text: "核对结果"})
	tt.Frame()
	if tt.HasText(thought) || !tt.HasText("核对结果") {
		t.Fatal("the automatic disclosure did not give way to the answer")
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
