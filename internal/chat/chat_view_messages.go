package chat

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"sable/internal/business"
	bizcomponents "sable/internal/business/components"
	"sable/internal/components"
	"sable/internal/theme"
	"sable/internal/whale"
)

// ---------------------------------------------------------------------------
// 消息
// ---------------------------------------------------------------------------

// messageView 画一条完整消息（兼容单行调用点）。
func (ch *Chat) messageView(c *ui.Context, m *message) {
	ch.messageRowView(c, transcriptRow{msg: m, chunkIdx: 0, chunkCnt: 1, chunkText: m.text, trace: []*message{m}})
}

// messageRowView 画消息或其增量虚拟化分块；短消息与长消息单块保持完全一致，
// 100KB+ 长回复按顶层块边界切分为不可变前序块与流式尾块，仅视口内分块参与布局。
func (ch *Chat) messageRowView(c *ui.Context, row transcriptRow) {
	m := row.msg
	if m.mine {
		ch.userMessage(c, m)
		return
	}
	isFirst := row.chunkIdx == 0
	isLast := row.chunkIdx == row.chunkCnt-1
	multi := row.chunkCnt > 1
	ui.Row(c).FillWidth().AlignItems(ui.Start).Children(func() {
		// Keep a zero flex basis so long Markdown is not intrinsically measured each frame.
		col := ui.Column(c).Grow(1).Basis(0).MinWidth(0).MaxWidthPercent(ch.assistantWidthPercent()).AlignItems(ui.Start)
		if isFirst || isLast {
			col.Gap(theme.Space1)
		}
		col.Children(func() {
			if isFirst {
				ch.turnTrace(c, row.trace)
				if m.text != "" {
					ch.assistantMessageHeading(c, m)
				}
			}
			if isLast && m.failure != nil {
				ch.replyFailureCard(c.Key(m.id), m.failure, false)
			}
			if m.text == "" {
				if isLast && !m.done {
					ch.streamIndicator(c, m)
				}
				return
			}
			// Keep the Markdown parent stable when the reply finishes so selections
			// and the incremental parser survive the final frame.
			label := fmt.Sprintf("assistant-body-%d", m.id)
			if !isFirst {
				label = fmt.Sprintf("assistant-body-%d-part-%d", m.id, row.chunkIdx)
			}
			body := ui.Column(c.Key("assistant-body")).MaxWidthPercent(100).MinWidth(0).TextColor(ch.pal.Text).Label(label)
			if multi {
				body.FillWidth()
			}
			if !ch.flatMessages {
				body.Background(ch.pal.AssistantBubble)
				switch {
				case !multi:
					body.Radius(theme.RadiusBubble).Padding(theme.ChatBubblePaddingY, theme.Space3)
				case isFirst:
					body.Radius(theme.RadiusBubble, theme.RadiusBubble, 0, 0).Padding(theme.ChatBubblePaddingY, theme.Space3, theme.ChatParagraphGap/2, theme.Space3)
				case isLast:
					body.Radius(0, 0, theme.RadiusBubble, theme.RadiusBubble).Padding(theme.ChatParagraphGap/2, theme.Space3, theme.ChatBubblePaddingY, theme.Space3)
				default:
					body.Radius(0).Padding(theme.ChatParagraphGap/2, theme.Space3)
				}
			} else if multi {
				body.Padding(theme.ChatParagraphGap/2, 0)
			}
			body.Children(func() {
				streamingTail := isLast && !m.done
				st := bizcomponents.StreamingStatusDone
				if streamingTail {
					st = bizcomponents.StreamingStatusStreaming
				}
				streamKey := fmt.Sprintf("stream-%d", m.id)
				if !isFirst {
					streamKey = fmt.Sprintf("stream-%d-p%d", m.id, row.chunkIdx)
				}
				bizcomponents.Streaming(c, bizcomponents.StreamingProps{
					Model: bizcomponents.StreamingModel{
						Key:    streamKey,
						Status: st,
					},
					BodySlot: func() {
						if isFirst && len(m.skillActivations) > 0 {
							ui.Row(c.Key(fmt.Sprintf("skill-acts-%d", m.id))).FillWidth().Wrap().Gap(theme.Space1).
								Padding(0, 0, theme.Space1, 0).Children(func() {
								for _, act := range m.skillActivations {
									act := act
									prefix := "Skill"
									variant := components.VariantSoft
									if act.Source == "explicit" {
										prefix = "/skill"
										variant = components.VariantPrimary
									}
									components.Button(c, components.ButtonOptions{
										Key:       fmt.Sprintf("skill-act-%d-%s-%s", m.id, act.Source, act.Slug),
										Label:     fmt.Sprintf("%s:%s", prefix, act.Slug),
										AriaLabel: "打开 Skill " + act.Slug,
										Variant:   variant,
										Size:      components.SizeCompact,
										Sound:     ch.Sound,
										OnClick: func() {
											if ch.OnSkillActivationClick != nil {
												ch.OnSkillActivationClick(act.Slug)
											}
										},
									})
								}
							})
						}
						if ch.showFindHit(c, transcriptChunkKey{m.id, row.chunkIdx}, row.chunkText, ch.pal.Text) {
							return
						}
						if streamingTail {
							markdown.Stream(c, row.chunkText, &ch.md).FixedLineHeight(ch.contentLineHeight(theme.ChatAssistantLine))
							ch.streamIndicator(c, m)
						} else {
							markdown.View(c, row.chunkText, &ch.md).FixedLineHeight(ch.contentLineHeight(theme.ChatAssistantLine))
						}
					},
					Sound: ch.Sound,
				})
			})
			if isLast && m.done {
				ch.assistantMessageFooter(c, m)
			}
		})
	})
}

