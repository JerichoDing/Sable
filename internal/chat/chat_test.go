// chat 包测试。按 AGENTS.md 测试规范：只测会坏的行为——事件驱动的
// 消息状态机（v1 事件面）、压测载荷、渲染路径与中文 IME、会话管理。
package chat

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/sessions"
)

// feedEvent 直接向状态机注入事件（不经 sidecar；连接层已有 pi 包
// 集成测试覆盖）。
func feedEvent(ch *Chat, e protocol.Event) {
	switch e.Type {
	case protocol.EventMessageStart:
		ch.onMessageStart(e)
	case protocol.EventMessageDelta:
		ch.onDelta(e)
	case protocol.EventThinkingDelta:
		ch.onThinking(e)
	case protocol.EventToolStart:
		ch.onToolStart(e)
	case protocol.EventToolUpdate:
		ch.onToolUpdate(e)
	case protocol.EventToolEnd:
		ch.onToolEnd(e)
	case protocol.EventMessageEnd:
		ch.onMessageEnd(e)
	case protocol.EventPermissionRequest:
		ch.onPermissionRequest(e)
	case protocol.EventQuestionRequest:
		ch.onQuestionRequest(e)
	case protocol.EventAgentEnd:
		ch.onAgentEnd(e)
	case protocol.EventSessionEnd:
		ch.onSessionEnd(e)
	case protocol.EventCompactionStart:
		ch.onCompactionStart(e)
	case protocol.EventCompactionEnd:
		ch.onCompactionEnd(e)
	}
}

// TestEventStateMachine 验证 v1 事件面 → 消息状态机：
// assistant 占位、thinking、工具卡片生命周期、message-end 全文兜底、
// session-end 收尾与错误呈现、user echo 去重。
func TestEventStateMachine(t *testing.T) {
	ch := New("")
	ch.appendUser("读一下 notes.txt", nil)
	// sidecar 会回发 user echo（message-start user）——不得产生新消息。
	feedEvent(ch, protocol.Event{Type: protocol.EventMessageStart, Role: "user"})

	feedEvent(ch, protocol.Event{Type: protocol.EventAgentStart})
	feedEvent(ch, protocol.Event{Type: protocol.EventMessageStart, Role: "assistant"})
	feedEvent(ch, protocol.Event{Type: protocol.EventThinkingDelta, Text: "先找文件…"})
	feedEvent(ch, protocol.Event{Type: protocol.EventToolStart, ToolCallID: "t1", ToolName: "read", ToolInput: `{"path":"notes.txt"}`})
	feedEvent(ch, protocol.Event{Type: protocol.EventToolUpdate, ToolCallID: "t1", ToolResult: `{"partial":true}`})
	feedEvent(ch, protocol.Event{Type: protocol.EventToolEnd, ToolCallID: "t1", ToolResult: `{"lines":3}`})
	feedEvent(ch, protocol.Event{Type: protocol.EventMessageDelta, Text: "内容"})
	feedEvent(ch, protocol.Event{Type: protocol.EventMessageDelta, Text: "如下"})
	feedEvent(ch, protocol.Event{Type: protocol.EventMessageEnd, Role: "assistant", Text: "内容如下：\n\n```go\nx\n```"})
	feedEvent(ch, protocol.Event{Type: protocol.EventAgentEnd})

	if len(ch.messages) != 2 {
		t.Fatalf("user echo duplicated or assistant missing: %d messages", len(ch.messages))
	}
	m := ch.messages[1]
	if m.done {
		t.Fatal("message done before session-end")
	}
	if m.thinking != "先找文件…" {
		t.Fatalf("thinking: %q", m.thinking)
	}
	if len(m.tools) != 1 || m.tools[0].state != toolDone || m.tools[0].name != "read" {
		t.Fatalf("tool card: %+v", m.tools)
	}
	if m.text != "内容如下：\n\n```go\nx\n```" {
		t.Fatalf("message-end full text not applied: %q", m.text)
	}

	// 错误终态。
	feedEvent(ch, protocol.Event{Type: protocol.EventSessionEnd, Error: "boom"})
	if !m.done || !strings.Contains(m.text, "boom") {
		t.Fatalf("session-end error not surfaced: %+v", m)
	}
}

