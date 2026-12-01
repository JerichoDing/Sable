package chat

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"sable/internal/protocol"
	"sable/internal/theme"
)

type messageDeleteTestClient struct {
	*fakeClient
	calls []protocol.DeleteSessionMessageRequest
	err   error
}

type delayedMessageDeleteClient struct {
	*managerClient
	started chan struct{}
	release chan struct{}
	err     error
}

func (f *delayedMessageDeleteClient) DeleteSessionMessage(ctx context.Context, _ protocol.DeleteSessionMessageRequest) error {
	close(f.started)
	select {
	case <-f.release:
		return f.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestMessageDeleteFailureRemainsVisibleAfterNavigation(t *testing.T) {
	h := managerFixture(t)
	client := &delayedMessageDeleteClient{managerClient: h.client, started: make(chan struct{}), release: make(chan struct{}), err: errors.New("写入失败")}
	h.manager.UseClient(client)
	ch := h.manager.Open(t.TempDir(), "session", nil)
	h.ready(t, ch)
	ch.messages = []*message{{id: 1, entryID: "entry-one", text: "原文", done: true}}
	var reported error
	ch.OnActionError = func(err error) { reported = err }
	tt := ui.NewTester(ch.ViewCompact, 700, 700)
	tt.Frame()
	for _, label := range []string{"消息操作 1", "删除消息", "确认删除消息"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	<-client.started
	ch.mu.Lock()
	ch.sessionID = "another-session"
	ch.mu.Unlock()
	close(client.release)
	h.until(t, func() bool { return !ch.messageDeleteBusy })
	if reported == nil || !strings.Contains(reported.Error(), "写入失败") || ch.connErr != "" || len(ch.messages) != 1 {
		t.Fatalf("failure was lost or misreported: %v, connection=%q", reported, ch.connErr)
	}
}

func TestMessageDeleteCompletionDoesNotStealFocusAfterEscape(t *testing.T) {
	h := managerFixture(t)
	client := &delayedMessageDeleteClient{managerClient: h.client, started: make(chan struct{}), release: make(chan struct{})}
	h.manager.UseClient(client)
	ch := h.manager.Open(t.TempDir(), "session", nil)
	h.ready(t, ch)
	ch.messages = []*message{{id: 1, entryID: "entry-one", text: "消息", done: true}}
	ch.input = "保留草稿"
	tt := ui.NewTester(ch.ViewCompact, 700, 700)
	tt.Frame()
	for _, label := range []string{"消息操作 1", "删除消息", "确认删除消息"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	<-client.started
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if ch.messageMenu.open || !tt.Focused("消息操作 1") {
		t.Fatal("Escape did not dismiss the pending confirmation")
	}
	if err := tt.Click("模式 自动"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.Focused("选择自动") {
		t.Fatal("mode menu did not receive focus")
	}
	close(client.release)
	h.until(t, func() bool { return !ch.messageDeleteBusy })
	tt.Frame()
	if len(ch.messages) != 0 || ch.input != "保留草稿" || !tt.Focused("选择自动") || !ch.composer.modeOpen {
		t.Fatal("late deletion lost draft or stole focus from the new menu")
	}
}

func TestMessageDeleteCompletionDoesNotRefocusHiddenConversation(t *testing.T) {
	h := managerFixture(t)
	client := &delayedMessageDeleteClient{managerClient: h.client, started: make(chan struct{}), release: make(chan struct{})}
	h.manager.UseClient(client)
	root := t.TempDir()
	origin, other := h.manager.Open(root, "origin", nil), h.manager.Open(root, "other", nil)
	h.ready(t, origin)
	h.ready(t, other)
	origin.messages = []*message{{id: 1, entryID: "entry-one", text: "消息", done: true}}
	origin.input, other.input = "原草稿", "另一份草稿"
	selected := origin
	h.manager.Show(origin)
	tt := ui.NewTester(func(c *ui.Context) { selected.ViewCompact(c) }, 700, 700)
	tt.Frame()
	for _, label := range []string{"消息操作 1", "删除消息", "确认删除消息"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	<-client.started
	selected = other
	h.manager.Show(other)
	tt.Frame()
	if err := tt.Click("模式 自动"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	close(client.release)
	h.until(t, func() bool { return !origin.messageDeleteBusy })
	tt.Frame()
	if len(origin.messages) != 0 || origin.input != "原草稿" || other.input != "另一份草稿" {
		t.Fatal("late deletion changed the wrong conversation or discarded a draft")
	}
	if origin.messageMenu.open || origin.composerRefocus || origin.history.refocus || !tt.Focused("选择自动") {
		t.Fatal("late deletion requested focus in the hidden conversation")
	}
}

func (f *messageDeleteTestClient) DeleteSessionMessage(_ context.Context, req protocol.DeleteSessionMessageRequest) error {
	f.calls = append(f.calls, req)
	return f.err
}

func TestMessageDeleteConfirmationAndFailure(t *testing.T) {
	for _, mine := range []bool{true, false} {
		t.Run(fmt.Sprint(mine), func(t *testing.T) {
			ch := New("")
			client := &messageDeleteTestClient{fakeClient: newFakeClient()}
			ch.client, ch.sessionID, ch.projectRoot = client, "session", t.TempDir()
			changes := 0
			ch.OnSessionContentChanged = func() { changes++ }
			ch.messages = []*message{{id: 1, entryID: "entry-one", mine: mine, text: "same", done: true}, {id: 2, entryID: "entry-two", mine: mine, text: "same", done: true}}
			ch.input = "未发送草稿"
			tt := ui.NewTester(ch.ViewCompact, 700, 700)
			tt.Frame()
			open := func() {
				t.Helper()
				if err := tt.Click("消息操作 1"); err != nil {
					t.Fatal(err)
				}
				if err := tt.Click("删除消息"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				tt.Advance(theme.ColorFade * 4)
				tt.Frame()
				if !tt.Focused("取消删除消息") {
					t.Fatal("confirmation did not focus cancel")
				}
			}
			open()
			saveTestPNG(t, os.Getenv("SABLE_MESSAGE_DELETE_SNAPSHOT_DIR"), fmt.Sprintf("delete-%v.png", mine), tt.Image())
			if err := tt.Click("取消删除消息"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if len(client.calls) != 0 || !tt.Focused("消息操作 1") {
				t.Fatal("cancel mutated data or lost focus")
			}
			open()
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if len(client.calls) != 0 || !tt.Focused("消息操作 1") {
				t.Fatal("Escape mutated data or lost focus")
			}
			open()
			client.err = errors.New("写入失败")
			if err := tt.Click("确认删除消息"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if len(ch.messages) != 2 || !tt.HasText("写入失败") || changes != 0 {
				t.Fatal("failed deletion lost message or error")
			}
			client.err = nil
			if err := tt.Click("确认删除消息"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if len(ch.messages) != 1 || ch.messages[0].entryID != "entry-two" || ch.input != "未发送草稿" || changes != 1 {
				t.Fatal("deleted wrong row or lost draft")
			}
			if len(client.calls) != 2 || client.calls[1].EntryID != "entry-one" {
				t.Fatalf("wrong request: %+v", client.calls)
			}
		})
	}
}

func TestMessageDeleteUnavailableForHistoryAndStreaming(t *testing.T) {
	for _, history := range []bool{false, true} {
		ch := New("")
		ch.client, ch.sessionID = &messageDeleteTestClient{fakeClient: newFakeClient()}, "session"
		ch.messages = []*message{{id: 1, entryID: "entry", text: "message", done: true}}
		ch.history.only, ch.history.loading, ch.runActive = history, history, !history
		tt := ui.NewTester(ch.ViewCompact, 700, 700)
		tt.Frame()
		if err := tt.Click("消息操作 1"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if err := tt.Click("删除消息"); err == nil {
			tt.Frame()
			if ch.messageMenu.confirm {
				t.Fatal("delete enabled during history loading or active run")
			}
		}
	}
}

func TestReadOnlyHistoryDeletesWithoutStartingAgent(t *testing.T) {
	ch := New("")
	client := &messageDeleteTestClient{fakeClient: newFakeClient()}
	ch.client, ch.sessionID, ch.projectRoot = client, "session", t.TempDir()
	ch.history.only = true
	ch.messages = []*message{{id: 1, entryID: "entry", text: "旧消息", done: true}}
	tt := ui.NewTester(ch.ViewCompact, 700, 700)
	tt.Frame()
	if err := tt.Click("消息操作 1"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("删除消息"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("确认删除消息"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !ch.history.only || ch.runActive || len(ch.messages) != 0 || len(client.calls) != 1 {
		t.Fatal("history deletion resumed agent or retained message")
	}
	if !tt.Focused("继续此会话") {
		t.Fatal("history deletion did not restore focus to history actions")
	}
}

func TestHistoryDeletionRefreshFailureFocusesRetry(t *testing.T) {
	ch := New("")
	ch.history.only, ch.history.refocus, ch.history.err = true, true, "重新加载失败"
	tt := ui.NewTester(ch.ViewCompact, 700, 700)
	tt.Frame()
	if !tt.Focused("重新加载历史记录") {
		t.Fatal("history refresh failure did not focus reload")
	}
}
