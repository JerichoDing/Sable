// Chat 页视图：左侧会话栏 + 右侧消息区。
package chat

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"mygo-pilot/internal/assets"
	"mygo-pilot/internal/business"
	bizcomponents "mygo-pilot/internal/business/components"
	"mygo-pilot/internal/components"
	"mygo-pilot/internal/icons"
	"mygo-pilot/internal/theme"
	"mygo-pilot/internal/whale"
)

const sessColWidth = 220

// 消息区头部高度（与会话栏表头对齐；pilot ChatHeader 48px）。
const chatHeaderH = 48

// chatPadX 是 DS 对话与输入框两侧的可见边距。原生列表无 CSS scrollbar gutter。
const chatPadX = theme.Space4

// View 画 Chat 页。
func (ch *Chat) View(c *ui.Context) { ch.shellView = false; ch.view(c, false) }

// ViewCompact 在窄主区或并排会话中把会话目录与 Changes 放入弹层，
// 保留相同 Chat 实例、草稿和历史，不把两套固定宽侧栏塞入半个窗口。
func (ch *Chat) ViewCompact(c *ui.Context) { ch.shellView = false; ch.view(c, true) }

// ViewInShell shares the App's single sidebar. Inline panel eligibility comes
// from the shell's actual width budget, never Context.Size (the full window).
func (ch *Chat) ViewInShell(c *ui.Context, inlinePanel bool) {
	ch.shellView, ch.inlinePanel = true, inlinePanel
	ch.view(c, true)
}

func (ch *Chat) PanelOpen() bool { return ch.rightPanel != panelNone }

// RestoreDetails returns from a detail-owned workspace without toggling an
// already-open panel. The host retains the owning Chat and its drafts.
func (ch *Chat) RestoreDetails() {
	ch.rightPanel = panelDetails
	ch.detailRefocus = true
}

func (ch *Chat) ClosePanel() {
	ch.detailBrowser, ch.detailBrowserFocus = nil, ""
	if ch.OnWorkingFolderClosed != nil {
		ch.OnWorkingFolderClosed()
	}
	ch.closeDetailContent()
	ch.botSettingsEpoch++
	ch.detailAboutOpen = false
	ch.shareFeedback = components.CopyFeedback{}
	if ch.OnDetailClosed != nil {
		ch.OnDetailClosed()
	}
	ch.rightPanel, ch.detailEditing, ch.detailMoreOpen, ch.detailRefocus = panelNone, false, false, false
	ch.botSettingsOpen, ch.botModelRefocus, ch.botSettingsReturn = false, false, false
	ch.botCapabilityRefocus = false
	ch.detailResizing = false
	ch.detailDrag.Held = false
	if ch.modelSelector.anchor == "detail" {
		ch.modelSelector.open = false
	}
}

// FocusComposer restores keyboard input after a workspace pane is dismissed.
func (ch *Chat) FocusComposer() { ch.composerRefocus = true }

// SetMessageStyle changes presentation only; sessions, streams and drafts stay
// in place. Unknown persisted values use the default Bubble layout.
func (ch *Chat) SetMessageStyle(style string) { ch.flatMessages = style == "flat" }

