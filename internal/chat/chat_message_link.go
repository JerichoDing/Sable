package chat

import (
	"fmt"
	"strings"
)

type messageLinkState struct {
	entryID, selected, owner string
	waiting, scroll          bool
}

// LocateMessage uses the same persisted entry ID in live and historical views.
// It loads history pages as needed without resuming an Agent or replacing drafts.
func (ch *Chat) LocateMessage(entryID string) error {
	if strings.TrimSpace(entryID) == "" || len(entryID) > 128 || strings.ContainsRune(entryID, '\x00') {
		return fmt.Errorf("无效的消息标识")
	}
	ch.messageLink = messageLinkState{entryID: entryID, owner: ch.topicOwner(), waiting: true}
	ch.advanceMessageLink()
	return nil
}

func (ch *Chat) advanceMessageLink() {
	state := &ch.messageLink
	if state.owner != "" && state.owner != ch.topicOwner() {
		*state = messageLinkState{}
		return
	}
	if !state.waiting {
		return
	}
	for _, m := range ch.messages {
		if m.entryID == state.entryID {
			state.waiting, state.scroll, state.selected = false, true, state.entryID
			ch.invalidate()
			return
		}
	}
	if ch.history.only {
		if ch.history.loading {
			return
		}
		if ch.history.err != "" {
			state.waiting = false
			return
		}
		if ch.manager != nil && ch.history.next >= 0 && ch.history.revision != "" {
			ch.manager.readHistory(ch, false)
			return
		}
	} else if ch.ready != nil && !ch.ready.closed {
		return
	}
	state.waiting = false
	ch.SetStatusError(fmt.Errorf("未找到该消息，可能已被删除"))
}
