package app

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/team"
	"sable/internal/theme"
	"sable/internal/whale"
)

func teamBotMatches(b team.Bot, query string) bool {
	query = strings.ToLower(strings.TrimSpace(query))
	return strings.Contains(strings.ToLower(b.Name+" "+b.RoleTitle+" "+b.Instructions+" "+b.Model), query)
}

// States: native input focus; selected rows have Checked + text and a check;
// hover/press use the shared kit. Busy disables inputs and destructive actions,
// errors retain drafts, delete requires an explicit second click.
func (a *App) teamView(c *ui.Context) {
	u := &a.teamUI
	if u.runPage != nil {
		a.teamRunView(c, u.runPage)
		return
	}
	if u.goalArchive != nil {
		a.teamGoalArchiveView(c, u.goalArchive)
		return
	}
	if !u.loaded && !u.busy && u.err == "" {
		a.refreshTeam()
	}
	if u.capabilityBot != "" {
		a.botCapabilityView(c)
		return
	}
	if u.automationBot != "" {
		a.teamAutomationView(c)
		return
	}
	if u.groupOpen != "" {
		a.teamGroupConversation(c)
		return
	}
	if a.teamDetailVisible() && a.teamManagementForm(c) {
		return
	}
	root := ui.Column(c.Key("team-hub")).Fill().MinHeight(0)
	root.Children(func() {
		a.settingsReturnHeader(c, "team")
		if u.busy || u.err != "" {
			ui.Column(c).FillWidth().PaddingX(pagePad).Gap(theme.Space2).Shrink(0).Children(func() {
				a.teamAsyncStatus(c)
				if u.err != "" {
					a.settingsError(c, "团队操作错误", u.err)
				}
			})
		}
		ui.Scroll(c.Key("team-page")).Scrollbars(false).TrackScroll(a.teamPageScroll("hub")).Grow(1).MinHeight(0).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Padding(a.managementPageTop(c, "team"), pagePad, theme.Space5, pagePad).Gap(theme.Space3).Children(func() {
				ui.Column(c).FillWidth().Gap(theme.Space2).Margin(0, 0, theme.Space4, 0).Children(func() {
					ui.Text(c, "WORKSPACE").FontSize(theme.FontCaption).FontWeight(theme.WeightLabel).TextColor(a.pal.Muted)
					ui.Text(c, "你的 AI 团队").FontSize(pageTitleSize(c)).FontWeight(theme.WeightBold).TextColor(a.pal.Text)
					ui.Text(c, "为不同的工作创建角色，让协作更有条理。").FontSize(theme.FontSecondary).TextColor(a.pal.Muted).Wrap()
				})
				a.teamWakeAlerts(c)
				ui.Row(c).FillWidth().Gap(theme.Space2).Wrap().Children(func() {
					for _, t := range u.teams {
						active := u.teamID == t.ID
						kind := settingsNeutral
						if active {
							kind = settingsPrimary
						}
						choice := a.settingsAction(c, "team-select-"+t.ID, t.Name, kind, u.busy || u.mode != "" || u.groupMode != "").Tooltip(t.Name).Checked(active)
						if choice.Clicked() && !active {
							// Publish identity together with its loaded roster.
							a.teamReadJob(t.ID, nil, func() { u.selected, u.groupExpanded = "", "" })
						}
					}
					ui.Box(c).Grow(1)
					refresh := a.iconButton(c.Key("team-refresh"), icons.Refresh, theme.IconSmall, a.pal.Muted, "刷新团队").Disabled(u.busy)
					a.teamAsyncRefocus("team-refresh", refresh)
					if refresh.Clicked() {
						a.requestTeamAsyncFocus("team-refresh")
						a.refreshTeam()
					}
					if a.iconButton(c.Key("team-provision"), icons.Plus, theme.IconSmall, a.pal.Muted, "新建团队").Disabled(u.busy || !u.loaded || u.err != "" && len(u.teams) == 0 || u.mode != "" || u.groupMode != "" || a.hasTeamDraft("bot")).Clicked() {
						a.newTeamBot(true)
					}
				})
				if len(u.teams) == 0 {
					if !u.loaded || u.busy || u.err != "" {
						return
					}
					a.teamDraftActions(c, "bot")
					a.settingsNote(c, "尚未创建团队。新建团队时会同时创建第一个 Main；也可一键初始化 Chief 团队。", a.pal.Muted)
					ui.Row(c).FillWidth().Justify(ui.Start).Children(func() {
						if a.pillButton(c.Key("team-bootstrap-chief"), nil, "一键初始化 Chief 团队", a.pal.Accent, a.pal.OnAccent).Clicked() {
							a.bootstrapChiefTeam()
						}
					})
					return
				}
				ui.Box(c).Disabled(u.busy).Children(func() { segmented(c, &u.tab, "Bot", "群聊", "能力库") })
				if u.tab == 2 {
					if !a.capabilityPage(u.teamID).editor {
						a.teamCapabilities(c)
					}
					return
				}
				if u.tab == 1 {
					a.teamGroups(c)
					return
				}
				a.teamDraftActions(c, "bot")
				ui.Row(c).FillWidth().Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
					searchIn := ui.TextInput(c, &u.query).Label("搜索团队 Bot").Placeholder("搜索名称、职责或模型").Grow(1)
					protectIMEEscape(searchIn)
					create := a.iconButton(c.Key("team-bot-new"), icons.Plus, theme.IconSmall, a.pal.Muted, "创建 Bot").Disabled(u.busy || u.actor == "" || a.hasTeamDraft("bot"))
					a.teamRecordRefocus("team-bot-new", create)
					if create.Clicked() {
						a.newTeamBot(false)
					}
				})
				for _, b := range u.bots {
					if b.ID == u.actor {
						a.settingsNote(c, "管理身份："+b.Name+" · Main", a.pal.Muted)
					}
				}
				query := u.query
				pending := a.teamBotSignals()
				count := 0
				width, _ := c.Size()
				// Reserve the shell resize gutter and scroll inset before dividing
				// the available width so adjacent cards do not wrap prematurely.
				contentWidth := max(theme.TeamCardMinWidth, width-a.frameLayout.sidebar-2*pagePad-theme.SidebarResizeWidth-theme.Space2)
				columns := min(3, max(1, int((contentWidth+theme.Space3)/(theme.TeamCardMinWidth+theme.Space3))))
				cardWidth := (contentWidth - float32(columns-1)*theme.Space3) / float32(columns)
				ui.Row(c.Key("team-bot-grid")).FillWidth().Wrap().Gap(theme.Space3).AlignItems(ui.Start).Children(func() {
					for _, b := range u.bots {
						if !teamBotMatches(b, query) {
							continue
						}
						count++
						b := b
						state, status := teamBotActivity(b, pending)
						selected := u.selected == b.ID
						card := ui.ButtonBase(c.Key("team-bot-" + b.ID)).Width(cardWidth).Shrink(0).Padding(theme.Space3).Gap(theme.Space2).
							Radius(theme.RadiusCard).AlignItems(ui.Start).Label("查看 Bot " + b.Name).Description(status).Expanded(selected).Disabled(u.busy)
						a.teamRecordRefocus("team-card-"+b.ID, card)
						bg, border := a.pal.Card, a.pal.Hairline
						if selected {
							bg, border = a.pal.AccentTint, a.pal.Accent
						}
						if card.Hovered() && !u.busy {
							bg = a.pal.Hover.Over(bg)
						}
						if card.Pressed() && !u.busy {
							bg = a.pal.Press.Over(bg)
						}
						if card.FocusVisible() {
							border = a.pal.FocusRing
						}
						card.Background(components.ColorFade(c, card, "background", bg)).Border(theme.BorderHairline, border)
						card.Children(func() {
							ui.Column(c).FillWidth().Gap(theme.Space2).Children(func() {
								ui.Row(c).FillWidth().Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
									whale.View(c, whale.Options{Look: teamLook(b), Size: theme.BotAvatarSize, State: state, Motion: a.botMotion, Live: true, Pet: !u.busy, ID: b.Team + "\x00" + b.ID})
									ui.Box(c).Grow(1)
									ui.Text(c, status).FontSize(theme.FontCaption).TextColor(a.pal.Muted)
								})
								ui.Text(c, b.Name).FontSize(theme.FontBody).FontWeight(theme.WeightLabel).TextColor(a.pal.Text).FillWidth().SingleLine().Ellipsis("…").Tooltip(b.Name)
								role := b.RoleTitle
								if role == "" {
									role = "Bot"
									if b.Role == "main" {
										role = "Main"
									}
								}
								ui.Text(c, role).FontSize(theme.FontCaption).TextColor(a.pal.Muted).FillWidth().SingleLine().Ellipsis("…")
								if description := strings.TrimSpace(b.Instructions); description != "" {
									ui.Text(c, description).FontSize(theme.FontCaption).TextColor(a.pal.Muted).FillWidth().SingleLine().Ellipsis("…").Tooltip(description)
								}
								model := b.Model
								if model == "" {
									model = "默认模型"
								}
								ui.Row(c).FillWidth().Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
									ui.Text(c, model).FontSize(theme.FontCaption).TextColor(a.pal.Muted).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
									ui.Icon(c, icons.ChevronRight).Size(theme.IconSmall, theme.IconSmall).TextColor(a.pal.Muted)
								})
							})
						})
						if card.Clicked() {
							if selected {
								u.selected = ""
							} else {
								u.selected, u.teamDetailReveal = b.ID, true
							}
						}

					}
				})
				for _, bot := range u.bots {
					if bot.ID == u.selected && teamBotMatches(bot, query) {
						a.teamBotDetails(c, bot)
						break
					}
				}
				if count == 0 {
					message := "没有匹配的 Bot"
					if strings.TrimSpace(query) == "" {
						message = "还没有 Bot，创建一个角色开始协作。"
					}
					a.settingsNote(c, message, a.pal.Muted)
				}
			})
		})
	})
	if a.teamManagementForm(c) {
		return
	}
	if !u.busy && root.OverlayShortcut(0, ui.KeyEscape) {
		p := a.capabilityPage(u.teamID)
		switch {
		case u.tab == 2 && p.archiveID != "":
			u.recordFocus, p.archiveID = "capability-archive-"+p.archiveID, ""
		case u.tab == 0 && u.selected != "":
			u.recordFocus, u.selected = "team-card-"+u.selected, ""
		case u.tab == 1 && u.groupExpanded != "":
			u.recordFocus, u.groupExpanded = "team-group-card-"+u.groupExpanded, ""
		default:
			a.returnToSettings("team")
		}
	}
}