// TestToolErrorState 验证工具失败态。
func TestToolErrorState(t *testing.T) {
	ch := New("")
	ch.messages = append(ch.messages, &message{mine: true, text: "q", done: true}, &message{})
	feedEvent(ch, protocol.Event{Type: protocol.EventToolStart, ToolCallID: "e1", ToolName: "bash"})
	feedEvent(ch, protocol.Event{Type: protocol.EventToolEnd, ToolCallID: "e1", ToolName: "bash", ToolIsError: true, ToolResult: "exit 1"})
	tc := ch.messages[1].tools[0]
	if tc.state != toolError {
		t.Fatalf("want toolError, got %d", tc.state)
	}
}

type testAgentOutputSink struct {
	starts  []string
	updates []string
	finish  string
}

func (s *testAgentOutputSink) Start(_ string, id string, command string) {
	s.starts = append(s.starts, id+":"+command)
}
func (s *testAgentOutputSink) Update(_ string, id string, output string, _ bool) {
	s.updates = append(s.updates, id+":"+output)
}
func (s *testAgentOutputSink) Finish(_ string, id string, output string, failed bool, _ bool, _ string) {
	s.finish = id + ":" + output
	if !failed {
		s.finish += ":ok"
	}
}

func TestAgentShellOutputProjection(t *testing.T) {
	ch := New("")
	sink := &testAgentOutputSink{}
	ch.SetAgentOutput(sink)
	ch.sessionID = "session-agent"
	ch.messages = append(ch.messages, &message{mine: true, text: "q", done: true}, &message{})

	feedEvent(ch, protocol.Event{Type: protocol.EventToolStart, SessionID: "session-agent", ToolCallID: "bash-1", ToolName: "bash", ToolInput: `{"command":"printf hi"}`})
	feedEvent(ch, protocol.Event{Type: protocol.EventToolUpdate, SessionID: "session-agent", ToolCallID: "bash-1", ToolName: "bash", ToolResult: `{"content":[{"type":"text","text":"hi"}]}`})
	feedEvent(ch, protocol.Event{Type: protocol.EventToolEnd, SessionID: "session-agent", ToolCallID: "bash-1", ToolName: "bash", ToolResult: `{"content":[{"type":"text","text":"hi\n"}]}`})

	tc := ch.messages[1].tools[0]
	if tc.result != "hi\n" || tc.state != toolDone {
		t.Fatalf("bash result projection = %+v", tc)
	}
	if len(sink.starts) != 1 || sink.starts[0] != "bash-1:printf hi" {
		t.Fatalf("sink starts = %v", sink.starts)
	}
	if len(sink.updates) != 1 || sink.updates[0] != "bash-1:hi" || sink.finish != "bash-1:hi\n:ok" {
		t.Fatalf("sink lifecycle = starts %v updates %v finish %q", sink.starts, sink.updates, sink.finish)
	}
}

func TestAgentShellUpdateReplacesInsteadOfAppending(t *testing.T) {
	ch := New("")
	ch.messages = append(ch.messages, &message{})
	feedEvent(ch, protocol.Event{Type: protocol.EventToolStart, ToolCallID: "bash-2", ToolName: "bash"})
	feedEvent(ch, protocol.Event{Type: protocol.EventToolUpdate, ToolCallID: "bash-2", ToolName: "bash", ToolResult: `{"content":[{"type":"text","text":"first"}]}`})
	feedEvent(ch, protocol.Event{Type: protocol.EventToolUpdate, ToolCallID: "bash-2", ToolName: "bash", ToolResult: `{"content":[{"type":"text","text":"first\nsecond"}]}`})
	if got := ch.messages[0].tools[0].result; got != "first\nsecond" {
		t.Fatalf("tool update was appended instead of replaced: %q", got)
	}
}

