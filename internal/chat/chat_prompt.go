package chat

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui/richtext"

	"sable/internal/business"
	"sable/internal/orchestration/queue"
	"sable/internal/protocol"
)

// RunPrompt 供自动化等外部触发（R-M3.3）：主线程新建会话 + 本地
// 用户消息 + 占位，prompt 异步下发（与手动发送同路径）。
func (ch *Chat) RunPrompt(text string) error {
	if ch.team != nil {
		return errors.New("团队自动化必须通过 Bot 调度入口执行")
	}
	if ch.manager != nil {
		ch.onMain(func() {
			target := ch.manager.Open(ch.projectRoot, "", ch)
			target.appendUser(text, nil)
			target.promptCurrent(text, nil)
		})
		return nil
	}
	ch.mu.RLock()
	c := ch.client
	ch.mu.RUnlock()
	if c == nil {
		return errors.New("sidecar 未连接")
	}
	done := make(chan error, 1)
	ch.onMain(func() {
		ch.NewSession()
		ch.appendUser(text, nil)
		ch.promptCurrent(text, nil)
		done <- nil
	})
	select {
	case err := <-done:
		return err
	case <-time.After(15 * time.Second):
		return errors.New("自动化触发超时（UI 忙）")
	}
}

// SendPrompt submits to this already registered model (automation/fork); the
// manager holds delivery until create/restore has completed.
func (ch *Chat) SendPrompt(text string) {
	if ch.history.only || ch.streaming() || ch.deleting || ch.modelChanging || ch.teamBlocked() || ch.isQueuedConversation() {
		return
	}
	ch.takeOverAutomation()
	ch.appendUser(text, nil)
	ch.promptCurrent(text, nil)
}

func (ch *Chat) SetStatusError(err error) { ch.setErr(err) }

// SetActionError reports a failed UI action without changing connection state.
func (ch *Chat) SetActionError(err error) {
	if err == nil {
		return
	}
	if ch.OnActionError != nil {
		ch.OnActionError(err)
		return
	}
	ch.composer.notice = err.Error()
	ch.invalidate()
}

// SetDefaultModel 仅设置后续新会话的默认值，不在渠道页点击时同步 RPC，
// 也不改变当前 session 的实际模型与消息头。模型下拉有独立的空会话即时切换语义。
func (ch *Chat) SetDefaultModel(id string) {
	if ch.team != nil {
		return
	}
	ch.model = id
	ch.invalidate()
}

// Plan mode changes the tool registry for this conversation while it is idle.
func (ch *Chat) togglePlan() {
	ch.setExecutionMode(!ch.planMode, false)
}

func (ch *Chat) setExecutionMode(plan, fullAccess bool) {
	if ch.isQueuedConversation() || ch.hasQueuedModelWork() || ch.attachmentReadPending() || ch.streaming() || ch.runActive || ch.compacting || ch.preparing || ch.modelChanging || ch.history.only || ch.deleting {
		return
	}
	if ch.planMode == plan && ch.fullAccess == fullAccess {
		return
	}
	ch.planMode, ch.fullAccess = plan, fullAccess
	if ch.team == nil {
		if ch.manager != nil {
			ch.manager.prepare(ch)
		} else {
			ch.newSessionWithDraft()
		}
	}
	ch.invalidate()
}

// lastUser 取最后一条用户消息。
func (ch *Chat) lastUser() *message {
	for i := len(ch.messages) - 1; i >= 0; i-- {
		if ch.messages[i].mine {
			return ch.messages[i]
		}
	}
	return nil
}

func (ch *Chat) ToggleEfficiencyMode() {
	if ch.team != nil {
		return
	}
	ch.efficiencyMode = !ch.efficiencyMode
	ch.compactionNotice = map[bool]string{true: "效率模式已开启（新会话生效）", false: "效率模式已关闭（新会话生效）"}[ch.efficiencyMode]
	ch.invalidate()
}

