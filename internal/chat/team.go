package chat

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
	"sable/internal/protocol"
	"sable/internal/team"
	"sable/internal/theme"
	"sable/internal/whale"
)

type teamConversation struct {
	binding                     team.Context
	actor                       string
	run                         team.Run
	resumeOf, reason, err       string
	busy                        bool
	draft                       richtext.Text
	draftFiles                  []attachment
	draftQuote                  string
	memory                      teamMemoryState
	mainActor, projectViewer    string
	resolutionID, resolutionRun string
	resolutionOpen              bool
}

func teamUnresolved(state string) bool {
	return state == "accepted" || state == "running" || state == "cancelling" || state == "interrupted" || state == "needs_attention"
}
func (ch *Chat) teamBlocked() bool {
	return ch.team != nil && (ch.team.busy || teamUnresolved(ch.team.run.State))
}
func (ch *Chat) TeamIdentity() (string, string) {
	if ch.team == nil {
		return "", ""
	}
	return ch.team.binding.Team, ch.team.binding.Bot
}

// TeamContextID identifies the source of a live status without exposing any
// credentials or synthesizing another conversation.
func (ch *Chat) TeamContextID() string {
	if ch.team == nil {
		return ""
	}
	return ch.team.binding.ID
}

// Project session presentation must not reuse a live view owned by another actor.
func (ch *Chat) MatchesProjectContext(teamID, actor, contextID string) bool {
	return ch.team != nil && ch.team.binding.ProjectConversation && ch.team.binding.Team == teamID && ch.team.projectViewer == actor && actor != "" && ch.team.binding.ID == contextID
}

// TeamGroupID is empty for direct and automation contexts.
func (ch *Chat) TeamGroupID() string {
	if !ch.isGroupConversation() {
		return ""
	}
	return ch.team.binding.Conversation
}

// TeamRunID identifies the run represented by this context, so a historical
// delivery never inherits the animation of a later run in the same context.
func (ch *Chat) TeamRunID() string {
	if ch.team == nil {
		return ""
	}
	if ch.runActive {
		return ch.runID
	}
	return ch.team.run.ID
}

// Settings entries route through the originating Bot context, not whichever
// team or conversation happens to be selected elsewhere in the app.
func (ch *Chat) CanBotMemory() bool {
	return ch.team != nil && !ch.isGroupConversation() && ch.manager != nil
}
func (ch *Chat) OpenBotMemory() {
	if ch.CanBotMemory() {
		ch.openTeamMemory()
	}
}
func (ch *Chat) CanBotAutomations() bool {
	return ch.team != nil && !ch.isGroupConversation() && ch.manager != nil && ch.manager.OnBotAutomationSelect != nil
}
func (ch *Chat) OpenBotAutomations() {
	if ch.CanBotAutomations() {
		ch.manager.OnBotAutomationSelect(ch.team.binding)
	}
}

func (ch *Chat) IsTeam() bool { return ch.team != nil }
func (ch *Chat) IsProjectConversation() bool {
	return ch.team != nil && ch.team.binding.ProjectConversation
}
func (ch *Chat) IsPersonalBotConversation() bool {
	return ch.team != nil && ch.team.binding.Kind == "direct" && !ch.team.binding.ProjectConversation && ch.team.binding.AutomationTask == ""
}
func (ch *Chat) isGroupConversation() bool { return ch.team != nil && ch.team.binding.Kind == "group" }
func (ch *Chat) isQueuedConversation() bool {
	return ch.isGroupConversation() || ch.team != nil && ch.team.binding.AutomationTask != ""
}

// TrackGroupRun is dispatched onto the UI queue before the Host creates/prompts
// a group session. Thus background tool questions/permissions always have an
// owner. The Host performs the single CreateSession and supplies replay counts.
func (m *Manager) TrackGroupRun(binding team.Context, r team.Run, response *protocol.SessionResponse) error {
	if binding.Kind != "group" {
		return errors.New("invalid group run binding")
	}
	return m.TrackQueuedRun(binding, r, response)
}

