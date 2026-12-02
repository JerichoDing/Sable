package chat

import (
	"context"
	"fmt"

	"github.com/egoist/mygo/ui"
	"sable/internal/orchestration/queue"
	"sable/internal/protocol"
)

func (m *Manager) enqueue(e managedEvent) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.events = append(m.events, e)
	schedule := !m.scheduled
	m.scheduled = true
	m.mu.Unlock()
	if schedule {
		m.dispatch(m.drain)
	}
}

func (m *Manager) drain() {
	m.mu.Lock()
	batch := m.events
	m.events, m.scheduled = nil, false
	closed := m.closed
	m.mu.Unlock()
	if closed {
		return
	}
	for _, item := range batch {
		if m.Client() != item.client {
			continue
		}
		if item.disconnected {
			m.disconnect(item.client)
			continue
		}
		e := item.event
		ch := m.views[e.SessionID]
		if ch != nil {
			if !e.Replay && e.RunID == "" {
				switch e.Type {
				case protocol.EventAgentStart, protocol.EventAgentEnd, protocol.EventSkillActivated, protocol.EventPermissionRequest, protocol.EventQuestionRequest, protocol.EventMessageStart, protocol.EventMessageDelta, protocol.EventMessageEnd, protocol.EventThinkingDelta, protocol.EventToolStart, protocol.EventToolUpdate, protocol.EventToolEnd, protocol.EventSessionEnd:
					continue
				}
			}
			if e.RunID != "" && (e.RunID != ch.runID || !ch.runActive) {
				continue
			}
		}
		if !e.Replay && m.OnSessionEvent != nil {
			m.OnSessionEvent(e)
		}
		if e.Type == protocol.EventMemoryChanged || e.Type == protocol.EventPlanningChanged || e.Type == protocol.EventResourcesChanged {
			if m.OnResourceChanged != nil {
				m.OnResourceChanged(e)
			}
			continue
		}
		if e.Type == protocol.EventSessionTitleChanged {
			m.Refresh(e.ProjectRoot)
			continue
		}
		if ch == nil {
			if !e.Replay && e.Type == protocol.EventSessionEnd {
				m.teamChanged()
			}
			continue
		}
		if e.Replay && ch.ready != nil {
			ch.ready.received++
		}
		if e.Replay && ch.ignoreReplay {
			m.finishReplay(ch)
			continue
		}
		if e.Type == protocol.EventSessionEnd {
			if e.Replay {
				m.finishReplay(ch)
				continue
			}
			if ch.runActive {
				m.finishRun(ch, e)
			}
			continue
		}
		if e.Replay && ch.history.resuming {
			ch.messages = nil
			ch.list = ui.ListState{}
			ch.history.resuming = false
		}
		// Legacy replay emits thinking/tools followed by message-end, without a
		// message-start. Assemble each historical assistant message independently.
		if e.Replay && (e.Type == protocol.EventThinkingDelta || e.Type == protocol.EventToolStart ||
			(e.Type == protocol.EventMessageEnd && e.Role == "assistant")) {
			if len(ch.messages) == 0 || ch.messages[len(ch.messages)-1].mine || ch.messages[len(ch.messages)-1].done {
				ch.messages = append(ch.messages, ch.newReply())
			}
		}
		ch.handleEvent(e)
		if e.Replay {
			m.finishReplay(ch)
		}
		if e.Type == protocol.EventPermissionRequest || e.Type == protocol.EventQuestionRequest || ((m.sidebarPreview || m.projectPagePreview) && e.Type == protocol.EventMessageEnd && !e.Replay) {
			m.updateDirectory(ch.projectRoot)
		}
	}
	m.changed()
}

