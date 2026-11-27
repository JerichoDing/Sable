package chat

import (
	"net/url"
	"path/filepath"

	"github.com/egoist/mygo/ui"

	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/theme"
)

// compactHeader keeps the message area usable at half-window width. Its
// controls stay visible so their functions do not depend on pointer hover.
func (ch *Chat) compactHeader(c *ui.Context) {
	header := ui.Row(c).Height(theme.ChatHeaderHeight).Shrink(0).FillWidth().
		Padding(theme.ChatHeaderInset, theme.Space3, theme.ChatHeaderInset, theme.Space3).
		Gap(theme.Space2).AlignItems(ui.Center).Label("chat-header").DragWindow()
	header.Children(func() {
		leading := ui.Row(c).Width(theme.ChatHeaderActionWidth).Shrink(0).Gap(theme.Space1)
		leading.Children(func() {
			if ch.OnToggleSidebar != nil {
				collapsed := ch.SidebarCollapsed != nil && ch.SidebarCollapsed()
				label := "收起侧栏"
				if collapsed {
					label = "展开侧栏"
				}
				if ch.iconAction(c, "toggle-sidebar", label, iconChatDirectory, collapsed, false).Clicked() {
					ch.OnToggleSidebar()
				}
			} else if ch.iconAction(c, "directory", "打开会话目录", iconChatDirectory, ch.sessionDrawer, false).Clicked() {
				ch.ClosePanel()
				ch.sessionDrawer = true
			}
			ch.headerModelChip(c)
		})
		ui.Box(c).Grow(1).Basis(0).MinWidth(0).Center().Children(func() { ch.titleCapsule(c) })
		trailing := ui.Row(c).Width(theme.ChatHeaderActionWidth).Shrink(0).Gap(theme.Space1)
		trailing.Children(func() {
			if ch.iconAction(c, "changes-toggle", "changes-toggle", iconChatChanges, ch.rightPanel == panelChanges, false).Tooltip("查看文件改动").Clicked() {
				ch.toggleChanges()
			}
			tools := ch.iconAction(c, "session-tools-button", "会话工具", iconChatMore, ch.toolsOpen, false)
			if ch.find.returnToTools {
				tools.Focus()
				ch.find.returnToTools = false
			}
			if tools.Clicked() {
				ch.toolsOpen = !ch.toolsOpen
			}
			tools.Role(ui.RolePopUpButton).Expanded(ch.toolsOpen)
			ui.PopoverBase(c.Key("session-tools"), tools, &ch.toolsOpen, func(panel ui.Element) {
				_, height := c.Size()
				components.StylePopoverPanel(c, panel, -theme.Space1).Width(theme.SidebarWidth).
					MaxHeight(height - 2*theme.Space4).Padding(theme.Space3).FocusGroup(ui.Vertical)
				ui.Scroll(c.Key("session-tools-scroll")).Label("会话工具列表").FillWidth().MinHeight(0).Grow(1).Gap(theme.Space2).Children(func() {
					components.MenuSection(c, "执行偏好")
					ch.sessionExecutionOptions(c)
					components.MenuDivider(c)
					components.MenuSection(c, "视图与上下文")
					if ch.composerAddMenuRow(c, "在对话中查找", "在对话中查找", icons.Search, false).Clicked() {
						ch.toolsOpen = false
						ch.OpenTranscriptFind()
					}
					ch.sessionViewOptions(c)
					if ch.composerAddMenuRow(c, "compact-session", "压缩上下文", icons.Archive, ch.history.only || ch.compacting || ch.streaming() || ch.currentSessionID() == "").Clicked() {
						ch.Compact("")
					}
					if ch.compactionNotice != "" {
						ui.Text(c, ch.compactionNotice).FontSize(theme.FontCaption).TextColor(ch.pal.Muted).Wrap()
					}
					if ch.workbenchDir != "" {
						components.MenuDivider(c)
						components.MenuSection(c, "工作台目录")
						ui.Text(c, workbenchLabel(ch.workbenchDir)).FontSize(theme.FontCaption).TextColor(ch.pal.Muted).Wrap()
						if ch.composerAddMenuRow(c, "workbench-open", "打开工作台", icons.Folder, false).Clicked() {
							c.Services().OpenURL((&url.URL{Scheme: "file", Path: filepath.ToSlash(ch.workbenchDir)}).String())
						}
						if ch.composerAddMenuRow(c, "media-open", "媒体", icons.Image, false).Clicked() {
							c.Services().OpenURL((&url.URL{Scheme: "file", Path: filepath.ToSlash(filepath.Join(ch.workbenchDir, "generated", "media"))}).String())
						}
					}
				})
				if panel.OverlayShortcut(0, ui.KeyEscape) {
					ch.toolsOpen = false
					tools.Focus()
				}
			})
		})
	})
}

func (ch *Chat) compactPanels(c *ui.Context) {
	_, h := c.Size()
	ch.dialog(c, "session-drawer", &ch.sessionDrawer, sessColWidth+2*theme.Space5, func() {
		ui.Box(c).Height(h - 7*theme.Space5).Children(func() { ch.sessionColumnWithList(c, sessColWidth, &ch.drawerSessList) })
		if textAction(c.Key("close-session-drawer"), ch.pal, "关闭会话目录", "返回对话", false, false, false, false).Clicked() {
			ch.sessionDrawer = false
		}
	})
	if !ch.PanelOpen() || !ch.compactView || (ch.shellView && ch.inlinePanel) {
		return
	}
	open := true
	ch.dialog(c, "right-panel-drawer", &open, ch.PanelWidth()+2*theme.Space5, func() {
		ui.Box(c).Height(h - 7*theme.Space5).Children(func() { ch.rightPanelView(c) })
		if textAction(c.Key("close-right-panel"), ch.pal, "关闭右面板", "返回对话", false, false, false, false).Clicked() {
			ch.ClosePanel()
		}
	})
	if !open {
		ch.ClosePanel()
	}
}
