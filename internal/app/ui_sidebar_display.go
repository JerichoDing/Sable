package app

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/services/settings"
	"sable/internal/theme"
)

func normalizeSidebarSessionStatus(status string) string {
	if status == "archived" || status == "all" {
		return status
	}
	return "active"
}

func (a *App) revealSidebarSessionStatus(archived, pinned bool) {
	if pinned && !archived {
		return
	}
	filter := normalizeSidebarSessionStatus(a.sidebarSessionStatus)
	if archived && filter != "active" || !archived && filter != "archived" {
		return
	}
	a.sidebarSessionStatus = "all"
	if !a.saveAppearance(func(s *settings.Settings) { s.SidebarSessionStatus = "all" }) {
		a.showActionError(fmt.Errorf("无法保存侧栏筛选设置，本次仍可查看会话：%s", a.appearanceError))
	}
}

func (a *App) sidebarBotDisplayButton(c *ui.Context) {
	anchor := a.iconButton(c.Key("bot-display"), icons.Sliders, theme.CompactGlyph, a.pal.Muted, "Bot 显示设置").
		Size(theme.SidebarSectionHeight, theme.SidebarSectionHeight).Radius(theme.RadiusSmall).
		Role(ui.RolePopUpButton).Expanded(a.sidebarBotDisplayOpen)
	if anchor.Clicked() {
		a.sidebarBotDisplayOpen = !a.sidebarBotDisplayOpen
		a.sidebarBotDisplayFocus = a.sidebarBotDisplayOpen
	}
	components.Popover(c, anchor, &a.sidebarBotDisplayOpen, components.PopoverOptions{Key: "bot-display-menu", Width: theme.ComposerMenuWidth, Label: "Bot 显示方式"}, func(panel ui.Element) {
		panel.AttachTo(anchor, ui.AnchorBottomEnd, ui.AnchorTopEnd).Gap(theme.Space2)
		ui.Text(c, "Bot 显示方式").FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(a.pal.Text)
		iconItem := components.MenuItem(c, components.MenuItemOptions{Key: "bot-layout-icons", Label: "图标", Icon: icons.Grid, Selected: a.sidebarBotIcons, OnClick: func() {
			if a.saveAppearance(func(s *settings.Settings) { s.SidebarBotIcons = true }) {
				a.sidebarBotIcons = true
			}
		}}).Role(ui.RoleMenuItemRadio).Label("Bot 样式 图标")
		listItem := components.MenuItem(c, components.MenuItemOptions{Key: "bot-layout-list", Label: "列表", Icon: icons.List, Selected: !a.sidebarBotIcons, OnClick: func() {
			if a.saveAppearance(func(s *settings.Settings) { s.SidebarBotIcons = false }) {
				a.sidebarBotIcons = false
			}
		}}).Role(ui.RoleMenuItemRadio).Label("Bot 样式 列表")
		components.MenuDivider(c)
		components.MenuItem(c, components.MenuItemOptions{Key: "bot-collapsed-avatars", Label: "收起时显示头像", Selected: !a.sidebarBotHideCollapsed, OnClick: func() {
			next := !a.sidebarBotHideCollapsed
			if a.saveAppearance(func(s *settings.Settings) { s.SidebarBotHideCollapsed = next }) {
				a.sidebarBotHideCollapsed = next
			}
		}}).Role(ui.RoleMenuItemCheckBox)
		if a.appearanceError != "" {
			ui.Text(c, a.appearanceError).FontSize(theme.FontCaption).TextColor(a.pal.Danger).Wrap()
		}
		if a.sidebarBotDisplayFocus {
			if a.sidebarBotIcons {
				iconItem.Focus()
			} else {
				listItem.Focus()
			}
			a.sidebarBotDisplayFocus = false
		}
	})
}

func (a *App) sidebarSessionDisplayButton(c *ui.Context) {
	anchor := a.iconButton(c.Key("sidebar-display"), icons.Sliders, theme.CompactGlyph, a.pal.Muted, "会话列表显示设置").
		Size(theme.SidebarSectionHeight, theme.SidebarSectionHeight).Radius(theme.RadiusSmall).
		Role(ui.RolePopUpButton).Expanded(a.sidebarDisplayOpen)
	if a.sidebarDisplayRefocus {
		anchor.Focus()
		a.sidebarDisplayRefocus = false
	}
	if anchor.Clicked() {
		a.sidebarDisplayOpen = !a.sidebarDisplayOpen
		a.sidebarDisplayFocus = a.sidebarDisplayOpen
	}
	components.Popover(c, anchor, &a.sidebarDisplayOpen, components.PopoverOptions{Key: "sidebar-display-menu", Width: theme.ComposerMenuWidth, Label: "侧边栏显示设置"}, func(panel ui.Element) {
		panel.AttachTo(anchor, ui.AnchorBottomEnd, ui.AnchorTopEnd).Gap(theme.Space2)
		ui.Text(c, "侧边栏显示").FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(a.pal.Text)
		ui.Text(c, "会话状态").FontSize(theme.FontCaption).TextColor(a.pal.Muted)
		status := 0
		switch normalizeSidebarSessionStatus(a.sidebarSessionStatus) {
		case "archived":
			status = 1
		case "all":
			status = 2
		}
		if components.Segmented(c, &status, components.SegmentedOptions{
			Key: "sidebar-status", Labels: []string{"活跃", "已归档", "全部"},
			AriaLabels: []string{"会话状态 活跃", "会话状态 已归档", "会话状态 全部"}, FillWidth: true,
		}) {
			next := []string{"active", "archived", "all"}[status]
			if a.saveAppearance(func(s *settings.Settings) { s.SidebarSessionStatus = next }) {
				a.sidebarSessionStatus = next
			}
		}
		ui.Text(c, "列表样式").FontSize(theme.FontCaption).TextColor(a.pal.Muted)
		layout := 0
		if a.sidebarSessionPreview {
			layout = 1
		}
		if components.Segmented(c, &layout, components.SegmentedOptions{
			Key: "sidebar-layout", Labels: []string{"紧凑", "预览"},
			AriaLabels: []string{"会话样式 紧凑", "会话样式 预览"}, FillWidth: true,
		}) {
			next := layout == 1
			if a.saveAppearance(func(s *settings.Settings) { s.SidebarSessionPreview = next }) {
				a.sidebarSessionPreview = next
				if next {
					for root := range a.projectSidebar {
						a.refreshProjectSidebar(root)
					}
				}
				if a.sessionManager != nil {
					a.sessionManager.SetSidebarPreview(next)
				}
			}
		}
		if a.appearanceError != "" {
			ui.Text(c, a.appearanceError).FontSize(theme.FontCaption).TextColor(a.pal.Danger).Wrap()
		}
		done := a.settingsAction(c, "sidebar-display-done", "完成", settingsNeutral, false).Label("完成显示设置")
		if a.sidebarDisplayFocus {
			done.Focus()
			a.sidebarDisplayFocus = false
		}
		if done.Clicked() {
			a.sidebarDisplayOpen = false
			anchor.Focus()
		}
	})
}
