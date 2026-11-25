// Package feedback provides Beautiful UI PixelLoader (Drive/Dots/Orbit),
// Spinner, Progress and Skeleton primitives. All animated primitives respect
// ReduceMotion and stop scheduling animation frames when inactive.
package feedback

import (
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/components/audio"
	"mygo-pilot/internal/theme"
)

// PixelVariant selects the 3x3 pixel-grid choreography.
type PixelVariant int

const (
	PixelDrive PixelVariant = iota // Square 4px cells, chevron wavefront driving right (650ms)
	PixelDots                      // Circular 4px cells, chevron wavefront (650ms)
	PixelOrbit                     // Perimeter comet lapping the 3x3 grid (950ms)
)

// PixelLoaderOptions configures PixelLoader.
type PixelLoaderOptions struct {
	Key     string
	Variant PixelVariant
	Active  bool     // When false, renders static dim grid and schedules zero frames
	Color   ui.Color // Optional override; defaults to p.Text
	Label   string   // Optional accessible label
}

// Drive chevron wavefront delays in ms: delay(r,c) = (c + |r - 1|) * 90.
// Matches Beautiful UI's exact 3x3 Drive pattern with 650ms cycle.
var driveDelays = [9]float64{
	90, 180, 270,
	0, 90, 180,
	90, 180, 270,
}

// Orbit perimeter order: 0,1,2,5,8,7,6,3 (center cell 4 stays dim).
var orbitDelays = [9]float64{
	0, 110, 220,
	770, -1, 330,
	660, 550, 440,
}

// pixelOpacity evaluates Beautiful UI's pixel-on keyframe:
// 0% -> 0.15, 18%..42% -> 1.0, 62%..100% -> 0.15.
func pixelOpacity(phase float64) float32 {
	phase = phase - math.Floor(phase)
	switch {
	case phase < 0.18:
		t := phase / 0.18
		// ease-in-out approximation
		e := t * t * (3 - 2*t)
		return float32(0.15 + 0.85*e)
	case phase <= 0.42:
		return 1.0
	case phase < 0.62:
		t := (phase - 0.42) / 0.20
		e := t * t * (3 - 2*t)
		return float32(1.0 - 0.85*e)
	default:
		return 0.15
	}
}

// PixelLoader renders Beautiful UI's 3x3 4px pixel grid (1.5px gap, 15x15 DIP).
// Under ReduceMotion or Active=false it renders a static, distinguishable pattern
// without requesting animation frames.
func PixelLoader(c *ui.Context, opts PixelLoaderOptions) ui.Element {
	p := theme.PaletteFor(c.Theme())
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	ink := opts.Color
	if ink.A == 0 {
		ink = p.Text
	}
	reduced := c.Preferences().ReduceMotion
	const cell = float32(4)
	const gap = float32(1.5)
	const total = cell*3 + gap*2

	box := ui.Box(ctx).Size(total, total).Shrink(0)
	if opts.Label != "" {
		box.Label(opts.Label)
	}
	box.Draw(func(painter *ui.Painter, r ui.Rect) {
		delays := driveDelays
		cycleMs := float64(theme.MotionPixelDrive.Milliseconds())
		radius := float32(1)
		switch opts.Variant {
		case PixelDots:
			radius = cell / 2
		case PixelOrbit:
			delays = orbitDelays
			cycleMs = float64(theme.MotionPixelOrbit.Milliseconds())
		}
		nowMs := float64(painter.Now().UnixMilli())
		for i := 0; i < 9; i++ {
			row := i / 3
			col := i % 3
			x := r.X + float32(col)*(cell+gap)
			y := r.Y + float32(row)*(cell+gap)
			var alpha float32
			if delays[i] < 0 {
				alpha = 0.08
			} else if !opts.Active {
				alpha = 0.22
			} else if reduced {
				// Static chevron highlight so active state stays legible under ReduceMotion.
				if row == 1 || col == 1 {
					alpha = 0.72
				} else {
					alpha = 0.24
				}
			} else {
				phase := (nowMs - delays[i]) / cycleMs
				alpha = pixelOpacity(phase)
			}
			painter.Fill(ui.Rect{X: x, Y: y, W: cell, H: cell}, ink.Alpha(alpha), radius)
		}
		if opts.Active && !reduced {
			painter.AnimationFrameRate(30)
		}
	})
	return box
}