func (ch *Chat) ThinkingLevel() string { return ch.thinkingLevel }
func (ch *Chat) EfficiencyMode() bool  { return ch.efficiencyMode }

// Compact 请求手动压缩。SDK 会先中止当前 Agent 回合，因此 UI 只在
// 当前 Chat 空闲时允许调用；恢复和下一轮上下文仍由 SDK 管理。
func (ch *Chat) Compact(customInstructions string) {
	if ch.teamBlocked() {
		return
	}
	if ch.history.only {
		return
	}
	if ch.streaming() || ch.compacting {
		return
	}
	ch.mu.RLock()
	c, sid := ch.client, ch.sessionID
	ch.mu.RUnlock()
	if c == nil || sid == "" {
		return
	}
	ch.compacting = true
	ch.compactionNotice = "正在压缩上下文…"
	ch.invalidate()
	ch.launchUIWork(func() {
		result, err := c.CompactSession(context.Background(), protocol.CompactSessionRequest{
			SessionID: sid, CustomInstructions: customInstructions,
		})
		ch.onMain(func() {
			if ch.currentSessionID() != sid {
				return
			}
			if err != nil {
				ch.compacting = false
				ch.compactionNotice = "压缩失败：" + err.Error()
				ch.invalidate()
				return
			}
			// 正常路径由 compaction-end 事件先落 checkpoint；若事件因
			// 断连/拥塞缺失，RPC 响应仍是可幂等应用的 fallback。
			ch.applyCompactionResult(sid, result, "manual")
			ch.invalidate()
		})
	})
}

// ---------------------------------------------------------------------------
// 发送 / 停止 / 重发
// ---------------------------------------------------------------------------

// send 提交输入（主线程）。/stress 走本地压测流。
type submittedComposerDraft struct {
	document richtext.Text
	files    []attachment
	quote    string
}

func (ch *Chat) send() {
	if ch.queueMode() {
		if ch.sendPreconditions().DraftReady() {
			ch.enqueueDraft()
		}
		return
	}
	if !ch.canSend() {
		return
	}
	text := strings.TrimSpace(ch.input)
	ch.takeOverAutomation()
	files := ch.pending
	quote := ch.composer.quote
	draft := ch.draftDocument().Text()
	ch.clearSubmittedDraft()
	ch.list.ScrollToEnd()
	ch.appendQuotedUser(text, files, quote)

	if text == "/stress" && len(files) == 0 && ch.team == nil {
		go ch.stressFeed()
		return
	}
	ch.submittedDraft = &submittedComposerDraft{draft, slices.Clone(files), quote}
	ch.submitPrompt(text, files, draft, quote)
	ch.submittedDraft = nil
}

// enqueueDraft pushes the user's draft into Go's Deferred Queue while a run is
// active so pressing Enter never drops or double-queues messages.
func (ch *Chat) enqueueDraft() {
	sid := ch.currentSessionID()
	full, images := buildPromptPayload(strings.TrimSpace(ch.input), ch.pending)
	var planCtx string
	if ch.PlanningContextFor != nil {
		planCtx = ch.PlanningContextFor(full)
	}
	var vaultCtx *protocol.VaultUserContext
	if ch.VaultContextFor != nil {
		vaultCtx = ch.VaultContextFor()
	}
	skillMentions := business.ExtractSkillMentions(full)
	if _, _, err := ch.Queue.Enqueue(sid, queue.QueuedMessage{
		Text:            full,
		Quote:           ch.composer.quote,
		Images:          images,
		Presentation:    messagePresentation(strings.TrimSpace(ch.input), ch.pending),
		PlanningContext: planCtx,
		VaultContext:    vaultCtx,
		SkillMentions:   skillMentions,
		RolePurpose:     ch.RolePurpose(),
	}); err != nil {
		ch.composer.notice = "排队失败：" + err.Error()
		ch.invalidate()
		return
	}
	ch.clearSubmittedDraft()
	ch.invalidate()
}