func (ch *Chat) assistantMessageHeading(c *ui.Context, m *message) {
	name := "Sable"
	if ch.team != nil && strings.TrimSpace(ch.team.binding.Name) != "" {
		name = ch.team.binding.Name
	}
	ui.Row(c.Key("assistant-heading")).FillWidth().MinWidth(0).Gap(theme.Space2).AlignItems(ui.Center).
		Label(fmt.Sprintf("消息作者 %d", m.id)).Children(func() {
		ui.Box(c).Size(theme.AvatarSize, theme.AvatarSize).Radius(theme.RadiusSmall).Background(ch.pal.AccentTint).Center().Shrink(0).Children(func() {
			ch.avatarView(c, whale.Options{Size: theme.ChatTitleAvatarSize, State: whale.Idle})
		})
		ui.Text(c, name).FontSize(theme.FontSecondary).FontWeight(theme.WeightLabel).TextColor(ch.pal.Text).
			MinWidth(0).Shrink(1).SingleLine().Ellipsis("…").Tooltip(name)
		ch.messageTimestamp(c, m)
	})
}

// Missing timestamps are left absent; no synthetic history dates are shown.
func messageStartsTimeGroup(msgs []*message, i int) bool {
	var prev time.Time
	if i > 0 {
		prev = msgs[i-1].at
	}
	return business.ShouldStartTimeGroup(prev, msgs[i].at, theme.ChatTimeGap)
}

func (ch *Chat) messageTimeSeparator(c *ui.Context, msgs []*message, i int) {
	if !messageStartsTimeGroup(msgs, i) {
		return
	}
	top, bottom := theme.ChatTimeInset, theme.Space2
	if i == 0 {
		top, bottom = theme.ChatFirstTimeInset, theme.Space3
	}
	ui.Box(c).FillWidth().Height(theme.ChatTimeHeight).Margin(top, 0, bottom, 0).Center().
		Label(fmt.Sprintf("message-time-%d", msgs[i].id)).Children(func() {
		ui.Text(c, formatMessageTime(msgs[i].at, ch.now())).FontSize(theme.FontCaption).TextColor(ch.pal.Muted).SingleLine()
	})
}

func formatMessageTime(at, now time.Time) string { return business.FormatMessageTime(at, now) }

