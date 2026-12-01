package app

import (
	"context"
	"crypto/rand"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"sable/internal/team"
	"sable/internal/theme"
)

type botAutomationPage struct {
	tasks                       []team.BotAutomation
	history                     []team.AutomationDelivery
	historyID, historyOwner     string
	archiveID, cancelID, reason string
	creating                    bool
	draft                       automationDraft
	editing                     team.BotAutomation
	runKeys                     map[string]string
	loaded                      bool
	refocus                     bool
}

func (a *App) botAutomationPage() *botAutomationPage {
	u := &a.teamUI
	if u.automationPages == nil {
		u.automationPages = map[string]*botAutomationPage{}
	}
	key := u.teamID + "/" + u.automationBot
	if u.automationPages[key] == nil {
		u.automationPages[key] = &botAutomationPage{draft: automationDraft{minutes: 60, dayOfMonth: 1}, runKeys: map[string]string{}}
	}
	return u.automationPages[key]
}

func (a *App) openBotAutomations(b team.Bot) {
	if a.teamUI.busy {
		return
	}
	a.teamUI.selected = b.ID
	a.pushTeamRoute()
	a.teamUI.runPage, a.teamUI.goalArchive = nil, nil
	a.teamUI.capabilityBot = ""
	a.teamUI.automationReturnChat = nil
	a.teamUI.automationReturnFocus = nil
	a.teamUI.teamID, a.teamUI.automationBot, a.teamUI.groupOpen = b.Team, b.ID, ""
	a.nav = "team"
	a.requestTeamAsyncFocus("bot-auto-refresh")
	a.refreshTeam()
}

// A route entered from details stays in that Chat's container. Other entry
// points use the team page and retain the originating chat layout for Back.
func (a *App) openBotAutomationsFromChat(b team.Context) {
	origin := a.teamRouteSnapshot()
	if !a.beginTeamContextRoute(b) {
		return
	}
	a.pushTeamRouteFrame(origin)
	a.teamUI.runPage, a.teamUI.goalArchive = nil, nil
	a.teamUI.automationReturnChat = nil
	a.teamUI.automationReturnFocus = nil
	if a.nav == "chat" {
		for _, view := range a.openChats() {
			if view != nil && b.SessionID != "" && view.SessionID() == b.SessionID {
				a.teamUI.automationReturnChat = view
				a.teamUI.automationReturnFocus = func() { view.RefocusDetailEntry("detail-automation") }
				break
			}
		}
	}
	a.teamUI.automationBot, a.teamUI.capabilityBot, a.teamUI.groupOpen, a.nav = b.Bot, "", "", "team"
	a.embedTeamDetail(a.teamUI.automationReturnChat)
	a.botAutomationPage().historyID = b.AutomationTask
	a.requestTeamAsyncFocus("bot-auto-refresh")
	a.refreshTeamAfterRun()
}