// TrackQueuedRun also owns Bot automation views; both are dispatched by Host.
func (m *Manager) TrackQueuedRun(binding team.Context, r team.Run, response *protocol.SessionResponse) error {
	if (binding.Kind != "group" && binding.Kind != "direct") || binding.SessionID == "" || r.Context != binding.ID || r.Team != binding.Team {
		return errors.New("invalid group run binding")
	}
	ch := m.views[binding.SessionID]
	if ch == nil {
		ch = m.openModel(binding.ProjectRoot, binding.SessionID, nil, &teamConversation{binding: binding, actor: binding.Bot}, false)
	}
	if ch.team == nil || ch.team.binding.ID != binding.ID || ch.team.binding.Team != binding.Team {
		return errors.New("group conversation identity mismatch")
	}
	if response == nil && r.State != "accepted" {
		ch.preparing = false
		ch.applyTeamRun(r)
		m.finishReady(ch, nil)
		m.teamChanged()
		m.changed()
		return nil
	}
	if response == nil {
		ch.team.binding = binding
		ch.SetAvatarLook(whale.Look{Shape: binding.AvatarShape, Color: binding.AvatarColor})
		ch.model = binding.Model
		ch.ignoreReplay = len(ch.messages) > 0
		ch.ready = &sessionReady{done: make(chan struct{})}
		ch.preparing = true
		ch.mu.Lock()
		ch.bindClientLocked(m.Client())
		ch.owner, ch.connecting, ch.connErr = false, false, ""
		ch.mu.Unlock()
		ch.applyTeamRun(r)
	} else {
		if response.SessionID != binding.SessionID {
			return errors.New("group session binding mismatch")
		}
		ch.preparing = false
		ch.mu.Lock()
		ch.applySessionBinding(*response)
		ch.mu.Unlock()
		ch.ready.expected, ch.ready.responded = response.ReplayEvents, true
		m.finishReplay(ch)
	}
	m.teamChanged()
	m.changed()
	return nil
}

// Main is supplied by the trusted management UI; every command rechecks it in
// the repository. It is never obtained from Agent output or message contents.
func (ch *Chat) SetTeamMainActor(teamID, actor string) {
	if ch.team != nil && ch.team.binding.Team == teamID {
		ch.team.mainActor = actor
	}
}

// The shell calls this after authorizing the viewer's project route.
func (ch *Chat) SetProjectViewer(teamID, actor string) {
	if ch.team != nil && ch.team.binding.ProjectConversation && ch.team.binding.Team == teamID {
		ch.team.projectViewer = actor
	}
}

// RefreshTeamEnvironment re-prepares an idle scoped Bot session so updated
// team secrets, protected paths, or group notices take effect immediately
// without changing the user's active route or focus.
func (ch *Chat) RefreshTeamEnvironment() {
	if ch != nil && ch.team != nil && ch.manager != nil && !ch.preparing && !ch.runActive && !ch.teamBlocked() {
		ch.manager.prepare(ch)
	}
}

func (ch *Chat) UpdateTeamBot(b team.Bot) {
	if ch.team == nil || ch.team.binding.Team != b.Team || ch.team.binding.Bot != b.ID {
		return
	}
	ch.team.binding.Name, ch.team.binding.Model, ch.team.binding.Instructions, ch.team.binding.BotRevision = b.Name, b.Model, b.Instructions, b.Revision
	ch.team.binding.Role, ch.team.binding.RoleTitle = b.Role, b.RoleTitle
	ch.team.binding.AvatarShape, ch.team.binding.AvatarColor = b.AvatarShape, b.AvatarColor
	ch.SetAvatarLook(whale.Look{Shape: b.AvatarShape, Color: b.AvatarColor})
	ch.model = b.Model
}

// OpenTeam registers one model before opening the SDK session. Selecting it
// again returns the same drafts, attachments, stream and permission prompts.
func (m *Manager) OpenTeam(binding team.Context, actor string, latest team.Run) (*Chat, error) {
	if binding.SessionID == "" || binding.ID == "" || binding.Team == "" || binding.Bot == "" {
		return nil, errors.New("missing team conversation binding")
	}
	if ch := m.views[binding.SessionID]; ch != nil {
		if ch.team == nil || ch.team.binding.Team != binding.Team || ch.team.binding.ID != binding.ID || ch.team.actor != actor && binding.Kind != "group" && binding.AutomationTask == "" || ch.projectRoot != binding.ProjectRoot {
			return nil, errors.New("conversation identity mismatch")
		}
		ch.team.binding = binding
		// Group inspection can move from the target Bot to trusted Main. This
		// keeps removed-member history readable; Host commands still recheck ACL.
		ch.team.actor = actor
		ch.model = binding.Model
		ch.SetAvatarLook(whale.Look{Shape: binding.AvatarShape, Color: binding.AvatarColor})
		ch.applyTeamRun(latest)
		if !ch.preparing && !ch.runActive {
			m.prepare(ch)
		}
		return ch, nil
	}
	ch := m.open(binding.ProjectRoot, binding.SessionID, nil, &teamConversation{binding: binding, actor: actor, run: latest})
	ch.SetAvatarLook(whale.Look{Shape: binding.AvatarShape, Color: binding.AvatarColor})
	ch.applyTeamRun(latest)
	return ch, nil
}

