package app

import (
	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/chat"
)

func (a *App) teamDetailVisible() bool {
	ch := a.teamUI.detailChat
	return ch != nil && a.nav == "chat" && (ch == a.chat || a.split && ch == a.chats[1])
}

func (a *App) mountTeamDetail(ch *chat.Chat) {
	ch.SetDetailContent(func(c *ui.Context) { a.teamView(c) }, func() {
		u := &a.teamUI
		if u.detailChat != ch {
			return
		}
		// Close the entire detail surface, including a nested run record. The
		// page maps retain assignments, task drafts and history expansion.
		for u.routes.Len() > 0 && u.detailChat == ch {
			a.popTeamRoute()
		}
		if u.detailChat == ch {
			u.detailChat = nil
		}
		ch.ClearDetailContent()
	})
}

func (a *App) embedTeamDetail(ch *chat.Chat) {
	if ch == nil || !ch.PanelOpen() || ch != a.chat && (!a.split || ch != a.chats[1]) {
		return
	}
	if previous := a.teamUI.detailChat; previous != nil && previous != ch {
		previous.ClearDetailContent()
	}
	a.teamUI.detailChat, a.nav = ch, "chat"
	a.mountTeamDetail(ch)
}