// TestResend 验证重发：截断最后一条 user 之后的消息并重发。
func TestResend(t *testing.T) {
	ch := New("")
	fake := newFakeClient()
	ch.mu.Lock()
	ch.client = fake
	ch.sessionID = "s-r"
	ch.mu.Unlock()

	ch.appendUser("第一次", nil)
	ch.messages = append(ch.messages, &message{id: 99, text: "旧回复", done: true})
	ch.input = ""

	// resend 在流式中应无效。
	ch.messages = append(ch.messages, &message{text: "流式中"})
	before := len(ch.messages)
	ch.resend()
	if len(ch.messages) != before {
		t.Fatal("resend during streaming must be a no-op")
	}
	ch.messages = ch.messages[:len(ch.messages)-1]

	ch.resend()
	<-fake.prompted
	if len(ch.messages) != 2 || ch.messages[0].text != "第一次" {
		t.Fatalf("messages after resend: %+v", ch.messages)
	}
	if !ch.messages[1].mine == false && ch.messages[1].text != "" {
		t.Fatalf("reply placeholder: %+v", ch.messages[1])
	}
	// prompt 文本与原消息一致。
	if fake.lastPrompt() != "第一次" {
		t.Fatalf("resend prompt: %q", fake.lastPrompt())
	}
}

// TestAttachmentFlow 验证附件：prompt 拼接文件名标头与围栏正文。
func TestAttachmentFlow(t *testing.T) {
	ch := New("")
	fake := newFakeClient()
	ch.mu.Lock()
	ch.client = fake
	ch.sessionID = "s-a"
	ch.mu.Unlock()

	ch.pending = []attachment{{name: "a.go", content: "package main"}}
	ch.input = "看下这个文件"
	ch.send()
	<-fake.prompted

	got := fake.lastPrompt()
	if !strings.Contains(got, "**附件：a.go**") || !strings.Contains(got, "```go\npackage main") {
		t.Fatalf("attachment not inlined: %q", got)
	}
	if len(ch.pending) != 0 {
		t.Fatal("pending attachments not cleared")
	}
}

// TestSessionSwitching 验证会话切换：openSession 恢复同一 id、当前
// 会话高亮、流式中禁止切换。
func TestSessionSwitching(t *testing.T) {
	ch := New("")
	fake := newFakeClient()
	ch.mu.Lock()
	ch.client = fake
	ch.sessionID = "s-1"
	ch.mu.Unlock()
	ch.sessions = []sessionMeta{{id: "s-1", firstMessage: "一"}, {id: "s-2", firstMessage: "二"}}
	ch.markCurrent("s-1", true)

	// 流式中切换无效。
	ch.messages = append(ch.messages, &message{text: "流式"})
	ch.openSession("s-2")
	if ch.currentSessionID() != "s-1" {
		t.Fatal("switched during streaming")
	}
	ch.messages = nil

	ch.openSession("s-2")
	if ch.currentSessionID() != "s-2" || len(ch.messages) != 0 {
		t.Fatalf("switch failed: sid=%s messages=%d", ch.currentSessionID(), len(ch.messages))
	}
	if !ch.sessions[1].current || ch.sessions[0].current {
		t.Fatalf("current highlight wrong: %+v", ch.sessions)
	}
}

// TestStressDoc 验证压测载荷规模与分块 UTF-8 安全。
func TestStressDoc(t *testing.T) {
	if len(stressDoc) < 50*1024 {
		t.Fatalf("stress doc too small: %d bytes", len(stressDoc))
	}
	if !utf8.ValidString(stressDoc) {
		t.Fatal("stress doc not valid UTF-8")
	}
	for _, want := range []string{"```go", "| 列 A |", "- 列表项一", "**粗体**"} {
		if !strings.Contains(stressDoc, want) {
			t.Fatalf("stress doc missing %q", want)
		}
	}
	for chunk := range streamChunks("a你😀b", 2, time.Microsecond) {
		if !utf8.ValidString(chunk) {
			t.Fatalf("chunk not UTF-8 safe: %q", chunk)
		}
	}
}

