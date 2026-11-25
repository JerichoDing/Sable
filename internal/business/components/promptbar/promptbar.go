// Package promptbar implements the Beautiful UI Prompt Bar (Pill) business
// component: a Pill-shaped input shell that grows smoothly with multiline text,
// supports attachments/context, @ and / trigger slots, model selector slot,
// IME composition protection, Enter/Shift+Enter send policy, and send/stop
// actions. Voice trigger is rendered only when the caller provides a real
// OnVoice handler.
package promptbar

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/components"
	"mygo-pilot/internal/icons"
	"mygo-pilot/internal/theme"
)

// Mode selects the Prompt Bar container shape. ModePill is the required default.
type Mode int

const (
	ModePill Mode = iota
	ModeRounded
)

// AttachmentChip describes an attached file, image or context reference.
type AttachmentChip struct {
	ID    string
	Label string
	Kind  string // Optional tag such as "图片" / "文件"
}

// Model holds read-only display metadata for Prompt Bar.
type Model struct {
	Key            string
	Mode           Mode
	Placeholder    string
	AriaLabel      string
	ModelLabel     string // Optional model picker trigger text
	Attachments    []AttachmentChip
	Streaming      bool // When true, shows Stop button instead of Send
	Disabled       bool
	SendWithEnter  bool // Default true when EnterSends is configured
	SendDisabled   bool // Additional disable guard (e.g. disconnected)
	ShowMentionBtn bool
	ShowCommandBtn bool
	AutoFocus      bool
}

// Props binds controlled text, custom slots, and callbacks.
type Props struct {
	Model              Model
	Text               *string
	Sound              *components.AudioService
	HeaderSlot         func() // Optional top banner (e.g. reply quote / queue banner)
	LeadingSlot        func() // Optional custom left controls (overrides default attach/@/slash)
	ModelSlot          func() // Optional custom model picker element
	OnChange           func(text string)
	OnSend             func(text string)
	OnStop             func()
	OnAttach           func()
	OnRemoveAttachment func(id string)
	OnOpenMention      func()
	OnOpenCommand      func()
	OnOpenModel        func()
	OnVoice            func() // Only shown when non-nil (real voice capability)
	OnTextKey          func(k ui.TextKey) bool
}

// ShellOptions configures the shared Beautiful UI Pill Prompt Bar container so
// host composers can compose custom menus/mentions while reusing identical Pill
// geometry, shadow, hover, and focus-ring behavior.
type ShellOptions struct {
	Key       string
	Label     string
	Mode      Mode
	Multiline bool
	MaxWidth  float32
	MinHeight float32
	Padding   float32
	Gap       float32
	Focused   bool
	Disabled  bool
}

// Shell renders the Beautiful UI Pill Prompt Bar surface around custom content.
func Shell(c *ui.Context, opts ShellOptions, content func()) ui.Element {
	p := theme.PaletteFor(c.Theme())
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	rad := theme.RadiusComposerCompact
	if opts.Mode == ModeRounded {
		rad = theme.RadiusWindow
	} else if opts.Multiline {
		rad = theme.RadiusBubble
	}
	pad := opts.Padding
	if pad <= 0 {
		pad = theme.ChatGlassPadding
	}
	gap := opts.Gap
	if gap <= 0 {
		gap = theme.Space2
	}
	card := ui.Column(ctx).FillWidth().Radius(rad).Background(p.Card).
		Padding(pad).Gap(gap).Shadow(0, theme.SpaceHalf, theme.Space2, 0, p.ShadowFar)
	if opts.Label != "" {
		card.Label(opts.Label)
	}
	if opts.MaxWidth > 0 {
		card.MaxWidth(opts.MaxWidth)
	}
	if opts.MinHeight > 0 {
		card.MinHeight(opts.MinHeight)
	}
	if opts.Disabled {
		card.Opacity(0.55)
	}
	if content != nil {
		card.Children(content)
	}
	border := p.Hairline
	if opts.Focused && !opts.Disabled {
		border = p.FocusRing
	} else if card.Hovered() && !opts.Disabled {
		border = p.LineStrong
	}
	card.Border(theme.ChatGlassBorder, border)
	return card
}

