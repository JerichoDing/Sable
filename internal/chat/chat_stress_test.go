package chat

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/protocol"
)

func TestLongSessionStress50KBStreamConcurrentFailedToolsAndConsecutiveApprovals(t *testing.T) {
	ch := New("")
	baseTime := time.Date(2026, 11, 25, 7, 0, 0, 0, time.UTC)
	now := baseTime
	ch.clock = func() time.Time { return now }
	ch.SetDisplayPreferences(DisplayPreferences{ShowThinking: true, BubbleWidth: 80, ContentFontSize: 14, CodeFontSize: 13})
	ch.input = "待发草稿：权限确认期间不应丢失"

	// Seed 20 prior turns so TurnRail and virtualized list are exercised heavily.
	nextID := 1
	for turn := 1; turn <= 20; turn++ {
		ch.messages = append(ch.messages,
			&message{id: nextID, mine: true, done: true, at: baseTime.Add(time.Duration(turn) * time.Minute), text: fmt.Sprintf("第 %d 轮排查任务：检查构建日志与样式回归", turn)},
			&message{id: nextID + 1, mine: false, done: true, at: baseTime.Add(time.Duration(turn)*time.Minute + 15*time.Second), text: fmt.Sprintf("第 %d 轮回复：已定位并验证关键状态矩阵。", turn)},
		)
		nextID += 2
	}
	ch.nextID = nextID

	// Start a live heavy assistant turn: long reasoning + 10 concurrent/failed tools + 50KB Markdown stream.
	ch.handleEvent(protocol.Event{Type: protocol.EventMessageStart, Role: "assistant"})
	longThinking := strings.Repeat("先逐层核对 token 对比度、焦点归还、IME 组合态保护与窄窗换行。\n\n", 80)
	ch.handleEvent(protocol.Event{Type: protocol.EventThinkingDelta, Text: longThinking})

	// 10 tools: 3 failed with large error dumps, 2 running (one slow > 45s), 5 succeeded.
	bigErr := strings.Repeat("FAIL internal/app/stress_case.go:142: assertion mismatch stack line\n", 180)
	for i := 1; i <= 10; i++ {
		id := fmt.Sprintf("tc-%d", i)
		name := "bash"
		if i%3 == 0 {
			name = "read_file"
		}
		ch.handleEvent(protocol.Event{
			Type:       protocol.EventToolStart,
			ToolCallID: id,
			ToolName:   name,
			ToolInput:  fmt.Sprintf(`{"command":"go test ./internal/pkg%d/..."}`, i),
		})
	}
	// Backdate running slow tool tc-1 by 60s to trigger the slow-tool hint.
	last := ch.messages[len(ch.messages)-1]
	if len(last.tools) > 0 {
		last.tools[0].startedAt = now.Add(-60 * time.Second)
	}
	for i := 3; i <= 10; i++ {
		id := fmt.Sprintf("tc-%d", i)
		if i <= 5 {
			ch.handleEvent(protocol.Event{Type: protocol.EventToolEnd, ToolCallID: id, ToolResult: bigErr, ToolIsError: true})
		} else {
			ch.handleEvent(protocol.Event{Type: protocol.EventToolEnd, ToolCallID: id, ToolResult: "ok 12ms"})
		}
	}

	tt := ui.NewTester(ch.View, 1180, 760)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true, TextScale: 1})
	tt.SetDark(true)
	tt.Frame()

	// Stream ~50KB of Markdown across 400 chunks and verify frames stay responsive and clean.
	chunk := "## 分节验证报告\n\n- 已核对明暗主题对比度与语义边框。\n\n```go\nfunc verify(v int) bool { return v > 0 }\n```\n\n"
	streamStart := time.Now()
	for i := 0; i < 400; i++ {
		ch.handleEvent(protocol.Event{Type: protocol.EventMessageDelta, Text: chunk})
		if i%40 == 39 {
			tt.Frame()
		}
	}
	if len(last.text) < 48*1024 {
		t.Fatalf("expected ~50KB streamed text, got %d bytes", len(last.text))
	}
	if elapsed := time.Since(streamStart); elapsed > 10*time.Second {
		t.Fatalf("50KB streaming UI stress took too long: %v", elapsed)
	}

	// Scroll back to the start of the long reply, expand a failed tool with a huge
	// stack dump, and verify its summary badge & height-bounded detail box render cleanly.
	last.toolsExpanded = true
	last.toolsExpandedSet = true
	last.expandedToolID = "tc-3"
	ch.list.ScrollTo(ch.msgFirstRow[len(ch.messages)-1], ui.Start)
	tt.Frame()
	if !tt.HasText("3 失败") {
		t.Fatal("failed tool summary badge missing under concurrent failures")
	}
	ch.list.ScrollToEnd()
	tt.Frame()

	// Verify TurnRail is visible in wide viewport and hidden in narrow viewport.
	if _, ok := tt.Find("消息轮次导航"); !ok {
		t.Fatal("TurnRail should render in wide multi-turn session")
	}
	if dir := os.Getenv("SABLE_STRESS_VERIFY_DIR"); dir != "" {
		saveStressPNG(t, dir, "stress-chat-dark-wide.png", tt)
	}

	// Consecutive approval -> question modals must stay within bounds and retain composer draft.
	ch.perm = &permissionRequest{
		id:        "perm-1",
		toolName:  "bash",
		toolInput: strings.Repeat("go test ./internal/app -count=5 && ", 20),
	}
	tt.Frame()
	permCard, ok := tt.Find("执行授权")
	if !ok || permCard.Y+permCard.H > 760 {
		t.Fatalf("permission approval modal clipped or missing: %+v ok=%v", permCard, ok)
	}
	if err := tt.Click("允许"); err != nil {
		t.Fatalf("click allow on permission modal: %v", err)
	}
	tt.Frame()
	if ch.perm != nil {
		t.Fatal("permission modal did not clear after allow")
	}

	// Immediately follow with a multi-question approval modal.
	ch.onQuestionRequest(protocol.Event{
		Type:       protocol.EventQuestionRequest,
		QuestionID: "q-1",
		Questions: []protocol.Question{
			{
				Header:   "阶段确认",
				Question: "选择下一轮优先项？",
				Options: []protocol.QuestionOption{
					{Label: "收敛老控件", Description: "统一至基础组件层"},
					{Label: "长会话压测", Description: "验证 50KB 流式与并发工具失败"},
				},
			},
		},
	})
	tt.Frame()
	if err := tt.Click("question-opt-1-收敛老控件"); err != nil {
		t.Fatalf("select question option: %v", err)
	}
	tt.Frame()
	if err := tt.Click("question-submit"); err != nil {
		t.Fatalf("submit question modal: %v", err)
	}
	tt.Frame()
	if ch.question != nil {
		t.Fatal("question modal did not clear after submit")
	}
	if ch.input != "待发草稿：权限确认期间不应丢失" {
		t.Fatalf("composer draft lost across consecutive modals: %q", ch.input)
	}

	// Finish remaining tools and end session; verify zero leftover animation frames.
	ch.handleEvent(protocol.Event{Type: protocol.EventToolEnd, ToolCallID: "tc-1", ToolResult: "done"})
	ch.handleEvent(protocol.Event{Type: protocol.EventToolEnd, ToolCallID: "tc-2", ToolResult: "done"})
	ch.handleEvent(protocol.Event{Type: protocol.EventSessionEnd})
	tt.Frame()
	if tt.FramePending() {
		t.Fatal("settled 50KB session with ReduceMotion still requested animation frames")
	}

	// Narrow viewport check: TurnRail hides cleanly, composer remains inside bounds.
	narrow := ui.NewTester(ch.ViewCompact, 440, 760)
	narrow.SetPreferences(ui.Preferences{ReduceMotion: true, TextScale: 1})
	narrow.SetDark(false)
	narrow.Frame()
	if _, ok := narrow.Find("消息轮次导航"); ok {
		t.Fatal("TurnRail must hide on narrow chat viewport")
	}
	if r, ok := narrow.Find("消息输入"); !ok || r.X+r.W > 440 || r.Y+r.H > 760 {
		t.Fatalf("composer clipped on narrow viewport: %+v ok=%v", r, ok)
	}
	if dir := os.Getenv("SABLE_STRESS_VERIFY_DIR"); dir != "" {
		saveStressPNG(t, dir, "stress-chat-light-narrow.png", narrow)
	}
}

func saveStressPNG(t *testing.T, dir, name string, tt *ui.Tester) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}
