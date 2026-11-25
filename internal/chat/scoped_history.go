package chat

import (
	"context"
	"fmt"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/theme"
)

// A preview belongs to the originating palette, never Manager.views. Reading
// it cannot replace a live transcript, resume an Agent, or discard a draft.
type scopedHistoryPreview struct {
	events   []protocol.Event
	revision string
	next     int
	list     ui.ListState
}

func (ch *Chat) sameHistoryContext(target *teamConversation) bool {
	if ch.team == nil {
		return false
	}
	a, b := ch.team, target
	return a.actor == b.actor && a.binding.Team == b.binding.Team && a.binding.Bot == b.binding.Bot && a.binding.ID == b.binding.ID && a.binding.SessionID == b.binding.SessionID && a.binding.ProjectRoot == b.binding.ProjectRoot
}
func (ch *Chat) scopedHistoryLabel() string {
	b := ch.team.binding
	if b.Kind == "group" {
		return "仅当前群成员上下文 · " + b.GroupName + " / " + b.Name
	}
	return "仅当前 Bot 上下文 · " + b.Name
}
func (ch *Chat) historyResultSection() string {
	if ch.team != nil {
		return "当前上下文历史消息 · 点击只读查看"
	}
	return "会话"
}
func (ch *Chat) openScopedHistory(s sessionMeta) {
	if ch.team == nil || ch.manager == nil || !ch.navigationSearchOpen {
		return
	}
	b := ch.team.binding
	if s.id != b.SessionID || s.projectRoot != b.ProjectRoot {
		return
	}
	// The row must still be in the completed current query. A delayed click
	// cannot resurrect a result after typing, filtering, closing or cancellation.
	h := &ch.historySearch
	if h.pending || h.query != ch.navigationQuery {
		return
	}
	found := false
	for _, row := range h.rows {
		if row.id == s.id && row.projectRoot == s.projectRoot {
			found = true
			break
		}
	}
	if !found {
		return
	}
	h.invalidate()
	h.loading, h.pending = false, false
	h.preview = &scopedHistoryPreview{next: -1}
	ch.readScopedHistory(false)
}
func (ch *Chat) readScopedHistory(more bool) {
	h := &ch.historySearch
	p := h.preview
	if p == nil || ch.manager == nil || ch.team == nil || h.loading {
		return
	}
	if more && p.next < 0 {
		return
	}
	h.invalidate()
	generation := h.generation
	target, client := *ch.team, ch.manager.Client()
	offset, revision := 0, ""
	if more {
		offset, revision = p.next, p.revision
	}
	h.loading, h.err, h.errMore = true, "", more
	ctx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel
	go func() {
		defer cancel()
		_, host, err := ch.manager.teamConnection(client)
		var res protocol.ReadSessionResponse
		if err == nil {
			b := target.binding
			res, err = host.ReadHistory(ctx, b.Team, target.actor, b.ID, revision, offset, 50)
			if err == nil {
				for _, e := range res.Events {
					if e.SessionID != b.SessionID {
						err = fmt.Errorf("历史消息与当前上下文不匹配")
						break
					}
				}
			}
		}
		ch.manager.dispatch(func() {
			if h.generation != generation || h.preview != p || !ch.navigationSearchOpen || ch.manager.Client() != client || !ch.sameHistoryContext(&target) {
				return
			}
			h.loading, h.cancel = false, nil
			if err != nil {
				h.err = err.Error()
				ch.manager.changed()
				return
			}
			if !more {
				p.events = nil
				p.list = ui.ListState{}
			}
			// ReadSession returns replay events; only completed user/assistant messages
			// are shown here. Tool execution and permissions are never replayed into UI.
			for _, e := range res.Events {
				if e.Type == protocol.EventMessageEnd && (e.Role == "user" || e.Role == "assistant") {
					p.events = append(p.events, e)
				}
			}
			p.next, p.revision = res.NextOffset, res.Revision
			ch.manager.changed()
		})
	}()
}

// Native buttons retain default/hover/press/focus; loading disables duplicate
// reads while Back/Close always cancel. This is a message preview, not an Agent.
func (ch *Chat) scopedHistoryPreviewView(c *ui.Context) {
	h := &ch.historySearch
	p := h.preview
	ui.Text(c, "历史消息 · 只读").FontSize(theme.FontTitle).TextColor(ch.pal.Text)
	ui.Text(c, ch.scopedHistoryLabel()).FontSize(theme.FontSecondary).TextColor(ch.pal.Muted).Wrap()
	ui.Text(c, "会话级全文命中；从首条消息开始阅读，不改变当前会话。").FontSize(theme.FontCaption).TextColor(ch.pal.Muted).Wrap()
	back, close, reload := false, false, false
	ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).Children(func() {
		back = textAction(c, ch.pal, "返回上下文历史搜索", "返回搜索", false, false, false, false).Clicked()
		close = textAction(c, ch.pal, "关闭上下文历史预览", "关闭", false, false, false, false).Clicked()
		reload = textAction(c, ch.pal, "重新加载上下文历史消息", "重新加载", false, h.loading, false, false).Clicked()
	})
	if close {
		ch.closeNavigationSearch()
		return
	}
	if back {
		h.invalidate()
		h.loading = false
		h.preview = nil
		ch.searchHistory(false)
		return
	}
	if reload {
		ch.readScopedHistory(false)
	}
	if h.loading {
		ui.Text(c, "正在读取历史消息…").TextColor(ch.pal.Muted)
	}
	if h.err != "" {
		ui.Text(c, h.err).TextColor(ch.pal.Danger).Wrap()
		if textAction(c, ch.pal, "重试上下文历史读取", "重试读取", false, h.loading, false, false).Clicked() {
			ch.readScopedHistory(h.errMore)
		}
	}
	if len(p.events) == 0 && !h.loading && h.err == "" {
		ui.Text(c, "当前页没有可显示的历史消息").TextColor(ch.pal.Muted)
	}
	_, height := c.Size()
	ui.Box(c).FillWidth().Height(min(theme.SidebarSearchHeight, height/2)).Children(func() {
		ui.List(c, &p.list, len(p.events), func(i int) {
			e := p.events[i]
			ui.Column(c).FillWidth().Gap(theme.Space1).Padding(theme.Space2).Children(func() {
				role := "Bot"
				if e.Role == "user" {
					role = "用户"
				}
				ui.Text(c, role).FontSize(theme.FontCaption).TextColor(ch.pal.Muted)
				ui.Text(c, e.Text).FontSize(theme.FontBody).TextColor(ch.pal.Text).Wrap()
				if len(e.Images) > 0 {
					ui.Text(c, fmt.Sprintf("含 %d 张图片", len(e.Images))).FontSize(theme.FontCaption).TextColor(ch.pal.Muted)
				}
			})
		}).FillWidth().Grow(1).MinHeight(0)
	})
	if p.next >= 0 && h.err == "" {
		if textAction(c, ch.pal, "加载后续上下文历史消息", "加载后续消息", false, h.loading, false, false).Clicked() {
			ch.readScopedHistory(true)
		}
	}
}
