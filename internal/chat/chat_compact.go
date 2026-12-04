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
func (ch *Chat) compactHeader(c *ui.Context, width float32) {
	if width <= 0 {
		width, _ = c.Size()
	}
	headerActionWidth := theme.ChatHeaderActionWidth
	if width >= theme.ChatTopicHeaderMinWidth {
		headerActionWidth += theme.ControlHeightPill + theme.Space1
	}
	header := ui.Row(c).Height(theme.ChatHeaderHeight).Shrink(0).FillWidth().
		Padding(theme.ChatHeaderInset, theme.Space3, theme.ChatHeaderInset, theme.Space3).
		Gap(theme.Space2).AlignItems(ui.Center).Label("chat-header").DragWindow()
	toggleLabel := "收起侧栏"
	if ch.SidebarToggleLabel != nil {
		toggleLabel = ch.SidebarToggleLabel()
	}
	if toggleLabel == "展开侧栏" && c.TitleBar().Left > 0 {
		left := max(theme.Space3, c.TitleBar().Left-header.Bounds().X+theme.Space1)
		header.Padding(theme.ChatHeaderInset, theme.Space3, theme.ChatHeaderInset, left)
	}
	header.BorderWidth(0, 0, theme.BorderHairline, 0).BorderColor(ch.pal.LineSoft)
	headerButton := func(key, label string, glyph *ui.SVG, selected, disabled bool) ui.Element {
		return ch.iconActionOn(c, key, label, glyph, selected, disabled, ch.pal.Bg).Border(0, ui.Transparent)
	}
	header.Children(func() {
		leading := ui.Row(c).Width(headerActionWidth).Shrink(0).Gap(theme.Space1)
		leading.Children(func() {
			if ch.OnToggleSidebar != nil {
				if toggleLabel != "" && headerButton("toggle-sidebar", toggleLabel, iconChatDirectory, false, false).Clicked() {
					ch.OnToggleSidebar()
				}
			} else if headerButton("directory", "打开会话目录", iconChatDirectory, ch.sessionDrawer, false).Clicked() {
				ch.ClosePanel()
				ch.sessionDrawer = true
			}
		})
		ui.Box(c).Grow(1).Basis(0).MinWidth(0).Center().Children(func() {
			ui.Row(c).MinWidth(0).MaxWidthPercent(100).Gap(theme.Space1).AlignItems(ui.Center).Children(func() {
				if group := ch.ActiveSessionGroup(); group != "" && ch.OnProjectOpen != nil {
					name := ch.projectDisplayName(group)
					project := ui.ButtonBase(c.Key("chat-project")).Height(theme.ChatTitleHeight).MaxWidth(theme.SidebarWidth).
						MinWidth(0).Shrink(1).PaddingX(theme.Space2).Radius(theme.RadiusControl).AlignItems(ui.Center).
						Label("返回所属项目 " + group).Tooltip(group)
					bg := ui.Transparent
					if project.Hovered() || project.FocusVisible() {
						bg = ch.pal.Hover
					}
					if project.Pressed() {
						bg = ch.pal.Press
					}
					project.Background(components.ColorFade(c, project, "project-bg", bg)).Children(func() {
						ui.Icon(c, icons.Folder).Size(theme.IconSmall, theme.IconSmall).TextColor(ch.pal.Muted).Shrink(0)
						ui.Text(c, name).FontSize(theme.FontCaption).TextColor(ch.pal.Muted).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
					})
					if project.Clicked() {
						ch.OnProjectOpen(group)
					}
				}
				ch.titleCapsule(c)
			})
		})
		trailing := ui.Row(c).Width(headerActionWidth).Shrink(0).Gap(theme.Space1)
		trailing.Children(func() {
			if width >= theme.ChatTopicHeaderMinWidth {
				topics := headerButton("chat-topics", "会话话题", icons.FileText, ch.topicUI.open, ch.currentSessionID() == "" || ch.topicUI.busy)
				if topics.Clicked() {
					ch.openTopics(false)
				}
			}
			if headerButton("changes-toggle", "changes-toggle", iconChatChanges, ch.rightPanel == panelChanges, false).Tooltip("查看文件改动").Clicked() {
				ch.toggleChanges()
			}
			tools := headerButton("session-tools-button", "会话工具", iconChatMore, ch.toolsOpen, false)
			if ch.find.returnToTools || ch.topicUI.toolsRefocus {
				tools.Focus()
				ch.find.returnToTools = false
				ch.topicUI.toolsRefocus = false
			}
			if tools.Clicked() {
				ch.toolsOpen = !ch.toolsOpen
			}
			tools.Role(ui.RolePopUpButton).Expanded(ch.toolsOpen)
			ui.PopoverBase(c.Key("session-tools"), tools, &ch.toolsOpen, func(panel ui.Element) {
				_, height := c.Size()
				components.StylePopoverPanel(c, panel).Width(theme.SidebarWidth).
					MaxHeight(height - 2*theme.Space4).Padding(theme.Space3).FocusGroup(ui.Vertical)
				ui.Scroll(c.Key("session-tools-scroll")).Scrollbars(false).Label("会话工具列表").FillWidth().MinHeight(0).Grow(1).Gap(theme.Space2).Children(func() {
					components.MenuSection(c, "执行偏好")
					ch.sessionExecutionOptions(c)
					components.MenuDivider(c)
					components.MenuSection(c, "视图与上下文")
					if ch.composerAddMenuRow(c, "打开会话话题", "会话话题", icons.FileText, ch.currentSessionID() == "" || ch.topicUI.busy).Clicked() {
						ch.toolsOpen = false
						ch.openTopics(true)
					}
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
	})
	if !ch.PanelOpen() || !ch.compactView || (ch.shellView && ch.inlinePanel) {
		return
	}
	open := true
	ch.dialog(c, "right-panel-drawer", &open, ch.PanelWidth()+2*theme.Space5, func() {
		ui.Box(c).Height(h - 7*theme.Space5).Children(func() { ch.rightPanelView(c) })
	})
	if !open {
		ch.ClosePanel()
	}
}
