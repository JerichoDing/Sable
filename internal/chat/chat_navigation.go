package chat

import (
	"encoding/base64"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"sable/internal/business"
	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/theme"
	"sable/internal/whale"
)

var iconNavigationSearch = icons.Search

// NavigationActions belongs to the shell's brand row. It also stays available
// on the rail; callers own routing, while Chat owns session/search state.
func (ch *Chat) NavigationActions(c *ui.Context) {
	ch.pal = theme.PaletteFor(c.Theme())
	if ch.navigationAction(c, "navigation-search", "搜索会话", iconNavigationSearch, false).Clicked() {
		ch.OpenNavigationSearch("")
	}
	newLabel := "新会话"
	if ch.team != nil {
		newLabel = "新普通会话"
	}
	if ch.navigationAction(c, "navigation-new", newLabel, iconChatPlus, ch.manager == nil && (ch.compacting || ch.streaming())).Clicked() {
		ch.NewIndependentSession()
		if ch.OnNavigate != nil {
			ch.OnNavigate()
		}
	}
}

// NavigationRailActions renders the same search / new-session actions as
// borderless rail icon buttons, matching every other control on the rail.
func (ch *Chat) NavigationRailActions(c *ui.Context) {
	ch.pal = theme.PaletteFor(c.Theme())
	components.IconButton(c, components.IconButtonOptions{
		Key: "navigation-search", Icon: iconNavigationSearch, Label: "搜索会话",
		Size: theme.SidebarRailRow, IconSize: theme.IconNav,
		OnClick: func() { ch.OpenNavigationSearch("") },
	})
	newLabel := "新会话"
	if ch.team != nil {
		newLabel = "新普通会话"
	}
	components.IconButton(c, components.IconButtonOptions{
		Key: "navigation-new", Icon: iconChatPlus, Label: newLabel,
		Size: theme.SidebarRailRow, IconSize: theme.IconNav,
		Disabled: ch.manager == nil && (ch.compacting || ch.streaming()),
		OnClick: func() {
			ch.NewIndependentSession()
			if ch.OnNavigate != nil {
				ch.OnNavigate()
			}
		},
	})
}

func (ch *Chat) navigationAction(c *ui.Context, key, label string, icon *ui.SVG, disabled bool) ui.Element {
	return ch.iconActionOn(c, key, label, icon, false, disabled, ch.pal.Bg)
}

// OpenNavigationSearch opens the full-text session history search dialog.
func (ch *Chat) OpenNavigationSearch(initialQuery string) {
	if ch.OnNavigationSearchIntent != nil {
		ch.OnNavigationSearchIntent()
	}
	ch.navigationQuery = initialQuery
	ch.historySearch.category = 0
	ch.historySearch.archive = "all"
	ch.historySearch.allProjects = ch.team == nil
	ch.historySearch.cursor, ch.historySearch.chosen, ch.historySearch.reveal, ch.historySearch.cursorKey = 0, nil, false, ""
	ch.historySearch.pointerKnown = false
	ch.navigationSearchOpen = true
	if ch.manager != nil {
		ch.searchHistory(false)
	}
}

// SidebarOverlays mounts Chat-owned dialogs (history search, archived sessions,
// background tasks) when the shell renders its own mygo-music sidebar scroll.
func (ch *Chat) SidebarOverlays(c *ui.Context) {
	ch.pal = theme.PaletteFor(c.Theme())
	ch.NavigationSearch(c)
	ch.sidebarDialogs(c)
}

// SidebarSessions renders compact mygo-music 36-DIP session rows inside the
// unified sidebar scroll container.
func (ch *Chat) SidebarSessions(c *ui.Context, revealID string) {
	ch.SidebarFilteredSessions(c, revealID, "active")
}

func (ch *Chat) SidebarFilteredSessions(c *ui.Context, revealID, filter string) {
	sessions := slices.Clone(ch.sessions)
	if filter == "archived" {
		sessions = slices.Clone(ch.archivedSessions)
	}
	if filter == "all" {
		sessions = append(sessions, ch.archivedSessions...)
		slices.SortStableFunc(sessions, func(a, b sessionMeta) int { return b.modified.Compare(a.modified) })
	}
	count := 0
	for _, s := range sessions {
		if !s.pinned {
			count++
		}
	}
	if count == 0 && ch.directoryError == "" {
		label := "暂无活跃会话"
		if filter == "archived" {
			label = "暂无已归档会话"
		} else if filter == "all" {
			label = "暂无会话"
		}
		if ch.manager != nil && ch.manager.refreshing[ch.projectRoot] > 0 {
			label = "正在读取会话…"
		}
		ui.Text(c, label).FontSize(theme.FontCaption).TextColor(theme.PaletteFor(c.Theme()).Muted).PaddingX(theme.Space2)
	}
	ch.sidebarSessions(c, revealID, sessions, "sidebar", false)
}

