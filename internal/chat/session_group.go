package chat

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"sable/internal/protocol"
	"sable/internal/theme"
)

type sessionMoveClient interface {
	MoveSession(context.Context, protocol.MoveSessionRequest) error
}

func sessionGroup(s sessionMeta) string {
	if s.groupRoot != nil {
		return *s.groupRoot
	}
	return s.projectRoot
}

// Group membership is presentation metadata. The original projectRoot remains
// the authoritative SDK working directory and history location.
func (m *Manager) moveSession(source *Chat, s sessionMeta, group string, done func(error)) {
	client := m.Client()
	c, ok := client.(sessionMoveClient)
	if !ok {
		done(errors.New("会话移动服务未连接"))
		return
	}
	if m.archiving[s.id] {
		done(errors.New("会话正在更新，请稍后重试"))
		return
	}
	if target := m.views[s.id]; target != nil && (target.team != nil || target.projectRoot != s.projectRoot) {
		done(errors.New("该会话不能从此处移动"))
		return
	}
	if target := m.views[s.id]; target != nil && target.initialGroupPending {
		done(errors.New("会话正在准备，请稍后重试"))
		return
	}
	m.archiving[s.id] = true
	m.refreshGeneration[s.projectRoot]++
	m.changed()
	go func() {
		err := c.MoveSession(context.Background(), protocol.MoveSessionRequest{ProjectRoot: s.projectRoot, SessionID: s.id, GroupRoot: group})
		m.dispatch(func() {
			delete(m.archiving, s.id)
			if m.Client() != client {
				err = errors.New("连接已更换，请重新检查会话位置")
				m.Refresh(s.projectRoot)
				m.refreshOrdinaryHistorySearch()
			}
			if err == nil {
				if target := m.views[s.id]; target != nil && target.projectRoot == s.projectRoot {
					target.groupRoot = &group
				}
				i := slices.IndexFunc(m.directory[s.projectRoot], func(v sessionMeta) bool { return v.id == s.id })
				if i < 0 {
					m.directory[s.projectRoot] = append(m.directory[s.projectRoot], s)
					i = len(m.directory[s.projectRoot]) - 1
				}
				m.directory[s.projectRoot][i].groupRoot = &group
				m.updateDirectory(s.projectRoot)
				m.Refresh(s.projectRoot)
				m.refreshOrdinaryHistorySearch()
			}
			done(err)
			m.changed()
		})
	}()
}

func (ch *Chat) groupSessions(group, filter string) []sessionMeta {
	rows := map[string]sessionMeta{}
	add := func(s sessionMeta) {
		if s.projectRoot == "" {
			s.projectRoot = ch.projectRoot
		}
		if s.teamSession || sessionGroup(s) != group {
			return
		}
		if filter == "active" && s.archived || filter == "archived" && !s.archived {
			return
		}
		s.historyResult = true
		rows[s.projectRoot+"\x00"+s.id] = ch.navigationSessionMeta(s)
	}
	if ch.manager != nil {
		for _, entries := range ch.manager.directory {
			for _, s := range entries {
				add(s)
			}
		}
		for _, target := range ch.manager.views {
			if target.team == nil {
				for _, s := range append(slices.Clone(target.sessions), target.archivedSessions...) {
					add(s)
				}
			}
		}
	} else {
		for _, s := range append(slices.Clone(ch.sessions), ch.archivedSessions...) {
			add(s)
		}
	}
	out := make([]sessionMeta, 0, len(rows))
	for _, s := range rows {
		out = append(out, s)
	}
	slices.SortStableFunc(out, func(a, b sessionMeta) int {
		if n := b.modified.Compare(a.modified); n != 0 {
			return n
		}
		return strings.Compare(a.id, b.id)
	})
	return out
}

func (ch *Chat) SidebarProjectSessions(c *ui.Context, root, revealID, filter string) {
	ch.SidebarProjectSessionsWithOther(c, root, revealID, filter, false, false)
}

func (ch *Chat) SidebarProjectSessionsWithOther(c *ui.Context, root, revealID, filter string, otherVisible, otherPinned bool) {
	rows := ch.groupSessions(root, filter)
	visible := 0
	for _, row := range rows {
		if !row.pinned {
			visible++
		}
	}
	if visible == 0 && !otherVisible {
		label := "暂无会话"
		if filter == "archived" {
			for _, row := range ch.groupSessions(root, "active") {
				otherPinned = otherPinned || row.pinned
			}
		}
		if len(rows) > 0 || otherPinned {
			label = "会话已置顶"
		}
		ui.Text(c, label).FontSize(theme.FontCaption).TextColor(theme.PaletteFor(c.Theme()).Muted).PaddingX(theme.Space2)
	}
	ch.sidebarSessions(c, revealID, rows, "project-"+root, false)
}

// The project page includes pinned sessions as well as ordinary sessions.
func (ch *Chat) ProjectSessions(c *ui.Context, root string, other bool) {
	ch.pal = theme.PaletteFor(c.Theme())
	rows := ch.groupSessions(root, "active")
	if len(rows) == 0 && !other {
		ui.Text(c, "暂无项目会话").FontSize(theme.FontSecondary).TextColor(theme.PaletteFor(c.Theme()).Muted)
	}
	ch.sidebarSessions(c.Key("project-pinned"), "", rows, "project-page-pinned", true)
	ch.sidebarSessions(c.Key("project-unpinned"), "", rows, "project-page", false)
}

func (ch *Chat) SidebarIndependentSessions(c *ui.Context, revealID, filter string) {
	ch.SidebarProjectSessions(c, "", revealID, filter)
}

func (ch *Chat) ActiveSessionGroup() string {
	if ch.team != nil {
		if ch.team.binding.ProjectConversation {
			if ch.groupRoot != nil {
				return *ch.groupRoot
			}
			return ch.team.binding.ProjectRoot
		}
		return ""
	}
	for _, s := range append(slices.Clone(ch.sessions), ch.archivedSessions...) {
		if s.id == ch.currentSessionID() {
			if s.projectRoot == "" {
				s.projectRoot = ch.projectRoot
			}
			return sessionGroup(s)
		}
	}
	if ch.groupRoot != nil {
		return *ch.groupRoot
	}
	if ch.projectRoot == "" {
		return ""
	}
	return filepath.Clean(ch.projectRoot)
}
