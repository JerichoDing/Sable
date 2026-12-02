package chat

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"sable/internal/protocol"
	"sable/internal/team"
	"sable/internal/theme"
)

type historyClient interface {
	SearchSessions(context.Context, protocol.SearchSessionsRequest) (protocol.SearchSessionsResponse, error)
	ReadSession(context.Context, protocol.ReadSessionRequest) (protocol.ReadSessionResponse, error)
	SetSessionArchived(context.Context, protocol.SetSessionArchivedRequest) error
}

// Coalesce typing bursts before querying the on-disk history index.
const historySearchDebounce = 200 * time.Millisecond

type historyState struct {
	preview            *scopedHistoryPreview
	revision           string
	allProjects        bool
	category           int
	archive            string
	rows               []sessionMeta
	next, total        int
	generation         uint64
	loading            bool
	pending            bool
	due                time.Time
	query              string
	cursor             int
	cursorKey          string
	pointerX, pointerY float32
	pointerKnown       bool
	glide              searchGlide
	reveal             bool
	refocus            bool
	chosen             *navigationSearchResult
	cancel             context.CancelFunc
	visible            bool
	err                string
	errMore            bool
}

type historyReader struct {
	continueOffline         bool
	refocus                 bool
	only, loading, resuming bool
	errMore                 bool
	next                    int
	revision, err           string
	generation              uint64
}

// Inspect does not create an Agent. Live models stay live and retain drafts;
// persisted conversations first open through the read-only transcript RPC.
func (m *Manager) Inspect(root, id string) *Chat {
	root = filepath.Clean(root)
	if ch := m.views[id]; ch != nil {
		if ch.projectRoot != root {
			ch.SetStatusError(fmt.Errorf("会话项目不匹配"))
		}
		return ch
	}
	ch := m.factory()
	ch.manager, ch.win, ch.projectRoot, ch.sessionID = m, m.win, root, id
	ch.history.only = true
	m.views[id] = ch
	m.updateDirectory(root)
	m.readHistory(ch, true)
	m.Refresh(root)
	return ch
}

// OpenConversation opens an existing conversation for composing. A
// history preview already in progress is superseded by the SDK's full replay;
// simply opening an archived conversation does not change its status.
func (m *Manager) OpenConversation(root, id string) *Chat {
	root = filepath.Clean(root)
	ch := m.views[id]
	if ch != nil && (ch.team != nil || ch.projectRoot != root) {
		return nil
	}
	if ch == nil {
		ch = m.openModel(root, id, nil, nil, false)
		ch.history.only, ch.connecting = true, false
	}
	if ch.history.only {
		if ch.history.loading {
			ch.history.generation++
			ch.history.loading = false
		}
		m.continueHistory(ch)
	}
	ch.FocusComposer()
	return ch
}

// InspectTeam reads an authorized Bot context without starting its Agent.
func (m *Manager) InspectTeam(binding team.Context, actor string) (*Chat, error) {
	if binding.Team == "" || binding.Bot == "" || binding.ID == "" || binding.SessionID == "" || actor == "" {
		return nil, fmt.Errorf("无效的团队会话")
	}
	if ch := m.views[binding.SessionID]; ch != nil {
		if ch.team == nil || ch.team.binding.Team != binding.Team || ch.team.binding.ID != binding.ID || ch.team.binding.Bot != binding.Bot || ch.projectRoot != binding.ProjectRoot {
			return nil, fmt.Errorf("会话身份不匹配")
		}
		return ch, nil
	}
	ch := m.openModel(binding.ProjectRoot, binding.SessionID, nil, &teamConversation{binding: binding, actor: actor}, false)
	ch.history.only, ch.connecting, ch.ready = true, false, nil
	m.readHistory(ch, true)
	return ch, nil
}

