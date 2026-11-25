package chat

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/team"
)

func TestMemoryDetailEscapeSuspendsDraftBeforeReturning(t *testing.T) {
	ch := selectorFixture()
	ch.team = &teamConversation{binding: team.Context{Team: "team", Bot: "bot", Name: "Bot", Kind: "direct"}, memory: teamMemoryState{editing: true, loaded: true, layer: "project", name: "topic.md", content: "retained draft"}}
	ch.RestoreDetails()
	ch.openTeamMemory()
	tt := ui.NewTester(ch.ViewCompact, 700, 800)
	tt.Frame()
	if _, ok := tt.Find("返回 Bot 记忆列表"); !ok {
		t.Fatal("memory did not enter the detail container")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !ch.team.memory.list || ch.detailContent == nil || !ch.team.memory.editing {
		t.Fatal("Escape discarded the draft or skipped memory list")
	}
	if err := tt.Click("继续编辑 Bot 记忆"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ch.team.memory.list || ch.team.memory.content != "retained draft" {
		t.Fatal("resume lost memory draft")
	}
	ch.team.memory.discard = true
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if ch.team.memory.discard || ch.team.memory.list {
		t.Fatal("confirmation Escape skipped the editor")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !ch.BotDetailsVisible() || ch.team.memory.open || ch.team.memory.content != "retained draft" {
		t.Fatal("second level did not return to details with draft intact")
	}
}
