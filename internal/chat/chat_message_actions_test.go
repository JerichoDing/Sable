package chat

import (
	"errors"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/theme"
)

func TestMessageActionsCopyAndDismiss(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, flat := range []bool{false, true} {
			ch := New("")
			ch.flatMessages = flat
			ch.input = "unsent draft"
			ch.messages = []*message{
				{id: 1, mine: true, done: true, text: "user **literal**", at: time.Date(2026, 11, 12, 8, 1, 0, 0, time.FixedZone("fixture", 8*3600))},
				{id: 2, done: true, text: "# Reply\n\n`original markdown`", at: time.Date(2026, 11, 12, 8, 2, 0, 0, time.FixedZone("fixture", 8*3600))},
			}
			tt := ui.NewTester(func(c *ui.Context) {
				ch.pal = theme.PaletteFor(c.Theme())
				ui.Column(c).Padding(theme.Space4).Gap(theme.Space4).Children(func() {
					for _, m := range ch.messages {
						ch.messageView(c.Key(m.id), m)
					}
				})
			}, 420, 420)
			tt.SetDark(dark)
			tt.Frame()
			if err := tt.Click("copy-message-1"); err != nil {
				t.Fatal(err)
			}
			if tt.Clipboard() != ch.messages[0].text {
				t.Fatal("user copy lost literal markdown")
			}
			if err := tt.Click("message-actions-2"); err != nil {
				t.Fatal(err)
			}
			tt.Advance(theme.ColorFade)
			tt.Frame()
			if err := tt.Click("copy-message-2"); err != nil {
				t.Fatal(err)
			}
			if tt.Clipboard() != ch.messages[1].text || ch.messages[1].actionsOpen || ch.input != "unsent draft" {
				t.Fatal("copy affected draft or menu state")
			}
			if err := tt.Click("message-actions-2"); err != nil {
				t.Fatal(err)
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if ch.messages[1].actionsOpen {
				t.Fatal("Escape did not dismiss")
			}
			if !tt.Focused("message-actions-2") {
				t.Fatal("Escape lost keyboard focus")
			}
			ch.messages[1].done = false
			tt.Frame()
			if _, ok := tt.Find("message-actions-2"); ok {
				t.Fatal("streaming reply offered completed-message actions")
			}
		}
	}
}

func TestMessageActionsFitNarrowLayouts(t *testing.T) {
	for _, width := range []float32{280, 420, 900} {
		for _, flat := range []bool{false, true} {
			ch := New("")
			ch.flatMessages = flat
			ch.messages = []*message{{id: 1, mine: true, done: true, text: strings.Repeat("long text ", 5)}, {id: 2, done: true, text: strings.Repeat("reply ", 5)}}
			tt := ui.NewTester(func(c *ui.Context) {
				ch.pal = theme.PaletteFor(c.Theme())
				ui.Column(c).Padding(theme.Space4).Gap(theme.Space4).Children(func() {
					for _, m := range ch.messages {
						ch.messageView(c.Key(m.id), m)
					}
				})
			}, int(width), 580)
			tt.Frame()
			for _, label := range []string{"copy-message-1", "重发", "message-actions-2", "user-body-1", "assistant-body-2"} {
				auditInside(t, tt, label, width, 580)
			}
			if err := tt.Click("message-actions-2"); err != nil {
				t.Fatal(err)
			}
			tt.Advance(theme.ColorFade)
			tt.Frame()
			auditInside(t, tt, "消息操作", width, 580)
		}
	}
}

func TestShareConversationUsesVisibleTranscript(t *testing.T) {
	ch := New("")
	ch.rightPanel = panelDetails
	ch.messages = []*message{{id: 1, mine: true, done: true, text: "question", files: []attachment{{name: "notes.md", content: "PRIVATE FILE"}}}, {id: 2, done: true, text: "**answer**", thinking: "PRIVATE THOUGHT", tools: []*toolCall{{name: "tool"}}}}
	tt := ui.NewTester(func(c *ui.Context) { ch.pal = theme.PaletteFor(c.Theme()); ch.rightPanelView(c) }, 420, 580)
	tt.Frame()
	if err := tt.Click("分享对话"); err != nil {
		t.Fatal(err)
	}
	got := tt.Clipboard()
	if !strings.Contains(got, "## 用户\n\nquestion") || !strings.Contains(got, "附件：notes.md") || !strings.Contains(got, "## 助手\n\n**answer**") || strings.Contains(got, "PRIVATE") {
		t.Fatalf("unexpected export: %q", got)
	}
	if strings.Index(got, "question") > strings.Index(got, "**answer**") {
		t.Fatal("transcript reordered")
	}
	ch.messages = nil
	tt.SetClipboard("keep")
	tt.Frame()
	_ = tt.Click("分享对话")
	if tt.Clipboard() != "keep" {
		t.Fatal("empty export overwrote clipboard")
	}
}