func (m *Manager) readHistory(ch *Chat, reset bool) {
	client := m.Client()
	c, ok := client.(historyClient)
	if client == nil || (ch.team == nil && !ok) {
		ch.history.err = "历史服务未连接，请重连后重试"
		return
	}
	var target *teamConversation
	if ch.team != nil {
		copy := *ch.team
		target = &copy
	}
	if ch.history.loading {
		return
	}
	ch.history.continueOffline = false
	ch.history.loading, ch.history.err, ch.history.errMore = true, "", false
	ch.history.generation++
	generation := ch.history.generation
	req := protocol.ReadSessionRequest{ProjectRoot: ch.projectRoot, SessionID: ch.sessionID, Offset: ch.history.next, Limit: 50, Revision: ch.history.revision}
	if reset {
		req.Offset, req.Revision = 0, ""
	}
	go func() {
		var res protocol.ReadSessionResponse
		var err error
		if target == nil {
			res, err = c.ReadSession(context.Background(), req)
		} else {
			_, host, e := m.teamConnection(client)
			if e != nil {
				err = e
			} else {
				b := target.binding
				res, err = host.ReadHistory(context.Background(), b.Team, target.actor, b.ID, req.Revision, req.Offset, req.Limit)
				if err == nil {
					for _, event := range res.Events {
						if event.SessionID != b.SessionID {
							err = fmt.Errorf("历史消息与当前上下文不匹配")
							break
						}
					}
				}
			}
		}
		m.dispatch(func() {
			if !ch.history.only || m.Client() != client || ch.history.generation != generation || (target != nil && !ch.sameHistoryContext(target)) {
				return
			}
			ch.history.loading = false
			if err != nil {
				ch.history.err = err.Error()
				ch.history.errMore = !reset
				ch.messageLink.waiting = false
				m.changed()
				return
			}
			if reset {
				ch.messages = nil
				ch.list = ui.ListState{}
			}
			for _, e := range res.Events {
				applyHistoryEvent(ch, e)
			}
			ch.history.next, ch.history.revision = res.NextOffset, res.Revision
			ch.advanceMessageLink()
			m.changed()
		})
	}()
}

func applyHistoryEvent(ch *Chat, e protocol.Event) {
	if e.Type == protocol.EventThinkingDelta || e.Type == protocol.EventToolStart || (e.Type == protocol.EventMessageEnd && e.Role == "assistant") {
		if len(ch.messages) == 0 || ch.messages[len(ch.messages)-1].mine || ch.messages[len(ch.messages)-1].done {
			ch.messages = append(ch.messages, ch.newReply())
		}
	}
	ch.handleEvent(e)
}

func (m *Manager) continueHistory(ch *Chat) {
	if !ch.history.only || ch.history.loading {
		return
	}
	if m.Client() == nil {
		ch.history.continueOffline = true
		ch.history.err = "Sidecar 尚未连接，请连接后再继续此会话"
		m.changed()
		return
	}
	// Resume obtains a complete SDK replay, including pages not read yet.
	ch.history.err, ch.history.continueOffline = "", false
	ch.history.only, ch.history.resuming = false, true
	ch.history.generation++
	ch.ready = &sessionReady{done: make(chan struct{})}
	m.prepare(ch)
	m.changed()
}

func (h *historyState) invalidate() {
	h.generation++
	if h.cancel != nil {
		h.cancel()
		h.cancel = nil
	}
}

