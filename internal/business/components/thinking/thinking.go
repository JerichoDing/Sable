// Package thinking implements the Beautiful UI Thinking business component
// covering all 4 required variants: Steps, Reasoning, Search and Coding.
//
// The component is strictly display-only and controlled: it renders only the
// real trace items passed by the caller and never fabricates reasoning chains
// or tool results when absent.
package thinking

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/theme"
)

// Mode selects one of the 4 required Thinking variants.
type Mode int

const (
	ModeSteps Mode = iota
	ModeReasoning
	ModeSearch
	ModeCoding
)

// String returns a human-readable mode label.
func (m Mode) String() string {
	switch m {
	case ModeReasoning:
		return "Reasoning"
	case ModeSearch:
		return "Search"
	case ModeCoding:
		return "Coding"
	default:
		return "Steps"
	}
}

// Status describes overall thinking or individual step state.
type Status int

const (
	StatusRunning Status = iota
	StatusDone
	StatusFailed
)

// StepItem is a single execution trace line in ModeSteps.
type StepItem struct {
	ID     string
	Title  string
	Detail string
	Status Status
}

// SearchSource is a single consulted document or URL in ModeSearch.
type SearchSource struct {
	ID     string
	Title  string
	Domain string
	URL    string
}

// CodingAction classifies a code workspace step in ModeCoding.
type CodingAction string

const (
	CodingRead    CodingAction = "read"
	CodingEdit    CodingAction = "edit"
	CodingCommand CodingAction = "command"
)

// CodingEvent represents one real file read/edit or command run in ModeCoding.
type CodingEvent struct {
	ID      string
	Action  CodingAction
	Target  string // File path or command summary
	Added   int
	Removed int
	Detail  string
	Status  Status
}

// Model supplies controlled trace data for one of the 4 Thinking modes.
type Model struct {
	Key           string
	Mode          Mode
	Status        Status
	Title         string        // Optional header override (e.g. "已思考 4.2s")
	Duration      time.Duration // Optional elapsed duration from caller
	Steps         []StepItem
	Reasoning     string
	SearchQueries []string
	SearchSources []SearchSource
	CodingEvents  []CodingEvent
	ErrorText     string
	EmptyHint     string // Shown if expanded with no items
}

// Props binds the Thinking model, controlled expansion state, and callbacks.
type Props struct {
	Model        Model
	Expanded     *bool
	Sound        *components.AudioService
	OnToggle     func(expanded bool)
	OnOpenSource func(src SearchSource)
}

// HasContent reports whether the model carries any real data to display.
func (m Model) HasContent() bool {
	if m.ErrorText != "" {
		return true
	}
	switch m.Mode {
	case ModeSteps:
		return len(m.Steps) > 0
	case ModeReasoning:
		return strings.TrimSpace(m.Reasoning) != ""
	case ModeSearch:
		return len(m.SearchQueries) > 0 || len(m.SearchSources) > 0
	case ModeCoding:
		return len(m.CodingEvents) > 0
	}
	return false
}