// Show activity until visible reasoning, tools, or answer text takes its place.
func (ch *Chat) streamIndicator(c *ui.Context, m *message) {
	p := business.TranscriptProjector{
		Done: m.done, HasText: m.text != "", HasThinking: m.thinking != "",
		ShowThinking: ch.displayPrefs.ShowThinking, HasTools: !ch.displayPrefs.HideToolCalls && len(m.tools) > 0,
	}
	switch p.Indicator() {
	case business.IndicatorActivity:
		state := ch.whaleState()
		label := business.ResolveActivityPhase(business.ActivityState(state))
		var elapsed time.Duration
		if !m.at.IsZero() {
			elapsed = ch.now().Sub(m.at)
		}
		ui.Row(c).Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
			ch.avatarView(c, whale.Options{Size: theme.AvatarSize, State: state, Live: true})
			bizcomponents.Loading(c, bizcomponents.LoadingProps{
				Model: bizcomponents.LoadingModel{
					Key:         fmt.Sprintf("chat-loading-%d", m.id),
					Mode:        bizcomponents.LoadingModeDrive,
					Status:      bizcomponents.LoadingStatusRunning,
					Label:       label,
					Elapsed:     elapsed,
					ShowElapsed: !m.at.IsZero(),
				},
				Sound: ch.Sound,
			})
		})
	case business.IndicatorStaticDot:
		ui.Box(c).Margin(theme.SpaceHalf, 0, 0, 0).Children(func() {
			pulseDot(c, theme.PulseDotSize, ch.pal.Accent)
		})
	}
}

// pulseDot 画流式中的静止脉冲点（pilot 为呼吸动画；静止是 R-M0.4
// 帧预算的取舍：50KB 长流式下任何自驱动动画都会叠加整景 paint-only
// 重绘，实测挤爆 60fps 预算，故仅保留位置语义、不动画）。
func pulseDot(c *ui.Context, size float32, col ui.Color) {
	components.StatusPulseDot(c, components.StatusPulseOptions{Size: size, Color: col, Live: false})
}