func (ch *Chat) searchHistory(more bool) {
	if ch.manager == nil {
		return
	}
	h := &ch.historySearch
	if more && (h.loading || h.pending || h.next < 0) {
		return
	}
	h.invalidate()
	generation := h.generation
	offset := 0
	if more {
		offset = h.next
	} else {
		h.pending = false
		h.chosen = nil
		h.revision = ""
		h.preview = nil
		h.rows = nil
		h.next, h.total = -1, 0
		ch.navigationSearchList = ui.ListState{}
	}
	h.loading, h.err, h.errMore = false, "", false
	c, ok := ch.manager.Client().(historyClient)
	if !ok && ch.team == nil {
		h.err = "历史服务未连接，请重连后重试"
		return
	}
	h.loading = true
	roots := []string{ch.projectRoot}
	if ch.team == nil && h.allProjects && ch.manager.ProjectRoots != nil {
		roots = slices.Clone(ch.manager.ProjectRoots())
		if !slices.Contains(roots, ch.projectRoot) {
			roots = append(roots, ch.projectRoot)
		}
	}
	req := protocol.SearchSessionsRequest{Revision: h.revision, ProjectRoots: roots, Query: ch.navigationQuery, Archive: orDefault(h.archive, "active"), Offset: offset, Limit: 50}
	client := ch.manager.Client()
	var target *teamConversation
	if ch.team != nil {
		copy := *ch.team
		target = &copy
	}
	h.query = req.Query
	ctx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel
	go func() {
		defer cancel()
		var res protocol.SearchSessionsResponse
		var err error
		if target != nil {
			_, host, connectionErr := ch.manager.teamConnection(client)
			err = connectionErr
			if err == nil {
				b := target.binding
				res, err = host.SearchHistory(ctx, b.Team, target.actor, b.ID, req.Query, req.Archive, req.Offset, req.Limit, req.Revision)
				if err == nil {
					for _, info := range res.Sessions {
						if info.ID != b.SessionID || info.Cwd != b.ProjectRoot {
							err = fmt.Errorf("历史结果与当前上下文不匹配")
							break
						}
					}
				}
			}
		} else {
			res, err = c.SearchSessions(ctx, req)
		}
		ch.manager.dispatch(func() {
			if generation != h.generation || ch.manager.Client() != client || target != nil && (!ch.navigationSearchOpen || !ch.sameHistoryContext(target)) {
				return
			}
			h.cancel = nil
			h.loading = false
			if err != nil {
				h.err = err.Error()
				h.errMore = more && !strings.Contains(err.Error(), "历史已更新")
				ch.manager.changed()
				return
			}
			for _, info := range res.Sessions {
				s := sessionMetaFromInfo(info)
				s.projectRoot, s.historyResult, s.scopedResult = info.Cwd, true, target != nil
				s.teamSession = target != nil
				h.rows = append(h.rows, s)
			}
			h.next, h.total, h.revision = res.NextOffset, res.Total, res.Revision
			ch.manager.changed()
		})
	}()
}

func (m *Manager) refreshOrdinaryHistorySearch() {
	for _, ch := range m.views {
		if ch.team == nil && ch.navigationSearchOpen {
			ch.searchHistory(false)
		}
	}
}

func (m *Manager) archiveSession(source *Chat, root, id string, archived bool, done func(error)) {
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
	c, ok := client.(historyClient)
	if !ok {
		source.archiveError = "归档服务未连接"
		finish(fmt.Errorf("归档服务未连接"))
		return
	}
	if m.archiving[id] {
		finish(fmt.Errorf("会话正在更新，请稍后重试"))
		return
	}
	source.archiveError = ""
	if m.archiveRevision == nil {
		m.archiveRevision = make(map[string]uint64)
	}
	m.archiveRevision[id]++
	m.archiving[id] = true
	archiveDone, acceptances := m.trackArchiveAcceptance(id)
	go func() {
		for _, pending := range acceptances {
			<-pending
		}
		var err error
		if m.Client() != client {
			err = fmt.Errorf("连接已更换，请重试归档操作")
		} else {
			err = c.SetSessionArchived(context.Background(), protocol.SetSessionArchivedRequest{ProjectRoot: root, SessionID: id, Archived: archived})
		}
		m.dispatch(func() {
			defer close(archiveDone)
			m.forgetArchiveAcceptance(id, archiveDone)
			delete(m.archiving, id)
			if m.Client() != client {
				err = fmt.Errorf("连接已更换，请重新检查归档状态")
				m.Refresh(root)
			}
			if err != nil {
				source.archiveError = err.Error()
				finish(err)
				m.changed()
				return
			}
			i := slices.IndexFunc(m.directory[root], func(s sessionMeta) bool { return s.id == id })
			if i < 0 {
				m.directory[root] = append(m.directory[root], sessionMeta{id: id, projectRoot: root})
				i = len(m.directory[root]) - 1
			}
			m.directory[root][i].archived = archived
			if archived {
				m.directory[root][i].pinned = false
			}
			m.updateDirectory(root)
			m.Refresh(root)
			for _, ch := range m.views {
				if ch.navigationSearchOpen {
					ch.searchHistory(false)
				}
			}
			finish(nil)
			m.changed()
		})
	}()
}

