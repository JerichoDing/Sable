package chat

import (
	"context"
	"errors"
	"fmt"

	"sable/internal/protocol"
)

// A project can only take ownership of an editable, unsent conversation.
func (ch *Chat) DraftProjectError() error {
	if ch.manager == nil || ch.manager.Client() == nil {
		return errors.New("会话服务未连接，请重连后选择项目")
	}
	if ch.team != nil || ch.history.only || len(ch.messages) != 0 || ch.preparing || ch.modelChanging || ch.attachmentReadPending() || ch.runActive || ch.deleting {
		return errors.New("会话正忙或已有历史，无法更改工作目录")
	}
	return nil
}

// SelectDraftProject keeps the editable model, ID and document alive while an
// empty ordinary SDK session is rebound. Historical conversations use Move.
func (ch *Chat) SelectDraftProject(root, group string, finished func(error)) {
	if err := ch.DraftProjectError(); err != nil {
		finished(err)
		return
	}
	m := ch.manager
	previousGroup, previousIndependent := ch.groupRoot, ch.initialGroupPending
	client, sid, old := m.Client(), ch.sessionID, ch.projectRoot
	ch.preparing = true
	ch.launchUIWork(func() {
		var err error
		if old != root {
			closer, ok := client.(interface {
				CloseSession(context.Context, protocol.CloseSessionRequest) error
			})
			if !ok {
				err = errors.New("当前连接无法切换工作目录")
			} else {
				err = closer.CloseSession(context.Background(), protocol.CloseSessionRequest{SessionID: sid})
			}
		} else if mover, ok := client.(sessionMoveClient); ok {
			err = mover.MoveSession(context.Background(), protocol.MoveSessionRequest{ProjectRoot: root, SessionID: sid, GroupRoot: group})
		} else {
			err = errors.New("项目分组服务不可用")
		}
		ch.onMain(func() {
			if m.Client() != client || m.views[sid] != ch {
				finished(errors.New("会话连接已变更，请重试"))
				return
			}
			ch.preparing = false
			if err != nil {
				finished(fmt.Errorf("选择项目失败：%w", err))
				return
			}
			ch.groupRoot = &group
			if old != root {
				for i := range ch.pending {
					if ch.pending[i].workspacePath != "" && ch.pending[i].workspaceRoot == "" {
						ch.pending[i].workspaceRoot = old
					}
				}
				ch.stopMentionFiles()
				ch.mu.Lock()
				ch.projectRoot = root
				ch.mu.Unlock()
				ch.initialGroupPending = group == ""
				ch.SetWorkbench("")
				m.updateDirectory(old)
				m.prepare(ch)
				m.Refresh(old)
				ready := ch.ready
				go func() {
					<-ready.done
					m.dispatch(func() {
						if m.views[sid] != ch || ch.ready != ready {
							finished(errors.New("会话已重新连接，请重新选择项目"))
							return
						}
						if ready.err != nil {
							ch.mu.Lock()
							ch.projectRoot = old
							ch.mu.Unlock()
							ch.groupRoot, ch.initialGroupPending = previousGroup, previousIndependent
							m.updateDirectory(root)
							m.updateDirectory(old)
							m.prepare(ch)
							finished(fmt.Errorf("绑定项目失败：%w", ready.err))
							return
						}
						m.updateDirectory(root)
						finished(nil)
						ch.invalidate()
					})
				}()
				return
			} else {
				for i := range m.directory[root] {
					if m.directory[root][i].id == sid {
						m.directory[root][i].groupRoot = &group
					}
				}
			}
			m.updateDirectory(root)
			finished(nil)
			ch.invalidate()
		})
	})
}