func TestCopyFeedbackExpiresAndRepeatedCopyExtendsIt(t *testing.T) {
	ch := New("")
	ch.rightPanel = panelDetails
	ch.messages = []*message{{id: 1, mine: true, done: true, text: "first"}, {id: 2, mine: true, done: true, text: "second"}}
	var first, second bool
	tt := ui.NewTester(func(c *ui.Context) {
		ch.pal = theme.PaletteFor(c.Theme())
		first, second = ch.messages[0].copyFeedback.ActiveIn(c), ch.messages[1].copyFeedback.ActiveIn(c)
		ui.Row(c).Fill().Children(func() {
			ui.Column(c).Grow(1).Children(func() {
				for _, m := range ch.messages {
					ch.messageView(c.Key(m.id), m)
				}
			})
			ch.rightPanelView(c)
		})
	}, 900, 580)
	tt.Frame()
	if err := tt.Click("copy-message-1"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !first || second || tt.Clipboard() != "first" {
		t.Fatal("copy feedback was not scoped to the copied message")
	}
	tt.Advance(theme.CopyFeedbackHold / 2)
	if err := tt.Click("copy-message-1"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(theme.CopyFeedbackHold / 2)
	tt.Frame()
	if !first {
		t.Fatal("repeated copy did not extend the feedback")
	}
	tt.Advance(theme.CopyFeedbackHold / 2)
	tt.Frame()
	if first {
		t.Fatal("message copy feedback did not expire")
	}
	if err := tt.Click("分享对话"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("已复制对话"); !ok {
		t.Fatal("conversation copy did not confirm success")
	}
	tt.Advance(theme.CopyFeedbackHold)
	tt.Frame()
	if _, ok := tt.Find("分享对话"); !ok {
		t.Fatal("conversation copy feedback did not expire")
	}
}

func TestMessageDownloadCancelAndFailure(t *testing.T) {
	calls := 0
	write := func(path, text string) error {
		calls++
		if path != "chosen.md" || text != "original" {
			t.Fatal("changed selected message")
		}
		return errors.New("disk error")
	}
	if err := saveMessageMarkdown("original", func() (string, error) { return "", nil }, write); err != nil || calls != 0 {
		t.Fatal("cancel wrote file")
	}
	if err := saveMessageMarkdown("original", func() (string, error) { return "", errors.New("picker error") }, write); err == nil || calls != 0 {
		t.Fatal("picker failure ignored")
	}
	if err := saveMessageMarkdown("original", func() (string, error) { return "chosen.md", nil }, write); err == nil || calls != 1 {
		t.Fatal("write failure ignored")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "reply.md")
	if err := saveMessageMarkdown("# Reply\n正文\n", func() (string, error) { return path, nil }, func(p, s string) error { return os.WriteFile(p, []byte(s), 0600) }); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "# Reply\n正文\n" {
		t.Fatal("saved markdown changed")
	}
}

func TestMessageActionsPreview(t *testing.T) {
	dir := os.Getenv("MESSAGE_AUDIT_DIR")
	if dir == "" {
		t.Skip("preview opt in")
	}
	for _, dark := range []bool{false, true} {
		ch := New("")
		ch.messages = []*message{{id: 1, mine: true, done: true, text: "请检查本次发布内容。"}, {id: 2, done: true, text: "## 发布检查\n\n- 测试已通过。\n- 保留 Markdown 格式与代码：`go test ./internal/...`。", at: time.Date(2026, 11, 12, 10, 30, 0, 0, time.Local)}}
		tt := ui.NewTester(ch.ViewCompact, 900, 580)
		tt.SetDark(dark)
		tt.Frame()
		if err := tt.Click("message-actions-2"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(theme.ColorFade)
		tt.Frame()
		f, err := os.Create(filepath.Join(dir, fmt.Sprintf("message-actions-%v.png", dark)))
		if err != nil {
			t.Fatal(err)
		}
		err = png.Encode(f, tt.Image())
		_ = f.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
}
