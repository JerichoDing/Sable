package chat

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"sable/internal/team"
)

func TestTranscriptFindJumpsBetweenVirtualRowsWithoutChangingDraft(t *testing.T) {
	ch := New("")
	ch.input = "unsent"
	ch.sessionID = "local"
	for i := 1; i <= 60; i++ {
		text := fmt.Sprintf("ordinary message %d", i)
		if i == 1 || i == 60 {
			text = "Find ME"
		}
		ch.messages = append(ch.messages, &message{id: i, mine: i%2 == 0, text: text, done: true})
	}
	tt := ui.NewTester(ch.ViewCompact, 420, 580)
	tt.Frame()
	if err := tt.Click("消息输入"); err != nil {
		t.Fatal(err)
	}
	ch.OpenTranscriptFind()
	tt.Frame()
	if !tt.Focused("对话查找词") {
		t.Fatal("find shortcut did not focus the local input")
	}
	tt.Type("find me")
	tt.Frame()
	assertSelected := func(id int) {
		t.Helper()
		if len(ch.find.hits) != 2 || ch.find.selected.msgID != id {
			t.Fatalf("find selected=%v hits=%v", ch.find.selected, ch.find.hits)
		}
		if _, ok := tt.Find("当前查找结果"); !ok {
			t.Fatal("selected match is not visible")
		}
	}
	assertSelected(1)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	assertSelected(60)
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Frame()
	assertSelected(1)
	if err := tt.Click("上一处匹配"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	assertSelected(60)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if ch.find.open || !tt.Focused("消息输入") || ch.input != "unsent" || len(ch.messages) != 60 {
		t.Fatal("closing find did not restore the untouched conversation")
	}
}

func TestTranscriptFindStreamingChunkAndOnlyLoadedText(t *testing.T) {
	ch := New("")
	long := strings.Repeat("ordinary paragraph.\n\n", 650)
	ch.messages = []*message{{id: 1, text: long + "late NEEDLE", thinking: "private thought", tools: []*toolCall{{input: "private args"}}}}
	rows, _ := ch.buildTranscriptRows(ch.messages)
	f := transcriptFind{query: "needle"}
	if !f.update(rows) || len(f.hits) != 1 || f.selected.chunk == 0 {
		t.Fatal("long reply did not resolve to the matching late chunk")
	}
	ch.messages[0].text += " longer"
	rows, _ = ch.buildTranscriptRows(ch.messages)
	if f.update(rows) {
		t.Fatal("streaming stole scroll position")
	}
	f.query = "private"
	if f.update(rows) || len(f.hits) != 0 {
		t.Fatal("hidden reasoning/tool payloads leaked into results")
	}
	ch.messages[0].text += " private"
	rows, _ = ch.buildTranscriptRows(ch.messages)
	if !f.update(rows) || len(f.hits) != 1 {
		t.Fatal("newly arrived text never became searchable")
	}
}

func TestBotLandingOpensOwnedDetailsAndReadOnlyDoesNotInviteInput(t *testing.T) {
	ch := New("")
	ch.sessionID = "bot"
	ch.team = &teamConversation{binding: team.Context{ID: "direct", Bot: "reviewer", Name: "校对", RoleTitle: "审稿", Kind: "direct"}}
	ch.input = "draft"
	tt := ui.NewTester(ch.ViewCompact, 440, 640)
	tt.Frame()
	if err := tt.Click("查看 Bot 资料"); err != nil {
		t.Fatal(err)
	}
	if !ch.BotDetailsVisible() || ch.input != "draft" {
		t.Fatal("landing opened the wrong route or lost draft")
	}
	ch.ClosePanel()
	ch.history.only = true
	tt.Frame()
	if _, ok := tt.Find("查看 Bot 资料"); ok {
		t.Fatal("history reader displayed live Bot landing")
	}
	if _, ok := tt.Find("消息输入"); ok {
		t.Fatal("read-only history mounted an active composer")
	}
}

func TestSwitchChatKeepsDraftAndFindFocusWithTheirOwner(t *testing.T) {
	first, second := New(""), New("")
	current := first
	tt := ui.NewTester(func(c *ui.Context) { current.ViewInShell(c, false) }, 800, 600)
	tt.Frame()
	tt.Type("first draft")
	first.OpenTranscriptFind()
	tt.Frame()
	tt.Type("first query")
	tt.Frame()
	current = second
	tt.Frame()
	if !tt.Focused("消息输入") {
		t.Fatal("new conversation inherited previous focus state")
	}
	tt.Type("second draft")
	tt.Frame()
	current = first
	tt.Frame()
	if !tt.Focused("对话查找词") || first.find.query != "first query" || first.input != "first draft" || second.input != "second draft" {
		t.Fatal("switching conversations shared native input or find state")
	}
}

func TestTurnRailUsesChatColumnNotWindow(t *testing.T) {
	ch := New("")
	ch.messages = []*message{{id: 1, mine: true, text: "first", done: true}, {id: 2, mine: true, text: "second", done: true}}
	width := float32(400)
	tt := ui.NewTester(func(c *ui.Context) { ui.Box(c).Width(width).FillHeight().Children(func() { ch.ViewCompact(c) }) }, 1280, 700)
	tt.Frame()
	tt.Frame()
	if _, ok := tt.Find("消息轮次导航"); ok {
		t.Fatal("rail covered split pane content")
	}
	width = 900
	tt.Frame()
	tt.Frame()
	if _, ok := tt.Find("消息轮次导航"); !ok {
		t.Fatal("widening the pane did not restore turn navigation")
	}
}