// View renders the collapsible Beautiful UI Thinking trace block.
func View(c *ui.Context, props Props) ui.Element {
	p := theme.PaletteFor(c.Theme())
	m := props.Model
	ctx := c
	if m.Key != "" {
		ctx = c.Key(m.Key)
	}
	expanded := false
	if props.Expanded != nil {
		expanded = *props.Expanded
	}

	title := m.Title
	if title == "" {
		title = defaultTitle(m)
	}

	wrap := ui.Column(ctx).FillWidth().Gap(theme.Space1)
	wrap.Children(func() {
		hdr := ui.ButtonBase(c.Key("think-hdr")).Role(ui.RoleDisclosure).Expanded(expanded).
			Label(title).AlignSelf(ui.Start).MinHeight(theme.ControlHeightRow).
			Padding(theme.Space1, theme.Space2).Gap(theme.Space1 + theme.SpaceHalf).
			Radius(theme.RadiusControl).AlignItems(ui.Center)
		bg := ui.Transparent
		if hdr.Pressed() {
			bg = p.Press
		} else if hdr.Hovered() {
			bg = p.Hover
		}
		hdr.Background(components.ColorFade(c, hdr, "think-hdr-bg", bg))
		hdr.Children(func() {
			renderStatusGlyph(c, m.Mode, m.Status, p)
			titleCol := p.Muted
			if m.Status == StatusFailed {
				titleCol = p.Danger
			} else if m.Status == StatusRunning || expanded {
				titleCol = p.Text
			}
			ui.Text(c, title).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).
				TextColor(titleCol).SingleLine().Ellipsis("…")
			if m.Duration > 0 {
				ui.Text(c, fmt.Sprintf("%.1fs", m.Duration.Seconds())).FontSize(theme.FontCaption).
					Font("monospace").TextColor(p.Muted).SingleLine().Shrink(0)
			}
			chev := ui.Icon(c, icons.ChevronRight).Size(theme.IconXS, theme.IconXS).Shrink(0).TextColor(p.Muted)
			angle := float32(0)
			if expanded {
				angle = 90
			}
			chev.Rotate(angle)
		})
		if hdr.Clicked() {
			next := !expanded
			if props.Expanded != nil {
				*props.Expanded = next
			}
			if next {
				components.EmitAudio(props.Sound, components.EventPress)
			} else {
				components.EmitAudio(props.Sound, components.EventRelease)
			}
			if props.OnToggle != nil {
				props.OnToggle(next)
			}
		}

		if expanded {
			renderExpandedBody(c, props, p)
		}
	})
	return wrap
}

func defaultTitle(m Model) string {
	switch m.Status {
	case StatusRunning:
		switch m.Mode {
		case ModeSearch:
			return "正在检索资料…"
		case ModeCoding:
			return "正在检视代码与命令…"
		case ModeSteps:
			return "正在规划执行步骤…"
		default:
			return "正在思考…"
		}
	case StatusFailed:
		return "思考过程出现错误"
	default:
		switch m.Mode {
		case ModeSearch:
			return fmt.Sprintf("检索了 %d 条来源", len(m.SearchSources))
		case ModeCoding:
			return fmt.Sprintf("执行了 %d 项代码操作", len(m.CodingEvents))
		case ModeSteps:
			return fmt.Sprintf("已完成 %d 个步骤", len(m.Steps))
		default:
			return "思考过程"
		}
	}
}

func renderStatusGlyph(c *ui.Context, mode Mode, status Status, p theme.Palette) {
	if status == StatusRunning {
		components.PixelLoader(c.Key("think-px"), components.PixelLoaderOptions{
			Variant: components.PixelDrive,
			Active:  true,
			Color:   p.AccentInk,
		})
		return
	}
	if status == StatusFailed {
		ui.Icon(c, icons.AlertCircle).Size(theme.IconSmall, theme.IconSmall).Shrink(0).TextColor(p.Danger)
		return
	}
	ic := icons.Sparkles
	switch mode {
	case ModeSearch:
		ic = icons.Globe
	case ModeCoding:
		ic = icons.Terminal
	case ModeSteps:
		ic = icons.CheckCircle
	}
	ui.Icon(c, ic).Size(theme.IconSmall, theme.IconSmall).Shrink(0).TextColor(p.Muted)
}

func renderExpandedBody(c *ui.Context, props Props, p theme.Palette) {
	m := props.Model
	body := ui.Column(c.Key("think-body")).FillWidth().
		Padding(theme.Space1+theme.SpaceHalf, theme.Space3).Gap(theme.Space1+theme.SpaceHalf).
		BorderWidth(0, 0, 0, 2).BorderColor(p.Hairline)
	body.Children(func() {
		if m.ErrorText != "" {
			ui.Row(c).FillWidth().Padding(theme.Space2).Gap(theme.Space1+theme.SpaceHalf).
				Radius(theme.RadiusChip).Background(p.DangerTint).Border(theme.BorderHairline, p.DangerBorder).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icons.AlertCircle).Size(theme.IconSmall, theme.IconSmall).Shrink(0).TextColor(p.Danger)
				ui.Text(c, m.ErrorText).FontSize(theme.FontCaption).TextColor(p.Danger).Wrap().Grow(1).MinWidth(0)
			})
		}
		if !m.HasContent() {
			hint := m.EmptyHint
			if hint == "" {
				hint = "暂无可用的思维轨迹数据"
			}
			ui.Text(c, hint).FontSize(theme.FontCaption).TextColor(p.Muted).Wrap()
			return
		}
		switch m.Mode {
		case ModeSteps:
			renderSteps(c, m.Steps, p)
		case ModeReasoning:
			ReasoningBody(c, m.Reasoning)
		case ModeSearch:
			renderSearch(c, m.SearchQueries, m.SearchSources, props.Sound, props.OnOpenSource, p)
		case ModeCoding:
			renderCoding(c, m.CodingEvents, p)
		}
	})
}