func (ch *Chat) view(c *ui.Context, compact bool) {
	width, _ := c.Size()
	ch.compactView = compact || (ch.PanelOpen() && width < theme.WindowWidth)
	ch.pal = theme.PaletteFor(c.Theme())
	t := c.Theme()
	// 帧首快照：计数、Key 与行构建全部读同一份切片。历史回放等
	// 更新经 onMain 派发，可能在帧内重入；不快照会出现 List 计数与
	// Key(i) 之间的索引越界 panic（真实 App 启动竞态，2026-11-09
	// Cua 回归抓到：count=3、Key(2) 时 len 已缩为 2）。
	msgs := ch.messages
	rows, msgFirstRow := ch.buildTranscriptRows(msgs)
	ch.list.Key = func(i int) any {
		row := rows[i]
		if row.chunkIdx == 0 {
			return row.msg.id
		}
		return transcriptChunkKey{msgID: row.msg.id, chunk: row.chunkIdx}
	}
	ch.list.FollowEnd = true
	// 不设 FollowAnimation（即时跟随）：Smooth 滑行在长流式下让每帧
	// 1.2ms→18ms（R-M0.4 实测，见 docs/handoff/R-M0.4-chat-view.md）。
	ch.mdReveal.Unit = markdown.AtOnce
	ch.md.Reveal = &ch.mdReveal
	ch.md.Theme = ch.cachedMarkdownTheme(ch.pal)
	ch.configureMediaLoader()

	ui.Row(c).Fill().Children(func() {
		if !ch.compactView {
			ch.sessionColumn(c)
			ui.Box(c).Width(1).FillHeight().Background(ch.pal.Hairline)
		}
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Fill().Label("chat-main").Children(func() {
			// DS single chats start at the top under a floating title. FollowEnd
			// still follows long/streaming transcripts until the user scrolls away.
			if len(msgs) == 0 {
				ch.welcomeView(c)
			} else {
				ui.Box(c.Key("transcript-stage")).Grow(1).MinHeight(0).FillWidth().Children(func() {
					ui.List(c, &ch.list, len(rows), func(i int) {
						row := rows[i]
						outer := ui.Column(c).FillWidth().AlignItems(ui.Center)
						if i > 0 && row.chunkIdx == 0 {
							outer.Margin(theme.Space3, 0, 0, 0)
						}
						outer.Children(func() {
							ui.Column(c).FillWidth().MaxWidth(theme.ChatContentMaxWidth).MinWidth(0).Children(func() {
								if row.chunkIdx == 0 {
									ch.messageTimeSeparator(c, msgs, row.msgIdx)
								}
								ch.messageRowView(c, row)
							})
						})
					}).Fill().Label("对话消息").Padding(theme.ChatHeaderHeight, chatPadX, theme.Space4, chatPadX).Justify(ui.Start)
					ch.turnRailOverlay(c, msgs, msgFirstRow, width)
					ch.scrollToBottomOverlay(c)
				})
			}
			if ch.history.only {
				ch.historyFooter(c)
			} else {
				if ch.team != nil {
					ch.teamControls(c)
				} else if label, back := ch.scopedParentAction(); back != nil {
					ui.Row(c).FillWidth().Shrink(0).Padding(theme.Space2, theme.Space4).Children(func() {
						if ch.compactAction(c, "session-return-origin", label, label, false).Clicked() {
							back()
						}
					})
				}
				if !ch.isQueuedConversation() {
					ch.queueStatusBanner(c)
					ch.inputRow(c, t)
				}
			}
			ui.Box(c).Absolute().Top(0).Left(0).Right(0).Height(theme.ChatHeaderHeight).
				Material(glass.ScrollEdge{Hard: true, Background: ch.pal.Bg}).Children(func() { ch.headerRow(c) })
		})
		// Changes 侧栏（PP-07；开时在消息列右侧）。
		if !ch.compactView || (ch.shellView && ch.inlinePanel) {
			ch.rightPanelView(c)
		}
	})
	ch.compactPanels(c)
	ch.worktreeModal(c)
	ch.permissionModal(c)
	ch.questionModal(c)
	ch.teamMemoryDialog(c)
	ch.teamResolutionDialog(c)
}

// Conversation and side-answer Markdown share the same live preferences and
// palette, including when a workspace panel is rendered independently.
func (ch *Chat) markdownTheme(pal theme.Palette) *markdown.Theme {
	prefs := ch.DisplayPreferences()
	fontSize := ch.contentFontSize()
	return &markdown.Theme{FontSize: fontSize, Font: prefs.FontFamily, CodeFont: prefs.CodeFontFamily, CodeSize: float32(prefs.CodeFontSize) / fontSize, Text: pal.Text, Muted: pal.Muted,
		Link: pal.AccentInk, BlockSpacing: theme.ChatParagraphGap / theme.FontBody,
		ItemSpacing: theme.ChatParagraphGap / theme.FontBody, ListIndent: theme.Space5 / theme.FontBody}
}

func (ch *Chat) cachedMarkdownTheme(pal theme.Palette) *markdown.Theme {
	prefs := ch.DisplayPreferences()
	if !ch.mdThemeReady || ch.mdThemePal != pal || ch.mdThemePrefs != prefs {
		ch.mdTheme = *ch.markdownTheme(pal)
		ch.mdThemePal = pal
		ch.mdThemePrefs = prefs
		ch.mdThemeReady = true
	}
	return &ch.mdTheme
}

// headerRow uses the same native toolbar in standalone, shell and split views.
func (ch *Chat) headerRow(c *ui.Context) { ch.compactHeader(c) }

// currentTitle 取当前会话标题（表头与 Pilot 旧会话兼容）。
func (ch *Chat) currentTitle() string {
	if ch.team != nil {
		return ch.team.binding.Name
	}
	if ch.pilotOpen != "" {
		for _, ps := range ch.pilotList {
			if ps.id == ch.pilotOpen {
				return orDefault(ps.title, "Pilot 旧会话")
			}
		}
		return "Pilot 旧会话"
	}
	directory := ch.sessions
	if ch.archived {
		directory = ch.archivedSessions
	}
	for _, s := range directory {
		if s.current {
			return orDefault(s.name, orDefault(s.firstMessage, "新会话"))
		}
	}
	if ch.manager != nil {
		for _, s := range ch.manager.directory[ch.projectRoot] {
			if s.id == ch.sessionID {
				return sessionTitle(s)
			}
		}
	}
	for _, msg := range ch.messages {
		if msg.mine {
			return sessionPreview(msg.text)
		}
	}
	return "新会话"
}

