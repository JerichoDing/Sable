// Chat 页视图：左侧会话栏 + 右侧消息区。
package chat

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/richtext"
	"sable/internal/assets"
	"sable/internal/business"
	bizcomponents "sable/internal/business/components"
	"sable/internal/components"
	"sable/internal/git"
	"sable/internal/icons"
	"sable/internal/theme"
)

const sessColWidth = 220

// 消息区头部高度（与会话栏表头对齐；pilot ChatHeader 48px）。
const chatHeaderH = 48

// chatPadX 是 DS 对话与输入框两侧的可见边距。原生列表无 CSS scrollbar gutter。
const chatPadX = theme.Space4

func (ch *Chat) projectDisplayName(root string) string {
	if ch.ProjectDisplayName != nil {
		return ch.ProjectDisplayName(root)
	}
	return filepath.Base(root)
}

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
	ch.botSettingsOpen, ch.botModelRefocus = false, false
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
func (ch *Chat) SetMessageStyle(style string) { ch.flatMessages = style != "bubble" }

func (ch *Chat) view(c *ui.Context, compact bool) {
	width, _ := c.Size()
	ch.compactView = compact || width <= theme.SettingsNarrowBreakpoint || (ch.PanelOpen() && width < theme.WindowWidth)
	ch.pal = theme.PaletteFor(c.Theme())
	// 帧首快照：计数、Key 与行构建全部读同一份切片。历史回放等
	// 更新经 onMain 派发，可能在帧内重入；不快照会出现 List 计数与
	// Key(i) 之间的索引越界 panic（真实 App 启动竞态，2026-11-09
	// Cua 回归抓到：count=3、Key(2) 时 len 已缩为 2）。
	msgs := ch.messages
	if ch.messageLink.owner != "" && ch.messageLink.owner != ch.topicOwner() {
		ch.messageLink = messageLinkState{}
	}
	rows, msgFirstRow := ch.buildTranscriptRows(msgs)
	linkedRow := -1
	if ch.messageLink.selected != "" {
		for i, msg := range msgs {
			if msg.entryID == ch.messageLink.selected {
				linkedRow = msgFirstRow[i]
				if ch.messageLink.scroll {
					if linkedRow >= 0 {
						ch.list.ScrollTo(linkedRow, ui.Start)
					}
					ch.messageLink.scroll = false
				}
				break
			}
		}
	}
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
		// The shell reuses this pane for different Chats. Scope native editor,
		// selection, undo and one-shot focus state to the owning conversation.
		main := ui.Column(c.Key(ch)).Grow(1).Basis(0).MinWidth(0).Fill().Label("chat-main")
		main.Children(func() {
			if ch.find.open && ch.find.owner != ch.currentSessionID() {
				ch.find = transcriptFind{}
			}
			if ch.find.open {
				ch.findBar(c, rows)
			} else {
				ch.headerRow(c, main.Bounds().W)
			}
			// Keep the heading outside the scroll viewport: a jump to the start of
			// a virtual row must never put its first line underneath the toolbar.
			ordinaryWelcome := ch.welcomeComposer()
			if ordinaryWelcome {
				ui.Spacer(c).Grow(1.6)
				ui.Scroll(c.Key("welcome-scroll")).Scrollbars(false).FillWidth().MinHeight(0).Shrink(1).Children(func() {
					ch.welcomeView(c)
				})
			} else if len(msgs) == 0 {
				ch.welcomeView(c)
			} else {
				ch.transcriptView(c, main.Bounds().W, msgs, rows, msgFirstRow, linkedRow)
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
					ch.inputRow(c)
					if ordinaryWelcome && len(ch.pending) == 0 {
						ch.welcomeSuggestions(c)
					}
					if ordinaryWelcome {
						ui.Spacer(c)
					}
				}
			}
		})
		// Changes 侧栏（PP-07；开时在消息列右侧）。
		if !ch.compactView || (ch.shellView && ch.inlinePanel) {
			ch.rightPanelView(c)
		}
	})
	ch.compactPanels(c)
	ch.attachmentPreviewDialog(c)
	ch.workspaceContextDialog(c)
	ch.worktreeModal(c)
	ch.permissionModal(c)
	ch.questionModal(c)
	ch.retryConfirmation(c)
	ch.teamMemoryDialog(c)
	ch.teamResolutionDialog(c)
	ch.topicDialogs(c)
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
func (ch *Chat) headerRow(c *ui.Context, width float32) { ch.compactHeader(c, width) }

