package chat

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"sable/internal/business"
	bizcomponents "sable/internal/business/components"
	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/orchestration/queue"
	"sable/internal/protocol"
	"sable/internal/theme"
)

// ---------------------------------------------------------------------------
// 输入区
// ---------------------------------------------------------------------------

// The editor and toolbar keep their native identities when the first turn starts.
func (ch *Chat) inputRow(c *ui.Context) {
	// Shrink(0)：输入区钉在底部，消息列表（Grow 1，独立滚动）让位，
	// 输入框多行增高 / 窗口变矮时也不被压缩。
	wrap := ui.Column(c.Key("composer-wrap")).FillWidth().Padding(0, chatPadX, theme.ChatComposerBottom, chatPadX).Gap(theme.Space1).AlignItems(ui.Center).Shrink(0)
	wrap.Children(func() {
		if f := ch.latestFailure; f != nil {
			ch.replyFailureCard(c.Key("current-run-error"), f, true)
		}
		if ch.SecretPrompts != nil {
			ch.SecretPrompts(c)
		}
		if ch.Queue != nil {
			if sid := ch.currentSessionID(); sid != "" {
				snap := ch.Queue.Snapshot(sid)
				if len(snap) > 0 {
					items := make([]bizcomponents.MessageQueueItem, 0, len(snap))
					for _, qm := range snap {
						items = append(items, bizcomponents.MessageQueueItem{
							ID:         qm.ID,
							Preview:    business.TruncateChatText(strings.TrimSpace(qm.Text), 80),
							HasImages:  len(qm.Images) > 0,
							ImageCount: len(qm.Images),
						})
					}
					ui.Scroll(c.Key("composer-queue-box")).Scrollbars(false).Label("排队列表").FillWidth().MaxWidth(theme.ChatContentMaxWidth).MaxHeight(3 * theme.ControlHeightRow).Children(func() {
						props := bizcomponents.MessageQueueProps{
							Model: bizcomponents.MessageQueueModel{
								Key:        "chat-queue",
								Items:      items,
								AutoPaused: ch.Queue.IsAutoPaused(sid),
							},
							Sound: ch.Sound,
							OnResumeAuto: func() {
								ch.Queue.ResumeAutoDispatch(sid)
								ch.invalidate()
							},
							OnMove: func(from, to int) {
								_ = ch.Queue.Move(sid, from, to)
								ch.invalidate()
							},
							OnCancel: func(id string) {
								_ = ch.Queue.Cancel(sid, id)
								ch.invalidate()
							},
							OnClearAll: func() {
								ch.Queue.Clear(sid)
								ch.invalidate()
							},
						}
						// Bot runs are submitted and cancelled through the team Host.
						if ch.team == nil {
							promote := func(id string, mode queue.PromoteMode) {
								ch.launchUIWork(func() {
									err := ch.Queue.PromoteNow(context.Background(), sid, id, mode)
									ch.onMain(func() {
										if err != nil {
											ch.SetStatusError(err)
										}
										ch.invalidate()
									})
								})
							}
							props.OnSteerPromote = func(id string) { promote(id, queue.PromoteSteer) }
							props.OnInterruptPromote = func(id string) { promote(id, queue.PromoteInterrupt) }
						}
						bizcomponents.MessageQueue(c, props)
					})
				}
			}
		}
		welcome := ch.welcomeComposer()
		minHeight := theme.ChatComposerHeight
		if welcome {
			minHeight = theme.WelcomeComposerHeight
		}
		ch.draftDocument()
		focused := false
		card := bizcomponents.PromptBarShell(c, bizcomponents.PromptBarShellOptions{
			Label: "composer-card", Mode: bizcomponents.PromptBarModeRounded,
			MaxWidth: theme.ChatContentMaxWidth, MinHeight: minHeight,
			Padding: theme.Space2, Gap: theme.Space2, Focused: ch.composer.editorFocused,
		}, func() {
			ch.composerQuote(c)
			ch.attachmentTray(c)
			if len(ch.pending) > 0 {
				ui.Text(c, ch.attachmentUsage()).FontSize(theme.FontCaption).TextColor(ch.pal.Muted).SingleLine()
			}
			area := ch.messageEditor(c, welcome, minHeight)
			if !ch.PanelOpen() && !ch.find.open {
				components.AutoFocusOnce(area)
			}
			if ch.composerRefocus {
				area.Focus()
				ch.composerRefocus = false
			}
			focused = area.Focused()
			ch.composer.editorFocused = focused
			ch.composerMentions(c, area)

			ui.Row(c.Key("composer-tools")).FillWidth().AlignItems(ui.Center).Gap(theme.Space1).Children(func() {
				ch.composerPlus(c)
				width := wrap.Bounds().W
				ch.composerMode(c, welcome && (width == 0 || width >= theme.SidebarWidth+2*theme.Space6))
				ui.Spacer(c)
				ch.modelChip(c)
				ch.microphone(c)
				ch.sendButton(c)
			})
		})
		card.PaddingX(theme.Space3)
		if focused {
			card.Border(theme.ChatGlassBorder, ch.pal.FocusRing)
		}
		if !welcome {
			ch.composerFooter(c)
		}
		if ch.attachmentReadPending() {
			ui.Text(c, "正在添加附件，完成后可发送或切换模式。").FontSize(theme.FontCaption).TextColor(ch.pal.Muted)
		}
		if reason := ch.projectContextProblem(); reason != "" {
			ui.Text(c, reason).FontSize(theme.FontCaption).TextColor(ch.pal.Danger).Wrap()
		}
		if reason := ch.modelProblem(); reason != "" {
			ui.Text(c, reason).FontSize(theme.FontCaption).TextColor(ch.pal.Danger).Wrap()
		}
		if ch.modelChanging {
			ui.Text(c, "正在切换模型…").FontSize(theme.FontCaption).TextColor(ch.pal.Muted)
		}
		if ch.unsupportedDraftImages() {
			ui.Text(c, "当前会话模型不支持图片输入，移除图片后可发送文字。").FontSize(theme.FontCaption).TextColor(ch.pal.Danger).Wrap()
		}
		if ch.composer.notice != "" {
			ui.Text(c, ch.composer.notice).Label("输入提示：" + ch.composer.notice).Tooltip(ch.composer.notice).FontSize(theme.FontCaption).TextColor(ch.pal.Danger).Wrap().MaxHeight(theme.ControlHeightPill)
		}
		// Only actionable connection failures need space below the composer.
		ch.mu.RLock()
		failed := ch.connErr != "" && !ch.connecting
		ch.mu.RUnlock()
		if failed {
			ch.statusDot(c)
		}
	})
	// 文件与图片拖放共用选择器的校验和后台读取链。
	ch.attachFiles(wrap.DroppedFiles())
	if !ch.history.only && (wrap.OverlayShortcut(ui.Cmd, ui.KeyV) || wrap.OverlayShortcut(ui.Ctrl, ui.KeyV)) {
		ch.pasteClipboardAttachment(false)
	}
}

