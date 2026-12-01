package chat

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"sable/internal/protocol"
)

// RangeViews visits open conversations on the UI dispatcher. Callers that may
// open or remove views while iterating can use the snapshot returned by All.
func (m *Manager) RangeViews(yield func(*Chat) bool) {
	for _, ch := range m.views {
		if !yield(ch) {
			return
		}
	}
}

func (m *Manager) All() []*Chat {
	out := make([]*Chat, 0, len(m.views))
	for ch := range m.RangeViews {
		out = append(out, ch)
	}
	return out
}

func (m *Manager) Contains(ch *Chat) bool { return ch != nil && m.views[ch.sessionID] == ch }

func (m *Manager) deleteSession(source *Chat, root, id string) {
	if target := m.views[id]; target != nil && target.team != nil {
		source.SetStatusError(fmt.Errorf("Bot 专属会话保留运行账本，不能从普通会话入口删除"))
		return
	}
	c := m.Client()
	if c == nil {
		source.SetStatusError(fmt.Errorf("sidecar 未连接"))
		return
	}
	target := m.views[id]
	if target != nil {
		if target.projectRoot != root || target.runActive || target.preparing || target.deleting {
			source.SetStatusError(fmt.Errorf("请先等待会话打开或停止任务，再删除会话"))
			return
		}
		target.deleting = true
	}
	m.refreshGeneration[root]++
	go func() {
		err := c.DeleteSession(context.Background(), protocol.DeleteSessionRequest{SessionID: id, ProjectRoot: root})
		m.dispatch(func() {
			if m.Client() != c {
				return
			}
			if err != nil {
				if target != nil {
					target.deleting = false
				}
				source.SetStatusError(err)
				m.changed()
				return
			}
			delete(m.views, id)
			m.directory[root] = slices.DeleteFunc(m.directory[root], func(s sessionMeta) bool { return s.id == id })
			if target != nil && m.visible[target] && m.OnSelect != nil {
				m.OnSelect(target, m.Open(root, "", nil))
			}
			if m.OnSessionDeleted != nil {
				m.OnSessionDeleted(id)
			}
			delete(m.visible, target)
			m.updateDirectory(root)
			m.Refresh(root)
			m.changed()
		})
	}()
}

func (m *Manager) Show(chats ...*Chat) {
	if len(chats) == len(m.visible) {
		same := true
		for _, ch := range chats {
			if !m.visible[ch] {
				same = false
				break
			}
		}
		if same {
			return
		}
	}
	next := make(map[*Chat]bool)
	for _, ch := range chats {
		if ch != nil {
			next[ch], ch.unread = true, false
			m.updateDirectory(ch.projectRoot)
		}
	}
	for ch := range m.visible {
		if !next[ch] {
			ch.stopMentionFiles()
		}
	}
	m.visible = next
}

func (m *Manager) RefreshAll(primary string) {
	seen := make(map[string]bool)
	var roots []string
	add := func(r string) {
		r = strings.TrimSpace(r)
		if r == "" {
			return
		}
		clean := filepath.Clean(r)
		if !seen[clean] {
			seen[clean] = true
			roots = append(roots, clean)
		}
	}
	add(primary)
	for _, ch := range m.views {
		if ch != nil && ch.team == nil {
			add(ch.projectRoot)
		}
	}
	if m.ProjectRoots != nil {
		for _, r := range m.ProjectRoots() {
			add(r)
		}
	}
	for _, r := range roots {
		m.Refresh(r)
	}
}

func (m *Manager) SetSidebarPreview(enabled bool) {
	if m.sidebarPreview == enabled {
		return
	}
	m.sidebarPreview = enabled
	m.RefreshAll("")
}

// Project details show message summaries independently of the sidebar layout.
func (m *Manager) SetProjectPagePreview(enabled bool) {
	if m.projectPagePreview == enabled {
		return
	}
	m.projectPagePreview = enabled
	if enabled && !m.sidebarPreview {
		m.RefreshAll("")
	}
}

