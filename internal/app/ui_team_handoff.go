package app

import (
	"context"
	"github.com/egoist/mygo/ui"
	"sable/internal/chat"
	"sable/internal/team"
	"sable/internal/theme"
	"sable/internal/whale"
	"strings"
)

func groupHandoffStatus(work team.Handoff, views map[groupRunKey]*chat.Chat) (string, team.GroupDelivery) {
	state := "等待投递"
	if work.State == "cancelled" {
		state = "已取消等待"
	} else if work.State == "settled" {
		state = "已结算 · " + teamRunLabel(work.Outcome)
	} else if work.Run != "" {
		state = teamRunLabel(work.Outcome)
		if work.Outcome == "succeeded" || work.Outcome == "failed" {
			state = "等待子任务回传"
		}
	}
	delivery := team.GroupDelivery{Team: work.Team, Context: work.Context, Bot: work.Target, Run: work.Run, State: "pending", Outcome: work.Outcome}
	if work.Run != "" {
		delivery.State = "accepted"
	}
	if work.State == "open" && (work.Outcome == "succeeded" || work.Outcome == "failed") {
		delivery.State, delivery.Run = "pending", ""
	}
	if work.State == "cancelled" || work.State == "settled" {
		delivery.State, delivery.Run = "cancelled", ""
	}
	if delivery.Run != "" {
		if view := views[groupRunKey{delivery.Team, delivery.Context, delivery.Run}]; view != nil {
			if view.AwaitingUser() {
				state = "等待处理"
			} else if view.AwaitingRunReconciliation() {
				state = "结果待确认"
			}
		}
	}
	return state, delivery
}

// Shared native focus/hover/press. Mutations disable while busy; cancellation
// requires a reason, and navigation/errors preserve the group-specific draft.
func (a *App) teamHandoffPanel(c *ui.Context) {
	u, d := &a.teamUI, a.groupComposer()
	views := a.groupRunViews()
	bots := make(map[string]team.Bot, len(u.bots))
	for _, b := range u.bots {
		bots[b.ID] = b
	}
	name := func(id string) string {
		for _, b := range u.bots {
			if b.ID == id {
				return b.Name
			}
		}
		return "已移除成员"
	}
	ui.Scroll(c.Key("handoff-panel-" + u.groupOpen)).Scrollbars(false).TrackScroll(a.teamPageScroll("handoff")).Label("协作交接记录").FillWidth().Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).FillWidth().Gap(theme.Space3).Disabled(u.busy).Children(func() {
			if len(u.handoffs) == 0 {
				a.settingsNote(c, "暂无交接。成员运行时可把任务交给同群成员；同批子任务结束后统一回传，请求者继续处理。", a.pal.Muted)
			}
			for _, work := range u.handoffs {
				ui.Column(c.Key(work.ID)).FillWidth().Padding(theme.Space3).Gap(theme.Space2).Radius(theme.RadiusCard).Background(a.pal.Card).Border(theme.BorderHairline, a.pal.Hairline).Children(func() {
					state, delivery := groupHandoffStatus(work, views)
					ui.Row(c).FillWidth().Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
						whale.View(c, whale.Options{Look: teamLook(bots[work.Target]), Size: theme.SessionAvatarSize, State: groupDeliveryAvatarState(delivery, views), Motion: a.botMotion, Live: true, Pet: true, ID: work.Team + "\x00" + work.Target})
						ui.Text(c, name(work.From)+" → "+name(work.Target)+" · "+state).FontSize(theme.FontCaption).TextColor(a.pal.Text).Grow(1).MinWidth(0).Wrap()
					})
					a.settingsNote(c, work.Message, a.pal.Text)
					if work.Parent != "" {
						for _, parent := range u.handoffs {
							if parent.ID == work.Parent {
								a.settingsNote(c, "承接 "+name(parent.From)+" → "+name(parent.Target)+" 的任务", a.pal.Muted)
							}
						}
					}
					if work.Reason != "" {
						a.settingsNote(c, work.Reason, a.pal.Muted)
					}
					if work.State == "cancelled" && (work.Outcome == "succeeded" || work.Outcome == "failed" || work.Outcome == "cancelled") {
						a.settingsNote(c, "已记录运行终态；取消的等待不会被迟到结果重新结算。", a.pal.Muted)
					}
					if work.ReturnState != "" {
						label := teamRunLabel(work.ReturnState)
						switch work.ReturnState {
						case "waiting":
							label = "等待全部子任务结算"
						case "pending":
							label = "等待投递回传"
						case "cancelled":
							label = "回传已取消"
						}
						a.settingsNote(c, "回传："+label, a.pal.Muted)
					}
					ui.Row(c).FillWidth().Gap(theme.Space2).Wrap().Children(func() {
						result := a.settingsAction(c, "handoff-result-"+work.ID, teamRunActionLabel(work.Outcome, "查看任务会话"), settingsNeutral, u.busy || work.Run == "" || a.sessionManager == nil)
						a.teamRecordRefocus("handoff-result-"+work.ID, result)
						if result.Clicked() {
							a.openGroupDelivery(team.GroupDelivery{Team: work.Team, Context: work.Context, Run: work.Run}, "handoff-result-"+work.ID)
						}
						source := a.settingsAction(c, "handoff-source-"+work.ID, teamRunActionLabel(work.ReturnState, "查看回传会话"), settingsNeutral, u.busy || work.ReturnRun == "" || a.sessionManager == nil)
						a.teamRecordRefocus("handoff-source-"+work.ID, source)
						if source.Clicked() {
							a.openGroupDelivery(team.GroupDelivery{Team: work.Team, Context: work.ReturnContext, Run: work.ReturnRun}, "handoff-source-"+work.ID)
						}
						if work.State == "open" {
							button := a.settingsAction(c, "handoff-cancel-"+work.ID, "取消交接", settingsNeutral, u.busy)
							a.groupRouteRefocus("handoff-cancel-"+work.ID, button)
							if button.Clicked() {
								d.handoffCancelID = work.ID
							}
						}
					})
					if d.handoffCancelID == work.ID && work.State == "open" {
						a.teamField(c, "取消交接理由", &d.handoffReason, "说明不再等待的原因")
						ui.Row(c).FillWidth().Gap(theme.Space2).Wrap().Children(func() {
							if a.settingsAction(c, "handoff-keep", "继续等待", settingsNeutral, u.busy).Clicked() {
								d.handoffCancelID = ""
							}
							if a.settingsAction(c, "handoff-cancel-confirm", "确认取消交接", settingsPrimary, u.busy || strings.TrimSpace(d.handoffReason) == "").Clicked() {
								a.cancelTeamHandoff(work, d.handoffReason)
							}
						})
					}
				})
			}
		})
	})
}

func (a *App) cancelTeamHandoff(work team.Handoff, reason string) {
	actor := a.teamUI.actor
	draft := a.groupComposer()
	a.teamJob(work.Team, func(ctx context.Context, s *team.Store) error {
		if err := s.CancelHandoff(ctx, work.Team, actor, work.Group, work.ID, reason); err != nil {
			return err
		}
		a.wakeGroupDeliveries()
		return nil
	}, func() { draft.handoffCancelID, draft.handoffReason = "", "" })
}
