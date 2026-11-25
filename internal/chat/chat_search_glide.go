package chat

import (
	"time"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/theme"
)

// searchGlide paints beneath virtualized result rows. It stores geometry, not
// element handles, because MyGo may repaint without rebuilding the list.
type searchGlide struct {
	key              string
	from, target     ui.Rect
	started          time.Time
	visible, reduced bool
}

func (g *searchGlide) reset() { *g = searchGlide{} }

func (g *searchGlide) observe(c *ui.Context, row ui.Element, key string) bool {
	r := row.LayoutBounds()
	if r.W <= 0 || r.H <= 0 {
		// A newly mounted virtual row has no previous layout yet. Its own
		// background supplies immediate feedback until the next frame.
		c.AnimationFrame()
		return false
	}
	now, reduced := c.Now(), c.Preferences().ReduceMotion
	if g.key == "" || reduced {
		g.from, g.target, g.started = r, r, now
	} else if g.key != key {
		g.from, _ = g.position(now)
		g.target, g.started = r, now
	} else if g.target != r {
		// Scrolling moves both ends together instead of animating against
		// the viewport. Resize follows the current row immediately.
		dx, dy := r.X-g.target.X, r.Y-g.target.Y
		g.from.X += dx
		g.from.Y += dy
		g.from.W, g.from.H = r.W, r.H
		g.target = r
	}
	g.key, g.visible, g.reduced = key, true, reduced
	return true
}

func (g *searchGlide) position(now time.Time) (ui.Rect, bool) {
	if g.reduced || g.from == g.target {
		return g.target, false
	}
	t := float32(now.Sub(g.started)) / float32(theme.MotionBase)
	if t >= 1 {
		return g.target, false
	}
	if t < 0 {
		t = 0
	}
	t = ui.EaseOut(t)
	mix := func(a, b float32) float32 { return a + (b-a)*t }
	return ui.Rect{X: mix(g.from.X, g.target.X), Y: mix(g.from.Y, g.target.Y), W: mix(g.from.W, g.target.W), H: mix(g.from.H, g.target.H)}, true
}

func (g *searchGlide) draw(p *ui.Painter, bounds ui.Rect, key string, pal theme.Palette) {
	if !g.visible || key == "" || g.key != key {
		return
	}
	r, moving := g.position(p.Now())
	p.Clip(bounds, 0, func() {
		p.Fill(r, pal.Press, theme.RadiusCard)
		if moving {
			// The cursor and Enter change immediately, even on a long glide.
			p.Stroke(g.target, pal.Muted, theme.RadiusCard, theme.BorderHairline)
		}
	})
	if moving {
		p.AnimationFrame()
	}
}