// dialog 是 Chat 弹层的统一外观；520/560 等宽度是各表单的内容预算，
// 高度始终给最小窗口留出边距，长正文由调用方放进 Scroll。
func (ch *Chat) dialog(c *ui.Context, key string, open *bool, width float32, body func()) {
	w, h := c.Size()
	topSafe := max(theme.ModalTopInset, c.TitleBar().Height+theme.Space3)
	ui.DialogBase(c.Key(key), open, func(backdrop, panel ui.Element) {
		backdrop.Background(ch.pal.CardShade).Padding(topSafe, theme.Space6, theme.Space6, theme.Space6)
		offset := theme.Space3
		if key == "navigation-search-dialog" {
			offset = -(theme.Space2 + theme.SpaceHalf)
			panel.Label("搜索面板")
		}
		components.DialogEntrance(c, panel, offset)
		panel.Width(min(width, w-2*theme.Space6)).MaxHeight(h-topSafe-theme.Space6).
			Padding(theme.Space5).Gap(theme.Space3).Radius(theme.RadiusWindow).
			Background(ch.pal.Card).Border(theme.PopoverBorderWidth, ch.pal.PopoverEdge).
			Shadow(0, 16, 40, -8, ch.pal.PopoverShadow)
		body()
	})
}

// Keep every field of an unfamiliar preview visible; only reformat the
// sidecar's known, already-redacted string summaries.
func formatPermissionPreview(raw string) string {
	return business.FormatPermissionPreview(raw)
}

func (ch *Chat) permissionModal(c *ui.Context) {
	if ch.perm == nil {
		return
	}
	p := ch.perm
	open := true
	_, height := c.Size()
	ch.dialog(c, "permission-dialog", &open, 560, func() {
		preview := formatPermissionPreview(p.toolInput)
		short := truncateRunes(preview, 240)
		shown := short
		if p.expanded {
			shown = preview
		}
		bizcomponents.Approval(c, bizcomponents.ApprovalProps{
			Model: bizcomponents.ApprovalModel{
				Key:              "perm-approval-card",
				Kind:             bizcomponents.ApprovalKindAuthorization,
				Badge:            "执行授权",
				Title:            "工具执行确认",
				Summary:          "Agent 请求执行以下操作：",
				Details:          []bizcomponents.ApprovalDetailLine{{Label: p.toolName, Value: shown, Mono: true}},
				DetailsMaxHeight: max(float32(120), height-14*theme.Space5),
				DetailsLabel:     "操作详情",
				ConfirmLabel:     "允许",
				RejectLabel:      "阻止",
				CanConfirm:       true,
			},
			Sound:     ch.Sound,
			OnConfirm: func() { ch.resolvePermission(business.PermissionAllow) },
			OnReject:  func() { ch.resolvePermission(business.PermissionDeny) },
		})
		if short != preview {
			label := "展开操作详情"
			if p.expanded {
				label = "收起操作详情"
			}
			ui.Row(c).FillWidth().Justify(ui.Start).Children(func() {
				if textAction(c.Key("expand-preview"), ch.pal, label, label, false, false, false, false).Clicked() {
					p.expanded = !p.expanded
				}
			})
		}
	})
	if !open {
		// 点 backdrop 或 Escape 关闭视作阻止（保守权限门控）。
		ch.resolvePermission(business.PermissionDeny)
	}
}

// ---------------------------------------------------------------------------
// 会话栏
// ---------------------------------------------------------------------------

func (ch *Chat) sessionColumn(c *ui.Context) {
	ch.sessionColumnWidth(c, sessColWidth)
}

func (ch *Chat) sessionColumnWidth(c *ui.Context, width float32) {
	ch.sessionColumnWithList(c, width, &ch.sessList)
}

func (ch *Chat) sessionColumnWithList(c *ui.Context, width float32, list *ui.ListState) {
	// 帧首快照（同 View 的 msgs）：会话列表刷新经 onMain 派发，
	// 防帧内重入越界。
	sessions := ch.sessions
	list.Key = func(i int) any { return sessions[i].id }
	column := ui.Column(c).FillHeight().MinWidth(0)
	if width > 0 {
		column.Width(width)
	} else {
		column.FillWidth()
	}
	column.Children(func() {
		ui.Row(c).Height(theme.ChatHeaderHeight).Shrink(0).FillWidth().PaddingX(theme.Space2).Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "会话").FontSize(theme.FontBody).FontWeight(theme.WeightLabel).TextColor(ch.pal.Text).Grow(1)
			if ch.iconAction(c, "new-session", "新会话", iconChatPlus, false, ch.compacting).Clicked() {
				ch.sessionDrawer = false
				ch.NewSession()
			}
		})
		ui.List(c, list, len(sessions), func(i int) {
			ch.sessionRow(c, sessions[i])
		}).Grow(1).Padding(0, theme.Space2)
		if len(ch.pilotList) > 0 {
			ch.pilotSection(c)
		}
	})
}