func (m *Manager) archivedRowsFor(primaryRoot string) ([]sessionMeta, bool) {
	primary := ""
	if strings.TrimSpace(primaryRoot) != "" {
		primary = filepath.Clean(primaryRoot)
	}
	seenRoots := make(map[string]bool)
	var roots []string
	addRoot := func(r string) {
		r = strings.TrimSpace(r)
		if r == "" {
			return
		}
		clean := filepath.Clean(r)
		if !seenRoots[clean] {
			seenRoots[clean] = true
			roots = append(roots, clean)
		}
	}
	addRoot(primary)
	if m.ProjectRoots != nil {
		for _, r := range m.ProjectRoots() {
			addRoot(r)
		}
	}
	for r := range m.directory {
		addRoot(r)
	}
	seenIDs := make(map[string]bool)
	var out []sessionMeta
	for _, r := range roots {
		metas := slices.Clone(m.directory[r])
		for _, ch := range m.views {
			if ch == nil || ch.team != nil || filepath.Clean(ch.projectRoot) != r || !ch.archived {
				continue
			}
			if !slices.ContainsFunc(metas, func(s sessionMeta) bool { return s.id == ch.sessionID }) {
				metas = append(metas, sessionMeta{
					projectRoot: r,
					id:          ch.sessionID,
					name:        "新会话",
					modified:    ch.lastActivity,
					archived:    true,
				})
			}
		}
		for _, s := range metas {
			if !s.archived || seenIDs[s.id] {
				continue
			}
			seenIDs[s.id] = true
			s.projectRoot = r
			if primary != "" && r != primary {
				s.historyResult = true
			}
			out = append(out, s)
		}
	}
	slices.SortStableFunc(out, func(a, b sessionMeta) int {
		if n := b.modified.Compare(a.modified); n != 0 {
			return n
		}
		return strings.Compare(a.id, b.id)
	})
	loading := false
	if m.Client() != nil && primary != "" {
		_, loaded := m.directory[primary]
		loading = m.refreshing[primary] > 0 || !loaded
	}
	return out, loading
}

func (m *Manager) Refresh(root string) {
	if strings.TrimSpace(root) != "" {
		root = filepath.Clean(root)
	}
	c := m.Client()
	if c == nil {
		return
	}
	if m.refreshing == nil {
		m.refreshing = make(map[string]int)
	}
	m.refreshing[root]++
	m.refreshGeneration[root]++
	generation := m.refreshGeneration[root]
	preview := m.sidebarPreview || m.projectPagePreview
	m.changed()
	go func() {
		result, err := c.ListSessions(context.Background(), protocol.ListSessionsRequest{ProjectRoot: root, Archive: "all", IncludePreview: preview})
		m.dispatch(func() {
			if m.refreshing[root] > 1 {
				m.refreshing[root]--
			} else {
				delete(m.refreshing, root)
			}
			if m.Client() != c || m.refreshGeneration[root] != generation {
				m.changed()
				return
			}
			if err != nil {
				for _, ch := range m.views {
					if canonicalProject(ch.projectRoot) == canonicalProject(root) {
						ch.directoryError = err.Error()
					}
				}
				m.changed()
				return
			}
			metas := make([]sessionMeta, 0, len(result.Sessions))
			for _, info := range result.Sessions {
				meta := sessionMetaFromInfo(info)
				meta.projectRoot = root
				metas = append(metas, meta)
			}
			m.directory[root] = metas
			for _, ch := range m.views {
				if canonicalProject(ch.projectRoot) == canonicalProject(root) {
					ch.directoryError = ""
				}
			}
			m.updateDirectory(root)
			m.changed()
		})
	}()
}