func (ch *Chat) sidebarSessions(c *ui.Context, revealID string, sessions []sessionMeta, origin string, pinnedOnly bool) {
	ch.pal = theme.PaletteFor(c.Theme())
	disabled := ch.manager == nil && (ch.streaming() || ch.compacting)
	preview := strings.HasPrefix(origin, "project-page") || ch.manager != nil && ch.manager.sidebarPreview
	for _, raw := range sessions {
		s := ch.navigationSessionMeta(raw)
		if ch.SidebarActive != nil && !ch.SidebarActive() {
			s.current = false
		}
		if (pinnedOnly && s.archived) || s.pinned != pinnedOnly {
			continue
		}
		title := sessionTitle(s)
		tip := title + " · 右键管理会话"
		surface := ui.Row(c.Key("sidebar-session-row-" + s.id)).FillWidth().AlignItems(ui.Center)
		surface.Children(func() {
			height := theme.ControlHeightPill
			if preview {
				height = theme.SessionRowHeight
			}
			row := ui.ButtonBase(c.Key("sidebar-sess-" + s.id)).Grow(1).Basis(0).MinWidth(0).Height(height).
				PaddingX(theme.Space2).Gap(theme.SidebarNavPadX).Radius(theme.RadiusInput).AlignItems(ui.Center).Justify(ui.Start).
				FocusRing(false).Label("会话 " + title).Tooltip(tip).Checked(s.current).Disabled(disabled)
			if revealID == s.id {
				row.ScrollIntoView()
			}
			if row.FocusVisible() {
				row.Border(theme.BorderHairline, ch.pal.FocusRing)
			}
			row.Children(func() {
				if !strings.HasPrefix(origin, "project-") || strings.HasPrefix(origin, "project-page") {
					ui.Box(c).Size(theme.SidebarBotAvatar, theme.SidebarBotAvatar).Shrink(0).Children(func() {
						whale.View(c, whale.Options{
							Size: theme.SidebarBotAvatar, Look: ch.sessionAvatarLook(s), State: ch.navigationAvatarState(s),
							Motion: ch.characterMotion, Live: true, Pet: !disabled, ID: ch.navigationAvatarID(s),
						})
					})
				} else {
					ui.Icon(c, icons.Side).Size(theme.IconSmall, theme.IconSmall).TextColor(ch.pal.Muted).Shrink(0)
				}
				weight := theme.WeightRegular
				if s.current {
					weight = theme.WeightMedium
				}
				ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
					ui.Text(c, title).FontSize(theme.FontSecondary).FontWeight(weight).TextColor(ch.pal.Text).
						FillWidth().MinWidth(0).SingleLine().Ellipsis("…").Label("session-name-" + s.id)
					if preview {
						text := sessionPreview(s.lastMessage)
						if text == "" {
							text = "暂无消息"
							if ch.manager != nil && ch.manager.refreshing[sessionActionRoot(ch, s)] > 0 {
								text = "正在读取…"
							}
						}
						ui.Text(c, text).FontSize(theme.FontCaption).TextColor(ch.pal.Muted).FillWidth().MinWidth(0).SingleLine().Ellipsis("…").Label("会话摘要 " + title + " " + text)
					}
				})
				if s.archived {
					ui.Text(c, "已归档").FontSize(theme.FontCaption).TextColor(ch.pal.Muted).Shrink(0)
				}
				if s.waiting {
					ui.Box(c).Size(theme.PulseDotSize, theme.PulseDotSize).Radius(theme.RadiusPill).Shrink(0).Background(ch.pal.Warning)
				} else if s.running {
					ui.Box(c).Size(theme.PulseDotSize, theme.PulseDotSize).Radius(theme.RadiusPill).Shrink(0).Background(ch.pal.Accent)
				} else if s.unread && s.outcome == "failed" {
					ui.Box(c).Size(theme.PulseDotSize, theme.PulseDotSize).Radius(theme.RadiusPill).Shrink(0).Background(ch.pal.Danger)
				}
			})
			if !s.teamSession {
				row.ContextMenu(func(m *ui.Menu) {
					if ch.manager != nil {
						if !s.archived {
							pinLabel := "置顶会话"
							if s.pinned {
								pinLabel = "取消置顶"
							}
							if m.Item(pinLabel).Disabled(ch.manager.archiving[s.id]).Chosen() {
								ch.manager.pinSession(ch, sessionActionRoot(ch, s), s.id, !s.pinned, nil)
							}
						}
						if m.Item("重命名会话").Disabled(ch.manager.archiving[s.id]).Chosen() {
							ch.beginSessionAction(s, origin+"-context", "rename")
						}
						label := "归档（隐藏）会话"
						if s.archived {
							label = "恢复会话"
						}
						if m.Item(label).Disabled(ch.manager.archiving[s.id]).Chosen() {
							ch.beginSessionAction(s, origin+"-context", map[bool]string{true: "restore", false: "archive"}[s.archived])
						}
					}
					if m.Item("删除会话").Disabled(disabled || s.running).Chosen() {
						ch.beginSessionAction(s, origin+"-context", "delete")
					}
				})
			}
			ch.sessionActionPopover(c, row, s, origin+"-context", disabled)
			if row.Clicked() {
				if s.archived && ch.manager != nil && !s.teamSession {
					target := ch.manager.OpenConversation(sessionActionRoot(ch, s), s.id)
					if target == nil {
						ch.SetStatusError(fmt.Errorf("会话项目不匹配"))
						return
					}
					if ch.manager.OnSelect != nil {
						ch.manager.OnSelect(ch, target)
					}
					if ch.OnNavigate != nil {
						ch.OnNavigate()
					}
				} else {
					ch.openNavigationSession(s)
				}
			}
			if !s.teamSession {
				reveal := surface.Hovered() || row.FocusVisible()
				if ch.manager != nil && !s.archived && (reveal || surface.FocusWithin()) {
					archive := ui.ButtonBase(c.Key("quick-archive-" + s.id)).Width(theme.ControlHeightSegmented).AlignSelf(ui.Stretch).
						Center().Label("归档会话 " + title).Tooltip("归档会话").Disabled(disabled || ch.manager.archiving[s.id])
					reveal = reveal || archive.FocusVisible() || archive.Hovered()
					if reveal {
						archive.Children(func() {
							ui.Icon(c, icons.Archive).Size(theme.IconSmall, theme.IconSmall).TextColor(ch.pal.Muted)
						})
					}
					if archive.Clicked() {
						ch.beginSessionAction(s, origin, "archive")
					}
				}
				action, open := ch.sidebarSessionActions(c, s, origin, disabled, reveal)
				components.StyleActionRow(c, surface, s.current || open, row, action)
			} else {
				components.StyleActionRow(c, surface, s.current, row)
			}
		})
		if ch.RenderSessionChildren != nil {
			ch.RenderSessionChildren(c, s.id)
		}
	}
	if ch.directoryError != "" && ch.manager != nil {
		ui.Text(c, ch.directoryError).FontSize(theme.FontCaption).TextColor(ch.pal.Danger).PaddingX(theme.Space2)
		if textAction(c.Key("retry-inline-sessions"), ch.pal, "重试会话列表", "重新加载会话", false, false, false, true).Clicked() {
			ch.manager.Refresh(ch.projectRoot)
		}
	}
}

