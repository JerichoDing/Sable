package chat

import (
	"context"
	"fmt"
	"strings"
	"time"

	"sable/internal/business"
	"sable/internal/protocol"
)

// onPermissionRequest 挂起权限确认（UI 弹窗）。
func (ch *Chat) onPermissionRequest(e protocol.Event) {
	ch.perm = &permissionRequest{
		id:        e.RequestID,
		toolName:  e.ToolName,
		toolInput: e.ToolInput,
	}
}

// onQuestionRequest 挂起 AskUser 提问（UI 横幅）。
func (ch *Chat) onQuestionRequest(e protocol.Event) {
	ch.question = &pendingQuestion{id: e.QuestionID, questions: e.Questions}
	ch.qsel = nil // a new request always starts unanswered
}

// cancelQuestion 取消挂起提问（回合结束/会话终止；sidecar flush 已
// 把工具结果标记为取消，UI 只需收尾）。
func (ch *Chat) cancelQuestion() {
	if ch.question == nil {
		return
	}
	ch.question = nil
	ch.qsel = nil
	ch.messages = append(ch.messages, &message{
		id: ch.next(), text: "（提问已取消）", done: true,
	})
}

// onAgentEnd 回合终态：非重试的 agent-end 表示本次 prompt 结束——
// 若仍有挂起提问（abort 场景），收尾为已取消气泡。
func (ch *Chat) onAgentEnd(e protocol.Event) {
	if e.WillRetry {
		return
	}
	ch.queueSteering, ch.queueFollowUp = 0, 0
	ch.cancelQuestion()
}

// resolveQuestion 提交用户选择（UI 横幅调用）。
func (ch *Chat) resolveQuestion(answers map[string]string) {
	q := ch.question
	ch.question = nil
	ch.qsel = nil
	if ch.manager != nil {
		ch.manager.updateDirectory(ch.projectRoot)
	}
	if q == nil {
		return
	}
	ch.mu.RLock()
	c := ch.client
	sid := ch.sessionID
	ch.mu.RUnlock()
	if c == nil {
		return
	}
	go func() {
		_ = c.ResolveQuestion(context.Background(), protocol.ResolveQuestionRequest{
			SessionID: sid, QuestionID: q.id, Answers: answers,
		})
	}()
}

// resolvePermission 裁决（UI 按钮调用）。
func (ch *Chat) resolvePermission(choice business.PermissionDecision) {
	p := ch.perm
	ch.perm = nil
	if ch.manager != nil {
		ch.manager.updateDirectory(ch.projectRoot)
	}
	if p == nil {
		return
	}
	ch.mu.RLock()
	c := ch.client
	sid := ch.sessionID
	ch.mu.RUnlock()
	if c == nil {
		return
	}
	req := choice.Request(sid, p.id)
	go func() { _ = c.ResolvePermission(context.Background(), req) }()
}

// onMessageStart：assistant 新占位；user echo 去重（本地已加）。
func (ch *Chat) onMessageStart(e protocol.Event) {
	if e.Role == "user" {
		return
	}
	if ch.manager != nil && len(ch.messages) > 0 {
		last := ch.messages[len(ch.messages)-1]
		if !last.mine && !last.done && last.text == "" && last.thinking == "" && len(last.tools) == 0 {
			return
		}
	}
	ch.messages = append(ch.messages, ch.newReply())
}

// newReply 建 assistant 占位（记录模型与时刻，供消息头显示）。
func (ch *Chat) newReply() *message {
	return &message{id: ch.next(), turn: ch.retryConfig(), model: orDefault(ch.sessionModel, ch.model), at: time.Now()}
}

// onDelta 追加流式文本到当前 assistant 消息。
func (ch *Chat) onDelta(e protocol.Event) {
	if m := ch.streamingReply(); m != nil {
		m.text += e.Text
	}
}

// onThinking 追加思考文本。
func (ch *Chat) onThinking(e protocol.Event) {
	if m := ch.streamingReply(); m != nil {
		m.thinking += e.Text
	}
}

// onSkillActivated 记录本回合实时激活的 Skill（显式或自主读取，按 slug 去重）。
func (ch *Chat) onSkillActivated(e protocol.Event) {
	if len(e.Activations) == 0 {
		return
	}
	m := ch.streamingReply()
	if m == nil && len(ch.messages) > 0 {
		last := ch.messages[len(ch.messages)-1]
		if !last.mine {
			m = last
		}
	}
	if m == nil {
		m = ch.newReply()
		ch.messages = append(ch.messages, m)
	}
	for _, act := range e.Activations {
		if act.Slug == "" {
			continue
		}
		found := false
		for i := range m.skillActivations {
			if m.skillActivations[i].Slug == act.Slug && m.skillActivations[i].Source == act.Source {
				found = true
				break
			}
		}
		if !found {
			m.skillActivations = append(m.skillActivations, act)
		}
	}
}

