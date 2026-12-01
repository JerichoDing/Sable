package chat

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"sable/internal/protocol"
	"sable/internal/team"
)

func TestBotWelcomeSupportsMessageActions(t *testing.T) {
	h, _, _, client, binding, _ := teamManagerFixture(t)
	ch, err := h.manager.OpenTeam(binding, "main", team.Run{})
	if err != nil {
		t.Fatal(err)
	}
	h.ready(t, ch)
	client.events <- protocol.Event{Type: protocol.EventMessageEnd, SessionID: binding.SessionID, MessageID: "hist-welcome", EntryID: "sable-welcome", Role: "assistant", Text: "你好，我是 Main。", Replay: true}
	h.until(t, func() bool { return len(ch.messages) == 1 && ch.messages[0].done })
	ch.input = "保留草稿"
	tt := ui.NewTester(ch.ViewCompact, 700, 700)
	tt.Frame()
	id := ch.messages[0].id
	if err := tt.Click("引用消息 " + fmt.Sprint(id)); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ch.composer.quote != "你好，我是 Main。" || ch.input != "保留草稿" {
		t.Fatal("quoting welcome lost the draft")
	}
	if err := tt.Click("消息操作 " + fmt.Sprint(id)); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("复制消息链接"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(tt.Clipboard(), "sable-welcome") {
		t.Fatal("welcome link did not carry its stable entry identity")
	}
}
