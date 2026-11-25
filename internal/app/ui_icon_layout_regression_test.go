package app

import (
	"image"
	"image/color"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/components/audio"
	"mygo-pilot/internal/theme"
)

func iconRowsTester(a *App) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		a.pal = theme.PaletteFor(c.Theme())
		// Navigation now lives in the brand popover; exercise those same rows.
		ui.Column(c).Fill().Padding(theme.Space3).Gap(theme.Space1).Background(a.pal.Sidebar).Children(func() { a.workspaceRoutes(c) })
	}, 232, 520)
}

func iconCrop(img *image.RGBA, row ui.Rect) []color.RGBA {
	// navItem keeps the icon at Space3 from the row's leading edge. Cropping
	// only the icon slot avoids comparing the label or selected checkmark.
	x0 := int(row.X + theme.Space3)
	y0 := int(row.Y + (row.H-theme.IconNav)/2)
	n := int(theme.IconNav)
	out := make([]color.RGBA, 0, n*n)
	for y := y0; y < y0+n; y++ {
		for x := x0; x < x0+n; x++ {
			out = append(out, img.RGBAAt(x, y))
		}
	}
	return out
}

func TestUIIconAndNavigationLayout(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(map[bool]string{false: "light", true: "dark"}[dark], func(t *testing.T) {
			a := &App{nav: "chat"}
			tt := iconRowsTester(a)
			tt.SetDark(dark)
			tt.Frame()
			labels := []string{"会话", "团队", "文件", "规划", "记忆", "回顾", "终端", "浏览器", "电脑控制", "Agent", "渠道"}
			var previous ui.Rect
			for i, label := range labels {
				r, ok := tt.Find(label)
				if !ok || r.W <= 0 || r.H < theme.ControlHeightRow {
					t.Fatalf("%s nav row missing or too short: %+v", label, r)
				}
				if i > 0 && r.Y <= previous.Y {
					t.Fatalf("navigation rows are not ordered: %s=%+v previous=%+v", label, r, previous)
				}
				if r.X < 0 || r.X+r.W > 232 || r.Y < 0 || r.Y+r.H > 520 {
					t.Fatalf("navigation row clipped: %s=%+v", label, r)
				}
				previous = r
			}

			memoryRow, _ := tt.Find("记忆")
			reviewRow, _ := tt.Find("回顾")
			memoryIcon := iconCrop(tt.Image(), memoryRow)
			reviewIcon := iconCrop(tt.Image(), reviewRow)
			same := true
			for i := range memoryIcon {
				if memoryIcon[i] != reviewIcon[i] {
					same = false
					break
				}
			}
			if same {
				t.Fatal("记忆和回顾仍使用完全相同的图标像素")
			}
		})
	}
}

func TestSidebarWorkspaceMenuKeyboardCrossesGroups(t *testing.T) {
	for _, rail := range []bool{false, true} {
		a := &App{nav: "chat"}
		a.frameLayout.rail = rail
		now := time.Unix(100, 0)
		player := &testClickPlayer{}
		a.clickAudio = audio.New(player, audio.Options{Enabled: true, Now: func() time.Time { now = now.Add(time.Second); return now }})
		tt := ui.NewTester(func(c *ui.Context) {
			a.pal = theme.PaletteFor(c.Theme())
			ui.Column(c).Fill().Children(func() {
				if rail {
					a.workspaceTools(c)
				} else {
					a.sidebarTopBar(c)
				}
			})
		}, 400, 520)
		if err := tt.Click("工作区工具"); err != nil {
			t.Fatal(err)
		}
		if !tt.Focused("会话") {
			t.Fatalf("rail=%v: no initial route focus", rail)
		}
		player.events = nil
		tt.Key(0, ui.KeyEnd)
		if !tt.Focused("渠道") || a.nav != "chat" || len(player.events) != 0 {
			t.Fatalf("rail=%v: End should only move focus across sections", rail)
		}
		tt.Key(0, ui.KeyEnter)
		if a.workspaceMenu || a.nav != "channels" || !tt.Focused("工作区工具") || len(player.events) != 1 || player.events[0] != audio.EventPage {
			t.Fatalf("rail=%v: route activation: nav=%q focused=%v sound=%v", rail, a.nav, tt.Focused("工作区工具"), player.events)
		}
		if err := tt.Click("工作区工具"); err != nil {
			t.Fatal(err)
		}
		tt.Key(0, ui.KeyEscape)
		if a.workspaceMenu || !tt.Focused("工作区工具") || a.nav != "channels" {
			t.Fatalf("rail=%v: Escape must return to its own trigger", rail)
		}
	}
}

func TestUIIconSelectedStateKeepsRowGeometry(t *testing.T) {
	for _, nav := range []string{"chat", "memory", "review", "planning", "browser", "terminal", "channels"} {
		a := &App{nav: nav}
		tt := iconRowsTester(a)
		tt.Frame()
		row, ok := tt.Find(map[string]string{"chat": "会话", "memory": "记忆", "review": "回顾", "planning": "规划", "browser": "浏览器", "terminal": "终端", "channels": "渠道"}[nav])
		if !ok || row.H < theme.ControlHeightRow || row.X < 0 || row.X+row.W > 232 {
			t.Fatalf("selected nav %s has invalid geometry: %+v", nav, row)
		}
		if _, ok := tt.Find("nav-selected-" + nav); !ok {
			t.Fatalf("selected nav %s has no non-color selection marker", nav)
		}
	}
}