func (m *Manager) teamConnection(c Client) (*team.Store, *team.Host, error) {
	if c == nil || m.TeamConnection == nil {
		return nil, nil, errors.New("团队运行服务未连接")
	}
	return m.TeamConnection(c)
}
func (m *Manager) teamChanged() {
	if m.OnTeamChanged != nil {
		m.OnTeamChanged()
	}
}

func (m *Manager) prepareTeam(c Client, target teamConversation, reuse bool) (protocol.SessionResponse, team.Run, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s, h, err := m.teamConnection(c)
	if err != nil {
		return protocol.SessionResponse{}, team.Run{}, err
	}
	b := target.binding
	res, err := h.OpenContext(ctx, b.Team, target.actor, b.ID, reuse)
	if err != nil {
		return res, team.Run{}, err
	}
	r, err := s.LatestContextRun(ctx, b.Team, target.actor, b.ID)
	return res, r, err
}

func (ch *Chat) applyTeamRun(r team.Run) {
	if ch.team == nil {
		return
	}
	old := ch.team.run
	// A terminal event may beat a query/RPC response in the UI queue.
	if old.ID != "" && old.ID == r.ID && !teamUnresolved(old.State) && teamUnresolved(r.State) {
		return
	}
	ch.team.run = r
	if r.ID != "" && (r.State == "accepted" || r.State == "running" || r.State == "cancelling") {
		ch.runID, ch.runActive = r.ID, true
	} else if r.ID == ch.runID && ch.runActive {
		ch.manager.finishRun(ch, protocol.Event{Type: protocol.EventSessionEnd, SessionID: ch.sessionID, RunID: r.ID, Outcome: r.State})
	}
}

func (m *Manager) submitTeam(ch *Chat, req protocol.PromptRequest, ctx context.Context) {
	ready, c, target := ch.ready, m.Client(), *ch.team
	readOnly, fullAccess := ch.planMode, ch.fullAccess
	accepted, archiveDone := m.trackPromptAcceptance(req.SessionID)
	restoreArchived, archiveRevision := ch.ProjectArchived() || archiveDone != nil, m.archiveRevision[req.SessionID]
	go func() {
		var r team.Run
		var err error
		select {
		case <-ready.done:
			err = ready.err
		case <-ctx.Done():
			err = ctx.Err()
		}
		if err == nil {
			err = ctx.Err()
		}
		if err == nil {
			err = waitArchiveAcceptance(ctx, archiveDone)
		}
		if err == nil {
			_, h, connectionErr := m.teamConnection(c)
			err = connectionErr
			if err == nil {
				b := target.binding
				prompt := team.Prompt{Text: req.Text, Quote: req.Quote, Images: req.Images, Presentation: req.Presentation, ThinkingLevel: req.ThinkingLevel, ServiceTier: req.ServiceTier, ReadOnly: readOnly, FullAccess: fullAccess}
				if target.resumeOf != "" {
					r, err = h.Resume(ctx, b.Team, target.actor, b.ID, req.RunID, req.RunID, target.resumeOf, prompt)
				} else {
					r, err = h.Submit(ctx, b.Team, target.actor, b.ID, req.RunID, req.RunID, prompt)
				}
			}
		}
		m.finishPromptAcceptance(req.SessionID, accepted)
		m.dispatch(func() {
			if m.Client() != c || ch.runID != req.RunID {
				return
			}
			if r.ID != "" {
				ch.team.resumeOf = ""
			}
			if err != nil {
				ch.team.err = err.Error()
			} else {
				ch.team.err = ""
			}
			if r.ID == "" {
				// Rejection before durable acceptance keeps the user's draft. Remove
				// only this uncommitted optimistic pair, never older transcript data.
				if len(ch.messages) >= 2 {
					ch.messages = ch.messages[:len(ch.messages)-2]
				}
				ch.restoreDraft(target.draft)
				ch.pending = append(slices.Clone(target.draftFiles), ch.pending...)
				if ch.composer.quote == "" {
					ch.composer.quote = target.draftQuote
				}
				ch.runActive = false
				if ch.runCancel != nil {
					ch.runCancel()
					ch.runCancel = nil
				}
				if errors.Is(err, context.Canceled) {
					ch.team.err = "已取消，消息未发出。"
				}
			} else {
				if err == nil && restoreArchived && ch.ProjectArchived() && !m.archiving[req.SessionID] && m.archiveRevision[req.SessionID] == archiveRevision {
					m.SetProjectArchived(target.binding, target.projectViewer, false, func(err error) {
						if err != nil {
							ch.SetStatusError(err)
						}
					})
				}
				if r.State != "accepted" && r.State != "running" && r.State != "cancelling" {
					message := ""
					if err != nil {
						message = err.Error()
					}
					m.finishRun(ch, protocol.Event{Type: protocol.EventSessionEnd, SessionID: req.SessionID, RunID: req.RunID, Outcome: r.State, Error: message})
				}
				ch.applyTeamRun(r)
			}
			m.teamChanged()
			m.changed()
		})
	}()
}