// TestChatViewRenders 验证渲染路径：工具卡片/thinking/流式与完成态、
// 中文与代码块在两态下都呈现。
func TestChatViewRenders(t *testing.T) {
	ch := New("")
	tt := ui.NewTester(ch.View, 900, 640)

	tt.Frame()
	if welcome, ok := tt.Find("聊天欢迎区"); !ok || welcome.W <= 0 || welcome.H <= 0 {
		t.Fatal("empty conversation area is missing or collapsed")
	}

	m := &message{
		id:       2,
		text:     "好的：\n\n```go\nfunc f() {}\n```\n\n| a | b |\n|---|---|\n| 1 | 2 |",
		thinking: "思考内容",
		tools: []*toolCall{{
			id: "t1", name: "read", input: `{"path":"notes.txt"}`, state: toolDone,
		}},
		done: false,
	}
	ch.messages = append(ch.messages,
		&message{id: 1, mine: true, text: "写一个函数", done: true}, m)
	tt.Frame()
	if _, ok := tt.Find("聊天欢迎区"); ok {
		t.Fatal("empty conversation area remained after messages arrived")
	}
	// AtOnce reveal：无动画，首帧即全文。
	tt.Advance(600 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("写一个函数") || !tt.HasText("func f()") {
		t.Fatal("streaming markdown not rendered")
	}
	if !tt.HasText("read") {
		t.Fatal("tool card not rendered")
	}

	m.done = true
	tt.Frame()
	if !tt.HasText("func f()") {
		t.Fatal("finished markdown not rendered")
	}
}

// TestChatIMEInput 验证中文 IME：组合中不提交半截文本，
// 提交后输入框持中文，点发送入列。
func TestChatIMEInput(t *testing.T) {
	ch := New("")
	tt := ui.NewTester(ch.View, 900, 640)
	tt.Frame()

	tt.Compose("nihao", 5)
	tt.Frame()
	if strings.TrimSpace(ch.input) != "" {
		t.Fatalf("composition leaked into input: %q", ch.input)
	}
	tt.Compose("", 0)
	tt.Type("你好")
	tt.Frame()
	if ch.input != "你好" {
		t.Fatalf("committed text not in input: %q", ch.input)
	}

	fake := newFakeClient()
	ch.mu.Lock()
	ch.client = fake
	ch.sessionID = "s-ime"
	ch.mu.Unlock()

	if err := tt.Click("发送"); err != nil {
		t.Fatalf("click send: %v", err)
	}
	<-fake.prompted
	if len(ch.messages) != 2 || ch.messages[0].text != "你好" || !ch.messages[0].mine {
		t.Fatalf("messages after send: %+v", ch.messages)
	}
	if fake.lastPrompt() != "你好" {
		t.Fatalf("prompt sent %q", fake.lastPrompt())
	}
}

// fakeClient 是测试替身：记录 prompt 文本，prompted 收到到达信号。
type fakeClient struct {
	mu          sync.Mutex
	prompt      string
	prompted    chan struct{}
	questions   []protocol.ResolveQuestionRequest
	created     []string // CreateSession 的 projectRoot 记录（PP-07 断言）
	createdReqs []protocol.SessionRequest
}

func newFakeClient() *fakeClient { return &fakeClient{prompted: make(chan struct{}, 1)} }

func (f *fakeClient) lastPrompt() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.prompt
}

func (f *fakeClient) CreateSession(_ context.Context, req protocol.SessionRequest) (protocol.SessionResponse, error) {
	f.mu.Lock()
	f.created = append(f.created, req.ProjectRoot)
	f.createdReqs = append(f.createdReqs, req)
	f.mu.Unlock()
	if req.SessionID != "" {
		return protocol.SessionResponse{SessionID: req.SessionID}, nil
	}
	return protocol.SessionResponse{SessionID: "s-fake"}, nil
}

