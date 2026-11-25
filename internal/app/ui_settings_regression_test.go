package app

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/chat"
	"mygo-pilot/internal/services/settings"
	"mygo-pilot/internal/theme"
)

func TestSettingsControlsThemeSwitchHasNoStaleSurface(t *testing.T) {
	a := &App{}
	value := "draft"
	tt := foundationTester(a, 360, 160, func(c *ui.Context) {
		a.settingsAction(c, "theme-action", "保存", settingsNeutral, false)
		a.settingsInput(c, &value, "theme-input", "", false)
	})
	for _, dark := range []bool{false, true, false} {
		tt.SetDark(dark)
		tt.Frame()
		for _, label := range []string{"theme-action", "theme-input"} {
			r := foundationRect(t, tt, label)
			got := rgbAt(tt.Image(), int(r.X+theme.Space1), int(r.Y+r.H/2))
			want := a.pal.Card
			if got.R != want.R || got.G != want.G || got.B != want.B {
				t.Fatalf("%s retained previous theme surface dark=%v: %+v want %+v", label, dark, got, want)
			}
		}
	}
}

type settingsBrowserFixture struct{ tab *settingsTabFixture }
type settingsTabFixture struct {
	fakeTab
	navigated chan string
}

func (f *settingsTabFixture) Navigate(value string) error { f.navigated <- value; return nil }
func (f *settingsBrowserFixture) NewTab() (TabAPI, error) {
	f.tab = &settingsTabFixture{fakeTab: fakeTab{id: "settings-tab"}, navigated: make(chan string, 1)}
	return f.tab, nil
}
func (f *settingsBrowserFixture) Tabs() []TabAPI {
	if f.tab == nil {
		return nil
	}
	return []TabAPI{f.tab}
}
func (f *settingsBrowserFixture) Close() { f.tab = nil }

func TestSettingsBrowserOpensFirstTab(t *testing.T) {
	old := browserDraft
	t.Cleanup(func() { browserDraft = old; resetBrowserUI() })
	resetBrowserUI()
	a := newDialogTestApp()
	f := &settingsBrowserFixture{}
	a.browserOverride = f
	tt := foundationTester(a, 560, 240, a.browserRow)
	if err := tt.Click("预览网址"); err != nil {
		t.Fatal(err)
	}
	tt.Type("https://example.test/settings")
	if err := tt.Click("打开预览网址"); err != nil {
		t.Fatal(err)
	}
	waitBrowserUI(t, tt, func() bool { return !browserBusy() && a.activeTabID() == "settings-tab" })
	if f.tab == nil {
		t.Fatal("open did not create first browser tab")
	}
	select {
	case got := <-f.tab.navigated:
		if got != "https://example.test/settings" {
			t.Fatalf("navigation=%q", got)
		}
	case <-time.After(time.Second):
		t.Fatal("tab did not navigate")
	}
	if err := tt.Click("关闭预览网页"); err != nil {
		t.Fatal(err)
	}
	waitBrowserUI(t, tt, func() bool { return !browserBusy() && a.activeTabID() == "" })
	if f.tab != nil || a.activeTabID() != "" {
		t.Fatal("close left stale active tab")
	}
}