// userMessage：右侧气泡与附件，重发在气泡左侧 hover/focus 时出现。
func (ch *Chat) userMessage(c *ui.Context, m *message) {
	ui.Column(c).FillWidth().MinWidth(0).Gap(theme.Space1).Children(func() {
		for i, f := range m.files {
			row := ui.Row(c).FillWidth().MinWidth(0).Gap(theme.Space2).AlignItems(ui.Center)
			row.Children(func() {
				ui.Spacer(c)
				if m.text == "" && i == len(m.files)-1 {
					ch.resendAction(c, row, m)
				}
				ui.Row(c.Key(i)).Width(theme.ComposerAttachmentWidth).MinWidth(0).MaxWidthPercent(float32(ch.DisplayPreferences().BubbleWidth)).
					Padding(theme.Space1).Radius(theme.RadiusInput).Background(ch.pal.Surface).Border(theme.BorderHairline, ch.pal.Hairline).
					Label(fmt.Sprintf("message-attachment-%d-%d", m.id, i)).Children(func() { ch.attachmentPreviewButton(c, f) })
			})
		}
		// Attachments already carry the user message. Do not draw an empty
		// black pill underneath image/file-only submissions.
		if m.text == "" && m.quote == "" {
			return
		}
		row := ui.Row(c.Key("user-row")).FillWidth().Gap(theme.Space2).AlignItems(ui.Center).Label(fmt.Sprintf("user-row-%d", m.id))
		row.Children(func() {
			ui.Spacer(c)
			ch.copyMessageAction(c, row, m)
			quote := ch.quoteMessageButton(c, m)
			if !row.Hovered() && !row.FocusWithin() {
				quote.Opacity(0)
			}
			edit := ch.editMessageButton(c, m)
			if !row.Hovered() && !row.FocusWithin() && !(ch.messageEdit.open && ch.messageEdit.id == m.id) {
				edit.Opacity(0)
			}
			more := ch.messageMoreButton(c, m)
			if !row.Hovered() && !row.FocusWithin() && !(ch.messageMenu.open && ch.messageMenu.id == m.id) {
				more.Opacity(0)
			}
			ch.resendAction(c, row, m)
			// 用户在 Bubble/Flat 两种模式都保持同一黑白气泡语义。
			ui.Box(c).MinWidth(0).MaxWidthPercent(float32(ch.DisplayPreferences().BubbleWidth)).Radius(theme.RadiusBubble).
				Label(fmt.Sprintf("user-body-%d", m.id)).Background(ch.pal.UserBubble).
				Padding(theme.ChatBubblePaddingY, theme.Space3).Children(func() {
				ui.Column(c).MinWidth(0).Gap(theme.Space1).Children(func() {
					if m.quote != "" {
						ui.Text(c, "引用消息："+business.TruncateChatText(strings.Join(strings.Fields(m.quote), " "), 200)).
							FontSize(theme.FontCaption).TextColor(ch.pal.OnUserBubble).Wrap().Label(fmt.Sprintf("已发送引用 %d", m.id)).Tooltip(m.quote)
					}
					if m.text != "" {
						text := m.text
						if ch.showFindHit(c, transcriptChunkKey{m.id, 0}, text, ch.pal.OnUserBubble) {
							return
						}
						if m.automationSource {
							label := "自动化任务"
							if m.automationName != "" {
								label = "由自动化「" + m.automationName + "」发送"
							}
							ui.Text(c, label).Wrap().FontSize(theme.FontCaption).TextColor(ch.pal.OnUserBubble)
							const previewRunes = 180
							preview := business.TruncateChatText(text, previewRunes)
							if lines := strings.SplitN(preview, "\n", 5); len(lines) == 5 {
								preview = strings.Join(lines[:4], "\n") + "…"
							}
							if preview != text {
								label := "展开全文"
								if m.sourceExpanded {
									label = "收起全文"
								} else {
									text = preview
								}
								if ch.compactAction(c, "automation-expand", label, label, false).Expanded(m.sourceExpanded).Clicked() {
									m.sourceExpanded = !m.sourceExpanded
								}
							}
						}
						ui.Text(c, text).Font(ch.DisplayPreferences().FontFamily).FontSize(ch.contentFontSize()).FontWeight(theme.WeightRegular).FixedLineHeight(ch.contentLineHeight(theme.ChatUserLine)).TextColor(ch.pal.OnUserBubble).Selectable()
					}
				})
			})
		})
	})
}

func (ch *Chat) resendAction(c *ui.Context, row ui.Element, m *message) {
	// Inline action keeps the transcript spacing fixed. It is revealed
	// by pointer or keyboard focus; native context menus remain usable.
	if ch.team == nil && !ch.history.only && !ch.streaming() && ch.isLastUser(m) {
		resend := ui.ButtonBase(c.Key("resend")).Size(theme.ChatActionSize, theme.ChatActionSize).Shrink(0).
			Radius(theme.RadiusSmall).Label("重发").Tooltip("重发").Center()
		if !row.Hovered() && !row.FocusWithin() {
			resend.Opacity(0)
		}
		bg := ui.Transparent
		if resend.Pressed() {
			bg = ch.pal.Press
		} else if resend.Hovered() {
			bg = ch.pal.Hover
		}
		resend.Background(components.ColorFade(c, resend, "resend-bg", bg))
		resend.Children(func() {
			ui.Icon(c, iconChatResend).Size(theme.ChatActionIcon, theme.ChatActionIcon).TextColor(ch.pal.Muted)
		})
		if resend.Clicked() {
			ch.resend()
		}
	}
}

func (ch *Chat) isLastUser(m *message) bool {
	for i := len(ch.messages) - 1; i >= 0; i-- {
		if ch.messages[i].mine {
			return ch.messages[i] == m
		}
	}
	return false
}

func (ch *Chat) hasVisibleTrace(m *message) bool {
	return (ch.displayPrefs.ShowThinking && m.thinking != "") || (!ch.displayPrefs.HideToolCalls && len(m.tools) > 0)
}