// Spinner renders a compact circular rotating indicator (stops under ReduceMotion
// or Active=false).
func Spinner(c *ui.Context, size float32, active bool, color ui.Color) ui.Element {
	p := theme.PaletteFor(c.Theme())
	if size <= 0 {
		size = theme.IconSmall
	}
	if color.A == 0 {
		color = p.Muted
	}
	reduced := c.Preferences().ReduceMotion
	return ui.Box(c).Size(size, size).Shrink(0).Draw(func(painter *ui.Painter, r ui.Rect) {
		// Base subtle track ring.
		painter.Stroke(r, color.Alpha(0.22), size/2, 1.6)
		// Highlight dot orbiting perimeter so no unsupported arc API is required.
		angle := -math.Pi / 2
		if active && !reduced {
			angle += float64(painter.Now().UnixMilli()%900) / 900.0 * 2 * math.Pi
			painter.AnimationFrameRate(30)
		}
		rad := float64(size)/2 - 1.2
		cx := float64(r.X+r.W/2) + rad*math.Cos(angle)
		cy := float64(r.Y+r.H/2) + rad*math.Sin(angle)
		dot := max(float32(2.6), size*0.24)
		painter.Fill(ui.Rect{X: float32(cx) - dot/2, Y: float32(cy) - dot/2, W: dot, H: dot}, color, dot/2)
	})
}

// ProgressOptions configures Progress.
type ProgressOptions struct {
	Key           string
	Label         string
	Value         float32 // 0..1 when Determinate is true
	Determinate   bool
	Indeterminate bool
	CancelLabel   string
	Sound         *audio.Service
	OnCancel      func()
}

// Progress renders a slim horizontal progress bar with optional accessible label
// and cancel action.
func Progress(c *ui.Context, opts ProgressOptions) ui.Element {
	p := theme.PaletteFor(c.Theme())
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	reduced := c.Preferences().ReduceMotion
	clamped := max(float32(0), min(float32(1), opts.Value))
	row := ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(theme.Space2)
	row.Children(func() {
		bar := ui.Box(c.Key("bar")).Grow(1).Basis(0).MinWidth(48).Height(6).Radius(theme.RadiusPill).
			Background(p.Field).Label(opts.Label)
		bar.Draw(func(painter *ui.Painter, r ui.Rect) {
			if opts.Indeterminate {
				segW := r.W * 0.32
				pos := float32(0.34)
				if !reduced {
					t := float32(painter.Now().UnixMilli()%1400) / 1400.0
					pos = t*(1+0.32) - 0.32
					painter.AnimationFrameRate(30)
				}
				x0 := max(r.X, r.X+pos*r.W)
				x1 := min(r.X+r.W, r.X+pos*r.W+segW)
				if x1 > x0 {
					painter.Fill(ui.Rect{X: x0, Y: r.Y, W: x1 - x0, H: r.H}, p.Accent, r.H/2)
				}
				return
			}
			if clamped > 0 {
				painter.Fill(ui.Rect{X: r.X, Y: r.Y, W: max(r.H, r.W*clamped), H: r.H}, p.Accent, r.H/2)
			}
		})
		if opts.Determinate {
			ui.Text(c, fmt.Sprintf("%d%%", int(math.Round(float64(clamped*100))))).
				FontSize(theme.FontCaption).TextColor(p.Muted).SingleLine().Shrink(0)
		}
		if opts.OnCancel != nil {
			lbl := opts.CancelLabel
			if lbl == "" {
				lbl = "取消"
			}
			btn := ui.ButtonBase(c.Key("cancel")).Height(theme.SettingsActionHeight-4).PaddingX(theme.Space2).
				Radius(theme.RadiusChip).Label(lbl).Border(theme.BorderHairline, p.Hairline).Background(p.Card)
			if btn.Hovered() {
				btn.Background(p.Hover.Over(p.Card))
			}
			btn.Children(func() {
				ui.Text(c, lbl).FontSize(theme.FontCaption).TextColor(p.Muted).SingleLine()
			})
			if btn.Clicked() {
				audio.Emit(opts.Sound, audio.EventRelease)
				opts.OnCancel()
			}
		}
	})
	return row
}

