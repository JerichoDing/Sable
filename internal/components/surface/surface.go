// Package surface provides theme-backed containers, cards, elevation levels,
// stages, card headers/footers, solid/dashed dividers and scroll-edge strips
// aligned with Beautiful UI (https://beautiful-ui-five.vercel.app/).
package surface

import (
	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/components/motion"
	"mygo-pilot/internal/theme"
)

// Tone selects a semantic background surface from theme.Palette.
type Tone int

const (
	ToneCard Tone = iota
	TonePage
	ToneCanvas
	ToneInset
	ToneField
	TonePopover
	ToneAccentTint
	ToneSecondaryTint
)

// Elevation selects the border and shadow depth tier matching Beautiful UI's
// --shadow-hairline, --shadow-btn, --shadow-card, --shadow-raised, --shadow-overlay.
type Elevation int

const (
	ElevationFlat Elevation = iota
	ElevationHairline
	ElevationButton
	ElevationCard
	ElevationRaised
	ElevationOverlay
)

// Options configures a Surface container.
type Options struct {
	Key       string
	Label     string
	Tone      Tone
	Elevation Elevation
	Radius    float32 // <=0 uses theme.RadiusCard
	Padding   float32 // uniform padding when >0
	Gap       float32
	Clip      bool
}

// Fill resolves the semantic background color for tone from p.
func Fill(p theme.Palette, tone Tone) ui.Color {
	switch tone {
	case TonePage:
		return p.Bg
	case ToneCanvas:
		return p.Canvas
	case ToneInset:
		return p.Inset
	case ToneField:
		return p.Field
	case TonePopover:
		return p.PopoverFill
	case ToneAccentTint:
		return p.AccentTint.Over(p.Card)
	case ToneSecondaryTint:
		return p.SecondaryTint.Over(p.Card)
	default:
		return p.Card
	}
}

// ApplyElevation applies border and drop shadow for the requested Beautiful UI elevation tier.
func ApplyElevation(el ui.Element, p theme.Palette, elev Elevation) ui.Element {
	switch elev {
	case ElevationHairline:
		return el.Border(theme.BorderHairline, p.Hairline)
	case ElevationButton:
		border := p.LineStrong
		if p.Dark {
			border = p.Hairline
		}
		return el.Border(theme.BorderHairline, border).
			Shadow(0, 1, 2, 0, p.ShadowFar)
	case ElevationCard:
		return el.Border(theme.BorderHairline, p.Hairline).
			Shadow(0, 2, 6, -1, p.ShadowFar)
	case ElevationRaised:
		border := p.Hairline
		if p.Dark {
			border = p.LineStrong
		}
		return el.Border(theme.BorderHairline, border).
			Shadow(0, 6, 18, -4, p.ShadowNear)
	case ElevationOverlay:
		return el.Border(theme.PopoverBorderWidth, p.PopoverEdge).
			Shadow(0, 12, 28, -6, p.PopoverShadow)
	default:
		return el
	}
}

// Box renders a themed Column surface with optional elevation and padding.
func Box(c *ui.Context, opts Options, children func()) ui.Element {
	p := theme.PaletteFor(c.Theme())
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	radius := opts.Radius
	if radius <= 0 {
		radius = theme.RadiusCard
	}
	el := ui.Column(ctx).Background(Fill(p, opts.Tone)).Radius(radius)
	if opts.Label != "" {
		el.Label(opts.Label)
	}
	if opts.Padding > 0 {
		el.Padding(opts.Padding)
	}
	if opts.Gap > 0 {
		el.Gap(opts.Gap)
	}
	if opts.Clip {
		el.Clip()
	}
	ApplyElevation(el, p, opts.Elevation)
	if children != nil {
		el.Children(children)
	}
	return el
}

// Card is a convenience constructor for Beautiful UI's standard bordered card (--shadow-card).
func Card(c *ui.Context, key string, children func()) ui.Element {
	return Box(c, Options{
		Key:       key,
		Tone:      ToneCard,
		Elevation: ElevationCard,
		Radius:    theme.RadiusCard,
		Padding:   theme.Space4,
		Gap:       theme.Space3,
	}, children)
}

// Stage renders Beautiful UI's .primitive-demo-surface canvas well:
// rounded-window (14 DIP), bg-canvas fill, 1px hairline border, 12 DIP padding.
func Stage(c *ui.Context, key string, children func()) ui.Element {
	return Box(c, Options{
		Key:       key,
		Tone:      ToneCanvas,
		Elevation: ElevationHairline,
		Radius:    theme.RadiusWindow,
		Padding:   theme.Space3,
		Gap:       theme.Space2,
		Clip:      true,
	}, children)
}

