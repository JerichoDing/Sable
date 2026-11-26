// Package messagequeue implements the Beautiful UI Deferred Message Queue
// drawer displayed above the Chat Composer while a run is active. Each queued
// item provides a right-side cut-in (interrupt & run immediately) icon action
// alongside reorder and cancel controls.
package messagequeue

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/theme"
)

// Item represents a queued user message awaiting dispatch.
type Item struct {
	ID         string
	Preview    string
	HasImages  bool
	ImageCount int
}

// Model holds pure display data for messagequeue.
type Model struct {
	Key        string
	Items      []Item
	AutoPaused bool
	Disabled   bool
}

// Props binds callbacks for immediate steer/interrupt promotion, reorder, resume, and cancel.
type Props struct {
	Model              Model
	Sound              *components.AudioService
	OnSteerPromote     func(id string) // Injects into the active run without aborting it
	OnInterruptPromote func(id string) // Terminates current run and executes this queued item immediately
	OnResumeAuto       func()          // Resumes auto-dispatch when paused after a stop/cancel
	OnMove             func(fromIdx, toIdx int)
	OnCancel           func(id string)
	OnClearAll         func()
}

// View renders the Beautiful UI Deferred Message Queue drawer.
// Returns an empty ui.Element when the queue is empty.
func View(c *ui.Context, props Props) ui.Element {
	m := props.Model
	if len(m.Items) == 0 {
		return ui.Element{}
	}
	p := theme.PaletteFor(c.Theme())
	key := m.Key
	if key == "" {
		key = "msgqueue"
	}

	root := ui.Column(c.Key(key)).FillWidth().Gap(theme.Space1).
		Padding(theme.Space2, theme.Space3).Radius(theme.RadiusCard).
		Background(p.Inset).Border(theme.BorderHairline, p.Hairline)

	root.Children(func() {
		// Header row.
		ui.Row(c.Key(key+"-hdr")).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			ui.Row(c.Key(key+"-title")).AlignItems(ui.Center).Gap(theme.Space1).Children(func() {
				ui.Text(c, "排队消息").FontSize(theme.FontCaption).FontWeight(theme.WeightLabel).TextColor(p.Text)
				components.Badge(c, components.BadgeOptions{
					Text:    fmt.Sprintf("%d", len(m.Items)),
					Variant: components.BadgeAccent,
					Pill:    true,
				})
				if m.AutoPaused {
					components.Badge(c, components.BadgeOptions{
						Text:    "已暂停自动发送",
						Variant: components.BadgeWarning,
						Pill:    true,
					})
				}
			})
			ui.Row(c.Key(key+"-hdr-acts")).AlignItems(ui.Center).Gap(theme.Space1).Children(func() {
				if m.AutoPaused && props.OnResumeAuto != nil {
					components.Button(c, components.ButtonOptions{
						Key:       key + "-resume",
						Label:     "恢复发送",
						AriaLabel: "恢复自动发送排队消息",
						Variant:   components.VariantSoft,
						Size:      components.SizeCompact,
						Disabled:  m.Disabled,
						Sound:     props.Sound,
						OnClick:   props.OnResumeAuto,
					})
				}
				if props.OnClearAll != nil {
					components.Button(c, components.ButtonOptions{
						Key:       key + "-clear",
						Label:     "清空",
						AriaLabel: "清空排队消息",
						Variant:   components.VariantGhost,
						Size:      components.SizeCompact,
						Disabled:  m.Disabled,
						Sound:     props.Sound,
						OnClick:   props.OnClearAll,
					})
				}
			})
		})

		// Queued items with right-side cut-in (interrupt & execute immediately) icon.
		for idx, it := range m.Items {
			idx, it := idx, it
			rk := key + "-it-" + it.ID
			ui.Row(c.Key(rk)).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(theme.Space2).
				Padding(theme.Space1+theme.SpaceHalf, theme.Space2).Radius(theme.RadiusControl).
				Background(p.Card).Border(theme.BorderHairline, p.LineSoft).Children(func() {
				ui.Row(c.Key(rk+"-body")).AlignItems(ui.Center).Gap(theme.Space1).Grow(1).Basis(0).MinWidth(0).Children(func() {
					ui.Text(c, fmt.Sprintf("%d.", idx+1)).FontSize(theme.FontCaption).TextColor(p.Muted)
					ui.Text(c, it.Preview).FontSize(theme.FontSecondary).TextColor(p.Text).Grow(1).Basis(0).MinWidth(0)
					if it.HasImages {
						components.Badge(c, components.BadgeOptions{
							Text:    fmt.Sprintf("%d 图", max(1, it.ImageCount)),
							Variant: components.BadgeNeutral,
							Pill:    true,
						})
					}
				})

				ui.Row(c.Key(rk+"-acts")).AlignItems(ui.Center).Gap(theme.SpaceHalf).Children(func() {
					if props.OnMove != nil && idx > 0 {
						components.Button(c, components.ButtonOptions{
							Key:       rk + "-up",
							Label:     "↑",
							AriaLabel: "上移排队消息 " + it.Preview,
							Variant:   components.VariantGhost,
							Size:      components.SizeCompact,
							Disabled:  m.Disabled,
							Sound:     props.Sound,
							OnClick:   func() { props.OnMove(idx, idx-1) },
						})
					}
					if props.OnSteerPromote != nil {
						components.Button(c, components.ButtonOptions{
							Key:       rk + "-steer",
							Label:     "引导",
							AriaLabel: "引导插入 " + it.Preview,
							Tooltip:   "不终止当前运行，插队注入到本轮对话",
							Variant:   components.VariantSoft,
							Size:      components.SizeCompact,
							Disabled:  m.Disabled,
							Sound:     props.Sound,
							OnClick:   func() { props.OnSteerPromote(it.ID) },
						})
					}
					if props.OnInterruptPromote != nil {
						components.IconButton(c, components.IconButtonOptions{
							Key:      rk + "-cutin",
							Icon:     icons.ArrowUp,
							Label:    "插队执行 " + it.Preview,
							Tooltip:  "终止当前运行并立即插队执行",
							Disabled: m.Disabled,
							Sound:    props.Sound,
							OnClick:  func() { props.OnInterruptPromote(it.ID) },
						})
					}
					if props.OnCancel != nil {
						components.IconButton(c, components.IconButtonOptions{
							Key:      rk + "-cancel",
							Icon:     icons.Trash,
							Label:    "移除排队消息 " + it.Preview,
							Tooltip:  "移除此排队项",
							Disabled: m.Disabled,
							Sound:    props.Sound,
							OnClick:  func() { props.OnCancel(it.ID) },
						})
					}
				})
			})
		}
	})
	return root
}
