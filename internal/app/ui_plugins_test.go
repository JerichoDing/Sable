package app

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/chat"
	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/theme"
)

type pluginsFake struct {
	state    protocol.TransportPluginsResponse
	requests []protocol.TransportPluginsRequest
	err      error
}

func (f *pluginsFake) TransportPlugins(_ context.Context, req protocol.TransportPluginsRequest) (protocol.TransportPluginsResponse, error) {
	f.requests = append(f.requests, req)
	if f.err != nil {
		return protocol.TransportPluginsResponse{}, f.err
	}
	if req.Config != nil {
		f.state.Config = cloneTransportConfig(*req.Config)
		for i := range f.state.Plugins {
			f.state.Plugins[i].Enabled = f.state.Config.Enabled[f.state.Plugins[i].ID]
		}
	}
	if req.Action == "clear" {
		remaining := []protocol.TransportLog{}
		for _, log := range f.state.Logs {
			if log.SessionID != req.SessionID {
				remaining = append(remaining, log)
			}
		}
		f.state.Logs = remaining
	}
	return f.state, nil
}
func pluginsFixture(t *testing.T) (*App, *pluginsFake, *memoryAsyncQueue) {
	t.Helper()
	a := newDialogTestApp()
	f := &pluginsFake{state: protocol.TransportPluginsResponse{Config: protocol.TransportPluginConfig{Enabled: map[string]bool{"privacy": true, "call-log": false}, Words: []string{}}, Plugins: []protocol.TransportPluginInfo{{ID: "privacy", Name: "内容脱敏", Enabled: true}, {ID: "call-log", Name: "调用日志"}}}}
	q := &memoryAsyncQueue{}
	oldClient, oldLaunch := transportPluginsClientFor, transportPluginsLaunch
	transportPluginsClientFor = func(*App) transportPluginsAPI { return f }
	transportPluginsLaunch = func(_ *App, work func() func()) { q.jobs = append(q.jobs, work) }
	t.Cleanup(func() { transportPluginsClientFor, transportPluginsLaunch = oldClient, oldLaunch })
	return a, f, q
}
func TestTransportPluginToggleSaveFailureAndWords(t *testing.T) {
	a, f, q := pluginsFixture(t)
	tt := foundationTester(a, 760, 900, func(c *ui.Context) { ui.Column(c).Fill().Children(func() { a.transportPluginsContent(c) }) })
	tt.Frame()
	if err := tt.Click("刷新插件设置"); err != nil {
		t.Fatal(err)
	}
	q.complete(t)()
	tt.Frame()
	if err := tt.Click("切换调用日志"); err != nil {
		t.Fatal(err)
	}
	if !a.plugins.busy || a.plugins.response.Config.Enabled["call-log"] {
		t.Fatal("toggle changed committed config before save")
	}
	f.err = errors.New("cannot save")
	q.complete(t)()
	tt.Frame()
	if a.plugins.err == "" || a.plugins.response.Config.Enabled["call-log"] {
		t.Fatal("save failure not retained")
	}
	f.err = nil
	if err := tt.Click("切换调用日志"); err != nil {
		t.Fatal(err)
	}
	q.complete(t)()
	tt.Frame()
	if !a.plugins.response.Config.Enabled["call-log"] {
		t.Fatal("toggle not saved")
	}
	if err := tt.Click("编辑自定义脱敏词"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Project Secret\n内部域名")
	if err := tt.Click("保存脱敏词"); err != nil {
		t.Fatal(err)
	}
	q.complete(t)()
	tt.Frame()
	if len(f.state.Config.Words) != 2 || f.state.Config.Words[0] != "Project Secret" {
		t.Fatalf("words not saved: %+v", f.state.Config.Words)
	}
	for _, req := range f.requests {
		if req.Action == "logs" || req.Action == "clear" {
			t.Fatal("settings queried call logs")
		}
	}
	if _, ok := tt.Find("复制当前调用日志"); ok {
		t.Fatal("settings still exposes the log viewer")
	}
}
func TestSessionTransportLogsDetailsScopedCopyAndClear(t *testing.T) {
	a, f, q := pluginsFixture(t)
	f.state.Config.Enabled["call-log"] = true
	f.state.Logs = []protocol.TransportLog{
		{ID: "a", SessionID: "primary", Model: "m", Status: "success", Data: `{"id":"a"}`},
		{ID: "b", SessionID: "secondary", Model: "m", Status: "success", Data: `{"id":"b"}`},
		{ID: "c", SessionID: "secondary", Model: "m", Status: "error", Data: `{"id":"c"}`},
	}
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	root := t.TempDir()
	a.chat = a.sessionManager.Open(root, "primary", nil)
	other := a.sessionManager.Open(root, "secondary", nil)
	tt := ui.NewTester(func(c *ui.Context) {
		a.pal = theme.PaletteFor(c.Theme())
		other.View(c)
		a.sessionTransportLogsDialog(c)
	}, theme.WindowWidth, theme.WindowHeight)
	if err := tt.Click("会话详情"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("会话更多操作"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("查看会话调用日志"); err != nil {
		t.Fatal(err)
	}
	if a.transportLogs == nil || a.transportLogs.sessionID != "secondary" || !a.transportLogs.open {
		t.Fatal("details opened wrong session logs")
	}
	q.complete(t)()
	tt.Frame()
	if len(f.requests) != 1 || f.requests[0].Action != "logs" || f.requests[0].SessionID != "secondary" {
		t.Fatalf("unscoped query: %+v", f.requests)
	}
	if _, ok := tt.Find("查看调用-a"); ok {
		t.Fatal("another session's log visible")
	}
	if err := tt.Click("查看调用-c"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("复制当前调用日志"); err != nil {
		t.Fatal(err)
	}
	if tt.Clipboard() != `{"id":"c"}` {
		t.Fatal("copy does not match selection")
	}
	if err := tt.Click("复制会话调用日志"); err != nil {
		t.Fatal(err)
	}
	var copied []map[string]string
	if err := json.Unmarshal([]byte(tt.Clipboard()), &copied); err != nil || len(copied) != 2 || copied[0]["id"] != "b" || copied[1]["id"] != "c" {
		t.Fatalf("batch included another session: %s", tt.Clipboard())
	}
	if err := tt.Click("清空调用日志"); err != nil {
		t.Fatal(err)
	}
	q.complete(t)()
	tt.Frame()
	if len(a.transportLogs.response.Logs) != 0 || a.transportLogs.detail != "" || len(f.state.Logs) != 1 || f.state.Logs[0].ID != "a" {
		t.Fatal("clear was not session scoped")
	}
	if err := tt.Click("关闭会话调用日志"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("会话调用日志面板"); ok {
		t.Fatal("close did not dismiss logs")
	}
	if _, ok := tt.Find("session-details-panel"); !ok {
		t.Fatal("closing logs also closed details")
	}
}

func TestSessionTransportLogsIgnoreLateResponsesAndEmptySession(t *testing.T) {
	a, f, q := pluginsFixture(t)
	f.state.Config.Enabled["call-log"] = true
	f.state.Logs = []protocol.TransportLog{{ID: "a", SessionID: "first", Data: `{"id":"a"}`}, {ID: "b", SessionID: "second", Data: `{"id":"b"}`}}
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	first := a.sessionManager.Open(t.TempDir(), "first", nil)
	second := a.sessionManager.Open(t.TempDir(), "second", nil)
	a.openSessionTransportLogs(first)
	late := q.complete(t)
	a.openSessionTransportLogs(second)
	q.complete(t)()
	late()
	if a.transportLogs.sessionID != "second" || a.transportLogs.detail != `{"id":"b"}` {
		t.Fatal("late response replaced selected session")
	}
	a.requestSessionTransportLogs(a.transportLogs, "logs")
	closed := q.complete(t)
	a.transportLogs.open = false
	closed()
	if a.transportLogs.open {
		t.Fatal("late response reopened dialog")
	}
	count := len(f.requests)
	a.openSessionTransportLogs(chat.New(""))
	if len(q.jobs) != 0 || len(f.requests) != count {
		t.Fatal("empty session queried global logs")
	}
}
