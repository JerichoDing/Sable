package chat

import (
	"github.com/egoist/mygo/ui"
	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/theme"
)

// The mode follows the toolchain of the current session, not a future default.
func (ch *Chat) composerMode(c *ui.Context, showName bool) {
	if ch.isQueuedConversation() {
		return
	}
	state := &ch.composer
	name := "自动"
	if ch.planMode {
		name = "计划模式"
	} else if ch.fullAccess {
		name = "完全访问"
	}
	disabled := ch.history.only || ch.deleting || ch.streaming() || ch.runActive || ch.compacting || ch.preparing || ch.modelChanging || ch.attachmentReadPending() || ch.hasQueuedModelWork()
	if disabled {
		state.modeOpen = false
	}
	b := ui.ButtonBase(c.Key("composer-mode")).Label("模式 " + name).Tooltip("执行模式：" + name).
		Height(theme.ComposerActionSize).PaddingX(theme.Space2).Gap(theme.Space1).Radius(theme.RadiusControl).
		AlignItems(ui.Center).Shrink(0).Role(ui.RolePopUpButton).Expanded(state.modeOpen).Disabled(disabled)
	if ch.hasQueuedModelWork() {
		b.Tooltip("请先处理排队消息，再切换模式")
	}
	bg := ui.Transparent
	if b.Hovered() || b.FocusVisible() || state.modeOpen {
		bg = ch.pal.Hover
	}
	if b.Pressed() {
		bg = ch.pal.Press
	}
	if !showName {
		b.Size(theme.ComposerActionSize, theme.ComposerActionSize).Padding(0).Center()
	}
	b.Background(bg).Children(func() {
		icon := icons.Sparkles
		if showName {
			icon = icons.Lock
		}
		ui.Icon(c, icon).Size(theme.IconBody, theme.IconBody).TextColor(ch.pal.Text)
		if !showName {
			return
		}
		ui.Text(c, name).FontSize(theme.FontSecondary).TextColor(ch.pal.Muted).SingleLine()
		ui.Icon(c, icons.ChevronDown).Size(theme.IconXS, theme.IconXS).TextColor(ch.pal.Muted)
	})
	if state.modeRefocus {
		b.Focus()
		state.modeRefocus = false
	}
	if b.Clicked() {
		state.modeOpen = !state.modeOpen
		state.modeFocus = state.modeOpen
		state.plusOpen = false
		ch.modelSelector.open = false
	}
	components.Popover(c, b, &state.modeOpen, components.PopoverOptions{Key: "composer-mode-menu", Width: theme.ComposerAddMenuWidth, Label: "选择执行模式"}, func(panel ui.Element) {
		panel.AttachTo(b, ui.AnchorTopStart, ui.AnchorBottomStart).Role(ui.RoleMenu).FocusGroup(ui.Vertical)
		for _, mode := range []struct {
			name, display    string
			plan, fullAccess bool
		}{{"自动", "自动", false, false}, {"完全访问", "完全访问", false, true}, {"计划模式", "计划模式（只读）", true, false}} {
			selected := ch.planMode == mode.plan && ch.fullAccess == mode.fullAccess
			row := components.MenuChoiceItem(c, "mode-"+mode.name, mode.display, selected, false, ui.Transparent, ch.Sound, func() {
				state.modeOpen = false
				ch.setExecutionMode(mode.plan, mode.fullAccess)
				ch.composerRefocus = true
			}).Label("选择" + mode.name)
			if mode.plan {
				row.Description("只读模式")
			}
			if mode.fullAccess {
				row.Description("不再询问工具权限")
			}
			if state.modeFocus && selected {
				row.Focus()
				state.modeFocus = false
			}
		}
		if panel.OverlayShortcut(0, ui.KeyEscape) {
			state.modeOpen = false
			state.modeRefocus = true
		}
	})
}
