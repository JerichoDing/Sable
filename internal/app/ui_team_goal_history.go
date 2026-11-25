package app

import (
	"context"
	"fmt"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/team"
	"mygo-pilot/internal/theme"
)

type teamGoalArchive struct {
	team, group, actor, selected, returnFocus, backLabel string
	goal                                                 team.Goal
	deliveries                                           map[string]team.GroupDelivery
	items                                                []team.GoalSummary
	before, next                                         int64
	previous                                             []int64
	loading, loaded                                      bool
	err                                                  string
}

func (a *App) openTeamGoalArchive(id, focus string) {
	if a.teamUI.busy {
		return
	}
	a.pushTeamRoute()
	u := &a.teamUI
	backLabel := a.teamRecordParentLabel()
	if u.goalArchive != nil && u.goalArchive.selected == "" {
		backLabel = "返回目标列表"
	}
	p := &teamGoalArchive{team: u.teamID, group: u.groupOpen, actor: u.actor, selected: id, returnFocus: focus, backLabel: backLabel}
	u.goalArchive = p
	a.loadTeamGoalArchive(p, 0, nil)
}

func (a *App) loadTeamGoalArchive(p *teamGoalArchive, before int64, previous []int64) {
	if p.loading {
		return
	}
	p.loading, p.loaded, p.err = true, false, ""
	p.goal, p.deliveries, p.items = team.Goal{}, nil, nil
	previous = append([]int64(nil), previous...)
	scroll := a.teamPageScroll("goal-archive-" + p.selected)
	a.teamDetailRead(func(ctx context.Context) func() {
		store, err := a.teamRuntime.Repository(ctx)
		var items []team.GoalSummary
		var goal team.Goal
		var deliveries map[string]team.GroupDelivery
		var next int64
		if err == nil {
			if p.selected == "" {
				items, err = store.GoalHistory(ctx, p.team, p.actor, p.group, before, teamRecordPageSize+1)
				if len(items) > teamRecordPageSize {
					items = items[:teamRecordPageSize]
					next = items[len(items)-1].Sequence
				}
			} else {
				goal, err = store.Goal(ctx, p.team, p.actor, p.group, p.selected)
				if err == nil {
					deliveries, err = store.GoalDeliveries(ctx, p.team, p.actor, p.selected)
				}
			}
		}
		return func() {
			p.loading = false
			if err != nil {
				p.err = teamMessage(err)
				return
			}
			p.goal, p.deliveries, p.items, p.before, p.next, p.previous, p.loaded = goal, deliveries, items, before, next, previous, true
			scroll.Y = 0
		}
	})
}

// Fixed controls stay reachable while evidence scrolls. Native kit states;
// loading disables reads/paging, Back remains usable. Failed reads show no
// stale evidence, and history detail is read-only even for the current goal.
func (a *App) teamGoalArchiveView(c *ui.Context, p *teamGoalArchive) {
	back := func() { a.popTeamRoute(); a.teamUI.recordFocus = p.returnFocus }
	a.teamSubpage(c, "goal-archive-"+p.selected, "群目标历史", func() {
		ui.Row(c).FillWidth().Gap(theme.Space2).Wrap().Children(func() {
			if a.settingsAction(c, "goal-archive-back", p.backLabel, settingsNeutral, false).Clicked() {
				back()
			}
			if a.settingsAction(c, "goal-archive-refresh", "刷新目标历史", settingsNeutral, p.loading).Clicked() {
				a.loadTeamGoalArchive(p, p.before, p.previous)
			}
		})
		ui.Text(c, "群目标历史").FontSize(theme.FontBody).FontWeight(theme.WeightLabel).TextColor(a.pal.Text)
		if p.selected == "" {
			ui.Row(c).FillWidth().Gap(theme.Space2).Wrap().Children(func() {
				if a.settingsAction(c, "goal-history-newer", "较新目标", settingsNeutral, p.loading || len(p.previous) == 0).Clicked() {
					n := len(p.previous) - 1
					a.loadTeamGoalArchive(p, p.previous[n], p.previous[:n])
				}
				if a.settingsAction(c, "goal-history-older", "较早目标", settingsNeutral, p.loading || !p.loaded || p.next == 0).Clicked() {
					a.loadTeamGoalArchive(p, p.next, append(append([]int64(nil), p.previous...), p.before))
				}
			})
		}
	}, func() {
		if a.teamUI.err != "" {
			a.settingsNote(c, a.teamUI.err, a.pal.Danger)
		}
		switch {
		case p.loading:
			a.settingsNote(c, "正在读取目标历史…", a.pal.Muted)
		case p.err != "":
			a.settingsNote(c, p.err, a.pal.Danger).Label("目标历史读取错误")
		case p.loaded && p.selected != "":
			a.settingsNote(c, "正在查看此目标的保存记录。", a.pal.Muted)
			a.teamGoalContent(c, p.goal, p.deliveries, true)
		case p.loaded && len(p.items) == 0:
			a.settingsNote(c, "还没有群目标。", a.pal.Muted)
		case p.loaded:
			for _, g := range p.items {
				ui.Column(c.Key(g.ID)).FillWidth().Padding(theme.Space3).Gap(theme.Space2).Radius(theme.RadiusCard).Background(a.pal.Card).Border(theme.BorderHairline, a.pal.Hairline).Children(func() {
					ui.Text(c, g.Title).FontSize(theme.FontBody).TextColor(a.pal.Text).Wrap()
					states := map[string]string{"draft": "等待制定计划", "active": "进行中", "paused": "已暂停", "completed": "已完成", "cancelled": "已取消"}
					a.settingsNote(c, states[g.State], a.pal.Muted)
					key := "goal-history-" + g.ID
					button := a.settingsAction(c, key, "查看目标", settingsNeutral, a.teamUI.busy).Label(fmt.Sprintf("查看目标 %s", g.Title))
					a.teamRecordRefocus(key, button)
					if button.Clicked() {
						a.openTeamGoalArchive(g.ID, key)
					}
				})
			}
		}
	}, back)
}
