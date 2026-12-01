package app

import (
	"context"
	"errors"
	"time"

	"github.com/egoist/mygo/ui"
	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/team"
	"sable/internal/theme"
)

var errTeamPreviewUnavailable = errors.New("团队存储尚未就绪")

// groupInlinePreview is a bounded, read-only snapshot. The full group page
// remains the owner of paging, mutations and member conversations.
type groupInlinePreview struct {
	team, actor, group, tab, err string
	service                      *team.Service
	generation                   uint64
	loading, refocus, stale      bool
	posts                        []team.GroupPost
	goal                         team.Goal
	handoffs                     []team.Handoff
}

func (a *App) loadGroupInlinePreview(g team.Group) {
	u := &a.teamUI
	p := &u.groupPreview
	generation := p.generation + 1
	tab := p.tab
	if p.team != g.Team || p.group != g.ID || p.actor != u.actor {
		tab = "messages"
	}
	actor, service := u.actor, a.teamRuntime
	*p = groupInlinePreview{team: g.Team, group: g.ID, actor: actor, service: service, tab: tab, generation: generation, loading: true}
	job := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		var posts []team.GroupPost
		var goal team.Goal
		var handoffs []team.Handoff
		var err error
		if service == nil {
			err = errTeamPreviewUnavailable
		} else {
			var s *team.Store
			s, err = service.Repository(ctx)
			if err == nil {
				posts, _, err = s.GroupPostsPage(ctx, g.Team, actor, g.ID, team.GroupPostQuery{Limit: 3})
			}
			if err == nil {
				goal, err = s.LatestGoal(ctx, g.Team, actor, g.ID)
			}
			if err == nil {
				handoffs, err = s.Handoffs(ctx, g.Team, actor, g.ID, "")
			}
		}
		a.onMain(func() {
			if p.generation != generation || u.teamID != g.Team || u.actor != actor || u.groupExpanded != g.ID {
				return
			}
			p.loading = false
			if a.teamRuntime != service || p.stale {
				p.stale = true
				a.invalidate()
				return
			}
			if err != nil {
				p.err = teamMessage(err)
			} else {
				p.posts, p.goal, p.handoffs = posts, goal, handoffs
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

func (a *App) teamGroupInlinePreview(c *ui.Context, g team.Group) {
	u, p := &a.teamUI, &a.teamUI.groupPreview
	if p.team != g.Team || p.group != g.ID || p.actor != u.actor || p.service != a.teamRuntime && p.err == "" || p.stale && !p.loading && !u.busy {
		a.loadGroupInlinePreview(g)
	}
	ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).Children(func() {
		for _, tab := range []struct{ id, label string }{{"messages", "消息"}, {"goal", "群目标"}, {"handoff", "协作交接"}} {
			button := components.Button(c, components.ButtonOptions{Key: "group-preview-" + tab.id, Label: tab.label, AriaLabel: "群预览 " + tab.label, Variant: components.VariantNeutral, Size: components.SizeCompact, Selected: p.tab == tab.id, Sound: a.clickAudioService()})
			if p.refocus && p.tab == tab.id {
				button.Focus()
				p.refocus = false
			}
			if button.Clicked() {
				p.tab = tab.id
			}
		}
		ui.Box(c).Grow(1)
		if a.settingsAction(c, "group-preview-refresh", "刷新", settingsQuiet, p.loading || u.busy).Label("刷新群聊预览").Clicked() {
			a.loadGroupInlinePreview(g)
			p.refocus = true
		}
	})
	if p.loading || p.stale {
		a.settingsNote(c, "正在读取群聊…", a.pal.Muted)
		return
	}
	if p.err != "" {
		a.settingsNote(c, "读取群聊失败："+p.err, a.pal.Danger)
		if a.settingsAction(c, "group-preview-retry", "重试", settingsNeutral, u.busy).Label("重试群聊预览").Clicked() {
			a.loadGroupInlinePreview(g)
			p.refocus = true
		}
		return
	}
	switch p.tab {
	case "goal":
		if p.goal.ID == "" {
			a.teamGroupEmptyState(c, icons.Sparkles, "为团队设定目标", "暂无群目标。", "描述期望的结果，让团队围绕同一目标推进。")
		} else {
			a.settingsNote(c, groupPreviewText(p.goal.Plan.Title)+" · "+teamGoalStateLabel(p.goal.State), a.pal.Text)
			a.settingsNote(c, groupPreviewText(p.goal.Plan.Objective), a.pal.Muted)
		}
	case "handoff":
		if len(p.handoffs) == 0 {
			a.teamGroupEmptyState(c, icons.FileText, "交接记录", "暂无协作交接。", "成员之间的任务交接和结果将在这里呈现。")
		}
		views := a.groupRunViews()
		for _, h := range p.handoffs[max(0, len(p.handoffs)-3):] {
			name := func(id string) string {
				for _, b := range u.bots {
					if b.ID == id {
						return b.Name
					}
				}
				return "已移除成员"
			}
			state, _ := groupHandoffStatus(h, views)
			a.settingsNote(c, name(h.From)+" → "+name(h.Target)+" · "+state, a.pal.Text)
			a.settingsNote(c, groupPreviewText(h.Message), a.pal.Muted)
		}
	default:
		if len(p.posts) == 0 {
			a.teamGroupEmptyState(c, icons.Users, "开始团队协作", "暂无群消息。", "在这里查看成员的讨论与工作进展。")
		}
		for _, post := range p.posts {
			label, body := groupPostDisplay(post)
			a.settingsNote(c, label, a.pal.Muted)
			a.settingsNote(c, groupPreviewText(body), a.pal.Text)
		}
	}
}

func (a *App) teamGroupEmptyState(c *ui.Context, icon *ui.SVG, title, status, detail string) {
	ui.Column(c).FillWidth().Padding(theme.Space4, theme.Space2).Gap(theme.Space2).
		AlignItems(ui.Center).Label(title).Children(func() {
		ui.Icon(c, icon).Size(theme.Space6, theme.Space6).TextColor(a.pal.Muted)
		ui.Text(c, title).FontSize(theme.FontSecondary).FontWeight(theme.WeightLabel).TextColor(a.pal.Text).TextAlign(ui.Center).Wrap()
		if status != "" {
			ui.Text(c, status).FontSize(theme.FontCaption).TextColor(a.pal.Muted).TextAlign(ui.Center).Wrap()
		}
		ui.Text(c, detail).FontSize(theme.FontCaption).TextColor(a.pal.Muted).TextAlign(ui.Center).Wrap()
	})
}

// Long records remain available in the full group page without letting a
// single preview consume the entire directory.
func groupPreviewText(text string) string {
	const limit = 200
	runes := []rune(text)
	if len(runes) > limit {
		return string(runes[:limit]) + "…"
	}
	return text
}