func (f *fakeClient) ListSessions(_ context.Context, _ protocol.ListSessionsRequest) (protocol.ListSessionsResponse, error) {
	return protocol.ListSessionsResponse{}, nil
}

func (f *fakeClient) Abort(_ context.Context, _ protocol.AbortRequest) error { return nil }
func (f *fakeClient) CompactSession(_ context.Context, _ protocol.CompactSessionRequest) (protocol.CompactionResult, error) {
	return protocol.CompactionResult{Summary: "fake summary", FirstKeptEntryID: "entry-1", TokensBefore: 100, EstimatedTokensAfter: 40}, nil
}
func (f *fakeClient) SetThinkingLevel(_ context.Context, req protocol.SetThinkingLevelRequest) (protocol.SetThinkingLevelResponse, error) {
	return protocol.SetThinkingLevelResponse{Level: req.Level, Available: []string{"off", "minimal", "low", "medium", "high"}}, nil
}

func (f *fakeClient) InstallSkill(_ context.Context, _ protocol.InstallSkillRequest) (protocol.InstallSkillResponse, error) {
	return protocol.InstallSkillResponse{}, nil
}
func (f *fakeClient) SetSkillEnabled(_ context.Context, _ protocol.SetSkillEnabledRequest) (protocol.SkillInfo, error) {
	return protocol.SkillInfo{}, nil
}
func (f *fakeClient) ListModels(_ context.Context) (protocol.ListModelsResponse, error) {
	return protocol.ListModelsResponse{}, nil
}

func (f *fakeClient) SetModelsConfig(_ context.Context, _ protocol.SetModelsConfigRequest) (protocol.ListModelsResponse, error) {
	return protocol.ListModelsResponse{}, nil
}

func (f *fakeClient) ResolvePermission(_ context.Context, _ protocol.ResolvePermissionRequest) error {
	return nil
}

func (f *fakeClient) ListDelegations(_ context.Context, _ protocol.ListDelegationsRequest) (protocol.ListDelegationsResponse, error) {
	return protocol.ListDelegationsResponse{}, nil
}

func (f *fakeClient) GetDelegationResults(_ context.Context, _ protocol.GetDelegationResultsRequest) (protocol.GetDelegationResultsResponse, error) {
	return protocol.GetDelegationResultsResponse{}, nil
}

func (f *fakeClient) StopDelegation(_ context.Context, _ string) (protocol.DelegationInfo, error) {
	return protocol.DelegationInfo{}, nil
}

func (f *fakeClient) ListSkills(_ context.Context, _ string) (protocol.ListSkillsResponse, error) {
	return protocol.ListSkillsResponse{}, nil
}

func (f *fakeClient) ListMCPServers(_ context.Context) (protocol.ListMCPServersResponse, error) {
	return protocol.ListMCPServersResponse{}, nil
}

func (f *fakeClient) ImportSession(_ context.Context, req protocol.ImportSessionRequest) (protocol.SessionResponse, error) {
	return protocol.SessionResponse{SessionID: "imported"}, nil
}

func (f *fakeClient) ListMemory(_ context.Context, _ protocol.ListMemoryRequest) (protocol.ListMemoryResponse, error) {
	return protocol.ListMemoryResponse{}, nil
}

func (f *fakeClient) GetMemoryPreferences(context.Context) (protocol.MemoryPreferences, error) {
	return protocol.MemoryPreferences{AutoRecall: true, GlobalLimit: 5000, ProjectLimit: 3500}, nil
}
func (f *fakeClient) SetMemoryPreferences(_ context.Context, p protocol.MemoryPreferences) (protocol.MemoryPreferences, error) {
	return p, nil
}

func (f *fakeClient) ReadMemory(_ context.Context, _ protocol.ReadMemoryRequest) (protocol.ReadMemoryResponse, error) {
	return protocol.ReadMemoryResponse{}, nil
}

func (f *fakeClient) WriteMemory(_ context.Context, _ protocol.WriteMemoryRequest) (protocol.WriteMemoryResponse, error) {
	return protocol.WriteMemoryResponse{}, nil
}