func (ch *Chat) clearSubmittedDraft() {
	ch.input = ""
	ch.pending = nil
	ch.composer.quote = ""
	ch.composer.notice = ""
	ch.composer.plusOpen = false
	ch.composer.refocus = true
}

func buildPromptPayload(text string, files []attachment) (string, []protocol.PromptImage) {
	full := text
	var images []protocol.PromptImage
	for _, f := range files {
		if f.image != nil {
			images = append(images, *f.image)
			continue
		}
		lang := strings.TrimPrefix(filepath.Ext(f.name), ".")
		full += fmt.Sprintf("\n\n**附件：%s**\n\n```%s\n%s\n```", f.name, lang, f.content)
	}
	return full, images
}

func messagePresentation(text string, files []attachment) *protocol.MessagePresentation {
	p := &protocol.MessagePresentation{Text: text, Attachments: []protocol.TextAttachment{}}
	hasWorkspaceImage := false
	for _, f := range files {
		if f.image == nil {
			p.Attachments = append(p.Attachments, protocol.TextAttachment{Name: f.name, Content: f.content, Workspace: f.workspacePath != ""})
		} else {
			p.ImageNames = append(p.ImageNames, f.name)
			isWorkspace := f.workspacePath != ""
			p.ImageWorkspace = append(p.ImageWorkspace, isWorkspace)
			hasWorkspaceImage = hasWorkspaceImage || isWorkspace
		}
	}
	if !hasWorkspaceImage {
		p.ImageWorkspace = nil
	}
	if len(p.Attachments) == 0 && len(p.ImageNames) == 0 {
		return nil
	}
	return p
}

func presentationFiles(p *protocol.MessagePresentation, images []protocol.PromptImage) []attachment {
	files := replayImagesWithPresentation(images, p)
	if p != nil {
		for _, f := range p.Attachments {
			file := textAttachment(f.Name, f.Content)
			if f.Workspace {
				file.workspacePath = f.Name
			}
			files = append(files, file)
		}
	}
	return files
}

// promptCurrent keeps images as typed SDK content blocks, including resend.
func (ch *Chat) promptCurrent(text string, files []attachment) {
	ch.submitPrompt(text, files, richtext.NewText(text), "")
}