// Native buttons retain hover/press/focus/disabled; loading prevents duplicate
// reads, and only explicit continuation changes a read-only view into an Agent.
func (ch *Chat) historyFooter(c *ui.Context) {
	ui.Column(c).FillWidth().Padding(theme.Space3).Gap(theme.Space2).Children(func() {
		ui.Text(c, "历史记录 · 只读").FontSize(theme.FontSecondary).TextColor(ch.pal.Muted)
		if ch.history.err != "" {
			err := ch.history.err
			if ch.history.errMore {
				err = "加载后续记录失败：" + err
			}
			ui.Text(c, err).TextColor(ch.pal.Danger).Wrap()
		}
		ui.Row(c).FillWidth().Gap(theme.Space2).Wrap().Children(func() {
			if ch.history.next >= 0 && ch.history.err == "" {
				if textAction(c.Key("history-more"), ch.pal, "加载后续历史记录", "加载后续记录", false, ch.history.loading, false, false).Clicked() {
					ch.manager.readHistory(ch, false)
				}
			}
			if ch.history.errMore {
				if textAction(c.Key("history-retry-more"), ch.pal, "重试加载后续历史记录", "重试加载后续记录", false, ch.history.loading, false, false).Clicked() {
					ch.manager.readHistory(ch, false)
				}
			}
			reload := textAction(c.Key("history-reload"), ch.pal, "重新加载历史记录", "重新加载", false, ch.history.loading, false, false)
			if ch.history.refocus && !ch.history.loading && ch.history.err != "" {
				reload.Focus()
				ch.history.refocus = false
			}
			if reload.Clicked() {
				ch.manager.readHistory(ch, true)
			}
			continueButton := textAction(c.Key("history-continue"), ch.pal, "继续此会话", "继续此会话", false, ch.history.loading || (ch.history.err != "" && !ch.history.continueOffline), true, false)
			if ch.history.refocus && !ch.history.loading && ch.history.err == "" {
				continueButton.Focus()
				ch.history.refocus = false
			}
			if continueButton.Clicked() {
				ch.manager.continueHistory(ch)
			}
		})
	})
}

// The focused search field keeps keyboard input while arrows move the
// highlighted result. Never select results from an older or pending query.
func (ch *Chat) navigationSearchKey(k ui.TextKey) bool {
	if k.Mods != 0 || (k.Key != ui.KeyUp && k.Key != ui.KeyDown && k.Key != ui.KeyHome && k.Key != ui.KeyEnd && k.Key != ui.KeyEnter) {
		return false
	}
	h := &ch.historySearch
	rows := ch.navigationSearchResults(k.Text())
	if len(rows) == 0 {
		return true
	}
	h.syncCursor(rows)
	switch k.Key {
	case ui.KeyHome, ui.KeyEnd:
		for i := range rows {
			if rows[i].enabled() {
				h.cursor = i
				if k.Key == ui.KeyHome {
					break
				}
			}
		}
	case ui.KeyDown:
		for i := h.cursor + 1; i < len(rows); i++ {
			if rows[i].enabled() {
				h.cursor = i
				break
			}
		}
	case ui.KeyUp:
		start := h.cursor - 1
		if h.cursor < 0 {
			start = len(rows) - 1
		}
		for i := start; i >= 0; i-- {
			if rows[i].enabled() {
				h.cursor = i
				break
			}
		}
	case ui.KeyEnter:
		if h.cursor < 0 || !rows[h.cursor].enabled() {
			return true
		}
		choice := rows[h.cursor]
		h.chosen = &choice
		return true
	}
	if h.cursor >= 0 {
		h.cursorKey, h.reveal = rows[h.cursor].key, true
	}
	return true
}

