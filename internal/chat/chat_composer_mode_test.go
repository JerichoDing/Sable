package chat

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"
	"sable/internal/orchestration/queue"
	"sable/internal/protocol"
	"sable/internal/team"
)

type modeFixtureClient struct {
	*managerClient
	requests chan protocol.SessionRequest
}

func TestModeCannotChangeWhileSessionIsDeleting(t *testing.T) {
	ch := New("")
	ch.sessionID, ch.input = "session", "保留草稿"
	tt := ui.NewTester(ch.ViewCompact, 420, 580)
	tt.Frame()
	if err := tt.Click("模式 自动"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !ch.composer.modeOpen {
		t.Fatal("mode menu did not open")
	}
	ch.deleting = true
	tt.Frame()
	if info, ok := tt.Access("模式 自动"); !ok || !info.Disabled || ch.composer.modeOpen {
		t.Fatal("deletion did not disable and close mode menu")
	}
	ch.togglePlan()
	if ch.planMode || ch.sessionID != "session" || ch.input != "保留草稿" {
		t.Fatal("mode changed the deleting session or its draft")
	}
}

func TestBotModeCannotChangeWhileMessagesAreQueued(t *testing.T) {
	h, _, _, _, binding, _ := teamManagerFixture(t)
	ch, err := h.manager.OpenTeam(binding, "main", team.Run{})
	if err != nil {
		t.Fatal(err)
	}
	h.ready(t, ch)
	ch.Queue = queue.NewCoordinator(queue.Options{})
	defer ch.Queue.Close()
	if _, _, err := ch.Queue.Enqueue(ch.sessionID, queue.QueuedMessage{Text: "待发送"}); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(ch.ViewCompact, 420, 580)
	tt.Frame()
	if info, ok := tt.Access("模式 自动"); !ok || !info.Disabled {
		t.Fatal("mode should be unavailable while a queued message awaits dispatch")
	}
	ch.togglePlan()
	if ch.planMode {
		t.Fatal("queued message could silently change execution mode")
	}
}

func (c *modeFixtureClient) CreateSession(ctx context.Context, req protocol.SessionRequest) (protocol.SessionResponse, error) {
	c.requests <- req
	return c.managerClient.CreateSession(ctx, req)
}

func TestComposerModeKeepsConversationAndDraft(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(map[bool]string{false: "light", true: "dark"}[dark], func(t *testing.T) {
			h := managerFixture(t)
			client := &modeFixtureClient{h.client, make(chan protocol.SessionRequest, 4)}
			h.manager.UseClient(client)
			ch := h.manager.Open(t.TempDir(), "conversation", nil)
			h.ready(t, ch)
			<-client.requests
			ch.messages = []*message{{id: 1, text: "先前答复", done: true}}
			ch.input, ch.composer.quote = "草稿", "引用内容"
			tt := ui.NewTester(ch.ViewCompact, 420, 580)
			tt.SetDark(dark)
			tt.Frame()
			if err := tt.Click("模式 自动"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if ch.composer.modeOpen || !tt.Focused("模式 自动") {
				t.Fatal("Escape did not restore mode focus")
			}
			if err := tt.Click("模式 自动"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !tt.Focused("选择自动") {
				t.Fatal("mode menu did not focus the current option")
			}
			option, ok := tt.Access("选择计划模式")
			if !ok || option.Description != "只读模式" || !tt.HasText("计划模式（只读）") {
				t.Fatal("mode menu did not explain that plan mode is read-only")
			}
			tt.Key(0, ui.KeyDown)
			tt.Frame()
			tt.Key(0, ui.KeyDown)
			tt.Frame()
			if !tt.Focused("选择计划模式") {
				t.Fatal("arrow key did not focus the other mode")
			}
			tt.Key(0, ui.KeyEnter)
			h.until(t, func() bool { return ch.ready != nil && ch.ready.closed && !ch.preparing })
			req := <-client.requests
			if !req.ReadOnly || req.SessionID != "conversation" || !req.ReuseLive {
				t.Fatalf("reconfiguration: %+v", req)
			}
			if ch.input != "草稿" || ch.composer.quote != "引用内容" || len(ch.messages) != 1 || ch.sessionID != "conversation" {
				t.Fatal("mode switch changed the conversation or draft")
			}
			tt.Frame()
			if err := tt.Click("模式 计划模式"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if err := tt.Click("选择自动"); err != nil {
				t.Fatal(err)
			}
			h.until(t, func() bool { return ch.ready != nil && ch.ready.closed && !ch.preparing })
			req = <-client.requests
			if req.ReadOnly || req.SessionID != "conversation" {
				t.Fatalf("automatic reconfiguration: %+v", req)
			}
		})
	}
}

func TestBotComposerModeAppliesToNextRun(t *testing.T) {
	h, _, _, client, binding, _ := teamManagerFixture(t)
	ch, err := h.manager.OpenTeam(binding, "main", team.Run{})
	if err != nil {
		t.Fatal(err)
	}
	h.ready(t, ch)
	<-client.requests
	ch.input = "保留草稿"
	tt := ui.NewTester(ch.ViewCompact, 420, 580)
	tt.Frame()
	if err := tt.Click("模式 自动"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("选择计划模式"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !ch.planMode || ch.input != "保留草稿" {
		t.Fatal("mode selection lost the draft")
	}
	if err := tt.Click("发送"); err != nil {
		t.Fatal(err)
	}
	req := <-client.requests
	if !req.ReadOnly || req.SessionID != binding.SessionID {
		t.Fatalf("Bot run did not receive plan mode: %+v", req)
	}
	prompt := h.prompt(t)
	client.events <- protocol.Event{Type: protocol.EventSessionEnd, SessionID: binding.SessionID, RunID: prompt.RunID, Outcome: "succeeded"}
	h.until(t, func() bool { return !ch.runActive })
	tt.Frame()
	if err := tt.Click("模式 计划模式"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("选择自动"); err != nil {
		t.Fatal(err)
	}
	ch.input = "下一条"
	tt.Frame()
	if err := tt.Click("发送"); err != nil {
		t.Fatal(err)
	}
	req = <-client.requests
	if req.ReadOnly || req.SessionID != binding.SessionID {
		t.Fatalf("automatic mode did not restore the Bot toolchain: %+v", req)
	}
}

func TestComposerFullAccessSwitchKeepsDraft(t *testing.T) {
	h := managerFixture(t)
	client := &modeFixtureClient{h.client, make(chan protocol.SessionRequest, 4)}
	h.manager.UseClient(client)
	ch := h.manager.Open(t.TempDir(), "conversation", nil)
	h.ready(t, ch)
	<-client.requests
	ch.input = "草稿"
	tt := ui.NewTester(ch.ViewCompact, 420, 580)
	tt.Frame()
	if err := tt.Click("模式 自动"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("选择完全访问"); err != nil {
		t.Fatal(err)
	}
	h.until(t, func() bool { return ch.ready != nil && ch.ready.closed && !ch.preparing })
	req := <-client.requests
	if !req.FullAccess || req.ReadOnly || req.SessionID != "conversation" || ch.input != "草稿" {
		t.Fatalf("full access: request=%+v draft=%q", req, ch.input)
	}
	tt.Frame()
	if err := tt.Click("模式 完全访问"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("选择计划模式"); err != nil {
		t.Fatal(err)
	}
	h.until(t, func() bool { return ch.ready != nil && ch.ready.closed && !ch.preparing })
	req = <-client.requests
	if req.FullAccess || !req.ReadOnly {
		t.Fatalf("plan mode: %+v", req)
	}
}

func TestBotFullAccessAppliesToNextRun(t *testing.T) {
	h, _, _, client, binding, _ := teamManagerFixture(t)
	ch, err := h.manager.OpenTeam(binding, "main", team.Run{})
	if err != nil {
		t.Fatal(err)
	}
	h.ready(t, ch)
	<-client.requests
	ch.input = "请求"
	tt := ui.NewTester(ch.ViewCompact, 420, 580)
	tt.Frame()
	if err := tt.Click("模式 自动"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("选择完全访问"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("发送"); err != nil {
		t.Fatal(err)
	}
	req := <-client.requests
	if !req.FullAccess || req.ReadOnly || req.SessionID != binding.SessionID {
		t.Fatalf("Bot full access: %+v", req)
	}
}
