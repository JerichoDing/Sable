package chat

import (
	"context"
	"fmt"
	"time"

	"sable/internal/protocol"
)

type messageDeletionClient interface {
	DeleteSessionMessage(context.Context, protocol.DeleteSessionMessageRequest) error
}

func (ch *Chat) deleteMessage(m *message) {
	if ch.messageDeleteBusy || ch.messageEdit.busy || ch.history.loading || ch.runActive || ch.streaming() || !m.done || m.entryID == "" {
		return
	}
	owner, root, id, entryID := ch.topicOwner(), ch.projectRoot, ch.currentSessionID(), m.entryID
	var binding *teamConversation
	if ch.team != nil {
		copy := *ch.team
		binding = &copy
	}
	client := ch.SharedClient()
	if ch.manager != nil {
		client = ch.manager.Client()
	}
	ch.messageDeleteBusy = true
	ch.messageMenu.err = ""
	ch.launchUIWork(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var err error
		if client == nil {
			err = fmt.Errorf("会话服务未连接")
		} else if binding != nil {
			if ch.manager == nil {
				err = fmt.Errorf("Bot 会话服务未连接")
			} else {
				_, host, e := ch.manager.teamConnection(client)
				if e != nil {
					err = e
				} else {
					b := binding.binding
					err = host.DeleteMessage(ctx, b.Team, binding.actor, b.ID, entryID)
				}
			}
		} else if service, ok := client.(messageDeletionClient); ok {
			err = service.DeleteSessionMessage(ctx, protocol.DeleteSessionMessageRequest{ProjectRoot: root, SessionID: id, EntryID: entryID})
		} else {
			err = fmt.Errorf("会话服务不支持删除消息")
		}
		ch.onMain(func() {
			ch.messageDeleteBusy = false
			if ch.topicOwner() != owner {
				if err != nil {
					ch.SetActionError(fmt.Errorf("消息删除失败：%w", err))
				} else if ch.manager != nil {
					ch.manager.Refresh(root)
				}
				ch.invalidate()
				return
			}
			if err != nil {
				if ch.messageMenu.open && ch.messageMenu.id == m.id && ch.messageMenu.confirm {
					ch.messageMenu.err = err.Error()
				} else {
					ch.SetActionError(fmt.Errorf("消息删除失败：%w", err))
				}
				ch.invalidate()
				return
			}
			for i, existing := range ch.messages {
				if existing == m && existing.entryID == entryID {
					ch.messages = append(ch.messages[:i], ch.messages[i+1:]...)
					break
				}
			}
			if ch.messageMenu.id == m.id && ch.messageMenu.open && ch.messageMenu.confirm {
				ch.messageMenu.open, ch.messageMenu.confirm = false, false
				if ch.manager == nil || ch.manager.visible[ch] {
					if ch.history.only {
						ch.history.refocus = true
					} else {
						ch.composerRefocus = true
					}
				}
			}
			if ch.manager != nil {
				if ch.history.only {
					ch.manager.readHistory(ch, true)
				}
				ch.manager.Refresh(root)
			}
			if ch.OnSessionContentChanged != nil {
				ch.OnSessionContentChanged()
			}
			ch.invalidate()
		})
	})
}
