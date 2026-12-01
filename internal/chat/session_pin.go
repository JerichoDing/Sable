package chat

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"sable/internal/protocol"
)

type sessionPinClient interface {
	SetSessionPinned(context.Context, protocol.SetSessionPinnedRequest) error
}

func (m *Manager) pinSession(source *Chat, root, id string, pinned bool, done func(error)) {
	finish := func(err error) {
		if done != nil {
			done(err)
		} else if err != nil {
			source.SetStatusError(err)
		}
	}
	if target := m.views[id]; target != nil && target.team != nil {
		finish(fmt.Errorf("请从团队入口管理 Bot 专属会话"))
		return
	}
	client := m.Client()
	c, ok := client.(sessionPinClient)
	if !ok {
		finish(fmt.Errorf("会话置顶服务未连接"))
		return
	}
	if m.archiving[id] {
		finish(fmt.Errorf("会话正在更新，请稍后重试"))
		return
	}
	m.archiving[id] = true
	m.refreshGeneration[root]++
	m.changed()
	go func() {
		err := c.SetSessionPinned(context.Background(), protocol.SetSessionPinnedRequest{ProjectRoot: root, SessionID: id, Pinned: pinned})
		m.dispatch(func() {
			delete(m.archiving, id)
			if m.Client() != client {
				err = fmt.Errorf("连接已更换，请重新检查置顶状态")
				m.Refresh(root)
				m.refreshOrdinaryHistorySearch()
			}
			if err != nil {
				finish(err)
				m.changed()
				return
			}
			i := slices.IndexFunc(m.directory[root], func(s sessionMeta) bool { return s.id == id })
			if i < 0 {
				m.directory[root] = append(m.directory[root], sessionMeta{id: id, projectRoot: root})
				i = len(m.directory[root]) - 1
			}
			m.directory[root][i].pinned = pinned
			m.updateDirectory(root)
			m.Refresh(root)
			m.refreshOrdinaryHistorySearch()
			finish(nil)
			m.changed()
		})
	}()
}

// Pinned sessions remain visible across known projects, independent of the
// current project's recent-session list.
func (ch *Chat) pinnedSessions() []sessionMeta {
	if ch.manager == nil {
		return nil
	}
	rows := make(map[string]sessionMeta)
	add := func(s sessionMeta) {
		if s.pinned && !s.archived && !s.teamSession {
			s.historyResult = true
			rows[s.projectRoot+"\x00"+s.id] = ch.navigationSessionMeta(s)
		}
	}
	for _, entries := range ch.manager.directory {
		for _, s := range entries {
			add(s)
		}
	}
	for _, target := range ch.manager.views {
		if target.team != nil {
			continue
		}
		for _, s := range target.sessions {
			add(s)
		}
	}
	out := make([]sessionMeta, 0, len(rows))
	for _, s := range rows {
		out = append(out, s)
	}
	slices.SortFunc(out, func(a, b sessionMeta) int {
		if n := b.modified.Compare(a.modified); n != 0 {
			return n
		}
		if n := strings.Compare(a.projectRoot, b.projectRoot); n != 0 {
			return n
		}
		return strings.Compare(a.id, b.id)
	})
	return out
}

func (ch *Chat) HasPinnedSessions() bool { return len(ch.pinnedSessions()) > 0 }

func (ch *Chat) SidebarPinnedSessions(c *ui.Context, revealID string) {
	ch.sidebarSessions(c, revealID, ch.pinnedSessions(), "pinned", true)
}
