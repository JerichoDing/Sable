package chat

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"sable/internal/orchestration/queue"
	"sable/internal/protocol"
	"sable/internal/team"
)

type heldModelSwitchClient struct {
	*managerClient
	requests chan protocol.SetSessionModelRequest
	results  chan error
}

func TestModelSelectorIsUnavailableWhileDeletingSession(t *testing.T) {
	ch := selectorFixture()
	tt := ui.NewTester(ch.ViewCompact, 420, 580)
	tt.Frame()
	clickModel(t, tt, "模型 Shared model")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	ch.deleting = true
	tt.Frame()
	info, ok := tt.Access("模型 Shared model")
	if !ok || !info.Disabled {
		t.Fatalf("model selector is not disabled during deletion: %+v", info)
	}
	if err := tt.Click("模型 Shared model"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ch.modelSelector.open {
		t.Fatal("model menu opened during session deletion")
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if ch.modelSelector.open {
		t.Fatal("keyboard opened model menu during session deletion")
	}
	ch.deleting = false
	tt.Frame()
	clickModel(t, tt, "模型 Shared model")
	ch.deleting = true
	tt.Frame()
	if ch.modelSelector.open {
		t.Fatal("deletion left an already open model menu active")
	}
}

func TestModelSwitchIsUnavailableWithQueuedMessages(t *testing.T) {
	ch := selectorFixture()
	ch.sessionID = "session"
	ch.client = newFakeClient()
	ch.Queue = queue.NewCoordinator(queue.Options{})
	defer ch.Queue.Close()
	if _, _, err := ch.Queue.Enqueue("session", queue.QueuedMessage{Text: "待处理"}); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(ch.ViewCompact, 420, 580)
	tt.Frame()
	info, ok := tt.Access("模型 Shared model")
	if !ok || !info.Disabled || info.Description != "请先处理排队消息，再切换模型" {
		t.Fatalf("queue guard not exposed: %+v", info)
	}
	ch.switchModel("beta/shared")
	if ch.model != "alpha/shared" {
		t.Fatal("changed model with queued work")
	}
}

func TestBotModelSelectorChangesOnlyCurrentConversation(t *testing.T) {
	h, _, _, client, binding, otherBinding := teamManagerFixture(t)
	ch, err := h.manager.OpenTeam(binding, "main", team.Run{})
	if err != nil {
		t.Fatal(err)
	}
	other, err := h.manager.OpenTeam(otherBinding, "worker", team.Run{})
	if err != nil {
		t.Fatal(err)
	}
	h.ready(t, ch)
	h.ready(t, other)
	ch.SetModels([]protocol.ModelInfo{{ID: "test/model", Name: "Old", Provider: "Test"}, {ID: "new/model", Name: "New", Provider: "New provider"}})
	ch.input = "保留草稿"
	tt := ui.NewTester(ch.ViewCompact, 420, 580)
	tt.Frame()
	if err := tt.Click("模型 Old"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("搜索模型"); err != nil {
		t.Fatal(err)
	}
	tt.Type("new provider")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	h.until(t, func() bool { return !ch.modelChanging && ch.sessionModel == "new/model" })
	if ch.input != "保留草稿" || other.sessionModel == "new/model" {
		t.Fatal("selection changed another conversation or its draft")
	}
	client.fakeClient.mu.Lock()
	defer client.fakeClient.mu.Unlock()
	if len(client.fakeClient.modelReqs) == 0 {
		t.Fatal("no scoped model request")
	}
	req := client.fakeClient.modelReqs[len(client.fakeClient.modelReqs)-1]
	if req.Scope == nil || req.Scope.ContextID != binding.ID || req.ProjectRoot != binding.ProjectRoot {
		t.Fatalf("wrong model selection scope: %+v", req)
	}
}

type reconnectedModelClient struct {
	*managerClient
	requests chan protocol.SessionRequest
}

func (c *reconnectedModelClient) CreateSession(_ context.Context, req protocol.SessionRequest) (protocol.SessionResponse, error) {
	c.requests <- req
	count := 0
	return protocol.SessionResponse{SessionID: req.SessionID, ResolvedModel: "two/new", ReplayEvents: &count}, nil
}

func (c *heldModelSwitchClient) SetSessionModel(_ context.Context, req protocol.SetSessionModelRequest) (protocol.SetSessionModelResponse, error) {
	c.requests <- req
	if err := <-c.results; err != nil {
		return protocol.SetSessionModelResponse{}, err
	}
	return protocol.SetSessionModelResponse{SessionID: req.SessionID, ResolvedModel: req.Model, TextOnlyModel: true, ModelControls: &protocol.ModelControls{ThinkingLevel: "low", ThinkingLevels: []string{"off", "low"}}}, nil
}

func TestModelSwitchReconnectUsesPersistedModelAndIgnoresLateResult(t *testing.T) {
	h := managerFixture(t)
	old := &heldModelSwitchClient{managerClient: h.client, requests: make(chan protocol.SetSessionModelRequest, 1), results: make(chan error, 1)}
	defer old.Close()
	h.manager.UseClient(old)
	ch := h.manager.Open(t.TempDir(), "session", nil)
	h.ready(t, ch)
	ch.model, ch.sessionModel, ch.input = "one/old", "one/old", "保留草稿"
	ch.switchModel("two/new")
	<-old.requests
	newClient := &reconnectedModelClient{managerClient: newManagerClient(), requests: make(chan protocol.SessionRequest, 1)}
	h.manager.UseClient(newClient)
	h.ready(t, ch)
	req := <-newClient.requests
	if req.Model != "" || ch.sessionModel != "two/new" || ch.model != "two/new" || ch.input != "保留草稿" {
		t.Fatalf("reconnect did not load saved model: %+v", req)
	}
	h.until(t, func() bool { return h.manager.refreshing[ch.projectRoot] == 0 })
	for len(h.ui) > 0 {
		(<-h.ui)()
	}
	old.results <- errors.New("old connection failed")
	select {
	case fn := <-h.ui:
		fn()
	case <-time.After(5 * time.Second):
		t.Fatal("late switch result was not dispatched")
	}
	if ch.model != "two/new" || ch.composer.notice != "" {
		t.Fatal("late old result changed the new session")
	}
}

func TestModelSwitchWaitsAndPreservesDraftOnFailure(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "failure"}[fail], func(t *testing.T) {
			h := managerFixture(t)
			client := &heldModelSwitchClient{managerClient: h.client, requests: make(chan protocol.SetSessionModelRequest, 1), results: make(chan error, 1)}
			h.manager.UseClient(client)
			ch := h.manager.Open(t.TempDir(), "session", nil)
			h.ready(t, ch)
			h.manager.Show(ch)
			ch.model, ch.sessionModel = "one/old", "one/old"
			ch.SetModels([]protocol.ModelInfo{{ID: "one/old", Name: "Old", Provider: "One"}, {ID: "two/new", Name: "New", Provider: "Two"}})
			ch.input = "保留草稿"
			ch.messages = []*message{{id: 1, text: "历史回答", done: true, model: "one/old"}}
			tt := ui.NewTester(ch.ViewCompact, 420, 580)
			tt.Frame()
			if err := tt.Click("模型 Old"); err != nil {
				t.Fatal(err)
			}
			if err := tt.Click("选择模型 two/new"); err != nil {
				t.Fatal(err)
			}
			req := <-client.requests
			if req.SessionID != "session" || req.Model != "two/new" {
				t.Fatalf("request: %+v", req)
			}
			tt.Frame()
			if !ch.modelChanging || ch.canSend() || !tt.HasText("正在切换模型…") || ch.sessionModel != "one/old" {
				t.Fatal("pending switch exposed an unconfirmed model")
			}
			if err := tt.Click("消息输入"); err != nil {
				t.Fatal(err)
			}
			tt.Type("继续")
			if fail {
				client.results <- errors.New("服务不可用")
			} else {
				client.results <- nil
			}
			h.until(t, func() bool { return !ch.modelChanging })
			tt.Frame()
			if ch.input != "保留草稿继续" || len(ch.messages) != 1 || ch.messages[0].text != "历史回答" || !tt.Focused("消息输入") {
				t.Fatal("switch changed draft, history, or later focus")
			}
			if fail {
				if ch.sessionModel != "one/old" || !tt.HasText("切换模型失败：服务不可用") {
					t.Fatal("failure did not retain and report the old model")
				}
			} else if ch.sessionModel != "two/new" || ch.model != "two/new" || !ch.textOnlyModel || ch.thinkingLevel != "low" {
				t.Fatal("successful result did not update current capabilities")
			}
		})
	}
}
