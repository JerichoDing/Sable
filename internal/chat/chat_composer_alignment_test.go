package chat

import (
	"fmt"
	"math"
	"os/exec"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"sable/internal/protocol"
	"sable/internal/theme"
)

// Typing and attaching files must never relocate actions into the writing area.
func TestComposerWelcomeAndConversationToolbars(t *testing.T) {
	for _, width := range []int{280, 375, 900} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d/dark=%v", width, dark), func(t *testing.T) {
				ch := New("deepseek/flash")
				ch.sessionID = "fixture"
				ch.SetModels([]protocol.ModelInfo{{ID: "deepseek/flash", Name: "DeepSeek V4 Flash"}})
				tt := ui.NewTester(ch.ViewCompact, width, 580)
				tt.SetDark(dark)
				check := func(welcome bool) {
					t.Helper()
					tt.Frame()
					rect := func(label string) ui.Rect { return auditInside(t, tt, label, float32(width), 580) }
					card, editor := rect("composer-card"), rect("消息输入")
					left, mode, model, mic, send := rect("添加"), rect("模式 自动"), rect("模型 DeepSeek V4 Flash"), rect("语音输入不可用"), rect("发送")
					minH := theme.ChatComposerHeight
					if welcome {
						minH = theme.WelcomeComposerHeight
					}
					if card.H < minH || card.H > minH+2 && len(ch.pending) == 0 && !strings.Contains(ch.input, "\n") || editor.W < card.W-2*(theme.Space3+theme.ChatGlassBorder) || editor.Y+editor.H > left.Y+1 {
						t.Fatalf("writing area: card=%+v editor=%+v tools=%+v", card, editor, left)
					}
					buttons := []ui.Rect{left, mode, model, mic, send}
					for i, b := range buttons {
						if b.X < card.X || b.X+b.W > card.X+card.W+1 || b.W <= 0 || math.Abs(float64(b.Y+b.H/2-left.Y-left.H/2)) > 1 || i > 0 && buttons[i-1].X+buttons[i-1].W > b.X+1 {
							t.Fatalf("toolbar alignment at %d: %+v", width, buttons)
						}
					}
					if _, ok := tt.Find("会话用量栏"); ok == welcome {
						t.Fatal("wrong footer for conversation state")
					}
				}
				check(true)
				if err := tt.Click("消息输入"); err != nil {
					t.Fatal(err)
				}
				tt.Type("保留草稿")
				ch.messages = []*message{{id: 1, mine: true, text: "上一轮", done: true}}
				check(false)
				ch.pending = []attachment{{name: "context.txt"}}
				check(false)
				if ch.input != "保留草稿" || !tt.Focused("消息输入") {
					t.Fatal("layout change lost draft or editor focus")
				}
			})
		}
	}
}

func TestWelcomeBranchFollowsDraftProject(t *testing.T) {
	root, plain := t.TempDir(), t.TempDir()
	if out, err := exec.Command("git", "-C", root, "init", "-b", "ui-test-branch").CombinedOutput(); err != nil {
		t.Fatalf("git init: %s: %v", out, err)
	}
	ch := New("")
	ch.groupRoot = &root
	tt := ui.NewTester(ch.ViewCompact, 375, 580)
	tt.Frame()
	if _, ok := tt.Find("当前分支 ui-test-branch"); !ok {
		t.Fatal("missing project branch")
	}
	ch.groupRoot = &plain
	tt.Frame()
	if _, ok := tt.Find("当前分支 ui-test-branch"); ok {
		t.Fatal("branch outlived project")
	}
}

func TestComposerFooterFollowsSessionBinding(t *testing.T) {
	ch := New("")
	ch.messages = []*message{{id: 1, text: "已完成", done: true}}
	usage, cost := 0.75, 0.0032
	ch.bindSessionLocked(protocol.SessionResponse{SessionID: "previous", ContextUsageRatio: &usage, SessionCostUSD: &cost})
	tt := ui.NewTester(ch.ViewCompact, 375, 580)
	tt.Frame()
	if !tt.HasText("本任务 $0.0032") || !tt.HasText("75%") {
		t.Fatal("session evidence missing")
	}
	ch.bindSessionLocked(protocol.SessionResponse{SessionID: "next"})
	tt.Frame()
	if !tt.HasText("本任务 —") || tt.HasText("75%") {
		t.Fatal("usage leaked across bindings")
	}
}
