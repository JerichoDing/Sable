package app

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/business"
	"mygo-pilot/internal/chat"
	"mygo-pilot/internal/team"
	"mygo-pilot/internal/theme"
	"mygo-pilot/internal/whale"
)

type teamUIState struct {
	wakeAlerts                                                            []team.WakeAlert
	runPage                                                               *teamRunPage
	goalArchive                                                           *teamGoalArchive
	recordReturn                                                          *teamRecordReturn
	recordFocus                                                           string
	pageScrolls                                                           map[string]*ui.ScrollState
	formDrafts                                                            map[string]*teamFormDraft
	formActionFocus                                                       string
	asyncFocus                                                            *teamAsyncFocus
	copySource                                                            *teamFormDraft
	detailChat                                                            *chat.Chat
	routes                                                                business.RouteHistory[teamRouteFrame]
	groupRouteFocus                                                       string
	capabilityBot                                                         string
	capabilityReturnChat                                                  *chat.Chat
	capabilitySaved                                                       func(int64, team.Bot)
	capabilityReturnFocus                                                 func()
	capabilityTarget                                                      team.Bot
	capabilityPages                                                       map[string]*capabilityPage
	automationBot                                                         string
	automationReturnChat                                                  *chat.Chat
	automationReturnFocus                                                 func()
	automationPages                                                       map[string]*botAutomationPage
	deliveryErr                                                           string
	groupOpen                                                             string
	groupActivityOpen                                                     bool
	groupActivityHadFocus, groupComposerRefocus                           bool
	groupActivityOwner                                                    string
	groupPosts                                                            []team.GroupPost
	groupUnresolved                                                       []team.GroupDelivery
	groupUnresolvedOwner                                                  string
	goal                                                                  team.Goal
	goalDeliveries                                                        map[string]team.GroupDelivery
	goalOpen                                                              bool
	handoffOpen                                                           bool
	handoffs                                                              []team.Handoff
	groupComposers                                                        map[string]*groupComposer
	groups                                                                []team.Group
	sections                                                              []team.Section
	secrets                                                               []team.SecretMeta
	secretRequests                                                        []team.SecretRequest
	privateArchives                                                       []team.PrivateArchive
	groupDraft                                                            team.Group
	groupMode, groupQuery                                                 string
	tab                                                                   int
	avatarOpen, modelOpen, modelRefocus                                   bool
	modelHighlighted, modelReveal, modelChoicePending                     bool
	modelQuery, modelHighlight, modelChosen                               string
	modelGroups                                                           map[string]bool
	refreshPending                                                        bool
	rosterGeneration                                                      uint64
	loaded, busy                                                          bool
	teams                                                                 []team.Team
	bots                                                                  []team.Bot
	teamID, actor, selected, query, err, mode, teamName, deleteID, copyID string
	draft                                                                 team.Bot
	role                                                                  int
	roleMotion                                                            segmentMotion
	// Tests can run the same jobs through a deterministic UI queue.
	work func(func())
}

func teamMessage(err error) string { return business.TranslateTeamError(err) }

