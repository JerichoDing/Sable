// Package streaming implements the Beautiful UI Streaming Text business
// component: incremental response text (or custom rich markdown slot),
// optional verified source citations, compact action bar, and optional
// follow-up suggestions.
package streaming

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/components"
	"mygo-pilot/internal/icons"
	"mygo-pilot/internal/theme"
)

// Status describes the streaming delivery state.
type Status int

const (
	StatusStreaming Status = iota
	StatusDone
	StatusError
	StatusCancelled
)

// Source represents a verified citation attached to a response.
type Source struct {
	ID     string
	Title  string
	Domain string
	URL    string
}

// Action describes an extra caller-defined icon action in the footer bar.
type Action struct {
	ID      string
	Label   string
	Icon    *ui.SVG
	Active  bool
	OnClick func()
}

// Model holds read-only display data for Streaming Text.
type Model struct {
	Key       string
	Status    Status
	Text      string // Plain or markdown text when BodySlot is nil
	ErrorText string
	Sources   []Source // Optional; omitted when empty (never fabricated)
	FollowUps []string // Optional; omitted when empty
	ShowCopy  bool
}

// Props binds the model, optional custom body renderer, and callbacks.
type Props struct {
	Model        Model
	BodySlot     func() // Optional caller-provided rich markdown/code renderer
	ExtraActions []Action
	Sound        *components.AudioService
	OnCopy       func(raw string)
	OnRetry      func()
	OnCancel     func()
	OnOpenSource func(Source)
	OnFollowUp   func(prompt string)
}