// SidebarSessionMatches searches the loaded directory across projects, including
// archived sessions. Full-text and unloaded results remain in the history search.
func (ch *Chat) SidebarSessionMatches(query string) []NavigationSearchItem {
	rows := make(map[string]sessionMeta)
	add := func(s sessionMeta) {
		if s.teamSession {
			return
		}
		if s.projectRoot == "" {
			s.projectRoot = ch.projectRoot
		}
		s.historyResult = ch.manager != nil
		rows[s.projectRoot+"\x00"+s.id] = ch.navigationSessionMeta(s)
	}
	if ch.manager != nil {
		for _, entries := range ch.manager.directory {
			for _, s := range entries {
				add(s)
			}
		}
		seenRoots := make(map[string]bool)
		for _, target := range ch.manager.views {
			if target.team == nil && !seenRoots[target.projectRoot] {
				seenRoots[target.projectRoot] = true
				for _, s := range target.sessions {
					add(s)
				}
				for _, s := range target.archivedSessions {
					add(s)
				}
			}
		}
	}
	for _, s := range ch.sessions {
		add(s)
	}
	for _, s := range ch.archivedSessions {
		add(s)
	}
	sessions := make([]sessionMeta, 0, len(rows))
	for _, s := range rows {
		sessions = append(sessions, s)
	}
	slices.SortFunc(sessions, func(a, b sessionMeta) int {
		if n := b.modified.Compare(a.modified); n != 0 {
			return n
		}
		if n := strings.Compare(a.projectRoot, b.projectRoot); n != 0 {
			return n
		}
		return strings.Compare(a.id, b.id)
	})
	matches := matchingSessions(sessions, query)
	out := make([]NavigationSearchItem, 0, len(matches))
	for _, raw := range matches {
		s := ch.navigationSessionMeta(raw)
		meta := s
		title := sessionTitle(s)
		out = append(out, NavigationSearchItem{
			ID:        "session:" + base64.RawURLEncoding.EncodeToString([]byte(s.projectRoot+"\x00"+s.id)),
			SessionID: s.id, ProjectRoot: s.projectRoot, Archived: s.archived, Pinned: s.pinned,
			Section:  "对话",
			Title:    title,
			Subtitle: sessionSearchSubtitle(s),
			Icon:     icons.Side,
			Run:      func() { ch.openNavigationSession(meta) },
		})
	}
	return out
}