// sessionExecutionOptions keeps execution preferences separate from view actions.
func (ch *Chat) sessionExecutionOptions(c *ui.Context) {
	plan := ch.planMode
	// 计划模式行：标签左对齐 + 右侧开关（与 ghostRow 同构，替代
	// 框架默认 Toggle 的居中样子）。
	ui.Row(c).FillWidth().Height(theme.ControlHeightPill).AlignItems(ui.Center).
		PaddingX(theme.Space3).Children(func() {
		ui.Text(c, "计划模式（只读）").FontSize(theme.FontSecondary).
			TextColor(ch.pal.Muted).SingleLine()
		ui.Box(c).Grow(1)
		if ui.Toggle(c, &plan, "").Label("计划模式").Disabled(ch.team != nil).Changed() {
			ch.togglePlan()
		}
	})
	efficiency := ch.efficiencyMode
	ui.Row(c).FillWidth().Height(theme.ControlHeightPill).AlignItems(ui.Center).
		PaddingX(theme.Space3).Children(func() {
		ui.Text(c, "效率模式（新会话）").FontSize(theme.FontSecondary).
			TextColor(ch.pal.Muted).SingleLine()
		ui.Box(c).Grow(1)
		if ui.Toggle(c, &efficiency, "").Label("效率模式").Disabled(ch.team != nil).Changed() {
			ch.ToggleEfficiencyMode()
		}
	})
}

func (ch *Chat) sessionViewOptions(c *ui.Context) {
	if ch.OnToggleSplit != nil {
		ch.ghostRow(c, "toggle-split", "并排会话", icons.Split, func() { ch.sessionDrawer, ch.toolsOpen = false, false; ch.OnToggleSplit() })
	}
	if ch.OnFork != nil && len(ch.messages) > 0 {
		ch.ghostRow(c, "fork-split", "分叉到并排栏", icons.Branch, func() { ch.sessionDrawer, ch.toolsOpen = false, false; ch.OnFork() })
	}
}

// ghostRow 是会话栏的次级动作行：透明底、悬停垫 Hover 层（ColorFade
// 120ms），与主按钮同高（ControlHeightPill），文字 Muted/Secondary；
// 保留默认焦点环（可访问性：FocusRing(false) 须有替代焦点指示）。
func (ch *Chat) ghostRow(c *ui.Context, key, label string, icon *ui.SVG, fn func()) {
	b := ui.ButtonBase(c.Key(key)).FillWidth().Height(theme.ControlHeightPill).
		Radius(theme.RadiusInput).AlignItems(ui.Center).Justify(ui.Start).
		PaddingX(theme.Space3).Gap(theme.Space2).Label(label)
	bg := ui.Transparent
	if b.Pressed() {
		bg = ch.pal.Press
	} else if b.Hovered() {
		bg = ch.pal.Hover
	}
	b.Background(components.ColorFade(c, b, "bg", bg))
	b.Children(func() {
		ui.Icon(c, icon).Size(theme.IconBody, theme.IconBody).Shrink(0).TextColor(ch.pal.Muted)
		ui.Text(c, label).FontSize(theme.FontSecondary).TextColor(ch.pal.Muted).SingleLine()
	})
	if b.Clicked() {
		fn()
	}
}

// pilotSection 是 Pilot 旧会话分区（只读浏览）。
func (ch *Chat) pilotSection(c *ui.Context) {
	ui.Column(c).Padding(0, theme.Space2).Gap(theme.Space1).Children(func() {
		ui.Text(c, "Pilot 旧会话（只读）").FontSize(theme.FontCaption).
			TextColor(ch.pal.Muted).SingleLine() // 分组标签是可读导航信息，用 Muted（Faint 不作可读文字）
		for _, ps := range ch.pilotList {
			row := ui.ButtonBase(c.Key("pilot-"+ps.id)).FillWidth().
				Padding(theme.Space2, theme.Space2).Radius(theme.RadiusCard).
				AlignItems(ui.Start)
			active := ch.pilotOpen == ps.id
			bg := ui.Transparent
			if active {
				bg = ch.pal.Press
			} else if row.Hovered() {
				bg = ch.pal.Hover
			}
			// 选中态直写：AnimateColor 需连续帧推进，点击选中只触发一帧，\t		// 动画会冻结在透明起点（真实 App 像素核验 2026-11-09；悬停
			// 由鼠标移动驱动多帧，保留过渡）。
			if active {
				row.Background(bg)
			} else {
				if row.Pressed() {
					bg = ch.pal.Press
				}
				row.Background(components.ColorFade(c, row, "pilot-bg", bg))
			}
			accent := ch.pal.Text
			if active {
				accent = ch.pal.AccentInk
			}
			title := orDefault(ps.title, "（无标题）")
			row.Children(func() {
				ui.Text(c, title).FontSize(theme.FontBody).
					TextColor(accent).SingleLine().Ellipsis("…").Tooltip(title).MaxWidth(sessColWidth - 24)
			})
			if row.Clicked() {
				ch.openPilotSession(ps.id)
			}
		}
	})
}

