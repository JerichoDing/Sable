package app

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"sable/internal/chat"
	"sable/internal/services/settings"
	"sable/internal/theme"
)

const searchHistoryLimit = 12

func (a *App) rememberSearch(q string) {
	if !a.searchHistory.Remember(q, searchHistoryLimit) {
		return
	}
	a.saveSearchHistory()
}

func (a *App) clearSearchHistory() {
	if len(a.searchHistory) == 0 {
		return
	}
	a.searchHistory = nil
	a.saveSearchHistory()
}

// Persist snapshots in order. Edits during a write are coalesced on the UI
// thread, so an older search cannot reappear on disk after "clear".
func (a *App) saveSearchHistory() {
	t, ok := a.searchSave.Start("search-history")
	if !ok {
		return
	}
	snapshot := slices.Clone(a.searchHistory)
	a.launchWorkspaceIO(func() func() {
		err := a.persistSettings(func(s *settings.Settings) { s.SearchHistory = snapshot })
		return func() {
			if !a.searchSave.Finish(t) {
				return
			}
			if !slices.Equal(a.searchHistory, snapshot) {
				a.saveSearchHistory()
			} else if err != nil {
				a.appearanceError = err.Error()
				a.invalidate()
			}
		}
	})
}

// searchField is the Beautiful UI inset search combobox atop the sidebar:
// 32 DIP tall, radius 9, 2.5px AccentTint focus halo, clear button, Kbd hint,
// Recent Searches when empty, and live Bot/Group/Session/Route suggestions while typing.
func (a *App) searchField(c *ui.Context) {
	p := a.pal
	focused := c.Focused(a.sidebarSearchBox)
	if focused && !a.fileSearch.sidebarFocused {
		a.fileSearch.openGeneration++
		a.resetFileSearch()
	}
	a.fileSearch.sidebarFocused = focused
	field := ui.Row(c.Key("sidebar-search-field")).Height(theme.ControlHeightSearch).Radius(theme.SidebarSearchFieldRadius).
		PaddingX(theme.SidebarNavPadX).Gap(theme.SidebarSwitcherInset).AlignItems(ui.Center).Margin(0, 0, theme.SidebarNavPadX, 0)
	if focused {
		field.Background(p.Card).Shadow(0, 0, 0, 2, p.FocusRing.Alpha(0.2)).Border(theme.BorderHairline, p.FocusRing)
	} else if field.Hovered() {
		field.Background(p.Field).Border(theme.BorderHairline, p.LineStrong)
	} else {
		field.Background(p.Field).Border(theme.BorderHairline, p.Hairline)
	}
	sideW := a.frameLayout.sidebar
	if sideW <= 0 {
		sideW = sidebarWidth
	}
	field.Children(func() {
		clearable := a.sidebarQuery != ""
		ui.Icon(c, iconSearch).Size(theme.IconSmall, theme.IconSmall).TextColor(p.Muted).Shrink(0)
		cb := ui.ComboboxBase(c.Key("sidebar-search"), &a.sidebarQuery)
		in := cb.Input.Bind(&a.sidebarSearchBox).Grow(1).MinWidth(0).
			Placeholder("搜索会话、Bot、文件…").FontSize(theme.FontSecondary).Label("搜索会话").AutoComplete(ui.AutoCompleteList)
		protectIMEEscape(in)
		if clearable {
			x := ui.ButtonBase(c.Key("clear-sidebar-search")).Size(theme.IdentityBadgeHeight, theme.IdentityBadgeHeight).Center().Shrink(0).
				Radius(theme.RadiusPill).KeepFocus().FocusRing(false).Label("清除搜索").Tooltip("清除搜索")
			fill := p.Faint
			if x.Hovered() || x.Pressed() || x.FocusVisible() {
				fill = p.Muted
			}
			if x.FocusVisible() {
				x.Border(theme.BorderHairline, p.FocusRing)
			}
			x.Children(func() {
				ui.Box(c).Size(theme.IconSmall, theme.IconSmall).Radius(theme.RadiusPill).Center().Background(fill).Children(func() {
					ui.Icon(c, iconClose).Size(theme.Space2, theme.Space2).TextColor(p.Bg)
				})
			})
			if x.Clicked() {
				a.fileSearch.openGeneration++
				cb.SetOpen(false)
				a.sidebarQuery = ""
				a.resetFileSearch()
			}
		}
		q := strings.TrimSpace(a.sidebarQuery)
		if in.Changed() && q == "" {
			a.fileSearch.openGeneration++
			a.resetFileSearch()
		}
		if q == "" && len(a.searchHistory) == 0 {
			cb.SetOpen(false)
		}
		var matches []chat.NavigationSearchItem
		if q != "" {
			matches = a.sidebarSuggestions(q)
		}
		cb.Popup(func(panel ui.Element) {
			panel.AttachTo(field, ui.AnchorBottomStart, ui.AnchorTopStart).
				Margin(6, 0, 0, 0).MaxWidth(sideW + 80)
			popoverSurface(c, panel)
			if w := field.Bounds().W; w > 0 {
				panel.MinWidth(w)
			}
			header := func(label string) {
				ui.Text(c, label).FontSize(theme.SidebarChipFont).FontWeight(theme.WeightLabel).TextColor(p.Muted).SingleLine().Padding(theme.Space1, theme.Space2, theme.SpaceHalf, theme.Space2)
			}
			option := func(row ui.Element, label, sub string, weight int) {
				row.Height(theme.ControlHeightRow).PaddingX(theme.Space2).Gap(theme.Space1 + theme.SpaceHalf).Radius(theme.RadiusSmall).AlignItems(ui.Center).Label(label).Description(sub)
				if row.Highlighted() {
					row.Background(p.Press)
				}
				row.Children(func() {
					ui.Text(c, label).FontSize(theme.FontSecondary).FontWeight(weight).TextColor(p.Text).SingleLine().Grow(1).Basis(0).MinWidth(0).Ellipsis("…")
					if sub != "" {
						ui.Text(c, sub).FontSize(theme.SidebarSectionFont).TextColor(p.Muted).SingleLine().Shrink(1).MinWidth(0).MaxWidthPercent(45).Ellipsis("…")
					}
				})
			}
			if q == "" {
				panel.Label("最近搜索")
				header("最近搜索")
				for _, h := range a.searchHistory {
					option(cb.Item("history:"+h), h, "", theme.WeightRegular)
				}
				ui.Box(c).Height(theme.BorderHairline).Margin(theme.Space1, theme.Space2).Background(p.PopoverEdge)
				option(cb.Item("clear"), "清除最近搜索", "", theme.WeightRegular)
				return
			}
			panel.Label("搜索建议")
			exactFile := len(matches) > 0 && strings.HasPrefix(matches[0].ID, "file:") && strings.EqualFold(matches[0].Title, q)
			allResults := func() {
				option(cb.Item("deep:"+q), fmt.Sprintf("查看全部结果 “%s”", q), "", theme.WeightMedium)
			}
			if !exactFile {
				allResults()
			}

			if len(matches) > 0 {
				if !exactFile {
					ui.Box(c).Height(theme.BorderHairline).Margin(theme.Space1, theme.Space2).Background(p.PopoverEdge)
				}
				section := ""
				for _, item := range matches {
					if item.Section != "" && item.Section != section {
						section = item.Section
						header(section)
					}
					// MyGo cycles through every registered combobox item on arrow keys.
					if item.Disabled {
						option(ui.Row(c.Key(item.ID)).Role(ui.RoleListItem).Disabled(true), item.Title, item.Subtitle, theme.WeightRegular)
						continue
					}
					option(cb.Item("match:"+item.ID), item.Title, item.Subtitle, theme.WeightRegular)
				}
			} else {
				ui.Text(c, "没有匹配的结果").FontSize(theme.FontSecondary).TextColor(p.Muted).Padding(theme.Space2, theme.Space2).Wrap()
			}
			if exactFile {
				allResults()
			}
		})
		if key, ok := cb.Chosen(); ok {
			cb.SetOpen(false)
			switch {
			case key == "clear":
				a.clearSearchHistory()
			case strings.HasPrefix(key, "history:"):
				h := strings.TrimPrefix(key, "history:")
				a.sidebarQuery = h
				a.rememberSearch(h)
				if a.chat != nil {
					a.chat.OpenNavigationSearch(h)
				}
			case strings.HasPrefix(key, "deep:"):
				a.rememberSearch(q)
				a.sidebarQuery = ""
				if a.chat != nil {
					a.chat.OpenNavigationSearch(q)
				}
			case strings.HasPrefix(key, "match:"):
				targetID := strings.TrimPrefix(key, "match:")
				for _, item := range matches {
					if item.ID == targetID && a.openSidebarSuggestion(item) {
						if item.KeepOpen {
							cb.SetOpen(true)
							in.Focus()
							return
						}
						a.rememberSearch(q)
						a.sidebarQuery = ""
						return
					}
				}
				// Enter can refer to the previous frame's results during a roster refresh.
				cb.SetOpen(true)
			}
		} else if in.Submitted() && q != "" {
			cb.SetOpen(false)
			a.rememberSearch(q)
			for _, item := range matches {
				if a.openSidebarSuggestion(item) {
					if item.KeepOpen {
						cb.SetOpen(true)
						in.Focus()
						return
					}
					a.sidebarQuery = ""
					return
				}
			}
			if a.chat != nil {
				a.sidebarQuery = ""
				a.chat.OpenNavigationSearch(q)
			}
		}
	})
}

func (a *App) openSidebarSuggestion(item chat.NavigationSearchItem) bool {
	if item.Disabled || item.Run == nil {
		return false
	}
	if item.KeepOpen {
		item.Run()
		return true
	}
	a.fileSearch.openGeneration++
	a.sidebarReveal = item.ID
	switch {
	case strings.HasPrefix(item.ID, "session:"):
		a.sessionsCollapsed = false
		if item.SessionID != "" {
			a.sidebarReveal = "session:" + item.SessionID
		}
		if item.Pinned {
			a.pinnedCollapsed = false
		}
		a.revealSidebarSessionStatus(item.Archived, item.Pinned)
	case strings.HasPrefix(item.ID, "group:"):
		a.groupsCollapsed = false
	}
	item.Run()
	return true
}
