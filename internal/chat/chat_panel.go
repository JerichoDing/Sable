package chat

import (
	"net/url"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/theme"
	"sable/internal/whale"
)

// One discriminant owns the right surface, so details and Changes cannot
// accidentally stack. Opening another surface preserves the session itself.
type chatPanel uint8

const (
	panelNone chatPanel = iota
	panelDetails
	panelChanges
)

func (ch *Chat) togglePanel(panel chatPanel) {
	ch.detailBrowser = nil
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
	if ch.rightPanel == panel {
		ch.rightPanel = panelNone
	} else {
		ch.rightPanel = panel
	}
	ch.sessionDrawer, ch.toolsOpen = false, false
	ch.detailEditing, ch.detailMoreOpen, ch.detailRefocus = false, false, false
	ch.botSettingsOpen, ch.botModelRefocus, ch.botSettingsReturn = false, false, false
	ch.botCapabilityRefocus = false
	ch.detailResizing = false
	ch.detailDrag.Held = false
	if ch.modelSelector.anchor == "detail" {
		ch.modelSelector.open = false
	}
}

// State matrix: default=Card (--shadow-btn); hover=Hover; press/selected=Press;
// focus=native ring; no disabled state (even an empty session has details).
func (ch *Chat) titleCapsule(c *ui.Context) {
	borderCol := ch.pal.LineStrong
	if ch.pal.Dark {
		borderCol = ch.pal.Hairline
	}
	b := ui.ButtonBase(c.Key("chat-title")).Height(theme.ChatTitleHeight).MaxWidthPercent(100).Shrink(1).MinWidth(0).
		Radius(theme.RadiusPill).Padding(0, theme.ChatTitlePaddingRight, 0, theme.ChatGlassPadding).Gap(theme.Space2).AlignItems(ui.Center).
		Label("会话详情").Tooltip(ch.currentTitle()).Checked(ch.rightPanel == panelDetails).Expanded(ch.rightPanel == panelDetails).
		Border(theme.ChatGlassBorder, borderCol).Shadow(0, 1, 2, 0, ch.pal.ShadowFar)
	bg := ch.pal.Card
	if b.Hovered() {
		bg = ch.pal.Hover
	}
	if b.Pressed() || ch.rightPanel == panelDetails {
		bg = ch.pal.Press
	}
	b.Background(components.ColorFade(c, b, "bg", bg)).Children(func() {
		ch.avatarView(c.Key("title-whale"), whale.Options{Size: theme.ChatTitleAvatarSize, State: ch.whaleState(), Live: true, Pet: true, Label: "会话角色"})
		ui.Text(c, ch.currentTitle()).FontSize(theme.FontBody).FontWeight(theme.WeightMedium).
			TextColor(ch.pal.Text).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
		if b.Hovered() || b.Focused() || ch.rightPanel == panelDetails {
			arrow := ui.Icon(c, iconChatArrow).Size(theme.IconSmall, theme.IconSmall).Shrink(0).TextColor(ch.pal.Muted)
			angle := float32(0)
			if ch.rightPanel == panelDetails {
				angle = 180
			}
			arrow.Rotate(components.Rotation(c, arrow, "title-arrow", angle))
		}
	})
	if !c.Preferences().ReduceMotion {
		pose := ui.Pose{}
		if b.Pressed() {
			pose.Scale = theme.PressScalePill
		}
		b.AnimatePose(pose, ui.Snappy)
	}
	if b.Clicked() {
		ch.togglePanel(panelDetails)
	}
}