func TestSettingsWorkspaceFailurePreservesBothChats(t *testing.T) {
	a := newDialogTestApp()
	a.projectRoot = t.TempDir()
	a.chats = [2]*chat.Chat{a.chat, chat.New("")}
	a.split = true
	primary, secondary := a.chat, a.chats[1]
	a.settingsStore = settings.NewStore(t.TempDir())
	if err := a.switchWorkspace(t.TempDir()); err == nil {
		t.Fatal("unwritable settings accepted workspace switch")
	}
	if a.chat != primary || a.chats[1] != secondary || !a.split {
		t.Fatal("failed switch destroyed chats")
	}
	a.settingsStore = settings.NewStore(filepath.Join(t.TempDir(), "settings.json"))
	if err := a.switchWorkspace(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if a.chat == primary || a.chats[1] != nil || a.split {
		t.Fatal("old workspace survived in split view")
	}
	a.chat.Close()
}

func TestSettingsPathsSaveAndDirectoryURL(t *testing.T) {
	t.Setenv("MYGO_PI_SIDECAR", "old")
	a := newDialogTestApp()
	a.settingsStore = settings.NewStore(filepath.Join(t.TempDir(), "settings.json"))
	if err := a.settingsStore.Save(settings.Settings{DefaultModel: "keep/model", Accent: "#ff0000"}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	a.saveVaultRoot(" " + dir + " ")
	a.saveSidecarPath("")
	s, err := a.settingsStore.Load()
	if err != nil || s.VaultRoot != dir || s.DefaultModel != "keep/model" || s.Accent != "#ff0000" || os.Getenv("MYGO_PI_SIDECAR") != "" {
		t.Fatalf("save lost unrelated fields: %+v %v", s, err)
	}
	path := "/tmp/notes #1/中文?"
	u, err := url.Parse(localDirectoryURL(path))
	if err != nil || u.Path != path || u.RawQuery != "" || u.Fragment != "" {
		t.Fatalf("directory URL lost path: %+v %v", u, err)
	}
}

func TestSettingsScheduleControlsStayInsideCard(t *testing.T) {
	old := autoDraft
	t.Cleanup(func() { autoDraft = old })
	for _, dark := range []bool{false, true} {
		autoDraft = automationDraft{minutes: 60, dayOfMonth: 1}
		a := newDialogTestApp()
		a.settingsOpen, a.settingsTab = true, "schedules"
		tt := ui.NewTester(a.view, 880, 580)
		tt.SetDark(dark)
		tt.Frame()
		if err := tt.Click("新建"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		for _, label := range []string{"auto-minutes", "auto-maxruns", "auto-window-start", "auto-window-end"} {
			r, ok := tt.Find(label)
			if !ok || r.W < 70 || r.X+r.W > 823 {
				t.Fatalf("schedule input outside card: %s %+v", label, r)
			}
		}
		for _, mode := range []string{"每天", "每周", "每月", "一次"} {
			if err := tt.Click(mode); err != nil {
				t.Fatal(err)
			}
			field, ok := tt.Find("auto-at")
			if !ok || field.X+field.W > 823 || field.W < 80 {
				t.Fatalf("time field clipped in %s: %+v", mode, field)
			}
		}
	}
}

func TestSettingsPathFailurePreservesAppliedValues(t *testing.T) {
	for _, corrupt := range []bool{false, true} {
		t.Run(fmt.Sprint(corrupt), func(t *testing.T) {
			t.Setenv("MYGO_PI_SIDECAR", "/previous-sidecar")
			a := newDialogTestApp()
			path := filepath.Join(t.TempDir(), "settings.json")
			if corrupt {
				if err := os.WriteFile(path, []byte("{broken"), 0600); err != nil {
					t.Fatal(err)
				}
			} else if err := os.Mkdir(path, 0700); err != nil {
				t.Fatal(err)
			}
			a.settingsStore = settings.NewStore(path)
			a.vaultPathOverride, a.sidecarPathOverride = "/previous-vault", "/previous-sidecar"
			a.saveVaultRoot(t.TempDir())
			a.saveSidecarPath("")
			if a.vaultPathOverride != "/previous-vault" || a.sidecarPathOverride != "/previous-sidecar" || os.Getenv("MYGO_PI_SIDECAR") != "/previous-sidecar" {
				t.Fatal("failed persistence changed live paths/environment")
			}
			if !a.settingsFeedback["vault"].failed || !a.settingsFeedback["sidecar"].failed {
				t.Fatal("path persistence failure was not reported")
			}
			if corrupt {
				data, _ := os.ReadFile(path)
				if string(data) != "{broken" {
					t.Fatal("unreadable settings were overwritten")
				}
			}
		})
	}
}

func TestSettingsAttachedFailureKeepsDraft(t *testing.T) {
	old := attachedDirDraft
	t.Cleanup(func() { attachedDirDraft = old })
	a := newDialogTestApp()
	a.settingsStore = settings.NewStore(t.TempDir()) // Reading a directory must fail.
	attachedDirDraft = t.TempDir()
	want := attachedDirDraft
	tt := foundationTester(a, 560, 220, a.attachedDirsRows)
	tt.Frame()
	if err := tt.Click("添加授权目录"); err != nil {
		t.Fatal(err)
	}
	if attachedDirDraft != want {
		t.Fatal("failed add discarded directory draft")
	}
	if _, ok := tt.Find("settings-feedback-attached"); !ok {
		t.Fatal("failed add has no visible error")
	}
}

func TestSettingsSidecarRejectsInvalidPathAndKeepsDraft(t *testing.T) {
	t.Setenv("MYGO_PI_SIDECAR", "previous")
	a := newDialogTestApp()
	a.sidecarPathOverride = "previous"
	value := filepath.Join(t.TempDir(), "missing")
	tt := foundationTester(a, 560, 240, a.sidecarPathRow)
	if err := tt.Click("Sidecar 程序路径"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Super, ui.KeyA)
	tt.Type(value)
	if err := tt.Click("保存 Sidecar 路径"); err != nil {
		t.Fatal(err)
	}
	if a.pathDrafts().sidecar != value || a.sidecarPathOverride != "previous" || os.Getenv("MYGO_PI_SIDECAR") != "previous" {
		t.Fatal("invalid path changed applied state or lost draft")
	}
	if _, ok := tt.Find("settings-feedback-sidecar"); !ok {
		t.Fatal("invalid path has no visible error")
	}
}

// Exercise actual page navigation, independent scroll and dismissal at both
// supported window sizes. Screenshots are opt-in and contain fixtures only.
func TestSettingsPagesNavigationAndScroll(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, size := range [][2]int{{880, 580}, {1180, 780}} {
			a := newDialogTestApp()
			a.settingsOpen = true
			tt := ui.NewTester(a.view, size[0], size[1])
			tt.SetDark(dark)
			tt.Frame()
			for _, tab := range settingsNavTabs {
				// The expanded DS-Bot navigation intentionally scrolls at the
				// compact modal height. Once the lower settings domains are
				// reached, scroll the independent nav rather than the body.
				if tab.id == "agent-presets" {
					panel, _ := tt.Find("设置面板")
					tt.Scroll(panel.X+theme.SettingsNavWidth/2, panel.Y+panel.H/2, 0, 1200)
				}
				if err := tt.Click(tab.label); err != nil {
					t.Fatal(err)
				}
				if a.settingsTab != tab.id {
					t.Fatalf("navigation did not select %s", tab.id)
				}
				panel, _ := tt.Find("设置面板")
				close, ok := tt.Find("关闭设置")
				if !ok || close.X+close.W > panel.X+panel.W || close.Y < panel.Y {
					t.Fatalf("close clipped on %s: %+v", tab.id, close)
				}
				if dir := os.Getenv("SETTINGS_AUDIT_DIR"); dir != "" {
					if err := os.MkdirAll(dir, 0755); err != nil {
						t.Fatal(err)
					}
					writeBotIdentityPNG(t, filepath.Join(dir, fmt.Sprintf("%s-%v-%d.png", tab.id, dark, size[0])), tt.Image())
				}
				tt.Scroll(panel.X+panel.W-30, panel.Y+panel.H-50, 0, 3000)
				if moved, _ := tt.Find("关闭设置"); moved != close {
					t.Fatal("body scroll displaced fixed close control")
				}
			}
			tt.Key(0, ui.KeyEscape)
			if a.settingsOpen {
				t.Fatal("Escape did not dismiss settings")
			}
		}
	}
}

func TestWorkspaceTrustOnlyAppliesToSelectedDirectory(t *testing.T) {
	a := &App{projectRoot: t.TempDir(), settingsStore: settings.NewStore(filepath.Join(t.TempDir(), "settings.json"))}
	tt := foundationTester(a, 650, 480, func(c *ui.Context) { a.workspaceRows(c) })
	tt.Frame()
	if err := tt.Click("信任此项目的 Pi 扩展"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	ch := a.newChat()
	if !ch.TrustedProject(a.projectRoot) || ch.TrustedProject(t.TempDir()) {
		t.Fatal("trust escaped the selected project")
	}
	if err := tt.Click("信任此项目的 Pi 扩展"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ch.TrustedProject(a.projectRoot) {
		t.Fatal("revoked workspace remains trusted")
	}
}