func (m *Manager) updateDirectory(root string) {
	metas := slices.Clone(m.directory[root])
	for _, ch := range m.views {
		if ch.projectRoot != root || ch.team != nil {
			continue
		}
		i := slices.IndexFunc(metas, func(s sessionMeta) bool { return s.id == ch.sessionID })
		placeholder := i < 0
		if placeholder {
			if ch.history.only {
				continue
			}
			metas = append([]sessionMeta{{id: ch.sessionID, archived: ch.archived, pinned: ch.pinned, groupRoot: ch.groupRoot}}, metas...)
			i = 0
		}
		s := &metas[i]
		s.projectRoot = root
		if ch.lastActivity.After(s.modified) {
			s.modified = ch.lastActivity
		}
		s.running, s.waiting, s.unread, s.outcome = ch.runActive, ch.perm != nil || ch.question != nil, ch.unread, ch.lastOutcome
		if s.firstMessage == "" {
			for _, msg := range ch.messages {
				if msg.mine {
					s.firstMessage = sessionPreview(msg.text)
					break
				}
			}
		}
		if (m.sidebarPreview || m.projectPagePreview) && (!ch.history.only || ch.history.next < 0) && (ch.ready == nil || ch.ready.closed) {
			for i := len(ch.messages) - 1; i >= 0; i-- {
				if text := sessionPreview(ch.messages[i].text); text != "" {
					s.lastMessage = text
					break
				}
			}
		}
		if placeholder && s.firstMessage == "" {
			s.name = "新会话"
		}
		if placeholder && ch.manualSessionName != "" {
			s.name = ch.manualSessionName
		}
	}
	slices.SortStableFunc(metas, func(a, b sessionMeta) int {
		if n := b.modified.Compare(a.modified); n != 0 {
			return n
		}
		if a.id < b.id {
			return -1
		}
		if a.id > b.id {
			return 1
		}
		return 0
	})
	for _, ch := range m.views {
		if ch.projectRoot != root {
			continue
		}
		ch.setDirectory(metas)
	}
}

// Both sidebar modes and the archive use the same ordered directory snapshot.
func (ch *Chat) setDirectory(metas []sessionMeta) {
	ch.sessions, ch.archivedSessions = nil, nil
	id := ch.currentSessionID()
	for _, s := range metas {
		s.current = s.id == id
		if s.current {
			ch.archived = s.archived
			ch.pinned = s.pinned
			ch.groupRoot = s.groupRoot
		}
		if s.archived {
			ch.archivedSessions = append(ch.archivedSessions, s)
		} else {
			ch.sessions = append(ch.sessions, s)
		}
	}
}

func (ch *Chat) hasBackgroundActivity() bool {
	return ch.runActive || ch.AwaitingUser() || ch.unread || ch.AwaitingRunReconciliation()
}

// BackgroundTaskCount reads the same activity as the directory without sorting
// or resolving conversation titles on every sidebar frame.
func (ch *Chat) BackgroundTaskCount() int {
	count := 0
	if ch.manager != nil {
		for _, view := range ch.manager.views {
			if view.hasBackgroundActivity() {
				count++
			}
		}
	}
	return count
}

func (m *Manager) backgroundRows() []sessionMeta {
	var rows []sessionMeta
	for _, ch := range m.views {
		if !ch.hasBackgroundActivity() {
			continue
		}
		description := ch.projectRoot
		if ch.team != nil {
			switch {
			case ch.team.binding.Kind == "group":
				description = "群聊 · " + orDefault(ch.team.binding.GroupName, "未命名群聊")
			case ch.team.binding.AutomationTask != "":
				description = "定时任务"
			default:
				description = "Bot 会话"
			}
		}
		rows = append(rows, sessionMeta{id: ch.sessionID, projectRoot: ch.projectRoot, name: ch.currentTitle(),
			firstMessage: description, running: ch.runActive, waiting: ch.perm != nil || ch.question != nil,
			archived: ch.archived, unresolved: ch.AwaitingRunReconciliation(), unread: ch.unread, outcome: ch.lastOutcome, modified: ch.lastActivity, teamSession: ch.team != nil})
	}
	slices.SortStableFunc(rows, func(a, b sessionMeta) int { return b.modified.Compare(a.modified) })
	return rows
}

func sessionPreview(text string) string {
	r := []rune(strings.Join(strings.Fields(text), " "))
	if len(r) > 200 {
		return string(r[:200]) + "…"
	}
	return string(r)
}

func canonicalProject(root string) string {
	if real, err := filepath.EvalSymlinks(root); err == nil {
		return filepath.Clean(real)
	}
	return filepath.Clean(root)
}

// UpdateProjectTrust reopens idle ordinary sessions against the new trust policy.
func (m *Manager) UpdateProjectTrust(root string) {
	for _, ch := range m.All() {
		if ch.team == nil && canonicalProject(ch.projectRoot) == canonicalProject(root) {
			m.prepare(ch)
		}
	}
}

func (m *Manager) ProjectTrustBusy(root string) bool {
	for _, ch := range m.All() {
		if ch.team == nil && canonicalProject(ch.projectRoot) == canonicalProject(root) && (ch.streaming() || ch.preparing || ch.compacting) {
			return true
		}
	}
	return false
}