// Detail controls use the same native focus/hover/press contract as the chat
// header. Settings are a subview of this Chat, never shared with another session.
func (ch *Chat) rightPanelView(c *ui.Context) {
	if ch.rightPanel == panelChanges {
		ch.changesPanel(c)
		return
	}
	if ch.rightPanel != panelDetails {
		return
	}
	browser := ch.detailBrowser != nil
	embedded := ch.detailContent != nil || browser
	root := ui.Column(c).Width(ch.PanelWidth()).MaxWidthPercent(100).Shrink(0).FillHeight().Label("session-details-panel").
		Background(ch.pal.Bg).BorderWidth(0, 0, 0, theme.ChatGlassBorder).BorderColor(ch.pal.Hairline).Children(func() {
		if !ch.compactView || (ch.shellView && ch.inlinePanel) {
			ch.detailResize(c)
		}
		if embedded {
			ui.Row(c).FillWidth().Height(theme.DetailToolbarHeight).Shrink(0).Padding(theme.Space3).Justify(ui.End).Children(func() {
				if browser {
					ui.Text(c, ch.currentTitle()+" · 浏览器").Label("浏览器所属会话").FontSize(theme.FontSecondary).TextColor(ch.pal.Text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").Tooltip(ch.currentTitle())
				}
				if ch.detailAction(c, "close-details", "关闭详情", iconChatClose, false, false).Clicked() {
					ch.ClosePanel()
				}
			})
			body := ch.detailContent
			if browser {
				ch.botDetailTabs(c)
				body = ch.detailBrowser
			}
			if body != nil {
				ui.Box(c.Key("detail-content")).FillWidth().Grow(1).MinHeight(0).Children(func() { body(c) })
			}
			return
		}
		if ch.botSettingsOpen {
			ch.botSettingsEditor(c)
			return
		}
		if ch.detailEditing {
			ch.detailEditor(c)
			return
		}
		ui.Row(c).FillWidth().Height(theme.DetailToolbarHeight).Shrink(0).
			Padding(theme.Space3, theme.DetailToolbarRight, theme.MenuPadding, theme.Space3).Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "会话详情").FontSize(theme.FontBody).FontWeight(theme.WeightLabel).TextColor(ch.pal.Text).Grow(1).MinWidth(0).SingleLine()
			if ch.OnBotDetails != nil {
				edit := ch.detailAction(c, "bot-config", "编辑 Bot 配置", icons.Gear, false, false)
				if ch.detailRefocus && !ch.botModelRefocus {
					edit.Focus()
					ch.detailRefocus = false
				}
				if edit.Clicked() {
					ch.OnBotDetails()
				}
			}
			if ch.CharacterSettings != nil && ch.BotSettings == nil {
				edit := ch.detailAction(c, "detail-edit", "编辑角色", icons.Gear, false, false)
				if ch.detailRefocus {
					edit.Focus()
					ch.detailRefocus = false
				}
				if edit.Clicked() {
					ch.detailEditing = true
					ch.detailMoreOpen = false
				}
			}
			more := ch.detailAction(c, "detail-more", "会话更多操作", icons.Dots, ch.detailMoreOpen, false).Role(ui.RolePopUpButton).Expanded(ch.detailMoreOpen)
			if ch.TakeDetailFocus("detail-more") {
				more.Focus()
			}
			if more.Clicked() {
				ch.detailMoreOpen = !ch.detailMoreOpen
			}
			ch.detailMenu(c, more)
			shareLabel, shareTip, shareIcon := "分享对话", "把对话复制为 Markdown", icons.Share
			copied := ch.shareFeedback.ActiveIn(c) && len(ch.messages) > 0
			if copied {
				shareLabel, shareTip, shareIcon = "已复制对话", "已复制对话", icons.Check
			}
			if ch.detailAction(c, "share-conversation", shareLabel, shareIcon, false, len(ch.messages) == 0, copied).Tooltip(shareTip).Clicked() {
				c.Services().WriteClipboard(ch.conversationMarkdown())
				ch.shareFeedback.Mark(c)
			}
			if ch.detailAction(c, "close-details", "关闭详情", iconChatClose, false, false).Clicked() {
				ch.ClosePanel()
			}
		})
		hero := ui.Row(c.Key("detail-hero")).FillWidth().Padding(theme.Space3, theme.Space4, 0, theme.Space4).Gap(theme.Space3).AlignItems(ui.Center)
		ch.detailReturnMotion(hero)
		hero.Children(func() {
			ch.avatarView(c.Key("detail-whale"), whale.Options{Size: theme.BotAvatarSize, State: ch.whaleState(), Live: true, Gaze: true, Pokeable: true, Label: "逗逗角色"})
			ui.Column(c).Grow(1).MinWidth(0).Gap(theme.Space1).Children(func() {
				if ch.team != nil && !ch.isGroupConversation() && ch.BotDetailName != nil {
					ch.BotDetailName(c.Key("detail-bot-name"), ch.currentTitle())
				} else {
					ui.Text(c, ch.currentTitle()).FontSize(theme.FontBody).FontWeight(theme.WeightMedium).
						TextColor(ch.pal.Text).SingleLine().Ellipsis("…").FillWidth().Tooltip(ch.currentTitle()).Label("detail-session-title")
				}
				purpose := map[string]string{"coding": "编程", "research": "研究", "writing": "写作", "planning": "规划"}[ch.RolePurpose()]
				if purpose == "" {
					purpose = "通用"
				}
				if ch.team != nil {
					purpose = "成员 Bot"
					if ch.team.binding.Role == "main" {
						purpose = "Main · 团队管理"
					}
				}
				if ch.team != nil && !ch.isGroupConversation() && ch.team.binding.RoleTitle != "" {
					purpose += " · " + ch.team.binding.RoleTitle
				}
				ui.Text(c, purpose).FillWidth().SingleLine().Ellipsis("…").Tooltip(purpose).FontSize(theme.FontCaption).FixedLineHeight(theme.ChatTimestampLineHeight).TextColor(ch.pal.Muted)
			})
		})
		if ch.team != nil && !ch.isGroupConversation() && ch.OnOpenWorkspacePanel != nil {
			ch.botDetailTabs(c)
		}
		body := ui.Scroll(c.Key("session-details")).TrackScroll(&ch.detailScroll).Grow(1).MinHeight(0).FillWidth().Padding(theme.Space5, theme.Space4, theme.Space4, theme.Space4).Gap(theme.Space4)
		ch.detailReturnMotion(body)
		body.Children(func() {
			ch.detailSection(c, "模型", func() {
				if ch.team != nil && ch.BotModelPicker != nil {
					model := ch.BotModelPicker(c.Key("detail-bot-model"), ch.model)
					if ch.detailRefocus && ch.botModelRefocus {
						model.Focus()
						ch.detailRefocus, ch.botModelRefocus = false, false
					}
					if ch.sessionModel != "" && ch.sessionModel != ch.model {
						ui.Text(c, "当前会话使用："+shortModel(ch.sessionModel)).FontSize(theme.FontCaption).TextColor(ch.pal.Muted).Wrap()
					}
				} else {
					ch.modelPickerView(c.Key("detail-model"), true)
					if !ch.history.only && ch.sessionModel != "" && ch.model != "" && ch.sessionModel != ch.model {
						ui.Text(c, "新会话使用："+ch.modelDisplayName()).FontSize(theme.FontCaption).TextColor(ch.pal.Muted).Wrap()
					}
				}
			})
			if ch.team != nil && !ch.isGroupConversation() && ch.team.binding.AutomationTask == "" {
				ch.detailSection(c, "权限", func() {
					ui.Text(c, "文件写入、命令和 MCP 调用需要逐次确认。").
						FontSize(theme.FontSecondary).TextColor(ch.pal.Muted).Wrap()
					ui.Text(c, "浏览器页面脚本和删除计划也需要确认；文件访问受授权目录限制。").
						FontSize(theme.FontCaption).TextColor(ch.pal.Muted).Wrap()
				})
				if ch.OnBotCapabilities != nil {
					ch.detailSection(c, "能力", func() {
						link := ch.detailLink(c, "detail-capabilities", "管理 Bot 能力", "管理能力")
						if ch.botCapabilityRefocus {
							link.Focus().ScrollIntoView()
							ch.botCapabilityRefocus = false
						}
						if link.Clicked() {
							ch.OnBotCapabilities()
						}
					})
				}
			}
			if ch.team == nil || ch.IsProjectConversation() {
				ch.detailSection(c, "所属项目", func() {
					group := ch.ActiveSessionGroup()
					if group == "" {
						ui.Text(c, "独立对话").Label("会话所属项目").FontSize(theme.FontSecondary).TextColor(ch.pal.Text).Wrap()
						return
					}
					if ch.OnProjectOpen != nil {
						if ch.detailLink(c, "detail-project", "打开所属项目", group).Clicked() {
							ch.OnProjectOpen(group)
						}
					} else {
						ui.Text(c, group).Label("会话所属项目").FontSize(theme.FontSecondary).TextColor(ch.pal.Text).FillWidth().Wrap()
					}
				})
			}
			ch.detailSection(c, "工作文件夹", func() {
				root := ch.ProjectRoot()
				b := ui.ButtonBase(c.Key("detail-folder")).Label("打开会话工作文件夹").Tooltip(root).FillWidth().MinHeight(theme.DetailModelHeight).
					Padding(theme.Space2, theme.Space3).Radius(theme.RadiusInput).Border(theme.BorderHairline, ch.pal.Hairline).Disabled(root == "")
				bg := ch.pal.Card
				if b.Hovered() {
					bg = ch.pal.Hover
				}
				if b.Pressed() {
					bg = ch.pal.Press
				}
				b.Background(components.ColorFade(c, b, "bg", bg))
				if !c.Preferences().ReduceMotion {
					pose := ui.Pose{}
					if root != "" && b.Pressed() {
						pose.Scale = theme.PressScalePill
					}
					b.AnimatePose(pose, ui.Snappy)
				}
				b.Children(func() {
					ui.Text(c, orDefault(root, "尚未选择项目")).FontSize(theme.FontSecondary).TextColor(ch.pal.Text).Wrap().MinWidth(0).Grow(1)
				})
				if ch.WorkingFolder != nil {
					ch.WorkingFolder(c, b)
				} else if b.Clicked() {
					path := filepath.ToSlash(root)
					if !strings.HasPrefix(path, "/") {
						path = "/" + path
					}
					c.Services().OpenURL((&url.URL{Scheme: "file", Path: path}).String())
				}
			})
			ch.detailSection(c, "本次会话", func() {
				if ch.detailLink(c, "detail-changes", "查看工作目录变更", "文件变更").Clicked() {
					ch.toggleChanges()
					ch.changes.fromDetails = true
				}
				if ch.CanUsage() && ch.detailLink(c, "detail-usage", "查看 Bot 会话用量", "运行与用量记录").Clicked() {
					ch.openDetailUsage()
				}
			})
			if ch.currentSessionID() != "" {
				ch.detailSection(c, "会话话题", func() {
					if ch.detailLink(c, "detail-topics", "查看会话话题", "话题").Clicked() {
						ch.openTopics(false)
						ch.topicUI.detailOrigin = true
					}
				})
			}
			if ch.OnOpenWorkspacePanel != nil {
				ch.detailSection(c, "快捷入口", func() {
					ui.Row(c).FillWidth().Gap(theme.Space2).Children(func() {
						if ch.detailQuickLink(c, "detail-files", "打开会话文件", "文件", icons.Folder).Clicked() {
							ch.OnOpenWorkspacePanel("detail-files")
						}
						if ch.detailQuickLink(c, "detail-terminal", "打开会话终端", "终端", icons.Terminal).Clicked() {
							ch.OnOpenWorkspacePanel("detail-terminal")
						}
					})
					ui.Row(c).FillWidth().Gap(theme.Space2).Children(func() {
						if !ch.isGroupConversation() && ch.detailQuickLink(c, "detail-quick-browser", "打开会话快捷浏览器", "浏览器", icons.Globe).Clicked() {
							ch.detailBrowserFocus = "detail-quick-browser"
							ch.OnOpenWorkspacePanel("detail-browser")
						}
						if ch.CanBotMemory() && ch.detailQuickLink(c, "detail-memory", "管理 Bot 的记忆", "记忆", icons.Memory).Clicked() {
							ch.OpenBotMemory()
						}
						if ch.isGroupConversation() || !ch.CanBotMemory() {
							ui.Spacer(c).Grow(1).Basis(0)
						}
					})
				})
			}
			if ch.team != nil && !ch.isGroupConversation() {
				ch.detailBotAbout(c)
				if ch.CanBotMemory() && ch.OnOpenWorkspacePanel == nil {
					ch.detailSection(c, "记忆", func() {
						if ch.detailLink(c, "detail-memory", "管理 Bot 的记忆", "管理记忆").Clicked() {
							ch.OpenBotMemory()
						}
					})
				}
			}
			if ch.team != nil {
				ch.detailSection(c, "运行上下文", func() {
					binding := ch.team.binding
					source := "Bot 私聊"
					switch {
					case binding.AutomationTask != "":
						source = "定时任务 · " + binding.AutomationTask
					case ch.isGroupConversation():
						source = "群聊 · " + binding.GroupName
					}
					ui.Text(c, source+" · "+ch.teamRunStatus()).FillWidth().Wrap().FontSize(theme.FontSecondary).TextColor(ch.pal.Text)
				})
				if ch.CanBotAutomations() {
					ch.detailSection(c, "定时任务", func() {
						if ch.detailLink(c, "detail-automation", "管理 Bot 定时任务", "管理定时任务").Clicked() {
							ch.OpenBotAutomations()
						}
					})
				}
			}
		})
	})
	// The nested popovers own Escape in the overview. Only the editor needs
	// a local back action; handling it again here would also close its parent.
	if browser && root.FocusWithin() && root.OverlayShortcut(0, ui.KeyEscape) {
		ch.BackFromDetailBrowser()
	} else if !embedded && ch.botSettingsOpen && root.OverlayShortcut(0, ui.KeyEscape) {
		ch.BackFromBotSettings()
	} else if !embedded && ch.detailEditing && root.OverlayShortcut(0, ui.KeyEscape) {
		ch.detailEditing = false
		ch.detailRefocus = true
	}
}

