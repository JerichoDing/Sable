// Package selection implements the Beautiful UI Selection Actions business
// component: a controlled floating action bar anchored to an explicit text
// selection, offering preset transforms, custom rewrite instructions, and an
// explicit Apply/Cancel preview step so text is never silently overwritten.
package selection

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/components"
	"mygo-pilot/internal/icons"
	"mygo-pilot/internal/theme"
)

// Action describes a single transform button in the toolbar.
type Action struct {
	ID       string
	Label    string
	Icon     *ui.SVG
	Disabled bool
}

// Model holds controlled display data for Selection Actions.
type Model struct {
	Key          string
	SelectedText string // Read-only excerpt of the current user selection
	Actions      []Action
	Placeholder  string
	Busy         bool
	ProposedText string // Non-empty switches into explicit Apply/Cancel preview
	ErrorText    string
}

// Props binds controlled custom instruction text and callbacks.
type Props struct {
	Model          Model
	CustomPrompt   *string
	Sound          *components.AudioService
	OnAction       func(actionID string)
	OnSubmitCustom func(instruction string)
	OnApply        func(proposed string)
	OnDiscard      func()
	OnClose        func()
}

// DefaultActions returns standard Beautiful UI selection transform presets.
func DefaultActions() []Action {
	return []Action{
		{ID: "explain", Label: "解释", Icon: icons.Lightbulb},
		{ID: "improve", Label: "润色", Icon: icons.Sparkles},
		{ID: "shorten", Label: "精简", Icon: icons.Minimize},
		{ID: "grammar", Label: "校对", Icon: icons.Check},
	}
}

// View renders the Beautiful UI Selection Actions floating surface.
func View(c *ui.Context, props Props) ui.Element {
	p := theme.PaletteFor(c.Theme())
	m := props.Model
	ctx := c
	if m.Key != "" {
		ctx = c.Key(m.Key)
	}
	actions := m.Actions
	if len(actions) == 0 {
		actions = DefaultActions()
	}
	placeholder := m.Placeholder
	if placeholder == "" {
		placeholder = "输入自定义指令，如“改为更正式的语气”…"
	}

	bar := components.Box(ctx, components.SurfaceOptions{
		Tone:      components.SurfaceToneCard,
		Elevation: components.ElevationRaised,
		Padding:   theme.Space2 + theme.SpaceHalf,
		Gap:       theme.Space2,
		Label:     "选中文本操作",
	}, nil)
	if props.OnClose != nil && bar.OverlayShortcut(0, ui.KeyEscape) {
		components.EmitAudio(props.Sound, components.EventRelease)
		props.OnClose()
	}

	bar.Children(func() {
		// Selected text excerpt header (preserves original text visibility).
		if strings.TrimSpace(m.SelectedText) != "" {
			ui.Row(c.Key("sa-quote")).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(theme.Space2).Children(func() {
				ui.Row(c).Grow(1).MinWidth(0).AlignItems(ui.Center).Gap(theme.Space1 + theme.SpaceHalf).Children(func() {
					ui.Box(c).Width(theme.SpaceHalf).Height(theme.IconSmall).Radius(theme.RadiusPill).Shrink(0).Background(p.Accent)
					ui.Text(c, m.SelectedText).FontSize(theme.FontCaption).TextColor(p.Muted).
						SingleLine().Ellipsis("…").Tooltip(m.SelectedText).Grow(1).MinWidth(0)
				})
				if props.OnClose != nil {
					components.IconButton(c, components.IconButtonOptions{
						Key: "sa-close", Icon: icons.Close, Label: "关闭选区操作", Tooltip: "关闭选区操作",
						Size: theme.SidebarBotAvatar, Sound: props.Sound, OnClick: props.OnClose,
					})
				}
			})
		}

		// Preset action buttons row.
		ui.Row(c.Key("sa-actions")).FillWidth().Wrap().Gap(theme.Space1).AlignItems(ui.Center).Children(func() {
			for _, act := range actions {
				act := act
				components.Button(c, components.ButtonOptions{
					Key:      "sa-" + act.ID,
					Label:    act.Label,
					Icon:     act.Icon,
					Variant:  components.VariantNeutral,
					Size:     components.SizeCompact,
					Disabled: m.Busy || act.Disabled,
					Sound:    props.Sound,
					OnClick: func() {
						if props.OnAction != nil {
							props.OnAction(act.ID)
						}
					},
				})
			}
		})

		// Custom instruction input.
		if props.CustomPrompt != nil {
			ui.Row(c.Key("sa-custom")).FillWidth().Gap(theme.Space1 + theme.SpaceHalf).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
					components.TextField(c, props.CustomPrompt, components.TextFieldOptions{
						Key:         "sa-input",
						Label:       "自定义改写指令",
						Placeholder: placeholder,
						Disabled:    m.Busy,
						OnSubmit: func(val string) {
							if strings.TrimSpace(val) != "" && props.OnSubmitCustom != nil {
								components.EmitAudio(props.Sound, components.EventPress)
								props.OnSubmitCustom(val)
							}
						},
					})
				})
				components.Button(c, components.ButtonOptions{
					Key:      "sa-run",
					Label:    "执行",
					Variant:  components.VariantSecondary,
					Size:     components.SizeCompact,
					Busy:     m.Busy,
					Disabled: strings.TrimSpace(*props.CustomPrompt) == "",
					Sound:    props.Sound,
					OnClick: func() {
						if props.OnSubmitCustom != nil {
							props.OnSubmitCustom(*props.CustomPrompt)
						}
					},
				})
			})
		}

		if m.ErrorText != "" {
			ui.Text(c, m.ErrorText).FontSize(theme.FontCaption).TextColor(p.Danger).Wrap()
		}

		// Explicit proposed rewrite preview with Apply / Cancel (never silently overwrites).
		if strings.TrimSpace(m.ProposedText) != "" {
			components.Inset(c, "sa-preview", func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
					components.Badge(c, components.BadgeOptions{Text: "改写预览", Variant: components.BadgeAccent, Pill: true})
				})
				ui.Text(c, m.ProposedText).FontSize(theme.FontSecondary).TextColor(p.Text).LineHeight(1.45).Wrap().Selectable()
				ui.Row(c).FillWidth().Justify(ui.End).Gap(theme.Space1 + theme.SpaceHalf).Children(func() {
					if props.OnDiscard != nil {
						components.Button(c, components.ButtonOptions{
							Key: "sa-discard", Label: "放弃", Variant: components.VariantGhost,
							Size: components.SizeCompact, Sound: props.Sound, OnClick: props.OnDiscard,
						})
					}
					if props.OnApply != nil {
						components.Button(c, components.ButtonOptions{
							Key: "sa-apply", Label: "应用替换", Variant: components.VariantPrimary,
							Size: components.SizeCompact, Sound: props.Sound,
							OnClick: func() { props.OnApply(m.ProposedText) },
						})
					}
				})
			})
		}
	})
	return bar
}
