package app

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/theme"
)

func TestSharedFeedbackHoverRespectsMotionPreference(t *testing.T) {
	for _, kind := range []string{"row", "settings"} {
		for _, dark := range []bool{false, true} {
			for _, reduced := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/dark=%v/reduced=%v", kind, dark, reduced), func(t *testing.T) {
					a := &App{}
					tt := ui.NewTester(func(c *ui.Context) {
						a.pal = theme.PaletteFor(c.Theme())
						ui.Box(c).Fill().Padding(theme.Space4).Background(a.pal.Bg).Children(func() {
							b := ui.ButtonBase(c.Key("feedback")).Size(theme.ControlHeightPill*2, theme.ControlHeightPill).Label("共享反馈")
							if kind == "row" {
								listRowFeedback(c, b, a.pal, false)
							} else {
								a.settingsControlFeedback(c, b, a.pal.Card, false, false)
							}
						})
					}, 160, 120)
					tt.SetDark(dark)
					tt.SetPreferences(ui.Preferences{ReduceMotion: reduced})
					tt.Move(150, 110)
					tt.Frame()
					r, ok := tt.Find("共享反馈")
					if !ok {
						t.Fatal("feedback control missing")
					}
					x, y := int(r.X+r.W/2), int(r.Y+r.H/2)
					idle := tt.Image().RGBAAt(x, y)
					tt.Move(r.X+r.W/2, r.Y+r.H/2)
					tt.Frame()
					tt.Advance(theme.ColorFade / 2)
					tt.Frame()
					middle := tt.Image().RGBAAt(x, y)
					tt.Advance(theme.ColorFade * 2)
					tt.Frame()
					hover := tt.Image().RGBAAt(x, y)
					if hover == idle {
						t.Fatal("hover has no visual feedback")
					}
					if reduced && middle != hover {
						t.Fatal("reduced motion did not show hover immediately")
					}
					if !reduced && (middle == idle || middle == hover) {
						t.Fatalf("hover skipped its fade: idle=%v middle=%v hover=%v", idle, middle, hover)
					}
				})
			}
		}
	}
}
