// 原生设置中心：完全对齐 mygo-music 的左栏搜索 + 分组卡片 + ScrollEdge 毛玻璃表头，
// 同时承载全部 Pi Agent 与 DS-Bot 业务领域管理。
package app

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"

	"sable/internal/assets"
	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/protocol"
	"sable/internal/theme"
)

type settingsNavItem struct {
	id       string
	label    string
	keywords string
	icon     *ui.SVG
}

var settingsNavTabs = []settingsNavItem{
	{id: "general", label: "通用", keywords: "默认模型 回车 发送 提示音 点击音效 声音 记忆 开机自启", icon: iconSettings},
	{id: "appearance", label: "外观", keywords: "显示 阅读 浅色 深色 跟随系统 主题 强调色 字体 字号 消息 气泡 平铺 工具调用 思考", icon: icons.Sliders},
	{id: "models", label: "模型", keywords: "渠道 provider api key claude openai deepseek gemini 模型列表", icon: icons.Sliders},
	{id: "local-agents", label: "本地 Agent", keywords: "pi agent 环境变量 node bun sidecar 路径 启动", icon: icons.Terminal},
	{id: "bots", label: "Bot", keywords: "团队 bot main chief 私密 隔离 归档 置顶 角色", icon: iconBotFace},
	{id: "group-chats", label: "群聊", keywords: "群聊 成员 admin 全员发言 群公告 协作", icon: iconUsers},
	{id: "connectors", label: "连接器", keywords: "mcp server 工具 连接器 oauth", icon: iconAdvanced},
	{id: "im", label: "IM", keywords: "飞书 飞书工具 消息渠道 lark cli", icon: iconChat},
	{id: "capabilities", label: "能力", keywords: "skill 技能 能力包 pack", icon: icons.Plug},
	{id: "browser", label: "浏览器", keywords: "内置网页 url 标签页 browser", icon: iconGlobe},
	{id: "computer", label: "电脑操控", keywords: "屏幕录制 辅助功能 窗口 桌面 computer use", icon: iconMonitor},
	{id: "schedules", label: "定时任务", keywords: "cron 计划 自动化 定时 运行历史", icon: icons.Clock},
	{id: "usage", label: "用量", keywords: "token 统计 24小时 7天 30天 消耗 模型用量", icon: iconGauge},
	{id: "secrets", label: "密钥", keywords: "secret 凭据 token 环境变量 脱敏 pilot_secret", icon: iconKey},
	{id: "data", label: "数据与存储", keywords: "工作区 目录 会话数据 obsidian vault 附加目录", icon: iconData},
	{id: "plugins", label: "插件", keywords: "传输插件 扩展 plugin", icon: icons.Plug},
	{id: "agent-presets", label: "Agent 预设", keywords: "预设 模板 角色 提示词 复用 preset", icon: iconUsers},
	{id: "advanced", label: "高级", keywords: "sidecar 二进制 调试 启动配置", icon: iconAdvanced},
	{id: "about", label: "关于", keywords: "版本 检查更新 sable mygo pilot", icon: iconInfo},
}

func settingsMatch(query string, texts ...string) bool {
	for _, t := range texts {
		if strings.Contains(strings.ToLower(t), query) {
			return true
		}
	}
	return false
}

