package app

import (
	"context"
	"crypto/rand"
	"fmt"
	"github.com/egoist/mygo/ui"
	"sable/internal/protocol"
	"sable/internal/team"
	"sable/internal/theme"
	"sable/internal/whale"
	"strings"
)

func teamGoalStateLabel(state string) string {
	labels := map[string]string{"draft": "等待 Admin 制定计划", "active": "进行中", "paused": "已暂停", "completed": "已完成", "cancelled": "已取消"}
	if label := labels[state]; label != "" {
		return label
	}
	return state
}

// State matrix: native focus/hover/press; pending work disables mutations;
// open/closed retains drafts; errors and revision conflicts retain all input.
func (a *App) teamGoalPanel(c *ui.Context) {
	u := &a.teamUI
	ui.Scroll(c.Key("goal-panel-" + u.groupOpen)).Scrollbars(false).TrackScroll(a.teamPageScroll("goal")).Label("群目标面板").FillWidth().Grow(1).MinHeight(0).Children(func() {
		a.teamGoalContent(c, u.goal, u.goalDeliveries, false)
	})
}

// Archived goals share the evidence presentation but expose no mutations or
// new-goal form. Their deliveries belong to this exact goal, not the latest.
func (a *App) teamGoalContent(c *ui.Context, g team.Goal, deliveries map[string]team.GroupDelivery, readonly bool) {
	u, d := &a.teamUI, a.groupComposer()
	views := a.groupRunViews()
	ui.Column(c).FillWidth().Gap(theme.Space3).Disabled(u.busy).Children(func() {
		if g.ID != "" {
			ui.Text(c, g.Plan.Title+" · "+teamGoalStateLabel(g.State)).FontSize(theme.FontBody).FontWeight(theme.WeightLabel).TextColor(a.pal.Text).Wrap()
			a.settingsNote(c, g.Plan.Objective, a.pal.Text)
			if g.Plan.Acceptance != "" {
				a.settingsNote(c, "总验收："+g.Plan.Acceptance, a.pal.Text)
			}
			for _, rule := range g.Plan.Constraints {
				a.settingsNote(c, "约束："+rule, a.pal.Muted)
			}
			ui.Row(c).FillWidth().Gap(theme.Space2).Wrap().Children(func() {
				if readonly {
					return
				}
				if g.State == "active" && a.settingsAction(c, "goal-pause", "暂停目标", settingsNeutral, u.busy).Clicked() {
					a.applyGoalAction("pause")
				}
				if g.State == "paused" && a.settingsAction(c, "goal-resume", "恢复目标", settingsPrimary, u.busy).Clicked() {
					a.applyGoalAction("resume")
				}
				if g.State == "draft" || g.State == "active" || g.State == "paused" {
					button := a.settingsAction(c, "goal-cancel", "取消目标", settingsNeutral, u.busy)
					a.groupRouteRefocus("goal-cancel", button)
					if button.Clicked() {
						d.goalCancel = !d.goalCancel
					}
				}
			})
			if g.State == "paused" {
				a.settingsNote(c, "待执行任务已暂停；已接受的任务可以完成。用户暂停的目标只可由用户恢复。", a.pal.Muted)
			}
			if d.goalCancel && !readonly {
				a.teamField(c, "取消目标理由", &d.goalReason, "说明取消原因")
				ui.Row(c).FillWidth().Justify(ui.Start).Children(func() {
					if a.settingsAction(c, "goal-cancel-confirm", "确认取消目标", settingsPrimary, u.busy || strings.TrimSpace(d.goalReason) == "").Clicked() {
						a.applyGoalAction("cancel")
					}
				})
			}
			for i, stage := range g.Plan.Stages {
				ui.Column(c.Key(stage.ID)).FillWidth().Padding(theme.Space3).Gap(theme.Space2).Radius(theme.RadiusCard).Background(a.pal.Card).Border(theme.BorderHairline, a.pal.Hairline).Children(func() {
					state := "等待阶段"
					if stage.State == "passed" {
						state = "已验收"
					} else if i == g.Plan.Current {
						state = "当前阶段"
					}
					if g.State == "cancelled" && stage.State != "passed" {
						state = "已取消"
					}
					a.settingsNote(c, fmt.Sprintf("%d. %s · %s · 第 %d 次", i+1, stage.Title, state, stage.Attempt), a.pal.Text)
					a.settingsNote(c, "验收："+stage.Acceptance, a.pal.Text)
					for _, task := range stage.Tasks {
						name := task.Bot
						var bot team.Bot
						for _, b := range u.bots {
							if b.ID == task.Bot {
								name = b.Name
								bot = b
							}
						}
						a.settingsNote(c, name+"："+task.Task, a.pal.Text)
						if delivery, ok := deliveries[task.Delivery]; ok {
							state := groupDeliveryLabel(delivery, views)
							ui.Row(c.Key("goal-task-" + task.Delivery)).FillWidth().Wrap().Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
								whale.View(c, whale.Options{Look: teamLook(bot), Size: theme.SessionAvatarSize, State: groupDeliveryAvatarState(delivery, views), Motion: a.botMotion, Live: true, Pet: true, ID: delivery.Team + "\x00" + task.Bot})
								ui.Text(c, state).FontSize(theme.FontCaption).TextColor(a.pal.Muted).Grow(1).MinWidth(100).Wrap()
								button := a.settingsAction(c, "goal-result-"+task.Delivery, teamRunActionLabel(delivery.Outcome, "查看任务会话"), settingsNeutral, u.busy || delivery.Run == "" || a.sessionManager == nil)
								a.teamRecordRefocus("goal-result-"+task.Delivery, button)
								if button.Clicked() {
									a.openGroupDelivery(delivery, "goal-result-"+task.Delivery)
								}
							})
							if delivery.Reason != "" {
								a.settingsNote(c, delivery.Reason, a.pal.Muted)
							}
						}
					}
					if stage.Feedback != "" {
						a.settingsNote(c, "返工："+stage.Feedback, a.pal.Muted)
					}
					if stage.Evidence != "" {
						a.settingsNote(c, "验收证据："+stage.Evidence, a.pal.Text)
					}
				})
			}
			if g.Plan.Summary != "" {
				a.settingsNote(c, "完成总结："+g.Plan.Summary, a.pal.Text)
				a.settingsNote(c, "完成证据："+g.Plan.Evidence, a.pal.Text)
			}
			if g.Plan.Reason != "" {
				a.settingsNote(c, "原因："+g.Plan.Reason, a.pal.Muted)
			}
		}
		if !readonly && (g.ID == "" || g.State == "completed" || g.State == "cancelled") {
			a.settingsNote(c, "新建群目标：由 Admin 制定阶段与验收条件，再将任务交给群成员。", a.pal.Muted)
			a.teamField(c, "目标标题", &d.goalTitle, "简短描述要完成的工作")
			a.teamField(c, "目标说明", &d.goalObjective, "说明结果、约束和验收要求")
			ui.Row(c).FillWidth().Justify(ui.Start).Children(func() {
				if a.settingsAction(c, "goal-create", "交给 Admin 制定计划", settingsPrimary, u.busy || u.actor == "" || strings.TrimSpace(d.goalTitle) == "" || strings.TrimSpace(d.goalObjective) == "").Clicked() {
					a.applyGoalAction("draft")
				}
			})
		}
	})
}