// teamJob snapshots inputs at the caller, serializes writes/refreshes and only
// publishes on the UI dispatcher. A failed mutation never clears its draft.
func (a *App) teamJob(teamID string, action func(context.Context, *team.Store) error, success func()) {
	a.teamOperation(teamID, action, success, true, false)
}
func (a *App) teamReadJob(teamID string, action func(context.Context, *team.Store) error, success func()) {
	a.teamOperation(teamID, action, success, false, false)
}
func (a *App) teamOperation(teamID string, action func(context.Context, *team.Store) error, success func(), mutation, preserveError bool) {
	u := &a.teamUI
	if u.busy {
		return
	}
	priorError := ""
	if preserveError {
		priorError = u.err
	}
	if a.teamRuntime == nil {
		if priorError != "" {
			u.err = priorError + "；状态刷新失败：团队存储尚未就绪"
		} else {
			u.err = "团队存储尚未就绪"
		}
		return
	}
	u.busy, u.err = true, priorError
	originTeam := u.teamID
	groupID := u.groupOpen
	automationBot := u.automationBot
	if teamID != "" && teamID != originTeam {
		groupID, automationBot = "", ""
	}
	autoPage := a.botAutomationPage()
	historyID := autoPage.historyID
	job := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		s, err := a.teamRuntime.Repository(ctx)
		var teams []team.Team
		var bots []team.Bot
		var capabilities []team.CapabilitySummary
		var groups []team.Group
		var sections []team.Section
		var secrets []team.SecretMeta
		var secretReqs []team.SecretRequest
		var privArchives []team.PrivateArchive
		var wakeAlerts []team.WakeAlert
		var posts []team.GroupPost
		var unresolved []team.GroupDelivery
		var goal team.Goal
		var handoffs []team.Handoff
		var goalDeliveries map[string]team.GroupDelivery
		var automations []team.BotAutomation
		automationsRead := false
		var autoHistory []team.AutomationDelivery
		mutated := false
		if err == nil && action != nil {
			err = action(ctx, s)
			mutated = mutation && err == nil
		}
		if err == nil {
			teams, err = s.Teams(ctx)
		}
		if err == nil {
			found := false
			for _, t := range teams {
				if t.ID == teamID {
					found = true
				}
			}
			if !found && len(teams) > 0 {
				teamID = teams[0].ID
			}
			if teamID != "" {
				bots, err = s.Bots(ctx, teamID)
				if err == nil {
					sections, err = s.Sections(ctx, teamID)
					if err == nil {
						wakeAlerts, err = s.WakeAlerts(ctx, teamID)
					}
					if err == nil {
						secrets, err = s.Secrets(ctx, teamID)
					}
					if err == nil {
						secretReqs, err = s.PendingSecretRequests(ctx, teamID, "")
					}
					if err == nil {
						privArchives, err = s.PrivateArchives(ctx, teamID)
					}
				}
				if err == nil {
					for _, b := range bots {
						if b.Role == "main" {
							capabilities, err = s.Capabilities(ctx, teamID, b.ID)
							if err == nil {
								groups, err = s.Groups(ctx, teamID, b.ID)
							}
							if err == nil && automationBot != "" {
								automations, err = s.BotAutomations(ctx, teamID, b.ID, automationBot, true)
								automationsRead = err == nil
								if err == nil && historyID != "" {
									autoHistory, err = s.AutomationHistory(ctx, teamID, b.ID, historyID)
								}
							}
							if err == nil && groupID != "" {
								posts, err = s.GroupPosts(ctx, teamID, b.ID, groupID, 50)
								if err == nil {
									unresolved, err = s.GroupUnresolvedRuns(ctx, teamID, b.ID, groupID)
								}
								if err == nil {
									handoffs, err = s.Handoffs(ctx, teamID, b.ID, groupID, "")
								}
								if err == nil {
									goal, err = s.LatestGoal(ctx, teamID, b.ID, groupID)
									if err == nil && goal.ID != "" {
										goalDeliveries, err = s.GoalDeliveries(ctx, teamID, b.ID, goal.ID)
									}
								}
							}
							break
						}
					}
				}
			}
		}
		a.onMain(func() {
			u.busy = false
			if u.teamID != originTeam && u.teamID != teamID {
				// Closing a cross-team detail can restore its parent while this
				// request is in flight. Never publish the child's roster into it.
				if err == nil && success != nil {
					success()
				}
				if u.refreshPending {
					u.refreshPending = false
					a.refreshTeamAfterRun()
				}
				a.invalidate()
				return
			}
			if err != nil {
				message := teamMessage(err)
				if priorError != "" {
					message = priorError + "；状态刷新失败：" + message
				}
				u.err = message
				if mutated {
					u.err = "操作已保存，但刷新失败；请刷新列表确认。" + u.err
				}
				if u.refreshPending {
					u.refreshPending = false
					a.teamOperation(u.teamID, nil, nil, false, true)
				}
				a.invalidate()
				return
			}
			u.loaded, u.teams, u.bots, u.teamID = true, teams, bots, teamID
			u.rosterGeneration++
			u.groups = groups
			u.sections = sections
			u.secrets = secrets
			u.secretRequests = secretReqs
			u.privateArchives = privArchives
			u.wakeAlerts = wakeAlerts
			a.capabilityPage(teamID).items = capabilities
			if u.automationBot == automationBot && automationBot != "" && automationsRead {
				autoPage.tasks, autoPage.loaded = automations, true
				if autoPage.historyID == historyID {
					autoPage.history, autoPage.historyOwner = autoHistory, historyID
				}
			}
			if u.groupOpen == groupID {
				u.groupPosts = posts
				u.groupUnresolved = unresolved
				u.groupUnresolvedOwner = teamID + "\x00" + groupID
				u.goal = goal
				u.handoffs = handoffs
				u.goalDeliveries = goalDeliveries
			}
			if a.sessionManager != nil {
				for _, ch := range a.sessionManager.All() {
					for _, b := range bots {
						ch.UpdateTeamBot(b)
					}
				}
			}
			u.actor = ""
			for _, b := range bots {
				if b.Role == "main" {
					u.actor = b.ID
					break
				}
			}
			if a.sessionManager != nil {
				for _, ch := range a.sessionManager.All() {
					ch.SetTeamMainActor(teamID, u.actor)
				}
			}
			if success != nil {
				success()
			}
			if u.refreshPending {
				u.refreshPending = false
				a.teamOperation(u.teamID, nil, nil, false, u.err != "")
			}
			a.invalidate()
		})
	}
	if u.work != nil {
		u.work(job)
	} else {
		go job()
	}
}