func (f *fakeClient) ArchiveMemory(_ context.Context, _ protocol.ArchiveMemoryRequest) error {
	return nil
}

func (f *fakeClient) ListTodos(context.Context, protocol.ListTodosRequest) (protocol.ListTodosResponse, error) {
	return protocol.ListTodosResponse{}, nil
}
func (f *fakeClient) CreateTodo(context.Context, protocol.CreateTodoRequest) (protocol.Todo, error) {
	return protocol.Todo{}, nil
}
func (f *fakeClient) UpdateTodo(context.Context, protocol.UpdateTodoRequest) (protocol.Todo, error) {
	return protocol.Todo{}, nil
}
func (f *fakeClient) CompleteTodo(context.Context, string) error { return nil }
func (f *fakeClient) ListCalendarEvents(context.Context, protocol.ListCalendarEventsRequest) (protocol.ListCalendarEventsResponse, error) {
	return protocol.ListCalendarEventsResponse{}, nil
}
func (f *fakeClient) CreateCalendarEvent(context.Context, protocol.CreateCalendarEventRequest) (protocol.CalendarEvent, error) {
	return protocol.CalendarEvent{}, nil
}
func (f *fakeClient) UpdateCalendarEvent(context.Context, protocol.UpdateCalendarEventRequest) (protocol.CalendarEvent, error) {
	return protocol.CalendarEvent{}, nil
}
func (f *fakeClient) ListReminders(context.Context) (protocol.ListRemindersResponse, error) {
	return protocol.ListRemindersResponse{}, nil
}
func (f *fakeClient) CreateReminder(context.Context, protocol.CreateReminderRequest) (protocol.PlanningReminder, error) {
	return protocol.PlanningReminder{}, nil
}
func (f *fakeClient) AckReminder(context.Context, string) error { return nil }
func (f *fakeClient) ListPlanningGroups(context.Context) (protocol.ListGroupsResponse, error) {
	return protocol.ListGroupsResponse{}, nil
}
func (f *fakeClient) CreatePlanningGroup(context.Context, protocol.CreateGroupRequest) (protocol.PlanningGroup, error) {
	return protocol.PlanningGroup{}, nil
}
func (f *fakeClient) ListPlanningTags(context.Context) (protocol.ListTagsResponse, error) {
	return protocol.ListTagsResponse{}, nil
}
func (f *fakeClient) CreatePlanningTag(context.Context, string) (protocol.PlanningTag, error) {
	return protocol.PlanningTag{}, nil
}

func (f *fakeClient) ResolveQuestion(_ context.Context, req protocol.ResolveQuestionRequest) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.questions = append(f.questions, req)
	return nil
}

func (f *fakeClient) SetMCPConfig(_ context.Context, _ []protocol.McpServerConfig) (protocol.ListMCPServersResponse, error) {
	return protocol.ListMCPServersResponse{}, nil
}

func (f *fakeClient) ReloadMCP(_ context.Context) (protocol.ListMCPServersResponse, error) {
	return protocol.ListMCPServersResponse{}, nil
}

func (f *fakeClient) ConnectMCPServer(_ context.Context, _ protocol.ConnectMCPServerRequest) (protocol.ListMCPServersResponse, error) {
	return protocol.ListMCPServersResponse{}, nil
}

func (f *fakeClient) HelloInfo() protocol.Hello {
	return protocol.Hello{SidecarVersion: "test", PiSDKVersion: "test", ProtocolVersion: protocol.ProtocolVersion}
}

func (f *fakeClient) Prompt(_ context.Context, req protocol.PromptRequest) error {
	f.mu.Lock()
	f.prompt = req.Text
	f.mu.Unlock()
	select {
	case f.prompted <- struct{}{}:
	default:
	}
	return nil
}

func (f *fakeClient) DeleteSession(_ context.Context, _ protocol.DeleteSessionRequest) error {
	return nil
}

