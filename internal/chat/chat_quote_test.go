package chat

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"sable/internal/protocol"
)

func TestQuoteMessagePreservesDraftAndSurvivesSend(t *testing.T) {
	ch := New("")
	f := &imagePromptClient{newFakeClient(), make(chan protocol.PromptRequest, 1)}
	ch.client, ch.sessionID = f, "s"
	ch.messages = []*message{{id: 1, text: "原始回答", done: true}}
	ch.input = "已有草稿"
	tt := ui.NewTester(ch.ViewCompact, 420, 580)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if err := tt.Click("引用消息 1"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ch.input != "已有草稿" || ch.composer.quote != "原始回答" {
		t.Fatalf("draft=%q quote=%q", ch.input, ch.composer.quote)
	}
	if err := tt.Click("移除引用消息"); err != nil {
		t.Fatal(err)
	}
	if ch.composer.quote != "" || ch.input != "已有草稿" {
		t.Fatal("removing quote changed the draft")
	}
	tt.Frame()
	if err := tt.Click("引用消息 1"); err != nil {
		t.Fatal(err)
	}
	ch.send()
	select {
	case req := <-f.requests:
		if req.Text != "已有草稿" || req.Quote != "原始回答" {
			t.Fatalf("request: %+v", req)
		}
		ch.onMessageEnd(protocol.Event{Role: "user", Text: req.Text, Quote: req.Quote})
		users := 0
		for _, m := range ch.messages {
			if m.mine {
				users++
			}
		}
		if users != 1 || ch.lastUser().quote != req.Quote {
			t.Fatal("quoted echo duplicated the message or lost its quote")
		}
	case <-time.After(time.Second):
		t.Fatal("no prompt")
	}
	if ch.composer.quote != "" {
		t.Fatal("submitted quote remains in composer")
	}
	recovered := New("")
	recovered.onMessageEnd(protocol.Event{Role: "user", Text: "已有草稿", Quote: "原始回答"})
	if recovered.lastUser().quote != "原始回答" {
		t.Fatal("replay lost quote")
	}
}
