package chat

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	bizcomponents "sable/internal/business/components"
	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/theme"
	"sable/internal/whale"
)

// NavigationSearchItem is supplied by the shell from real application state.
// IDs must be stable and unique within the palette; Run performs the existing
// action on the UI thread and must not synthesize an agent or a session.
type NavigationSearchItem struct {
	ID, Section, Title, Subtitle string
	AvatarID                     string
	Icon                         *ui.SVG
	Look                         *whale.Look
	State                        whale.State
	Disabled                     bool
	KeepOpen                     bool
	Archived, Pinned             bool
	SessionID                    string
	ProjectRoot                  string
	Run                          func()
}

type navigationSearchResult struct {
	key, section string
	session      *sessionMeta
	item         *NavigationSearchItem
}

func (r navigationSearchResult) enabled() bool { return r.item == nil || !r.item.Disabled }

// Local identity/actions remain usable while history is loading. History rows
// enter only when their completed query agrees with the current text.
func (ch *Chat) navigationSearchResults(query string) []navigationSearchResult {
	var actions, commands []navigationSearchResult
	if ch.NavigationSearchItems != nil {
		for _, item := range ch.NavigationSearchItems(query) {
			if item.ID == "" || item.Run == nil {
				continue
			}
			result := navigationSearchResult{key: "action:" + item.ID, section: item.Section, item: &item}
			if item.Section == "操作" {
				commands = append(commands, result)
			} else {
				actions = append(actions, result)
			}
		}
	}
	var sessions []sessionMeta
	h := &ch.historySearch
	if ch.manager == nil && !ch.streaming() && !ch.compacting {
		sessions = matchingSessions(append(slices.Clone(ch.sessions), ch.archivedSessions...), query)
	} else if ch.manager != nil && !h.pending && h.query == query {
		sessions = h.rows
	}
	results := actions
	for _, s := range sessions {
		results = append(results, navigationSearchResult{key: "session:" + s.projectRoot + "\x00" + s.id, section: ch.historyResultSection(), session: &s})
	}
	rows := append(results, commands...)
	category := ch.historySearch.category
	if category == 0 {
		return rows
	}
	return slices.DeleteFunc(rows, func(r navigationSearchResult) bool {
		switch category {
		case 1:
			return r.session == nil && r.section != "对话" && r.section != "会话" && r.section != "群聊"
		case 2:
			return r.section != "项目"
		case 3:
			return r.section != "Bot"
		case 4:
			return r.section != "文件"
		}
		return false
	})
}

// Keep the user's highlighted identity stable when a history response inserts
// rows before it, rather than silently retargeting Enter to another action.
func (h *historyState) syncCursor(rows []navigationSearchResult) {
	if h.cursorKey != "" {
		for i := range rows {
			if rows[i].key == h.cursorKey {
				h.cursor = i
				return
			}
		}
		// A removed or newly disabled result must not retarget Enter.
		h.cursor = -1
		return
	}
	h.cursor, h.cursorKey = -1, ""
	for i := range rows {
		if rows[i].enabled() {
			h.cursor, h.cursorKey = i, rows[i].key
			break
		}
	}
}

// Follow real pointer movement, but do not undo arrow-key navigation merely
// because the pointer remains over a row while the list scrolls or redraws.
func (h *historyState) hoverResult(c *ui.Context, row ui.Element, key string, index int) bool {
	x, y, over := row.PointerPosition()
	if over {
		wx, wy := row.LocalToWindow(x, y)
		if !h.pointerKnown || wx != h.pointerX || wy != h.pointerY {
			h.pointerKnown, h.pointerX, h.pointerY = true, wx, wy
			if h.cursorKey != key {
				h.cursor, h.cursorKey = index, key
				c.Invalidate()
			}
		}
	}
	return h.cursorKey == key
}