// A Pi turn can emit several assistant messages before its final answer.
// The outer disclosure owns every visible step, in the original message order.
func (ch *Chat) turnTrace(c *ui.Context, steps []*message) {
	var thoughts, calls, failed, running int
	for _, step := range steps {
		if ch.displayPrefs.ShowThinking && step.thinking != "" {
			thoughts++
		}
		if !ch.displayPrefs.HideToolCalls {
			calls += len(step.tools)
			for _, tc := range step.tools {
				switch tc.state {
				case toolError:
					failed++
				case toolRunning:
					running++
				}
			}
		}
	}
	if thoughts+calls == 0 {
		return
	}
	title := "思考过程"
	if calls > 0 {
		title = fmt.Sprintf("%d 次工具调用", calls)
		if thoughts > 0 {
			title = "思考过程 · " + title
		}
	}
	owner := steps[0]
	components.Disclosure(c, &owner.traceOpen, components.DisclosureOptions{
		Key: fmt.Sprintf("turn-trace-%d", owner.id), Title: title, Sound: ch.Sound,
		Trailing: func() {
			if running > 0 {
				components.Badge(c, components.BadgeOptions{Text: fmt.Sprintf("%d 运行中", running), Variant: components.BadgeAccent})
			}
			if failed > 0 {
				components.Badge(c, components.BadgeOptions{Text: fmt.Sprintf("%d 失败", failed), Variant: components.BadgeDanger})
			}
		},
	}, func() {
		for _, step := range steps {
			if !ch.hasVisibleTrace(step) {
				continue
			}
			ui.Column(c.Key(step.id)).FillWidth().MinWidth(0).Gap(theme.Space1).Children(func() {
				if ch.displayPrefs.ShowThinking && step.thinking != "" {
					bizcomponents.ReasoningBody(c, step.thinking)
				}
				if !ch.displayPrefs.HideToolCalls && len(step.tools) > 0 {
					ch.toolRows(c, step)
				}
			})
		}
	})
}

const slowToolThreshold = 45 * time.Second

func (ch *Chat) toolRows(c *ui.Context, m *message) {
	now := ch.now()
	items := make([]bizcomponents.ToolChipsToolItem, 0, len(m.tools))
	for _, tc := range m.tools {
		st := bizcomponents.ToolChipsStatusSuccess
		slowHint := ""
		dur := tc.duration
		switch tc.state {
		case toolRunning:
			st = bizcomponents.ToolChipsStatusRunning
			if !tc.startedAt.IsZero() {
				elapsed := now.Sub(tc.startedAt)
				if elapsed >= slowToolThreshold {
					slowHint = "该步骤已运行超过 45 秒，可继续等待或点击停止后重试"
				}
			}
		case toolError:
			st = bizcomponents.ToolChipsStatusFailed
		}
		detail := tc.input
		if tc.result != "" {
			if detail != "" {
				detail += "\n"
			}
			detail += tc.result
		}
		if tc.truncated {
			detail += "\n（输出已截断）"
		}
		items = append(items, bizcomponents.ToolChipsToolItem{
			ID:          tc.id,
			Name:        tc.name,
			DisplayName: bizcomponents.HumanActionLabel(tc.name),
			Summary:     toolPreview(tc),
			Detail:      detail,
			SlowHint:    slowHint,
			Status:      st,
			Duration:    dur,
		})
	}
	bizcomponents.ToolRows(c, bizcomponents.ToolChipsProps{
		Model:          bizcomponents.ToolChipsModel{Items: items},
		ExpandedItemID: &m.expandedToolID,
		Sound:          ch.Sound,
	})
}

// toolPreview 从输入 JSON 提取一行预览（path/command 等常见字段）。
func toolPreview(tc *toolCall) string {
	return business.ExtractToolPreview(tc.input)
}