func (m *Manager) finishRun(ch *Chat, e protocol.Event) {
	if !ch.runActive || e.RunID != ch.runID {
		return
	}
	ch.runActive, ch.stopping, ch.lastOutcome = false, false, e.Outcome
	if ch.team != nil {
		ch.team.run.ID, ch.team.run.State = e.RunID, e.Outcome
		m.teamChanged()
	}
	if ch.runCancel != nil {
		ch.runCancel()
		ch.runCancel = nil
	}
	ch.unread = !m.visible[ch]
	ch.onSessionEnd(e)
	for _, msg := range ch.messages {
		msg.done = true
		for _, tool := range msg.tools {
			if tool.state == toolRunning {
				tool.state = toolError
			}
		}
	}
	ch.perm = nil
	ch.applyNextModel()
	if ch.Queue != nil && ch.sessionID != "" {
		ch.Queue.OnSessionEnd(ch.sessionID, e.RunID, e.Outcome)
	}
	m.updateDirectory(ch.projectRoot)
	if result := m.backgroundResults[e.RunID]; result != nil {
		delete(m.backgroundResults, e.RunID)
		result <- RunCompletion{ProjectRoot: ch.projectRoot, SessionID: ch.sessionID, RunID: e.RunID, Outcome: e.Outcome, Error: e.Error}
	}
	if m.OnRunFinished != nil {
		m.OnRunFinished(RunCompletion{ProjectRoot: ch.projectRoot, SessionID: ch.sessionID,
			RunID: e.RunID, Title: ch.currentTitle(), Outcome: e.Outcome, Error: e.Error})
	}
}

func (m *Manager) disconnect(c Client) {
	m.mu.Lock()
	if m.client != c {
		m.mu.Unlock()
		return
	}
	m.client = nil
	m.mu.Unlock()
	if m.OnDisconnected != nil {
		m.OnDisconnected()
	}
	for _, ch := range m.views {
		ch.mu.Lock()
		ch.bindClientLocked(nil)
		ch.connecting, ch.connErr = false, "sidecar 连接已断开；任务不会自动重跑"
		ch.preparing, ch.deleting = false, false
		ch.mu.Unlock()
		if ch.modelChanging {
			ch.modelChanging, ch.modelUncertain = false, true
			ch.modelChangeEpoch++
		}
		if ch.compacting {
			ch.compacting, ch.compactionNotice = false, "压缩被连接中断；可重连后检查历史"
		}
		m.finishReady(ch, fmt.Errorf("sidecar 连接已断开"))
		if ch.runActive {
			m.finishRun(ch, protocol.Event{SessionID: ch.sessionID, RunID: ch.runID,
				Outcome: "interrupted", Error: "连接中断，已保留收到的输出"})
		}
		// History RPCs may still complete after the transport closes. Release
		// their controls now and invalidate those results without losing drafts
		// or the last successfully loaded transcript/search results.
		if ch.history.loading {
			ch.history.generation++
			ch.history.loading = false
			ch.history.err = "历史读取被连接中断；请重连后重试"
		}
		if h := &ch.historySearch; h.loading || h.pending {
			h.invalidate()
			h.loading, h.pending = false, false
			h.err = "历史搜索被连接中断；请重连后重试"
		}
		ch.perm = nil
		ch.cancelQuestion()
	}
	_ = c.Close()
}