func (ch *Chat) welcomeComposer() bool {
	return len(ch.messages) == 0 && ch.team == nil && !ch.history.only
}

func (ch *Chat) composerFooter(c *ui.Context) {
	p := ch.pal
	ui.Row(c.Key("composer-footer")).Label("会话用量栏").FillWidth().MaxWidth(theme.ChatContentMaxWidth).
		Padding(theme.Space1, theme.Space1, 0, theme.Space1).Gap(theme.Space1).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, icons.Monitor).Size(theme.IconSmall, theme.IconSmall).TextColor(p.Muted).Shrink(0)
		id := ch.currentSessionID()
		label := "对话"
		if id != "" {
			chars := []rune(id)
			label += " " + string(chars[:min(8, len(chars))])
		}
		ui.Text(c, label).Tooltip(ch.currentTitle()).FontSize(theme.FontCaption).TextColor(p.Muted).SingleLine().Ellipsis("…").MinWidth(0).Grow(1)
		cost := "本任务 —"
		if ch.sessionCostUSD != nil {
			switch amount := *ch.sessionCostUSD; {
			case amount > 0 && amount < 0.0001:
				cost = "本任务 <$0.0001"
			case amount > 0 && amount < 0.01:
				cost = fmt.Sprintf("本任务 $%.4f", amount)
			default:
				cost = fmt.Sprintf("本任务 $%.2f", amount)
			}
		}
		ui.Text(c, cost).FontSize(theme.FontCaption).TextColor(p.Muted).SingleLine().Tooltip("当前会话的 SDK 估算费用，横线表示暂无可确认的费用数据")
		usage := "—"
		ratio := float32(0)
		if ch.contextUsageRatio != nil {
			ratio = min(1, max(0, float32(*ch.contextUsageRatio)))
			usage = fmt.Sprintf("%.0f%%", *ch.contextUsageRatio*100)
		}
		ui.Box(c).Size(theme.IconSmall, theme.IconSmall).Shrink(0).Margin(0, 0, 0, theme.Space1).Draw(func(painter *ui.Painter, r ui.Rect) {
			var ring ui.Path
			x, y := r.X+r.W/2, r.Y+r.H/2
			ring.Circle(x, y, r.W/2-theme.BorderHairline)
			painter.StrokePath(&ring, theme.SpaceHalf, p.Hairline)
			if ratio > 0 {
				painter.Transform(ui.Rotation(-90), x, y, func() { painter.StrokePath(ring.Trim(0, ratio), theme.SpaceHalf, p.Muted) })
			}
		})
		ui.Text(c, usage).FontSize(theme.FontCaption).TextColor(p.Muted).Tooltip("上下文用量").SingleLine()
	})
}