// BotDetailsVisible lets an asynchronous model lookup avoid opening a stale
// popup after the user has moved away from this conversation's details.
func (ch *Chat) BotDetailsVisible() bool {
	return ch.rightPanel == panelDetails && ch.detailContent == nil && ch.detailBrowser == nil && !ch.botSettingsOpen && !ch.detailEditing
}

func (ch *Chat) OpenDetailBrowser(body func(*ui.Context)) {
	ch.rightPanel = panelDetails
	ch.detailBrowser = body
	ch.detailBrowserRefocus = true
	if ch.detailBrowserFocus == "" {
		ch.detailBrowserFocus = "detail-browser"
	}
	if ch.OnWorkingFolderClosed != nil {
		ch.OnWorkingFolderClosed()
	}
}

func (ch *Chat) DetailBrowserVisible() bool {
	return ch.rightPanel == panelDetails && ch.detailBrowser != nil
}

func (ch *Chat) BackFromDetailBrowser() {
	ch.detailBrowser = nil
	ch.RefocusDetailEntry(ch.detailBrowserFocus)
	ch.detailBrowserFocus = ""
}

// Detail subpages keep this Chat's configuration draft, split layout and
// overview mounted in their owners. The host supplies local Back/Escape.
func (ch *Chat) SetDetailContent(body func(*ui.Context), closed func()) {
	ch.rightPanel = panelDetails
	ch.detailContent, ch.detailContentClosed = body, closed
}

