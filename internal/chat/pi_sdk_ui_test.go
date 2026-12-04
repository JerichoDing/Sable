package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"sable/internal/appenv"
	"sable/internal/pi"
	"sable/internal/protocol"
)

const (
	uiHoldPrompt     = "hold this request"
	uiWritePrompt    = "try a fixture write"
	uiPlanPrompt     = "check the plan tools"
	uiAutoPrompt     = "check the automatic tools"
	uiFullPrompt     = "perform full access fixture write"
	uiFullReply      = "Full access write confirmed"
	uiSwitchedPrompt = "confirm the chosen model"
	uiSwitchedReply  = "Second model confirmed"
	uiPartial        = "Partial local model reply"
	uiDenied         = "Local reply after denied write"
	uiReadOnly       = "Read only tools confirmed"
	uiAutoReply      = "Automatic tools confirmed"
	uiTitle          = "Fixture write approval"
	uiRenamedTitle   = "用户命名的会话"
	uiWritePath      = "approval-fixture.txt"
	uiAttachmentNote = "fixture note supplied by file drop"
	uiContextNote    = "fixture workspace context"
)

// A real OpenAI-compatible loopback provider. The first stream cannot finish on
// its own: the visible partial reply is the latch for clicking Stop. Only the
// request context (not a timer) witnesses SDK cancellation at the HTTP boundary.
func sdkUIProvider(ctx context.Context, cancelled chan<- struct{}, releaseTitle <-chan struct{}, titleRequests *atomic.Int32) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model           string
			ReasoningEffort string `json:"reasoning_effort"`
			ServiceTier     string `json:"service_tier"`
			Stream          bool
			Messages        []struct {
				Role       string
				Content    json.RawMessage
				ToolCallID string `json:"tool_call_id"`
			}
			Tools []struct{ Function struct{ Name string } }
		}
		if r.URL.Path != "/v1/chat/completions" || json.NewDecoder(r.Body).Decode(&body) != nil || (body.Model != "local" && body.Model != "local2") || !body.Stream || len(body.Messages) == 0 {
			http.Error(w, "unexpected local model request", http.StatusBadRequest)
			return
		}
		last := body.Messages[len(body.Messages)-1]
		content := string(last.Content)
		w.Header().Set("Content-Type", "text/event-stream")
		chunk := func(delta any, finish any) {
			data, _ := json.Marshal(map[string]any{"id": "ui-fixture", "object": "chat.completion.chunk", "choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}})
			fmt.Fprintf(w, "data: %s\n\n", data)
		}
		switch {
		case strings.Contains(string(body.Messages[0].Content), "sidebar title"):
			if strings.Contains(content, uiPlanPrompt) {
				chunk(map[string]string{"content": "Plan tools"}, "stop")
				break
			}
			titleRequests.Add(1)
			if len(body.Tools) != 0 || len(body.Messages) != 2 || last.Role != "user" || !strings.Contains(content, uiWritePrompt) || !strings.Contains(content, uiDenied) || strings.Contains(content, "base64,") {
				http.Error(w, "incorrect title context", http.StatusBadRequest)
				return
			}
			select {
			case <-releaseTitle:
			case <-ctx.Done():
				return
			}
			chunk(map[string]string{"content": uiTitle}, "stop")
		case last.Role == "user" && strings.Contains(content, uiHoldPrompt):
			if body.ReasoningEffort != "high" || body.ServiceTier != "" {
				http.Error(w, "incorrect model options on wire", http.StatusBadRequest)
				return
			}
			chunk(map[string]string{"content": uiPartial}, nil)
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
				select {
				case cancelled <- struct{}{}:
				default:
				}
			case <-ctx.Done():
			}
			return
		case last.Role == "user" && strings.Contains(content, uiWritePrompt):
			if !strings.Contains(content, "请 @bot "+uiWritePrompt) || !strings.Contains(content, uiAttachmentNote) || !strings.Contains(content, uiContextNote) || !strings.Contains(content, "data:image/png;base64,") {
				http.Error(w, "missing dropped text or image in the model request", http.StatusBadRequest)
				return
			}
			args, _ := json.Marshal(map[string]string{"path": uiWritePath, "content": "fixture"})
			call := map[string]any{"index": 0, "id": "ui-write", "type": "function", "function": map[string]string{"name": "write", "arguments": string(args)}}
			chunk(map[string]any{"tool_calls": []any{call}}, "tool_calls")
		case last.Role == "tool" && last.ToolCallID == "ui-write":
			chunk(map[string]string{"content": uiDenied}, "stop")
		case last.Role == "user" && strings.Contains(content, uiFullPrompt):
			args, _ := json.Marshal(map[string]string{"path": uiWritePath, "content": "full access"})
			call := map[string]any{"index": 0, "id": "ui-full-write", "type": "function", "function": map[string]string{"name": "write", "arguments": string(args)}}
			chunk(map[string]any{"tool_calls": []any{call}}, "tool_calls")
		case last.Role == "tool" && last.ToolCallID == "ui-full-write":
			if strings.Contains(content, "error") {
				http.Error(w, "full access write failed", http.StatusBadRequest)
				return
			}
			chunk(map[string]string{"content": uiFullReply}, "stop")
		case last.Role == "user" && strings.Contains(content, uiPlanPrompt):
			tools := map[string]bool{}
			for _, tool := range body.Tools {
				tools[tool.Function.Name] = true
			}
			if !tools["read"] || tools["write"] || tools["edit"] || tools["bash"] {
				http.Error(w, "plan session did not advertise read-only tools", http.StatusBadRequest)
				return
			}
			chunk(map[string]string{"content": uiReadOnly}, "stop")
		case last.Role == "user" && strings.Contains(content, uiAutoPrompt):
			tools := map[string]bool{}
			for _, tool := range body.Tools {
				tools[tool.Function.Name] = true
			}
			if !tools["write"] || !tools["read"] {
				http.Error(w, fmt.Sprintf("automatic session did not restore tools: %v", tools), http.StatusBadRequest)
				return
			}
			chunk(map[string]string{"content": uiAutoReply}, "stop")
		case last.Role == "user" && strings.Contains(content, uiSwitchedPrompt):
			if body.Model != "local2" {
				http.Error(w, "wrong model after switch", http.StatusBadRequest)
				return
			}
			chunk(map[string]string{"content": uiSwitchedReply}, "stop")
		default:
			http.Error(w, "unexpected fixture message or tool result", http.StatusBadRequest)
			return
		}
		io.WriteString(w, "data: [DONE]\n\n")
	}
}

