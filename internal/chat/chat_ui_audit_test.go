package chat

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"sable/internal/protocol"
	"sable/internal/theme"
)

func auditInside(t *testing.T, tt *ui.Tester, label string, w, h float32) ui.Rect {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok || r.W <= 0 || r.H <= 0 || r.X < 0 || r.Y < 0 || r.X+r.W > w+1 || r.Y+r.H > h+1 {
		t.Fatalf("%s is not usable inside %.0fx%.0f: %+v, found=%v", label, w, h, r, ok)
	}
	return r
}

func TestUIAuditLongQuestionScrollAndCancel(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprint(dark), func(t *testing.T) {
			ch := New("")
			var qs []protocol.Question
			for i := 0; i < 8; i++ {
				qs = append(qs, protocol.Question{Question: fmt.Sprintf("问题 %d %s", i, strings.Repeat("需要完整阅读的内容", 12)), Options: []protocol.QuestionOption{{Label: "同意", Description: strings.Repeat("选项说明", 12)}}})
			}
			ch.onQuestionRequest(protocol.Event{QuestionID: "audit", Questions: qs})
			tt := ui.NewTester(ch.View, 880, 580)
			tt.SetDark(dark)
			tt.Frame()
			auditInside(t, tt, "question-submit", 880, 580)
			auditInside(t, tt, "question-cancel", 880, 580)
			n := 0
			for _, s := range tt.Texts() {
				if s == "提交" {
					n++
				}
			}
			if n != 1 {
				t.Fatalf("disabled submit painted %d labels", n)
			}
			if err := tt.Click("question-opt-1-同意"); err != nil {
				t.Fatal(err)
			}
			if !ch.qsel[0]["同意"] || ch.qsel[1]["同意"] {
				t.Fatal("same labels in different questions share selection")
			}
			r := auditInside(t, tt, "question-body", 880, 580)
			tt.Scroll(r.X+r.W/2, r.Y+r.H/2, 0, 10000)
			if err := tt.Click("question-opt-8-同意"); err != nil {
				t.Fatal(err)
			}
			if !ch.qsel[7]["同意"] {
				t.Fatal("last question cannot be answered by scrolling")
			}
			if err := tt.Click("question-cancel"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if ch.question != nil {
				t.Fatal("cancel leaves blocking question open")
			}
		})
	}
}

func TestUIAuditSendKeyboardAndThinkingPersistence(t *testing.T) {
	ch := New("")
	tt := ui.NewTester(func(c *ui.Context) {
		ch.pal = theme.PaletteFor(c.Theme())
		ui.Column(c).Children(func() { ui.Button(c, "前一个"); ch.sendButton(c) })
	}, 480, 320)
	if err := tt.Click("前一个"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyTab)
	if tt.Focused("发送") {
		t.Fatal("disabled send is still in the Tab order")
	}
	ch.input = "draft"
	tt.Frame()
	if err := tt.Click("前一个"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyTab)
	if !tt.Focused("发送") {
		t.Fatal("ready send is not keyboard reachable")
	}

	ch.SetDisplayPreferences(DisplayPreferences{ShowThinking: true})
	m := &message{done: true, thinking: "保留展开状态"}
	tt = ui.NewTester(func(c *ui.Context) { ch.pal = theme.PaletteFor(c.Theme()); ch.thinkingBlock(c, m) }, 480, 320)
	if err := tt.Click("思考过程"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(theme.MotionSlow)
	tt.Frame()
	if !tt.HasText(m.thinking) {
		t.Fatal("thinking disclosure resets after the next frame")
	}
}

func TestUIAuditAccentHoverUsesSemanticFill(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, label := range []string{"发送"} {
			ch := New("")
			ch.input = "draft"
			tt := ui.NewTester(func(c *ui.Context) {
				ch.pal = theme.PaletteFor(c.Theme())
				ch.sendButton(c)
			}, 320, 240)
			tt.SetDark(dark)
			tt.Frame()
			r := auditInside(t, tt, label, 320, 240)
			tt.Move(r.X+r.W/2, r.Y+r.H/2)
			tt.Frame()
			tt.Advance(theme.MotionSlow)
			tt.Frame()
			got := tt.Image().RGBAAt(int(r.X+r.W/2), int(r.Y+4))
			want := ch.pal.AccentHover
			if got.R != want.R || got.G != want.G || got.B != want.B {
				t.Errorf("dark=%v %s hover=%+v, want semantic fill %+v", dark, label, got, want)
			}
		}
	}
}

func TestUIAuditWorktreeDialogBoundsAndEscape(t *testing.T) {
	ch := New("")
	ch.wtree.open = true
	tt := ui.NewTester(ch.View, 880, 580)
	tt.Frame()
	auditInside(t, tt, "worktree-create", 880, 580)
	auditInside(t, tt, "worktree-close", 880, 580)
	tt.Key(0, ui.KeyEscape)
	if ch.wtree.open {
		t.Fatal("Escape did not dismiss worktree modal")
	}
}

func TestUIAuditComposerManyAttachmentsRemainsUsable(t *testing.T) {
	ch := selectorFixture()
	ch.input = strings.Repeat("草稿\n", 12)
	for i := 0; i < 30; i++ {
		ch.pending = append(ch.pending, attachment{name: fmt.Sprintf("%d-%s.txt", i, strings.Repeat("long-file-name", 10)), content: "draft"})
	}
	tt := ui.NewTester(ch.ViewCompact, 420, 580)
	tt.Frame()
	auditInside(t, tt, "消息输入", 420, 580)
	auditInside(t, tt, "发送", 420, 580)
	first := "移除附件 " + ch.pending[0].name
	auditInside(t, tt, first, 420, 580)
	if err := tt.Click(first); err != nil {
		t.Fatal(err)
	}
	if len(ch.pending) != 29 || ch.input != strings.Repeat("草稿\n", 12) {
		t.Fatal("attachment removal damaged composer state")
	}
}

func TestUIAuditPermissionLongPreviewKeepsDecisionVisible(t *testing.T) {
	ch := New("")
	ch.perm = &permissionRequest{id: "permission", toolName: "write", toolInput: strings.Repeat("路径与正文\n", 2000)}
	tt := ui.NewTester(ch.View, 880, 580)
	tt.Frame()
	auditInside(t, tt, "允许", 880, 580)
	auditInside(t, tt, "阻止", 880, 580)
	tt.Key(0, ui.KeyEscape)
	if ch.perm != nil {
		t.Fatal("Escape did not conservatively deny permission")
	}
}