func (a *App) refreshTeam() { a.teamJob(a.teamUI.teamID, nil, nil) }

func (a *App) refreshTeamAfterRun() {
	if a.teamUI.busy {
		a.teamUI.refreshPending = true
		return
	}
	a.refreshTeam()
}

// Context routes cannot replace the active team while another operation owns
// its snapshot. A cross-team route clears the old roster before loading, so a
// failed read cannot present one team's members as another team's data.
func (a *App) beginTeamContextRoute(b team.Context) bool {
	u := &a.teamUI
	if u.busy {
		for _, ch := range a.openChats() {
			if ch != nil && b.SessionID != "" && ch.SessionID() == b.SessionID {
				ch.SetStatusError(errors.New("团队正在处理其他操作，请稍后重试。"))
				break
			}
		}
		return false
	}
	if u.teamID != b.Team {
		u.bots, u.groups, u.actor, u.selected = nil, nil, "", ""
		u.loaded = false
	}
	u.teamID = b.Team
	return true
}

func (a *App) openTeamGroupFromChat(b team.Context) {
	origin := a.teamRouteSnapshot()
	if !a.beginTeamContextRoute(b) {
		return
	}
	a.pushTeamRouteFrame(origin)
	a.showTeamGroup(b.Conversation)
	a.refreshTeamAfterRun()
}

func (a *App) openTeamBot(b team.Bot) {
	a.openTeamBotThen(b, nil)
}

func (a *App) openTeamBotThen(b team.Bot, shown func(*chat.Chat)) {
	if a.teamUI.busy || a.sessionManager == nil {
		return
	}
	origin := a.teamNavigationOrigin()
	var binding team.Context
	var run team.Run
	a.teamJob(b.Team, func(ctx context.Context, s *team.Store) error {
		var err error
		binding, err = s.DirectContext(ctx, b.Team, b.ID, b.ID)
		if err != nil {
			return err
		}
		run, err = s.LatestContextRun(ctx, b.Team, b.ID, binding.ID)
		return err
	}, func() {
		if !origin.currentAfterTeamRead(a, b.Team) {
			return
		}
		ch, err := a.sessionManager.OpenTeam(binding, b.ID, run)
		if err != nil {
			a.teamUI.err = err.Error()
			return
		}
		a.attachBotSessionSettings(ch, binding.Team, binding.Bot)
		ch.SetTeamMainActor(binding.Team, a.teamUI.actor)
		a.showExistingOrManagedSession(ch)
		if shown != nil && a.nav == "chat" && (a.chat == ch || a.split && a.chats[1] == ch) {
			shown(ch)
		}
	})
}