func buildTurnRailItems(msgs []*message, msgFirstRow ...[]int) []bizcomponents.TurnRailTurn {
	var rowMap []int
	if len(msgFirstRow) > 0 {
		rowMap = msgFirstRow[0]
	}
	var turns []bizcomponents.TurnRailTurn
	for i, m := range msgs {
		if !m.mine {
			continue
		}
		prompt := strings.TrimSpace(m.text)
		if prompt == "" && len(m.files) > 0 {
			prompt = fmt.Sprintf("附件：%s", m.files[0].name)
		}
		detail := ""
		busy := false
		for j := i + 1; j < len(msgs); j++ {
			if msgs[j].mine {
				break
			}
			if !msgs[j].done {
				busy = true
			}
			if detail == "" && strings.TrimSpace(msgs[j].text) != "" {
				detail = msgs[j].text
			}
		}
		rowIdx := i
		if i < len(rowMap) {
			rowIdx = rowMap[i]
		}
		turns = append(turns, bizcomponents.TurnRailTurn{
			ID:           fmt.Sprintf("msg-%d", m.id),
			TurnNumber:   len(turns) + 1,
			MessageIndex: rowIdx,
			Prompt:       prompt,
			Detail:       detail,
			Busy:         busy,
		})
	}
	return turns
}

func activeTurnIndex(turns []bizcomponents.TurnRailTurn, firstVisible, lastVisible int) int {
	if len(turns) == 0 {
		return -1
	}
	if lastVisible < firstVisible {
		return len(turns) - 1
	}
	active := 0
	for i, t := range turns {
		if t.MessageIndex <= firstVisible {
			active = i
		} else if t.MessageIndex <= lastVisible && active == 0 && turns[0].MessageIndex > firstVisible {
			active = i
		}
	}
	return active
}

func (ch *Chat) transcriptView(c *ui.Context, paneWidth float32, msgs []*message, rows []transcriptRow, firstRows []int, linkedRow int) {
	var turns []bizcomponents.TurnRailTurn
	sidePadding := float32(chatPadX)
	if paneWidth >= theme.TurnRailMinChatWidth {
		turns = buildTurnRailItems(msgs, firstRows)
		if len(turns) >= 2 {
			sidePadding = theme.TurnRailWidth + 2*theme.Space1
		}
	} else if paneWidth == 0 {
		// Bounds are available after the first layout, including in a split pane.
		c.Invalidate()
	}
	ui.Box(c.Key("transcript-stage")).Grow(1).MinHeight(0).FillWidth().Children(func() {
		ui.List(c, &ch.list, len(rows), func(i int) {
			row := rows[i]
			outer := ui.Column(c).FillWidth().AlignItems(ui.Center)
			if i > 0 && row.chunkIdx == 0 {
				outer.Margin(theme.Space3, 0, 0, 0)
			}
			outer.Children(func() {
				content := ui.Column(c).FillWidth().MaxWidth(theme.ChatContentMaxWidth).MinWidth(0)
				if ch.find.open && ch.find.index >= 0 && ch.find.index < len(ch.find.hits) && ch.find.hits[ch.find.index].row == i {
					content.Background(ch.pal.AccentTint).Radius(theme.RadiusInput).Border(theme.BorderHairline, ch.pal.AccentBorder).Label("当前查找结果")
				}
				if !ch.find.open && i == linkedRow {
					content.Background(ch.pal.AccentTint).Radius(theme.RadiusInput).Border(theme.BorderHairline, ch.pal.AccentBorder).Label("链接消息")
				}
				content.Children(func() {
					if row.chunkIdx == 0 {
						ch.messageTimeSeparator(c, msgs, row.msgIdx)
					}
					ch.messageRowView(c, row)
				})
			})
		}).TrackScroll(&ch.transcriptScroll).Scrollbars(false).Fill().Label("对话消息").Padding(0, sidePadding, theme.Space4, sidePadding).Justify(ui.Start)
		ch.turnRailOverlay(c, turns)
		ch.scrollToBottomOverlay(c)
	})
}