func sessionSearchSubtitle(s sessionMeta) string {
	group := sessionGroup(s)
	subtitle := "独立对话"
	if group != "" {
		subtitle = filepath.Base(group)
		if subtitle == "." || subtitle == string(filepath.Separator) {
			subtitle = group
		}
	}
	if preview := strings.Join(strings.Fields(s.firstMessage), " "); preview != "" {
		subtitle += " · " + preview
	}
	if s.archived {
		subtitle = "已归档 · " + subtitle
	}
	return subtitle
}

// Navigation uses real sessions, not synthetic team members. The shell owns
// the fixed assistant tile; this independent list keeps the footer pinned.
func (ch *Chat) Navigation(c *ui.Context) {
	ch.pal = theme.PaletteFor(c.Theme())
	ch.navigationSessions(c, &ch.navigationList, ch.sessions, false)
	ch.NavigationSearch(c)
	ch.sidebarDialogs(c)
}

func (ch *Chat) NavigationRail(c *ui.Context) {
	ch.pal = theme.PaletteFor(c.Theme())
	ch.navigationSessions(c, &ch.navigationRailList, ch.sessions, true)
	ch.NavigationSearch(c)
	ch.sidebarDialogs(c)
}

func (ch *Chat) navigationSessions(c *ui.Context, list *ui.ListState, sessions []sessionMeta, rail bool) {
	// Snapshot shared by Count, Key and row construction during this frame.
	list.Key = func(i int) any { return sessions[i].id }
	ui.Column(c).Fill().MinHeight(0).Children(func() {
		gap := theme.SidebarListGap
		if rail {
			gap = theme.Space1
		}
		ui.List(c, list, len(sessions), func(i int) {
			ch.navigationSessionRow(c, sessions[i], rail)
		}).Scrollbars(false).Grow(1).MinHeight(0).FillWidth().Gap(gap)
		if ch.directoryError != "" && ch.manager != nil && !rail {
			ui.Text(c, ch.directoryError).FontSize(theme.FontSecondary).TextColor(ch.pal.Danger)
			if textAction(c.Key("retry-nav-sessions"), ch.pal, "重试会话列表", "重新加载会话", false, false, false, true).Clicked() {
				ch.manager.Refresh(ch.projectRoot)
			}
		}
	})
}

func sessionTitle(s sessionMeta) string {
	return orDefault(s.name, orDefault(s.firstMessage, "（无消息）"))
}

// Sidebar avatars use the same observed run state as the row's status text.
// A pending question takes priority over an active run; a read failure is not
// inferred from a past outcome once the user has already acknowledged it.
func sessionAvatarState(s sessionMeta) whale.State {
	if s.waiting {
		return whale.Alert
	}
	if s.unresolved {
		return whale.Waiting
	}
	if s.running {
		return whale.Working
	}
	if s.unread && s.outcome == "failed" {
		return whale.Alert
	}
	return whale.Idle
}

// An open session has more precise activity than the persisted directory:
// use its live phase only for the matching project and session identity.
func (ch *Chat) navigationAvatarState(s sessionMeta) whale.State {
	if ch.manager != nil {
		root := s.projectRoot
		if root == "" {
			root = ch.projectRoot
		}
		if target := ch.manager.views[s.id]; target != nil && (target.team == nil || s.teamSession) && target.projectRoot == root {
			if target.AwaitingUser() {
				return whale.Alert
			}
			if state, live := target.LiveAvatarActivity(); live {
				return state
			}
		}
	}
	return sessionAvatarState(s)
}

func (ch *Chat) navigationAvatarID(s sessionMeta) string {
	if s.teamSession && ch.manager != nil {
		if target := ch.manager.views[s.id]; target != nil && target.team != nil && target.projectRoot == s.projectRoot {
			return target.team.binding.Team + "\x00" + target.team.binding.Bot
		}
	}
	return s.projectRoot + "\x00" + s.id
}