// Search owns the editable text while the clear control retains focus. Clearing
// invalidates any in-flight history query before requesting the unfiltered page.
// States: default Surface, clear hover/press feedback, native focus; the clear
// action appears only with committed text and has no selected/disabled state.
func (ch *Chat) navigationSearchInput(c *ui.Context, key string) (ui.Element, bool) {
	var search ui.Element
	cleared := false
	rowBox := ui.Row(c.Key("navigation-search-input")).FillWidth().MinWidth(0).AlignItems(ui.Center).
		Radius(theme.RadiusCard).Background(ch.pal.Field).Border(theme.BorderHairline, ch.pal.Hairline)
	rowBox.Children(func() {
		search = ui.TextInputBase(c.Key(key), &ch.navigationQuery).Grow(1).Basis(0).MinWidth(0).
			Padding(theme.Space3).FontSize(theme.FontBody).TextColor(ch.pal.Text).
			Placeholder("搜索会话、Bot、文件…").Label("会话搜索词").Role(ui.RoleComboBox).Expanded(true).AutoFocus()
		if ch.historySearch.refocus {
			search.Focus()
			ch.historySearch.refocus = false
		}
		components.ProtectIMEEscape(search)
		if search.Composing() {
			search.OnTextKey(nil)
		} else {
			search.OnTextKey(ch.navigationSearchKey)
		}
		if ch.navigationQuery != "" {
			button := ui.ButtonBase(c.Key("navigation-search-clear")).Size(theme.ControlHeightPill, theme.ControlHeightPill).
				Shrink(0).Center().Radius(theme.RadiusInput).Label("清除搜索").Tooltip("清除搜索").KeepFocus()
			bg := ui.Transparent
			if button.Hovered() {
				bg = ch.pal.Hover
			}
			if button.Pressed() {
				bg = ch.pal.Press
			}
			button.Background(components.ColorFade(c, button, "clear-bg", bg))
			button.Children(func() {
				ui.Icon(c, icons.Close).Size(theme.IconSmall, theme.IconSmall).TextColor(ch.pal.Muted)
			})
			if button.Clicked() {
				components.EmitAudio(ch.Sound, components.EventRelease)
				cleared = true
				ch.navigationQuery = ""
				h := &ch.historySearch
				h.invalidate()
				h.chosen, h.cursor, h.cursorKey, h.reveal = nil, 0, "", false
				h.rows, h.next, h.total, h.err = nil, -1, 0, ""
				h.pending, h.loading = false, false
				h.errMore = false
				ch.navigationSearchList = ui.ListState{}
				search.Focus()
				if ch.manager != nil {
					ch.searchHistory(false)
				}
			}
		}
	})
	if search.Focused() {
		rowBox.BorderColor(ch.pal.FocusRing)
	}
	if components.Segmented(c, &ch.historySearch.category, components.SegmentedOptions{Key: "search-categories", Labels: []string{"全部", "会话", "项目", "Bot", "文件"}, AriaLabels: []string{"搜索全部", "筛选会话", "筛选项目", "筛选 Bot", "筛选文件"}, FillWidth: true}) {
		ch.historySearch.cursor, ch.historySearch.cursorKey, ch.historySearch.chosen = -1, "", nil
		ch.navigationSearchList = ui.ListState{}
	}
	return search, cleared
}

// The visible highlight tracks the same flattened index used by the keyboard.
// Each result retains its own stable key as asynchronous history arrives.
func (ch *Chat) searchTitle(c *ui.Context, title, query string, weight int) ui.Element {
	runes, needle := []rune(title), []rune(strings.TrimSpace(query))
	if len(needle) > 0 {
		for i := 0; i+len(needle) <= len(runes); i++ {
			end := i + len(needle)
			if strings.EqualFold(string(runes[i:end]), string(needle)) {
				return ui.RichText(c, ui.Span{Text: string(runes[:i]), Weight: weight}, ui.Span{Text: string(runes[i:end]), Weight: theme.WeightBold, Background: ch.pal.AccentTint, Underline: true}, ui.Span{Text: string(runes[end:]), Weight: weight}).FontSize(theme.FontBody).TextColor(ch.pal.Text).SingleLine().Ellipsis("…")
			}
		}
	}
	return ui.Text(c, title).FontSize(theme.FontBody).FontWeight(weight).TextColor(ch.pal.Text).SingleLine().Ellipsis("…")
}

