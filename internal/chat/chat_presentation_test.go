package chat

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/theme"
)

func TestUIMessageStylePreservesConversation(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprint(dark), func(t *testing.T) {
			ch := New("provider/model")
			ch.sessionID, ch.input = "existing-session", "未发送草稿"
			user := &message{id: 1, mine: true, text: "用户消息", done: true}
			assistant := &message{id: 2, text: "助手正文", done: false}
			ch.messages = []*message{user, assistant}
			tt := ui.NewTester(func(c *ui.Context) {
				c.Root().Background(theme.PaletteFor(c.Theme()).Bg)
				ch.ViewCompact(c)
			}, 640, 580)
			tt.SetDark(dark)
			tt.Frame()
			checkFill := func(label string, color ui.Color) {
				t.Helper()
				r := auditInside(t, tt, label, 640, 580)
				pixel := tt.Image().RGBAAt(int(r.X+r.W/2), int(r.Y+2))
				if pixel.R != color.R || pixel.G != color.G || pixel.B != color.B {
					t.Fatalf("%s fill=%+v want %+v", label, pixel, color)
				}
			}
			checkFill("user-body-1", ch.pal.UserBubble)
			checkFill("assistant-body-2", ch.pal.AssistantBubble)
			ch.SetMessageStyle("flat")
			tt.Frame()
			checkFill("user-body-1", ch.pal.UserBubble)
			checkFill("assistant-body-2", ch.pal.Bg)
			assistant.text += "，流式继续"
			tt.Frame()
			if !tt.HasText(assistant.text) || ch.input != "未发送草稿" || ch.sessionID != "existing-session" || ch.messages[1] != assistant || !ch.streaming() {
				t.Fatal("style change reset conversation")
			}
			ch.SetMessageStyle("unknown")
			tt.Frame()
			checkFill("assistant-body-2", ch.pal.AssistantBubble)
		})
	}
}

func TestUIChatPanelsAreExclusive(t *testing.T) {
	ch := New("")
	ch.projectRoot = t.TempDir()
	ch.input = "保留草稿"
	tt := ui.NewTester(func(c *ui.Context) { ch.ViewInShell(c, true) }, 1000, 580)
	tt.Frame()
	if err := tt.Click("会话详情"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	auditInside(t, tt, "session-details-panel", 1000, 580)
	if err := tt.Click("changes-toggle"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ch.rightPanel != panelChanges {
		t.Fatal("Changes did not replace details")
	}
	if _, ok := tt.Find("session-details-panel"); ok {
		t.Fatal("both panels rendered")
	}
	if err := tt.Click("打开会话目录"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ch.PanelOpen() || !ch.sessionDrawer {
		t.Fatal("directory stacked on right panel")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if ch.sessionDrawer || ch.input != "保留草稿" {
		t.Fatal("drawer dismissal lost draft or remained open")
	}
}