func (ch *Chat) ClearDetailContent() {
	ch.detailContent, ch.detailContentClosed = nil, nil
}

func (ch *Chat) RefocusDetailEntry(key string) { ch.detailLinkFocus = key }
func (ch *Chat) TakeDetailFocus(key string) bool {
	if ch.detailLinkFocus != key {
		return false
	}
	ch.detailLinkFocus = ""
	return true
}

func (ch *Chat) closeDetailContent() {
	closed := ch.detailContentClosed
	ch.ClearDetailContent()
	if closed != nil {
		closed()
	}
}

// OpenBotSettings keeps the owning conversation and its panel in place.
func (ch *Chat) OpenBotSettings() {
	if ch.BotSettings == nil {
		return
	}
	ch.botSettingsEpoch++
	ch.rightPanel, ch.botSettingsOpen = panelDetails, true
	ch.botModelRefocus, ch.botSettingsReturn = false, false
	ch.detailEditing, ch.detailMoreOpen = false, false
}

// When an existing draft needs attention, the model entry opens the editor
// without implicitly committing unrelated changes.
func (ch *Chat) OpenBotSettingsFromModel() {
	ch.OpenBotSettings()
	ch.botModelRefocus = true
}

// BackFromBotSettings retains the host-owned draft until Save or Cancel.
func (ch *Chat) BackFromBotSettings() {
	ch.botSettingsEpoch++
	ch.botSettingsOpen, ch.botSettingsReturn = false, true
	ch.detailRefocus = true
}