// Skeleton renders a sweeping shimmer placeholder respecting ReduceMotion.
func Skeleton(c *ui.Context, width, height, radius float32) ui.Element {
	p := theme.PaletteFor(c.Theme())
	if radius <= 0 {
		radius = theme.RadiusChip
	}
	box := ui.Box(c).Height(height).Radius(radius)
	if width > 0 {
		box.Width(width)
	} else {
		box.FillWidth()
	}
	if c.Preferences().ReduceMotion {
		return box.Background(p.ShimmerBase)
	}
	// A single sweep crosses the window, so adjacent bones light up in step.
	span, _ := c.Size()
	return box.Draw(func(painter *ui.Painter, r ui.Rect) {
		if r.W <= 0 {
			return
		}
		at := time.Duration(painter.Now().UnixNano()) % theme.ShimmerPeriod
		if at >= theme.ShimmerSweep {
			painter.Fill(r, p.ShimmerBase, radius)
			painter.After(theme.ShimmerPeriod - at)
			return
		}
		painter.AnimationFrameRate(30)
		x := -theme.ShimmerBand/2 + float32(at)/float32(theme.ShimmerSweep)*(span+theme.ShimmerBand)
		if x+theme.ShimmerBand/2 < r.X || x-theme.ShimmerBand/2 > r.X+r.W {
			painter.Fill(r, p.ShimmerBase, radius)
			return
		}
		along := func(pos float32) float32 { return (pos - r.X) / r.W }
		painter.FillGradient(r, ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
			{Color: p.ShimmerBase, At: along(x - theme.ShimmerBand/2)},
			{Color: p.ShimmerSheen, At: along(x)},
			{Color: p.ShimmerBase, At: along(x + theme.ShimmerBand/2)},
		}}, radius)
	})
}

// ListRowsSkeleton lays out avatar and two text placeholders per row. The
// individual bones use Skeleton's shared UI clock and reduced-motion guard.
func ListRowsSkeleton(c *ui.Context, key string, count int) ui.Element {
	ctx := c
	if key != "" {
		ctx = c.Key(key)
	}
	return ui.Column(ctx).FillWidth().Gap(theme.Space2).Children(func() {
		// Widths are percentages of the available text column, not DIP metrics.
		widths := [...]float32{62, 44, 78, 53, 70, 38, 66, 49, 82, 57, 41, 73}
		for i := range count {
			ui.Row(c.Key(i)).FillWidth().Height(theme.SessionRowHeight).PaddingX(theme.Space3).Gap(theme.Space3).AlignItems(ui.Center).Children(func() {
				Skeleton(c, theme.SessionAvatarSize, theme.SessionAvatarSize, theme.RadiusSmall).Shrink(0)
				ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(theme.Space1).Children(func() {
					Skeleton(c, 0, theme.FontCaption, theme.RadiusSmall).WidthPercent(widths[i%len(widths)] * 0.75)
					Skeleton(c, 0, theme.Space2, theme.RadiusSmall).WidthPercent(widths[(i+4)%len(widths)] * 0.5)
				})
			})
		}
	})
}

// StatusPulseOptions configures StatusPulseDot (matching Beautiful UI's .records-pulse / .records-strength-dot).
type StatusPulseOptions struct {
	Key   string
	Size  float32  // Dot diameter; defaults to 8 DIP
	Color ui.Color // Semantic color; defaults to p.Accent
	Live  bool     // When true, animates opacity (0.35..1) and scale (0.8..1) at 1.1s cycle
	Halo  bool     // When true, draws a subtle outer tint halo around the dot
	Label string   // Optional accessible label
}

// StatusPulseDot renders a semantic 8-DIP status dot with optional live breathing
// pulse (@keyframes records-pulse) and outer halo, respecting ReduceMotion.
func StatusPulseDot(c *ui.Context, opts StatusPulseOptions) ui.Element {
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	size := opts.Size
	if size <= 0 {
		size = theme.Space2
	}
	col := opts.Color
	if col.A == 0 {
		col = theme.PaletteFor(c.Theme()).Accent
	}
	reduced := c.Preferences().ReduceMotion
	box := ui.Box(ctx).Size(size, size).Shrink(0)
	if opts.Label != "" {
		box.Label(opts.Label)
	}
	if !opts.Live || reduced {
		// A static transcript marker has no painter, clock read or frame request.
		box.Radius(size / 2).Background(col)
		if opts.Halo {
			box.Shadow(0, 0, 0, size*0.20, col.Alpha(0.18)) // settled halo is 1.4× the dot diameter
		}
		return box
	}
	box.Draw(func(painter *ui.Painter, r ui.Rect) {
		phase := float64(painter.Now().UnixMilli()%1100) / 1100.0
		wave := float32(0.5 + 0.5*math.Sin(phase*2*math.Pi))
		alpha := 0.35 + 0.65*wave
		scale := 0.80 + 0.20*wave
		painter.AnimationFrameRate(30)
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		if opts.Halo {
			haloD := r.W * (1.35 + 0.25*(scale-0.80))
			painter.Fill(ui.Rect{X: cx - haloD/2, Y: cy - haloD/2, W: haloD, H: haloD}, col.Alpha(0.18*alpha), haloD/2)
		}
		d := r.W * scale
		painter.Fill(ui.Rect{X: cx - d/2, Y: cy - d/2, W: d, H: d}, col.Alpha(alpha), d/2)
	})
	return box
}