func renderSteps(c *ui.Context, steps []StepItem, p theme.Palette) {
	for i, step := range steps {
		key := step.ID
		if key == "" {
			key = fmt.Sprintf("step-%d", i)
		}
		ui.Row(c.Key(key)).FillWidth().Gap(theme.Space2).AlignItems(ui.Start).Children(func() {
			ui.Box(c).Padding(theme.SpaceHalf, 0, 0, 0).Shrink(0).Children(func() {
				switch step.Status {
				case StatusRunning:
					components.Spinner(c, theme.IconXS, true, p.AccentInk)
				case StatusFailed:
					ui.Icon(c, icons.AlertCircle).Size(theme.IconXS, theme.IconXS).TextColor(p.Danger)
				default:
					ui.Icon(c, icons.Check).Size(theme.IconXS, theme.IconXS).TextColor(p.Success)
				}
			})
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(theme.SpaceHalf).Children(func() {
				col := p.Text
				if step.Status == StatusFailed {
					col = p.Danger
				}
				ui.Text(c, step.Title).FontSize(theme.FontSecondary).TextColor(col).Wrap()
				if step.Detail != "" {
					ui.Text(c, step.Detail).FontSize(theme.FontCaption).TextColor(p.Muted).Wrap()
				}
			})
		})
	}
}

// ReasoningBody renders selectable reasoning inside an open disclosure.
func ReasoningBody(c *ui.Context, prose string) {
	p := theme.PaletteFor(c.Theme())
	paragraphs := strings.Split(strings.TrimSpace(prose), "\n\n")
	ui.Scroll(c.Key("think-reasoning-scroll")).Scrollbars(false).FillWidth().MaxHeight(theme.SidebarSearchHeight).Children(func() {
		ui.Column(c).FillWidth().Gap(theme.Space1 + theme.SpaceHalf).Children(func() {
			for i, para := range paragraphs {
				para = strings.TrimSpace(para)
				if para == "" {
					continue
				}
				ui.Text(c.Key(fmt.Sprintf("r-%d", i)), para).FontSize(theme.FontSecondary).
					TextColor(p.Muted).LineHeight(1.5).Wrap().Selectable()
			}
		})
	})
}

