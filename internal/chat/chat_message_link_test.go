package chat

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"sable/internal/appenv"
	"sable/internal/messagelink"
	"sable/internal/protocol"
	"sable/internal/team"
)

type locatorHistoryClient struct{ *historyTestClient }

func (c *locatorHistoryClient) ReadSession(_ context.Context, req protocol.ReadSessionRequest) (protocol.ReadSessionResponse, error) {
	if req.Offset == 0 {
		return protocol.ReadSessionResponse{Events: []protocol.Event{{Type: protocol.EventMessageEnd, Role: "user", Text: "first", EntryID: "first", Replay: true}}, NextOffset: 1, Revision: "revision", Total: 2}, nil
	}
	return protocol.ReadSessionResponse{Events: []protocol.Event{{Type: protocol.EventMessageEnd, Role: "assistant", Text: "second", EntryID: "target", Replay: true}}, NextOffset: -1, Revision: "revision", Total: 2}, nil
}

func TestLocateMessageLoadsHistoryWithoutStartingAgent(t *testing.T) {
	h := managerFixture(t)
	c := &locatorHistoryClient{historyTestClient: &historyTestClient{managerClient: h.client}}
	h.manager.UseClient(c)
	ch := h.manager.Inspect(t.TempDir(), "stored")
	ch.input = "未发送草稿"
	h.manager.Show(ch)
	if err := ch.LocateMessage("target"); err != nil {
		t.Fatal(err)
	}
	h.until(t, func() bool { return !ch.messageLink.waiting })
	if !ch.history.only || ch.runActive || ch.input != "未发送草稿" || c.creates != 0 || ch.messageLink.selected != "target" {
		t.Fatal("locating changed the session, draft or target")
	}
	tt := ui.NewTester(ch.ViewCompact, 700, 700)
	tt.Frame()
	if _, ok := tt.Find("链接消息"); !ok {
		t.Fatal("target message was not highlighted")
	}
}

func TestLocateMissingMessageKeepsCurrentTranscript(t *testing.T) {
	h := managerFixture(t)
	c := &locatorHistoryClient{historyTestClient: &historyTestClient{managerClient: h.client}}
	h.manager.UseClient(c)
	ch := h.manager.Inspect(t.TempDir(), "stored")
	h.manager.Show(ch)
	if err := ch.LocateMessage("missing"); err != nil {
		t.Fatal(err)
	}
	h.until(t, func() bool { return !ch.messageLink.waiting })
	if !ch.history.only || len(ch.messages) != 2 || ch.messageLink.selected != "" {
		t.Fatal("missing target corrupted history")
	}
	if err := ch.LocateMessage(""); err == nil {
		t.Fatal("empty target accepted")
	}
}

func TestMessageLinkSelectionDoesNotCrossSessions(t *testing.T) {
	ch := New("")
	ch.sessionID, ch.projectRoot = "one", t.TempDir()
	ch.messages = []*message{{id: 1, entryID: "same-entry", text: "first", done: true}}
	if err := ch.LocateMessage("same-entry"); err != nil {
		t.Fatal(err)
	}
	ch.sessionID = "two"
	ch.messages = []*message{{id: 2, entryID: "same-entry", text: "second", done: true}}
	tt := ui.NewTester(ch.ViewCompact, 700, 700)
	tt.Frame()
	if _, ok := tt.Find("链接消息"); ok || ch.messageLink.selected != "" {
		t.Fatal("old link selection crossed session boundary")
	}
}

func TestCopyMessageLinkContainsOnlyAuthorizedLocation(t *testing.T) {
	for _, scoped := range []bool{false, true} {
		ch := New("")
		ch.sessionID, ch.projectRoot = "session", t.TempDir()
		ch.messages = []*message{{id: 1, entryID: "entry", text: "secret message", done: true}}
		if scoped {
			ch.team = &teamConversation{binding: team.Context{Team: "team", ID: "context", Bot: "bot"}, actor: "bot"}
		}
		tt := ui.NewTester(ch.ViewCompact, 700, 700)
		tt.Frame()
		if err := tt.Click("消息操作 1"); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click("复制消息链接"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		loc, err := messagelink.Parse(appenv.Test, tt.Clipboard())
		if err != nil || loc.ProjectRoot != ch.projectRoot || loc.SessionID != "session" || loc.EntryID != "entry" {
			t.Fatalf("copied invalid link: %+v %v", loc, err)
		}
		if scoped && (loc.TeamID != "team" || loc.ContextID != "context") {
			t.Fatal("copied link lost scope")
		}
		if strings.Contains(tt.Clipboard(), "secret") || !tt.Focused("消息操作 1") {
			t.Fatal("link exposed message text or lost focus")
		}
	}
}

func TestMessageLinkCopyDisabledWhenSystemRegistrationFails(t *testing.T) {
	ch := New("")
	ch.sessionID, ch.projectRoot = "session", t.TempDir()
	ch.messages = []*message{{id: 1, entryID: "entry", text: "message", done: true}}
	ch.CanCopyMessageLink = func() bool { return false }
	tt := ui.NewTester(ch.ViewCompact, 700, 700)
	tt.SetClipboard("original")
	tt.Frame()
	if err := tt.Click("消息操作 1"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	_ = tt.Click("复制消息链接")
	tt.Frame()
	if tt.Clipboard() != "original" {
		t.Fatal("copied a link while system registration was unavailable")
	}
}
