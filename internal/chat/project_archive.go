package chat

import (
	"context"
	"errors"

	"sable/internal/protocol"
	"sable/internal/team"
)

func (ch *Chat) SetProjectArchived(archived bool) {
	if ch.IsProjectConversation() && (ch.manager == nil || !ch.manager.archiving[ch.sessionID]) {
		ch.archived = archived
	}
}

func (ch *Chat) ProjectArchived() bool { return ch.IsProjectConversation() && ch.archived }

func (ch *Chat) SetProjectSessionName(name string) {
	if ch.IsProjectConversation() {
		ch.manualSessionName = name
		ch.invalidate()
	}
}

func (ch *Chat) SetProjectSessionGroup(group *string) {
	if ch.IsProjectConversation() {
		if group == nil {
			ch.groupRoot = nil
		} else {
			value := *group
			ch.groupRoot = &value
		}
		ch.invalidate()
	}
}

func (m *Manager) MoveProjectSession(binding team.Context, actor, group string, done func(error)) {
	if !binding.ProjectConversation || binding.SessionID == "" {
		done(errors.New("无效的项目会话"))
		return
	}
	if m.archiving[binding.SessionID] {
		done(errors.New("会话正在更新，请稍后重试"))
		return
	}
	c := m.Client()
	if c == nil {
		done(errors.New("团队运行服务未连接"))
		return
	}
	m.archiving[binding.SessionID] = true
	m.changed()
	go func() {
		_, host, err := m.teamConnection(c)
		if err == nil {
			err = host.MoveProjectSession(context.Background(), binding.Team, actor, binding.ID, group)
		}
		m.dispatch(func() {
			delete(m.archiving, binding.SessionID)
			if m.Client() != c {
				err = errors.New("连接已更换，请重新检查会话位置")
				if m.OnProjectStateUncertain != nil {
					m.OnProjectStateUncertain(binding, actor)
				}
			}
			if err == nil {
				if target := m.views[binding.SessionID]; target != nil && target.MatchesProjectContext(binding.Team, actor, binding.ID) {
					target.SetProjectSessionGroup(&group)
				}
			}
			done(err)
			m.changed()
		})
	}()
}

func (m *Manager) RenameProjectSession(binding team.Context, actor, name string, done func(string, error)) {
	if !binding.ProjectConversation || binding.SessionID == "" {
		done("", errors.New("无效的项目会话"))
		return
	}
	if m.archiving[binding.SessionID] {
		done("", errors.New("会话正在更新，请稍后重试"))
		return
	}
	c := m.Client()
	if c == nil {
		done("", errors.New("团队运行服务未连接"))
		return
	}
	m.archiving[binding.SessionID] = true
	m.changed()
	go func() {
		_, host, err := m.teamConnection(c)
		var actual string
		if err == nil {
			err = host.RenameSession(context.Background(), binding.Team, actor, binding.ID, name)
		}
		if err == nil {
			var state protocol.GetSessionArchivedResponse
			state, err = host.GetSessionState(context.Background(), binding.Team, actor, binding.ID)
			actual = state.Name
		}
		m.dispatch(func() {
			delete(m.archiving, binding.SessionID)
			if m.Client() != c {
				err = errors.New("连接已更换，请重新检查会话名称")
				if m.OnProjectStateUncertain != nil {
					m.OnProjectStateUncertain(binding, actor)
				}
			}
			if err == nil {
				if target := m.views[binding.SessionID]; target != nil && target.MatchesProjectContext(binding.Team, actor, binding.ID) {
					target.SetProjectSessionName(actual)
				}
			}
			done(actual, err)
			m.changed()
		})
	}()
}

func (m *Manager) SetProjectPinned(binding team.Context, actor string, pinned bool, done func(error)) {
	if !binding.ProjectConversation || binding.SessionID == "" {
		done(errors.New("无效的项目会话"))
		return
	}
	if m.archiving[binding.SessionID] {
		done(errors.New("会话正在更新，请稍后重试"))
		return
	}
	c := m.Client()
	if c == nil {
		done(errors.New("团队运行服务未连接"))
		return
	}
	m.archiving[binding.SessionID] = true
	m.changed()
	go func() {
		_, host, err := m.teamConnection(c)
		if err == nil {
			err = host.SetPinned(context.Background(), binding.Team, actor, binding.ID, pinned)
		}
		m.dispatch(func() {
			delete(m.archiving, binding.SessionID)
			if m.Client() != c {
				err = errors.New("连接已更换，请重新检查置顶状态")
				if m.OnProjectStateUncertain != nil {
					m.OnProjectStateUncertain(binding, actor)
				}
			}
			done(err)
			m.changed()
		})
	}()
}

// SetProjectArchived changes only a scoped project conversation. Archive
// revisions fence an accepted send from undoing a later explicit user action.
func (m *Manager) SetProjectArchived(binding team.Context, actor string, archived bool, done func(error)) {
	finish := func(err error) {
		if done != nil {
			done(err)
		}
	}
	if !binding.ProjectConversation || binding.SessionID == "" {
		finish(errors.New("无效的项目会话"))
		return
	}
	if m.archiving[binding.SessionID] {
		finish(errors.New("会话正在更新，请稍后重试"))
		return
	}
	c := m.Client()
	if c == nil {
		finish(errors.New("团队运行服务未连接"))
		return
	}
	m.archiving[binding.SessionID] = true
	m.archiveRevision[binding.SessionID]++
	archiveDone, acceptances := m.trackArchiveAcceptance(binding.SessionID)
	m.changed()
	go func() {
		for _, pending := range acceptances {
			<-pending
		}
		var err error
		if m.Client() != c {
			err = errors.New("连接已更换，请重试归档操作")
		}
		var host *team.Host
		if err == nil {
			_, host, err = m.teamConnection(c)
		}
		if err == nil {
			err = host.SetArchived(context.Background(), binding.Team, actor, binding.ID, archived)
		}
		m.dispatch(func() {
			defer close(archiveDone)
			m.forgetArchiveAcceptance(binding.SessionID, archiveDone)
			delete(m.archiving, binding.SessionID)
			if m.Client() != c {
				err = errors.New("连接已更换，请重新检查归档状态")
				if m.OnProjectStateUncertain != nil {
					m.OnProjectStateUncertain(binding, actor)
				}
			}
			if err == nil {
				if target := m.views[binding.SessionID]; target != nil && target.MatchesProjectContext(binding.Team, actor, binding.ID) {
					target.archived = archived
				}
				if m.OnProjectArchiveChanged != nil {
					m.OnProjectArchiveChanged(binding, actor, archived)
				}
				m.teamChanged()
			}
			finish(err)
			m.changed()
		})
	}()
}