func (a *App) teamAutomationView(c *ui.Context) {
	u, p := &a.teamUI, a.botAutomationPage()
	var bot team.Bot
	for _, b := range u.bots {
		if b.ID == u.automationBot {
			bot = b
		}
	}
	a.teamSubpage(c, "bot-automation-page", "Bot 定时任务页面", func() {
		a.teamSubpageHeader(c, bot, "定时任务", func() {
			back := "返回团队"
			if u.automationReturnChat != nil {
				back = "返回会话"
			}
			if a.teamDetailVisible() {
				back = "返回 Bot 详情"
			}
			if p.creating {
				back = "返回任务列表"
			}
			if a.settingsAction(c, "bot-auto-back", back, settingsNeutral, u.busy).Label(back).Clicked() {
				a.backFromBotAutomation(p)
			}
			if a.teamAsyncAction(c, "bot-auto-refresh", "刷新", settingsNeutral, u.busy).Label("刷新 Bot 定时任务").Clicked() {
				a.refreshTeam()
			}
		})
		a.teamAsyncStatus(c)
		if message := strings.TrimSpace(u.err + "\n" + u.deliveryErr); message != "" {
			a.settingsError(c, "定时任务操作错误", message)
		}
	}, func() {
		// teamSubpage owns disabling; avoid compounding disabled opacity.
		ui.Column(c).FillWidth().Gap(theme.Space3).Children(func() {
			if !p.loaded {
				message := "无法读取 Bot 定时任务，请刷新重试。"
				if u.busy {
					message = "正在读取 Bot 定时任务…"
				}
				a.settingsNote(c, message, a.pal.Muted)
				return
			}
			if p.creating {
				a.botAutomationForm(c, bot, p)
				return
			}
			newLabel := "新建定时任务"
			if p.editing.ID != "" {
				newLabel = "继续编辑任务"
			}
			newButton := a.settingsAction(c, "bot-auto-new", newLabel, settingsPrimary, u.actor == "").Label(newLabel)
			a.teamRecordRefocus("bot-auto-new", newButton)
			a.teamAsyncRefocus("bot-auto-new", newButton)
			if p.refocus && !u.busy {
				newButton.Focus().ScrollIntoView()
				p.refocus = false
			}
			if newButton.Clicked() {
				if p.editing.ID == "" {
					p.editing = team.BotAutomation{Team: bot.Team, Bot: bot.ID, ID: rand.Text(), Enabled: true}
				}
				p.creating = true
				u.err = ""
				u.recordFocus = "bot-auto-name"
			}
			if p.editing.ID != "" && a.settingsAction(c, "bot-auto-discard", "放弃未保存草稿", settingsNeutral, false).Label("放弃未保存的定时任务草稿").Clicked() {
				p.editing = team.BotAutomation{}
				p.draft = automationDraft{minutes: 60, dayOfMonth: 1}
				u.recordFocus = "bot-auto-new"
			}
			a.settingsNote(c, "任务使用此 Bot 的模型和工作目录。写入、Shell 和外部工具按每次运行的任务授权执行；离线错过的时段不会补跑。", a.pal.Muted)
			if len(p.tasks) == 0 {
				a.settingsNote(c, "此 Bot 尚无定时任务。", a.pal.Muted)
			}
			for _, task := range p.tasks {
				a.botAutomationCard(c, p, task)
			}
		})
	}, func() {
		switch {
		case p.cancelID != "":
			u.recordFocus = "bot-auto-cancel-" + p.cancelID
			p.cancelID = ""
		case p.archiveID != "":
			u.recordFocus = "bot-auto-archive-" + p.archiveID
			p.archiveID = ""
		default:
			a.backFromBotAutomation(p)
		}
	})
}

func (a *App) backFromBotAutomation(p *botAutomationPage) {
	u := &a.teamUI
	if u.busy {
		return
	}
	if p.creating {
		p.creating, p.refocus, u.err = false, true, ""
		u.asyncFocus = nil
		return
	}
	botID := u.automationBot
	focus, target := u.automationReturnFocus, u.automationReturnChat
	if !a.popTeamRoute() {
		u.automationBot, u.err = "", ""
		u.automationReturnChat, u.automationReturnFocus = nil, nil
		if target != nil {
			a.showExistingOrManagedSession(target)
		}
	}
	if focus != nil {
		focus()
	} else if a.nav == "team" && u.automationBot == "" {
		u.recordFocus = "team-automations-" + botID
	}
}

