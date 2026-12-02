package chat

import (
	"context"
	"errors"
	"strings"

	"sable/internal/business"
	"sable/internal/components"
	"sable/internal/protocol"
)

func (ch *Chat) newSessionWithDraft() {
	if ch.manager == nil {
		ch.NewSession()
		return
	}
	target := ch.manager.Open(ch.projectRoot, "", ch)
	ch.draftDocument()
	target.composer.document, ch.composer.document = ch.composer.document, composerDocument{}
	target.input, target.pending = ch.input, ch.pending
	target.composer.quote, ch.composer.quote = ch.composer.quote, ""
	ch.input, ch.pending = "", nil
	if ch.manager.OnSelect != nil {
		ch.manager.OnSelect(ch, target)
	}
}

// NewSession 新建会话并立即在 sidecar 创建（新 id）。
func (ch *Chat) NewSession() {
	if ch.manager != nil {
		target := ch.manager.Open(ch.projectRoot, "", ch)
		target.FocusComposer()
		if ch.manager.OnSelect != nil {
			ch.manager.OnSelect(ch, target)
		}
		return
	}
	if ch.compacting {
		return
	}
	ch.mu.RLock()
	c := ch.client
	ch.mu.RUnlock()
	if c == nil {
		return
	}
	res, err := c.CreateSession(context.Background(), protocol.SessionRequest{
		ProjectRoot:     ch.projectRoot,
		ProjectTrusted:  ch.trustFor(ch.projectRoot),
		Model:           ch.model,
		ReadOnly:        ch.planMode,
		FullAccess:      ch.fullAccess,
		AttachedDirs:    ch.attachedDirs,
		Vault:           ch.vaultAccess,
		PlanningEnabled: ch.planningEnabled,
		CalendarEnabled: ch.calendarEnabled,
		ThinkingLevel:   ch.thinkingLevel,
		EfficiencyMode:  ch.efficiencyMode,
	})
	if err != nil {
		ch.setErr(err)
		return
	}
	ch.mu.Lock()
	ch.bindSessionLocked(res)
	ch.mu.Unlock()
	ch.messages = nil
	ch.FocusComposer()
	ch.shareFeedback = components.CopyFeedback{}
	ch.markCurrent(res.SessionID, true)
	if ch.OnSessionStarted != nil {
		ch.OnSessionStarted(ch.projectRoot, res.SessionID)
	}
	ch.invalidate()
}

// NewIndependentSession creates a normal conversation in the current working
// directory while keeping it outside project groups in the sidebar.
func (ch *Chat) NewIndependentSession() {
	if ch.manager == nil {
		ch.NewSession()
		return
	}
	target := ch.manager.openModel(ch.projectRoot, "", nil, nil, false)
	group := ""
	target.groupRoot, target.initialGroupPending = &group, true
	ch.manager.updateDirectory(target.projectRoot)
	if ch.manager.Client() != nil {
		ch.manager.prepare(target)
	}
	target.FocusComposer()
	if ch.manager.OnSelect != nil {
		ch.manager.OnSelect(ch, target)
	}
}

// ForkFrom 分叉（R-M2.7）：把 parent 最近上下文（最后一条 user 与
// assistant 消息，各截 2KB）作为本会话首条 prompt 注入。调用前提：
// 本 Chat 已 AttachClient（有会话）。
func (ch *Chat) ForkFrom(parent *Chat) {
	if parent == nil || ch == nil {
		return
	}
	if parent.team != nil {
		ch.setErr(errors.New("Bot 的历史不能分叉到普通会话"))
		return
	}
	var b strings.Builder
	b.WriteString("【分叉会话】以下是父会话的最近上下文，请基于它继续：\n\n")
	lastUser, lastAssistant := "", ""
	for _, m := range parent.messages {
		if m.mine && m.text != "" {
			lastUser = m.text
		}
		if !m.mine && m.text != "" {
			lastAssistant = m.text
		}
	}
	const limit = 2 * 1024
	if lastUser != "" {
		b.WriteString("用户：")
		b.WriteString(truncateRunes(lastUser, limit))
		b.WriteString("\n\n")
	}
	if lastAssistant != "" {
		b.WriteString("助手：")
		b.WriteString(truncateRunes(lastAssistant, limit))
		b.WriteString("\n\n")
	}
	b.WriteString("（请基于以上上下文继续任务。）")
	ch.appendUser("（分叉自父会话）", nil)
	ch.promptCurrent(b.String(), nil)
}