func (ch *Chat) microphone(c *ui.Context) {
	const reason = "语音输入未接入转写服务，可键入或粘贴正文"
	ui.ButtonBase(c.Key("microphone")).Label("语音输入不可用").Description(reason).Tooltip(reason).Disabled(true).Size(theme.ComposerActionSize, theme.ComposerActionSize).Radius(theme.RadiusPill).Border(theme.BorderHairline, ch.pal.Hairline).Shrink(0).Center().Children(func() {
		ui.Icon(c, icons.Microphone).Size(theme.IconSmall, theme.IconSmall).TextColor(ch.pal.Muted)
	})
}

// Model chip chevron uses the same artwork as provider selectors.
var iconChevronDown = icons.ChevronDown

// switchModel applies an explicit selection to the current idle session.
func (ch *Chat) switchModel(id string) {
	if id == "" || (id == ch.currentModelID() && (ch.nextModel == "" || ch.streaming())) || ch.isQueuedConversation() || ch.history.only || ch.compacting || ch.preparing || ch.modelChanging || ch.deleting || ch.attachmentReadPending() || ch.hasQueuedModelWork() {
		return
	}
	bound := orDefault(ch.sessionModel, ch.model)
	if id == bound {
		ch.nextModel, ch.composer.notice = "", ""
		ch.invalidate()
		return
	}
	if ch.streaming() {
		ch.nextModel = id
		ch.composer.notice = "将在下次发送时使用 " + id
		ch.invalidate()
		return
	}
	sid := ch.currentSessionID()
	if sid == "" {
		ch.model, ch.nextModel = id, ""
		ch.invalidate()
		return
	}
	ch.mu.RLock()
	client := ch.client
	ch.mu.RUnlock()
	if client != nil && ch.manager != nil && ch.team == nil && ch.ready != nil && ch.ready.closed && ch.ready.err != nil {
		ch.model, ch.sessionModel, ch.nextModel = id, "", ""
		ch.manager.prepare(ch)
		return
	}
	if client == nil || ch.manager != nil && (ch.ready == nil || !ch.ready.closed || ch.ready.err != nil) {
		ch.composer.notice = "会话尚未连接，无法切换模型"
		return
	}
	if ch.team != nil && ch.manager == nil {
		ch.composer.notice = "团队运行服务未连接，无法切换模型"
		return
	}
	ch.modelChanging, ch.composer.notice = true, ""
	ch.modelChangeEpoch++
	epoch := ch.modelChangeEpoch
	ch.modelSelector.refocus = false
	ch.FocusComposer()
	var target *teamConversation
	if ch.team != nil {
		copy := *ch.team
		target = &copy
	}
	ch.launchUIWork(func() {
		var res protocol.SetSessionModelResponse
		var err error
		if target != nil {
			_, host, connectionErr := ch.manager.teamConnection(client)
			err = connectionErr
			if err == nil {
				res, err = host.SetContextModel(context.Background(), target.binding.Team, target.actor, target.binding.ID, id)
			}
		} else {
			res, err = client.SetSessionModel(context.Background(), protocol.SetSessionModelRequest{SessionID: sid, Model: id})
		}
		ch.onMain(func() {
			if ch.currentSessionID() != sid || ch.modelChangeEpoch != epoch {
				return
			}
			ch.modelChanging = false
			if ch.manager != nil && ch.manager.Client() != client {
				ch.modelUncertain = true
				ch.composer.notice = "连接已更换，请检查当前模型"
				if ch.Queue != nil {
					ch.Queue.Evaluate(sid)
				}
				ch.invalidate()
				return
			}
			if err == nil && (res.SessionID != sid || res.ResolvedModel != id) {
				err = errors.New("模型切换结果不匹配")
			}
			if err != nil {
				ch.composer.notice = "切换模型失败：" + err.Error()
			} else {
				previous := ch.thinkingLevel
				ch.model, ch.nextModel = res.ResolvedModel, ""
				ch.applyModelBinding(protocol.SessionResponse{SessionID: sid, ResolvedModel: res.ResolvedModel, TextOnlyModel: res.TextOnlyModel, ModelControls: res.ModelControls})
				if slices.Contains(ch.modelControls.ThinkingLevels, previous) {
					ch.thinkingLevel = previous
				} else if len(ch.modelControls.ThinkingLevels) > 1 && ch.thinkingLevel == "" {
					ch.composer.notice = "请选择新模型的思考档位"
				} else if previous != "" && previous != ch.thinkingLevel {
					ch.composer.notice = "新模型不支持原思考档位，已使用模型默认设置"
				}
			}
			if ch.Queue != nil {
				ch.Queue.Evaluate(sid)
			}
			ch.invalidate()
		})
	})
	ch.invalidate()
}

