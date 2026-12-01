package chat

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"sable/internal/protocol"
)

func TestDetailTopicsAndChangesReturnToOrigin(t *testing.T) {
	ch := New("")
	client := &topicTestClient{fakeClient: newFakeClient(), topics: []protocol.SessionTopic{{ID: "one", Name: "讨论", Text: "内容"}}}
	ch.client, ch.sessionID, ch.projectRoot, ch.input = client, "session", t.TempDir(), "保留草稿"
	ch.RestoreDetails()
	tt := ui.NewTester(ch.ViewCompact, 800, 1600)
	tt.Frame()
	if err := tt.Click("查看会话话题"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("关闭话题"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.Focused("查看会话话题") || ch.input != "保留草稿" {
		t.Fatal("closing topics lost detail focus or draft")
	}
	if err := tt.Click("查看工作目录变更"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ch.rightPanel != panelChanges || !ch.changes.fromDetails {
		t.Fatal("changes did not open from details")
	}
	if err := tt.Click("返回会话详情"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !ch.BotDetailsVisible() || !tt.Focused("查看工作目录变更") || ch.input != "保留草稿" {
		t.Fatal("changes did not return to its entry and preserve the draft")
	}
}
