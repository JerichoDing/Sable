package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"sable/internal/appenv"
	"sable/internal/chat"
	"sable/internal/messagelink"
	"sable/internal/pi"
	"sable/internal/protocol"
	"sable/internal/team"
	"sable/internal/testutil"
)

func TestMessageLinkReadOnlyRealSidecar(t *testing.T) {
	if os.Getenv("MYGO_PI_SIDECAR") == "" {
		t.Skip("set MYGO_PI_SIDECAR for the compiled sidecar")
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("SABLE_ENV", "test")
	a := newDialogTestApp()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.projectRoot, a.projectRoots = root, []string{root}
	a.chats[0] = a.chat
	a.projectChats = map[string]*chat.Chat{}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	client, err := pi.Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	created, err := client.ImportSession(ctx, protocol.ImportSessionRequest{ProjectRoot: root, Messages: []protocol.ImportMessage{{Role: "user", Text: "原始消息"}, {Role: "assistant", Text: "目标消息"}}})
	if err != nil {
		t.Fatal(err)
	}
	history, err := client.ReadSession(ctx, protocol.ReadSessionRequest{ProjectRoot: root, SessionID: created.SessionID, Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	entryID := ""
	for _, e := range history.Events {
		if e.Type == protocol.EventMessageEnd && e.Text == "目标消息" {
			entryID = e.EntryID
		}
	}
	if entryID == "" {
		t.Fatal("persisted target has no entry ID")
	}
	jobs := make(chan func(), 128)
	a.messageLink.post = func(fn func()) { jobs <- fn }
	a.sessionManager = chat.NewManager(nil, a.newChat, func(fn func()) { jobs <- fn })
	a.sessionManager.OnSelect = a.showManagedSession
	a.sessionManager.OnConnected = a.dispatchMessageLink
	t.Cleanup(a.sessionManager.Close)
	loc := messagelink.Location{ProjectRoot: root, SessionID: created.SessionID, EntryID: entryID}
	raw, err := messagelink.Encode(appenv.Test, loc)
	if err != nil {
		t.Fatal(err)
	}
	a.receiveMessageLink(raw)
	if a.messageLink.pending == nil {
		t.Fatal("link was not retained before connection")
	}
	a.sessionManager.UseClient(client)
	tt := ui.NewTester(a.view, 1100, 850)
	for {
		tt.Frame()
		if _, ok := tt.Find("链接消息"); ok {
			break
		}
		select {
		case fn := <-jobs:
			fn()
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	if !tt.HasText("历史记录 · 只读") || a.chat.SessionID() != created.SessionID {
		t.Fatal("link resumed an Agent or selected the wrong session")
	}
	if err := tt.Click("消息操作 2"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("复制消息链接"); err != nil {
		t.Fatal(err)
	}
	copied, err := messagelink.Parse(appenv.Test, tt.Clipboard())
	if err != nil || copied != loc {
		t.Fatalf("copied link: %+v %v", copied, err)
	}
	if err := tt.Click("编辑消息 1"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("修改后的消息")
	if err := tt.Click("保存消息编辑"); err != nil {
		t.Fatal(err)
	}
	for {
		tt.Frame()
		_, editorOpen := tt.Find("消息内容")
		if !editorOpen && tt.HasText("修改后的消息") && tt.HasText("历史记录 · 只读") {
			break
		}
		select {
		case fn := <-jobs:
			fn()
		case <-ctx.Done():
			t.Fatal("等待消息编辑：", ctx.Err())
		}
	}
	history, err = client.ReadSession(ctx, protocol.ReadSessionRequest{ProjectRoot: root, SessionID: created.SessionID, Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	if len(history.Events) == 0 || history.Events[0].Text != "修改后的消息" {
		t.Fatalf("read-only edit was not persisted: %+v", history.Events)
	}
}

func TestBotWelcomeLinkBeforeFirstPromptRealSidecar(t *testing.T) {
	if os.Getenv("MYGO_PI_SIDECAR") == "" {
		t.Skip("set MYGO_PI_SIDECAR for the compiled sidecar")
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("SABLE_ENV", "test")
	t.Setenv("PI_SIDECAR_SESSION_MODE", "echo")
	a := newDialogTestApp()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.projectRoot, a.projectRoots = root, []string{root}
	a.chats[0], a.projectChats = a.chat, map[string]*chat.Chat{}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	client, err := pi.Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	service := team.NewServiceWithCredentials(filepath.Join(t.TempDir(), "team.db"), &testutil.Credentials{})
	a.teamRuntime = service
	t.Cleanup(func() { _ = service.Close() })
	host, err := service.Attach(ctx, client)
	if err != nil {
		t.Fatal(err)
	}
	store, _, err := service.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Bootstrap(ctx, "team", "Team", "main", root); err != nil {
		t.Fatal(err)
	}
	binding, err := store.DirectContext(ctx, "team", "main", "main")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := host.OpenContext(ctx, "team", "main", binding.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := client.CloseSession(ctx, protocol.CloseSessionRequest{SessionID: binding.SessionID}); err != nil {
		t.Fatal(err)
	}
	jobs := make(chan func(), 128)
	a.messageLink.post = func(fn func()) { jobs <- fn }
	a.sessionManager = chat.NewManager(nil, a.newChat, func(fn func()) { jobs <- fn })
	a.sessionManager.OnSelect = a.showManagedSession
	a.sessionManager.TeamConnection = func(c chat.Client) (*team.Store, *team.Host, error) { return service.ForRuntime(c) }
	a.sessionManager.UseClient(client)
	t.Cleanup(a.sessionManager.Close)
	loc := messagelink.Location{ProjectRoot: root, SessionID: binding.SessionID, EntryID: "sable-welcome", TeamID: binding.Team, ContextID: binding.ID}
	raw, err := messagelink.Encode(appenv.Test, loc)
	if err != nil {
		t.Fatal(err)
	}
	a.receiveMessageLink(raw)
	tt := ui.NewTester(a.view, 1100, 850)
	for {
		tt.Frame()
		if _, ok := tt.Find("链接消息"); ok {
			break
		}
		select {
		case fn := <-jobs:
			fn()
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	if !tt.HasText("历史记录 · 只读") || !a.chat.IsTeam() || a.chat.SessionID() != binding.SessionID {
		t.Fatal("welcome link did not open its scoped read-only history")
	}
	if err := tt.Click("消息操作 1"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("复制消息链接"); err != nil {
		t.Fatal(err)
	}
	copied, err := messagelink.Parse(appenv.Test, tt.Clipboard())
	if err != nil || copied != loc {
		t.Fatalf("copied welcome link: %+v %v", copied, err)
	}
	if err := tt.Click("消息操作 1"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("删除消息"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("确认删除消息"); err != nil {
		t.Fatal(err)
	}
	for {
		tt.Frame()
		if tt.HasText("此记录没有消息") {
			break
		}
		select {
		case fn := <-jobs:
			fn()
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	history, err := host.ReadHistory(ctx, "team", "main", binding.ID, "", 0, 1)
	if err != nil || history.Total != 0 {
		t.Fatalf("welcome deletion did not persist: %+v %v", history, err)
	}
}