func (f *fakeClient) Events() <-chan protocol.Event { return nil }

func (f *fakeClient) Close() error { return nil }

// TestHistoryReplayUserDedup 验证 user 消息回放去重：本地已有同文本
// 不重复；历史（本地没有）补完成态消息。
func TestHistoryReplayUserDedup(t *testing.T) {
	ch := New("")

	// 历史 user（本地无）：补。
	feedEvent(ch, protocol.Event{Type: protocol.EventMessageEnd, Role: "user", Text: "历史问题"})
	if len(ch.messages) != 1 || !ch.messages[0].mine || !ch.messages[0].done {
		t.Fatalf("history user not appended: %+v", ch.messages)
	}

	// 实时 echo（本地刚发同文本）：去重。
	feedEvent(ch, protocol.Event{Type: protocol.EventMessageEnd, Role: "user", Text: "历史问题"})
	if len(ch.messages) != 1 {
		t.Fatalf("echo duplicated user: %d", len(ch.messages))
	}

	// assistant 历史回放（message-end 全文）。
	feedEvent(ch, protocol.Event{Type: protocol.EventMessageStart, Role: "assistant"})
	feedEvent(ch, protocol.Event{Type: protocol.EventMessageEnd, Role: "assistant", Text: "历史回答"})
	if len(ch.messages) != 2 || ch.messages[1].text != "历史回答" {
		t.Fatalf("history assistant: %+v", ch.messages)
	}
}

// memStore 是测试用仓库（内存文件）。
type memStore struct{ dir string }

func (m *memStore) List() ([]sessions.Summary, error) {
	return []sessions.Summary{{ID: "p1", Title: "旧"}}, nil
}
func (m *memStore) Read(id string) ([]sessions.Message, error) {
	return []sessions.Message{
		{Role: "user", Text: "旧问题"},
		{Role: "assistant", Text: "旧回答", Thinking: "旧思考",
			Tools: []sessions.ToolUse{{ID: "t", Name: "lark", Input: "{}"}}},
	}, nil
}

// TestPilotReadOnly 验证旧会话只读浏览与输入禁用标记。
func TestPilotReadOnly(t *testing.T) {
	ch := New("")
	ch.pilotList = []pilotSession{{id: "p1", title: "旧"}}
	openStore = func() (pilotStore, error) { return &memStore{}, nil }
	defer func() { openStore = func() (pilotStore, error) { return sessions.DefaultStore() } }()
	if ch.pilotOpen != "" {
		t.Fatal("pilotOpen should start empty")
	}
	ch.openPilotSession("p1")
	if ch.pilotOpen != "p1" {
		t.Fatalf("pilotOpen: %q", ch.pilotOpen)
	}
	if len(ch.messages) != 2 || ch.messages[0].text != "旧问题" ||
		ch.messages[1].thinking != "旧思考" || len(ch.messages[1].tools) != 1 {
		t.Fatalf("pilot history: %+v", ch.messages)
	}
	// 只读浏览时新建会话应清除标记。
	fake := newFakeClient()
	ch.mu.Lock()
	ch.client = fake
	ch.sessionID = "s-x"
	ch.mu.Unlock()
	ch.NewSession()
	if ch.pilotOpen != "" {
		t.Fatal("pilotOpen not cleared on newSession")
	}
}

func TestPermissionPreviewPreservesSafetyInformation(t *testing.T) {
	preview := `{"action":"执行命令","command":"[命令已隐藏]","impact":"可能读写文件"}`
	got := formatPermissionPreview(preview)
	for _, part := range []string{"操作：执行命令", "命令：[命令已隐藏]", "影响：可能读写文件"} {
		if !strings.Contains(got, part) {
			t.Fatalf("missing %q in %q", part, got)
		}
	}
	unknown := `{"action":"执行","new_warning":"额外风险"}`
	if got := formatPermissionPreview(unknown); got != unknown {
		t.Fatalf("unknown safety field lost: %q", got)
	}
	malformed := `{"action":`
	if got := formatPermissionPreview(malformed); got != malformed {
		t.Fatalf("malformed preview lost: %q", got)
	}
}