// The test goroutine owns both the Tester and all UI mutations. The actual
// Manager is the sole reader of client.Events(); workers only enqueue jobs.
type sdkUIDriver struct {
	ctx     context.Context
	jobs    chan func()
	manager *Manager
	chat    *Chat
	view    *ui.Tester
}

func dialSDKUI(t *testing.T, ctx context.Context, want string) (*sdkUIDriver, pi.Client) {
	t.Helper()
	c, err := pi.Connect(ctx)
	if err != nil {
		t.Fatalf("pi.Connect: %v", err)
	}
	got := c.HelloInfo().PiSDKVersion
	if want != "" && want != got {
		c.Close()
		t.Fatalf("hello.piSdkVersion = %q, want exactly %q", got, want)
	}
	t.Logf("connected to %s (Pi SDK %s)", os.Getenv("MYGO_PI_SIDECAR"), got)
	d := &sdkUIDriver{ctx: ctx, jobs: make(chan func(), 64)}
	d.manager = NewManager(nil, func() *Chat { return New("ui-fixture/local") }, func(fn func()) {
		select {
		case d.jobs <- fn:
		case <-ctx.Done():
		}
	})
	d.manager.OnSelect = func(_, target *Chat) { d.show(target) }
	d.manager.UseClient(c)
	t.Cleanup(d.manager.Close)
	return d, c
}

func (d *sdkUIDriver) show(ch *Chat) {
	d.chat = ch
	d.manager.Show(ch)
}

func (d *sdkUIDriver) mount(ch *Chat) {
	d.show(ch)
	d.view = ui.NewTester(func(c *ui.Context) { d.chat.View(c) }, 1100, 850)
	d.view.SetPreferences(ui.Preferences{ReduceMotion: true, TextScale: 1})
}

func (d *sdkUIDriver) wait(t *testing.T, phase string, done func() bool) {
	t.Helper()
	for {
		d.view.Frame()
		if err := d.chat.connErr; err != "" {
			t.Fatalf("%s: %s", phase, err)
		}
		if done() {
			return
		}
		select {
		case fn := <-d.jobs:
			fn()
		case <-d.ctx.Done():
			t.Fatalf("%s: %v (last outcome %q, title %q, refreshing %v, directory error %q)", phase, d.ctx.Err(), d.chat.lastOutcome, d.chat.currentTitle(), d.manager.refreshing, d.chat.directoryError)
		}
	}
}

func (d *sdkUIDriver) ready(t *testing.T) {
	t.Helper()
	d.wait(t, "create/replay session", func() bool { return d.chat.ready != nil && d.chat.ready.closed })
	if d.chat.ready.err != nil {
		t.Fatal(d.chat.ready.err)
	}
}

func (d *sdkUIDriver) click(t *testing.T, label string) {
	t.Helper()
	if err := d.view.Click(label); err != nil {
		t.Fatal(err)
	}
}

func (d *sdkUIDriver) send(t *testing.T, text string) {
	t.Helper()
	d.click(t, "消息输入")
	d.view.Type(text)
	d.click(t, "发送")
	if !d.chat.runActive {
		t.Fatal("Send did not start a run")
	}
}