func (ch *Chat) applyNextModel() {
	if ch.nextModel == "" {
		return
	}
	id := ch.nextModel
	if ch.models != nil && !slices.ContainsFunc(ch.models, func(m protocol.ModelInfo) bool { return m.ID == id }) {
		return
	}
	ch.switchModel(id)
}

func (ch *Chat) hasQueuedModelWork() bool {
	return ch.Queue != nil && ch.currentSessionID() != "" && len(ch.Queue.Snapshot(ch.currentSessionID())) > 0
}

func (ch *Chat) currentModelID() string {
	if ch.nextModel != "" {
		return ch.nextModel
	}
	if ch.sessionModel != "" {
		return ch.sessionModel
	}
	return ch.model
}

func (ch *Chat) promptPolicy() business.PromptPolicy {
	return business.PromptPolicy{HasTeam: ch.team != nil, Streaming: ch.streaming(), Compacting: ch.compacting}
}

func (ch *Chat) sendPreconditions() business.SendPreconditions {
	return business.SendPreconditions{
		PromptPolicy: ch.promptPolicy(), Draft: ch.input,
		Queued: ch.isQueuedConversation(), TeamBlocked: ch.teamBlocked(),
		ReadOnly: ch.history.only, Deleting: ch.deleting,
		SessionUnready:     ch.projectContextProblem() != "" || ch.preparing || ch.modelProblem() != "" || ch.modelChanging || ch.manager != nil && (ch.ready == nil || !ch.ready.closed || ch.ready.err != nil || ch.manager.Client() == nil),
		UnsupportedImages:  ch.unsupportedDraftImages(),
		LoadingAttachments: ch.attachmentReadPending(),
	}
}