// settingsDialog renders settings in the main workspace with its own navigation.
func (a *App) settingsDialog(c *ui.Context) {
	p := a.pal
	if a.settingsTab == "" {
		a.settingsTab = "general"
	}
	justOpened := a.settingsOpen && !a.settingsWasOpen
	a.settingsWasOpen = a.settingsOpen
	if !a.settingsOpen {
		a.settingsQuery = ""
		return
	} else if justOpened {
		a.settingsSeenRows = nil
		a.settingsSeenTab = ""
		a.settingsJump = ""
		a.loginLoaded = false
		if mygo.App.IsReady() {
			a.refreshLoginStatus(mygo.App.OpenAtLogin)
		}
		a.ensureSettingsTabLoaded(a.settingsTab)
	}
	w, h := c.Size()
	width, height := settingsDimensions(w, h)
	narrow := w <= theme.SettingsNarrowBreakpoint
	contentPadX := theme.SettingsInsetX
	if narrow {
		contentPadX = theme.Space4
	}
	nested := a.connectorUI.creating || a.providerFormOpen
	open := true
	ui.DialogBase(c.Key("workspace-settings"), &open, func(back, panel ui.Element) {
		back.Background(p.SettingsScrim)
		panel.Width(width).Height(height).Radius(theme.RadiusCard).Border(theme.BorderHairline, p.LineSoft).Background(p.Bg).Label("设置面板").Clip()

		a.renderingSettingsDialog = true
		defer func() { a.renderingSettingsDialog = false }()

		query := strings.ToLower(strings.TrimSpace(a.settingsQuery))

		if narrow {
			var choices []string
			selected := ""
			for _, tab := range settingsNavTabs {
				choices = append(choices, tab.label)
				if tab.id == a.settingsTab {
					selected = tab.label
				}
			}
			ui.Row(c).FillWidth().Padding(theme.Space2, theme.SettingsHeaderRight, theme.Space2, contentPadX).Children(func() {
				selector := ui.Select(c.Key("settings-categories"), &selected, choices).Label("设置分类").FillWidth()
				if justOpened {
					selector.Focus()
				}
				if selector.Changed() {
					for _, tab := range settingsNavTabs {
						if tab.label == selected {
							a.settingsTab = tab.id
							a.settingsQuery = ""
							a.ensureSettingsTabLoaded(tab.id)
							break
						}
					}
				}
			})
		}
		if narrow {
			a.settingsSearch(c, p, false)
		}
		ui.Row(c.Key("settings-body")).Grow(1).FillWidth().MinHeight(0).AlignItems(ui.Stretch).Children(func() {
			if !narrow {
				a.settingsNavColumn(c, query, justOpened && a.settingsRefocus == "", false)
				ui.Box(c).Width(theme.BorderHairline).Shrink(0).Background(p.Hairline)
			}

			ui.Column(c.Key("settings-right")).Grow(1).Basis(0).MinWidth(0).FillHeight().Justify(ui.Start).Children(func() {
				headerH := theme.SettingsHeaderHeight
				title := "设置"
				if query != "" {
					title = "搜索结果"
				} else {
					for _, tab := range settingsNavTabs {
						if tab.id == a.settingsTab {
							title = tab.label
							break
						}
					}
				}
				if !narrow || query != "" {
					ui.Row(c.Key("settings-header")).FillWidth().Height(headerH).Shrink(0).
						Padding(0, theme.SettingsHeaderRight, 0, contentPadX).AlignItems(ui.Center).
						Material(glass.ScrollEdge{Hard: true, Background: p.Bg}).
						BorderWidth(0, 0, theme.SettingsRule, 0).BorderColor(p.Hairline).Children(func() {
						ui.Text(c, title).FontSize(theme.SidebarBrandFont).FontWeight(theme.WeightBold).TextColor(p.Text).
							SingleLine().Ellipsis("…").Grow(1).MinWidth(0).Label("设置页标题")
					})
				}
				if a.appearanceError != "" {
					ui.Box(c).FillWidth().Padding(theme.Space2, contentPadX).Shrink(0).Children(func() {
						a.settingsNote(c, a.appearanceError, p.Danger).Label("设置保存错误")
					})
				}
				scrollKey := "settings-content-" + a.settingsTab + "-" + query + "-" + strconv.Itoa(a.providerEditEpoch)
				ui.Scroll(c.Key(scrollKey)).Scrollbars(false).TrackScroll(a.settingsScroll(a.settingsTab)).
					Grow(1).Basis(0).MinHeight(0).FillWidth().Children(func() {
					ui.Column(c).FillWidth().Justify(ui.Start).
						Padding(theme.Space3, contentPadX, theme.Space6, contentPadX).Gap(theme.Space4).Children(func() {
						if query == "" {
							a.settingsSeenTab = a.settingsTab
							a.settingsSeenRows = a.settingsSeenRows[:0]
							a.settingsTabContent(c)
							return
						}
						results := a.findSettings(query)
						for _, result := range results {
							a.ghostButton(c, "setting-result-"+result.tab.id+"-"+result.label, result.caption(), false, func() { a.openSettingResult(result) })
						}
						if len(results) == 0 {
							ui.Text(c, "未找到匹配的设置项").FontSize(theme.FontBody).TextColor(p.Muted)
						}

					})
				})
			})
		})

		closeBtn := a.iconButton(c.Key("settings-close"), iconClose, theme.IconMenu, p.Muted, "关闭设置").
			Absolute().Top(theme.Space2).Right(theme.Space3)
		a.actionErrorNotice(c)
		if closeBtn.Clicked() && !nested {
			open = false
		}
	})
	if !open && !nested {
		if origin := a.settingsModelOrigin; origin != nil {
			a.settingsModelOrigin = nil
			if origin == a.chat {
				origin.FocusModelSelector()
			}
		}
		a.settingsOpen = false
	}
}

