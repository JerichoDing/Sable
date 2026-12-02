package app

import (
	"context"
	"errors"
	"time"

	"github.com/egoist/mygo/ui"
	"sable/internal/business"
	"sable/internal/chat"
	"sable/internal/team"
)

type teamUIState struct {
	wakeAlerts                                  []team.WakeAlert
	runPage                                     *teamRunPage
	goalArchive                                 *teamGoalArchive
	recordReturn                                *teamRecordReturn
	recordFocus                                 string
	groupNotice                                 string // last archive result, shown above the group list
	groupArchiveConfirm                         bool
	privateReleaseID                            string
	pageScrolls                                 map[string]*ui.ScrollState
	formBaseline                                *teamFormDraft
	formDiscard, formRefocus                    bool
	formDrafts                                  map[string]*teamFormDraft
	formActionFocus                             string
	asyncFocus                                  *teamAsyncFocus
	copyDraft                                   *team.Bot
	copyOpen                                    bool
	detailChat                                  *chat.Chat
	routes                                      business.RouteHistory[teamRouteFrame]
	groupRouteFocus                             string
	capabilityBot                               string
	capabilityReturnChat                        *chat.Chat
	capabilitySaved                             func(int64, team.Bot)
	capabilityReturnFocus                       func()
	capabilityTarget                            team.Bot
	capabilityPages                             map[string]*capabilityPage
	automationBot                               string
	automationReturnChat                        *chat.Chat
	automationReturnFocus                       func()
	automationPages                             map[string]*botAutomationPage
	deliveryErr                                 string
	groupOpen                                   string
	groupExpanded                               string
	groupPreview                                groupInlinePreview
	teamDetailReveal                            bool
	groupActivityOpen                           bool
	groupActivityHadFocus, groupComposerRefocus bool
	groupActivityOwner                          string
	groupPosts                                  []team.GroupPost
	// groupFloor is the oldest loaded sequence once the user pages back; 0
	// means only the newest page is shown. Refresh reloads from the floor so
	// new posts never push already loaded ones out of the window.
	groupFloor                                                            int64
	groupHasOlder                                                         bool
	groupOlderErr, groupAnchor                                            string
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

	// Tests can run the same jobs through a deterministic UI queue.
	work func(func())
}

func teamMessage(err error) string { return business.TranslateTeamError(err) }

// teamJob snapshots inputs at the caller, serializes writes/refreshes and only
// publishes on the UI dispatcher. A failed mutation never clears its draft.
func (a *App) teamJob(teamID string, action func(context.Context, *team.Store) error, success func()) {
	a.teamOperation(teamID, action, success, true, false, false)
}

// These form completions depend only on the committed write, not on the
// subsequent roster read. Finish them even if that read fails so a saved
// create or delete cannot be accidentally submitted a second time.
func (a *App) teamSavedJob(teamID string, action func(context.Context, *team.Store) error, success func()) {
	a.teamOperation(teamID, action, success, true, false, true)
}
func (a *App) teamReadJob(teamID string, action func(context.Context, *team.Store) error, success func()) {
	a.teamOperation(teamID, action, success, false, false, false)
}
func (a *App) teamOperation(teamID string, action func(context.Context, *team.Store) error, success func(), mutation, preserveError, finishOnCommit bool) {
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
	floor := u.groupFloor
	if groupID != u.groupOpen {
		floor = 0
	}
	hasOlder := false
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
								posts, hasOlder, err = s.GroupPostsPage(ctx, teamID, b.ID, groupID, team.GroupPostQuery{Since: floor, Limit: groupPostPageSize})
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
				if (err == nil || mutated && finishOnCommit) && success != nil {
					success()
				}
				if err != nil {
					message := teamMessage(err)
					if mutated {
						message = "操作已保存，但团队状态刷新失败：" + message
					}
					a.showActionError(errors.New(message))
				}
				if u.refreshPending {
					u.refreshPending = false
					a.refreshTeamAfterRun()
				}
				a.invalidate()
				return
			}
			if err != nil {
				if mutated && finishOnCommit && success != nil {
					success()
				}
				message := teamMessage(err)
				if priorError != "" {
					message = priorError + "；状态刷新失败：" + message
				}
				u.err = message
				if mutated {
					u.err = "操作已保存，但刷新失败；请刷新列表确认。" + u.err
				}
				if a.settingsOpen || a.nav != "team" && !a.teamDetailVisible() {
					a.showActionError(errors.New(u.err))
				}
				if u.refreshPending {
					u.refreshPending = false
					a.teamOperation(u.teamID, nil, nil, false, true, false)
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
				u.groupPosts, u.groupHasOlder = posts, hasOlder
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
			if u.groupPreview.team == teamID && u.groupPreview.group == u.groupExpanded {
				u.groupPreview.stale = true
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
				a.teamOperation(u.teamID, nil, nil, false, u.err != "", false)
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
	if a.teamUI.groupPreview.group != "" {
		a.teamUI.groupPreview.stale = true
	}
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