func (ch *Chat) turnRailOverlay(c *ui.Context, turns []bizcomponents.TurnRailTurn) {
	if len(turns) < 2 {
		return
	}
	first, last := ch.list.Visible()
	active := activeTurnIndex(turns, first, last)
	ui.Box(c.Key("turn-rail-anchor")).Absolute().Left(theme.Space1).Top(theme.Space3).Children(func() {
		bizcomponents.TurnRail(c, bizcomponents.TurnRailProps{
			Model: bizcomponents.TurnRailModel{
				Key:         "chat-turn-rail",
				Turns:       turns,
				ActiveIndex: active,
			},
			State: &ch.turnRail,
			Sound: ch.Sound,
			OnJump: func(turn bizcomponents.TurnRailTurn) {
				ch.list.ScrollTo(turn.MessageIndex, ui.Start)
			},
		})
	})
}

func (ch *Chat) scrollToBottomOverlay(c *ui.Context) {
	if ch.list.AtEnd() || ch.transcriptScroll.MaxY-ch.transcriptScroll.Y <= theme.TranscriptReturnDistance {
		return
	}
	ui.Row(c.Key("scroll-bottom-wrap")).Absolute().Bottom(theme.Space2).Left(0).Right(0).Justify(ui.Center).Children(func() {
		btn := ui.ButtonBase(c.Key("scroll-to-bottom")).Height(theme.ScrollToBottomHeight).
			PaddingX(theme.Space3).Gap(theme.Space1).Radius(theme.RadiusControl).
			AlignItems(ui.Center).Justify(ui.Center).Label("回到最新").Tooltip("滚动到最新消息").
			Border(theme.BorderHairline, ch.pal.LineStrong).Shadow(0, 4, 14, -4, ch.pal.PopoverShadow)
		bg := ch.pal.Card
		if btn.Pressed() {
			bg = ch.pal.Press.Over(ch.pal.Card)
		} else if btn.Hovered() {
			bg = ch.pal.Hover.Over(ch.pal.Card)
		}
		btn.Background(components.ColorFade(c, btn, "scroll-bottom-bg", bg))
		btn.Children(func() {
			ui.Icon(c, iconChevronDown).Size(theme.IconSmall, theme.IconSmall).TextColor(ch.pal.Muted).Shrink(0)
			ui.Text(c, "回到最新").FontSize(theme.FontCaption).FontWeight(theme.WeightMedium).TextColor(ch.pal.Text).SingleLine()
		})
		if btn.Clicked() {
			components.EmitAudio(ch.Sound, components.EventPress)
			ch.list.ScrollToEnd()
		}
	})
}

func (ch *Chat) queueStatusBanner(c *ui.Context) {
	if ch.queueSteering <= 0 && ch.queueFollowUp <= 0 {
		return
	}
	var parts []string
	if ch.queueSteering > 0 {
		parts = append(parts, fmt.Sprintf("插队指令 %d 条", ch.queueSteering))
	}
	if ch.queueFollowUp > 0 {
		parts = append(parts, fmt.Sprintf("排队跟进 %d 条", ch.queueFollowUp))
	}
	ui.Row(c.Key("queue-status-wrap")).FillWidth().Shrink(0).Padding(0, chatPadX, theme.Space1, chatPadX).Justify(ui.Center).Children(func() {
		ui.Row(c.Key("queue-status-banner")).MaxWidth(theme.ChatContentMaxWidth).FillWidth().
			Padding(theme.Space1, theme.Space3).Gap(theme.Space2).AlignItems(ui.Center).
			Radius(theme.RadiusControl).Background(ch.pal.AccentTint).
			Border(theme.BorderHairline, ch.pal.AccentBorder).Label("排队状态提示").Children(func() {
			ui.Box(c).Size(theme.PulseDotSize, theme.PulseDotSize).Radius(theme.RadiusPill).Background(ch.pal.Accent).Shrink(0)
			ui.Text(c, "消息队列："+strings.Join(parts, " · ")).FontSize(theme.FontCaption).
				FontWeight(theme.WeightMedium).TextColor(ch.pal.AccentInk).SingleLine().Ellipsis("…")
		})
	})
}
