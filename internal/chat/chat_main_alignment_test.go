package chat

import (
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"sable/internal/theme"
)

// Short conversations must not sink to the composer; widening the pane must
// not stretch text indefinitely. These were both regressions in the old view.
func TestChatMainResizeKeepsTranscriptAndComposerBounds(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprint(dark), func(t *testing.T) {
			ch := selectorFixture()
			ch.input = "保留草稿"
			ch.sessionID = "existing"
			at := time.Date(2026, 11, 10, 7, 23, 0, 0, time.Local)
			ch.sessions = []sessionMeta{{id: "existing", name: "项目讨论", current: true}}
			ch.messages = []*message{
				{id: 1, text: "你好！我可以帮你梳理项目、编写代码和检查改动。\n\n先问一句：这次希望我帮你做什么？", done: true, at: at},
				{id: 2, mine: true, text: "梳理项目结构，并说明下一步建议。", done: true, at: at.Add(time.Minute)},
				{id: 3, text: "项目分为两个部分：\n\n- **Go 主进程**：原生界面与业务。\n- **Pi sidecar**：Agent 执行。\n\n建议先完善对话体验，再逐步接入后续功能。", done: true, at: at.Add(2 * time.Minute)},
			}
			tt := ui.NewTester(func(c *ui.Context) {
				c.Root().Background(theme.PaletteFor(c.Theme()).Bg)
				ch.ViewCompact(c)
			}, 900, 780)
			tt.SetDark(dark)
			for _, width := range []int{900, 1600, 420, 280} {
				tt.SetSize(width, 780)
				tt.Frame()
				first := auditInside(t, tt, "assistant-body-1", float32(width), 780)
				if first.Y > 160 || first.Y < theme.ChatHeaderHeight {
					t.Fatalf("short transcript moved away from the top: %+v", first)
				}
				contentWidth := min(float32(width)-2*chatPadX, theme.ChatContentMaxWidth)
				if math.Abs(float64(first.X-(float32(width)-contentWidth)/2)) > 1 || first.W > contentWidth*ch.assistantWidthPercent()/100+1 {
					t.Fatalf("transcript is not centered/bounded at %d: %+v", width, first)
				}
				composer := auditInside(t, tt, "composer-card", float32(width), 780)
				footer := auditInside(t, tt, "会话用量栏", float32(width), 780)
				if footer.Y < composer.Y+composer.H || math.Abs(float64(780-footer.Y-footer.H-theme.ChatComposerBottom)) > 1 || composer.W > theme.ChatContentMaxWidth || math.Abs(float64(composer.X-(float32(width)-composer.W)/2)) > 1 {
					t.Fatalf("composer did not stay docked/bounded: %+v", composer)
				}
				auditInside(t, tt, "发送", float32(width), 780)
				if ch.sessionID != "existing" || ch.input != "保留草稿" || len(ch.messages) != 3 {
					t.Fatal("resizing lost conversation state")
				}
				if width == 900 {
					saveChatMainPreview(t, tt, fmt.Sprintf("chat-main-%v.png", dark))
				}
			}
		})
	}
}

func TestChatMainTimeGroupsUseStoredTimestamps(t *testing.T) {
	at := time.Date(2026, 11, 10, 23, 59, 0, 0, time.Local)
	msgs := []*message{{at: at}, {at: at.Add(time.Second)}, {at: at.Add(time.Minute)}, {at: at.Add(6 * time.Minute)}, {}, {at: at}}
	for i, want := range []bool{true, false, true, true, false, true} {
		if got := messageStartsTimeGroup(msgs, i); got != want {
			t.Fatalf("group %d: got %v want %v", i, got, want)
		}
	}
}

