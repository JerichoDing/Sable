package chat

import (
	"github.com/egoist/mygo/ui"
	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/theme"
)

// The mode follows the toolchain of the current session, not a future default.
func (ch *Chat) composerMode(c *ui.Context) {
	if ch.isQueuedConversation() {
		return
	}
	state := &ch.composer
	name := "自动"
	if ch.planMode {
		name = "计划模式"
	}
	disabled := ch.history.only || ch.deleting || ch.streaming() || ch.runActive || ch.compacting || ch.preparing || ch.modelChanging || ch.attachmentReadPending() || ch.hasQueuedModelWork()
	if disabled {
		state.modeOpen = false
	}
	b := ui.ButtonBase(c.Key("composer-mode")).Label("模式 " + name).Tooltip("执行模式：" + name).
		Height(theme.ComposerActionSize).PaddingX(theme.Space2).Gap(theme.Space1).Radius(theme.RadiusPill).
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
	b.Background(components.ColorFade(c, b, "mode-bg", bg)).Children(func() {
		ui.Text(c, name).FontSize(theme.FontCaption).TextColor(ch.pal.Muted).SingleLine()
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
			name, display string
			plan          bool
		}{{"自动", "自动", false}, {"计划模式", "计划模式（只读）", true}} {
			row := components.MenuChoiceItem(c, "mode-"+mode.name, mode.display, ch.planMode == mode.plan, false, ui.Transparent, ch.Sound, func() {
				state.modeOpen = false
				if ch.planMode != mode.plan {
					ch.togglePlan()
				}
				ch.composerRefocus = true
			}).Label("选择" + mode.name)
			if mode.plan {
				row.Description("只读模式")
			}
			if state.modeFocus && ch.planMode == mode.plan {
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