func (a *App) settingsNavColumn(c *ui.Context, query string, focusSearch, narrow bool) {
	p := a.pal
	navW := theme.SettingsNavWidth
	if narrow {
		navW = theme.SettingsNavNarrowWidth
	}
	ui.Column(c.Key("settings-nav-col")).Width(navW).Shrink(0).FillHeight().
		Background(p.Sidebar).Padding(theme.Space4, theme.SettingsRowPaddingY, theme.SettingsRowPaddingY, theme.SettingsRowPaddingY).Gap(theme.Space3).Children(func() {
		ui.Text(c, "设置").FontSize(theme.FontTitle).FontWeight(theme.WeightBold).TextColor(p.Text).PaddingX(theme.Space1)
		a.settingsSearch(c, p, focusSearch)
		ui.Scroll(c.Key("settings-nav")).Scrollbars(false).TrackScroll(a.settingsScroll("nav")).Grow(1).MinHeight(0).FillWidth().
			Margin(0, -theme.Space1).Padding(0, theme.Space1).Children(func() {
			ui.Column(c).FillWidth().Gap(theme.StackDividerGap).Children(func() {
				for _, t := range settingsNavTabs {
					if t.id == "data" || t.id == "about" {
						ui.Box(c.Key("settings-rule-"+t.id)).FillWidth().Margin(5, 6).Shrink(0).Children(func() {
							components.DashedDivider(c, false)
						})
					}
					sel := query == "" && a.settingsTab == t.id
					a.settingsTabButton(c, t, sel)
				}
			})
		})
	})
}

// settingsSearch is the Beautiful UI inset search field positioned atop the left column.
func (a *App) settingsSearch(c *ui.Context, p theme.Palette, focus bool) {
	focused := c.Focused(a.settingsSearchBox)
	field := ui.Row(c.Key("settings-search-row")).FillWidth().Height(theme.SettingsSearchHeight).Shrink(0).Radius(theme.RadiusInput).
		PaddingX(theme.Space2).Gap(theme.MenuPadding).AlignItems(ui.Center)
	if focused {
		field.Background(p.Card).Shadow(0, 0, 0, 2, p.FocusRing.Alpha(0.2)).Border(theme.BorderHairline, p.FocusRing)
	} else if field.Hovered() {
		field.Background(p.Field).Border(theme.BorderHairline, p.LineStrong)
	} else {
		field.Background(p.Field).Border(theme.BorderHairline, p.Hairline)
	}
	field.Children(func() {
		ui.Icon(c, iconSearch).Size(theme.CompactGlyph, theme.CompactGlyph).TextColor(p.Muted).Shrink(0)
		in := ui.TextInputBase(c.Key("settings-search"), &a.settingsQuery).Bind(&a.settingsSearchBox).
			Grow(1).MinWidth(0).Placeholder("搜索设置").FontSize(theme.FontSecondary).TextColor(p.Text).Label("搜索设置").Disabled(a.connectorUI.creating || a.providerFormOpen)
		if focus {
			in.Focus()
		}
		protectIMEEscape(in)
		if in.Submitted() && !in.Composing() {
			if results := a.findSettings(strings.ToLower(strings.TrimSpace(a.settingsQuery))); len(results) > 0 {
				a.openSettingResult(results[0])
			}
		}
		if a.settingsQuery != "" {
			clearBtn := ui.ButtonBase(c.Key("clear-settings-search")).Size(theme.SettingsClearSize, theme.SettingsClearSize).Center().Shrink(0).
				KeepFocus().FocusRing(false).Label("清除设置搜索")
			fill := p.Faint
			if clearBtn.Hovered() || clearBtn.FocusVisible() {
				fill = p.Muted
			}
			clearBtn.Children(func() {
				ui.Box(c).Size(theme.CompactGlyph, theme.CompactGlyph).Radius(theme.MenuItemRadius).Center().Background(fill).Children(func() {
					ui.Icon(c, iconClose).Size(theme.Space2, theme.Space2).TextColor(p.Bg)
				})
			})
			if clearBtn.Clicked() {
				a.settingsQuery = ""
			}
		}
	})
}