func (a *App) showOrdinaryChat() {
	if a.chat != nil && a.chat.IsTeam() && a.sessionManager != nil {
		target := a.projectChats[a.projectRoot]
		if target == nil || target.IsTeam() {
			target = a.sessionManager.Open(a.projectRoot, "", nil)
		}
		a.showManagedSession(nil, target)
	}
	a.nav = "chat"
}

func botState(b team.Bot) string {
	switch b.RunState {
	case "accepted":
		return "等待运行"
	case "running":
		return "运行中"
	case "cancelling":
		return "正在停止"
	case "interrupted", "needs_attention":
		return "结果待确认"
	case "failed":
		return "上次运行失败"
	case "cancelled":
		return "已停止"
	case "abandoned":
		return "已人工结束"
	case "succeeded":
		return "已完成"
	default:
		return "尚未运行"
	}
}

func (a *App) editTeamBot(b team.Bot) {
	a.teamUI.avatarOpen, a.teamUI.modelOpen, a.teamUI.modelQuery = false, false, ""
	a.teamUI.selected, a.teamUI.draft, a.teamUI.mode, a.teamUI.deleteID = b.ID, b, "edit", ""
	a.teamUI.role = 0
	if b.Role == "main" {
		a.teamUI.role = 1
	}
	a.teamUI.err = ""
}

func (a *App) newTeamBot(provision bool) {
	u := &a.teamUI
	u.avatarOpen, u.modelOpen, u.modelQuery = false, false, ""
	u.draft = team.Bot{Team: u.teamID, ID: rand.Text(), Role: "member", ProjectRoot: a.projectRoot}
	u.mode, u.role, u.deleteID, u.err = "create", 0, "", ""
	if provision {
		u.mode = "provision"
		u.draft.Team = rand.Text()
		u.draft.Name = "Main"
		u.draft.Role = "main"
		u.role = 1
	}
}

