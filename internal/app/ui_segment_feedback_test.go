package app

import (
	"bytes"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/theme"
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

func TestBotRoleSegmentPaintAnimationAndReducedMotion(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, reduced := range []bool{false, true} {
			a, selected, motion := &App{}, 1, &segmentMotion{}
			tt := foundationTester(a, 320, 80, func(c *ui.Context) {
				a.settingsSegmentWithMotion(c, &selected, false, motion, "Left", "Right")
			})
			tt.SetDark(dark)
			tt.SetPreferences(ui.Preferences{ReduceMotion: reduced})
			tt.Frame()
			if err := tt.Click("Left"); err != nil {
				t.Fatal(err)
			}
			if selected != 0 {
				t.Fatal("radio did not select Left")
			}
			first, moving := motion.position(0, tt.Now(), reduced)
			if reduced {
				if moving || first != 0 {
					t.Fatalf("reduced motion did not snap: %v", first)
				}
			} else {
				if !moving || first <= 0 {
					t.Fatalf("animation did not start: %v", first)
				}
				img := tt.Image()
				if img.RGBAAt(2, int(theme.SettingsSegmentHeight/2)) == img.RGBAAt(5, int(theme.SettingsSegmentHeight/2)) {
					t.Fatal("new choice had no immediate destination indicator")
				}
				tt.Advance(theme.MotionBase / 4)
				middle, stillMoving := motion.position(0, tt.Now(), false)
				if !stillMoving || middle <= 0 || middle >= first {
					t.Fatalf("animation did not advance: %v -> %v", first, middle)
				}
				tt.Advance(theme.MotionSlow)
				last, stillMoving := motion.position(0, tt.Now(), false)
				if stillMoving || last != 0 {
					t.Fatalf("animation did not settle: %v", last)
				}
				if tt.FramePending() {
					t.Fatal("settled segment still requests animation frames")
				}
				// At rest, the left top edge is selected (SegmentThumb) and the right is track.
				img, thumb := tt.Image(), a.pal.SegmentThumb
				left, right := img.RGBAAt(20, 4), img.RGBAAt(int(theme.SettingsSegmentWidth)-20, 4)
				distance := func(p uint8, q uint8) int {
					if p > q {
						return int(p - q)
					}
					return int(q - p)
				}
				if distance(left.R, thumb.R) >= distance(right.R, thumb.R) {
					t.Fatalf("paint did not reach final choice: left=%v right=%v thumb=%v", left, right, thumb)
				}
			}
		}
	}
}

func TestBotRoleSegmentRetargetAndMotionPreference(t *testing.T) {
	var motion segmentMotion
	start := time.Unix(100, 0)
	if x, moving := motion.position(1, start, false); x != 1 || moving {
		t.Fatal("initial position animated")
	}
	motion.position(0, start, false)
	midTime := start.Add(theme.MotionBase / 4)
	middle, moving := motion.position(0, midTime, false)
	if !moving || middle <= 0 || middle >= 1 {
		t.Fatalf("invalid intermediate position %v", middle)
	}
	retarget, moving := motion.position(1, midTime, false)
	if !moving || retarget != middle {
		t.Fatal("retarget jumped instead of continuing from current position")
	}
	later, moving := motion.position(1, midTime.Add(theme.MotionBase/4), false)
	if !moving || later <= middle || later >= 1 {
		t.Fatal("retarget moved in the wrong direction")
	}
	if x, moving := motion.position(0, midTime.Add(theme.MotionBase/4), true); x != 0 || moving {
		t.Fatal("reduced motion did not snap")
	}
	if x, moving := motion.position(0, midTime.Add(theme.MotionSlow), false); x != 0 || moving {
		t.Fatal("old motion resumed after preference changed")
	}
}

// A setting often copies persisted state to a frame-local variable. The track,
// not that temporary address, owns its animation across redraws.
func TestSharedSettingsSegmentRetainsMotionForFrameLocalValue(t *testing.T) {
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
			if changed := !bytes.Equal(first, tt.Image().Pix); changed == reduced {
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

func TestSharedSegmentMotionAndReducedMotion(t *testing.T) {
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
			if changed := !bytes.Equal(first, tt.Image().Pix); changed == reduced {
				t.Fatalf("motion changed = %v, reduced = %v", changed, reduced)
			}
			tt.Advance(theme.MotionSlow)
			if tt.FramePending() {
				t.Fatal("settled segment continues requesting frames")
			}
		})
	}
}