func TestChatMainTimeUsesLocalCalendar(t *testing.T) {
	at := time.Date(2026, 11, 10, 23, 59, 0, 0, time.Local)
	// Same instant expressed across another calendar date must not insert a
	// duplicate date separator. No test depends on the wall clock.
	other := at.In(time.FixedZone("other", -12*60*60))
	if other.Day() == at.Day() {
		other = at.In(time.FixedZone("other", 14*60*60))
	}
	if messageStartsTimeGroup([]*message{{at: at}, {at: other}}, 1) {
		t.Fatal("timestamp zone created a false date boundary")
	}
	if got := formatMessageTime(other, at); got != "今天 23:59" {
		t.Fatalf("nonlocal timestamp displayed as %q", got)
	}
	if got := formatMessageTime(at.AddDate(-1, 0, 0), at); got != "2025-11-10 23:59" {
		t.Fatalf("old year is ambiguous: %q", got)
	}
}

func TestChatMainAttachmentOnlyAndLongName(t *testing.T) {
	for _, width := range []int{280, 420, 900} {
		ch := selectorFixture()
		ch.messages = []*message{{id: 1, mine: true, done: true, files: []attachment{{name: strings.Repeat("很长的文件名", 60) + ".png"}}}}
		tt := ui.NewTester(ch.ViewCompact, width, 580)
		tt.Frame()
		if _, ok := tt.Find("user-body-1"); ok {
			t.Fatal("attachment-only message has an empty text bubble")
		}
		r := auditInside(t, tt, "message-attachment-1-0", float32(width), 580)
		if r.W > (float32(width)-2*chatPadX)*.8+1 {
			t.Fatalf("attachment exceeds bubble width preference: %+v", r)
		}
		if width == 420 {
			saveChatMainPreview(t, tt, "chat-attachment-only.png")
		}
		client := newFakeClient()
		ch.client, ch.sessionID = client, "existing"
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
		tt.Frame()
		if err := tt.Click("重发"); err != nil {
			t.Fatal(err)
		}
		select {
		case <-client.prompted:
		case <-time.After(time.Second):
			t.Fatal("attachment resend did not prompt")
		}
		if len(ch.messages[0].files) != 1 {
			t.Fatal("resend lost attachment")
		}
	}
}

func TestChatMainInlineResendAndHeaderKeyboardControls(t *testing.T) {
	ch := selectorFixture()
	client := newFakeClient()
	ch.client, ch.sessionID = client, "existing"
	ch.messages = []*message{{id: 1, mine: true, text: "再次发送", done: true}, {id: 2, text: "已回答", done: true}}
	tt := ui.NewTester(ch.ViewCompact, 640, 580)
	tt.Frame()
	before := auditInside(t, tt, "user-body-1", 640, 580)
	tt.Move(before.X+before.W/2, before.Y+before.H/2)
	tt.Frame()
	after := auditInside(t, tt, "user-body-1", 640, 580)
	if before != after {
		t.Fatal("revealing actions moved the bubble")
	}
	if err := tt.Click("重发"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-client.prompted:
	case <-time.After(time.Second):
		t.Fatal("inline resend did not send")
	}
	if client.lastPrompt() != "再次发送" {
		t.Fatalf("resend=%q", client.lastPrompt())
	}
	ch.messages[len(ch.messages)-1].done = true
	tt.Frame()
	if err := tt.Click("模型 Shared model"); err != nil {
		t.Fatal(err)
	}
	tt.Type("second")
	tt.Key(0, ui.KeyEnter)
	if ch.model != "alpha/second" {
		t.Fatal("header model search did not select")
	}
	// Tab navigation must reveal controls even with the pointer in the body.
	tt.Move(320, 300)
	if err := tt.Click("消息输入"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20 && !tt.Focused("会话工具"); i++ {
		tt.Key(0, ui.KeyTab)
	}
	if !tt.Focused("会话工具") {
		t.Fatal("header tools unreachable from keyboard")
	}
	tt.Key(0, ui.KeyEnter)
	if !ch.toolsOpen {
		t.Fatal("keyboard did not open tools")
	}
	tt.Key(0, ui.KeyEscape)
	if ch.toolsOpen {
		t.Fatal("Escape did not close tools")
	}
}

func saveChatMainPreview(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("CHAT_MAIN_SNAPSHOT_DIR")
	if dir == "" {
		return
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(filepath.Join(cwd, "../.."), dir)
	if err != nil || !filepath.IsAbs(dir) || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))) {
		t.Fatal("snapshot directory must be absolute and outside checkout")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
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
