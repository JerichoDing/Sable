package app

import (
	"os"
	"path/filepath"
	"sable/internal/chat"
	"sable/internal/theme"
	"testing"

	"github.com/egoist/mygo/ui"
	"sable/internal/services/settings"
)

func TestUIMessageStyleSettingPersists(t *testing.T) {
	a := newDialogTestApp()
	a.settingsStore = settings.NewStore(filepath.Join(t.TempDir(), "settings.json"))
	if err := a.settingsStore.Save(settings.Settings{DefaultModel: "provider/model", SidebarWidth: 360}); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.view, 880, 580)
	tt.Frame()
	if err := tt.Click("打开设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	connectorClick(t, tt, "外观")
	if err := tt.Click("气泡"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("平铺"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	s, err := a.settingsStore.Load()
	if err != nil || s.MessageStyle != "flat" || s.SidebarWidth != 360 || s.DefaultModel != "provider/model" || a.messageStyle != "flat" {
		t.Fatalf("settings=%+v err=%v", s, err)
	}
	tt.Key(0, ui.KeyEscape)
	if err := tt.Click("打开设置"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("气泡"); err != nil {
		t.Fatal(err)
	}
	s, err = a.settingsStore.Load()
	if err != nil || s.MessageStyle != "bubble" {
		t.Fatalf("settings=%+v err=%v", s, err)
	}
}

func TestGeneralPreferencesPersistAndReachAllChats(t *testing.T) {
	a := modelTestApp(t)
	a.settingsOpen = true
	a.settingsTab = "appearance"
	a.settingsStore = settings.NewStore(filepath.Join(t.TempDir(), "settings.json"))
	if err := a.settingsStore.Save(settings.Settings{DefaultModel: "alpha/one", SidebarWidth: 360}); err != nil {
		t.Fatal(err)
	}
	a.chats[1] = a.newChat()
	tt := ui.NewTester(a.view, 1180, 780)
	tt.Frame()
	if err := tt.Click("切换思考显示"); err != nil {
		t.Fatal(err)
	}
	connectorClick(t, tt, "通用")
	if err := tt.Click("切换 Enter 发送"); err != nil {
		t.Fatal(err)
	}
	connectorClick(t, tt, "外观")
	if err := tt.Click("调整气泡宽度"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyHome)
	tt.Key(0, ui.KeyRight)
	s, err := a.settingsStore.Load()
	if err != nil || !s.ShowThinking || !s.EnterInsertsNewline || s.BubbleWidth != 55 || s.DefaultModel != "alpha/one" || s.SidebarWidth != 360 {
		t.Fatalf("stored=%+v err=%v", s, err)
	}
	for _, ch := range []*chat.Chat{a.chat, a.chats[1], a.newChat()} {
		p := ch.DisplayPreferences()
		if !p.ShowThinking || !p.EnterInsertsNewline || p.BubbleWidth != 55 {
			t.Fatalf("unsynced chat prefs=%+v", p)
		}
	}

}

func TestAppearanceReturnsToSystemAndSaveFailureKeepsAppliedState(t *testing.T) {
	a := newDialogTestApp()
	a.settingsOpen, a.settingsTab = true, "appearance"
	path := filepath.Join(t.TempDir(), "settings.json")
	a.settingsStore = settings.NewStore(path)
	tt := ui.NewTester(a.view, 1180, 780)
	tt.SetDark(false)
	tt.Frame()
	if err := tt.Click("深色"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.pal.Dark {
		t.Fatal("dark preference did not change rendered palette")
	}
	if err := tt.Click("跟随系统"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.pal.Dark {
		t.Fatal("system preference retained forced dark")
	}
	tt.SetDark(true)
	tt.Frame()
	if !a.pal.Dark {
		t.Fatal("system change not followed")
	}
	if err := tt.Click("浅色"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.pal.Dark {
		t.Fatal("light preference ignored system dark")
	}
	if err := os.WriteFile(path, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("深色"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.appearance != "light" || a.pal.Dark || a.appearanceError == "" {
		t.Fatal("failed save applied unsaved appearance")
	}
	before := a.displayPrefs
	a.setDisplayPreferences(chat.DisplayPreferences{ShowThinking: true, BubbleWidth: 50})
	if a.displayPrefs != before {
		t.Fatal("failed save applied unsaved chat preferences")
	}
}

func TestTypographyControlsPersistWithoutReplacingChats(t *testing.T) {
	a := modelTestApp(t)
	a.chats[1] = a.newChat()
	first, second := a.chat, a.chats[1]
	a.settingsStore = settings.NewStore(filepath.Join(t.TempDir(), "settings.json"))
	if err := a.settingsStore.Save(settings.Settings{DefaultModel: "keep/model"}); err != nil {
		t.Fatal(err)
	}
	tt := foundationTester(a, 740, 650, func(c *ui.Context) { a.settingsListSection(c, "外观", func() { a.typographyRows(c) }) })
	if err := tt.Click("调整会话字号"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Super, ui.KeyA)
	tt.Type("18")
	tt.Key(0, ui.KeyEnter)
	if err := tt.Click("更多字体设置"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("设置正文字体"); err != nil {
		t.Fatal(err)
	}
	tt.Type("serif")
	if err := tt.Click("设置代码字体"); err != nil {
		t.Fatal(err)
	}
	tt.Type("monospace")
	if err := tt.Click("调整代码字号"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Super, ui.KeyA)
	tt.Type("16")
	tt.Key(0, ui.KeyEnter)
	if err := tt.Click("设置终端字体"); err != nil {
		t.Fatal(err)
	}
	tt.Type("monospace")
	if err := tt.Click("调整终端字号"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Super, ui.KeyA)
	tt.Type("17")
	tt.Key(0, ui.KeyEnter)
	stored, err := a.settingsStore.Load()
	if err != nil || stored.ContentFontSize != 18 || stored.CodeFontSize != 16 || stored.FontFamily != "serif" || stored.CodeFontFamily != "monospace" || stored.TerminalFontSize != 17 || stored.TerminalFontFamily != "monospace" || stored.DefaultModel != "keep/model" {
		t.Fatalf("typography not persisted: %+v %v", stored, err)
	}
	for _, ch := range []*chat.Chat{a.chat, a.chats[1], a.newChat()} {
		p := ch.DisplayPreferences()
		if p.ContentFontSize != 18 || p.CodeFontSize != 16 || p.FontFamily != "serif" {
			t.Fatalf("chat not updated: %+v", p)
		}
	}
	modelSettingsSnapshot(t, tt, "settings-typography-expanded")
	if a.chat != first || a.chats[1] != second {
		t.Fatal("font edit replaced active chats")
	}
	if err := tt.Click("更多字体设置"); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.Find("设置代码字体"); ok {
		t.Fatal("collapsed font fields remain interactive")
	}
}

func TestTypographySaveFailureKeepsAppliedFontAndDraft(t *testing.T) {
	a := modelTestApp(t)
	a.settingsStore = settings.NewStore(t.TempDir())
	a.fontOptionsOpen = true
	tt := foundationTester(a, 740, 650, func(c *ui.Context) { a.settingsListSection(c, "外观", func() { a.typographyRows(c) }) })
	if err := tt.Click("设置正文字体"); err != nil {
		t.Fatal(err)
	}
	tt.Type("serif")
	if a.displayPrefs.FontFamily != "" || a.fontDrafts.body != "serif" || a.appearanceError == "" {
		t.Fatal("failed save applied font or lost draft")
	}
}

func TestColorThemePersistsAndDescendantsInheritAcrossAppearance(t *testing.T) {
	a := newDialogTestApp()
	a.settingsOpen, a.settingsTab = true, "appearance"
	path := filepath.Join(t.TempDir(), "settings.json")
	a.settingsStore = settings.NewStore(path)
	var inherited theme.Palette
	tt := ui.NewTester(func(c *ui.Context) { a.view(c); inherited = theme.PaletteFor(c.Theme()) }, 1180, 780)
	tt.Frame()
	if err := tt.Click("选择配色主题"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Paper"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	s, err := a.settingsStore.Load()
	if err != nil || s.ColorTheme != "paper" || a.pal.Bg != ui.Hex("#faf9f5") || inherited != a.pal {
		t.Fatal("selected theme was not persisted/inherited")
	}
	tt.SetDark(true)
	tt.Frame()
	if a.pal.Bg != ui.Hex("#1f1e1b") || inherited != a.pal {
		t.Fatal("dark mode lost selected theme")
	}
	if err := os.WriteFile(path, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("选择配色主题"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Mono"); err != nil {
		t.Fatal(err)
	}
	if a.colorTheme != "paper" || a.appearanceError == "" {
		t.Fatal("failed save applied an unsaved theme")
	}
}

func TestDefaultModelFailurePreservesSelectionAndSettings(t *testing.T) {
	a := modelTestApp(t)
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	a.settingsStore = settings.NewStore(path)
	before := a.model
	a.setDefaultModel("other/model")
	data, _ := os.ReadFile(path)
	if a.model != before || string(data) != "broken" || a.appearanceError == "" {
		t.Fatal("default model change overwrote unreadable settings or applied unsaved selection")
	}
}
