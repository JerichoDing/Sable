package app

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"sable/internal/services/settings"
	"sable/internal/theme"
)

func TestFrameBudget(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		width, preferred, panel float32
		rail, wantRail, inline  bool
	}{
		{"normal", 1180, 0, 0, false, false, false},
		{"panel-wide", 1180, 0, 341, false, false, true},
		{"panel-minimum", 880, 0, 341, false, true, true},
		{"embedded-panel", 700, 0, 341, false, true, false},
		{"user-rail", 1600, 380, 341, true, true, true},
		{"wide-preference", 880, 420, 341, false, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := resolveFrame(tc.width, tc.preferred, tc.rail, tc.panel)
			if got.rail != tc.wantRail || got.inlinePanel != tc.inline {
				t.Fatalf("layout = %+v", got)
			}
			if tc.inline && tc.width-got.sidebar-theme.SidebarResizeWidth-tc.panel < theme.ChatMinWidth {
				t.Fatal("panel squeezed chat below its budget")
			}
		})
	}
}

func TestUIFrameSidebarResizeAndPersistence(t *testing.T) {
	a := newDialogTestApp()
	a.settingsStore = settings.NewStore(filepath.Join(t.TempDir(), "settings.json"))
	if err := a.settingsStore.Save(settings.Settings{DefaultModel: "provider/model"}); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.view, 1180, 780)
	tt.Frame()
	r := foundationRect(t, tt, "调整侧栏宽度")
	tt.Press(r.X+r.W/2, r.Y+r.H/2)
	tt.Move(r.X+100, r.Y+r.H/2)
	tt.Release(r.X+100, r.Y+r.H/2)
	tt.Frame()
	if a.frame.width <= theme.SidebarWidth {
		t.Fatalf("drag did not widen sidebar: %v", a.frame.width)
	}
	if err := tt.Click("调整侧栏宽度"); err != nil {
		t.Fatal(err)
	}
	before := a.frame.width
	tt.Key(0, ui.KeyLeft)
	tt.Frame()
	if a.frame.width != before-theme.Space2 {
		t.Fatalf("keyboard width = %v; before %v", a.frame.width, before)
	}
	for i := 0; i < 30; i++ {
		tt.Key(0, ui.KeyRight)
	}
	if a.frame.width != theme.SidebarMaxWidth {
		t.Fatalf("max width = %v", a.frame.width)
	}
	if err := tt.Click("收起侧栏"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	rail := foundationRect(t, tt, "workspace-sidebar")
	if rail.W != theme.SidebarRailWidth {
		t.Fatalf("rail = %+v", rail)
	}
	expand := foundationRect(t, tt, "展开侧栏")
	home := foundationRect(t, tt, "工作区工具")
	if expand.X+expand.W/2 != rail.X+rail.W/2 || expand.Y+expand.H > home.Y {
		t.Fatalf("expand button must be centered above the rail tools: rail=%+v expand=%+v home=%+v", rail, expand, home)
	}
	count := 0
	for _, text := range tt.Texts() {
		if text == "展开侧栏" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("expected one expand action, got %d", count)
	}
	s, err := a.settingsStore.Load()
	if err != nil || !s.SidebarRail || s.SidebarWidth != theme.SidebarMaxWidth || s.DefaultModel != "provider/model" {
		t.Fatalf("saved settings = %+v, %v", s, err)
	}
	if err := tt.Click("展开侧栏"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if r := foundationRect(t, tt, "workspace-sidebar"); r.W != theme.SidebarMaxWidth {
		t.Fatalf("restored sidebar = %+v", r)
	}
}

func TestUIFramePanelYieldsSidebarAndRestoresIt(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := newDialogTestApp()
		tt := ui.NewTester(a.view, 880, 580)
		tt.SetDark(dark)
		tt.Frame()
		if err := tt.Click("changes-toggle"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !a.frameLayout.rail || !a.frameLayout.inlinePanel || a.frame.rail {
			t.Fatalf("layout = %+v; preference = %+v", a.frameLayout, a.frame)
		}
		foundationInside(t, foundationRect(t, tt, "changes-panel-container"), 880, 580)
		tt.SetSize(1180, 780)
		tt.Frame()
		if a.frameLayout.rail || !a.frameLayout.inlinePanel {
			t.Fatal("widening did not restore sidebar alongside panel")
		}
		tt.SetSize(880, 580)
		tt.Frame()
		if !a.frameLayout.rail {
			t.Fatal("narrowing did not yield sidebar")
		}
		if err := tt.Click("changes-toggle"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.frameLayout.rail {
			t.Fatal("sidebar did not restore after closing panel")
		}
		if err := tt.Click("工作区工具"); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click("文件"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.nav != "files" || a.workspaceMenu {
			t.Fatal("route selection did not close menu")
		}
	}
}

func TestUIFrameExplicitExpansionKeepsPanelInOverlay(t *testing.T) {
	a := newDialogTestApp()
	tt := ui.NewTester(a.view, 880, 580)
	tt.Frame()
	if err := tt.Click("会话详情"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("展开侧栏"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.frameLayout.rail || a.frameLayout.inlinePanel || !a.chat.PanelOpen() {
		t.Fatalf("layout=%+v open=%v", a.frameLayout, a.chat.PanelOpen())
	}
	foundationInside(t, foundationRect(t, tt, "session-details-panel"), 880, 580)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.chat.PanelOpen() {
		t.Fatal("Escape left panel open")
	}
}

func TestCollapsedSidebarReturnToChatRestoresExpandControl(t *testing.T) {
	a := newDialogTestApp()
	tt := ui.NewTester(a.view, 1180, 780)
	if err := tt.Click("收起侧栏"); err != nil {
		t.Fatal(err)
	}
	// 收起轨与展开侧栏一一对应：主路由直接是轨上的图标按钮。
	if err := tt.Click("文件"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.nav != "files" || !a.frameLayout.rail {
		t.Fatal("route or collapsed sidebar was lost")
	}
	if _, ok := tt.Find("展开侧栏"); !ok {
		t.Fatal("navigation away from chat lost the rail restore action")
	}
	if err := tt.Click("会话"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("展开侧栏"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.nav != "chat" || a.frameLayout.rail {
		t.Fatal("chat header could not restore the sidebar")
	}
}

// Widths saved under the old 216–360 budget (e.g. 263.7 or 360) must not keep
// the sidebar wide after the layout change; current-version widths are kept.
func TestSavedSidebarWidthResetsOlderLayout(t *testing.T) {
	if got := savedSidebarWidth(360, 0); got != theme.SidebarWidth {
		t.Fatalf("old layout width = %v, want default %v", got, theme.SidebarWidth)
	}
	if got := savedSidebarWidth(250, sidebarLayoutVersion); got != 250 {
		t.Fatalf("current layout width = %v, want 250", got)
	}
	if got := savedSidebarWidth(400, sidebarLayoutVersion); got != theme.SidebarMaxWidth {
		t.Fatalf("width not clamped: %v", got)
	}
}

func TestSidebarRestoreClearsTrafficLightsInRailAndNarrowHeader(t *testing.T) {
	a := newDialogTestApp()
	a.frame.rail = true
	tt := ui.NewTester(a.view, 1180, 780)
	bar := ui.TitleBar{Height: 56, Bottom: 34, Left: 74}
	tt.SetTitleBar(bar)
	tt.Frame()
	rail := foundationRect(t, tt, "workspace-sidebar")
	expand := foundationRect(t, tt, "展开侧栏")
	if expand.Y != bar.Bottom+topEdgePad || expand.X+expand.W/2 != rail.X+rail.W/2 {
		t.Fatalf("restore misplaced beneath window controls: %+v", expand)
	}
	if err := tt.Click("展开侧栏"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.frameLayout.rail {
		t.Fatal("rail restore did not expand the sidebar")
	}

	tt.SetSize(600, 580)
	tt.Frame()
	tt.Frame()
	expand = foundationRect(t, tt, "展开侧栏")
	if expand.X < bar.Left {
		t.Fatalf("narrow header overlaps traffic lights: %+v", expand)
	}
	scheduleClick(t, tt, "展开侧栏")
	if !a.frame.overlay {
		t.Fatal("narrow header failed to open navigation")
	}
}