func (ch *Chat) submitPrompt(text string, files []attachment, draft richtext.Text, quote string) {
	if ch.history.only || (ch.manager != nil && ch.runActive) || ch.teamBlocked() || ch.isQueuedConversation() {
		return
	}
	ch.latestFailure = nil
	retryID := ""
	ch.activeAttemptUser = ch.lastUser()
	if ch.retryUser != nil {
		retryID = ch.retryUser.entryID
		ch.activeAttemptUser = ch.retryUser
	}
	ch.messages = append(ch.messages, ch.newReply())
	full, images := buildPromptPayload(text, files)
	var planCtx string
	if ch.PlanningContextFor != nil {
		planCtx = ch.PlanningContextFor(full)
	}
	var vaultCtx *protocol.VaultUserContext
	if ch.VaultContextFor != nil {
		vaultCtx = ch.VaultContextFor()
	}
	if user := ch.activeAttemptUser; user != nil {
		if ch.retryUser != nil && user.originalContext != nil {
			planCtx, vaultCtx = user.originalContext.planning, user.originalContext.vault
		} else {
			user.originalContext = &promptContext{project: ch.projectRoot, planning: planCtx, vault: vaultCtx}
			if ch.ProjectDirectories != nil {
				user.originalContext.extraDirs = slices.Clone(ch.ProjectDirectories(ch.projectRoot))
			}
		}
	}
	presentation := messagePresentation(text, files)
	if user := ch.activeAttemptUser; user != nil && user.automationSource {
		if presentation == nil {
			presentation = &protocol.MessagePresentation{Text: text, Attachments: []protocol.TextAttachment{}}
		}
		presentation.AutomationSource = true
		presentation.AutomationName = user.automationName
	}
	skillMentions := business.ExtractSkillMentions(full)
	ch.mu.RLock()
	c := ch.client
	sid := ch.sessionID
	ch.mu.RUnlock()
	purpose := ch.RolePurpose()
	thinking, tier := ch.turnModelOptions()
	if ch.manager != nil {
		if ch.team != nil {
			ch.team.draft, ch.team.draftFiles, ch.team.draftQuote = draft, slices.Clone(files), quote
		}
		ctx, cancel := context.WithCancel(context.Background())
		ch.lastActivity = time.Now()
		ch.runID, ch.runActive, ch.runCancel, ch.lastOutcome = newRunID(), true, cancel, ""
		if ch.Queue != nil && sid != "" {
			ch.Queue.OnRunStart(sid, ch.runID)
		}
		ch.manager.updateDirectory(ch.projectRoot)
		ch.manager.submit(ch, protocol.PromptRequest{
			SessionID:       sid,
			RetryEntryID:    retryID,
			RunID:           ch.runID,
			Text:            full,
			Quote:           quote,
			Images:          images,
			Presentation:    presentation,
			RolePurpose:     purpose,
			ThinkingLevel:   thinking,
			ServiceTier:     tier,
			Automation:      ch.automationGrant,
			PlanningContext: planCtx,
			VaultContext:    vaultCtx,
			SkillMentions:   skillMentions,
		}, ctx)
		return
	}
	if c == nil {
		ch.applyEnd(sid, "sidecar 未连接")
		return
	}
	go func() {
		if err := c.Prompt(context.Background(), protocol.PromptRequest{
			SessionID:       sid,
			RetryEntryID:    retryID,
			Text:            full,
			Quote:           quote,
			Images:          images,
			Presentation:    presentation,
			RolePurpose:     purpose,
			ThinkingLevel:   thinking,
			ServiceTier:     tier,
			PlanningContext: planCtx,
			VaultContext:    vaultCtx,
			SkillMentions:   skillMentions,
		}); err != nil {
			ch.onMain(func() { ch.applyEnd(sid, err.Error()) })
		}
	}()
}

// resend 重发最后一条用户消息：截断其后的消息再发。
func (ch *Chat) resend() {
	if ch.history.only || ch.team != nil {
		return
	}
	last := -1
	for i, m := range ch.messages {
		if m.mine {
			last = i
		}
	}
	if last < 0 || ch.streaming() {
		return
	}
	for _, reply := range ch.messages[last+1:] {
		if reply.failure != nil {
			ch.requestRetry(reply.failure)
			return
		}
	}
	ch.takeOverAutomation()
	m := ch.messages[last]
	ch.messages = ch.messages[:last]
	ch.appendQuotedUser(m.text, m.files, m.quote)
	ch.submitPrompt(m.text, m.files, richtext.NewText(m.text), m.quote)
}

func (ch *Chat) appendUser(text string, files []attachment) {
	ch.appendQuotedUser(text, files, "")
}

func (ch *Chat) appendQuotedUser(text string, files []attachment, quote string) {
	ch.messages = append(ch.messages, &message{
		id: ch.next(), mine: true, text: text, quote: quote, done: true, files: files, at: time.Now(),
	})
}

// stop 停止当前回合：下发 abort；终态由 session-end/agent-end 事件
// 收尾（挂起提问一并取消）。
func (ch *Chat) stop() {
	if ch.stopping || !ch.streaming() {
		return
	}
	ch.stopping = true
	ch.mu.RLock()
	c := ch.client
	sid := ch.sessionID
	ch.mu.RUnlock()
	if ch.Queue != nil && sid != "" {
		ch.Queue.OnUserStop(sid)
	}
	if ch.team != nil {
		ch.manager.stopTeam(ch)
		return
	}
	runID := ch.runID
	if ch.manager != nil && ch.runCancel != nil {
		ch.runCancel()
	}
	if c == nil {
		ch.applyEnd(sid, "")
		return
	}
	go func() {
		err := c.Abort(context.Background(), protocol.AbortRequest{SessionID: sid, RunID: runID})
		if err != nil {
			ch.onMain(func() {
				if ch.runID == runID && ch.stopping {
					ch.stopping = false
					ch.SetActionError(fmt.Errorf("停止失败：%w", err))
				}
			})
		}
	}()
}

