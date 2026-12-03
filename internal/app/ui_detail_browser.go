package app

import (
	"strconv"

	"github.com/egoist/mygo/ui"
	"sable/internal/chat"
	"sable/internal/icons"
	"sable/internal/theme"
)

// Browser targets remain in the Chat's workspace owner so moving between
// containers never creates a second native view or changes session scope.
func (a *App) openDetailBrowser(ch *chat.Chat) {
	if a.conversationDocks == nil {
		a.conversationDocks = map[*chat.Chat]*conversationDock{}
	}
	d := a.conversationDocks[ch]
	if d == nil {
		d = &conversationDock{width: workspaceWidthPreference(a.workspaceWidth)}
		a.conversationDocks[ch] = d
	}
	if len(d.tabs) > 0 && d.tabs[d.active].browser != nil {
		d.detailBrowserTab = d.tabs[d.active]
	}
	if d.detailBrowserTab == nil || d.detailBrowserTab.closed {
		for _, tab := range d.tabs {
			if tab.browser != nil && !tab.closed {
				d.detailBrowserTab = tab
				break
			}
		}
	}
	if d.detailBrowserTab == nil {
		a.newDetailBrowserTab(ch, d)
	}
	d.open = false
	a.dockOwner = ch
	ch.OpenDetailBrowser(func(c *ui.Context) { a.detailBrowserView(c, ch, d) })
	a.invalidate()
}

func (a *App) newDetailBrowserTab(ch *chat.Chat, d *conversationDock) {
	d.next++
	tab := &conversationDockTab{id: d.next, kind: "browser", title: "浏览器", root: ch.ProjectRoot()}
	d.tabs = append(d.tabs, tab)
	d.detailBrowserTab = tab
	d.active = len(d.tabs) - 1
	a.startDockBrowser(tab, a.browserScopeForChat(ch))
}

// State matrix: selected tab + kit hover/press/native focus; pending actions
// disabled; error/retry retain address; hiding retains targets, close destroys
// only the selected target. The strip scrolls horizontally at narrow widths.
func (a *App) detailBrowserView(c *ui.Context, ch *chat.Chat, d *conversationDock) {
	ui.Column(c.Key("detail-browser")).Fill().MinHeight(0).Label("Bot 详情浏览器").Children(func() {
		closeIndex := -1
		strip := ui.ScrollHorizontal(c.Key("browser-tabs")).Scrollbars(false).Role(ui.RoleTabList).Label("详情浏览器标签列表").FillWidth().Height(theme.ControlHeightPill).Shrink(0)
		strip.Children(func() {
			for i, tab := range d.tabs {
				if tab.browser == nil || tab.closed {
					continue
				}
				tab.browser.refresh(tab)
				key := strconv.Itoa(tab.id)
				group := ui.Row(c.Key(key)).Shrink(0).AlignItems(ui.Center)
				selected := d.detailBrowserTab == tab
				if selected {
					revealWorkspaceTab(strip, group, tab)
				}
				group.Children(func() {
					b := ui.ButtonBase(c.Key("select")).Role(ui.RoleTab).Label("详情浏览器标签 " + key).Tooltip(tab.title).Checked(selected).
						Height(theme.ControlHeightPill).MaxWidth(workspaceTabLabelWidth(strip)).MinWidth(0).PaddingX(theme.Space2).Radius(theme.RadiusInput)
					listRowFeedback(c, b, a.pal, selected)
					if selected && d.detailBrowserRefocus {
						b.Focus().ScrollIntoView()
						d.detailBrowserRefocus = false
					}
					b.Children(func() {
						ui.Text(c, tab.title).FontSize(theme.FontSecondary).TextColor(a.pal.Text).SingleLine().Ellipsis("…").MinWidth(0)
					})
					if b.Clicked() {
						d.active = i
						d.detailBrowserTab = tab
					}
					if a.iconButton(c.Key("close"), icons.Close, theme.IconSmall, a.pal.Muted, "关闭详情浏览器标签 "+key).Clicked() {
						closeIndex = i
					}
				})
			}
		})
		if closeIndex >= 0 {
			d.closeTab(closeIndex)
			d.detailBrowserRefocus = true
			if d.detailBrowserTab == nil {
				// Prefer the next browser in strip order, then the previous one.
				for i, tab := range d.tabs {
					if tab.browser == nil {
						continue
					}
					d.active, d.detailBrowserTab = i, tab
					if i >= closeIndex {
						break
					}
				}
			}
		}
		if tab := d.detailBrowserTab; tab != nil && !tab.closed {
			a.conversationBrowserViewWithNew(c, tab, func() { a.newDetailBrowserTab(ch, d) })
		} else {
			ui.Column(c).Fill().Center().Gap(theme.Space3).Padding(theme.Space3).Children(func() {
				ui.Text(c, "当前没有浏览器标签").FontSize(theme.FontBody).TextColor(a.pal.Muted)
				create := a.settingsAction(c, "detail-browser-new", "新建浏览器标签", settingsPrimary, false).Label("新建浏览器标签")
				if d.detailBrowserRefocus {
					create.Focus()
					d.detailBrowserRefocus = false
				}
				if create.Clicked() {
					a.newDetailBrowserTab(ch, d)
				}
			})
		}
	})
}