// currentTitle 取当前会话标题。
func (ch *Chat) currentTitle() string {
	if ch.team != nil {
		if ch.team.binding.ProjectConversation {
			if ch.manualSessionName != "" {
				return ch.manualSessionName
			}
			if ch.team.binding.ProjectTitle != "" {
				return ch.team.binding.ProjectTitle
			}
			if title := ch.firstPromptTitle(); title != "" {
				return title
			}
		}
		return ch.team.binding.Name
	}
	directory := ch.sessions
	if ch.archived {
		directory = ch.archivedSessions
	}
	for _, s := range directory {
		if s.current {
			if title := orDefault(s.name, s.firstMessage); title != "" {
				return title
			}
			break
		}
	}
	if ch.manager != nil {
		for _, s := range ch.manager.directory[ch.projectRoot] {
			if s.id == ch.sessionID {
				if title := orDefault(s.name, s.firstMessage); title != "" {
					return title
				}
				break
			}
		}
	}
	return orDefault(ch.firstPromptTitle(), "新会话")
}

func (ch *Chat) firstPromptTitle() string {
	for _, msg := range ch.messages {
		if msg.mine {
			if title := sessionPreview(msg.text); title != "" {
				return title
			}
			if len(msg.files) > 0 {
				name := orDefault(msg.files[0].name, "附件")
				if len(msg.files) > 1 {
					return fmt.Sprintf("%s 等 %d 个附件", name, len(msg.files))
				}
				return name
			}
		}
	}
	return ""
}

func (ch *Chat) CurrentTitle() string { return ch.currentTitle() }

