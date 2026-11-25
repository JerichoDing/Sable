// Package loading implements the Beautiful UI Loading State (Drive) business
// component: 3x3 pixel-grid loader + status text + optional caller-supplied
// elapsed time, supporting Running, Paused, Done and Error states.
//
// The component never creates internal timers; elapsed duration must come from
// the caller's session or task clock.
package loading

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/components"
	"mygo-pilot/internal/icons"
	"mygo-pilot/internal/theme"
)

// Status describes the lifecycle state of a loading operation.
type Status int

const (
	StatusRunning Status = iota
	StatusPaused
	StatusDone
	StatusError
)

// Mode selects the pixel-grid choreography. ModeDrive is the required default.
type Mode int

const (
	ModeDrive Mode = iota
	ModeDots
	ModeOrbit
)

// Model holds pure presentation data supplied by the caller.
type Model struct {
	Key         string
	Mode        Mode
	Status      Status
	Label       string        // Primary status text, e.g. "正在思考" / "Churning"
	Elapsed     time.Duration // External elapsed duration; zero hides unless ShowZero is true
	ShowElapsed bool
	ErrorText   string // Shown when Status == StatusError
	RetryLabel  string
	CancelLabel string
}

// Props binds presentation model, audio service, and callbacks.
type Props struct {
	Model    Model
	Sound    *components.AudioService
	OnRetry  func()
	OnCancel func()
}

// FormatElapsed renders a compact monotonic duration string like "5.0s" or "1m 12s".
func FormatElapsed(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	if d < time.Minute {
		return fmt.Sprintf("%.1fs", d.Seconds())
	}
	mins := int(d / time.Minute)
	secs := int((d % time.Minute) / time.Second)
	return fmt.Sprintf("%dm %02ds", mins, secs)
}

// View renders the Beautiful UI Loading State row.
func View(c *ui.Context, props Props) ui.Element {
	p := theme.PaletteFor(c.Theme())
	m := props.Model
	ctx := c
	if m.Key != "" {
		ctx = c.Key(m.Key)
	}
	label := m.Label
	if label == "" {
		switch m.Status {
		case StatusPaused:
			label = "已暂停"
		case StatusDone:
			label = "已完成"
		case StatusError:
			label = "执行失败"
		default:
			label = "处理中"
		}
	}

	variant := components.PixelDrive
	switch m.Mode {
	case ModeDots:
		variant = components.PixelDots
	case ModeOrbit:
		variant = components.PixelOrbit
	}

	row := ui.Row(ctx).AlignItems(ui.Center).Gap(theme.Space2).
		Padding(theme.Space1, theme.Space2).Radius(theme.RadiusControl)
	if m.Status == StatusError {
		row.Background(p.DangerTint).Border(theme.BorderHairline, p.DangerBorder)
	}
	row.Label(label)
	row.Children(func() {
		switch m.Status {
		case StatusRunning:
			components.PixelLoader(c.Key("px"), components.PixelLoaderOptions{
				Variant: variant,
				Active:  true,
				Color:   p.Text,
				Label:   label,
			})
			renderShimmerLabel(c, label, true, p)
		case StatusPaused:
			components.PixelLoader(c.Key("px"), components.PixelLoaderOptions{
				Variant: variant,
				Active:  false,
				Color:   p.Muted,
				Label:   label,
			})
			ui.Text(c, label).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).
				TextColor(p.Muted).SingleLine().Ellipsis("…").Tooltip(label)
		case StatusDone:
			ui.Icon(c, icons.CheckCircle).Size(theme.IconSmall, theme.IconSmall).Shrink(0).TextColor(p.Success)
			ui.Text(c, label).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).
				TextColor(p.Text).SingleLine().Ellipsis("…").Tooltip(label)
		case StatusError:
			ui.Icon(c, icons.AlertCircle).Size(theme.IconSmall, theme.IconSmall).Shrink(0).TextColor(p.Danger)
			ui.Column(c).Grow(1).MinWidth(0).Gap(theme.SpaceHalf).Children(func() {
				ui.Text(c, label).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).
					TextColor(p.Danger).SingleLine().Ellipsis("…").Tooltip(label)
				if m.ErrorText != "" {
					ui.Text(c, m.ErrorText).FontSize(theme.FontCaption).TextColor(p.Muted).Wrap()
				}
			})
		}

		if m.ShowElapsed && (m.Elapsed > 0 || m.Status == StatusRunning) {
			ui.Text(c, FormatElapsed(m.Elapsed)).FontSize(theme.FontCaption).Font("monospace").
				TextColor(p.Muted).SingleLine().Shrink(0)
		}

		if m.Status == StatusRunning && props.OnCancel != nil {
			cancelLbl := m.CancelLabel
			if cancelLbl == "" {
				cancelLbl = "停止"
			}
			components.Button(c, components.ButtonOptions{
				Key:     "loading-cancel",
				Label:   cancelLbl,
				Variant: components.VariantGhost,
				Size:    components.SizeCompact,
				Sound:   props.Sound,
				OnClick: props.OnCancel,
			})
		}
		if m.Status == StatusError && props.OnRetry != nil {
			retryLbl := m.RetryLabel
			if retryLbl == "" {
				retryLbl = "重试"
			}
			components.Button(c, components.ButtonOptions{
				Key:     "loading-retry",
				Label:   retryLbl,
				Variant: components.VariantNeutral,
				Size:    components.SizeCompact,
				Sound:   props.Sound,
				OnClick: props.OnRetry,
			})
		}
	})
	return row
}

// renderShimmerLabel renders the status text with a restrained luminance sweep
// approximating Beautiful UI's shimmer-text when running, and plain readable
// text under ReduceMotion.
func renderShimmerLabel(c *ui.Context, text string, active bool, p theme.Palette) {
	if !active || c.Preferences().ReduceMotion {
		ui.Text(c, text).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).
			TextColor(p.Text).SingleLine().Ellipsis("…").Tooltip(text)
		return
	}
	runes := []rune(text)
	if len(runes) == 0 {
		return
	}
	// Sweep peak across the rune index using theme.ShimmerPeriod so there
	// is no clip-text dependency while preserving native font rendering.
	cycleMs := float64(theme.ShimmerPeriod.Milliseconds())
	phase := float64(c.Now().UnixMilli()%int64(cycleMs)) / cycleMs
	peak := phase*float64(len(runes)+4) - 2
	spans := make([]ui.Span, len(runes))
	for i, r := range runes {
		dist := float64(i) - peak
		if dist < 0 {
			dist = -dist
		}
		w := float32(0)
		if dist < 2.2 {
			w = float32(1.0 - dist/2.2)
		}
		col := p.Muted.Mix(p.Text, 0.35+0.65*w)
		spans[i] = ui.Span{
			Text:   string(r),
			Color:  col,
			Size:   theme.FontSecondary,
			Weight: theme.WeightMedium,
		}
	}
	ui.RichText(c, spans...).SingleLine().Ellipsis("…")
}