func (a *App) botAutomationForm(c *ui.Context, bot team.Bot, p *botAutomationPage) {
	d := &p.draft
	a.settingsListSection(c, "任务配置", func() {
		ui.Column(c).FillWidth().Padding(theme.Space3).Gap(theme.Space3).Children(func() {
			name := a.teamField(c, "定时任务名称", &d.name, "例如：每日项目检查")
			a.teamRecordRefocus("bot-auto-name", name)
			ui.TextArea(c, &d.prompt).Label("Bot 定时任务内容").Placeholder("说明要执行的工作及预期结果").FillWidth().Height(theme.SettingsHeaderHeight * 2)
			a.settingsSegmentSized(c, &d.sched, true, "间隔", "每天", "每周", "每月", "一次")
			a.automationScheduleFields(c, d)
			a.settingsNote(c, "模型和目录来自 Bot 配置；Bot 配置变化后需重新核对并保存此任务。", a.pal.Muted)
			a.automationGrantFields(c, d, true)
			a.settingsNote(c, "每次入队计入限次，包含之后取消的投递；修改授权只影响后续运行。每个任务拥有独立的 Bot 会话与记忆，不写入 Bot 主聊天。", a.pal.Muted)
			ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).Children(func() {
				if a.settingsAction(c, "bot-auto-form-cancel", "返回列表", settingsNeutral, false).Label("返回定时任务列表").Clicked() {
					a.backFromBotAutomation(p)
				}
				if a.teamAsyncAction(c, "bot-auto-save", "保存任务", settingsPrimary, strings.TrimSpace(d.name) == "" || strings.TrimSpace(d.prompt) == "").Label("保存定时任务").Clicked() {
					a.saveBotAutomation(bot, p)
				}
			})
		})
	})
}

func (a *App) saveBotAutomation(bot team.Bot, p *botAutomationPage) {
	draft := p.draft
	draft.projectRoot = bot.ProjectRoot
	draft.model = bot.Model
	spec, err := automationTaskFromDraft(draft, bot.ProjectRoot)
	if err != nil {
		a.teamUI.err = err.Error()
		return
	}
	task := p.editing
	task.Spec = spec
	actor := a.teamUI.actor
	a.teamJob(task.Team, func(ctx context.Context, s *team.Store) error {
		_, err := s.SaveBotAutomation(ctx, actor, task, time.Now())
		return err
	}, func() {
		p.creating = false
		p.editing = team.BotAutomation{}
		p.draft = automationDraft{minutes: 60, dayOfMonth: 1}
		a.finishTeamAsyncFocus("bot-auto-edit-" + task.ID)
		a.wakeGroupDeliveries()
	})
}

