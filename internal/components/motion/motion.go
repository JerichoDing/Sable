// Package motion provides theme-aware micro-transitions, entrance poses, copy
// confirmations, and gliding hover-track state that respect ReduceMotion.
package motion

import (
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/theme"
)

type fadeState struct {
	reduced, dark bool
	bg, accent    ui.Color
	epoch         uint64
}

type fadeChannel struct {
	key   string
	epoch uint64
}

// ColorFade animates within one theme and motion preference. Start a new
// channel after appearance, color theme, accent, or motion preference changes:
// a suspended mid-hover or old-theme color must not reappear.
func ColorFade(c *ui.Context, el ui.Element, key string, target ui.Color) ui.Color {
	t := c.Theme()
	reduced, dark, bg, accent := c.Preferences().ReduceMotion, t.Dark, t.Background, t.Accent
	// Preferences belong to the element, not an individual property. Sharing
	// the epoch also invalidates callers' palette-specific channel names.
	state := ui.Local(el, "motion-color-preferences", func() fadeState {
		return fadeState{reduced: reduced, dark: dark, bg: bg, accent: accent}
	})
	if state.reduced != reduced || state.dark != dark || state.bg != bg || state.accent != accent {
		state.reduced, state.dark, state.bg, state.accent = reduced, dark, bg, accent
		state.epoch++
	}
	if reduced {
		return target
	}
	return el.AnimateColor(fadeChannel{key, state.epoch}, target, ui.Animation{Duration: theme.ColorFade})
}

func scalarFade(c *ui.Context, el ui.Element, key string, target float32, duration time.Duration) float32 {
	if c.Preferences().ReduceMotion {
		return el.Jump(key, target)
	}
	return el.AnimateTo(key, target, ui.Animation{Duration: duration})
}

// Rotation animates a disclosure glyph's angle, snapping under ReduceMotion.
func Rotation(c *ui.Context, el ui.Element, key string, target float32) float32 {
	return scalarFade(c, el, key, target, theme.ColorFade)
}

// EdgeShown fades a scroll-edge material without changing its layout.
func EdgeShown(c *ui.Context, el ui.Element, shown bool) float32 {
	var target float32
	if shown {
		target = 1
	}
	return scalarFade(c, el, "edge-shown", target, theme.ScrollEdgeFade)
}

type entranceState struct {
	started time.Time
	skipped bool
}

func entrance(c *ui.Context, panel ui.Element, key string, offsetY float32) {
	state := ui.Local(panel, key, func() entranceState { return entranceState{started: c.Now()} })
	if c.Preferences().ReduceMotion {
		state.skipped = true
	}
	// Turning motion back on is not a new mount.
	if state.skipped {
		return
	}
	pose := ui.Pose{}
	if !c.Now().After(state.started) {
		pose = ui.Pose{Y: offsetY, Scale: theme.MenuEnterScale, Fade: 1}
		c.AnimationFrame()
	}
	panel.AnimatePose(pose, ui.Snappy)
}

// PopupEntrance applies a restrained scale + Y entrance for popovers/menus.
func PopupEntrance(c *ui.Context, panel ui.Element, offsetY float32) {
	entrance(c, panel, "popup-entered", offsetY)
}

// DialogEntrance applies a subtle scale + slide entrance for centered dialogs.
func DialogEntrance(c *ui.Context, panel ui.Element, offsetY float32) {
	entrance(c, panel, "dialog-entered", offsetY)
}

// IconEntrance fades and scales in a newly mounted confirmation glyph.
func IconEntrance(c *ui.Context, icon ui.Element) {
	entrance(c, icon, "icon-entered", 0)
}

// CopyFeedback tracks a brief confirmation window after a copy action.
type CopyFeedback struct {
	until time.Time
}

// Trigger marks a successful copy for theme.CopyFeedbackHold.
func (f *CopyFeedback) Trigger(now time.Time) {
	f.until = now.Add(theme.CopyFeedbackHold)
}