// A standalone chat can use a directly bound SDK model. The desktop shell
// supplies the catalog loader even before its first successful response.
func (ch *Chat) modelProblem() string {
	if ch.nextModel != "" && !ch.streaming() && !ch.modelChanging && (ch.models == nil || slices.ContainsFunc(ch.models, func(m protocol.ModelInfo) bool { return m.ID == ch.nextModel })) {
		return "下一轮模型尚未绑定，请在模型菜单中重新选择"
	}
	if ch.models == nil && ch.OnRetryModels == nil && ch.modelsError == "" && ch.authFailedModel == "" {
		return ""
	}
	if ch.modelsError != "" {
		return "模型列表加载失败，请打开模型菜单重试"
	}
	if !ch.modelsLoaded {
		return "正在检查可用模型…"
	}
	id := ch.currentModelID()
	if id != "" && ch.authFailedModel == id {
		return "鉴权失败，请在模型设置更新凭据，或选择其他模型"
	}
	if id == "" {
		return "请选择可用模型"
	}
	for _, m := range ch.models {
		if m.ID == id {
			if id == ch.sessionModel && len(ch.modelControls.ThinkingLevels) > 1 && !slices.Contains(ch.modelControls.ThinkingLevels, ch.thinkingLevel) {
				return "请选择当前模型支持的思考档位"
			}
			return ""
		}
	}
	return "所选模型不可用：" + id + "。请重新选择或配置模型。"
}

func (ch *Chat) canSend() bool { return business.CanSend(ch.sendPreconditions()) }

// A direct Bot run must have been accepted by its Host before it can own a
// follow-up. The group and automation Hosts schedule their own messages.
func (ch *Chat) queueMode() bool {
	sid := ch.currentSessionID()
	if ch.Queue == nil || sid == "" || ch.isQueuedConversation() {
		return false
	}
	if ch.streaming() {
		if ch.team == nil {
			return true
		}
		r := ch.team.run
		return !ch.team.busy && ch.runActive && r.ID == ch.runID && (r.State == "accepted" || r.State == "running")
	}
	return !ch.teamBlocked() && ch.Queue.PendingDispatch(sid)
}

// The same action switches immediately between send and stop.
func (ch *Chat) sendButton(c *ui.Context) {
	busy := ch.streaming()
	if ch.queueMode() {
		ready := ch.sendPreconditions().DraftReady()
		button := ch.compactAction(c, "queue-draft", "加入队列", "排队", !ready).
			MinHeight(theme.ComposerActionSize).Height(theme.ComposerActionSize).Radius(theme.RadiusControl).
			Tooltip("加入本会话队列，按顺序发送")
		if button.Clicked() && ready {
			ch.send()
		}
		if !busy {
			return
		}
		button.Margin(0, theme.Space1, 0, 0)
	}
	ready := ch.canSend()
	// 焦点：保留默认焦点环（可访问性：FocusRing(false) 须有替代
	// 焦点指示，圆钮不另做替代描边，故不关）。
	send := ui.ButtonBase(c.Key("send-button")).Size(theme.ComposerActionSize, theme.ComposerActionSize).Shrink(0).Radius(theme.RadiusPill).
		Label(sendLabel(busy)).Tooltip(sendLabel(busy)).Cursor(ui.CursorPointer).Disabled(ch.stopping || !busy && !ready)
	fill := ch.pal.Muted
	if busy || ready {
		fill = ch.pal.Accent
		if send.Hovered() {
			fill = ch.pal.AccentHover
		}
	}
	if send.Pressed() && (ready || busy) {
		fill = ch.pal.AccentHover
	}
	send.Background(fill).Center().Children(func() {
		glyph := icons.Send
		if busy {
			glyph = icons.Stop
		}
		ui.Icon(c, glyph).Size(theme.IconBody, theme.IconBody).TextColor(ch.pal.OnAccentIcon)
	})
	if busy {
		if send.Clicked() {
			components.EmitAudio(ch.Sound, components.EventRelease)
			ch.stop()
		}
	} else if ready && send.Clicked() {
		components.EmitAudio(ch.Sound, components.EventPulse)
		ch.send()
	}
}

func sendLabel(busy bool) string {
	if busy {
		return "停止"
	}
	return "发送"
}

func (ch *Chat) projectContextProblem() string {
	for _, f := range ch.pending {
		if f.workspaceRoot != "" && f.workspaceRoot != ch.projectRoot && (ch.ProjectDirectories == nil || !slices.Contains(ch.ProjectDirectories(ch.projectRoot), f.workspaceRoot)) {
			return "引用不属于当前项目，请移除或切回原项目：" + f.name
		}
	}
	return ""
}