func (ch *Chat) applyEnd(sessionID, errText string) {
	outcome := "succeeded"
	if ch.stopping {
		outcome = "cancelled"
	} else if errText != "" {
		outcome = "failed"
	}
	ch.onSessionEnd(protocol.Event{SessionID: sessionID, Error: errText, Outcome: outcome})
}

// removeAttachment 移除待发送附件。
func (ch *Chat) removeAttachment(i int) {
	ch.pending = slices.Delete(ch.pending, i, i+1)
	ch.composer.notice = ""
}

// startQueuedRun dispatches a deferred queue item through the active Chat UI
// state so user bubbles, placeholder assistant replies, run tracking, and
// post-run hooks behave identically to direct prompt submission.
func (ch *Chat) startQueuedRun(item queue.QueuedMessage) (string, error) {
	if ch.history.only || ch.deleting || ch.runActive || ch.streaming() || ch.modelChanging || ch.teamBlocked() || ch.isQueuedConversation() {
		return "", queue.ErrRunNotActive
	}
	if strings.TrimSpace(item.Text) == "" && len(item.Images) == 0 {
		return "", queue.ErrEmptyMessage
	}
	ch.takeOverAutomation()
	ch.mu.RLock()
	c := ch.client
	sid := ch.sessionID
	ch.mu.RUnlock()
	if c == nil || sid == "" {
		return "", queue.ErrRunNotActive
	}
	files := presentationFiles(item.Presentation, item.Images)
	visibleText := item.Text
	if item.Presentation != nil {
		visibleText = item.Presentation.Text
	}
	ch.appendQuotedUser(visibleText, files, item.Quote)
	ch.messages = append(ch.messages, ch.newReply())
	planCtx := item.PlanningContext
	if planCtx == "" && ch.PlanningContextFor != nil {
		planCtx = ch.PlanningContextFor(item.Text)
	}
	vaultCtx := item.VaultContext
	if vaultCtx == nil && ch.VaultContextFor != nil {
		vaultCtx = ch.VaultContextFor()
	}
	if ch.team != nil {
		ch.team.draft, ch.team.draftFiles, ch.team.draftQuote = richtext.NewText(visibleText), slices.Clone(files), item.Quote
	}
	runID := newRunID()
	ctx, cancel := context.WithCancel(context.Background())
	ch.lastActivity = time.Now()
	ch.runID, ch.runActive, ch.runCancel, ch.lastOutcome = runID, true, cancel, ""
	if ch.Queue != nil && sid != "" {
		ch.Queue.OnRunStart(sid, runID)
	}
	thinking, tier := ch.turnModelOptions()
	req := protocol.PromptRequest{
		ThinkingLevel:   thinking,
		ServiceTier:     tier,
		RolePurpose:     item.RolePurpose,
		RunID:           runID,
		SessionID:       sid,
		Text:            item.Text,
		Quote:           item.Quote,
		Images:          item.Images,
		Presentation:    item.Presentation,
		PlanningContext: planCtx,
		VaultContext:    vaultCtx,
		SkillMentions:   item.SkillMentions,
	}
	if ch.manager != nil {
		ch.manager.updateDirectory(ch.projectRoot)
		ch.manager.submit(ch, req, ctx)
	} else {
		go func() {
			_ = c.Prompt(ctx, req)
		}()
	}
	ch.invalidate()
	return runID, nil
}