// settingsTabButton matches Beautiful UI's 32-DIP nav item: left 3x14 accent pill
// bar when selected, AccentTint fill, and AccentInk icon.
func (a *App) settingsTabButton(c *ui.Context, t settingsNavItem, sel ...bool) ui.Element {
	p := a.pal
	selected := strings.TrimSpace(a.settingsQuery) == "" && a.settingsTab == t.id
	if len(sel) > 0 {
		selected = sel[0]
	}
	b := ui.ButtonBase(c.Key("settings-tab-" + t.id)).FillWidth().Height(theme.SettingsNavHeight).
		PaddingX(theme.MenuItemGap).Gap(theme.MenuItemGap).Radius(theme.RadiusInput).AlignItems(ui.Center).Justify(ui.Start).
		FocusRing(false).Label(t.label).Checked(selected).Shrink(0)
	bg := ui.Transparent
	if b.Hovered() || b.FocusVisible() {
		bg = p.Hover
	}
	b.Background(components.ColorFade(c, b, "bg", bg))
	if selected {
		b.Background(p.AccentTint.Over(p.Sidebar))
	} else if b.Pressed() {
		b.Background(p.Press)
	}
	if b.FocusVisible() {
		b.Border(theme.BorderHairline, p.FocusRing)
	}
	iconColor := p.Muted
	textColor := p.Text
	if selected {
		iconColor = p.AccentInk
		textColor = p.Text
	}
	b.Children(func() {
		if selected {
			ui.Box(c).Absolute().Left(2).Top((theme.SettingsNavHeight-14)/2).
				Size(3, 14).Radius(theme.RadiusPill).Background(p.Accent)
		}
		ui.Icon(c, t.icon).Size(theme.IconMenu, theme.IconMenu).Shrink(0).TextColor(iconColor)
		ui.Text(c, t.label).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).
			TextColor(textColor).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
	})
	if b.Clicked() {
		a.settingsTab = t.id
		a.settingsQuery = ""
		a.ensureSettingsTabLoaded(t.id)
	}
	return b
}

func (a *App) ensureSettingsTabLoaded(tabID string) {
	switch tabID {
	case "models":
		if !a.channelLoading && a.channelModels == nil && a.piClient() != nil {
			a.refreshModels()
		}
	case "capabilities":
		a.loadMCP()
		a.loadSkills()
	case "plugins":
		a.requestTransportPlugins(protocol.TransportPluginsRequest{Action: "get"})
	case "computer":
		if st := a.computerRead(); !st.loaded && !st.busy && a.win != nil {
			a.refreshComputer()
		}
	}
}

func (a *App) settingsTabContent(c *ui.Context) {
	if a.settingsLoadError != "" {
		a.settingsSection(c, "设置文件读取失败", func() {
			a.settingsError(c, "读取设置错误", a.settingsLoadError)
			if a.settingsStore != nil && a.settingsAction(c, "settings-repair", "保留损坏文件并恢复默认设置", settingsNeutral, false).Label("保留损坏文件并恢复默认设置").Clicked() {
				if err := a.settingsStore.RepairCorrupt(); err != nil {
					a.settingsLoadError = err.Error()
				} else {
					a.settingsLoadError = ""
				}
			}
		})
	}
	if a.settingsTab == "" {
		a.settingsTab = "general"
	}
	a.settingsTabContentFor(c, a.settingsTab)
}