// BotSettingsEpoch identifies one visit to the editor for asynchronous saves.
func (ch *Chat) BotSettingsEpoch() uint64 { return ch.botSettingsEpoch }

// Restore focus only if the overview is still the one that opened the page.
func (ch *Chat) RefocusBotCapabilities() {
	if ch.BotDetailsVisible() {
		ch.botCapabilityRefocus = true
	}
}

// The overview returns from the left, while the editor exits to the right.
// These keyed paint transitions retain layout, focus and scroll ownership.
func (ch *Chat) detailReturnMotion(el ui.Element) {
	if ch.botSettingsReturn {
		el.Transition(ui.ElementTransition{Position: true, Animation: &ui.Snappy, Enter: &ui.Motion{X: -theme.Space4}})
	}
}

func (ch *Chat) botSettingsEditor(c *ui.Context) {
	ui.Row(c).FillWidth().Height(theme.DetailToolbarHeight).Shrink(0).Padding(theme.MenuPadding, theme.Space3).Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
		if components.AutoFocusOnce(ch.detailAction(c, "bot-settings-back", "返回 Bot 详情", icons.ChevronLeft, false, false)).Clicked() {
			ch.BackFromBotSettings()
		}
		ui.Text(c, "设置").FontSize(theme.FontBody).FontWeight(theme.WeightMedium).TextColor(ch.pal.Text).Grow(1)
		if ch.detailAction(c, "bot-settings-close", "关闭详情", icons.Close, false, false).Clicked() {
			ch.ClosePanel()
		}
	})
	// Match the reference's inward page movement. Transition is paint-only;
	// MyGo snaps translation to its target for the system Reduce Motion setting.
	ui.Scroll(c.Key("bot-settings-scroll")).Label("Bot 会话配置").Grow(1).MinHeight(0).FillWidth().Padding(theme.Space4).
		Transition(ui.ElementTransition{Position: true, Animation: &ui.Snappy, Enter: &ui.Motion{X: theme.Space4}, Exit: &ui.Motion{X: theme.Space4}}).Children(func() {
		if ch.BotSettings != nil {
			ch.BotSettings(c.Key("bot-settings"))
		}
	})
	if ch.BotSettingsFooter != nil {
		ui.Column(c.Key("bot-settings-footer")).Label("Bot 配置操作").FillWidth().Shrink(0).
			Padding(theme.Space3, theme.Space4).Gap(theme.Space2).Background(ch.pal.Bg).
			BorderWidth(theme.BorderHairline, 0, 0, 0).BorderColor(ch.pal.Hairline).Children(func() {
			ch.BotSettingsFooter(c.Key("bot-settings-actions"))
		})
	}
}

