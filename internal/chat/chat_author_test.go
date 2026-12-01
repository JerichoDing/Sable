package chat

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"sable/internal/team"
	"sable/internal/theme"
)

func TestAssistantHeadingTracksRealBotAndMessageTime(t *testing.T) {
	for _, width := range []int{280, 900} {
		ch := New("")
		ch.team = &teamConversation{binding: team.Context{Name: "Research"}}
		at := time.Date(2026, 11, 1, 9, 42, 0, 0, time.Local)
		m := &message{id: 1, text: "真实回复", at: at}
		tt := ui.NewTester(func(c *ui.Context) {
			ch.pal = theme.PaletteFor(c.Theme())
			ch.messageView(c, m)
		}, width, 300)
		tt.Frame()
		heading, ok := tt.Find("消息作者 1")
		_, timeShown := tt.Find("message-clock-1")
		if !ok || !tt.HasText("Research") || !timeShown {
			t.Fatal("streaming response omitted its Bot identity or timestamp")
		}
		body, ok := tt.Find("assistant-body-1")
		if !ok || heading.Y+heading.H > body.Y || heading.X+heading.W > float32(width)+1 {
			t.Fatalf("heading is not above the response or exceeds its pane: heading=%+v body=%+v", heading, body)
		}
		m.done = true
		ch.team.binding.Name = "更新后的角色名称"
		tt.Frame()
		_, timeShown = tt.Find("message-clock-1")
		if !tt.HasText("更新后的角色名称") || !timeShown {
			t.Fatal("completed response did not update the real Bot identity")
		}
		ch.team.binding.Name = strings.Repeat("很长的角色名称", 20)
		tt.Frame()
		clock, ok := tt.Find("message-clock-1")
		if !ok || clock.X+clock.W > float32(width)+1 {
			t.Fatalf("long Bot name pushed the timestamp outside the pane: %+v", clock)
		}
		m.at = time.Time{}
		tt.Frame()
		if _, ok := tt.Find("message-clock-1"); ok {
			t.Fatal("undated message was given a timestamp")
		}
	}
}

func TestAssistantHeadingAppearsOnceForSplitReply(t *testing.T) {
	ch := New("")
	m := &message{id: 3, text: "first second", done: true}
	tt := ui.NewTester(func(c *ui.Context) {
		ch.pal = theme.PaletteFor(c.Theme())
		ui.Column(c).Children(func() {
			ch.messageRowView(c.Key("first"), transcriptRow{msg: m, chunkIdx: 0, chunkCnt: 2, chunkText: "first"})
			ch.messageRowView(c.Key("second"), transcriptRow{msg: m, chunkIdx: 1, chunkCnt: 2, chunkText: "second"})
		})
	}, 420, 400)
	tt.Frame()
	count := 0
	for _, text := range tt.Texts() {
		if strings.TrimSpace(text) == "Sable" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("split reply showed %d author labels", count)
	}
}