// Inset is a convenience constructor for Beautiful UI's recessed inset surface.
func Inset(c *ui.Context, key string, children func()) ui.Element {
	return Box(c, Options{
		Key:       key,
		Tone:      ToneInset,
		Elevation: ElevationHairline,
		Radius:    theme.RadiusControl,
		Padding:   theme.Space3,
		Gap:       theme.Space2,
	}, children)
}

// CardHeaderOptions configures CardHeader (.primitive-card-bar).
type CardHeaderOptions struct {
	Key      string
	Title    string
	Subtitle string
	Leading  func()
	Trailing func()
}

// CardHeader renders Beautiful UI's .primitive-card-bar (10px 12px padding,
// bottom hairline divider, 13px medium title, optional leading/trailing slots).
func CardHeader(c *ui.Context, opts CardHeaderOptions) ui.Element {
	p := theme.PaletteFor(c.Theme())
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	row := ui.Row(ctx).FillWidth().MinHeight(38).
		Padding(theme.Space2+theme.SpaceHalf, theme.Space3).
		Gap(theme.Space2).AlignItems(ui.Center).
		BorderWidth(0, 0, theme.BorderHairline, 0).BorderColor(p.Hairline)
	row.Children(func() {
		if opts.Leading != nil {
			opts.Leading()
		}
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(theme.SpaceHalf).Children(func() {
			if opts.Title != "" {
				ui.Text(c, opts.Title).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).
					TextColor(p.Text).SingleLine().Ellipsis("…")
			}
			if opts.Subtitle != "" {
				ui.Text(c, opts.Subtitle).FontSize(theme.FontCaption).TextColor(p.Muted).
					SingleLine().Ellipsis("…")
			}
		})
		if opts.Trailing != nil {
			ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(theme.Space1).Children(opts.Trailing)
		}
	})
	return row
}

// CardFooter renders Beautiful UI's .primitive-card-footer recessed bottom bar
// (bg-inset, top soft hairline border, 10px 12px padding).
func CardFooter(c *ui.Context, key string, children func()) ui.Element {
	p := theme.PaletteFor(c.Theme())
	ctx := c
	if key != "" {
		ctx = c.Key(key)
	}
	row := ui.Row(ctx).FillWidth().
		Padding(theme.Space2+theme.SpaceHalf, theme.Space3).
		Gap(theme.Space2).AlignItems(ui.Center).
		Background(p.Inset).
		BorderWidth(theme.BorderHairline, 0, 0, 0).BorderColor(p.LineSoft)
	if children != nil {
		row.Children(children)
	}
	return row
}

// Divider renders a 1-DIP solid hairline rule (horizontal by default, or vertical).
func Divider(c *ui.Context, vertical bool) ui.Element {
	p := theme.PaletteFor(c.Theme())
	if vertical {
		return ui.Box(c).Width(theme.BorderHairline).FillHeight().Shrink(0).Background(p.Hairline)
	}
	return ui.Box(c).FillWidth().Height(theme.BorderHairline).Shrink(0).Background(p.Hairline)
}

// DashedDivider renders Beautiful UI's signature dashed section rule
// (border-dashed border-line: 4 DIP dash / 4 DIP gap).
func DashedDivider(c *ui.Context, vertical bool) ui.Element {
	p := theme.PaletteFor(c.Theme())
	const dash = float32(4)
	const gap = float32(4)
	const step = dash + gap
	if vertical {
		return ui.Box(c).Width(theme.BorderHairline).FillHeight().Shrink(0).Draw(func(painter *ui.Painter, r ui.Rect) {
			for y := r.Y; y < r.Y+r.H; y += step {
				h := min(dash, r.Y+r.H-y)
				painter.Fill(ui.Rect{X: r.X, Y: y, W: max(1, r.W), H: h}, p.Hairline, 0)
			}
		})
	}
	return ui.Box(c).FillWidth().Height(theme.BorderHairline).Shrink(0).Draw(func(painter *ui.Painter, r ui.Rect) {
		for x := r.X; x < r.X+r.W; x += step {
			w := min(dash, r.X+r.W-x)
			painter.Fill(ui.Rect{X: x, Y: r.Y, W: w, H: max(1, r.H)}, p.Hairline, 0)
		}
	})
}

// ScrollEdge draws a frosted glass top/bottom scroll-edge strip matching the
// active palette background.
func ScrollEdge(c *ui.Context, key string, height float32, shown bool) ui.Element {
	p := theme.PaletteFor(c.Theme())
	ctx := c
	if key != "" {
		ctx = c.Key(key)
	}
	edge := ui.Box(ctx).FillWidth().Height(height).Material(glass.ScrollEdge{Hard: true, Background: p.Bg})
	return edge.Opacity(motion.EdgeShown(c, edge, shown))
}