type permissionRecorder struct {
	*fakeClient
	decisions chan protocol.ResolvePermissionRequest
}

func (f *permissionRecorder) ResolvePermission(_ context.Context, req protocol.ResolvePermissionRequest) error {
	f.decisions <- req
	return nil
}

// A displayed but as-yet-unconfirmed request does not grant permission. Only
// the confirm button may allow it; all other exits deny the same request.
func TestPermissionFlow(t *testing.T) {
	for _, action := range []string{"允许", "阻止", "escape", "backdrop"} {
		t.Run(action, func(t *testing.T) {
			client := &permissionRecorder{newFakeClient(), make(chan protocol.ResolvePermissionRequest, 1)}
			ch := New("")
			ch.client, ch.sessionID = client, "s-perm"
			feedEvent(ch, protocol.Event{Type: protocol.EventPermissionRequest, RequestID: "r1", ToolName: "write", ToolInput: `{"path":"x"}`})
			tt := ui.NewTester(ch.View, 900, 640)
			tt.Frame()
			if ch.perm == nil || !tt.HasText("工具执行确认") || !tt.HasText("write") {
				t.Fatal("request did not remain pending for human input")
			}
			select {
			case req := <-client.decisions:
				t.Fatalf("rendering dispatched a decision: %+v", req)
			default:
			}
			switch action {
			case "escape":
				tt.Key(0, ui.KeyEscape)
			case "backdrop":
				tt.ClickAt(4, 320)
			default:
				if err := tt.Click(action); err != nil {
					t.Fatal(err)
				}
			}
			tt.Frame()
			if ch.perm != nil {
				t.Fatal("decision did not clear the pending request")
			}
			select {
			case req := <-client.decisions:
				if req.Allow != (action == "允许") || req.SessionID != "s-perm" || req.RequestID != "r1" || (req.Reason == "") != req.Allow {
					t.Fatalf("%s resolved the wrong verdict or request: %+v", action, req)
				}
			case <-time.After(time.Second):
				t.Fatal("dialog closed without resolving the pending RPC")
			}
		})
	}
}

// TestMathMermaidFallback 验证 R-M3.6 决策的降级行为：数学与 Mermaid
// 显示源码（未接渲染器时不炸、内容可见）。
func TestMathMermaidFallback(t *testing.T) {
	ch := New("")
	tt := ui.NewTester(ch.View, 900, 640)
	src := "公式 $$A = \\pi r^2$$ 与流程图：\n\n```mermaid\ngraph TD; A-->B;\n```\n"
	ch.messages = append(ch.messages,
		&message{id: 1, mine: true, text: "画图", done: true},
		&message{id: 2, text: src, done: true})
	tt.Advance(600 * time.Millisecond)
	tt.Frame()
	// TeX 源码与 mermaid 源码均以文本呈现（降级口径）。
	if !tt.HasText("A = \\pi r^2") && !tt.HasText("pi r") {
		t.Fatal("math source not visible")
	}
	if !tt.HasText("graph TD") {
		t.Fatal("mermaid source not visible")
	}
}

func (f *fakeClient) InspectProvider(_ context.Context, _ protocol.InspectProviderRequest) (protocol.InspectProviderResponse, error) {
	return protocol.InspectProviderResponse{}, nil
}

func (f *fakeClient) SubscriptionAuth(_ context.Context, _ protocol.SubscriptionAuthRequest) (protocol.SubscriptionAuthResponse, error) {
	return protocol.SubscriptionAuthResponse{}, nil
}

func (f *fakeClient) ReadSkill(context.Context, protocol.SkillDocumentRequest) (protocol.SkillDocument, error) {
	return protocol.SkillDocument{}, nil
}
func (f *fakeClient) SaveSkill(context.Context, protocol.SaveSkillRequest) (protocol.SkillDocument, error) {
	return protocol.SkillDocument{}, nil
}