func (ch *Chat) navigationSearchResultsView(c *ui.Context, search ui.Element, rows []navigationSearchResult) {
	h := &ch.historySearch
	if len(rows) == 0 {
		h.glide.reset()
		_, height := c.Size()
		ui.Box(c).FillWidth().Height(min(theme.SidebarSearchHeight, height/2)).Center().Children(func() {
			if !h.loading && !h.pending && h.err == "" {
				bizcomponents.SearchEmptyState(c, "没有匹配的结果", "试试会话、Bot 或文件名称")
			}
		})
		return
	}
	h.syncCursor(rows)
	h.glide.visible = false
	if h.reveal && h.cursor >= 0 {
		ch.navigationSearchList.ScrollIntoView(h.cursor)
		h.reveal = false
	}
	ch.navigationSearchList.Key = func(i int) any { return rows[i].key }
	_, height := c.Size()
	ui.Box(c).FillWidth().Height(min(theme.SidebarSearchHeight, height/2)).Children(func() {
		ui.List(c, &ch.navigationSearchList, len(rows), func(i int) {
			r := rows[i]
			ui.Column(c.Key("palette-result")).FillWidth().Children(func() {
				if r.section != "" && (i == 0 || rows[i-1].section != r.section) {
					ui.Text(c, r.section).FontSize(theme.FontCaption).TextColor(ch.pal.Muted).Padding(theme.Space2, theme.Space2, theme.Space1, theme.Space2)
				}
				if r.session != nil {
					s := *r.session
					s.highlighted = i == h.cursor
					s.searchKey, s.searchIndex = r.key, i
					ch.navigationSessionSearchRow(c, s, false, &search, func(row ui.Element) bool {
						return h.glide.observe(c, row, r.key)
					})
					return
				}
				item := *r.item
				row := ui.ButtonBase(c.Key("palette-action-" + item.ID)).Label("搜索结果 " + item.Title).Description(item.Subtitle).
					Tooltip(item.Title).FillWidth().MinHeight(theme.SessionRowHeight).Padding(theme.Space2).Gap(theme.Space2).
					Radius(theme.RadiusCard).AlignItems(ui.Center).Disabled(item.Disabled)
				selected := h.cursorKey == r.key
				if !item.Disabled {
					selected = h.hoverResult(c, row, r.key, i)
				}
				gliding := false
				row.Selected(selected)
				if selected {
					search.ActiveDescendant(row)
					gliding = h.glide.observe(c, row, r.key)
				}
				row.Background(ui.Transparent)
				if (selected && !gliding) || row.Pressed() {
					row.Background(ch.pal.Press)
				}
				row.Children(func() {
					if item.Look != nil {
						avatarID := item.AvatarID
						if avatarID == "" {
							avatarID = item.ID
						}
						whale.View(c, whale.Options{Size: theme.SessionAvatarSize, Look: *item.Look, State: item.State, Motion: ch.characterMotion, Live: true, Pet: !item.Disabled, ID: avatarID})
					} else if item.Icon != nil {
						ui.Box(c).Size(theme.SessionAvatarSize, theme.SessionAvatarSize).Shrink(0).Center().Children(func() { ui.Icon(c, item.Icon).Size(theme.IconBody, theme.IconBody).TextColor(ch.pal.Muted) })
					}
					ui.Column(c).Grow(1).MinWidth(0).Gap(theme.SpaceHalf).Children(func() {
						ch.searchTitle(c, item.Title, ch.navigationQuery, theme.WeightRegular)
						if item.Subtitle != "" {
							ui.Text(c, item.Subtitle).FontSize(theme.FontSecondary).TextColor(ch.pal.Muted).SingleLine().Ellipsis("…")
						}
					})
				})
				if row.Clicked() {
					ch.chooseNavigationSearchResult(r)
				}
			})
		}).Scrollbars(false).Grow(1).MinHeight(0).FillWidth().Gap(theme.SidebarListGap).Draw(func(p *ui.Painter, bounds ui.Rect) {
			h.glide.draw(p, bounds, h.cursorKey, ch.pal)
		})
	})
}

func (ch *Chat) closeNavigationSearch() {
	h := &ch.historySearch
	h.visible, h.pending, h.loading, h.chosen, h.refocus = false, false, false, nil, false
	h.glide.reset()
	h.preview = nil
	h.invalidate()
	ch.navigationSearchOpen = false
}

func (ch *Chat) chooseNavigationSearchResult(r navigationSearchResult) {
	// Check the current result, not the snapshot from a previous input frame.
	valid := false
	for _, current := range ch.navigationSearchResults(ch.navigationQuery) {
		if current.key == r.key && current.enabled() {
			r, valid = current, true
			break
		}
	}
	if !valid {
		return
	}
	if ch.OnNavigationSearchIntent != nil {
		ch.OnNavigationSearchIntent()
	}
	if r.session != nil && ch.team != nil {
		ch.openScopedHistory(*r.session)
		return
	}
	if r.item != nil && r.item.KeepOpen && r.item.Run != nil {
		r.item.Run()
		ch.historySearch.refocus = true
		return
	}
	ch.closeNavigationSearch()
	if r.session != nil {
		ch.openNavigationSession(*r.session)
		return
	}
	if r.item != nil && r.item.Run != nil {
		r.item.Run()
	}
}