// View renders the Beautiful UI Prompt Bar (Pill) and returns the editor element.
func View(c *ui.Context, props Props) ui.Element {
	p := theme.PaletteFor(c.Theme())
	m := props.Model
	ctx := c
	if m.Key != "" {
		ctx = c.Key(m.Key)
	}
	placeholder := m.Placeholder
	if placeholder == "" {
		placeholder = "输入消息，@ 引用文件，/ 调用命令…"
	}
	aria := m.AriaLabel
	if aria == "" {
		aria = "消息输入框"
	}

	multiline := props.Text != nil && (strings.Contains(*props.Text, "\n") || len([]rune(*props.Text)) > 48 || len(m.Attachments) > 0)
	rad := theme.RadiusBubble
	if m.Mode == ModeRounded {
		rad = theme.RadiusWindow
	} else if !multiline {
		rad = theme.RadiusPromptPill
	}

	var editor ui.Element
	shell := ui.Column(ctx).FillWidth().Radius(rad).Background(p.Card).
		Padding(theme.Space2, theme.Space3).Gap(theme.Space1+theme.SpaceHalf).
		Shadow(0, 6, 20, -6, p.PopoverShadow)
	if m.Disabled {
		shell.Opacity(0.55)
	}

	shell.Children(func() {
		if props.HeaderSlot != nil {
			props.HeaderSlot()
		}

		// Attachment chips row.
		if len(m.Attachments) > 0 {
			ui.Row(c.Key("pb-attachments")).FillWidth().Wrap().Gap(theme.Space1 + theme.SpaceHalf).Children(func() {
				for _, att := range m.Attachments {
					att := att
					components.Chip(c, components.ChipOptions{
						Key:       "att-" + att.ID,
						Label:     att.Label,
						Count:     att.Kind,
						Removable: props.OnRemoveAttachment != nil && !m.Disabled,
						Sound:     props.Sound,
						OnRemove: func() {
							if props.OnRemoveAttachment != nil {
								props.OnRemoveAttachment(att.ID)
							}
						},
					})
				}
			})
		}

		// Multiline text editor with IME Escape protection and Enter/Shift+Enter.
		if props.Text != nil {
			before := *props.Text
			editor = ui.TextAreaBase(c.Key("pb-editor"), props.Text).FillWidth().
				MinHeight(24).MaxHeight(168).
				FontSize(theme.FontBody).LineHeight(1.45).TextColor(p.Text).
				Placeholder(placeholder).Label(aria).Disabled(m.Disabled)
			if m.AutoFocus {
				editor.AutoFocus()
			}
			components.ProtectIMEEscape(editor)
			if editor.Composing() {
				editor.OnTextKey(nil)
			} else {
				editor.OnTextKey(func(k ui.TextKey) bool {
					if props.OnTextKey != nil && props.OnTextKey(k) {
						return true
					}
					if k.Key == ui.KeyEnter && m.SendWithEnter && k.Mods == 0 && !m.Streaming && !m.Disabled && !m.SendDisabled {
						raw := strings.TrimSpace(k.Text())
						if raw == "" && len(m.Attachments) == 0 {
							return true
						}
						components.EmitAudio(props.Sound, components.EventPulse)
						if props.OnSend != nil {
							props.OnSend(k.Text())
						}
						return true
					}
					return false
				})
			}
			if *props.Text != before && props.OnChange != nil {
				props.OnChange(*props.Text)
			}
		}

		// Bottom toolbar: attachments/@// on left, model + voice (if available) + send/stop on right.
		ui.Row(c.Key("pb-bar")).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(theme.Space2).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(theme.Space1).Children(func() {
				if props.LeadingSlot != nil {
					props.LeadingSlot()
				} else {
					if props.OnAttach != nil {
						components.IconButton(c, components.IconButtonOptions{
							Key: "pb-attach", Icon: icons.Plus, Label: "添加附件", Tooltip: "添加附件或上下文",
							Size: theme.ComposerActionSize, Bordered: true, Disabled: m.Disabled,
							Sound: props.Sound, OnClick: props.OnAttach,
						})
					}
					if m.ShowMentionBtn && props.OnOpenMention != nil {
						components.IconButton(c, components.IconButtonOptions{
							Key: "pb-mention", Icon: icons.Mention, Label: "引用文件 (@)", Tooltip: "引用文件或工作区 (@)",
							Size: theme.ComposerActionSize, Disabled: m.Disabled,
							Sound: props.Sound, OnClick: props.OnOpenMention,
						})
					}
					if m.ShowCommandBtn && props.OnOpenCommand != nil {
						components.IconButton(c, components.IconButtonOptions{
							Key: "pb-cmd", Icon: icons.Terminal, Label: "命令 (/)", Tooltip: "斜杠命令 (/)",
							Size: theme.ComposerActionSize, Disabled: m.Disabled,
							Sound: props.Sound, OnClick: props.OnOpenCommand,
						})
					}
				}
			})

			ui.Row(c).AlignItems(ui.Center).Gap(theme.Space1 + theme.SpaceHalf).Children(func() {
				if props.ModelSlot != nil {
					props.ModelSlot()
				} else if m.ModelLabel != "" && props.OnOpenModel != nil {
					btn := ui.ButtonBase(c.Key("pb-model")).Height(theme.SidebarSectionRowHeight).PaddingX(theme.Space2).
						Gap(theme.Space1).Radius(theme.RadiusPill).AlignItems(ui.Center).
						Label("选择模型: " + m.ModelLabel).Tooltip(m.ModelLabel).Disabled(m.Disabled)
					mbg := ui.Transparent
					if !m.Disabled {
						if btn.Pressed() {
							mbg = p.Press
						} else if btn.Hovered() {
							mbg = p.Hover
						}
					}
					btn.Background(components.ColorFade(c, btn, "pb-model-bg", mbg))
					btn.Children(func() {
						ui.Text(c, m.ModelLabel).FontSize(theme.FontCaption).TextColor(p.Muted).SingleLine().Ellipsis("…")
						ui.Icon(c, icons.ChevronDown).Size(theme.IconXS, theme.IconXS).TextColor(p.Muted)
					})
					if btn.Clicked() {
						components.EmitAudio(props.Sound, components.EventPress)
						props.OnOpenModel()
					}
				}

				// Voice button is strictly rendered ONLY when caller supplies a real handler.
				if props.OnVoice != nil {
					components.IconButton(c, components.IconButtonOptions{
						Key: "pb-voice", Icon: icons.Volume, Label: "语音输入", Tooltip: "语音输入",
						Size: theme.ComposerActionSize, Disabled: m.Disabled,
						Sound: props.Sound, OnClick: props.OnVoice,
					})
				}

				// Primary Send / Stop pill button.
				if m.Streaming {
					stopBtn := ui.ButtonBase(c.Key("pb-stop")).Size(theme.ComposerActionSize, theme.ComposerActionSize).Center().
						Radius(theme.RadiusPill).Label("停止生成").Tooltip("停止生成")
					sbg := p.Accent
					if stopBtn.Hovered() {
						sbg = p.AccentHover
					}
					stopBtn.Background(components.ColorFade(c, stopBtn, "pb-stop-bg", sbg))
					if !c.Preferences().ReduceMotion {
						pose := ui.Pose{}
						if stopBtn.Pressed() {
							pose.Scale = theme.PressScaleIcon
						}
						stopBtn.AnimatePose(pose, ui.Snappy)
					}
					stopBtn.Children(func() {
						ui.Icon(c, icons.Stop).Size(theme.IconXS, theme.IconXS).TextColor(p.OnAccentIcon)
					})
					if stopBtn.Clicked() && props.OnStop != nil {
						components.EmitAudio(props.Sound, components.EventRelease)
						props.OnStop()
					}
				} else {
					hasInput := len(m.Attachments) > 0 || (props.Text != nil && strings.TrimSpace(*props.Text) != "")
					canSend := hasInput && !m.Disabled && !m.SendDisabled
					sendBtn := ui.ButtonBase(c.Key("pb-send")).Size(theme.ComposerActionSize, theme.ComposerActionSize).Center().
						Radius(theme.RadiusPill).Label("发送消息").Tooltip("发送消息").Disabled(!canSend)
					bg := p.Field
					if canSend {
						bg = p.Accent
						if sendBtn.Hovered() {
							bg = p.AccentHover
						}
					}
					sendBtn.Background(components.ColorFade(c, sendBtn, "pb-send-bg", bg))
					if !c.Preferences().ReduceMotion {
						pose := ui.Pose{}
						if canSend && sendBtn.Pressed() {
							pose.Scale = theme.PressScaleIcon
						}
						sendBtn.AnimatePose(pose, ui.Snappy)
					}
					sendBtn.Children(func() {
						fg := p.OnAccentIcon
						if !canSend {
							fg = p.Muted
						}
						ui.Icon(c, icons.ArrowUp).Size(theme.IconSmall, theme.IconSmall).TextColor(fg)
					})
					if sendBtn.Clicked() && canSend && props.OnSend != nil {
						components.EmitAudio(props.Sound, components.EventPulse)
						txt := ""
						if props.Text != nil {
							txt = *props.Text
						}
						props.OnSend(txt)
					}
				}
			})
		})
	})

	border := p.Hairline
	if editor != (ui.Element{}) && editor.Focused() && !m.Disabled {
		border = p.FocusRing
	} else if shell.Hovered() && !m.Disabled {
		border = p.LineStrong
	}
	shell.Border(theme.BorderHairline, border)
	return editor
}