// teamBotDetails uses the selected live roster record; editing and conversations
// keep their existing stores and routes.
func (a *App) teamBotDetails(c *ui.Context, b team.Bot) {
	u := &a.teamUI
	container := ui.Column(c.Key("team-bot-detail-"+b.ID)).FillWidth().Padding(theme.Space4).Gap(theme.Space3).
		Radius(theme.RadiusCard).Background(a.pal.Card).Border(theme.BorderHairline, a.pal.Hairline).Label("Bot 详情 " + b.Name)
	container.Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(theme.Space3).Children(func() {
			state, status := teamBotActivity(b, a.teamBotSignals())
			whale.View(c, whale.Options{Look: teamLook(b), Size: theme.BotAvatarSize, State: state, Motion: a.botMotion, Live: true, ID: b.Team + "\x00" + b.ID})
			ui.Column(c).Grow(1).MinWidth(0).Gap(theme.SpaceHalf).Children(func() {
				ui.Text(c, b.Name).FontSize(theme.FontBody).FontWeight(theme.WeightLabel).TextColor(a.pal.Text).SingleLine().Ellipsis("…")
				role := b.RoleTitle
				if role == "" {
					role = "Bot"
					if b.Role == "main" {
						role = "Main"
					}
				}
				ui.Text(c, role+" · "+status).FontSize(theme.FontCaption).TextColor(a.pal.Muted).SingleLine().Ellipsis("…")
			})
			close := a.settingsAction(c, "team-detail-close", "收起", settingsQuiet, u.busy).Label("收起 Bot 详情")
			if close.Clicked() {
				u.recordFocus, u.selected = "team-card-"+b.ID, ""
			}
		})
		if strings.TrimSpace(b.Instructions) != "" {
			ui.Text(c, b.Instructions).FontSize(theme.FontSecondary).TextColor(a.pal.Muted).Wrap()
		}
		model := b.Model
		if model == "" {
			model = "默认模型"
		}
		ui.Text(c, "模型："+model).FontSize(theme.FontCaption).TextColor(a.pal.Muted).Wrap()
		ui.Text(c, "工作目录："+b.ProjectRoot).FontSize(theme.FontCaption).TextColor(a.pal.Muted).Wrap()
		ui.Row(c).FillWidth().Gap(theme.Space2).Wrap().Children(func() {
			edit := a.iconButton(c.Key("team-edit-"+b.ID), icons.Edit, theme.IconSmall, a.pal.Muted, "编辑 Bot "+b.Name).Disabled(u.busy || a.hasTeamDraft("bot"))
			a.teamRecordRefocus("team-edit-"+b.ID, edit)
			if edit.Clicked() {
				a.editTeamBot(b)
			}
			if a.iconButton(c.Key("team-chat-"+b.ID), iconChat, theme.IconSmall, a.pal.Muted, "与 "+b.Name+" 对话").Disabled(u.busy).Clicked() {
				a.openTeamBotFromDirectory(b)
			}
			auto := a.settingsAction(c, "team-automations-"+b.ID, "定时任务", settingsNeutral, u.busy)
			a.teamRecordRefocus("team-automations-"+b.ID, auto)
			if auto.Clicked() {
				a.openBotAutomations(b)
			}
			capabilities := a.settingsAction(c, "team-capabilities-"+b.ID, "能力", settingsNeutral, u.busy)
			a.teamRecordRefocus("team-capabilities-"+b.ID, capabilities)
			if capabilities.Clicked() {
				a.openBotCapabilities(b, false)
			}
		})
	})
	if u.teamDetailReveal {
		container.ScrollIntoView()
		u.teamDetailReveal = false
	}
}