// View renders the Beautiful UI Streaming Text block.
func View(c *ui.Context, props Props) ui.Element {
	p := theme.PaletteFor(c.Theme())
	m := props.Model
	ctx := c
	if m.Key != "" {
		ctx = c.Key(m.Key)
	}
	root := ui.Column(ctx).MaxWidthPercent(100).MinWidth(0).Gap(theme.Space2)
	if props.BodySlot == nil {
		root.FillWidth()
	}
	copyFB := ui.Local(root, "stream-copy-fb", func() components.CopyFeedback { return components.CopyFeedback{} })

	root.Children(func() {
		// 1. Body content (custom rich slot or built-in selectable stream paragraphs).
		if props.BodySlot != nil {
			props.BodySlot()
		} else if strings.TrimSpace(m.Text) != "" {
			renderTextBody(c, m.Text, m.Status == StatusStreaming, p)
		} else if m.Status == StatusStreaming {
			ui.Row(c).AlignItems(ui.Center).Gap(theme.Space2).Children(func() {
				components.PixelLoader(c.Key("stream-px"), components.PixelLoaderOptions{
					Variant: components.PixelDrive,
					Active:  true,
					Color:   p.Text,
				})
				ui.Text(c, "正在生成回复…").FontSize(theme.FontSecondary).TextColor(p.Muted)
			})
		}

		// 2. Error or Cancelled notice.
		switch m.Status {
		case StatusError:
			msg := m.ErrorText
			if msg == "" {
				msg = "流式输出中断"
			}
			ui.Row(c.Key("stream-err")).FillWidth().Padding(theme.Space2, theme.Space3).Gap(theme.Space2).
				Radius(theme.RadiusControl).Background(p.DangerTint).Border(theme.BorderHairline, p.DangerBorder).
				AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icons.AlertCircle).Size(theme.IconSmall, theme.IconSmall).Shrink(0).TextColor(p.Danger)
				ui.Text(c, msg).FontSize(theme.FontSecondary).TextColor(p.Danger).Wrap().Grow(1).MinWidth(0)
				if props.OnRetry != nil {
					components.Button(c, components.ButtonOptions{
						Key: "stream-retry", Label: "重试", Variant: components.VariantNeutral,
						Size: components.SizeCompact, Sound: props.Sound, OnClick: props.OnRetry,
					})
				}
			})
		case StatusCancelled:
			ui.Row(c.Key("stream-cancel")).AlignSelf(ui.Start).Padding(theme.Space1, theme.Space2).
				Gap(theme.Space1).Radius(theme.RadiusChip).Background(p.Canvas).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icons.Stop).Size(theme.IconXS, theme.IconXS).TextColor(p.Muted)
				ui.Text(c, "已停止生成").FontSize(theme.FontCaption).TextColor(p.Muted)
			})
		}

		// 3. Verified Sources row (only when real sources are supplied).
		if len(m.Sources) > 0 {
			ui.Row(c.Key("stream-sources")).FillWidth().Wrap().Gap(theme.Space1 + theme.SpaceHalf).
				AlignItems(ui.Center).Children(func() {
				for i, src := range m.Sources {
					src := src
					key := src.ID
					if key == "" {
						key = fmt.Sprintf("src-%d", i)
					}
					label := src.Domain
					if label == "" {
						label = src.Title
					}
					btn := ui.ButtonBase(c.Key(key)).Height(theme.ControlHeightSegmented).PaddingX(theme.Space2).Gap(theme.Space1).
						Radius(theme.RadiusChip).Border(theme.BorderHairline, p.LineSoft).
						AlignItems(ui.Center).Label(src.Title).Tooltip(src.URL)
					sbg := p.Canvas
					if btn.Pressed() {
						sbg = p.Press.Over(p.Canvas)
						btn.BorderColor(p.LineStrong)
					} else if btn.Hovered() {
						sbg = p.Hover.Over(p.Canvas)
						btn.BorderColor(p.LineStrong)
					}
					btn.Background(components.ColorFade(c, btn, "src-bg", sbg))
					btn.Children(func() {
						ui.Icon(c, icons.Globe).Size(theme.IconXS, theme.IconXS).Shrink(0).TextColor(p.Muted)
						ui.Text(c, label).FontSize(theme.FontCaption).TextColor(p.Text).SingleLine().Ellipsis("…")
					})
					if btn.Clicked() && props.OnOpenSource != nil {
						components.EmitAudio(props.Sound, components.EventPage)
						props.OnOpenSource(src)
					}
				}
			})
		}

		// 4. Footer actions (shown when done/cancelled/error, or while streaming if cancel provided).
		showCopy := m.ShowCopy && strings.TrimSpace(m.Text) != ""
		if (m.Status != StatusStreaming && (showCopy || len(props.ExtraActions) > 0 || props.OnRetry != nil)) ||
			(m.Status == StatusStreaming && props.OnCancel != nil) {
			ui.Row(c.Key("stream-actions")).FillWidth().Gap(theme.Space1).AlignItems(ui.Center).Children(func() {
				if m.Status == StatusStreaming && props.OnCancel != nil {
					components.Button(c, components.ButtonOptions{
						Key: "stream-stop", Label: "停止", Icon: icons.Stop,
						Variant: components.VariantGhost, Size: components.SizeCompact,
						Sound: props.Sound, OnClick: props.OnCancel,
					})
					return
				}
				if showCopy {
					copied := copyFB.ActiveIn(c)
					ic := icons.Copy
					lbl := "复制"
					if copied {
						ic = icons.Check
						lbl = "已复制"
					}
					components.IconButton(c, components.IconButtonOptions{
						Key:      "stream-copy",
						Icon:     ic,
						Label:    lbl,
						Tooltip:  lbl,
						Size:     theme.ComposerActionSize,
						Selected: copied,
						Sound:    props.Sound,
						OnClick: func() {
							if props.OnCopy != nil {
								props.OnCopy(m.Text)
							} else {
								c.Services().WriteClipboard(m.Text)
							}
							copyFB.Mark(c)
						},
					})
				}
				if props.OnRetry != nil && m.Status != StatusError {
					components.IconButton(c, components.IconButtonOptions{
						Key:     "stream-regen",
						Icon:    icons.Refresh,
						Label:   "重新生成",
						Tooltip: "重新生成",
						Size:    theme.ComposerActionSize,
						Sound:   props.Sound,
						OnClick: props.OnRetry,
					})
				}
				for _, act := range props.ExtraActions {
					act := act
					components.IconButton(c, components.IconButtonOptions{
						Key:      "act-" + act.ID,
						Icon:     act.Icon,
						Label:    act.Label,
						Tooltip:  act.Label,
						Size:     theme.ComposerActionSize,
						Selected: act.Active,
						Sound:    props.Sound,
						OnClick:  act.OnClick,
					})
				}
			})
		}

		// 5. Follow-up suggestion rows (only when completed & non-empty).
		if m.Status == StatusDone && len(m.FollowUps) > 0 && props.OnFollowUp != nil {
			ui.Column(c.Key("stream-followups")).FillWidth().Padding(theme.Space2, 0, 0, 0).
				BorderWidth(theme.BorderHairline, 0, 0, 0).BorderColor(p.LineSoft).Children(func() {
				components.Text(c, "继续追问", components.RoleCaption, components.TextToneMuted)
				for i, q := range m.FollowUps {
					q := q
					btn := ui.ButtonBase(c.Key(fmt.Sprintf("fu-%d", i))).FillWidth().
						MinHeight(theme.ControlHeightRow).Padding(theme.Space1, theme.Space2).
						Gap(theme.Space2).Radius(theme.RadiusChip).AlignItems(ui.Center).Justify(ui.SpaceBetween).
						Label(q).Tooltip(q)
					fbg := ui.Transparent
					if btn.Pressed() {
						fbg = p.Press
					} else if btn.Hovered() {
						fbg = p.Hover
					}
					btn.Background(components.ColorFade(c, btn, "fu-bg", fbg))
					btn.Children(func() {
						ui.Text(c, q).FontSize(theme.FontSecondary).TextColor(p.Text).
							Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
						ui.Icon(c, icons.ArrowRight).Size(theme.IconXS, theme.IconXS).Shrink(0).TextColor(p.Muted)
					})
					if btn.Clicked() {
						components.EmitAudio(props.Sound, components.EventPage)
						props.OnFollowUp(q)
					}
				}
			})
		}
	})
	return root
}

func renderTextBody(c *ui.Context, text string, active bool, p theme.Palette) {
	paras := strings.Split(text, "\n\n")
	ui.Column(c.Key("stream-text")).FillWidth().Gap(theme.Space2).Children(func() {
		for i, para := range paras {
			line := para
			if active && i == len(paras)-1 {
				line += " ▍"
			}
			ui.Text(c.Key(fmt.Sprintf("p-%d", i)), line).FontSize(theme.FontBody).
				LineHeight(1.55).TextColor(p.Text).Wrap().Selectable()
		}
	})
}