// The Bot overview exposes the same Details/Browser switch as the reference.
// The workspace owns browser tabs, preserving their scope and the return path.
// Tabs: selected, hover, press and keyboard focus; browser is always available
// while the host supplies its workspace callback.
func (ch *Chat) botDetailTabs(c *ui.Context) {
	top, inset, bottom := theme.Space4, theme.Space4, float32(0)
	if ch.detailBrowser != nil {
		top, inset, bottom = 0, theme.Space3, theme.Space2
	}
	ui.Box(c.Key("bot-detail-tabs-inset")).FillWidth().Shrink(0).Padding(top, inset, bottom, inset).Children(func() {
		ui.Row(c.Key("bot-detail-tabs")).Role(ui.RoleTabList).Label("Bot 详情视图").FillWidth().Shrink(0).
			Padding(theme.Space1).Radius(theme.RadiusInput).Background(ch.pal.SegmentTrack).Children(func() {
			for _, item := range []struct {
				key, label, title string
				selected          bool
			}{
				{"details", "Bot 详情标签", "详情", ch.detailBrowser == nil},
				{"browser", "打开会话浏览器", "浏览器", ch.detailBrowser != nil},
			} {
				b := ui.ButtonBase(c.Key(item.key)).Role(ui.RoleTab).Label(item.label).Checked(item.selected).
					Grow(1).Basis(0).MinWidth(0).Height(theme.SettingsSegmentHeight).Center().Radius(theme.RadiusSmall)
				bg := ui.Transparent
				if item.selected {
					bg = ch.pal.SegmentThumb
				} else if b.Hovered() {
					bg = ch.pal.Hover
				}
				if b.Pressed() {
					bg = ch.pal.Press
				}
				b.Background(components.ColorFade(c, b, "tab", bg))
				if item.key == "browser" && item.selected && ch.detailBrowserRefocus {
					b.Focus()
					ch.detailBrowserRefocus = false
				}
				if item.key == "browser" && ch.TakeDetailFocus("detail-browser") {
					b.Focus().ScrollIntoView()
				}
				fg, weight := ch.pal.Muted, theme.WeightRegular
				if item.selected {
					fg, weight = ch.pal.Text, theme.WeightMedium
				} else if b.Hovered() {
					fg = ch.pal.Text
				}
				b.Children(func() {
					ui.Text(c, item.title).FontSize(theme.FontSecondary).FontWeight(weight).TextColor(fg).SingleLine()
				})
				if b.Clicked() && !item.selected {
					if item.key == "details" {
						ch.BackFromDetailBrowser()
					} else {
						ch.detailBrowserFocus = "detail-browser"
						ch.OnOpenWorkspacePanel("detail-browser")
					}
				}
			}
		})
	})
}