// ---------------------------------------------------------------------------
// 消息
// ---------------------------------------------------------------------------

// messageView 画一条完整消息（兼容单行调用点）。
func (ch *Chat) messageView(c *ui.Context, m *message) {
	ch.messageRowView(c, transcriptRow{msg: m, chunkIdx: 0, chunkCnt: 1, chunkText: m.text})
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
		// Single-chat identity lives in the title, as in DS. Keep a zero flex
		// basis so long Markdown is not intrinsically measured each frame.
		col := ui.Column(c).Grow(1).Basis(0).MinWidth(0).MaxWidthPercent(ch.assistantWidthPercent()).AlignItems(ui.Start)
		if isFirst || isLast {
			col.Gap(theme.Space1)
		}
		col.Children(func() {
			if isFirst {
				ch.thinkingBlock(c, m)
				ch.toolsBlock(c, m)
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
						if streamingTail {
							markdown.Stream(c, row.chunkText, &ch.md).FixedLineHeight(ch.contentLineHeight(theme.ChatAssistantLine))
							ch.streamIndicator(c, m)
						} else {
							markdown.View(c, row.chunkText, &ch.md).FixedLineHeight(ch.contentLineHeight(theme.ChatAssistantLine))
							if isLast && m.done {
								ch.assistantMessageActions(c, body, m)
							}
						}
					},
					Sound: ch.Sound,
				})
			})
			if isLast && m.done {
				ch.messageTimestamp(c, m)
			}
		})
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
		ShowThinking: ch.displayPrefs.ShowThinking, HasTools: len(m.tools) > 0,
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
				ui.Row(c).MinWidth(0).MaxWidthPercent(float32(ch.DisplayPreferences().BubbleWidth)).
					Gap(theme.Space1).AlignItems(ui.Center).Label(fmt.Sprintf("message-attachment-%d-%d", m.id, i)).Children(func() {
					if f.preview != nil {
						ui.Image(c, f.preview).Size(theme.DetailAvatarSize, theme.DetailAvatarSize).Shrink(0).Radius(theme.RadiusSmall)
					}
					ui.Row(c).MinWidth(0).Shrink(1).Gap(theme.Space1).AlignItems(ui.Center).Padding(theme.Space1, theme.Space2).
						Radius(theme.RadiusInput).Background(ch.pal.Surface).Children(func() {
						ui.Icon(c, icons.Paperclip).Size(theme.IconSmall, theme.IconSmall).Shrink(0).TextColor(ch.pal.Muted)
						ui.Text(c, f.name).FontSize(theme.FontCaption).TextColor(ch.pal.Muted).SingleLine().Ellipsis("…").Tooltip(f.name).Shrink(1).MinWidth(0)
					})
				})
			})
		}
		// Attachments already carry the user message. Do not draw an empty
		// black pill underneath image/file-only submissions.
		if m.text == "" {
			return
		}
		row := ui.Row(c.Key("user-row")).FillWidth().Gap(theme.Space2).AlignItems(ui.Center).Label(fmt.Sprintf("user-row-%d", m.id))
		row.Children(func() {
			ui.Spacer(c)
			ch.copyMessageAction(c, row, m)
			ch.resendAction(c, row, m)
			// 用户在 Bubble/Flat 两种模式都保持同一黑白气泡语义。
			ui.Box(c).MinWidth(0).MaxWidthPercent(float32(ch.DisplayPreferences().BubbleWidth)).Radius(theme.RadiusBubble).
				Label(fmt.Sprintf("user-body-%d", m.id)).Background(ch.pal.UserBubble).
				Padding(theme.ChatBubblePaddingY, theme.Space3).Children(func() {
				ui.Text(c, m.text).Font(ch.DisplayPreferences().FontFamily).FontSize(ch.contentFontSize()).FontWeight(theme.WeightRegular).FixedLineHeight(ch.contentLineHeight(theme.ChatUserLine)).TextColor(ch.pal.OnUserBubble).Selectable()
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

// thinkingBlock：思考文本折叠（有 thinking 才显示；完成后收起）。
// 接入 Beautiful UI Thinking (ModeReasoning) 业务组件，保留受控展开状态与真实事件内容。
func (ch *Chat) thinkingBlock(c *ui.Context, m *message) {
	if !ch.displayPrefs.ShowThinking || m.thinking == "" {
		return
	}
	open := m.thinkingOpen
	if !m.thinkingOpenSet {
		open = !m.done && m.text == "" && len(m.tools) == 0
	}
	st := bizcomponents.ThinkingStatusDone
	if !m.done && m.text == "" {
		st = bizcomponents.ThinkingStatusRunning
	}
	bizcomponents.Thinking(c, bizcomponents.ThinkingProps{
		Model: bizcomponents.ThinkingModel{
			Key:       fmt.Sprintf("thinking-%d", m.id),
			Mode:      bizcomponents.ThinkingModeReasoning,
			Status:    st,
			Title:     "思考过程",
			Reasoning: m.thinking,
		},
		Expanded: &open,
		Sound:    ch.Sound,
		OnToggle: func(next bool) {
			m.thinkingOpen, m.thinkingOpenSet = next, true
		},
	})
}

const slowToolThreshold = 45 * time.Second

// toolsBlock：工具调用折叠汇总与详情（接入 Beautiful UI Tool Chips 业务组件，
// 融入 EverMe 人话动作标签、耗时显示与长耗时温和提醒）。
func (ch *Chat) toolsBlock(c *ui.Context, m *message) {
	if len(m.tools) == 0 {
		return
	}
	now := ch.now()
	items := make([]bizcomponents.ToolChipsToolItem, 0, len(m.tools))
	hasActiveOrErr := false
	for _, tc := range m.tools {
		st := bizcomponents.ToolChipsStatusSuccess
		slowHint := ""
		dur := tc.duration
		switch tc.state {
		case toolRunning:
			st = bizcomponents.ToolChipsStatusRunning
			hasActiveOrErr = true
			if !tc.startedAt.IsZero() {
				elapsed := now.Sub(tc.startedAt)
				if elapsed >= slowToolThreshold {
					slowHint = "该步骤已运行超过 45 秒，可继续等待或点击停止后重试"
				}
			}
		case toolError:
			st = bizcomponents.ToolChipsStatusFailed
			hasActiveOrErr = true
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
	open := m.toolsExpanded
	if !m.toolsExpandedSet {
		open = hasActiveOrErr || len(m.tools) <= 3
	}
	bizcomponents.ToolChips(c, bizcomponents.ToolChipsProps{
		Model: bizcomponents.ToolChipsModel{
			Key:   fmt.Sprintf("tools-%d", m.id),
			Items: items,
		},
		Expanded:       &open,
		ExpandedItemID: &m.expandedToolID,
		Sound:          ch.Sound,
		OnToggle: func(next bool) {
			m.toolsExpanded, m.toolsExpandedSet = next, true
		},
	})
}

// toolPreview 从输入 JSON 提取一行预览（path/command 等常见字段）。
func toolPreview(tc *toolCall) string {
	return business.ExtractToolPreview(tc.input)
}

// ---------------------------------------------------------------------------
// 输入区
// ---------------------------------------------------------------------------

// inputRow 是 DS 紧凑输入区：默认一行，自动长高；Enter 发送，
// Shift+Enter 换行。发送/停止留在卡内，模型选择移至标题栏；
// 附件在卡内顶部滚动，整区接受拖放。
func (ch *Chat) inputRow(c *ui.Context, t *ui.Theme) {
	readOnly := ch.pilotOpen != ""
	// Shrink(0)：输入区钉在底部，消息列表（Grow 1，独立滚动）让位，
	// 输入框多行增高 / 窗口变矮时也不被压缩。
	wrap := ui.Column(c.Key("composer-wrap")).FillWidth().Padding(0, chatPadX, theme.ChatComposerBottom, chatPadX).Gap(theme.Space1).AlignItems(ui.Center).Shrink(0)
	wrap.Children(func() {
		if readOnly {
			ui.Row(c).Gap(theme.Space2).Padding(theme.Space2, theme.Space3).Radius(theme.RadiusCard).
				Background(ch.pal.Surface).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Grow(1)
				ui.Text(c, "Pilot 旧会话 · 只读浏览").FontSize(theme.FontCaption).TextColor(ch.pal.Muted)
				if textAction(c.Key("readonly-new-session"), ch.pal, "新建会话", "新建会话", false, false, true, false).Clicked() {
					ch.NewSession()
				}
			})
			return
		}

		if ch.SecretPrompts != nil {
			ch.SecretPrompts(c)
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
					Grow(1).Basis(0).MinWidth(0).MarginX(theme.Space2).AutoFocus().Label("消息输入").Lines(1, 12)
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
	if !readOnly && (wrap.OverlayShortcut(ui.Cmd, ui.KeyV) || wrap.OverlayShortcut(ui.Ctrl, ui.KeyV)) {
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
		ReadOnly: ch.pilotOpen != "" || ch.history.only, Deleting: ch.deleting,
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
	if len(ch.pending) == 0 || ch.pilotOpen != "" {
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

// statusDot 输入区左侧的连接状态（紧凑形态）：仅一个 8px 圆点表语义色
// （连接中 Warning / 已连接 Success / 失败 Danger / 初始未连接 Muted，与
// 侧栏 statusButton 的点色一致），不再重复显示状态文字——侧栏底部已有
// 文字状态。点用 ButtonBase 包裹拿 a11y Label（屏幕阅读器可读），保留
// 默认焦点环（FocusRing 不关，规范要求）。连接失败（无 client 且
// connErr 非空）时点旁给「重连」小按钮（RetryConnect，与侧栏的静态
// 文案不同，这里是唯一的显式重连入口）；失败态点本身也可点，Enter/
// 点击同样触发重连，且悬停垫 Hover 层 120ms 过渡示意可点。
// 状态矩阵：default/hover/press（仅失败态）/focus（默认环）已实现。
func (ch *Chat) statusDot(c *ui.Context) {
	ch.mu.RLock()
	connecting, errText := ch.connecting, ch.connErr
	connected := ch.client != nil
	ch.mu.RUnlock()

	failed := errText != ""
	color, label := ch.pal.Muted, "未连接"
	switch {
	case connecting:
		color, label = ch.pal.Warning, "连接中"
	case failed:
		color, label = ch.pal.Danger, "会话错误"
	case connected:
		color, label = ch.pal.Success, "已连接"
	}
	var dot ui.Element
	if failed {
		dot = ui.ButtonBase(c.Key("conn-dot"))
	} else {
		dot = ui.Box(c.Key("conn-dot"))
	}
	dot.Radius(theme.RadiusPill).AlignItems(ui.Center).Label(label).Shrink(0)
	bg := ui.Transparent
	if failed && dot.Pressed() {
		bg = ch.pal.Press
	} else if failed && dot.Hovered() {
		bg = ch.pal.Hover
	}
	dot.Background(components.ColorFade(c, dot, "bg", bg))
	dot.Children(func() {
		ui.Box(c).Size(theme.Space2, theme.Space2).Radius(theme.RadiusPill).Background(color)
	})
	if failed && dot.Clicked() {
		ch.RetryConnect()
	}
	if !failed {
		return
	}
	ui.Text(c, errText).Label("会话错误详情").FontSize(theme.FontCaption).TextColor(ch.pal.Danger).Wrap()
	// 重连小按钮：与重发钮同款紧凑内边距（2/Space2）与 ghost 形态，
	// 悬停垫 Hover 层 120ms 过渡；保留默认焦点环。
	retry := ui.ButtonBase(c.Key("conn-retry")).Padding(theme.SpaceHalf, theme.Space2).
		Radius(theme.RadiusInput).AlignItems(ui.Center).Label("重连")
	rbg := ui.Transparent
	if retry.Pressed() {
		rbg = ch.pal.Press
	} else if retry.Hovered() {
		rbg = ch.pal.Hover
	}
	retry.Background(components.ColorFade(c, retry, "bg", rbg))
	retry.Children(func() {
		ui.Text(c, "重连").FontSize(theme.FontCaption).TextColor(ch.pal.Muted).SingleLine()
	})
	if retry.Clicked() {
		ch.RetryConnect()
	}
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// relTime 是会话列表的相对时间。
func relTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := time.Since(t)
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%d 分钟前", int(d.Minutes())+1)
	case d < 24*time.Hour:
		return fmt.Sprintf("%d 小时前", int(d.Hours())+1)
	default:
		return t.Format("01-02 15:04")
	}
}

// workbenchLabel 工作台头部短标签（末两段路径）。
func workbenchLabel(dir string) string {
	parts := strings.Split(filepath.Clean(dir), string(filepath.Separator))
	if len(parts) >= 2 {
		return "工作台 " + parts[len(parts)-2] + "/" + parts[len(parts)-1]
	}
	return "工作台 " + dir
}

// welcomeGreeting returns Proma-inspired time-of-day greeting copy without
// depending on external assets or network state.
func welcomeGreeting(at time.Time) (period, headline string) {
	h := at.Local().Hour()
	switch {
	case h < 6:
		return "night", "夜深了"
	case h < 12:
		return "morning", "早上好"
	case h < 18:
		return "afternoon", "下午好"
	default:
		return "evening", "晚上好"
	}
}

func (ch *Chat) welcomeView(c *ui.Context) {
	vortexState := assets.VortexIdle
	statusText := "Sable · Ready"
	statusVariant := components.BadgeNeutral
	statusPulse := false
	if _, active := ch.LiveAvatarActivity(); active {
		vortexState = assets.VortexWorking
		statusText = "Sable · Working"
		statusVariant = components.BadgeAccent
		statusPulse = true
	}
	_, greeting := welcomeGreeting(ch.now())
	wsName := ""
	if root := strings.TrimSpace(ch.ProjectRoot()); root != "" {
		wsName = filepath.Base(root)
	}
	ui.Box(c).Grow(1).FillWidth().Center().Padding(theme.ChatHeaderHeight, theme.Space4, theme.Space4, theme.Space4).Label("聊天欢迎区").Children(func() {
		ui.Column(c).AlignItems(ui.Center).Gap(theme.Space3).MaxWidth(520).Children(func() {
			assets.Vortex(c.Key("welcome-vortex"), assets.VortexOptions{
				Size:        theme.VortexHeroSize,
				State:       vortexState,
				Interactive: true,
				Label:       "Sable 旋涡图标",
			})
			ui.Text(c, greeting).FontSize(theme.FontDisplay).FontWeight(theme.WeightMedium).
				TextColor(ch.pal.Text)
			ui.Row(c).Gap(theme.Space2).AlignItems(ui.Center).Wrap().Justify(ui.Center).Children(func() {
				components.StatusTag(c, components.StatusTagOptions{
					Key:     "welcome-status-tag",
					Label:   statusText,
					Variant: statusVariant,
					Pulse:   statusPulse,
				})
				if wsName != "" && wsName != "." && wsName != string(filepath.Separator) {
					components.Badge(c, components.BadgeOptions{
						Text:    wsName,
						Variant: components.BadgeNeutral,
						Pill:    true,
					})
				}
			})
			ui.Row(c.Key("welcome-shortcuts")).Margin(theme.Space2, 0, 0, 0).Gap(theme.Space3).
				AlignItems(ui.Center).Justify(ui.Center).Wrap().Children(func() {
				for _, hint := range []struct{ key, label string }{
					{"⌘N", "新会话"},
					{"⌘B", "侧栏"},
					{"⌘F", "搜索"},
					{"⌘±", "字号"},
				} {
					ui.Row(c).Gap(theme.Space1).AlignItems(ui.Center).Children(func() {
						components.Kbd(c, hint.key)
						ui.Text(c, hint.label).FontSize(theme.FontCaption).TextColor(ch.pal.Muted).SingleLine()
					})
				}
			})
		})
	})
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

func (ch *Chat) turnRailOverlay(c *ui.Context, msgs []*message, msgFirstRow []int, chatWidth float32) {
	if chatWidth < theme.TurnRailMinChatWidth {
		return
	}
	turns := buildTurnRailItems(msgs, msgFirstRow)
	if len(turns) < 2 {
		return
	}
	first, last := ch.list.Visible()
	active := activeTurnIndex(turns, first, last)
	ui.Box(c.Key("turn-rail-anchor")).Absolute().Left(theme.Space1).Top(theme.ChatHeaderHeight + theme.Space3).Children(func() {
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
	if ch.list.AtEnd() {
		return
	}
	ui.Row(c.Key("scroll-bottom-wrap")).Absolute().Bottom(theme.Space2).Left(0).Right(0).Justify(ui.Center).Children(func() {
		btn := ui.ButtonBase(c.Key("scroll-to-bottom")).Height(theme.ScrollToBottomHeight).
			PaddingX(theme.Space3).Gap(theme.Space1).Radius(theme.RadiusPill).
			AlignItems(ui.Center).Justify(ui.Center).Label("回到底部").Tooltip("滚动到最新消息").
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
			ui.Text(c, "回到底部").FontSize(theme.FontCaption).FontWeight(theme.WeightMedium).TextColor(ch.pal.Text).SingleLine()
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
		ui.Row(c.Key("queue-status-banner")).MaxWidth(theme.ComposerMaxWidth).FillWidth().
			Padding(theme.Space1, theme.Space3).Gap(theme.Space2).AlignItems(ui.Center).
			Radius(theme.RadiusControl).Background(ch.pal.AccentTint).
			Border(theme.BorderHairline, ch.pal.AccentBorder).Label("排队状态提示").Children(func() {
			ui.Box(c).Size(theme.PulseDotSize, theme.PulseDotSize).Radius(theme.RadiusPill).Background(ch.pal.Accent).Shrink(0)
			ui.Text(c, "消息队列："+strings.Join(parts, " · ")).FontSize(theme.FontCaption).
				FontWeight(theme.WeightMedium).TextColor(ch.pal.AccentInk).SingleLine().Ellipsis("…")
		})
	})
}