func (a *App) botAutomationCard(c *ui.Context, p *botAutomationPage, task team.BotAutomation) {
	u := &a.teamUI
	ui.Column(c.Key("bot-auto-card-"+task.ID)).FillWidth().Padding(theme.Space3).Gap(theme.Space2).Radius(theme.RadiusCard).Background(a.pal.Card).Border(theme.BorderHairline, a.pal.Hairline).Children(func() {
		state := "已暂停"
		if task.Enabled {
			state = "已开启"
		} else if !task.Paused {
			state = "已结束"
		}
		if task.Archived {
			state = "已归档"
		}
		if task.MissedSince > 0 || task.Attention != "" {
			state = "需要处理"
		}
		a.settingsNote(c, task.Spec.Name+" · "+state, a.pal.Text)
		if task.LastState != "" {
			last := teamRunLabel(task.LastState)
			if task.LastState == "pending" {
				last = "等待投递"
			}
			a.settingsNote(c, "最近一次："+last, a.pal.Muted)
		}
		a.settingsNote(c, task.Spec.Prompt, a.pal.Text)
		if task.Enabled && !task.NextDue.IsZero() {
			a.settingsNote(c, "下次 "+task.NextDue.In(time.Local).Format("01-02 15:04"), a.pal.Muted)
		}
		if task.Spec.MaxRuns > 0 {
			a.settingsNote(c, fmt.Sprintf("已入队 %d / %d 次", task.Admitted, task.Spec.MaxRuns), a.pal.Muted)
		}
		if task.MissedSince > 0 {
			actor := u.actor
			a.settingsNote(c, "有遗漏的周期任务。最早遗漏："+time.UnixMilli(task.MissedSince).In(time.Local).Format("2006-01-02 15:04")+"。可合并补跑一次，或跳过遗漏。", a.pal.Muted).Wrap()
			for _, run := range []bool{true, false} {
				label := "跳过遗漏"
				if run {
					label = "补跑一次"
				}
				if a.teamAsyncAction(c, "missed-"+task.ID+label, label, settingsNeutral, false).Label(label + " " + task.Spec.Name).Clicked() {
					a.teamJob(task.Team, func(ctx context.Context, s *team.Store) error {
						return s.DecideMissedAutomation(ctx, task.Team, actor, task.ID, task.MissedSince, run, time.Now())
					}, func() { a.wakeGroupDeliveries() })
				}
			}
		}
		if task.Attention != "" {
			a.settingsNote(c, task.Attention, a.pal.Danger)
		}
		ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).Children(func() {
			if !task.Archived {
				edit := a.settingsAction(c, "bot-auto-edit-"+task.ID, "编辑", settingsNeutral, p.editing.ID != "").Label("编辑定时任务 " + task.Spec.Name)
				a.teamAsyncRefocus("bot-auto-edit-"+task.ID, edit)
				if edit.Clicked() {
					p.editing = task
					p.draft = automationDraftFromTask(task.Spec)
					p.creating = true
					u.recordFocus = "bot-auto-name"
					u.err = ""
				}
				action, label := "pause", "暂停"
				if task.Paused || !task.Enabled {
					action, label = "resume", "启用"
				}
				if a.teamAsyncAction(c, "bot-auto-toggle-"+task.ID, label, settingsNeutral, false).Label(label + "定时任务 " + task.Spec.Name).Clicked() {
					a.changeBotAutomation(task, action)
				}
				if a.teamAsyncAction(c, "bot-auto-run-"+task.ID, "立即运行", settingsNeutral, false).Label("立即运行定时任务 " + task.Spec.Name).Clicked() {
					if p.runKeys[task.ID] == "" {
						p.runKeys[task.ID] = rand.Text()
					}
					key, actor := p.runKeys[task.ID], u.actor
					a.teamJob(task.Team, func(ctx context.Context, s *team.Store) error {
						_, err := s.QueueBotAutomation(ctx, task.Team, actor, task.ID, key, time.Now())
						return err
					}, func() { delete(p.runKeys, task.ID); a.wakeGroupDeliveries() })
				}
				archiveLabel := map[bool]string{true: "确认归档", false: "归档"}[p.archiveID == task.ID]
				archive := a.settingsAction(c, "bot-auto-archive-"+task.ID, archiveLabel, settingsNeutral, false).Label(archiveLabel + "定时任务 " + task.Spec.Name)
				a.teamRecordRefocus("bot-auto-archive-"+task.ID, archive)
				a.teamAsyncRefocus("bot-auto-archive-"+task.ID, archive)
				if archive.Clicked() {
					if p.archiveID != task.ID {
						p.archiveID = task.ID
						u.err = ""
					} else {
						a.requestTeamAsyncFocus("bot-auto-archive-" + task.ID)
						a.changeBotAutomation(task, "archive")
					}
				}
				if p.archiveID == task.ID && a.settingsAction(c, "bot-auto-archive-cancel", "取消归档", settingsNeutral, false).Label("取消归档定时任务 "+task.Spec.Name).Clicked() {
					p.archiveID = ""
					u.recordFocus = "bot-auto-archive-" + task.ID
				}
			}
			if a.teamAsyncAction(c, "bot-auto-history-"+task.ID, "运行记录", settingsNeutral, false).Label("查看定时任务运行记录 " + task.Spec.Name).Clicked() {
				if p.historyID == task.ID {
					p.historyID = ""
					p.history = nil
					p.historyOwner = ""
				} else {
					p.historyID = task.ID
					a.refreshTeam()
				}
			}
		})
		if p.historyID == task.ID {
			if p.historyOwner != task.ID {
				message := "无法读取运行记录，请刷新重试。"
				if u.busy {
					message = "正在读取运行记录…"
				}
				a.settingsNote(c, message, a.pal.Muted)
				return
			}
			if len(p.history) == 0 {
				a.settingsNote(c, "尚无投递或运行记录。", a.pal.Muted)
			}
			for _, d := range p.history {
				a.botAutomationHistoryRow(c, p, d)
			}
		}
	})
}