// onToolStart 记工具卡片（挂在当前 assistant 消息；无占位则补）。
func (ch *Chat) onToolStart(e protocol.Event) {
	m := ch.streamingReply()
	if m == nil {
		m = ch.newReply()
		ch.messages = append(ch.messages, m)
	}
	tc := &toolCall{
		id: e.ToolCallID, name: e.ToolName, input: e.ToolInput, state: toolRunning,
	}
	if !e.Replay {
		tc.startedAt = ch.now()
	}
	m.tools = append(m.tools, tc)
	if isShellTool(e.ToolName) {
		if sink := ch.agentOutputSink(); sink != nil && !e.Replay && !ch.history.only {
			sink.Start(ch.eventSessionID(e), e.ToolCallID, shellCommand(e.ToolInput))
		}
	}
}

func (ch *Chat) onToolUpdate(e protocol.Event) {
	if tc := ch.findTool(e.ToolCallID); tc != nil {
		if e.ToolInput != "" && e.ToolInput != "{}" {
			tc.input = e.ToolInput
		}
		name := e.ToolName
		if name == "" {
			name = tc.name
		}
		if isShellTool(name) {
			out := shellToolOutput(e.ToolResult)
			tc.result, tc.truncated = out.Text, out.Truncated
			if sink := ch.agentOutputSink(); sink != nil && !e.Replay && !ch.history.only {
				sink.Update(ch.eventSessionID(e), e.ToolCallID, out.Text, out.Truncated)
			}
		} else {
			tc.result = e.ToolResult
		}
	}
}

func (ch *Chat) onToolEnd(e protocol.Event) {
	if tc := ch.findTool(e.ToolCallID); tc != nil {
		name := e.ToolName
		if name == "" {
			name = tc.name
		}
		if isShellTool(name) {
			out := shellToolOutput(e.ToolResult)
			tc.result, tc.truncated = out.Text, out.Truncated
			if sink := ch.agentOutputSink(); sink != nil && !e.Replay && !ch.history.only {
				errText := ""
				if e.ToolIsError {
					errText = out.Text
				}
				sink.Finish(ch.eventSessionID(e), e.ToolCallID, out.Text, e.ToolIsError, out.Truncated, errText)
			}
		} else {
			tc.result = e.ToolResult
		}
		if e.ToolIsError {
			tc.state = toolError
		} else {
			tc.state = toolDone
		}
		if !tc.startedAt.IsZero() && !e.Replay {
			if d := ch.now().Sub(tc.startedAt); d > 0 {
				tc.duration = d
			}
		}
	}
}

func (ch *Chat) now() time.Time {
	if ch.clock != nil {
		return ch.clock()
	}
	return time.Now()
}

func (ch *Chat) agentOutputSink() AgentOutputSink {
	ch.mu.RLock()
	defer ch.mu.RUnlock()
	return ch.agentOutput
}

func (ch *Chat) eventSessionID(e protocol.Event) string {
	if e.SessionID != "" {
		return e.SessionID
	}
	return ch.currentSessionID()
}

// onMessageEnd 用全文兜底（协议带完整文本）。role=user 是实时 echo
// （本地已有同文本消息，跳过）或历史回放（本地没有，补一条完成态）。
func (ch *Chat) onMessageEnd(e protocol.Event) {
	applyTime := func(m *message) {
		if e.EntryID != "" {
			m.entryID = e.EntryID
		}
		if e.MessageTS > 0 {
			m.at = time.UnixMilli(e.MessageTS)
		} else if e.Replay || strings.HasPrefix(e.MessageID, "hist-") {
			m.at = time.Time{}
		}
	}
	if e.Role == "user" {
		if ch.retryUser != nil && !e.Replay && !strings.HasPrefix(e.MessageID, "hist-") {
			ch.retryUser = nil
			return
		}
		last := ch.lastUser()
		replay := e.Replay || strings.HasPrefix(e.MessageID, "hist-")
		visibleText := e.Text
		if e.Presentation != nil {
			visibleText = e.Presentation.Text
		}
		matches := last != nil && last.text == visibleText && last.quote == e.Quote
		if !replay && !matches && last != nil && len(last.files) > 0 {
			// Pi echoes text attachments inside the prompt. Keep the local row and its previewable files.
			prompt, _ := buildPromptPayload(last.text, last.files)
			matches = strings.TrimSpace(prompt) == strings.TrimSpace(e.Text) && last.quote == e.Quote
		}
		if last != nil && e.EntryID != "" && last.entryID != "" && e.EntryID != last.entryID {
			matches = false
		}
		if replay || !matches {
			ch.appendQuotedUser(visibleText, presentationFiles(e.Presentation, e.Images), e.Quote)
		}
		if m := ch.lastUser(); m != nil {
			if e.Presentation != nil {
				m.automationSource = e.Presentation.AutomationSource
				m.automationName = e.Presentation.AutomationName
			}
			applyTime(m)
		}
		return
	}
	if m := ch.streamingReply(); m != nil {
		applyTime(m)
		if e.Text != "" {
			m.text = e.Text
		}
		if e.Replay && e.ReplyModel != "" {
			m.model = e.ReplyModel
			m.turn = retryConfiguration{}
			if a := e.ReplyAttempt; a != nil {
				m.turn = retryConfiguration{m.model, a.Thinking, a.Tier, a.Plan, a.FullAccess}
			}
		}
		if e.Replay && e.Outcome == "failed" {
			m.failure = ch.failureFor(e, m)
		} else if e.Replay && e.Outcome == "succeeded" && e.ReplyToEntryID != "" {
			ch.markAttemptRecovered(nil, e.ReplyToEntryID)
		}
		if ch.manager != nil {
			m.done = true
		}
	}
}