func truncateRunes(s string, limit int) string {
	return business.TruncateChatText(s, limit)
}

// deleteSession 删除一个持久化会话（IT-2；当前会话被删时新建接续）。
func (ch *Chat) deleteSession(id string) {
	if ch.manager != nil {
		ch.manager.deleteSession(ch, ch.projectRoot, id)
		return
	}
	if ch.streaming() {
		return
	}
	ch.mu.RLock()
	c := ch.client
	ch.mu.RUnlock()
	if c == nil {
		return
	}
	go func() {
		if err := c.DeleteSession(context.Background(), protocol.DeleteSessionRequest{
			SessionID: id, ProjectRoot: ch.projectRoot,
		}); err != nil {
			return
		}
		ch.onMain(func() {
			if id == ch.currentSessionID() {
				ch.NewSession()
			}
			ch.refreshSessionsAsync()
		})
	}()
}
func (ch *Chat) openSession(id string) {
	if ch.manager != nil {
		target := ch.manager.OpenConversation(ch.projectRoot, id)
		if target == nil {
			ch.SetStatusError(errors.New("会话项目不匹配"))
			return
		}
		if ch.manager.OnSelect != nil {
			ch.manager.OnSelect(ch, target)
		}
		return
	}
	ch.mu.RLock()
	c := ch.client
	ch.mu.RUnlock()
	if c == nil || ch.streaming() || ch.compacting || id == ch.sessionID {
		return
	}
	res, err := c.CreateSession(context.Background(), protocol.SessionRequest{
		ProjectRoot:     ch.projectRoot,
		ProjectTrusted:  ch.trustFor(ch.projectRoot),
		SessionID:       id,
		AttachedDirs:    ch.attachedDirs,
		Vault:           ch.vaultAccess,
		PlanningEnabled: ch.planningEnabled,
		CalendarEnabled: ch.calendarEnabled,
		EfficiencyMode:  ch.efficiencyMode,
	})
	if err != nil {
		ch.setErr(err)
		return
	}
	ch.mu.Lock()
	ch.bindSessionLocked(res)
	ch.mu.Unlock()
	ch.shareFeedback = components.CopyFeedback{}
	ch.messages = nil
	ch.markCurrent(res.SessionID, true)
	if ch.OnSessionStarted != nil {
		ch.OnSessionStarted(ch.projectRoot, res.SessionID)
	}
	ch.invalidate()
}

// refreshSessions 从 sidecar 拉会话列表。
func (ch *Chat) refreshSessions() {
	ch.mu.RLock()
	c := ch.client
	ch.mu.RUnlock()
	if c == nil {
		ch.onMain(func() { ch.loadingSessions = false })
		return
	}
	list, err := c.ListSessions(context.Background(), protocol.ListSessionsRequest{
		ProjectRoot: ch.projectRoot, Archive: "all",
	})
	ch.onMain(func() {
		ch.loadingSessions = false
		if err != nil {
			ch.directoryError = err.Error()
			return
		}
		ch.directoryError = ""
		metas := make([]sessionMeta, 0, len(list.Sessions))
		for _, info := range list.Sessions {
			meta := sessionMetaFromInfo(info)
			meta.projectRoot = ch.projectRoot
			metas = append(metas, meta)
		}
		ch.setDirectory(metas)
	})
}

// markCurrent 把当前会话置顶标记为 current；onlyCurrent 时为尚未
// 落盘的新会话补一个占位项。
func (ch *Chat) markCurrent(id string, placeholder bool) {
	if id == "" {
		return
	}
	found := false
	for i := range ch.sessions {
		ch.sessions[i].current = ch.sessions[i].id == id
		found = found || ch.sessions[i].current
	}
	ch.archived = false
	for i := range ch.archivedSessions {
		ch.archivedSessions[i].current = ch.archivedSessions[i].id == id
		ch.archived = ch.archived || ch.archivedSessions[i].current
	}
	if placeholder && !found && !ch.archived {
		ch.sessions = append([]sessionMeta{{
			id:      id,
			name:    "新会话",
			current: true,
		}}, ch.sessions...)
	}
}

func (ch *Chat) currentSessionID() string {
	ch.mu.RLock()
	defer ch.mu.RUnlock()
	return ch.sessionID
}

func (ch *Chat) refreshSessionsAsync() {
	if ch.manager != nil {
		ch.onMain(func() { ch.manager.Refresh(ch.projectRoot) })
		return
	}
	go ch.refreshSessions()
}