func (a *App) applyGoalAction(action string) {
	u, d := &a.teamUI, a.groupComposer()
	if u.busy {
		return
	}
	cmd := protocol.GroupGoalCommand{Action: action, GoalID: u.goal.ID, Revision: u.goal.Revision, Reason: d.goalReason}
	if action == "draft" {
		signature := d.goalTitle + "\x00" + d.goalObjective
		if d.goalID == "" || d.goalAttempt != signature {
			d.goalID, d.goalRequest, d.goalAttempt = rand.Text(), rand.Text(), signature
		}
		cmd.GoalID, cmd.RequestID, cmd.Title, cmd.Objective = d.goalID, d.goalRequest, d.goalTitle, d.goalObjective
	} else {
		cmd.RequestID = rand.Text()
	}
	teamID, actor, group := u.teamID, u.actor, u.groupOpen
	a.teamJob(teamID, func(ctx context.Context, s *team.Store) error {
		goal, err := s.ApplyGoal(ctx, teamID, actor, group, cmd, "", true)
		if err != nil {
			return err
		}
		if action == "cancel" {
			if _, h, _ := a.teamRuntime.Snapshot(); h != nil {
				if err := h.CancelGoalRuns(ctx, teamID, actor, goal.ID, ""); err != nil {
					return fmt.Errorf("目标已取消，部分运行仍需核对：%w", err)
				}
			}
		}
		a.wakeGroupDeliveries()
		return nil
	}, func() {
		d.goalCancel, d.goalReason = false, ""
		if action == "draft" {
			d.goalTitle, d.goalObjective, d.goalID, d.goalRequest, d.goalAttempt = "", "", "", "", ""
		}
	})
}