func (a *App) saveTeamBot() {
	u := &a.teamUI
	b, actor, mode, name, copyID := u.draft, u.actor, u.mode, u.teamName, u.copyID
	// Match the repository's stored name before applying the shared limit.
	b.Name = strings.TrimSpace(b.Name)
	b.Role = "member"
	if u.role == 1 {
		b.Role = "main"
	}
	if strings.TrimSpace(b.Name) == "" || strings.TrimSpace(b.ProjectRoot) == "" {
		u.err = "请填写 Bot 名称与绝对工作目录。"
		return
	}
	if message := botNameError(b.Name); message != "" {
		u.err = message
		return
	}
	if mode == "provision" && strings.TrimSpace(name) == "" {
		u.err = "请填写团队名称。"
		return
	}
	a.teamJob(b.Team, func(ctx context.Context, s *team.Store) error {
		switch mode {
		case "provision":
			return s.Provision(ctx, name, b)
		case "create":
			return s.CreateBot(ctx, actor, b)
		case "edit":
			return s.UpdateBot(ctx, actor, b)
		case "copy":
			return s.CopyBot(ctx, b.Team, actor, b.ID, b.Revision, copyID, b.Name)
		default:
			return errors.New("没有可保存的 Bot 草稿")
		}
	}, func() {
		if u.mode == "copy" && u.copySource != nil {
			a.restoreTeamForm(u.copySource)
			u.recordFocus = "team-copy"
			return
		}
		u.mode, u.deleteID, u.tab = "", "", 0
		u.draft = team.Bot{}
		u.recordFocus = "team-bot-new"
		if strings.Contains(strings.ToLower(b.Name+" "+b.Instructions+" "+b.Model), strings.ToLower(strings.TrimSpace(u.query))) {
			u.recordFocus = "team-edit-" + b.ID
		}
	})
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

func (a *App) teamBotForm(c *ui.Context) {
	u := &a.teamUI
	title := map[string]string{"provision": "创建团队与 Main", "create": "创建 Bot", "edit": "Bot 详情", "copy": "复制 Bot 配置"}[u.mode]
	// teamSubpage owns busy disabling; nested disabling compounds opacity.
	ui.Column(c).FillWidth().Gap(theme.Space4).Children(func() {
		ui.Text(c, title).FontSize(theme.FontSection).FontWeight(theme.WeightLabel).TextColor(a.pal.Text)
		if u.mode == "provision" {
			a.settingsListSection(c, "团队", func() {
				a.settingsGroupedRow(c, func() { a.teamField(c, "团队名称", &u.teamName, "") })
			})
		}
		a.settingsListSection(c, "资料", func() {
			a.settingsGroupedRow(c, func() { a.teamField(c, "Bot 名称", &u.draft.Name, "") })
			if u.mode != "copy" {
				a.settingsGroupedRow(c, func() {
					ui.Row(c).FillWidth().Gap(theme.Space3).AlignItems(ui.End).Wrap().Children(func() {
						a.teamAvatarPicker(c)
						ui.Box(c).Grow(1).MinWidth(160).Children(func() {
							a.teamField(c, "职责头衔（选填）", &u.draft.RoleTitle, "例如：前端工程师")
						})
					})
				})
			}
		})
		if u.mode != "copy" {
			a.settingsListSection(c, "模型", func() {
				a.settingsGroupedRow(c, func() { a.teamModelPicker(c) })
			})
			a.settingsListSection(c, "工作文件夹", func() {
				a.settingsGroupedRow(c, func() {
					a.teamProjectRootField(c, &u.draft.ProjectRoot, u.mode == "edit" && u.draft.Contexts > 0)
				})
			})
			a.settingsListSection(c, "说明", func() {
				a.settingsGroupedRow(c, func() {
					ui.Column(c).FillWidth().Gap(theme.Space2).Children(func() {
						ui.Text(c, "角色说明").FontSize(theme.FontSecondary).TextColor(a.pal.Text)
						inst := ui.TextArea(c, &u.draft.Instructions).Label("Bot 角色说明").Placeholder("描述职责、工作方式和交付要求").FillWidth().Height(theme.SettingsHeaderHeight * 2)
						protectIMEEscape(inst)
					})
				})
			})
			if u.mode != "provision" {
				a.settingsListSection(c, "团队角色与隔离", func() {
					a.settingsGroupedRow(c, func() {
						ui.Row(c).FillWidth().Gap(theme.Space3).AlignItems(ui.Center).Wrap().Children(func() {
							if segmented(c, &u.role, "普通 Bot", "Main") && u.role == 1 {
								u.draft.Private = false
							}
							if u.role == 0 {
								a.namedCheckbox(c.Key("bot-private"), &u.draft.Private, "私密 Bot（目录隔离）")
							}
							a.namedCheckbox(c.Key("bot-pinned"), &u.draft.Pinned, "侧栏置顶")
						})
					})
				})
			}
		} else {
			a.settingsNote(c, "复制形象、模型、工作目录、角色说明和已分配能力引用；新 Bot 默认为普通成员，不复制历史、记忆或凭据内容。", a.pal.Muted)
		}
		if u.mode == "edit" {
			a.settingsListSection(c, "管理", func() {
				a.settingsGroupedRow(c, func() {
					ui.Column(c).FillWidth().Gap(theme.Space2).Children(func() {
						a.settingsNote(c, fmt.Sprintf("%s · %d 个专属会话", botState(u.draft), u.draft.Contexts), a.pal.Muted)
						ui.Row(c).FillWidth().Gap(theme.Space2).Children(func() {
							copy := a.settingsAction(c, "team-copy", "复制配置", settingsNeutral, u.actor == "")
							a.teamRecordRefocus("team-copy", copy)
							if copy.Clicked() {
								a.startBotCopy()
							}
							remove := a.settingsAction(c, "team-delete", "删除 Bot", settingsDanger, u.actor == "")
							a.teamRecordRefocus("team-delete", remove)
							if remove.Clicked() {
								u.deleteID = u.draft.ID
							}
						})
						if u.deleteID != "" {
							a.settingsNote(c, "仅可删除尚未建立专属会话的 Bot；不会删除工作目录文件。此操作不可撤销。", a.pal.Danger)
							ui.Row(c).Gap(theme.Space2).Children(func() {
								if a.settingsAction(c, "team-delete-cancel", "保留 Bot", settingsNeutral, false).Clicked() {
									u.deleteID = ""
								}
								if a.teamFormAction(c, "team-delete-confirm", "确认删除", settingsDanger, false) {
									a.deleteTeamBot()
								}
							})
						}
					})
				})
			})
		}
		ui.Row(c).FillWidth().Gap(theme.Space2).Children(func() {
			ui.Box(c).Grow(1)
			if a.settingsAction(c, "team-form-cancel", "取消", settingsNeutral, false).Clicked() {
				a.leaveTeamForm(false)
			}
			if a.teamFormAction(c, "team-form-save", "保存", settingsPrimary, u.mode != "provision" && u.actor == "") {
				a.saveTeamBot()
			}
		})
	})
}

func (a *App) teamField(c *ui.Context, label string, value *string, placeholder string) ui.Element {
	var input ui.Element
	ui.Column(c).FillWidth().Gap(theme.Space1).Children(func() {
		ui.Text(c, label).FontSize(theme.FontSecondary).TextColor(a.pal.Text)
		input = ui.TextInput(c, value).Label("编辑" + label).Placeholder(placeholder).FillWidth()
		protectIMEEscape(input)
	})
	return input
}

// The repository fixes a Bot's working directory once a context exists.
// Expose that constraint before editing instead of rejecting it only on save.
func (a *App) teamProjectRootField(c *ui.Context, value *string, locked bool) {
	ui.Column(c).FillWidth().Gap(theme.Space1).Children(func() {
		ui.Text(c, "Bot 工作目录").FontSize(theme.FontSecondary).TextColor(a.pal.Text)
		input := ui.TextInput(c, value).Label("编辑Bot 工作目录").Placeholder("绝对路径；创建专属会话后固定").FillWidth().Disabled(locked)
		protectIMEEscape(input)
		if locked {
			a.settingsNote(c, "已有专属会话，工作目录不可修改。", a.pal.Muted).Label("Bot 工作目录已固定")
		}
	})
}

func (a *App) startBotCopy() {
	u := &a.teamUI
	// Start from persisted source, never from an unsaved edit draft.
	for _, b := range u.bots {
		if b.ID == u.draft.ID {
			u.copySource = a.captureTeamForm()
			u.draft = b
			u.draft.Name = suggestedBotName(b.Name, " 副本")
			u.mode, u.deleteID, u.err, u.formActionFocus = "copy", "", "", ""
			u.copyID = rand.Text()
			return
		}
	}
}

func (a *App) deleteTeamBot() {
	u := &a.teamUI
	b, actor := u.draft, u.actor
	a.teamJob(b.Team, func(ctx context.Context, s *team.Store) error {
		return s.DeleteBot(ctx, b.Team, actor, b.ID, b.Revision)
	}, func() {
		u.mode, u.deleteID, u.selected = "", "", ""
		u.draft = team.Bot{}
		u.recordFocus = "team-bot-new"
	})
}