// Search results are snapshots from the history service. Merge the matching
// open session's current state so status text and available actions stay in
// step with its avatar after the search response has arrived.
func (ch *Chat) navigationSessionMeta(s sessionMeta) sessionMeta {
	if ch.manager == nil || !s.historyResult {
		return s
	}
	root := s.projectRoot
	if root == "" {
		root = ch.projectRoot
	}
	if target := ch.manager.views[s.id]; target != nil && target.team == nil && target.projectRoot == root {
		s.running, s.waiting, s.unread, s.outcome = target.runActive, target.AwaitingUser(), target.unread, target.lastOutcome
	}
	s.current = ch.team == nil && ch.projectRoot == root && ch.currentSessionID() == s.id
	return s
}

func (ch *Chat) sessionRow(c *ui.Context, s sessionMeta) { ch.navigationSessionRow(c, s, false) }

// Row states: transparent default, Hover, Press fill, native focus ring;
// selected=Press+check+Checked; streaming/compaction=real Disabled. Deletion
// lives in the native context menu (secondary click / Shift+F10), so the entire
// 54-DIP row remains a single selection target with no permanent trash column.
func (ch *Chat) navigationSessionRow(c *ui.Context, s sessionMeta, rail bool) {
	ch.navigationSessionSearchRow(c, s, rail, nil, nil)
}

func (ch *Chat) navigationSessionSearchRow(c *ui.Context, s sessionMeta, rail bool, search *ui.Element, observe func(ui.Element) bool) {
	s = ch.navigationSessionMeta(s)
	title := sessionTitle(s)
	tip := title + " · 右键管理会话"
	if s.teamSession {
		tip = title
	}
	preview := strings.Join(strings.Fields(s.firstMessage), " ")
	if s.historyResult && !s.teamSession {
		preview = sessionSearchSubtitle(s)
	} else if s.archived {
		preview = "已归档 · " + preview
	}
	if preview == "" {
		preview = "暂无消息"
	}
	if s.waiting {
		preview = "等待你的处理 · " + preview
	} else if s.unresolved {
		preview = "结果待确认 · " + preview
	} else if s.running {
		preview = "运行中 · " + preview
	} else if s.unread {
		preview = map[bool]string{true: "执行失败 · ", false: "任务已结束 · "}[s.outcome == "failed"] + preview
	}
	disabled := ch.manager == nil && (ch.streaming() || ch.compacting)
	ui.Row(c.Key("sess-" + s.id)).FillWidth().Justify(ui.Center).Children(func() {
		row := ui.ButtonBase(c.Key("session-select")).FillWidth().MinWidth(0).Height(theme.SessionRowHeight).
			Padding(theme.Space2).Gap(theme.Space2).Radius(theme.RadiusCard).AlignItems(ui.Center).
			Label("会话 " + title).Description(preview).Tooltip(tip).Checked(s.current).Disabled(disabled)
		gliding := false
		if s.searchKey != "" {
			s.highlighted = ch.historySearch.hoverResult(c, row, s.searchKey, s.searchIndex)
			row.Selected(s.highlighted)
			if s.highlighted && search != nil {
				search.ActiveDescendant(row)
				if observe != nil {
					gliding = observe(row)
				}
			}
		}
		avatar := theme.SessionAvatarSize
		if rail {
			// 轨上只显示头像方格（标题在 tooltip/无障碍标签里），与其他轨按钮同尺寸同圆角。
			avatar = theme.SidebarRailAvatar
			row.Size(theme.SidebarRailRow, theme.SidebarRailRow).MinWidth(theme.SidebarRailRow).Padding(0).Gap(0).Radius(theme.RadiusControl).Justify(ui.Center).Shrink(0)
		}
		bg := ui.Transparent
		if !disabled && row.Hovered() && s.searchKey == "" {
			bg = ch.pal.Hover
		}
		row.Background(components.ColorFade(c, row, "bg", bg))
		if (s.current && s.searchKey == "") || (s.highlighted && !gliding) || (!disabled && row.Pressed()) {
			row.Background(ch.pal.Press)
		}
		row.Children(func() {
			ui.Box(c).Size(avatar, avatar).Shrink(0).Children(func() {
				whale.View(c, whale.Options{Size: avatar, Look: ch.sessionAvatarLook(s), State: ch.navigationAvatarState(s), Motion: ch.characterMotion,
					Live: true, Pet: !disabled, ID: ch.navigationAvatarID(s)})
				if s.current {
					ui.Box(c).Absolute().Right(0).Bottom(0).Size(theme.IconSmall, theme.IconSmall).
						Radius(theme.RadiusPill).Background(ch.pal.Sidebar).Center().Children(func() {
						ui.Icon(c, iconChatCheck).Size(theme.IconSmall, theme.IconSmall).TextColor(ch.pal.Text)
					})
				}
			})
			if rail {
				return
			}
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
				weight := theme.WeightRegular
				if s.current {
					weight = theme.WeightLabel
				}
				query := ""
				if s.searchKey != "" {
					query = ch.navigationQuery
				}
				ch.searchTitle(c, title, query, weight).MinWidth(0).Label("session-name-" + s.id)
				ui.Text(c, preview).FontSize(theme.FontSecondary).TextColor(ch.pal.Muted).SingleLine().MinWidth(0).Ellipsis("…")
			})
		})
		if !s.teamSession {
			row.ContextMenu(func(m *ui.Menu) {
				if ch.manager != nil {
					if !s.archived {
						pinLabel := "置顶会话"
						if s.pinned {
							pinLabel = "取消置顶"
						}
						if m.Item(pinLabel).Disabled(ch.manager.archiving[s.id]).Chosen() {
							ch.manager.pinSession(ch, sessionActionRoot(ch, s), s.id, !s.pinned, nil)
						}
					}
					if m.Item("重命名会话").Disabled(ch.manager.archiving[s.id]).Chosen() {
						ch.beginSessionAction(s, "navigation", "rename")
					}
					label := "归档（隐藏）会话"
					if s.archived {
						label = "恢复会话"
					}
					if m.Item(label).Disabled(ch.manager.archiving[s.id]).Chosen() {
						ch.beginSessionAction(s, "navigation", map[bool]string{true: "restore", false: "archive"}[s.archived])
					}
				}
				if m.Item("删除会话").Disabled(disabled || s.running).Chosen() {
					ch.beginSessionAction(s, "navigation", "delete")
				}
			})
		}
		ch.sessionActionPopover(c, row, s, "navigation", disabled)
		if row.Clicked() {
			ch.openNavigationSession(s)
		}
	})
}