func (d *sdkUIDriver) terminal(t *testing.T, outcome, reply string) {
	t.Helper()
	d.wait(t, "session-end", func() bool { return !d.chat.runActive })
	if d.chat.lastOutcome != outcome || (reply != "" && !d.view.HasText(reply)) {
		for _, msg := range d.chat.messages {
			t.Logf("message: %s", msg.text)
		}
		t.Fatalf("run ended with %q; want %q and rendered reply %q; messages: %+v", d.chat.lastOutcome, outcome, reply, d.chat.messages)
	}
}

// TestPiSDKChatUI is an opt-in compiled-sidecar gate, not a native window or
// an OS accessibility/screen capture test. No API keys or OS permissions needed.
func TestPiSDKChatUI(t *testing.T) {
	bin, want := os.Getenv("MYGO_PI_SIDECAR"), os.Getenv("MYGO_PI_EXPECT_SDK_VERSION")
	if bin == "" && want == "" {
		t.Skip("set MYGO_PI_SIDECAR to run the compiled Chat UI gate")
	}
	if !filepath.IsAbs(bin) {
		t.Fatalf("Chat UI gate requires an absolute MYGO_PI_SIDECAR path, got %q", bin)
	}
	home, project := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("SABLE_ENV", "test")
	root := appenv.DataRoot(home)
	t.Setenv("PILOT_MCP_SECRET_DIR", filepath.Join(root, "secrets"))
	t.Setenv("PILOT_DELEGATION_ROOT", root)
	t.Setenv("PILOT_MEMORY_ROOT", filepath.Join(root, "memory"))
	t.Setenv("PILOT_PLANNING_ROOT", filepath.Join(root, "planning"))
	t.Setenv("PI_SIDECAR_SESSION_MODE", "")

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cancelled := make(chan struct{}, 1)
	releaseTitle := make(chan struct{})
	var titleRequests atomic.Int32
	server := httptest.NewServer(sdkUIProvider(ctx, cancelled, releaseTitle, &titleRequests))
	t.Cleanup(server.Close)
	// The loopback model accepts both SDK content types. Declare its capabilities
	// in the same catalog the SDK reads for custom providers.
	agentDir := filepath.Join(root, "agent")
	if err := os.MkdirAll(agentDir, 0700); err != nil {
		t.Fatal(err)
	}
	const catalog = `{"providers":{"ui-fixture":{"models":[{"id":"local","name":"Local vision fixture","reasoning":true,"compat":{"supportsReasoningEffort":true},"input":["text","image"]},{"id":"text","name":"Local text fixture","input":["text"]}],"disabledModels":[{"id":"local2","name":"Local second fixture","reasoning":true,"input":["text","image"]}]}}}`
	if err := os.WriteFile(filepath.Join(agentDir, "models.json"), []byte(catalog), 0600); err != nil {
		t.Fatal(err)
	}
	d, client := dialSDKUI(t, ctx, want)
	_, err := client.SetModelsConfig(ctx, protocol.SetModelsConfigRequest{ProviderID: "ui-fixture", ModelID: "local", BaseURL: server.URL + "/v1", API: "openai-completions", APIKey: "local-fixture"})
	if err != nil {
		t.Fatal(err)
	}
	d.mount(d.manager.Open(project, "", nil))
	d.ready(t)
	sessionID := d.chat.currentSessionID()

	d.click(t, "模型 local")
	d.click(t, "思考强度 高")
	if _, ok := d.view.Find("服务速度 标准"); ok {
		t.Fatal("unverified provider offered a service tier")
	}
	d.view.Key(0, ui.KeyEscape)
	d.send(t, uiHoldPrompt)
	d.wait(t, "render live partial reply", func() bool { return d.view.HasText(uiPartial) })
	d.click(t, "停止")
	d.terminal(t, "cancelled", "")
	select {
	case <-cancelled:
	case <-ctx.Done():
		t.Fatal("Stop did not cancel the local HTTP request")
	}

	photo, note := filepath.Join(project, "photo.png"), filepath.Join(project, "note.txt")
	if err := os.WriteFile(photo, composerPNG(t), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(note, []byte(uiAttachmentNote), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(project, "folder.with.dot"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "folder.with.dot", "context.md"), []byte(uiContextNote), 0600); err != nil {
		t.Fatal(err)
	}
	editor, ok := d.view.Find("消息输入")
	if !ok {
		t.Fatal("composer editor missing")
	}
	x, y := editor.X+editor.W/2, editor.Y+editor.H/2
	if !d.view.DragFiles(x, y) {
		t.Fatal("composer did not accept file drag")
	}
	card, ok := d.view.Access("composer-card")
	if !ok || card.Description != "文件拖放区域" {
		t.Fatal("drag did not mark the composer as the drop target")
	}
	d.view.DragFilesOut()
	if card, _ := d.view.Access("composer-card"); card.Description == "文件拖放区域" {
		t.Fatal("composer kept drag feedback after leaving")
	}
	if len(d.chat.pending) != 0 || d.chat.composer.loading != 0 {
		t.Fatal("cancelled drag added an attachment")
	}
	if !d.view.DropFiles(x, y, photo) {
		t.Fatal("composer did not accept the file drop")
	}
	d.wait(t, "show dropped attachment card", func() bool { return len(d.chat.pending) == 1 && d.chat.composer.loading == 0 })
	d.click(t, "添加")
	d.click(t, "添加工作区上下文")
	d.wait(t, "index workspace context", func() bool { return !d.chat.composer.workspace.loading })
	d.click(t, "选择上下文 note.txt")
	d.click(t, "选择上下文 folder.with.dot/context.md")
	d.click(t, "完成添加上下文")
	d.wait(t, "show selected workspace context", func() bool { return len(d.chat.pending) == 3 && d.chat.composer.loading == 0 })
	d.click(t, "消息输入")
	d.view.Type("请 @bo")
	d.click(t, "@bot · Sable（当前助手）")
	d.view.Type(uiWritePrompt)
	d.click(t, "发送")
	d.wait(t, "show real write approval", func() bool { _, ok := d.view.Find("阻止"); return ok })
	d.click(t, "阻止")
	d.terminal(t, "succeeded", uiDenied)
	// A topic records the chosen visible message, survives a fresh read, and
	// returns its text to the composer without replacing the existing draft.
	var source *message
	for _, msg := range d.chat.messages {
		if msg.mine && strings.Contains(msg.text, uiWritePrompt) {
			source = msg
		}
	}
	if source == nil {
		t.Fatal("topic source message missing")
	}
	if source.entryID == "" {
		t.Fatal("live user message missing its Pi entry ID")
	}
	history, err := client.ReadSession(ctx, protocol.ReadSessionRequest{ProjectRoot: project, SessionID: sessionID, Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	foundEntry := false
	for _, event := range history.Events {
		if event.Type == protocol.EventMessageEnd && event.EntryID == source.entryID && event.Role == "user" && strings.Contains(event.Text, source.text) {
			if event.Presentation == nil || len(event.Presentation.Attachments) != 2 {
				t.Fatalf("history lost text attachment metadata: %+v", event.Presentation)
			}
			for _, attachment := range event.Presentation.Attachments {
				if !attachment.Workspace {
					t.Fatalf("history lost workspace selection: %+v", attachment)
				}
			}
			if len(event.Images) != 1 || event.Images[0].Name != "photo.png" {
				t.Fatalf("history lost image filename: %+v", event.Images)
			}
			foundEntry = true
		}
	}
	if !foundEntry {
		t.Fatalf("live entry %q did not match read-only history", source.entryID)
	}
	var reply *message
	for _, msg := range d.chat.messages {
		if !msg.mine && strings.Contains(msg.text, uiDenied) {
			reply = msg
		}
	}
	if reply == nil || reply.entryID == "" {
		t.Fatal("live assistant reply missing its Pi entry ID")
	}
	foundEntry = false
	for _, event := range history.Events {
		if event.Type == protocol.EventMessageEnd && event.EntryID == reply.entryID && event.Role == "assistant" && event.Text == reply.text {
			foundEntry = true
		}
	}
	if !foundEntry {
		t.Fatalf("live reply entry %q did not match read-only history", reply.entryID)
	}
	d.click(t, fmt.Sprintf("消息操作 %d", source.id))
	d.click(t, "创建话题")
	d.view.Frame()
	d.view.Type("真实会话话题")
	d.click(t, "保存话题")
	d.wait(t, "save topic", func() bool { return !d.chat.topicUI.busy })
	if d.chat.topicUI.err != "" {
		t.Fatal(d.chat.topicUI.err)
	}
	resTopics, err := client.ListSessionTopics(ctx, protocol.SessionTopicsRequest{ProjectRoot: project, SessionID: sessionID})
	if err != nil || len(resTopics.Topics) != 1 || resTopics.Topics[0].Text != source.text {
		t.Fatalf("topic persistence: %+v, %v", resTopics, err)
	}
	d.click(t, "消息输入")
	d.view.Type("保留草稿")
	d.click(t, "会话话题")
	d.wait(t, "load topics", func() bool { return !d.chat.topicUI.busy })
	d.click(t, "打开话题 真实会话话题")
	d.click(t, "引用并继续")
	if d.chat.composer.quote != source.text || d.chat.input != "保留草稿" {
		t.Fatalf("topic reply lost draft or quote: %q %q", d.chat.input, d.chat.composer.quote)
	}
	d.chat.input, d.chat.composer.quote = "", ""
	// Drain the end-of-turn listing before releasing the provider. Only the
	// later metadata notification can refresh the sidebar with the new name.
	d.manager.Refresh(project)
	d.wait(t, "unnamed directory entry", func() bool {
		return d.manager.refreshing[project] == 0 && d.chat.currentTitle() != uiTitle
	})
	close(releaseTitle)
	sidebar := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			d.chat.SidebarPinnedSessions(c.Key("pinned"), "")
			d.chat.SidebarFilteredSessions(c.Key("recent"), "", "all")
		})
	}, 320, 600)
	d.wait(t, "generated title in workspace sidebar", func() bool {
		sidebar.Frame()
		_, found := sidebar.Find("会话 " + uiTitle)
		return found && d.chat.currentTitle() == uiTitle
	})
	var openedProject string
	d.chat.OnProjectOpen = func(root string) { openedProject = root }
	d.view.Frame()
	d.click(t, "返回所属项目 "+project)
	if openedProject != project {
		t.Fatal("project header opened the wrong workspace")
	}
	if titleRequests.Load() != 1 {
		t.Fatalf("title model calls = %d, want one", titleRequests.Load())
	}
	d.manager.SetSidebarPreview(true)
	d.wait(t, "latest session preview", func() bool {
		return slices.ContainsFunc(d.chat.sessions, func(s sessionMeta) bool { return s.id == sessionID && s.lastMessage == uiDenied })
	})
	sidebar.Frame()
	if _, ok := sidebar.Find("会话摘要 " + uiTitle + " " + uiDenied); !ok {
		t.Fatal("sidebar omitted latest reply")
	}
	if err := sidebar.Click("会话操作 " + uiTitle); err != nil {
		t.Fatal(err)
	}
	sidebar.Frame()
	if err := sidebar.Click("置顶会话"); err != nil {
		t.Fatal(err)
	}
	d.wait(t, "persist pinned session", func() bool { return d.chat.HasPinnedSessions() && !d.manager.archiving[sessionID] })
	list, err := client.ListSessions(ctx, protocol.ListSessionsRequest{ProjectRoot: project, Archive: "all"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(list.Sessions, func(s protocol.SessionInfo) bool { return s.ID == sessionID && s.Pinned }) {
		t.Fatal("sidecar did not persist pin")
	}
	sidebar.Frame()
	if err := sidebar.Click("会话操作 " + uiTitle); err != nil {
		t.Fatal(err)
	}
	sidebar.Frame()
	if err := sidebar.Click("取消置顶"); err != nil {
		t.Fatal(err)
	}
	d.wait(t, "unpin session", func() bool { return !d.chat.HasPinnedSessions() && !d.manager.archiving[sessionID] })
	sidebar.Frame()
	if err := sidebar.Click("会话操作 " + uiTitle); err != nil {
		t.Fatal(err)
	}
	sidebar.Frame()
	if err := sidebar.Click("重命名会话"); err != nil {
		t.Fatal(err)
	}
	sidebar.Frame()
	sidebar.Key(ui.Cmd, ui.KeyA)
	sidebar.Type(uiRenamedTitle)
	sidebar.Key(0, ui.KeyEnter)
	d.wait(t, "persist renamed session", func() bool { return !d.manager.archiving[sessionID] && d.chat.currentTitle() == uiRenamedTitle })
	d.chat.input = "移动时保留的草稿"
	sidebar.Frame()
	if err := sidebar.Click("会话操作 " + uiRenamedTitle); err != nil {
		t.Fatal(err)
	}
	sidebar.Frame()
	if err := sidebar.Click("移动会话"); err != nil {
		t.Fatal(err)
	}
	sidebar.Frame()
	if err := sidebar.Click("移动到独立对话"); err != nil {
		t.Fatal(err)
	}
	d.wait(t, "persist sidebar group", func() bool { return !d.manager.archiving[sessionID] && d.chat.ActiveSessionGroup() == "" })
	if d.chat.input != "移动时保留的草稿" || d.chat.projectRoot != project {
		t.Fatal("moving changed draft or working directory")
	}
	list, err = client.ListSessions(ctx, protocol.ListSessionsRequest{ProjectRoot: project, Archive: "all"})
	if err != nil || !slices.ContainsFunc(list.Sessions, func(s protocol.SessionInfo) bool {
		return s.ID == sessionID && s.GroupRoot != nil && *s.GroupRoot == ""
	}) {
		t.Fatalf("sidecar did not persist move: %v", err)
	}
	d.chat.input = ""
	sidebar.Frame()
	if err := sidebar.Click("会话操作 " + uiRenamedTitle); err != nil {
		t.Fatal(err)
	}
	sidebar.Frame()
	if err := sidebar.Click("归档会话"); err != nil {
		t.Fatal(err)
	}
	sidebar.Frame()
	if err := sidebar.Click("确认归档会话"); err != nil {
		t.Fatal(err)
	}
	d.wait(t, "archive for search", func() bool { return d.chat.archived && !d.manager.archiving[sessionID] })
	sidebar.Frame()
	if !sidebar.Focused("会话操作 "+uiRenamedTitle) || d.chat.sessionActions.refocus {
		t.Fatal("archiving in all filter did not return focus to the session")
	}
	matches := d.chat.SidebarSessionMatches(uiRenamedTitle)
	if !slices.ContainsFunc(matches, func(s NavigationSearchItem) bool { return s.SessionID == sessionID && s.Archived }) {
		t.Fatal("sidebar search omitted archived session")
	}
	d.chat.OpenNavigationSearch(uiRenamedTitle)
	d.wait(t, "search archived session", func() bool { return !d.chat.historySearch.loading })
	if !slices.ContainsFunc(d.chat.historySearch.rows, func(s sessionMeta) bool { return s.id == sessionID && s.archived }) {
		t.Fatal("history search omitted archived session")
	}
	d.chat.navigationSearchOpen = false
	sidebar.Frame()
	if err := sidebar.Click("会话操作 " + uiRenamedTitle); err != nil {
		t.Fatal(err)
	}
	sidebar.Frame()
	if err := sidebar.Click("恢复会话"); err != nil {
		t.Fatal(err)
	}
	d.wait(t, "restore searched session", func() bool { return !d.chat.archived && !d.manager.archiving[sessionID] })
	sidebar.Frame()
	if !sidebar.Focused("会话操作 "+uiRenamedTitle) || d.chat.sessionActions.refocus {
		t.Fatal("restoring in all filter did not return focus to the session")
	}
	if _, err := os.Stat(filepath.Join(project, uiWritePath)); !os.IsNotExist(err) {
		t.Fatalf("denied path should not exist: %v", err)
	}

	d.view.Frame()
	d.click(t, "模式 自动")
	d.view.Frame()
	d.click(t, "选择计划模式")
	d.ready(t)
	if d.chat.sessionID != sessionID || !d.view.HasText(uiDenied) {
		t.Fatal("switching to plan mode lost the conversation")
	}
	d.send(t, uiPlanPrompt)
	d.terminal(t, "succeeded", uiReadOnly)
	d.view.Frame()
	d.click(t, "模式 计划模式")
	d.view.Frame()
	d.click(t, "选择自动")
	d.ready(t)
	if d.chat.planMode {
		t.Fatal("automatic choice did not change the mode")
	}
	if d.chat.sessionID != sessionID || !d.view.HasText(uiReadOnly) {
		t.Fatal("switching to automatic mode lost the conversation")
	}
	d.send(t, uiAutoPrompt)
	d.terminal(t, "succeeded", uiAutoReply)
	d.view.Frame()
	d.click(t, "模式 自动")
	d.view.Frame()
	d.click(t, "选择完全访问")
	d.ready(t)
	d.send(t, uiFullPrompt)
	d.terminal(t, "succeeded", uiFullReply)
	if content, err := os.ReadFile(filepath.Join(project, uiWritePath)); err != nil || string(content) != "full access" {
		t.Fatalf("full access did not write without approval: %q %v", content, err)
	}
	d.view.Frame()
	d.click(t, "模式 完全访问")
	d.view.Frame()
	d.click(t, "选择自动")
	d.ready(t)
	enabledModels := []string{"local", "local2", "text"}
	if _, err := client.SetModelsConfig(ctx, protocol.SetModelsConfigRequest{ProviderID: "ui-fixture", Action: "select-models", EnabledModelIDs: &enabledModels}); err != nil {
		t.Fatal(err)
	}
	d.chat.SetModels([]protocol.ModelInfo{{ID: "ui-fixture/local", Name: "Local vision fixture", Provider: "ui-fixture"}, {ID: "ui-fixture/local2", Name: "Local second fixture", Provider: "ui-fixture"}})
	d.click(t, "消息输入")
	d.view.Type(uiSwitchedPrompt)
	d.click(t, "模型 Local vision fixture")
	d.click(t, "选择模型 ui-fixture/local2")
	d.wait(t, "switch current model", func() bool { return !d.chat.modelChanging })
	if d.chat.sessionID != sessionID || d.chat.sessionModel != "ui-fixture/local2" || d.chat.input != uiSwitchedPrompt || !d.view.HasText(uiReadOnly) {
		t.Fatal("model switch changed history or draft")
	}
	if _, err := client.SetSessionModel(ctx, protocol.SetSessionModelRequest{SessionID: sessionID, Model: "ui-fixture/missing"}); err == nil {
		t.Fatal("switching to an unknown model succeeded")
	}
	d.click(t, "发送")
	d.terminal(t, "succeeded", uiSwitchedReply)

	// A text-only session must keep both parts of a mixed draft until the user removes the image.
	d.mount(d.manager.Open(project, "", New("ui-fixture/text")))
	d.ready(t)
	d.click(t, "消息输入")
	d.view.Type(uiAttachmentNote)
	editor, _ = d.view.Find("消息输入")
	d.view.DropFiles(editor.X+editor.W/2, editor.Y+editor.H/2, photo)
	d.wait(t, "add photo to text-only draft", func() bool { return len(d.chat.pending) == 1 })
	d.view.Key(0, ui.KeyEnter)
	d.view.Frame()
	if d.chat.canSend() || d.chat.runActive || d.chat.input != uiAttachmentNote || len(d.chat.pending) != 1 {
		t.Fatal("text-only model consumed a draft with an image")
	}
	d.click(t, "移除附件 photo.png")
	if !d.chat.canSend() {
		t.Fatal("removing the unsupported image must make the text draft sendable")
	}

	// Reopen the non-plan conversation in a fresh process, not the live view cache.
	d.manager.Close()
	restored, restoredClient := dialSDKUI(t, ctx, want)
	restoredList, err := restoredClient.ListSessions(ctx, protocol.ListSessionsRequest{ProjectRoot: project, Archive: "all"})
	if err != nil || !slices.ContainsFunc(restoredList.Sessions, func(s protocol.SessionInfo) bool {
		return s.ID == sessionID && s.GroupRoot != nil && *s.GroupRoot == ""
	}) {
		t.Fatalf("restarted sidecar lost project group: %v", err)
	}
	restored.mount(restored.manager.Inspect(project, sessionID))
	restored.wait(t, "read persisted title and transcript", func() bool {
		return !restored.chat.history.loading && restored.chat.currentTitle() == uiRenamedTitle
	})
	if !restored.view.HasText(uiDenied) {
		t.Fatalf("persisted reply missing: %s", restored.chat.history.err)
	}
	var msg *message
	for _, candidate := range restored.chat.messages {
		if candidate.mine && strings.Contains(candidate.text, uiWritePrompt) {
			msg = candidate
		}
	}
	if msg == nil || len(msg.files) != 3 || !slices.ContainsFunc(msg.files, func(f attachment) bool { return f.name == "note.txt" && f.content == uiAttachmentNote }) || !slices.ContainsFunc(msg.files, func(f attachment) bool { return f.name == "folder.with.dot/context.md" && f.content == uiContextNote }) || !slices.ContainsFunc(msg.files, func(f attachment) bool { return f.image != nil && f.preview != nil }) {
		t.Fatal("reopened history lost text attachments or image preview")
	}
	if err := restored.chat.LocateMessage(msg.entryID); err != nil {
		t.Fatal(err)
	}
	restored.view.Frame()
	restored.click(t, "预览附件 note.txt")
	restored.click(t, "复制附件全文")
	if restored.view.Clipboard() != uiAttachmentNote {
		t.Fatal("replayed attachment preview lost its contents")
	}
	restored.view.Key(0, ui.KeyEscape)
	var oldMessage *message
	for _, candidate := range restored.chat.messages {
		if candidate.mine && candidate.text == uiHoldPrompt {
			oldMessage = candidate
		}
	}
	if oldMessage == nil || oldMessage.entryID == "" {
		t.Fatal("history message for deletion missing")
	}
	oldEntry := oldMessage.entryID
	if err := restored.chat.LocateMessage(oldEntry); err != nil {
		t.Fatal(err)
	}
	restored.view.Frame()
	if _, found := restored.view.Find("链接消息"); !found {
		t.Fatal("entry link did not locate the history message")
	}
	restored.click(t, fmt.Sprintf("消息操作 %d", oldMessage.id))
	restored.click(t, "删除消息")
	restored.click(t, "确认删除消息")
	restored.wait(t, "delete in read-only history", func() bool { return !restored.chat.messageDeleteBusy && !restored.chat.history.loading })
	if !restored.chat.history.only || restored.chat.runActive {
		t.Fatal("history deletion resumed an Agent")
	}
	for _, candidate := range restored.chat.messages {
		if candidate.entryID == oldEntry {
			t.Fatal("history deletion retained the message")
		}
	}
	restored.click(t, "会话工具")
	restored.click(t, "在对话中查找")
	restored.view.Frame()
	restored.view.Type(uiDenied)
	restored.view.Frame()
	if _, ok := restored.view.Find("当前查找结果"); !ok || !restored.chat.history.only || restored.chat.runActive {
		t.Fatal("searching a persisted reply must locate it without resuming the Agent")
	}
	restored.view.Key(0, ui.KeyEscape)
	restored.chat.SetDefaultModel("ui-fixture/text")
	restored.click(t, "继续此会话")
	restored.ready(t)
	if restored.chat.sessionModel != "ui-fixture/local2" {
		t.Fatalf("cold resume lost saved model controls: %s / %s", restored.chat.sessionModel, restored.chat.thinkingLevel)
	}
	if restored.chat.history.only || !restored.view.HasText(uiDenied) {
		t.Fatal("SDK replay did not restore the live transcript")
	}
	var restoredReply *message
	for _, candidate := range restored.chat.messages {
		if candidate.entryID == reply.entryID {
			restoredReply = candidate
		}
	}
	if restoredReply == nil {
		t.Fatal("persisted reply identity missing")
	}
	if err := restored.chat.LocateMessage(restoredReply.entryID); err != nil {
		t.Fatal(err)
	}
	restored.view.Frame()
	restored.click(t, fmt.Sprintf("消息操作 %d", restoredReply.id))
	restored.click(t, "删除消息")
	restored.view.Frame()
	restored.click(t, "取消删除消息")
	if !restored.view.HasText(uiDenied) {
		t.Fatal("cancel removed reply")
	}
	restored.click(t, fmt.Sprintf("消息操作 %d", restoredReply.id))
	restored.click(t, "删除消息")
	restored.click(t, "确认删除消息")
	restored.wait(t, "delete message", func() bool { return !restored.chat.messageDeleteBusy })
	if restored.view.HasText(uiDenied) {
		t.Fatal("deleted reply remained visible")
	}
	deletedHistory, err := restoredClient.ReadSession(ctx, protocol.ReadSessionRequest{ProjectRoot: project, SessionID: sessionID, Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(deletedHistory.Events, func(e protocol.Event) bool { return e.EntryID == reply.entryID }) {
		t.Fatal("deleted reply remained in persisted history")
	}
	restored.send(t, uiAutoPrompt)
	restored.terminal(t, "succeeded", uiAutoReply)
	restored.manager.archiveSession(restored.chat, project, sessionID, true, nil)
	restored.wait(t, "archive before cold sidebar open", func() bool { return restored.chat.archived && !restored.manager.archiving[sessionID] })
	restored.manager.Close()
	reopened, reopenedClient := dialSDKUI(t, ctx, want)
	defer reopened.manager.Close()
	reopened.mount(reopened.manager.Open(project, "", nil))
	reopened.ready(t)
	reopened.manager.Refresh(project)
	reopened.wait(t, "load archived sidebar", func() bool {
		return reopened.manager.refreshing[project] == 0 && slices.ContainsFunc(reopened.chat.archivedSessions, func(s sessionMeta) bool { return s.id == sessionID })
	})
	searchOrigin := reopened.chat
	searchOrigin.input = "搜索前的草稿"
	searchOrigin.OpenNavigationSearch(uiRenamedTitle)
	reopened.wait(t, "search cold archived conversation", func() bool {
		return !searchOrigin.historySearch.loading && slices.ContainsFunc(searchOrigin.historySearch.rows, func(s sessionMeta) bool { return s.id == sessionID && s.archived })
	})
	search := ui.NewTester(func(c *ui.Context) { searchOrigin.NavigationSearch(c) }, 800, 700)
	search.Frame()
	if err := search.Click("会话 " + uiRenamedTitle); err != nil {
		t.Fatal(err)
	}
	reopened.ready(t)
	reopened.view.Frame()
	if reopened.chat.sessionID != sessionID || reopened.chat.history.only || !reopened.chat.archived || searchOrigin.input != "搜索前的草稿" {
		t.Fatal("search did not open the archived conversation for composing without losing the other draft")
	}
	reopened.show(searchOrigin)
	archivedSidebar := ui.NewTester(func(c *ui.Context) { reopened.chat.SidebarFilteredSessions(c, "", "archived") }, 320, 600)
	archivedSidebar.Frame()
	if err := archivedSidebar.Click("会话 " + uiRenamedTitle); err != nil {
		t.Fatal(err)
	}
	reopened.ready(t)
	reopened.view.Frame()
	if reopened.chat.sessionID != sessionID || reopened.chat.history.only || !reopened.chat.archived {
		t.Fatal("archived sidebar did not open the existing composer without restoring")
	}
	reopened.send(t, uiAutoPrompt)
	reopened.terminal(t, "succeeded", uiAutoReply)
	reopened.wait(t, "accepted message restores archive", func() bool { return !reopened.chat.archived && !reopened.manager.archiving[sessionID] })
	listAfterSend, err := reopenedClient.ListSessions(ctx, protocol.ListSessionsRequest{ProjectRoot: project, Archive: "all"})
	if err != nil || !slices.ContainsFunc(listAfterSend.Sessions, func(s protocol.SessionInfo) bool { return s.ID == sessionID && !s.Archived }) {
		t.Fatalf("accepted prompt did not persist restore: %v", err)
	}
	replay, err := reopenedClient.ReadSession(ctx, protocol.ReadSessionRequest{ProjectRoot: project, SessionID: sessionID, Limit: 50})
	if err != nil || slices.ContainsFunc(replay.Events, func(e protocol.Event) bool { return e.EntryID == reply.entryID }) {
		t.Fatalf("deleted reply reappeared after restart: %v", err)
	}
	previous := reopened.chat
	previous.input = "原会话的草稿"
	previous.NewIndependentSession()
	reopened.ready(t)
	independentID := reopened.chat.sessionID
	if independentID == sessionID || reopened.chat.ActiveSessionGroup() != "" || previous.input != "原会话的草稿" {
		t.Fatal("new independent session lost grouping or previous draft")
	}
	reopened.send(t, uiAutoPrompt)
	reopened.terminal(t, "succeeded", uiAutoReply)
	listIndependent, err := reopenedClient.ListSessions(ctx, protocol.ListSessionsRequest{ProjectRoot: project, Archive: "all"})
	if err != nil || !slices.ContainsFunc(listIndependent.Sessions, func(s protocol.SessionInfo) bool {
		return s.ID == independentID && s.GroupRoot != nil && *s.GroupRoot == ""
	}) {
		t.Fatalf("independent group did not persist: %v", err)
	}
}
