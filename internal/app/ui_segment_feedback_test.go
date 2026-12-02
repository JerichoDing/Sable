package app

import (
	"bytes"
	"testing"

	"github.com/egoist/mygo/ui"
	"sable/internal/theme"
)

// The visible choice must agree with radio state on the click frame in both
// directions, even if no further frame or pointer event is requested.
func TestSettingsSegmentSelectionPaintsOnClick(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a, selected := &App{}, 1
		tt := foundationTester(a, 320, 80, func(c *ui.Context) { a.settingsSegment(c, &selected, "Left", "Right") })
		tt.SetDark(dark)
		tt.Frame()
		for _, want := range []struct {
			label string
			index int
		}{{"Left", 0}, {"Right", 1}} {
			if err := tt.Click(want.label); err != nil {
				t.Fatal(err)
			}
			if selected != want.index {
				t.Fatal("radio state did not change")
			}
			r := foundationRect(t, tt, want.label)
			x, y := int(r.X), int(r.Y+r.H/2)
			img := tt.Image()
			if img.RGBAAt(x, y) == img.RGBAAt(x+3, y) {
				t.Fatalf("dark=%v selected=%d: click frame lacks destination marker", dark, want.index)
			}
			tt.Advance(theme.MotionSlow)
			tt.Frame()
		}
	}
}

func TestSharedSettingsSegmentPaintsFrameLocalValueImmediately(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		t.Run(map[bool]string{false: "animated", true: "reduced"}[reduced], func(t *testing.T) {
			a, saved := &App{}, 0
			tt := foundationTester(a, 320, 80, func(c *ui.Context) {
				choice := saved
				if a.settingsSegment(c, &choice, "Left", "Right") {
					saved = choice
				}
			})
			tt.SetPreferences(ui.Preferences{ReduceMotion: reduced})
			tt.Frame()
			if err := tt.Click("Right"); err != nil {
				t.Fatal(err)
			}
			if saved != 1 {
				t.Fatal("choice was not committed")
			}
			first := append([]byte(nil), tt.Image().Pix...)
			tt.Advance(theme.MotionBase / 2)
			tt.Frame()
			if changed := !bytes.Equal(first, tt.Image().Pix); changed {
				t.Fatalf("motion changed = %v, reduced = %v", changed, reduced)
			}
			tt.Advance(theme.MotionSlow)
			tt.Frame()
			if tt.FramePending() {
				t.Fatal("settled shared segment continues requesting frames")
			}
			if saved != 1 {
				t.Fatal("animation changed the saved value")
			}
		})
	}
}

func TestSharedSegmentPaintsImmediately(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		t.Run(map[bool]string{false: "animated", true: "reduced"}[reduced], func(t *testing.T) {
			a, selected := &App{}, 0
			tt := foundationTester(a, 320, 80, func(c *ui.Context) { segmented(c, &selected, "First", "Second") })
			tt.SetPreferences(ui.Preferences{ReduceMotion: reduced})
			tt.Frame()
			if err := tt.Click("Second"); err != nil {
				t.Fatal(err)
			}
			if selected != 1 {
				t.Fatal("selection did not change")
			}
			first := append([]byte(nil), tt.Image().Pix...)
			tt.Advance(theme.MotionBase / 2)
			tt.Frame()
			if changed := !bytes.Equal(first, tt.Image().Pix); changed {
				t.Fatalf("motion changed = %v, reduced = %v", changed, reduced)
			}
			tt.Advance(theme.MotionSlow)
			if tt.FramePending() {
				t.Fatal("settled segment continues requesting frames")
			}
		})
	}
}
