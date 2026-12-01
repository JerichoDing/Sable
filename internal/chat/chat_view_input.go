package chat

import (
	"context"
	"errors"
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

// inputRow 是 DS 紧凑输入区：默认一行，自动长高；Enter 发送，
// Shift+Enter 换行。发送/停止留在卡内，模型选择移至标题栏；
// 附件在卡内顶部滚动，整区接受拖放。
func (ch *Chat) inputRow(c *ui.Context, t *ui.Theme) {
	// Shrink(0)：输入区钉在底部，消息列表（Grow 1，独立滚动）让位，
	// 输入框多行增高 / 窗口变矮时也不被压缩。
	wrap := ui.Column(c.Key("composer-wrap")).FillWidth().Padding(0, chatPadX, theme.ChatComposerBottom, chatPadX).Gap(theme.Space1).AlignItems(ui.Center).Shrink(0)
	wrap.Children(func() {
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
					ui.Scroll(c.Key("composer-queue-box")).Label("排队列表").FillWidth().MaxWidth(theme.ChatContentMaxWidth).MaxHeight(3 * theme.ControlHeightRow).Children(func() {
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
		// Native opaque Card powered by Beautiful UI Prompt Bar (Pill) shell.
		// One line by default; attachments and multiline input grow the same card.
		ch.draftDocument()
		var areaFocused bool
		multiline := len(ch.pending) > 0 || strings.Contains(ch.input, "\n")
		card := bizcomponents.PromptBarShell(c, bizcomponents.PromptBarShellOptions{
			Label:     "composer-card",
			Mode:      bizcomponents.PromptBarModePill,
			Multiline: multiline,
			MaxWidth:  theme.ChatContentMaxWidth,
			MinHeight: theme.ComposerMinHeight,
			Padding:   theme.ChatGlassPadding,
			Gap:       theme.Space2,
			Focused:   ch.composer.editorFocused,
		}, func() {
			ch.composerQuote(c)
			ch.attachmentTray(c)
			editor := func() {
				area := ch.messageEditor(c)
				if !ch.PanelOpen() && !ch.find.open {
					components.AutoFocusOnce(area)
				}
				if ch.composerRefocus {
					area.Focus()
					ch.composerRefocus = false
				}
				areaFocused = area.Focused()
				ch.composer.editorFocused = areaFocused
				ch.composerMentions(c, area)
			}
			hasFiles := len(ch.pending) > 0
			// Keep the native editor mounted under the same parent as the tray changes.
			ui.Row(c.Key("editor-row")).FillWidth().AlignItems(ui.End).Children(func() {
				if !hasFiles {
					ch.composerPlus(c)
				}
				editor()
				if !hasFiles {
					ch.sendButton(c)
				}
			})
			if !hasFiles {
				ui.Row(c.Key("composer-mode-row")).FillWidth().AlignItems(ui.Center).Gap(theme.Space2).Children(func() {
					ch.modelChip(c)
					ch.composerMode(c)
				})
			}
			if hasFiles {
				ui.Row(c.Key("attachment-actions")).FillWidth().AlignItems(ui.Center).Gap(theme.Space2).Children(func() {
					ch.composerPlus(c)
					ch.modelChip(c)
					ch.composerMode(c)
					ui.Text(c, ch.attachmentUsage()).FontSize(theme.FontCaption).TextColor(ch.pal.Muted).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
					ch.sendButton(c)
				})
			}
		})
		if areaFocused {
			card.Border(theme.ChatGlassBorder, ch.pal.FocusRing)
		}
		if ch.attachmentReadPending() {
			ui.Text(c, "正在添加附件，完成后可发送或切换模式。").FontSize(theme.FontCaption).TextColor(ch.pal.Muted)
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

// Model chip chevron uses the same artwork as provider selectors.
var iconChevronDown = icons.ChevronDown

// switchModel applies an explicit selection to the current idle session.
func (ch *Chat) switchModel(id string) {
	if id == "" || id == ch.currentModelID() || ch.isQueuedConversation() || ch.history.only || ch.streaming() || ch.runActive || ch.compacting || ch.preparing || ch.modelChanging || ch.deleting || ch.attachmentReadPending() || ch.hasQueuedModelWork() {
		return
	}
	sid := ch.currentSessionID()
	if sid == "" {
		ch.model = id
		ch.invalidate()
		return
	}
	ch.mu.RLock()
	client := ch.client
	ch.mu.RUnlock()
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
				ch.model = res.ResolvedModel
				ch.applyModelBinding(protocol.SessionResponse{SessionID: sid, ResolvedModel: res.ResolvedModel, TextOnlyModel: res.TextOnlyModel, ModelControls: res.ModelControls})
			}
			if ch.Queue != nil {
				ch.Queue.Evaluate(sid)
			}
			ch.invalidate()
		})
	})
	ch.invalidate()
}

func (ch *Chat) hasQueuedModelWork() bool {
	return ch.Queue != nil && ch.currentSessionID() != "" && len(ch.Queue.Snapshot(ch.currentSessionID())) > 0
}

func (ch *Chat) currentModelID() string {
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
		SessionUnready:     ch.modelChanging || ch.manager != nil && (ch.ready == nil || !ch.ready.closed || ch.ready.err != nil || ch.manager.Client() == nil),
		UnsupportedImages:  ch.unsupportedDraftImages(),
		LoadingAttachments: ch.attachmentReadPending(),
	}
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

// sendButton 是内嵌发送/停止圆钮：Accent 底、向上箭头，
// 流式中换方块停止；禁用态 Hairline。
func (ch *Chat) sendButton(c *ui.Context) {
	busy := ch.streaming()
	if ch.queueMode() {
		ready := ch.sendPreconditions().DraftReady()
		button := ch.compactAction(c, "queue-draft", "加入队列", "排队", !ready).
			MinHeight(theme.ComposerActionSize).Height(theme.ComposerActionSize).Radius(theme.RadiusPill).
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
		Label(sendLabel(busy)).Tooltip(sendLabel(busy)).Cursor(ui.CursorPointer).Disabled(!busy && !ready)
	fill := ch.pal.Hairline
	if busy || ready {
		fill = ch.pal.Accent
		if send.Hovered() {
			fill = ch.pal.AccentHover
		}
	}
	send.Background(components.ColorFade(c, send, "send-bg", fill))
	if !c.Preferences().ReduceMotion {
		pose := ui.Pose{}
		if send.Pressed() {
			pose.Scale = theme.PressScalePill // 圆形主操作钮取 pill 档（原 0.92 为档外魔法数）
		}
		send.AnimatePose(pose, ui.Snappy)
	}
	fg := ch.pal.OnAccentIcon
	if !busy && !ready {
		fg = ch.pal.Muted
	}
	send.Center().Children(func() {
		to := float32(0)
		if busy {
			to = 1
		}
		v := to
		if !c.Preferences().ReduceMotion {
			v = send.AnimateTo("busy", to, ui.Animation{Spring: theme.SpringIconSwap})
		} else {
			v = send.Jump("busy", to)
		}
		ui.Box(c).Size(theme.IconBody, theme.IconBody).Children(func() {
			for _, glyph := range []struct {
				svg   *ui.SVG
				shown float32
			}{{icons.ArrowUp, 1 - v}, {icons.Stop, v}} {
				if glyph.shown <= 0.01 {
					continue
				}
				s := 0.4 + 0.6*glyph.shown
				ui.Icon(c, glyph.svg).Absolute().Top(0).Left(0).Size(theme.IconBody, theme.IconBody).
					Scale(s, s).Opacity(min(glyph.shown, 1)).TextColor(fg)
			}
		})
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