func (m *Manager) stopTeam(ch *Chat) {
	if ch.runCancel != nil {
		ch.runCancel()
	}
	c, target, id := m.Client(), *ch.team, ch.runID
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		s, h, err := m.teamConnection(c)
		if err == nil {
			err = h.Cancel(ctx, target.binding.Team, target.actor, id)
		}
		var r team.Run
		if s != nil {
			r, _ = s.Run(ctx, target.binding.Team, id)
		}
		m.dispatch(func() {
			if m.Client() != c || ch.runID != id {
				return
			}
			if r.ID != "" {
				ch.applyTeamRun(r)
				if err != nil {
					ch.team.err = "停止失败：" + err.Error()
				}
			}
			// Before acceptance, the cancelled submit restores its own draft.
			m.teamChanged()
			m.changed()
		})
	}()
}

func (ch *Chat) reconcileTeam() {
	if ch.team.busy || ch.team.run.ID == "" {
		return
	}
	target, c := *ch.team, ch.manager.Client()
	ch.team.busy = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_, h, err := ch.manager.teamConnection(c)
		var r team.Run
		if err == nil {
			r, err = h.Reconcile(ctx, target.binding.Team, target.actor, target.run.ID)
		}
		ch.manager.dispatch(func() {
			ch.team.busy = false
			if ch.manager.Client() != c {
				return
			}
			if err != nil {
				ch.team.err = err.Error()
			} else {
				ch.applyTeamRun(r)
				ch.team.err = ""
				if teamUnresolved(r.State) {
					ch.team.err = "运行结果仍未确认，请勿重复提交。"
				}
			}
			ch.manager.teamChanged()
			ch.manager.changed()
		})
	}()
}

func (ch *Chat) reloadTeam() {
	if ch.runActive || ch.teamBlocked() {
		return
	}
	ch.history.resuming = true
	ch.manager.prepare(ch)
}

// Native focus/hover/press are retained. Waiting/unknown outcomes have text,
// disable sending and require an explicit receipt query or new resume request.
func (ch *Chat) scopedParentAction() (string, func()) {
	if ch.manager != nil && ch.manager.TeamRecordReturn != nil {
		return ch.manager.TeamRecordReturn(ch)
	}
	return "", nil
}

func (ch *Chat) teamRunStatus() string {
	if ch.runActive && ch.runID != ch.team.run.ID {
		return "正在提交"
	}
	switch ch.team.run.State {
	case "":
		return "尚未运行"
	case "accepted":
		return "等待运行"
	case "running":
		return "运行中"
	case "cancelling":
		return "正在停止"
	case "interrupted":
		return "结果待确认"
	case "needs_attention":
		return "需要处理"
	case "succeeded":
		return "已完成"
	case "failed":
		return "运行失败"
	case "cancelled":
		return "已停止"
	case "abandoned":
		return "已人工结束"
	default:
		return "状态未知"
	}
}

