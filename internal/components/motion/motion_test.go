package motion

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"sable/internal/theme"
)

func TestCopyFeedbackDeadlineAndAnnouncement(t *testing.T) {
	now := time.Unix(100, 0)
	var f CopyFeedback
	if f.Active(now) {
		t.Fatal("zero feedback is active")
	}
	f.Trigger(now)
	if !f.Active(now.Add(theme.CopyFeedbackHold-time.Nanosecond)) || f.Active(now.Add(theme.CopyFeedbackHold)) {
		t.Fatal("confirmation must end at its deadline")
	}

	// Repeating a copy extends the deadline without scheduling continuous frames.
	var active bool
	tt := ui.NewTester(func(c *ui.Context) {
		if ui.ButtonBase(c).Size(80, 32).Label("复制").Clicked() {
			f.Mark(c)
		}
		active = f.ActiveIn(c)
	}, 120, 80)
	for range 2 {
		if err := tt.Click("复制"); err != nil {
			t.Fatal(err)
		}
		if notices := tt.Announcements(); len(notices) != 1 || notices[0] != "已复制" {
			t.Fatalf("one announcement per activation: %v", notices)
		}
		tt.Advance(theme.CopyFeedbackHold / 2)
		tt.Frame()
		if !active || tt.FramePending() {
			t.Fatal("pending confirmation should wait without animating")
		}
	}
	tt.Advance(theme.CopyFeedbackHold / 2)
	if active || tt.FramePending() || len(tt.Announcements()) != 0 {
		t.Fatal("deadline did not silently clear the indicator")
	}
}

func TestColorFadePreferenceChangesDoNotResumeStaleMotion(t *testing.T) {
	active := false
	var shown, target ui.Color
	tt := ui.NewTester(func(c *ui.Context) {
		p := theme.PaletteFor(c.Theme())
		target = p.Card
		if active {
			target = p.Hover
		}
		box := ui.Box(c.Key("color-feedback")).Size(theme.ControlHeightPill, theme.ControlHeightPill)
		shown = ColorFade(c, box, "color", target)
		box.Background(shown)
	}, 100, 100)
	tt.Frame()
	active = true
	tt.Frame()
	tt.Advance(theme.ColorFade / 4)
	tt.Frame()
	if shown == target {
		t.Fatal("normal motion did not start")
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if shown != target {
		t.Fatal("enabling reduced motion did not snap to target")
	}
	active = false
	tt.Frame()
	if shown != target {
		t.Fatal("reduced motion did not update target immediately")
	}
	tt.Advance(theme.ColorFade * 2)
	if tt.FramePending() {
		t.Fatal("reduced color feedback continued requesting frames")
	}
	tt.SetPreferences(ui.Preferences{})
	tt.Frame()
	if shown != target {
		t.Fatal("restoring motion revived an outdated color")
	}
}

func TestColorFadeThemeRoundTripInvalidatesPaletteSpecificKeys(t *testing.T) {
	active := false
	var shown, target ui.Color
	tt := ui.NewTester(func(c *ui.Context) {
		p := theme.PaletteFor(c.Theme())
		channel := "light surface"
		if p.Dark {
			channel = "dark surface"
		}
		target = p.Card
		if active {
			target = p.Accent
		}
		box := ui.Box(c.Key("surface")).Size(32, 32)
		shown = ColorFade(c, box, channel, target)
		box.Background(shown)
	}, 80, 80)
	active = true
	tt.Frame()
	tt.Advance(theme.ColorFade / 4)
	tt.Frame()
	if shown == target {
		t.Fatal("expected an in-flight light-theme transition")
	}
	tt.SetDark(true)
	tt.SetDark(false)
	if shown != target || tt.FramePending() {
		t.Fatal("returning to a previously used channel revived its obsolete color")
	}
}

func TestReducedColorFeedbackDoesNotScheduleFrames(t *testing.T) {
	active := false
	tt := ui.NewTester(func(c *ui.Context) {
		p := theme.PaletteFor(c.Theme())
		target := p.Card
		if active {
			target = p.Hover
		}
		box := ui.Box(c.Key("color-feedback")).Size(theme.ControlHeightPill, theme.ControlHeightPill)
		box.Background(ColorFade(c, box, "color", target))
	}, 100, 100)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	active = true
	tt.Frame()
	if tt.FramePending() {
		t.Fatal("reduced color feedback scheduled animation frames")
	}
}

func TestPressAndReleasePaintImmediately(t *testing.T) {
	var shown, target ui.Color
	tt := ui.NewTester(func(c *ui.Context) {
		p := theme.PaletteFor(c.Theme())
		b := ui.ButtonBase(c).Label("按钮").Size(60, 32)
		target = p.Card
		if b.Hovered() {
			target = p.Hover
		}
		if b.Pressed() {
			target = p.Press
		}
		shown = ColorFade(c, b, "button-bg", target)
		b.Background(shown)
	}, 160, 100)
	tt.Move(120, 80)
	tt.Move(20, 16)
	tt.Advance(theme.ColorFade / 3)
	tt.Press(20, 16)
	tt.Frame()
	if shown != target {
		t.Fatal("press waited for hover animation")
	}
	tt.Release(20, 16)
	tt.Frame()
	if shown != target {
		t.Fatal("release animated back from the pressed state")
	}
}

func TestKeyboardActivationPaintsNewSelectionImmediately(t *testing.T) {
	var selected bool
	var shown, target ui.Color
	tt := ui.NewTester(func(c *ui.Context) {
		p := theme.PaletteFor(c.Theme())
		b := ui.ButtonBase(c).Label("选择").Size(60, 32)
		target = p.Card
		if selected {
			target = p.Accent
		}
		shown = ColorFade(c, b, "selection", target)
		if b.Clicked() {
			selected = !selected
		}
	}, 160, 100)
	tt.Key(0, ui.KeyTab)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !selected || shown != target {
		t.Fatal("keyboard selection waited for a pointer animation")
	}
}
