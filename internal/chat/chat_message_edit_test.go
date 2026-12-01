package chat

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"sable/internal/protocol"
)

type messageEditTestClient struct {
	*fakeClient
	calls []protocol.EditSessionMessageRequest
	err   error
}

type delayedMessageEditClient struct {
	*managerClient
	started, release chan struct{}
	err              error
}

func (f *delayedMessageEditClient) EditSessionMessage(ctx context.Context, _ protocol.EditSessionMessageRequest) error {
	close(f.started)
	select {
	case <-f.release:
		return f.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestMessageEditFailureRemainsVisibleAfterNavigation(t *testing.T) {
	for _, switchSession := range []bool{false, true} {
		h := managerFixture(t)
		client := &delayedMessageEditClient{managerClient: h.client, started: make(chan struct{}), release: make(chan struct{}), err: errors.New("写入失败")}
		h.manager.UseClient(client)
		ch := h.manager.Open(t.TempDir(), "session", nil)
		h.ready(t, ch)
		ch.messages = []*message{{id: 1, entryID: "entry-one", mine: true, text: "原文", done: true}}
		var reported error
		ch.OnActionError = func(err error) { reported = err }
		tt := ui.NewTester(ch.ViewCompact, 700, 700)
		tt.Frame()
		if err := tt.Click("编辑消息 1"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Type("修改")
		if err := tt.Click("保存消息编辑"); err != nil {
			t.Fatal(err)
		}
		<-client.started
		tt.Key(0, ui.KeyEscape)
		if switchSession {
			ch.mu.Lock()
			ch.sessionID = "another-session"
			ch.mu.Unlock()
		}
		close(client.release)
		h.until(t, func() bool { return !ch.messageEdit.busy })
		if reported == nil || !strings.Contains(reported.Error(), "写入失败") || ch.connErr != "" || ch.messages[0].text != "原文" {
			t.Fatalf("switch=%v: failure was lost or misreported: %v, connection=%q", switchSession, reported, ch.connErr)
		}
	}
}

func TestMessageEditCompletionDoesNotStealFocusAfterEscape(t *testing.T) {
	h := managerFixture(t)
	client := &delayedMessageEditClient{managerClient: h.client, started: make(chan struct{}), release: make(chan struct{})}
	h.manager.UseClient(client)
	ch := h.manager.Open(t.TempDir(), "session", nil)
	h.ready(t, ch)
	ch.messages = []*message{{id: 1, entryID: "entry-one", mine: true, text: "原文", done: true}}
	ch.input = "未发送草稿"
	tt := ui.NewTester(ch.ViewCompact, 700, 700)
	tt.Frame()
	if err := tt.Click("编辑消息 1"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("新内容")
	if err := tt.Click("保存消息编辑"); err != nil {
		t.Fatal(err)
	}
	<-client.started
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if err := tt.Click("模式 自动"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	close(client.release)
	h.until(t, func() bool { return !ch.messageEdit.busy })
	tt.Frame()
	if ch.messages[0].text != "新内容" || ch.input != "未发送草稿" || !ch.composer.modeOpen || !tt.Focused("选择自动") {
		t.Fatal("late edit lost the draft or stole focus from another menu")
	}
}

func (f *messageEditTestClient) EditSessionMessage(_ context.Context, req protocol.EditSessionMessageRequest) error {
	f.calls = append(f.calls, req)
	return f.err
}

func TestMessageEditCancelFailureAndSave(t *testing.T) {
	ch := New("")
	client := &messageEditTestClient{fakeClient: newFakeClient()}
	ch.client, ch.sessionID, ch.projectRoot = client, "session", t.TempDir()
	ch.input = "未发送草稿"
	ch.messages = []*message{{id: 1, entryID: "entry-one", mine: true, text: "原文", quote: "引用", files: []attachment{{name: "note.md", content: "附件"}}, done: true}}
	tt := ui.NewTester(ch.ViewCompact, 700, 700)
	tt.Frame()
	if err := tt.Click("编辑消息 1"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.Focused("消息内容") {
		t.Fatal("editor did not receive focus")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !tt.Focused("编辑消息 1") || len(client.calls) != 0 || ch.messages[0].text != "原文" {
		t.Fatal("Escape changed the message or lost focus")
	}
	if err := tt.Click("编辑消息 1"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("新内容")
	client.err = errors.New("写入失败")
	if err := tt.Click("保存消息编辑"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("写入失败") || ch.messages[0].text != "原文" || ch.input != "未发送草稿" {
		t.Fatal("failed edit changed the message or discarded the composer draft")
	}
	client.err = nil
	if err := tt.Click("保存消息编辑"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ch.messageEdit.open || !tt.Focused("编辑消息 1") || ch.messages[0].text != "新内容" || ch.messages[0].quote != "引用" || len(ch.messages[0].files) != 1 || ch.input != "未发送草稿" {
		t.Fatal("successful edit did not preserve attachments, quote and draft")
	}
	if len(client.calls) != 2 || client.calls[1].ExpectedText != "原文" || client.calls[1].Text != "新内容" || client.calls[1].EntryID != "entry-one" {
		t.Fatalf("unexpected edit requests: %+v", client.calls)
	}
}

func TestMessageEditRejectsOversizedUTF8WithoutSending(t *testing.T) {
	ch := New("")
	client := &messageEditTestClient{fakeClient: newFakeClient()}
	ch.client, ch.sessionID, ch.projectRoot = client, "session", t.TempDir()
	ch.messages = []*message{{id: 1, entryID: "entry-one", mine: true, text: "原文", done: true}}
	tt := ui.NewTester(ch.ViewCompact, 700, 700)
	tt.Frame()
	if err := tt.Click("编辑消息 1"); err != nil {
		t.Fatal(err)
	}
	ch.messageEdit.text = strings.Repeat("中", maxMessageEditBytes/3+1)
	tt.Frame()
	if !tt.HasText("消息内容不能超过 64 KiB。") {
		t.Fatal("oversized edit did not explain the limit")
	}
	ch.saveMessageEdit(ch.messages[0])
	if len(client.calls) != 0 || ch.messages[0].text != "原文" || !ch.messageEdit.open {
		t.Fatal("oversized edit was sent or discarded")
	}
}