// dialog 是 Chat 弹层的统一外观；520/560 等宽度是各表单的内容预算，
// 高度始终给最小窗口留出边距，长正文由调用方放进 Scroll。
func (ch *Chat) dialog(c *ui.Context, key string, open *bool, width float32, body func(), actions ...components.ModalActionsOptions) {
	w, h := c.Size()
	topSafe := max(theme.ModalTopInset, c.TitleBar().Height+theme.Space3)
	ui.DialogBase(c.Key(key), open, func(backdrop, panel ui.Element) {
		backdrop.Background(ch.pal.CardShade).Padding(topSafe, theme.Space6, theme.Space6, theme.Space6)
		if key == "navigation-search-dialog" {
			panel.Label("搜索面板")
		}

		panel.Width(min(width, w-2*theme.Space6)).MaxHeight(h-topSafe-theme.Space6).
			Padding(theme.Space5).Gap(theme.Space3).Radius(theme.RadiusWindow).
			Background(ch.pal.Card).Border(theme.PopoverBorderWidth, ch.pal.PopoverEdge).
			Shadow(0, 16, 40, -8, ch.pal.PopoverShadow)
		ui.Row(c).Absolute().Top(theme.Space2).Right(theme.Space2).Children(func() {
			opts := components.ModalActionsOptions{}
			if len(actions) > 0 {
				opts = actions[0]
			}
			opts.OnClose, opts.Sound = func() { *open = false }, ch.Sound
			components.ModalActions(c, opts)
		})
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
	dot.Radius(theme.RadiusControl).AlignItems(ui.Center).Label(label).Shrink(0)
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

func (ch *Chat) welcomeView(c *ui.Context) {
	if ch.history.only || ch.team != nil {
		ch.scopedWelcome(c)
		return
	}
	root := ch.ActiveSessionGroup()
	ui.Box(c).FillWidth().Center().Padding(0, chatPadX, theme.Space3, chatPadX).Label("聊天欢迎区").Children(func() {
		header := ui.Row(c.Key("welcome-header")).FillWidth().MaxWidth(theme.ChatContentMaxWidth).AlignItems(ui.Center).Gap(theme.Space2)
		header.Children(func() {
			assets.Vortex(c.Key("welcome-vortex"), assets.VortexOptions{Size: theme.VortexHeroSize, Label: "Sable 旋涡图标"})
			ui.Text(c, "Sable").FontSize(theme.FontHeading).FontWeight(theme.WeightBold).TextColor(ch.pal.Text).SingleLine().Grow(1).MinWidth(0)
			if ch.DraftProjectSelector != nil {
				ch.DraftProjectSelector(c)
			} else if root != "" {
				ui.Text(c, ch.projectDisplayName(root)).FontSize(theme.FontSecondary).TextColor(ch.pal.Muted).SingleLine().Ellipsis("…").MinWidth(0)
			}
			// Cache the Git read for this draft and invalidate it when the project changes.
			type branchInfo struct{ root, name string }
			branch := ui.Local(header, "branch", func() branchInfo { return branchInfo{} })
			if branch.root != root {
				branch.root, branch.name = root, ""
				if root != "" {
					ch.launchUIWork(func() {
						name, err := git.Branch(root)
						ch.onMain(func() {
							if err == nil && branch.root == root {
								branch.name = name
							}
						})
					})
				}
			}
			if branch.name != "" {
				ui.Row(c).Height(theme.ComposerActionSize).MinWidth(0).MaxWidth(theme.ComposerModelLabelMax).PaddingX(theme.Space3).Gap(theme.Space1).
					Radius(theme.RadiusPill).Border(theme.BorderHairline, ch.pal.LineSoft).Background(ch.pal.Card).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, icons.Branch).Size(theme.IconSmall, theme.IconSmall).TextColor(ch.pal.Muted)
					ui.Text(c, branch.name).Label("当前分支 " + branch.name).Tooltip(branch.name).SingleLine().Ellipsis("…").MinWidth(0).FontSize(theme.FontSecondary).TextColor(ch.pal.Text)
				})
			}
		})
	})
}

func (ch *Chat) welcomeSuggestions(c *ui.Context) {
	ui.Column(c.Key("welcome-suggestions")).FillWidth().PaddingX(chatPadX).AlignItems(ui.Center).MinHeight(0).Shrink(1).Children(func() {
		ui.Scroll(c).Scrollbars(false).FillWidth().MaxWidth(theme.ChatContentMaxWidth).MinHeight(0).AlignItems(ui.Start).Children(func() {
			for _, item := range []struct {
				title string
				icon  *ui.SVG
			}{
				{"概览项目结构", icons.Folder}, {"解释一段代码", icons.Code},
				{"整理待办事项", icons.TaskList}, {"检查最近改动", icons.Branch},
			} {
				row := ui.ButtonBase(c.Key(item.title)).Label(item.title).Height(theme.ControlHeightSearch).Shrink(0).
					PaddingX(theme.Space3).Gap(theme.Space2).Radius(theme.RadiusInput).AlignItems(ui.Center)
				ink := ch.pal.Muted
				if row.Hovered() || row.FocusVisible() {
					row.Background(ch.pal.Hover)
					ink = ch.pal.Text
				}
				row.Children(func() {
					ui.Icon(c, item.icon).Size(theme.IconSmall, theme.IconSmall).TextColor(ink)
					ui.Text(c, item.title).FontSize(theme.FontSecondary).TextColor(ink).SingleLine()
				})
				if row.Clicked() {
					doc := ch.draftDocument()
					value := doc.Text()
					line := item.title
					if value.Len() > 0 {
						line = "\n" + line
					}
					value = value.Append(line, richtext.Attributes{})
					doc.SetText(value)
					doc.SetSelection(value.Len(), value.Len())
					ch.draftDocument()
					ch.FocusComposer()
				}
			}
		})
	})
}