// EqualizerBars renders Beautiful UI's 4-bar animated audio/activity rhythm
// indicator (@keyframes eq-bounce). Under ReduceMotion or active=false it renders
// static bars without scheduling animation frames.
func EqualizerBars(c *ui.Context, active bool, color ui.Color) ui.Element {
	p := theme.PaletteFor(c.Theme())
	if color.A == 0 {
		color = p.Accent
	}
	reduced := c.Preferences().ReduceMotion
	return ui.Box(c).Size(theme.IconSmall, theme.IconXS).Shrink(0).Draw(func(painter *ui.Painter, r ui.Rect) {
		const n = 4
		gap := r.W / float32(n) * 0.36
		w := (r.W - gap*float32(n-1)) / float32(n)
		t := float64(painter.Now().UnixMilli()) / 180.0
		phases := [n]float64{0, 1.3, 2.5, 0.7}
		rest := [n]float32{0.35, 0.72, 0.50, 0.85}
		for i := range n {
			frac := float32(0.22)
			if active {
				if reduced {
					frac = rest[i]
				} else {
					wave := float32(0.5 + 0.5*math.Sin(t+phases[i]))
					frac = 0.24 + 0.76*wave
				}
			}
			h := max(2.2, r.H*frac)
			x := r.X + float32(i)*(w+gap)
			painter.Fill(ui.Rect{X: x, Y: r.Y + (r.H-h)/2, W: w, H: h}, color, w/2)
		}
		if active && !reduced {
			painter.AnimationFrameRate(30)
		}
	})
}

// StreamCaret renders Beautiful UI's blinking streaming text cursor (.stream-caret:
// 2x14 DIP rounded bar, 1s step-end blink, static under ReduceMotion).
func StreamCaret(c *ui.Context, active bool, color ui.Color) ui.Element {
	p := theme.PaletteFor(c.Theme())
	if color.A == 0 {
		color = p.Text
	}
	reduced := c.Preferences().ReduceMotion
	return ui.Box(c).Size(2, theme.FontBody).Shrink(0).Draw(func(painter *ui.Painter, r ui.Rect) {
		shown := true
		if active && !reduced {
			shown = (painter.Now().UnixMilli() % 1000) < 520
			painter.AnimationFrameRate(10)
		}
		if shown {
			painter.Fill(r, color, 1)
		}
	})
}

// SignalMeterOptions configures SignalMeter (matching Beautiful UI Module 5623
// 3-bar confidence meter in RecommendationCard: 3 vertical rounded bars w-1 h-2.5
// gap-0.5 where bars < Level are tinted with Color and remaining bars use LineStrong).
type SignalMeterOptions struct {
	Key   string
	Level int      // Active bars count (0..Max)
	Max   int      // Total bars count; defaults to 3
	Color ui.Color // Active bar color; defaults to p.Success (or Warning/Muted by level)
	Label string   // Optional accessible label
}

// SignalMeter renders Beautiful UI's compact 3-bar vertical confidence/signal
// strength meter.
func SignalMeter(c *ui.Context, opts SignalMeterOptions) ui.Element {
	p := theme.PaletteFor(c.Theme())
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	total := opts.Max
	if total <= 0 {
		total = 3
	}
	lvl := max(0, min(total, opts.Level))
	activeCol := opts.Color
	if activeCol.A == 0 {
		switch {
		case lvl >= total:
			activeCol = p.Success
		case lvl >= 2:
			activeCol = p.Warning
		case lvl == 1:
			activeCol = p.Danger
		default:
			activeCol = p.Muted
		}
	}
	const barW = float32(3.5)
	const barH = float32(10)
	const gap = float32(2)
	w := float32(total)*barW + float32(total-1)*gap
	box := ui.Box(ctx).Size(w, barH).Shrink(0)
	if opts.Label != "" {
		box.Label(opts.Label)
	}
	box.Draw(func(painter *ui.Painter, r ui.Rect) {
		for i := 0; i < total; i++ {
			col := p.LineStrong
			if i < lvl {
				col = activeCol
			}
			x := r.X + float32(i)*(barW+gap)
			painter.Fill(ui.Rect{X: x, Y: r.Y, W: barW, H: r.H}, col, barW/2)
		}
	})
	return box
}