func (a *App) settingsTabContentFor(c *ui.Context, tabID string) {
	switch tabID {
	case "models":
		a.modelSettingsContent(c)
	case "local-agents":
		a.settingsListSection(c, "Pi Agent 运行状态", func() { a.envSection(c) })
		a.settingsSection(c, "启动配置", func() { a.sidecarPathRow(c) })
	case "agent-presets":
		a.agentPresetsSettingsContent(c)
	case "bots":
		a.botsSettingsContent(c)
	case "group-chats":
		a.groupChatsSettingsContent(c)
	case "secrets":
		a.secretsSettingsContent(c)
	case "connectors":
		a.mcpSection(c)
	case "im":
		a.imSettingsContent(c)
	case "plugins":
		a.transportPluginsContent(c)
	case "capabilities":
		a.skillsSettings(c)
	case "browser":
		a.settingsSection(c, "浏览器", func() { a.browserRow(c) })
	case "computer":
		a.computerSettingsContent(c)
	case "schedules":
		a.automationSection(c)
	case "usage":
		a.settingsUsageContent(c)
	case "data":
		a.settingsListSection(c, "数据目录", func() { a.dataDirRows(c) })
		if a.teamError != "" {
			a.settingsSection(c, "团队数据", func() {
				ui.Text(c, "团队功能暂不可用："+a.teamError).FontSize(theme.FontBody).TextColor(a.pal.Danger).Label("团队数据错误")
			})
		}
		a.settingsSection(c, "项目工作区", func() { a.workspaceRows(c) })
		a.settingsSection(c, "知识库", func() { a.vaultRootRow(c) })
		a.settingsSection(c, "附加目录", func() { a.attachedDirsRows(c) })
	case "advanced":
		a.settingsSection(c, "启动配置", func() { a.sidecarPathRow(c) })
		a.settingsListSection(c, "连接与诊断", func() {
			a.muStatus.RLock()
			st := a.sidecarState
			a.muStatus.RUnlock()
			a.settingsRow(c, "Agent 连接状态", statusLabel(st), func() {
				if a.chat != nil && st == statusFailed {
					if a.settingsAction(c, "advanced-retry-agent", "重新连接", settingsNeutral, false).Clicked() {
						a.chat.RetryConnect()
					}
				}
			})
			if a.chat != nil && a.chat.SessionID() != "" {
				a.settingsRow(c, "当前会话调用日志", a.chat.SessionID(), func() {
					if a.settingsAction(c, "advanced-open-logs", "查看日志", settingsNeutral, false).Clicked() {
						a.openSessionTransportLogs(a.chat)
					}
				})
			}
			a.diagnosticsRows(c)
		})
	case "about":
		a.settingsListSection(c, "Sable", func() {
			a.settingsGroupedRow(c, func() {
				ui.Row(c).FillWidth().Padding(theme.Space2, 0).Gap(theme.Space4).AlignItems(ui.Center).Children(func() {
					assets.Vortex(c.Key("about-brand-vortex"), assets.VortexOptions{
						Size:  theme.VortexAboutSize,
						State: a.vortexState(),

						Label: "Sable 品牌标志",
					})
					ui.Column(c).Grow(1).MinWidth(0).Gap(theme.Space1).Children(func() {
						ui.Row(c).Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
							ui.Text(c, "Sable").FontSize(theme.FontTitle).FontWeight(theme.WeightBold).TextColor(a.pal.Text)
							ui.Row(c).Height(20).PaddingX(theme.Space2).Radius(theme.RadiusControl).
								Background(a.pal.AccentTint).Border(theme.BorderHairline, a.pal.AccentBorder).
								AlignItems(ui.Center).Gap(theme.Space1).Children(func() {
								ui.Box(c).Size(theme.PulseDotSize, theme.PulseDotSize).Radius(theme.RadiusPill).Background(a.pal.PrimarySource)
								ui.Text(c, "Vortex Core").FontSize(theme.SidebarRoleFont).FontWeight(theme.WeightMedium).TextColor(a.pal.AccentInk)
							})
						})
						ui.Text(c, "基于 Pi Agent 的桌面原生多智能体协作工作台 · 点击左侧图标触发三翼旋涡脉冲").FontSize(theme.FontCaption).TextColor(a.pal.Muted).Wrap()
					})
				})
			})
			ver := strings.TrimSpace(mygo.App.Version())
			if ver == "" {
				ver = "开发构建 (dev)"
			}
			a.settingsRow(c, "当前版本", ver, nil)
			a.updateRow(c)
		})
	case "appearance":
		a.settingsListSection(c, "显示与阅读", func() {
			a.appearanceRow(c)
			a.colorThemeRow(c)
			a.accentRow(c)
			a.messageStyleRow(c)
			a.messagePreferencesRows(c)
			a.typographyRows(c)
		})
		a.settingsListSection(c, "角色", func() { a.avatarAppearanceRow(c); a.botMotionRow(c) })
	default:
		a.settingsListSection(c, "新会话", func() { a.defaultModelRow(c) })
		a.settingsListSection(c, "输入", func() { a.inputPreferenceRow(c) })
		a.settingsListSection(c, "任务提醒与交互音效", func() {
			a.clickSoundRows(c)
			a.completionSoundRows(c)
		})
		a.settingsListSection(c, "记忆", func() { a.memoryPreferencesRows(c) })
		a.settingsListSection(c, "启动", func() { a.loginRow(c) })
	}
}

