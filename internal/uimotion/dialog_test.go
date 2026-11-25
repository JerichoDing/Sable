package uimotion

import (
	"bytes"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/components/motion"
	"mygo-pilot/internal/icons"
	"mygo-pilot/internal/theme"
)

func TestCopyFeedbackClockAndLegacyContext(t *testing.T) {
	now := time.Unix(100, 0)
	var f motion.CopyFeedback
	if f.Active(now) {
		t.Fatal("zero feedback is active")
	}
	f.Trigger(now)
	if !f.Active(now.Add(theme.CopyFeedbackHold-time.Nanosecond)) || f.Active(now.Add(theme.CopyFeedbackHold)) {
		t.Fatal("confirmation must end at its deadline")
	}

	// Both API generations use a single deadline per item. After an unrelated
	// rebuild or a repeat copy, expiry must not depend on another input/frame.
	var legacy CopyFeedback
	var active, legacyActive bool
	tt := ui.NewTester(func(c *ui.Context) {
		if ui.ButtonBase(c).Size(80, 32).Label("复制").Clicked() {
			f.Mark(c)
			legacy.Trigger(c.Now())
		}
		active, legacyActive = f.ActiveIn(c), legacy.Active(c)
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
		if !active || !legacyActive || tt.FramePending() {
			t.Fatal("pending confirmation should wait without animating")
		}
	}
	tt.Advance(theme.CopyFeedbackHold / 2)
	if active || legacyActive || tt.FramePending() || len(tt.Announcements()) != 0 {
		t.Fatal("deadline did not silently clear both indicators")
	}
}

func TestFeedbackRespectsReducedMotion(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		t.Run(map[bool]string{false: "animated", true: "reduced"}[reduced], func(t *testing.T) {
			active := false
			var color ui.Color
			var angle float32
			tt := ui.NewTester(func(c *ui.Context) {
				p := theme.PaletteFor(c.Theme())
				button := ui.ButtonBase(c.Key("feedback")).Size(theme.ControlHeightPill, theme.ControlHeightPill).Label("切换反馈")
				target, rotation := p.Card, float32(0)
				if active {
					target, rotation = p.Hover, 180
				}
				color = ColorFade(c, button, "color", target)
				angle = Rotation(c, button, "rotation", rotation)
				button.Background(color).Rotate(angle)
				if button.Clicked() {
					active = !active
				}
			}, 100, 100)
			tt.SetPreferences(ui.Preferences{ReduceMotion: reduced})
			tt.Frame()
			before := color
			if err := tt.Click("切换反馈"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			tt.Advance(theme.ColorFade / 2)
			tt.Frame()
			middleColor, middleAngle := color, angle
			tt.Advance(theme.ColorFade * 2)
			tt.Frame()
			if color == before || angle != 180 {
				t.Fatalf("feedback did not reach target: color=%v angle=%v", color, angle)
			}
			if reduced && (middleColor != color || middleAngle != angle) {
				t.Fatal("reduced motion did not switch directly to the target")
			}
			if !reduced && (middleColor == before || middleColor == color || middleAngle <= 0 || middleAngle >= 180) {
				t.Fatalf("feedback did not animate through intermediate values: color=%v angle=%v", middleColor, middleAngle)
			}
		})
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
		shown = motion.ColorFade(c, box, channel, target)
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

func TestDialogEntranceLifecycleAndReducedMotion(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		t.Run(map[bool]string{false: "animated", true: "reduced"}[reduced], func(t *testing.T) {
			open, value := false, "draft"
			tt := ui.NewTester(func(c *ui.Context) {
				if ui.Button(c, "打开").Label("打开对话框").Clicked() {
					open = true
				}
				ui.DialogBase(c.Key("dialog"), &open, func(back, panel ui.Element) {
					back.Background(theme.PaletteFor(c.Theme()).CardShade)
					panel.Size(280, 130).Background(theme.PaletteFor(c.Theme()).Card).Padding(theme.Space3).Gap(theme.Space3)
					DialogEntrance(c, panel, theme.Space3)
					ui.TextInput(c, &value).Label("草稿").AutoFocus()
					if ui.Button(c, "关闭").Label("关闭对话框").Clicked() {
						open = false
					}
				})
			}, 500, 400)
			tt.SetPreferences(ui.Preferences{ReduceMotion: reduced})
			tt.Frame()
			for i := 0; i < 2; i++ {
				if err := tt.Click("打开对话框"); err != nil {
					t.Fatal(err)
				}
				if !tt.Focused("草稿") {
					t.Fatal("entrance stole input focus")
				}
				first := tt.Image().RGBAAt(250, 245)
				tt.Advance(theme.MotionBase / 2)
				tt.Frame()
				if changed := first != tt.Image().RGBAAt(250, 245); changed == reduced {
					t.Fatalf("visual change = %v, reduced = %v, reopening = %v", changed, reduced, i != 0)
				}
				tt.Advance(2 * theme.MotionSlow)
				if tt.FramePending() {
					t.Fatal("entrance kept requesting frames after settling")
				}
				tt.Key(0, ui.KeyEscape)
				tt.Frame()
				if open {
					t.Fatal("Escape did not close dialog")
				}
			}
		})
	}
}

func TestRestoringMotionDoesNotReplayAlreadyMountedPopup(t *testing.T) {
	open := false
	tt := ui.NewTester(func(c *ui.Context) {
		anchor := ui.ButtonBase(c).Size(80, 32).Label("菜单")
		if anchor.Clicked() {
			open = !open
		}
		ui.PopoverBase(c, anchor, &open, func(panel ui.Element) {
			PopupEntrance(c, panel, theme.Space1)
			panel.Size(120, 64).Background(theme.PaletteFor(c.Theme()).Accent)
		})
	}, 240, 160)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	if err := tt.Click("菜单"); err != nil {
		t.Fatal(err)
	}
	first := bytes.Clone(tt.Image().Pix)
	tt.SetPreferences(ui.Preferences{})
	if tt.FramePending() || !bytes.Equal(tt.Image().Pix, first) {
		t.Fatal("restoring motion replayed the entrance of an open popup")
	}
}

func TestConfirmationIconEntranceRespectsReducedMotion(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		t.Run(map[bool]string{false: "animated", true: "reduced"}[reduced], func(t *testing.T) {
			tt := ui.NewTester(func(c *ui.Context) {
				ui.Box(c).Fill().Center().Children(func() {
					icon := ui.Icon(c, icons.Check).Size(theme.IconBody, theme.IconBody).TextColor(theme.PaletteFor(c.Theme()).Text)
					IconEntrance(c, icon)
				})
			}, 100, 100)
			tt.SetPreferences(ui.Preferences{ReduceMotion: reduced})
			tt.Frame()
			first := append([]byte(nil), tt.Image().Pix...)
			tt.Advance(theme.MotionBase / 2)
			tt.Frame()
			if changed := !bytes.Equal(first, tt.Image().Pix); changed == reduced {
				t.Fatalf("icon changed = %v, reduced motion = %v", changed, reduced)
			}
			tt.Advance(theme.MotionSlow * 2)
			if tt.FramePending() {
				t.Fatal("confirmation icon did not settle")
			}
		})
	}
}

func TestDialogEntranceAcceptsInputBeforeSettling(t *testing.T) {
	open, value := true, ""
	tt := ui.NewTester(func(c *ui.Context) {
		ui.DialogBase(c.Key("dialog"), &open, func(back, panel ui.Element) {
			panel.Size(280, 130).Background(theme.PaletteFor(c.Theme()).Card).Padding(theme.Space3)
			DialogEntrance(c, panel, -theme.Space2)
			ui.TextInput(c, &value).Label("输入").AutoFocus()
		})
	}, 500, 400)
	tt.Frame()
	tt.Type("hello")
	tt.Advance(theme.MotionBase)
	tt.Frame()
	if value != "hello" || !tt.Focused("输入") {
		t.Fatal("entrance lost text or focus")
	}
}

func TestPopupEntrancePreservesFocusAndDismissal(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		t.Run(map[bool]string{false: "animated", true: "reduced"}[reduced], func(t *testing.T) {
			open, value := false, ""
			tt := ui.NewTester(func(c *ui.Context) {
				anchor := ui.Button(c, "菜单").Label("打开菜单")
				if anchor.Clicked() {
					open = !open
				}
				ui.PopoverBase(c.Key("popup"), anchor, &open, func(panel ui.Element) {
					PopupEntrance(c, panel, -theme.Space1)
					panel.Size(220, 90).Padding(theme.Space2).Background(theme.PaletteFor(c.Theme()).Accent).Label("弹出面板")
					ui.TextInput(c, &value).Label("菜单输入").AutoFocus()
				})
			}, 500, 300)
			tt.SetPreferences(ui.Preferences{ReduceMotion: reduced})
			tt.Frame()
			if err := tt.Click("打开菜单"); err != nil {
				t.Fatal(err)
			}
			if !tt.Focused("菜单输入") {
				t.Fatal("popup did not focus input")
			}
			r, ok := tt.Find("弹出面板")
			if !ok {
				t.Fatal("missing popup")
			}
			x, y := int(r.X+r.W/2), int(r.Y+r.H-theme.Space2)
			first := tt.Image().RGBAAt(x, y)
			tt.Advance(theme.MotionBase / 2)
			tt.Frame()
			if changed := first != tt.Image().RGBAAt(x, y); changed == reduced {
				t.Fatalf("popup visual change = %v, reduced = %v", changed, reduced)
			}
			tt.Type("query")
			tt.Advance(theme.MotionBase)
			tt.Frame()
			if value != "query" || !tt.Focused("菜单输入") {
				t.Fatal("popup entrance interfered with input")
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if open {
				t.Fatal("Escape did not dismiss popup")
			}
		})
	}
}

func TestDialogEntranceStopsWhenReducedMotionTurnsOn(t *testing.T) {
	open := true
	tt := ui.NewTester(func(c *ui.Context) {
		ui.DialogBase(c.Key("dialog"), &open, func(back, panel ui.Element) {
			panel.Size(280, 130).Background(theme.PaletteFor(c.Theme()).Accent)
			DialogEntrance(c, panel, theme.Space3)
		})
	}, 500, 400)
	tt.Frame()
	tt.Advance(theme.MotionBase / 4)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	settled := tt.Image().RGBAAt(250, 245)
	tt.Advance(theme.MotionBase)
	tt.Frame()
	if tt.Image().RGBAAt(250, 245) != settled {
		t.Fatal("entrance continued after enabling reduced motion")
	}
	if tt.FramePending() {
		t.Fatal("entrance kept requesting frames after reduced motion")
	}
}