func (ch *Chat) detailAction(c *ui.Context, key, label string, glyph *ui.SVG, selected, disabled bool, confirmation ...bool) ui.Element {
	return ch.iconAction(c, key, label, glyph, selected, disabled, confirmation...).Radius(theme.RadiusPill)
}

// Default card, faded hover, pressed layer/scale and native focus. The caller
// exposes only available destinations, so there is no inactive fake control.
func (ch *Chat) detailLink(c *ui.Context, key, label, text string) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Label(label).FillWidth().MinHeight(theme.ControlHeightRow).
		Padding(theme.Space2, theme.Space3).Radius(theme.RadiusInput).Border(theme.BorderHairline, ch.pal.Hairline)
	bg := ch.pal.Card
	if b.Hovered() {
		bg = ch.pal.Hover
	}
	if b.Pressed() {
		bg = ch.pal.Press
	}
	b.Background(components.ColorFade(c, b, "bg", bg))
	if !c.Preferences().ReduceMotion {
		pose := ui.Pose{}
		if b.Pressed() {
			pose.Scale = theme.PressScalePill
		}
		b.AnimatePose(pose, ui.Snappy)
	}
	b.Children(func() {
		ui.Text(c, text).FontSize(theme.FontSecondary).TextColor(ch.pal.Text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").Tooltip(text)
		ui.Icon(c, icons.ChevronRight).Size(theme.IconSmall, theme.IconSmall).TextColor(ch.pal.Muted)
	})
	if ch.TakeDetailFocus(key) {
		b.Focus().ScrollIntoView()
	}
	return b
}

// Compact shortcuts use the same focus and interaction states as detail rows.
func (ch *Chat) detailQuickLink(c *ui.Context, key, label, title string, glyph *ui.SVG) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Label(label).Grow(1).Basis(0).MinWidth(0).MinHeight(theme.ControlHeightRow).
		Padding(theme.Space2, theme.Space3).Gap(theme.Space2).Radius(theme.RadiusInput).Border(theme.BorderHairline, ch.pal.Hairline)
	bg := ch.pal.Card
	if b.Hovered() {
		bg = ch.pal.Hover
	}
	if b.Pressed() {
		bg = ch.pal.Press
	}
	b.Background(components.ColorFade(c, b, "bg", bg)).Children(func() {
		ui.Icon(c, glyph).Size(theme.IconSmall, theme.IconSmall).Shrink(0).TextColor(ch.pal.Muted)
		ui.Text(c, title).FontSize(theme.FontSecondary).TextColor(ch.pal.Text).SingleLine().Ellipsis("…").MinWidth(0)
	})
	if ch.TakeDetailFocus(key) {
		b.Focus().ScrollIntoView()
	}
	return b
}