func (a *App) settingsFeaturePage(c *ui.Context, title, description, actionLabel, actionKey, destination string, settingsDestination bool) {
	a.settingsSection(c, title, func() {
		ui.Column(c).FillWidth().Gap(theme.Space3).Children(func() {
			a.settingsNote(c, description, a.pal.Muted).Wrap()
			if destination != "" {
				ui.Row(c).FillWidth().Children(func() {
					a.settingsRouteActionButton(c, actionKey, actionLabel, destination, settingsDestination)
				})
			}
		})
	})
}

func (a *App) settingsSection(c *ui.Context, title string, content func()) {
	a.settingsSectionWithAction(c, title, nil, content)
}

func (a *App) settingsSectionWithAction(c *ui.Context, title string, action, content func()) {
	a.indexSettingsRow(title)
	section := ui.Column(c).FillWidth().Gap(theme.Space2)
	if title == a.settingsJump {
		a.focusSetting(title, section.TabStop(true))
	}
	section.Children(func() {
		ui.Row(c).FillWidth().PaddingX(theme.Space1).AlignItems(ui.Center).Gap(theme.Space2).Children(func() {
			ui.Text(c, title).FontSize(theme.FontCaption).FontWeight(theme.WeightLabel).TextColor(a.pal.Muted).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
			if action != nil {
				action()
			}
		})
		ui.Column(c).FillWidth().Padding(theme.Space3+theme.SpaceHalf, theme.Space4).Gap(theme.Space3).
			Background(a.pal.Card).Border(theme.BorderHairline, a.pal.Hairline).Radius(theme.RadiusCard).
			Shadow(0, 2, 6, -1, a.pal.ShadowFar).Children(content)
	})
}

// List cards match Beautiful UI's settingsGroup: Radius(10), Card surface, 1px
// Hairline border and LineSoft dividers, 36-DIP minimum row height with Padding(10, 16).
func (a *App) settingsListSection(c *ui.Context, title string, content func()) {
	a.indexSettingsRow(title)
	section := ui.Column(c).FillWidth().Gap(theme.Space2)
	if title == a.settingsJump {
		a.focusSetting(title, section.TabStop(true))
	}
	section.Children(func() {
		ui.Text(c, title).PaddingX(theme.Space1).FontSize(theme.FontCaption).FontWeight(theme.WeightLabel).TextColor(a.pal.Muted)
		a.settingsCardRows(c, content)
	})
}

func (a *App) settingsGroupedRow(c *ui.Context, content func()) {
	if a.settingsGroupRows > 0 {
		ui.Box(c).FillWidth().Height(theme.SettingsRule).Background(a.pal.LineSoft)
	}
	a.settingsGroupRows++
	ui.Column(c).FillWidth().MinHeight(theme.SettingsRowMinHeight).Justify(ui.Center).
		Padding(theme.SettingsRowPaddingY, theme.SettingsRowPadX).Children(content)
}

func settingsDimensions(w, h float32) (float32, float32) {
	inset := theme.Space6
	if w <= theme.SettingsNarrowBreakpoint {
		inset = theme.Space3
	}
	y := inset
	if w > theme.SettingsNarrowBreakpoint {
		y = max(inset, float32(topBarHeight))
	}
	return min(theme.SettingsWidth, w-2*inset), min(theme.SettingsHeight, h-2*y)
}