func renderSearch(c *ui.Context, queries []string, sources []SearchSource, sound *components.AudioService, onOpen func(SearchSource), p theme.Palette) {
	if len(queries) > 0 {
		ui.Row(c.Key("queries")).FillWidth().Wrap().Gap(theme.Space1 + theme.SpaceHalf).Children(func() {
			for i, q := range queries {
				ui.Row(c.Key(fmt.Sprintf("q-%d", i))).Padding(theme.SpaceHalf, theme.Space2).Gap(theme.Space1).
					Radius(theme.RadiusPill).Background(p.Canvas).Border(theme.BorderHairline, p.LineSoft).
					AlignItems(ui.Center).Children(func() {
					ui.Icon(c, icons.Search).Size(theme.IconXS, theme.IconXS).Shrink(0).TextColor(p.Muted)
					ui.Text(c, q).FontSize(theme.FontCaption).TextColor(p.Text).SingleLine().Ellipsis("…").Tooltip(q)
				})
			}
		})
	}
	if len(sources) > 0 {
		ui.Column(c.Key("sources")).FillWidth().Gap(theme.Space1).Children(func() {
			for i, src := range sources {
				src := src
				key := src.ID
				if key == "" {
					key = fmt.Sprintf("src-%d", i)
				}
				if onOpen != nil && src.URL != "" {
					btn := ui.ButtonBase(c.Key(key)).FillWidth().Padding(theme.Space1, theme.Space2).
						Gap(theme.Space2).Radius(theme.RadiusChip).AlignItems(ui.Center).
						Label(src.Title).Tooltip(src.URL)
					sbg := ui.Transparent
					if btn.Pressed() {
						sbg = p.Press
					} else if btn.Hovered() {
						sbg = p.Hover
					}
					btn.Background(components.ColorFade(c, btn, "think-src-bg", sbg))
					btn.Children(func() {
						ui.Icon(c, icons.Globe).Size(theme.IconXS, theme.IconXS).Shrink(0).TextColor(p.Muted)
						ui.Text(c, src.Title).FontSize(theme.FontCaption).TextColor(p.Text).
							Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
						if src.Domain != "" {
							ui.Text(c, src.Domain).FontSize(theme.FontCaption).TextColor(p.Muted).SingleLine().Shrink(0)
						}
					})
					if btn.Clicked() {
						components.EmitAudio(sound, components.EventPage)
						onOpen(src)
					}
					continue
				}
				ui.Row(c.Key(key)).FillWidth().Padding(theme.Space1, theme.Space2).
					Gap(theme.Space2).Radius(theme.RadiusChip).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, icons.Globe).Size(theme.IconXS, theme.IconXS).Shrink(0).TextColor(p.Muted)
					ui.Text(c, src.Title).FontSize(theme.FontCaption).TextColor(p.Text).
						Grow(1).MinWidth(0).SingleLine().Ellipsis("…").Tooltip(src.Title)
					if src.Domain != "" {
						ui.Text(c, src.Domain).FontSize(theme.FontCaption).TextColor(p.Muted).SingleLine().Shrink(0)
					}
				})
			}
		})
	}
}

func renderCoding(c *ui.Context, events []CodingEvent, p theme.Palette) {
	for i, ev := range events {
		key := ev.ID
		if key == "" {
			key = fmt.Sprintf("code-%d", i)
		}
		ui.Row(c.Key(key)).FillWidth().Padding(theme.Space1, theme.Space2).Gap(theme.Space2).
			Radius(theme.RadiusChip).Background(p.Inset).Border(theme.BorderHairline, p.LineSoft).
			AlignItems(ui.Center).Children(func() {
			ic := icons.File
			verb := "读取"
			switch ev.Action {
			case CodingEdit:
				ic = icons.Edit
				verb = "编辑"
			case CodingCommand:
				ic = icons.Terminal
				verb = "运行"
			}
			if ev.Status == StatusRunning {
				components.Spinner(c, theme.IconXS, true, p.AccentInk)
			} else if ev.Status == StatusFailed {
				ui.Icon(c, icons.AlertCircle).Size(theme.IconXS, theme.IconXS).Shrink(0).TextColor(p.Danger)
			} else {
				ui.Icon(c, ic).Size(theme.IconXS, theme.IconXS).Shrink(0).TextColor(p.Muted)
			}
			components.Badge(c, components.BadgeOptions{Text: verb, Variant: components.BadgeNeutral})
			ui.Text(c, ev.Target).FontSize(theme.FontCaption).Font("monospace").TextColor(p.Text).
				Grow(1).MinWidth(0).SingleLine().Ellipsis("…").Tooltip(ev.Target)
			if ev.Added > 0 {
				ui.Text(c, fmt.Sprintf("+%d", ev.Added)).FontSize(theme.FontCaption).Font("monospace").
					FontWeight(theme.WeightMedium).TextColor(p.DiffAddText).SingleLine().Shrink(0)
			}
			if ev.Removed > 0 {
				ui.Text(c, fmt.Sprintf("-%d", ev.Removed)).FontSize(theme.FontCaption).Font("monospace").
					FontWeight(theme.WeightMedium).TextColor(p.DiffDelText).SingleLine().Shrink(0)
			}
		})
	}
}