// onSessionEnd 收尾当前流式消息。
func (ch *Chat) onSessionEnd(e protocol.Event) {
	var m *message
	if n := len(ch.messages); n > 0 && !ch.messages[n-1].mine {
		m = ch.messages[n-1]
	}
	if e.Outcome == "failed" || e.Error != "" {
		if m == nil {
			m = ch.newReply()
			ch.messages = append(ch.messages, m)
		}
		m.failure = ch.failureFor(e, m)
		ch.latestFailure = m.failure
		if m.failure.category == "鉴权失败" {
			ch.authFailedModel = m.model
		}
	} else if e.Outcome == "succeeded" && ch.activeAttemptUser != nil {
		ch.markAttemptRecovered(ch.activeAttemptUser, "")
	} else if e.Outcome == "cancelled" && m != nil {
		m.text += "\n\n已停止"
	}
	if m != nil {
		m.done = true
	}
	ch.retryUser, ch.activeAttemptUser = nil, nil
	ch.contextUsageRatio, ch.sessionCostUSD = e.ContextUsageRatio, e.SessionCostUSD
	if ch.manager == nil {
		ch.stopping = false
		ch.applyNextModel()
	}
	ch.cancelQuestion() // 会话终止：挂起提问一并收尾
	ch.perm = nil
	ch.refreshSessionsAsync()
}

func (ch *Chat) onCompactionStart(e protocol.Event) {
	ch.compacting = true
	ch.compactionNotice = "正在压缩上下文…"
}

func (ch *Chat) onCompactionEnd(e protocol.Event) {
	ch.compacting = false
	if e.CompactionAborted || e.Error != "" || e.CompactionSummary == "" {
		if e.Error != "" {
			ch.compactionNotice = "压缩失败：" + e.Error
		} else if e.CompactionAborted {
			ch.compactionNotice = "压缩已取消"
		}
		return
	}
	ch.applyCompactionResult(e.SessionID, protocol.CompactionResult{
		Summary:              e.CompactionSummary,
		FirstKeptEntryID:     e.FirstKeptEntryID,
		TokensBefore:         e.TokensBefore,
		EstimatedTokensAfter: e.EstimatedTokensAfter,
		Details:              e.CompactionDetails,
	}, e.CompactionReason)
}

func (ch *Chat) applyCompactionResult(sessionID string, result protocol.CompactionResult, reason string) {
	key := sessionID + "\\x00" + result.FirstKeptEntryID + "\\x00" + result.Summary
	ch.compacting = false
	ch.compactionNotice = fmt.Sprintf("已压缩上下文（约 %d → %d tokens）", result.TokensBefore, result.EstimatedTokensAfter)
	if key == ch.compactionKey {
		return
	}
	ch.compactionKey = key
	if ch.OnCompaction != nil {
		ch.OnCompaction(CompactionCheckpoint{
			SessionID:            sessionID,
			ProjectRoot:          ch.projectRoot,
			WorkbenchDir:         ch.workbenchDir,
			Reason:               reason,
			CreatedAt:            time.Now(),
			Summary:              result.Summary,
			FirstKeptEntryID:     result.FirstKeptEntryID,
			TokensBefore:         result.TokensBefore,
			EstimatedTokensAfter: result.EstimatedTokensAfter,
			Details:              result.Details,
		})
	}
}

func (ch *Chat) findTool(id string) *toolCall {
	for i := len(ch.messages) - 1; i >= 0; i-- {
		for _, tc := range ch.messages[i].tools {
			if tc.id == id {
				return tc
			}
		}
	}
	return nil
}

// streamingReply 找最后一条未完成的 assistant 消息。
func (ch *Chat) streamingReply() *message {
	for i := len(ch.messages) - 1; i >= 0; i-- {
		if !ch.messages[i].mine {
			return ch.messages[i]
		}
	}
	return nil
}
