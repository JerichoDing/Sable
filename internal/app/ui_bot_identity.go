package app

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/theme"
	"mygo-pilot/internal/whale"
)

// BotIdentity is a presentation projection, not a stored Bot or permission
// model. Callers supply real identity/status data and a stable, unique Key.
// Main and Admin are independent: a Main Bot can also administer a group.
type BotIdentity struct {
	Look   whale.Look
	Key    string
	Name   string
	Main   bool
	Admin  bool
	Status BotStatus
	Motion whale.Motion
}

// BotStatus describes only the visible state. It does not start runs, infer
// approval or map "waiting" to success. Unrecognized values display unknown.
type BotStatus string

const (
	BotRunning BotStatus = "running"
	BotWaiting BotStatus = "waiting"
	BotFailed  BotStatus = "failed"
	BotOffline BotStatus = "offline"
)

func (id BotIdentity) displayName() string {
	if strings.TrimSpace(id.Name) != "" {
		return id.Name
	}
	return "未命名 Bot"
}

func (id BotIdentity) AccessibleLabel() string {
	parts := []string{id.displayName()}
	if id.Main {
		parts = append(parts, "Main")
	}
	if id.Admin {
		parts = append(parts, "Admin")
	}
	return strings.Join(append(parts, id.Status.label()), "，")
}

func (status BotStatus) label() string {
	switch status {
	case BotRunning:
		return "运行中"
	case BotWaiting:
		return "等待中"
	case BotFailed:
		return "失败"
	case BotOffline:
		return "离线"
	default:
		return "状态未知"
	}
}

func (status BotStatus) appearance(p theme.Palette) (*ui.SVG, ui.Color) {
	switch status {
	case BotRunning:
		return iconBotRunning, p.Text
	case BotWaiting:
		return iconBotWaiting, p.Warning
	case BotFailed:
		return iconBotFailed, p.Danger
	case BotOffline:
		return iconBotOffline, p.Muted
	default:
		return iconInfo, p.Muted
	}
}

// botAvatar shares the same native whale used by chat headers and details.
func botAvatar(c *ui.Context, id BotIdentity, disabled bool) ui.Element {
	state := whale.Idle
	switch id.Status {
	case BotRunning:
		state = whale.Working
	case BotWaiting:
		state = whale.Waiting
	case BotFailed:
		state = whale.Alert
	}
	return whale.View(c, whale.Options{Look: id.Look, Size: theme.BotAvatarSize, State: state, Motion: id.Motion, Live: true, Pet: true, ID: id.Key, Label: "bot-avatar-" + id.Key, Disabled: disabled || id.Status == BotOffline})
}

// botIdentityRow is the shared list/menu identity choice. State matrix:
// default=clear; hover=Hover; press=Press + kit scale; focus=native ring;
// selected=immediate Press + checkmark + Checked semantics;
// disabled=noninteractive/no hover, framework-dimmed but retains all labels.
// Offline is a status, not automatically disabled; callers decide availability.
// Main/Admin and status always have both text and distinct static SVG marks.
// Long names truncate visually; full identity remains in a11y/tooltip.
func botIdentityRow(c *ui.Context, id BotIdentity, selected, disabled bool) ui.Element {
	p := theme.PaletteFor(c.Theme())
	row := ui.ButtonBase(c.Key(id.Key)).FillWidth().Height(theme.BotIdentityRowHeight).Shrink(0).
		Padding(theme.Space2).Gap(theme.Space3).Radius(theme.RadiusInput).
		AlignItems(ui.Center).Label(id.AccessibleLabel()).Tooltip(id.AccessibleLabel()).
		Checked(selected).Disabled(disabled).TextColor(p.Text)
	if disabled {
		if selected {
			row.Background(p.Press)
		}
	} else {
		listRowFeedback(c, row, p, selected)
	}
	row.Children(func() {
		botAvatar(c, id, disabled)
		ui.Column(c).Grow(1).MinWidth(0).Gap(theme.SpaceHalf).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(theme.Space1).Children(func() {
				ui.Text(c, id.displayName()).Label("bot-name-" + id.Key).
					Grow(1).MinWidth(0).FontSize(theme.FontBody).FontWeight(theme.WeightLabel).SingleLine().Ellipsis("…")
				if selected {
					ui.Icon(c, iconBotSelected).Label("bot-selected-"+id.Key).
						Size(theme.IconSmall, theme.IconSmall).Shrink(0).TextColor(p.Text)
				}
			})
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(theme.Space1).Children(func() {
				if id.Main {
					identityBadge(c, "bot-main-"+id.Key, iconBotMain, "Main", p.Text)
				}
				if id.Admin {
					identityBadge(c, "bot-admin-"+id.Key, iconBotAdmin, "Admin", p.Text)
				}
				icon, fg := id.Status.appearance(p)
				identityBadge(c, "bot-status-"+id.Key, icon, id.Status.label(), fg)
			})
		})
	})
	return row
}

// botStatusLine is a noninteractive, light tool/wait/error summary. It does
// not imply that an action ran. Detail truncates, with full a11y/tooltip text.
// Hover/press/focus/selected/disabled do not apply to this informational row.
func botStatusLine(c *ui.Context, key string, status BotStatus, detail string) ui.Element {
	p := theme.PaletteFor(c.Theme())
	icon, fg := status.appearance(p)
	label := status.label()
	if detail != "" {
		label += "：" + detail
	}
	return ui.Row(c.Key(key)).FillWidth().MinWidth(0).Height(theme.ControlHeightRow).
		AlignItems(ui.Center).Gap(theme.Space2).Label(label).Tooltip(label).
		Children(func() {
			identityBadge(c, "bot-status-"+key, icon, status.label(), fg)
			if detail != "" {
				ui.Text(c, detail).Grow(1).MinWidth(0).FontSize(theme.FontCaption).TextColor(p.Muted).SingleLine().Ellipsis("…")
			}
		})
}
