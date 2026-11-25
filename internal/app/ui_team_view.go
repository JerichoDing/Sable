package app

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"sable/internal/theme"
	"sable/internal/whale"
)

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
	if a.teamManagementForm(c) {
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
		ui.Scroll(c.Key("team-page")).TrackScroll(a.teamPageScroll("hub")).Grow(1).MinHeight(0).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Padding(a.managementPageTop(c, "team"), pagePad, theme.Space5, pagePad).Gap(theme.Space3).Children(func() {
				a.pageHeading(c, "团队", "管理 Bot 配置、群成员与 Admin。")
				a.teamWakeAlerts(c)
				ui.Row(c).FillWidth().Gap(theme.Space2).Wrap().Children(func() {
					for _, t := range u.teams {
						if a.settingsAction(c, "team-select-"+t.ID, t.Name, settingsNeutral, u.busy || u.mode != "" || u.groupMode != "" || u.teamID == t.ID).Tooltip(t.Name).Clicked() {
							// Publish the team identity together with its loaded roster.
							// On failure the previous team and selection remain coherent.
							a.teamReadJob(t.ID, nil, func() { u.selected = "" })
						}
					}
					ui.Box(c).Grow(1)
					if a.teamAsyncAction(c, "team-refresh", "刷新", settingsNeutral, u.busy).Label("刷新团队").Clicked() {
						a.refreshTeam()
					}
					if a.settingsAction(c, "team-provision", "新建团队", settingsNeutral, u.busy || u.mode != "" || u.groupMode != "" || a.hasTeamDraft("bot")).Label("新建团队").Clicked() {
						a.newTeamBot(true)
					}
				})
				if u.mode != "" {
					a.teamBotForm(c)
					return
				}
				if u.groupMode != "" {
					a.teamGroupForm(c)
					return
				}
				if len(u.teams) == 0 {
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
					a.teamCapabilities(c)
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
					create := a.settingsAction(c, "team-bot-new", "创建 Bot", settingsPrimary, u.busy || u.actor == "" || a.hasTeamDraft("bot"))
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
				query := strings.ToLower(strings.TrimSpace(u.query))
				pending := a.teamBotSignals()
				count := 0
				for _, b := range u.bots {
					if query != "" && !strings.Contains(strings.ToLower(b.Name+" "+b.Instructions+" "+b.Model), query) {
						continue
					}
					count++
					state, status := teamBotActivity(b, pending)
					ui.Column(c.Key("team-bot-"+b.ID)).FillWidth().Padding(theme.Space3).Gap(theme.Space2).Radius(theme.RadiusCard).Background(a.pal.Card).Border(theme.BorderHairline, a.pal.Hairline).Children(func() {
						ui.Row(c).FillWidth().Gap(theme.Space2).AlignItems(ui.Center).Wrap().Children(func() {
							whale.View(c, whale.Options{Look: teamLook(b), Size: theme.BotAvatarSize, State: state, Motion: a.botMotion, Live: true, Pet: !u.busy, ID: b.Team + "\x00" + b.ID})
							role := "Bot"
							if b.Role == "main" {
								role = "Main"
							}
							botTitle := b.Name + " · " + role
							ui.Text(c, botTitle).FontSize(theme.FontBody).FontWeight(theme.WeightLabel).TextColor(a.pal.Text).Grow(1).SingleLine().Ellipsis("…").Tooltip(botTitle).MinWidth(120)
							ui.Text(c, status).FontSize(theme.FontSecondary).TextColor(a.pal.Muted)
							if a.settingsAction(c, "team-chat-"+b.ID, "聊天", settingsPrimary, u.busy).Clicked() {
								a.openTeamBotFromDirectory(b)
							}
							edit := a.settingsAction(c, "team-edit-"+b.ID, "详情", settingsNeutral, u.busy || a.hasTeamDraft("bot"))
							a.teamRecordRefocus("team-edit-"+b.ID, edit)
							if edit.Clicked() {
								a.editTeamBot(b)
							}
						})
						model := b.Model
						if model == "" {
							model = "默认模型"
						}
						a.settingsNote(c, model+" · "+b.ProjectRoot, a.pal.Muted)
						ui.Row(c).Gap(theme.Space2).Children(func() {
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
				}
				if count == 0 {
					a.settingsNote(c, "没有匹配的 Bot", a.pal.Muted)
				}
			})
		})
	})
	if !u.busy && root.OverlayShortcut(0, ui.KeyEscape) {
		p := a.capabilityPage(u.teamID)
		if u.tab == 2 && p.archiveID != "" {
			u.recordFocus, p.archiveID = "capability-archive-"+p.archiveID, ""
		} else {
			a.returnToSettings("team")
		}
	}
}
