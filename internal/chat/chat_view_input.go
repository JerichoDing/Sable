package chat

import (
	"context"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"sable/internal/business"
	bizcomponents "sable/internal/business/components"
	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/orchestration/queue"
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
					ui.Box(c.Key("composer-queue-box")).FillWidth().MaxWidth(theme.ComposerMaxWidth).Children(func() {
						bizcomponents.MessageQueue(c, bizcomponents.MessageQueueProps{
							Model: bizcomponents.MessageQueueModel{
								Key:        "chat-queue",
								Items:      items,
								AutoPaused: ch.Queue.IsAutoPaused(sid),
							},
							Sound: ch.Sound,
							OnSteerPromote: func(id string) {
								ch.launchUIWork(func() {
									err := ch.Queue.PromoteNow(context.Background(), sid, id, queue.PromoteSteer)
									ch.onMain(func() {
										if err != nil {
											ch.SetStatusError(err)
										}
										ch.invalidate()
									})
								})
							},
							OnInterruptPromote: func(id string) {
								ch.launchUIWork(func() {
									err := ch.Queue.PromoteNow(context.Background(), sid, id, queue.PromoteInterrupt)
									ch.onMain(func() {
										if err != nil {
											ch.SetStatusError(err)
										}
										ch.invalidate()
									})
								})
							},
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
						})
					})
				}
			}
		}
		// Native opaque Card powered by Beautiful UI Prompt Bar (Pill) shell.
		// One line by default; attachments and multiline input grow the same card.
		var areaFocused bool
		multiline := len(ch.pending) > 0 || strings.Contains(ch.input, "\n")
		card := bizcomponents.PromptBarShell(c, bizcomponents.PromptBarShellOptions{
			Label:     "composer-card",
			Mode:      bizcomponents.PromptBarModePill,
			Multiline: multiline,
			MaxWidth:  theme.ComposerMaxWidth,
			MinHeight: theme.ComposerMinHeight,
			Padding:   theme.ChatGlassPadding,
			Gap:       theme.Space2,
			Focused:   ch.composer.editorFocused,
		}, func() {
			ch.pendingChips(c)
			editor := func() {
				area := ui.TextAreaBase(c.Key("message-editor"), &ch.input).
					Placeholder("发消息…").FontSize(theme.FontBody).FontWeight(theme.WeightRegular).TextColor(ch.pal.Text).
					FixedLineHeight(theme.ComposerLineHeight).PaddingY(theme.SpaceHalf).
					Grow(1).Basis(0).MinWidth(0).MarginX(theme.Space2).Label("消息输入").Lines(1, 12)
				if !ch.PanelOpen() {
					components.AutoFocusOnce(area)
				}
				if ch.composerRefocus {
					area.Focus()
					ch.composerRefocus = false
				}
				components.ProtectIMEEscape(area)
				if area.Composing() {
					// IME candidate keys belong to the editor, not to @ completion or send.
					area.OnTextKey(nil)
				} else {
					area.OnTextKey(ch.composerKey)
				}
				area.OnPaste(func(text string) bool {
					return ch.pasteClipboardAttachment(false)
				})
				areaFocused = area.Focused()
				ch.composer.editorFocused = areaFocused
				ch.composerMentions(c, area)
			}
			if len(ch.pending) > 0 {
				ui.Row(c.Key("attachment-editor-row")).FillWidth().Children(editor)
				ui.Row(c.Key("attachment-actions")).FillWidth().AlignItems(ui.Center).Children(func() { ch.composerPlus(c); ui.Spacer(c); ch.sendButton(c) })
			} else {
				ui.Row(c.Key("compact-editor-row")).FillWidth().AlignItems(ui.End).Children(func() { ch.composerPlus(c); editor(); ch.sendButton(c) })
			}
		})
		if areaFocused {
			card.Border(theme.ChatGlassBorder, ch.pal.FocusRing)
		}
		if ch.composer.loading > 0 {
			ui.Text(c, "正在添加附件…").FontSize(theme.FontCaption).TextColor(ch.pal.Muted)
		}
		if ch.composer.notice != "" {
			ui.Text(c, ch.composer.notice).Label("附件提示").FontSize(theme.FontCaption).TextColor(ch.pal.Danger).Wrap().MaxHeight(theme.ControlHeightPill)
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

// switchModel 切换模型：空会话直接以新模型重建（无感）；有内容的
// 会话不动（当前会话继续原模型），下次新会话生效。
func (ch *Chat) switchModel(id string) {
	p := ch.promptPolicy()
	if ch.model == id || !p.CanSwitchModel() {
		return
	}
	ch.model = id
	if business.ShouldRecreateOnModelSwitch(p.HasTeam, p.Streaming, p.Compacting, len(ch.messages)) {
		ch.newSessionWithDraft()
	}
	ch.invalidate()
}

func (ch *Chat) promptPolicy() business.PromptPolicy {
	return business.PromptPolicy{HasTeam: ch.team != nil, Streaming: ch.streaming(), Compacting: ch.compacting}
}

// canSend snapshots UI-owned state for the side-effect-free composer policy.
func (ch *Chat) canSend() bool {
	return business.CanSend(business.SendPreconditions{
		PromptPolicy: ch.promptPolicy(), Draft: ch.input, AttachmentCount: len(ch.pending),
		Queued: ch.isQueuedConversation(), TeamBlocked: ch.teamBlocked(),
		ReadOnly: ch.history.only, Deleting: ch.deleting,
		SessionUnready:     ch.manager != nil && (ch.ready == nil || !ch.ready.closed || ch.ready.err != nil),
		LoadingAttachments: ch.composer.loading != 0,
	})
}

// sendButton 是内嵌发送/停止圆钮：Accent 底、向上箭头，
// 流式中换方块停止；禁用态 Hairline。
func (ch *Chat) sendButton(c *ui.Context) {
	busy := ch.streaming()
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

// pendingChips 画待发送附件条（composer 卡内顶端，横向紧凑流式卡片）。
func (ch *Chat) pendingChips(c *ui.Context) {
	if len(ch.pending) == 0 {
		return
	}
	// Two attachment rows are the composer's vertical budget; the rest stay
	// reachable by scroll rather than pushing the editor/send action offscreen.
	ui.Scroll(c.Key("pending-attachments")).Label("附件列表").MaxHeight(2*theme.ControlHeightPill + theme.Space3).FillWidth().Children(func() {
		ui.Row(c).FillWidth().Wrap().Gap(theme.Space1 + theme.SpaceHalf).Children(func() {
			for i, f := range ch.pending {
				i, f := i, f
				ui.Row(c.Key(fmt.Sprintf("att-chip-%d-%s", i, f.name))).MaxWidth(240).Gap(theme.Space1+theme.SpaceHalf).
					AlignItems(ui.Center).Padding(theme.Space1, theme.Space1+theme.SpaceHalf, theme.Space1, theme.Space2).
					Radius(theme.RadiusInput).Background(ch.pal.Field).Border(theme.BorderHairline, ch.pal.Hairline).Children(func() {
					if f.preview != nil {
						ui.Image(c, f.preview).Size(theme.ComposerThumbnailSize, theme.ComposerThumbnailSize).Fit(ui.Cover).Radius(theme.RadiusSmall).Clip()
					} else {
						ui.Icon(c, icons.Paperclip).Size(theme.IconSmall, theme.IconSmall).Shrink(0).TextColor(ch.pal.Muted)
					}
					ui.Text(c, f.name).FontSize(theme.FontCaption).FontWeight(theme.WeightMedium).TextColor(ch.pal.Text).
						SingleLine().Ellipsis("…").Shrink(1).MinWidth(0).Tooltip(f.name)
					if ch.iconAction(c, fmt.Sprintf("remove-attachment-%d", i), "移除附件", icons.Close, false, false).
						Size(theme.IdentityBadgeHeight, theme.IdentityBadgeHeight).Radius(theme.RadiusPill).Clicked() {
						ch.removeAttachment(i)
					}
				})
			}
		})
	})
}
