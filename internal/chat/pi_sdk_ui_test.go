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
	uiPartial        = "Partial local model reply"
	uiDenied         = "Local reply after denied write"
	uiReadOnly       = "Read only tools confirmed"
	uiTitle          = "Fixture write approval"
	uiWritePath      = "approval-fixture.txt"
	uiAttachmentNote = "fixture note supplied by file drop"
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
		if r.URL.Path != "/v1/chat/completions" || json.NewDecoder(r.Body).Decode(&body) != nil || body.Model != "local" || !body.Stream || len(body.Messages) == 0 {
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
			if !strings.Contains(content, "请 @bot "+uiWritePrompt) || !strings.Contains(content, uiAttachmentNote) || !strings.Contains(content, "data:image/png;base64,") {
				http.Error(w, "missing dropped text or image in the model request", http.StatusBadRequest)
				return
			}
			args, _ := json.Marshal(map[string]string{"path": uiWritePath, "content": "fixture"})
			call := map[string]any{"index": 0, "id": "ui-write", "type": "function", "function": map[string]string{"name": "write", "arguments": string(args)}}
			chunk(map[string]any{"tool_calls": []any{call}}, "tool_calls")
		case last.Role == "tool" && last.ToolCallID == "ui-write":
			chunk(map[string]string{"content": uiDenied}, "stop")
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
			t.Fatalf("%s: %v (last outcome %q)", phase, d.ctx.Err(), d.chat.lastOutcome)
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
		t.Fatalf("run ended with %q; want %q and rendered reply %q", d.chat.lastOutcome, outcome, reply)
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
	const catalog = `{"providers":{"ui-fixture":{"models":[{"id":"local","name":"Local vision fixture","reasoning":true,"compat":{"supportsReasoningEffort":true},"input":["text","image"]},{"id":"text","name":"Local text fixture","input":["text"]}]}}}`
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
	editor, ok := d.view.Find("消息输入")
	if !ok || !d.view.DropFiles(editor.X+editor.W/2, editor.Y+editor.H/2, photo, note) {
		t.Fatal("composer did not accept the file drop")
	}
	d.wait(t, "show dropped attachment cards", func() bool { return len(d.chat.pending) == 2 && d.chat.composer.loading == 0 })
	d.click(t, "消息输入")
	d.view.Type("请 @bo")
	d.click(t, "@bot · Sable（当前助手）")
	d.view.Type(uiWritePrompt)
	d.click(t, "发送")
	d.wait(t, "show real write approval", func() bool { _, ok := d.view.Find("阻止"); return ok })
	d.click(t, "阻止")
	d.terminal(t, "succeeded", uiDenied)
	// Drain the end-of-turn listing before releasing the provider. Only the
	// later metadata notification can refresh the sidebar with the new name.
	d.manager.Refresh(project)
	d.wait(t, "unnamed directory entry", func() bool {
		return d.manager.refreshing[project] == 0 && d.chat.currentTitle() != uiTitle
	})
	close(releaseTitle)
	sidebar := ui.NewTester(func(c *ui.Context) { d.chat.SidebarSessions(c, "") }, 320, 600)
	d.wait(t, "generated title in workspace sidebar", func() bool {
		sidebar.Frame()
		_, found := sidebar.Find("会话 " + uiTitle)
		return found && d.chat.currentTitle() == uiTitle
	})
	if titleRequests.Load() != 1 {
		t.Fatalf("title model calls = %d, want one", titleRequests.Load())
	}
	if _, err := os.Stat(filepath.Join(project, uiWritePath)); !os.IsNotExist(err) {
		t.Fatalf("denied path should not exist: %v", err)
	}

	d.click(t, "会话工具")
	d.click(t, "计划模式")
	d.ready(t)
	d.send(t, uiPlanPrompt)
	d.terminal(t, "succeeded", uiReadOnly)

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
	restored, _ := dialSDKUI(t, ctx, want)
	restored.mount(restored.manager.Inspect(project, sessionID))
	restored.wait(t, "read persisted title and transcript", func() bool {
		return !restored.chat.history.loading && restored.chat.currentTitle() == uiTitle
	})
	if !restored.view.HasText(uiDenied) {
		t.Fatalf("persisted reply missing: %s", restored.chat.history.err)
	}
	msg := restored.chat.lastUser()
	if msg == nil || !strings.Contains(msg.text, uiAttachmentNote) || len(msg.files) != 1 || msg.files[0].preview == nil {
		t.Fatal("reopened history lost the attached note or image preview")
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
	if restored.chat.sessionModel != "ui-fixture/local" || restored.chat.thinkingLevel != "high" {
		t.Fatalf("cold resume lost saved model controls: %s / %s", restored.chat.sessionModel, restored.chat.thinkingLevel)
	}
	if restored.chat.history.only || !restored.view.HasText(uiDenied) {
		t.Fatal("SDK replay did not restore the live transcript")
	}
}