// Active reports whether the confirmation indicator should still show.
func (f *CopyFeedback) Active(now time.Time) bool {
	return !f.until.IsZero() && now.Before(f.until)
}

// Mark confirms a UI copy, announces it once, and wakes the view at expiry.
func (f *CopyFeedback) Mark(c *ui.Context) {
	f.Trigger(c.Now())
	c.After(theme.CopyFeedbackHold)
	c.Announce("已复制")
	c.Invalidate()
}

// ActiveIn uses the UI clock and keeps the expiry wakeup across rebuilds.
// It neither announces again nor requests continuous animation frames.
func (f *CopyFeedback) ActiveIn(c *ui.Context) bool {
	now := c.Now()
	if !f.Active(now) {
		return false
	}
	c.After(f.until.Sub(now))
	return true
}

// GlideTrack holds animated vertical highlight coordinates for Beautiful UI's
// gliding navigation hover indicator. Under ReduceMotion it snaps immediately.
type GlideTrack struct {
	Visible  bool
	TargetY  float32
	TargetH  float32
	CurrentY float32
	CurrentH float32
	Last     time.Time
}

// Reset hides the gliding highlight (for example, when pointer leaves the list).
func (g *GlideTrack) Reset() {
	g.Visible = false
	g.Last = time.Time{}
}

// SetTarget updates the desired highlight band in container-local coordinates.
func (g *GlideTrack) SetTarget(y, h float32) {
	if !g.Visible {
		g.CurrentY, g.CurrentH = y, h
	}
	g.Visible = true
	g.TargetY, g.TargetH = y, h
}

// Step advances CurrentY/CurrentH toward TargetY/TargetH and reports whether
// another animation frame is required.
func (g *GlideTrack) Step(now time.Time, reduced bool) bool {
	if !g.Visible {
		return false
	}
	if reduced || g.Last.IsZero() {
		g.CurrentY, g.CurrentH = g.TargetY, g.TargetH
		g.Last = now
		return false
	}
	dt := float32(now.Sub(g.Last).Seconds())
	g.Last = now
	if dt <= 0 {
		return g.CurrentY != g.TargetY || g.CurrentH != g.TargetH
	}
	alpha := min(float32(1), dt*18)
	g.CurrentY += (g.TargetY - g.CurrentY) * alpha
	g.CurrentH += (g.TargetH - g.CurrentH) * alpha
	if abs32(g.TargetY-g.CurrentY) < 0.5 && abs32(g.TargetH-g.CurrentH) < 0.5 {
		g.CurrentY, g.CurrentH = g.TargetY, g.TargetH
		return false
	}
	return true
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// Install attaches a persistent GlideTrack highlight layer to container so child
// rows calling ObserveRow glide smoothly across hover/focus targets.
func (g *GlideTrack) Install(c *ui.Context, container ui.Element, color ui.Color, radius float32) {
	state := ui.Local(container, "glide-track", func() GlideTrack { return GlideTrack{} })
	*g = *state
	g.Visible = false
	reduced := c.Preferences().ReduceMotion
	container.Draw(func(painter *ui.Painter, r ui.Rect) {
		if !g.Visible {
			state.Reset()
			return
		}
		state.TargetY = g.TargetY
		state.TargetH = g.TargetH
		if !state.Visible {
			state.CurrentY = g.TargetY
			state.CurrentH = g.TargetH
			state.Visible = true
		}
		if state.Step(painter.Now(), reduced) {
			painter.AnimationFrame()
		}
		if state.CurrentH > 0 {
			painter.Fill(ui.Rect{
				X: r.X,
				Y: r.Y + state.CurrentY,
				W: r.W,
				H: state.CurrentH,
			}, color, radius)
		}
	})
}

// ObserveRow records row's vertical offset when hovered or focused.
func (g *GlideTrack) ObserveRow(row ui.Element, index int, active bool) {
	if !active {
		return
	}
	b := row.Bounds()
	if b.H > 0 {
		g.SetTarget(b.Y, b.H)
	} else {
		rowH := float32(32)
		g.SetTarget(float32(index)*(rowH+4), rowH)
	}
}