func (ch *Chat) detailSection(c *ui.Context, title string, body func()) {
	ui.Column(c).FillWidth().Gap(theme.MenuPadding).Transition(ui.ElementTransition{Position: true, Size: true, Animation: &ui.Snappy}).Children(func() {
		ui.Text(c, title).FontSize(theme.FontCaption).FixedLineHeight(theme.MenuLineHeight).TextColor(ch.pal.Muted)
		body()
	})
}
func (ch *Chat) detailEditor(c *ui.Context) {
	ui.Row(c).FillWidth().Height(theme.DetailToolbarHeight).Shrink(0).Padding(theme.MenuPadding, theme.Space3).Gap(theme.Space2).
		AlignItems(ui.Center).BorderWidth(0, 0, theme.BorderHairline, 0).BorderColor(ch.pal.Hairline).Children(func() {
		if components.AutoFocusOnce(ch.detailAction(c, "detail-back", "返回会话详情", icons.ChevronLeft, false, false)).Clicked() {
			ch.detailEditing = false
			ch.detailRefocus = true
		}
		ui.Text(c, "角色设置").FontSize(theme.FontBody).FontWeight(theme.WeightMedium).TextColor(ch.pal.Text).Grow(1)
		if ch.detailAction(c, "detail-edit-close", "关闭详情", icons.Close, false, false).Clicked() {
			ch.ClosePanel()
		}
	})
	ui.Scroll(c.Key("detail-settings")).Label("会话角色设置").Grow(1).MinHeight(0).FillWidth().Padding(theme.Space3, theme.Space3, theme.Space5, theme.Space3).Children(func() {
		ui.Column(c).FillWidth().Gap(theme.Space4).Children(func() {
			if ch.CharacterSettings != nil {
				ch.CharacterSettings(c.Key("session-character"))
			}
		})
	})
}
func (ch *Chat) detailMenu(c *ui.Context, anchor ui.Element) {
	ui.PopoverBase(c.Key("detail-menu"), anchor, &ch.detailMoreOpen, func(panel ui.Element) {
		ch.composerAddMenuSurface(c, panel, anchor, -theme.Space1)
		panel.AttachTo(anchor, ui.AnchorBottomEnd, ui.AnchorTopEnd).TransformOrigin(1, 0).Margin(theme.Space1, 0, 0, 0).Label("会话操作菜单")
		if ch.OnOpenWorkspacePanel != nil {
			// DS-Bot puts browser and side questions first for a Bot, then
			// terminal and files in their own group. Ordinary conversations
			// retain their existing browser entry; groups do not show it.
			directBot := ch.team != nil && !ch.isGroupConversation()
			leading := false
			if !ch.isGroupConversation() {
				leading = true
				if ch.composerAddMenuRow(c, "打开右侧浏览器", "浏览器", icons.Globe, false).Clicked() {
					ch.detailMoreOpen = false
					kind := "browser"
					if directBot {
						kind = "detail-browser"
						ch.detailBrowserFocus = "detail-more"
					}
					ch.OnOpenWorkspacePanel(kind)
				}
			}
			if ch.CanSideQuestions() {
				leading = true
				if ch.composerAddMenuRow(c, "打开右侧侧边问答", "侧边问答", icons.BotFace, false).Clicked() {
					ch.detailMoreOpen = false
					ch.OnOpenWorkspacePanel("detail-side")
				}
			}
			if leading {
				ch.detailMenuSeparator(c)
			}
			for _, item := range []struct {
				kind, label string
				icon        *ui.SVG
			}{{"terminal", "终端", icons.Terminal}, {"files", "文件树", icons.Folder}} {
				if ch.composerAddMenuRow(c, "打开右侧"+item.label, item.label, item.icon, false).Clicked() {
					ch.detailMoreOpen = false
					ch.OnOpenWorkspacePanel(item.kind)
				}
			}
			if ch.CanUsage() {
				ch.detailMenuSeparator(c)
				if ch.composerAddMenuRow(c, "打开右侧用量记录", "用量与能力", icons.Gauge, false).Clicked() {
					ch.detailMoreOpen = false
					kind := "usage"
					if directBot {
						kind = "detail-usage"
					}
					ch.OnOpenWorkspacePanel(kind)
				}
			}
		}
		// Keep diagnostics and identifiers distinct from workspace actions.
		if ch.OnOpenWorkspacePanel != nil {
			ch.detailMenuSeparator(c)
		}
		if ch.OnOpenCallLogs != nil {
			if ch.composerAddMenuRow(c, "查看会话调用日志", "调用日志", icons.Terminal, ch.currentSessionID() == "").Clicked() {
				ch.detailMoreOpen = false
				ch.OnOpenCallLogs()
			}
		}
		if ch.composerAddMenuRow(c, "复制会话 ID", "复制会话 ID", icons.Copy, ch.currentSessionID() == "").Clicked() {
			c.Services().WriteClipboard(ch.currentSessionID())
			ch.detailMoreOpen = false
		}
		if panel.OverlayShortcut(0, ui.KeyEscape) {
			ch.detailMoreOpen = false
			anchor.Focus()
		}
	})
}

// Divider between the reference's browser/side and terminal/files groups.
func (ch *Chat) detailMenuSeparator(c *ui.Context) {
	components.MenuDivider(c)
}