func (ch *Chat) teamControls(c *ui.Context) {
	t := ch.team
	ui.Column(c.Key("team-run-controls")).FillWidth().Padding(theme.Space2, theme.Space4).Gap(theme.Space1).Children(func() {
		state := ch.teamRunStatus()
		ui.Row(c).FillWidth().Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
			identity := t.binding.Name
			if ch.isGroupConversation() {
				identity += " · 群聊「" + t.binding.GroupName + "」"
			}
			if t.binding.AutomationTask != "" {
				identity += " · 自动化任务"
			}
			ui.Text(c, identity+" · "+state).FontSize(theme.FontSecondary).TextColor(ch.pal.Muted).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
		})
		ui.Row(c).FillWidth().Gap(theme.Space2).Wrap().AlignItems(ui.Center).Children(func() {
			returnLabel, returnToRecord := ch.scopedParentAction()
			if returnToRecord != nil && ch.compactAction(c, "team-return-record", returnLabel, returnLabel, false).Clicked() {
				returnToRecord()
			}
			if returnToRecord == nil && t.binding.AutomationTask != "" && ch.compactAction(c, "team-return-automation", "返回 Bot 定时任务", "返回定时任务", ch.manager == nil || ch.manager.OnBotAutomationSelect == nil).Clicked() {
				ch.manager.OnBotAutomationSelect(t.binding)
			}
			if t.binding.AutomationTask != "" && ch.runActive && ch.compactAction(c, "team-stop-automation", "停止 Bot 自动化运行", "停止运行", false).Clicked() {
				ch.stop()
			}
			if ch.isGroupConversation() {
				if returnToRecord == nil && ch.compactAction(c, "team-return-group", "返回所属群聊", "返回群聊发消息", ch.manager == nil || ch.manager.OnGroupSelect == nil).Clicked() {
					ch.manager.OnGroupSelect(t.binding)
				}
				if ch.runActive && ch.compactAction(c, "team-stop-group", "停止群内运行", "停止运行", false).Clicked() {
					ch.stop()
				}
			}
			if ch.compactAction(c, "team-memory", "打开 Bot 记忆", "记忆", false).Clicked() {
				ch.openTeamMemory()
			}
			if ch.OnBotDetails != nil && ch.compactAction(c, "team-settings", "打开 Bot 配置", "Bot 详情", false).Clicked() {
				ch.OnBotDetails()
			}
			if ch.compactAction(c, "team-refresh", "刷新 Bot 历史", "刷新历史", ch.runActive || ch.teamBlocked() || ch.preparing).Clicked() {
				ch.reloadTeam()
			}
		})
		ui.Row(c).FillWidth().Gap(theme.Space2).Wrap().AlignItems(ui.Center).Children(func() {
			if (t.run.State == "interrupted" || t.run.State == "needs_attention") && ch.compactAction(c, "team-reconcile", "核对 Bot 运行结果", "核对结果", t.busy).Clicked() {
				ch.reconcileTeam()
			}
			if t.run.State == "interrupted" || t.run.State == "needs_attention" {
				if ch.compactAction(c, "team-resolve", "处理 Bot 未知运行", "人工处置", t.busy || t.mainActor == "").Clicked() {
					if t.resolutionRun != t.run.ID {
						t.resolutionID, t.resolutionRun, t.reason = newRunID(), t.run.ID, ""
					}
					t.resolutionOpen = true
				}
			}
			if !ch.isQueuedConversation() && (t.run.State == "cancelled" || t.run.State == "failed" || t.run.State == "abandoned") {
				if ch.compactAction(c, "team-resume", "恢复 Bot 任务", "恢复任务", ch.runActive || t.busy).Clicked() {
					t.resumeOf = t.run.ID
					ch.FocusComposer()
				}
			}
		})
		if t.resumeOf != "" {
			ui.Row(c).FillWidth().Gap(theme.Space2).Wrap().Children(func() {
				ui.Text(c, "填写接下来的任务后发送；将创建新的运行并保留恢复来源。").FontSize(theme.FontCaption).TextColor(ch.pal.Muted).Grow(1).Wrap()
				if ch.compactAction(c, "team-cancel-resume", "取消 Bot 恢复", "取消恢复", false).Clicked() {
					t.resumeOf = ""
				}
			})
		}
		ch.mu.RLock()
		connectionErr := ch.connErr
		ch.mu.RUnlock()
		message := t.err
		if connectionErr != "" {
			message = connectionErr
		}
		if message != "" {
			ui.Text(c, message).Label("Bot 运行提示").FontSize(theme.FontCaption).TextColor(ch.pal.Danger).Wrap()
		}
	})
}