// Shared by pointer and keyboard selection so both preserve the same live
// session, project routing and draft behavior.
func (ch *Chat) openNavigationSession(s sessionMeta) {
	if ch.team != nil && s.scopedResult {
		ch.openScopedHistory(s)
		return
	}
	if s.teamSession {
		var target *Chat
		if ch.manager != nil {
			target = ch.manager.views[s.id]
		}
		if target == nil || target.team == nil || target.projectRoot != s.projectRoot {
			ch.backgroundOpen = false
			ch.setErr(fmt.Errorf("该 Bot 后台会话已关闭，请从团队入口重新打开。"))
			return
		}
		if ch.manager.OnSelect != nil {
			ch.manager.OnSelect(ch, target)
		}
	} else if ch.manager != nil && s.projectRoot != "" {
		target := ch.manager.OpenConversation(s.projectRoot, s.id)
		if target == nil {
			ch.SetStatusError(fmt.Errorf("会话项目不匹配"))
			return
		}
		if ch.OnNavigationSessionReveal != nil {
			ch.OnNavigationSessionReveal(s.archived, s.pinned)
		}
		if ch.manager.OnSelect != nil {
			ch.manager.OnSelect(ch, target)
		}
	} else {
		if ch.OnNavigationSessionReveal != nil {
			ch.OnNavigationSessionReveal(s.archived, s.pinned)
		}
		ch.openSession(s.id)
	}
	if ch.OnNavigate != nil {
		ch.OnNavigate()
	}
	ch.closeNavigationSearch()
	ch.archiveOpen, ch.backgroundOpen = false, false
}

func (ch *Chat) archivePrimaryRoot() string {
	if ch.WorkspaceRoot != nil {
		if w := strings.TrimSpace(ch.WorkspaceRoot()); w != "" {
			return filepath.Clean(w)
		}
	}
	if strings.TrimSpace(ch.projectRoot) != "" {
		return filepath.Clean(ch.projectRoot)
	}
	return ch.projectRoot
}

func (ch *Chat) reloadArchivedSessions() {
	if ch.manager != nil {
		ch.manager.RefreshAll(ch.archivePrimaryRoot())
		return
	}
	ch.loadingSessions = true
	go ch.refreshSessions()
}