func (m *Manager) submit(ch *Chat, req protocol.PromptRequest, ctx context.Context) {
	if ch.team != nil {
		m.submitTeam(ch, req, ctx)
		return
	}
	ready := ch.ready
	usedModel := ch.sessionModel
	submitted := ch.submittedDraft
	accepted, archiveDone := m.trackPromptAcceptance(req.SessionID)
	// Only a message sent from an already archived conversation restores it.
	// A later explicit archive action must not be undone by a slow prompt.
	restoreArchived := ch.archived || archiveDone != nil
	archiveRevision := m.archiveRevision[req.SessionID]
	go func() {
		var err error
		select {
		case <-ready.done:
			err = ready.err
		case <-ctx.Done():
			err = ctx.Err()
		}
		if err == nil {
			err = waitArchiveAcceptance(ctx, archiveDone)
		}
		if err == nil {
			if c := m.Client(); c != nil {
				err = c.Prompt(ctx, req)
			} else {
				err = fmt.Errorf("sidecar 未连接")
			}
		}
		// A later archive choice must reach the sidecar after this prompt's
		// acceptance, which itself restores archived sessions.
		m.finishPromptAcceptance(req.SessionID, accepted)
		if err == nil {
			m.dispatch(func() {
				ch.recordAcceptedModel(usedModel)
				if restoreArchived && ch.archived && !m.archiving[req.SessionID] && m.archiveRevision[req.SessionID] == archiveRevision {
					m.archiveSession(ch, ch.projectRoot, req.SessionID, false, nil)
				} else {
					m.Refresh(ch.projectRoot)
				}
			})
		}
		if err != nil {
			m.dispatch(func() {
				if submitted != nil && ch.runActive && req.RunID == ch.runID && ctx.Err() == nil {
					ch.restoreDraft(submitted.document)
					ch.pending = append(submitted.files, ch.pending...)
					if ch.composer.quote == "" {
						ch.composer.quote = submitted.quote
					}
				}
				outcome := "failed"
				message := err.Error()
				if ctx.Err() != nil {
					outcome, message = "cancelled", ""
				}
				m.finishRun(ch, protocol.Event{Type: protocol.EventSessionEnd, SessionID: req.SessionID,
					RunID: req.RunID, Outcome: outcome, Error: message})
				m.changed()
			})
		}
	}()
}

// DispatchQueued starts a queued deferred message through the active Chat UI
// state for sessionID, returning queue.ErrRunNotActive when unavailable or busy.
func (m *Manager) DispatchQueued(ctx context.Context, sessionID string, item queue.QueuedMessage) (string, error) {
	if sessionID == "" {
		return "", queue.ErrRunNotActive
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	m.mu.Lock()
	closed := m.closed
	m.mu.Unlock()
	if closed {
		return "", queue.ErrRunNotActive
	}
	type dispatchResult struct {
		runID string
		err   error
	}
	done := make(chan dispatchResult, 1)
	m.dispatch(func() {
		ch := m.views[sessionID]
		if ch == nil {
			done <- dispatchResult{err: queue.ErrRunNotActive}
			return
		}
		runID, err := ch.startQueuedRun(item)
		done <- dispatchResult{runID: runID, err: err}
	})
	select {
	case res := <-done:
		return res.runID, res.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// AbortRunForInterrupt aborts the active run for an urgent cut-in queued
// message without marking a user stop so finishRun still promotes the queue.
func (m *Manager) AbortRunForInterrupt(ctx context.Context, sessionID, runID string) error {
	if sessionID == "" {
		return queue.ErrRunNotActive
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	closed := m.closed
	m.mu.Unlock()
	if closed {
		return queue.ErrRunNotActive
	}
	type abortInfo struct {
		client Client
		runID  string
		err    error
	}
	done := make(chan abortInfo, 1)
	m.dispatch(func() {
		ch := m.views[sessionID]
		if ch == nil || !ch.runActive {
			done <- abortInfo{err: queue.ErrRunNotActive}
			return
		}
		if runID != "" && ch.runID != "" && ch.runID != runID {
			done <- abortInfo{err: queue.ErrRunNotActive}
			return
		}
		ch.mu.RLock()
		c := ch.client
		ch.mu.RUnlock()
		if c == nil {
			c = m.Client()
		}
		if c == nil {
			done <- abortInfo{err: queue.ErrRunNotActive}
			return
		}
		activeRunID := ch.runID
		if activeRunID == "" {
			activeRunID = runID
		}
		if ch.runCancel != nil {
			ch.runCancel()
		}
		done <- abortInfo{client: c, runID: activeRunID}
	})
	select {
	case res := <-done:
		if res.err != nil {
			return res.err
		}
		return res.client.Abort(ctx, protocol.AbortRequest{
			SessionID: sessionID,
			RunID:     res.runID,
		})
	case <-ctx.Done():
		return ctx.Err()
	}
}
