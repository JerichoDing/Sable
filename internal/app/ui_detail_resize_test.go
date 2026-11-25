package app

import (
	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/services/settings"
	"mygo-pilot/internal/theme"
	"path/filepath"
	"testing"
)

func TestDetailResizePersistsWithoutChangingOtherSettings(t *testing.T) {
	a := newDialogTestApp()
	a.settingsStore = settings.NewStore(filepath.Join(t.TempDir(), "settings.json"))
	a.chat = a.newChat()
	if err := a.settingsStore.Save(settings.Settings{DefaultModel: "keep/model", SidebarWidth: 300}); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.view, 1400, 780)
	if err := tt.Click("会话详情"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	r := foundationRect(t, tt, "调整详情宽度")
	x, y := r.X+r.W/2, r.Y+r.H/2
	tt.Press(x, y)
	tt.Move(x-90, y)
	tt.Release(x-90, y)
	tt.Frame()
	s, err := a.settingsStore.Load()
	if err != nil || s.DetailPanelWidth != 410 || s.DefaultModel != "keep/model" || s.SidebarWidth != 300 {
		t.Fatalf("settings=%+v err=%v", s, err)
	}
	other := a.newChat()
	other.SetDetailWidthLimit(900)
	a.chat.SetDetailWidthLimit(900)
	if a.detailWidth != 410 {
		t.Fatal("new chat preference not updated")
	}
	// Width survives construction and is used when the new chat opens details.
	otherTest := ui.NewTester(func(c *ui.Context) { other.ViewInShell(c, true) }, 1400, 700)
	if err := otherTest.Click("会话详情"); err != nil {
		t.Fatal(err)
	}
	otherTest.Frame()
	if other.PanelWidth() != 410 {
		t.Fatal("new chat lost saved width")
	}
}

func TestDetailResizeKeepsChatUsableAtMinimumWindow(t *testing.T) {
	a := newDialogTestApp()
	a.chat.SetDetailWidth(theme.DetailPanelMaxWidth)
	tt := ui.NewTester(a.view, 880, 580)
	if err := tt.Click("会话详情"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.frameLayout.inlinePanel {
		t.Fatal("wide preference forced an unnecessary modal")
	}
	r := foundationRect(t, tt, "chat-main")
	if r.W < theme.ChatMinWidth {
		t.Fatalf("chat squeezed: %+v", r)
	}
	if _, ok := tt.Find("调整详情宽度"); !ok {
		t.Fatal("inline panel lost resize control")
	}
}

func TestDetailResizeHitAreaInsidePanel(t *testing.T) {
	a := newDialogTestApp()
	a.chat = a.newChat()
	a.settingsStore = settings.NewStore(filepath.Join(t.TempDir(), "settings.json"))
	tt := ui.NewTester(a.view, 1180, 780)
	if err := tt.Click("会话详情"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	r := foundationRect(t, tt, "调整详情宽度")
	// The rightmost portion of the grip overlaps the scrolling detail body.
	x, y := r.X+r.W-1, r.Y+r.H/2
	tt.Press(x, y)
	tt.Move(x-80, y)
	tt.Release(x-80, y)
	tt.Frame()
	if a.chat.PanelWidth() != 400 {
		t.Fatalf("inner grip blocked by body: %v", a.chat.PanelWidth())
	}
}
