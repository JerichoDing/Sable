package chat

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"sable/internal/protocol"
)

type sessionRenameClient interface {
	RenameSession(context.Context, protocol.RenameSessionRequest) error
}

func ValidateSessionName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", errors.New("请输入会话名称")
	}
	if utf8.RuneCountInString(name) > 100 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return "", errors.New("名称须为 100 字以内的单行文字")
	}
	return name, nil
}

// The metadata write is serialized with archive and pin changes. A completed
// write updates the owning session even if the editor was closed meanwhile.
func (m *Manager) renameSession(source *Chat, root, id, name string, done func(error)) {
	client := m.Client()
	c, ok := client.(sessionRenameClient)
	if !ok {
		done(errors.New("会话重命名服务未连接"))
		return
	}
	if target := m.views[id]; target != nil && (target.team != nil || target.projectRoot != root) {
		done(errors.New("该会话不能从此处重命名"))
		return
	}
	if m.archiving[id] {
		done(errors.New("会话正在更新，请稍后重试"))
		return
	}
	m.archiving[id] = true
	m.refreshGeneration[root]++
	m.changed()
	go func() {
		err := c.RenameSession(context.Background(), protocol.RenameSessionRequest{ProjectRoot: root, SessionID: id, Name: name})
		m.dispatch(func() {
			delete(m.archiving, id)
			if m.Client() != client {
				err = errors.New("连接已更换，请重新检查会话名称")
				m.Refresh(root)
			}
			if err == nil {
				i := slices.IndexFunc(m.directory[root], func(s sessionMeta) bool { return s.id == id })
				if i < 0 {
					meta := sessionMeta{id: id, projectRoot: root}
					if target := m.views[id]; target != nil && target.projectRoot == root {
						meta.archived, meta.pinned = target.archived, target.pinned
					}
					m.directory[root] = append(m.directory[root], meta)
					i = len(m.directory[root]) - 1
				}
				m.directory[root][i].name = name
				if target := m.views[id]; target != nil && target.projectRoot == root {
					target.manualSessionName = name
				}
				m.updateDirectory(root)
				m.Refresh(root)
				for _, ch := range m.views {
					if ch.navigationSearchOpen {
						ch.searchHistory(false)
					}
				}
			}
			done(err)
			m.changed()
		})
	}()
}