func (a *App) changeBotAutomation(task team.BotAutomation, action string) {
	actor := a.teamUI.actor
	p := a.botAutomationPage()
	a.teamJob(task.Team, func(ctx context.Context, s *team.Store) error {
		return s.SetBotAutomationState(ctx, task.Team, actor, task.ID, task.Revision, action, time.Now())
	}, func() {
		p.archiveID = ""
		if action == "archive" {
			a.finishTeamAsyncFocus("bot-auto-history-" + task.ID)
		}
		a.wakeGroupDeliveries()
	})
}

func (a *App) botAutomationHistoryRow(c *ui.Context, p *botAutomationPage, d team.AutomationDelivery) {
	state := teamRunLabel(d.Outcome)
	if d.State == "pending" {
		state = "等待投递"
	}
	if d.State == "cancelled" {
		state = "投递已取消"
	}
	ui.Column(c.Key(d.ID)).FillWidth().Gap(theme.Space2).Children(func() {
		kind := "定时"
		if d.Manual {
			kind = "手动"
		}
		when := d.CreatedAt.In(time.Local).Format("01-02 15:04")
		a.settingsNote(c, when+" · "+kind+" · "+state, a.pal.Text)
		if d.CancelRequested {
			a.settingsNote(c, "取消意图："+d.Reason+"；运行结果以记录的实际终态为准。", a.pal.Muted)
		}
		ui.Row(c).Wrap().Gap(theme.Space2).Children(func() {
			label := "查看" + when + " " + kind + "运行的会话"
			if recordedTeamRun(d.Outcome) {
				label = "查看" + when + " " + kind + "运行记录"
			}
			result := a.settingsAction(c, "bot-auto-result-"+d.ID, teamRunActionLabel(d.Outcome, "查看会话"), settingsNeutral, d.Run == "" || a.sessionManager == nil).Label(label)
			a.teamRecordRefocus("bot-auto-result-"+d.ID, result)
			if result.Clicked() {
				a.openGroupDelivery(team.GroupDelivery{Team: d.Team, Context: d.Context, Run: d.Run}, "bot-auto-result-"+d.ID)
			}
			canCancel := d.State == "pending" || d.Outcome == "accepted" || d.Outcome == "running" || d.Outcome == "interrupted" || d.Outcome == "needs_attention"
			if canCancel && !d.CancelRequested {
				cancel := a.settingsAction(c, "bot-auto-cancel-"+d.ID, "取消本次", settingsNeutral, false).Label("取消" + when + " " + kind + "运行")
				a.teamRecordRefocus("bot-auto-cancel-"+d.ID, cancel)
				if cancel.Clicked() {
					p.cancelID = d.ID
				}
			}
		})
		if p.cancelID == d.ID && !d.CancelRequested {
			a.teamField(c, "取消定时任务理由", &p.reason, "说明停止本次任务的原因")
			ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).Children(func() {
				if a.settingsAction(c, "bot-auto-keep", "继续执行", settingsNeutral, false).Label("继续执行定时任务").Clicked() {
					p.cancelID = ""
					a.teamUI.recordFocus = "bot-auto-cancel-" + d.ID
				}
				if a.teamAsyncAction(c, "bot-auto-confirm-cancel", "确认取消本次", settingsPrimary, strings.TrimSpace(p.reason) == "").Label("确认取消本次定时任务").Clicked() {
					actor, reason := a.teamUI.actor, p.reason
					a.teamJob(d.Team, func(ctx context.Context, s *team.Store) error {
						return s.CancelAutomationDelivery(ctx, d.Team, actor, d.ID, reason)
					}, func() {
						p.cancelID, p.reason = "", ""
						a.finishTeamAsyncFocus("bot-auto-history-" + d.Task)
						a.wakeGroupDeliveries()
					})
				}
			})
		}
	})
}