func (ch *Chat) archivedSessionRows() ([]sessionMeta, bool) {
	if ch.manager != nil {
		rows, loading := ch.manager.archivedRowsFor(ch.archivePrimaryRoot())
		currentID := ch.currentSessionID()
		for i := range rows {
			rows[i].current = rows[i].id == currentID
		}
		return rows, loading
	}
	return ch.archivedSessions, ch.loadingSessions
}

// OpenArchivedSessions keeps the current chat and its draft while browsing.
func (ch *Chat) OpenArchivedSessions() {
	ch.archiveOpen, ch.archiveError = true, ""
	ch.reloadArchivedSessions()
}

func (ch *Chat) OpenBackgroundTasks() { ch.backgroundOpen = true }

func (ch *Chat) sidebarDialogs(c *ui.Context) {
	if ch.archiveOpen {
		ch.dialog(c, "archived-sessions", &ch.archiveOpen, theme.SidebarSearchWidth, func() {
			rows, loading := ch.archivedSessionRows()
			var teamItems []ArchivedTeamItem
			if ch.ExtraArchivedItems != nil {
				teamItems = ch.ExtraArchivedItems()
			}
			ui.Row(c).FillWidth().Padding(0, theme.ComposerActionSize+theme.Space1, 0, 0).AlignItems(ui.Center).Gap(theme.Space1).Children(func() {
				ui.Text(c, "已归档的对话").FontSize(theme.FontTitle).FontWeight(theme.WeightLabel).TextColor(ch.pal.Text).Grow(1)
				if loading && (len(rows) > 0 || len(teamItems) > 0) {
					ui.Text(c, "正在同步…").FontSize(theme.FontCaption).TextColor(ch.pal.Muted)
				}
				if ch.iconAction(c, "refresh-archive", "刷新已归档对话", icons.Refresh, false, loading).Clicked() {
					ch.reloadArchivedSessions()
				}
			})
			if ch.directoryError != "" {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(theme.Space2).Children(func() {
					ui.Text(c, ch.directoryError).FontSize(theme.FontSecondary).TextColor(ch.pal.Danger).Wrap().Grow(1)
					if textAction(c.Key("retry-archive-sessions"), ch.pal, "重新加载", "重新加载", false, false, false, false).Clicked() {
						ch.reloadArchivedSessions()
					}
				})
			}
			if ch.archiveError != "" {
				ui.Text(c, ch.archiveError).FontSize(theme.FontSecondary).TextColor(ch.pal.Danger).Wrap()
			}
			if len(rows) == 0 && len(teamItems) == 0 {
				if ch.directoryError == "" {
					label := "暂无已归档的对话"
					if ch.manager != nil {
						if ch.manager.Client() == nil {
							label = "等待连接会话服务…"
						} else if loading {
							label = "正在读取已归档的对话…"
						}
					} else if ch.loadingSessions {
						label = "正在读取已归档的对话…"
					}
					ui.Column(c).FillWidth().PaddingY(theme.Space5).AlignItems(ui.Center).Gap(theme.Space2).Children(func() {
						ui.Icon(c, icons.Archive).Size(theme.SidebarSearchEmptyIcon, theme.SidebarSearchEmptyIcon).TextColor(ch.pal.Muted)
						ui.Text(c, label).FontSize(theme.FontSecondary).TextColor(ch.pal.Muted)
					})
				}
				return
			}
			_, height := c.Size()
			if len(rows) > 0 {
				ch.archiveList.Key = func(i int) any { return rows[i].id }
				rowPitch := theme.SessionRowHeight + theme.SidebarListGap
				listH := min(max(float32(len(rows))*rowPitch, theme.SessionRowHeight+theme.Space2), theme.SidebarSearchHeight, height/2)
				ui.List(c, &ch.archiveList, len(rows), func(i int) {
					s := rows[i]
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(theme.Space2).Children(func() {
						ui.Box(c).Grow(1).Basis(0).MinWidth(0).Children(func() { ch.sessionRow(c, s) })
						if ch.manager != nil && ch.compactAction(c, "restore-"+s.id, "恢复会话 "+sessionTitle(s), "恢复", ch.manager.archiving[s.id]).Clicked() {
							ch.manager.archiveSession(ch, s.projectRoot, s.id, false, nil)
						}
					})
				}).Scrollbars(false).Gap(theme.SidebarListGap).FillWidth().Height(listH)
			}
			if len(teamItems) > 0 {
				ui.Column(c).FillWidth().Gap(theme.Space1).Children(func() {
					ui.Text(c, "已隐藏的团队成员与群聊").FontSize(theme.FontCaption).FontWeight(theme.WeightLabel).TextColor(ch.pal.Muted)
					ui.Scroll(c.Key("archived-team-items")).Scrollbars(false).FillWidth().MaxHeight(theme.SidebarSearchHeight / 2).Gap(theme.Space1).Children(func() {
						for _, item := range teamItems {
							item := item
							ui.Row(c.Key("arch-team-" + item.ID)).FillWidth().AlignItems(ui.Center).Gap(theme.Space2).Children(func() {
								row := ui.ButtonBase(c.Key("arch-team-open-"+item.ID)).Grow(1).Basis(0).MinWidth(0).
									MinHeight(theme.ControlHeightRow).Padding(theme.Space1, theme.Space2).Radius(theme.RadiusInput).
									AlignItems(ui.Center).Justify(ui.Start).Label(item.Title)
								bg := ui.Transparent
								if row.Hovered() {
									bg = ch.pal.Hover
								}
								if row.Pressed() {
									bg = ch.pal.Press
								}
								row.Background(components.ColorFade(c, row, "arch-team-bg", bg)).Children(func() {
									ui.Column(c).Grow(1).MinWidth(0).Gap(theme.SpaceHalf).Children(func() {
										ui.Text(c, item.Title).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(ch.pal.Text).SingleLine().Ellipsis("…").Tooltip(item.Title)
										if item.Subtitle != "" {
											ui.Text(c, item.Subtitle).FontSize(theme.FontCaption).TextColor(ch.pal.Muted).SingleLine().Ellipsis("…").Tooltip(item.Subtitle)
										}
									})
								})
								if row.Clicked() && item.Open != nil {
									ch.archiveOpen = false
									item.Open()
								}
								if item.Restore != nil && ch.compactAction(c, "restore-team-"+item.ID, "恢复 "+item.Title, "恢复", false).Clicked() {
									item.Restore()
								}
							})
						}
					})
				})
			}
		})
	}
	ch.backgroundDialog(c)
}