func (ch *Chat) historySearchView(c *ui.Context) {
	h := &ch.historySearch
	if h.preview != nil {
		ch.scopedHistoryPreviewView(c)
		return
	}
	ui.Text(c, "搜索").FontSize(theme.FontTitle).TextColor(ch.pal.Text)
	ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).Children(func() {
		if ch.team != nil {
			ui.Text(c, ch.scopedHistoryLabel()).FillWidth().FontSize(theme.FontSecondary).TextColor(ch.pal.Muted).Wrap()
		} else {
			scope := map[bool]string{true: "全部项目", false: "当前项目"}[h.allProjects]
			if textAction(c, ch.pal, "历史项目范围", scope, false, false, false, false).Clicked() {
				h.allProjects = !h.allProjects
				ch.searchHistory(false)
			}
		}
		for _, f := range []struct{ key, label string }{{"active", "活动"}, {"archived", "已归档"}, {"all", "全部"}} {
			selected := orDefault(h.archive, "active") == f.key
			button := textAction(c, ch.pal, "历史筛选 "+f.label, f.label, selected, false, false, false).Role(ui.RoleToggleButton).Checked(selected)
			if selected {
				button.Background(ch.pal.Press).Border(theme.BorderHairline, ch.pal.Accent)
			}
			if button.Clicked() {
				h.archive = f.key
				ch.searchHistory(false)
			}
		}
	})
	search, cleared := ch.navigationSearchInput(c, "history-query")
	if search.Changed() && !cleared {
		// Invalidate in-flight requests immediately, before the debounce expires.
		// Old rows must not remain clickable for a different query.
		h.invalidate()
		h.chosen, h.cursor, h.reveal, h.cursorKey = nil, 0, false, ""
		h.rows, h.next, h.total = nil, -1, 0
		h.loading, h.err, h.pending = false, "", true
		h.errMore = false
		h.due = c.Now().Add(historySearchDebounce)
		ch.navigationSearchList = ui.ListState{}
	}
	if h.pending {
		if !c.Now().Before(h.due) {
			ch.searchHistory(false)
		} else {
			c.After(h.due.Sub(c.Now()))
		}
	}
	if h.loading || h.pending {
		ui.Text(c, "正在读取历史…").TextColor(ch.pal.Muted)
	}
	if h.err != "" {
		message, title, label := h.err, "重试历史搜索", "重试历史搜索"
		if h.errMore {
			message, title, label = "加载更多失败："+h.err, "重试加载更多", "重试加载更多历史会话"
		}
		ui.Text(c, message).TextColor(ch.pal.Danger).Wrap()
		if textAction(c, ch.pal, label, title, false, h.loading, false, false).Clicked() {
			ch.searchHistory(h.errMore)
		}
	}
	if ch.team != nil && !h.loading && !h.pending && h.err == "" && len(h.rows) == 0 {
		ui.Text(c, "当前上下文没有匹配的历史消息").TextColor(ch.pal.Muted).Wrap()
	}
	ch.navigationSearchResultsView(c, search, ch.navigationSearchResults(ch.navigationQuery))
	if h.next >= 0 && len(h.rows) > 0 && !h.errMore {
		if textAction(c, ch.pal, "加载更多历史会话", "加载更多", false, h.loading, false, false).Clicked() {
			ch.searchHistory(true)
		}
	}
}