func (ch *Chat) sidebarDialogHeading(c *ui.Context, title string) {
	ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
		ui.Text(c, title).FontSize(theme.FontTitle).TextColor(ch.pal.Text).Grow(1)
	})
}

func (ch *Chat) backgroundDialog(c *ui.Context) {
	if !ch.backgroundOpen {
		return
	}
	ch.dialog(c, "background-sessions", &ch.backgroundOpen, theme.SidebarSearchWidth, func() {
		ch.sidebarDialogHeading(c, "后台任务")
		var rows []sessionMeta
		if ch.manager != nil {
			rows = ch.manager.backgroundRows()
		}
		if len(rows) == 0 {
			ui.Text(c, "没有待处理的后台任务").TextColor(ch.pal.Muted)
			return
		}
		_, height := c.Size()
		ui.Box(c).FillWidth().Height(min(theme.SidebarSearchHeight, height/2)).Children(func() {
			ch.navigationSessions(c, &ch.backgroundList, rows, false)
		})
	})
}

func matchingSessions(sessions []sessionMeta, query string) []sessionMeta {
	if strings.TrimSpace(query) == "" {
		return sessions
	}
	index := business.SearchCoordinator[sessionMeta]{Index: business.NewDirectoryIndex(query)}
	for _, session := range sessions {
		index.Add("对话", sessionTitle(session), session, session.firstMessage)
	}
	return index.Results(0)
}

// Search uses a separate list state, retains the current draft and selection,
// and closes with Escape/backdrop or selection.
func (ch *Chat) NavigationSearch(c *ui.Context) {
	if !ch.navigationSearchOpen {
		if ch.historySearch.visible {
			h := &ch.historySearch
			h.visible, h.pending, h.loading = false, false, false
			h.chosen, h.preview = nil, nil
			h.invalidate()
		}
		return
	}
	ch.historySearch.visible = true
	if ch.historySearch.chosen != nil {
		choice := *ch.historySearch.chosen
		ch.historySearch.chosen = nil
		ch.chooseNavigationSearchResult(choice)
		if !ch.navigationSearchOpen {
			return
		}
	}
	ch.dialog(c, "navigation-search-dialog", &ch.navigationSearchOpen, theme.SidebarSearchWidth, func() {
		if ch.manager != nil {
			ch.historySearchView(c)
			return
		}
		search, cleared := ch.navigationSearchInput(c, "navigation-query")
		if search.Changed() && !cleared {
			ch.historySearch.cursor, ch.historySearch.reveal, ch.historySearch.cursorKey = 0, false, ""
			ch.navigationSearchList = ui.ListState{}
		}
		ch.navigationSearchResultsView(c, search, ch.navigationSearchResults(ch.navigationQuery))
	})
}
