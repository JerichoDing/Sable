package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/business"
	bizcomponents "mygo-pilot/internal/business/components"
	"mygo-pilot/internal/components"
	"mygo-pilot/internal/team"
	"mygo-pilot/internal/theme"
)

type settingsUsageState struct {
	resource                                 business.AsyncResource[team.UsageOverview]
	sourceTeam, teamID, teamName, actor, err string
	started, busy, loaded                    bool
	showMethod                               bool
	grouping                                 int
	rangeIdx                                 int // 0=全部, 1=24h, 2=7d, 3=30d
	insightPage                              int
	teams                                    []team.Team
	overview                                 team.UsageOverview
	work                                     func(func())
}

func usageSinceMillis(rangeIdx int, now time.Time) int64 {
	return business.UsageSinceMillis(rangeIdx, now)
}

// The usage view hides the last totals during a refresh or after an error,
// rather than presenting a previous successful snapshot as current evidence.
func (p *settingsUsageState) syncResource() {
	s := p.resource.Current()
	p.busy, p.err = s.Busy, s.Err
	p.loaded = s.Loaded && !s.Busy && s.Err == ""
	p.overview = team.UsageOverview{}
	if p.loaded {
		p.overview = s.Data
	}
}

func (a *App) discardStaleSettingsUsage() {
	if p := a.settingsUsage; p != nil && p.sourceTeam != a.teamUI.teamID {
		p.resource.Invalidate()
		p.syncResource()
		a.settingsUsage = nil
	}
}

func (a *App) usageSettingsState() *settingsUsageState {
	a.discardStaleSettingsUsage()
	if a.settingsUsage == nil {
		a.settingsUsage = &settingsUsageState{sourceTeam: a.teamUI.teamID, teamID: a.teamUI.teamID}
	}
	return a.settingsUsage
}

func (a *App) refreshSettingsUsage(p *settingsUsageState) {
	if a.settingsUsage != p || p.sourceTeam != a.teamUI.teamID {
		return
	}
	runtime, requested, rangeIdx := a.teamRuntime, p.teamID, p.rangeIdx
	// The page instance belongs to its source team; the query within it is
	// identified by the selected team and time window, including A → B → A.
	ticket, ok := p.resource.StartLoad(fmt.Sprintf("%q/%d", requested, rangeIdx))
	if !ok {
		return
	}
	p.started = true
	p.syncResource()
	if runtime == nil {
		p.resource.FinishError(ticket, "团队存储尚未就绪")
		p.syncResource()
		return
	}
	sinceMS := usageSinceMillis(rangeIdx, time.Now())
	job := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		var result team.UsageOverview
		var teams []team.Team
		var selected team.Team
		var actor string
		store, err := runtime.Repository(ctx)
		if err == nil {
			teams, err = store.Teams(ctx)
		}
		if err == nil {
			for _, t := range teams {
				if t.ID == requested {
					selected = t
					break
				}
			}
			if selected.ID == "" && requested == "" && len(teams) > 0 {
				selected = teams[0]
			}
			if selected.ID == "" && requested != "" {
				err = errors.New("所选团队已不可用，请重新选择团队")
			}
		}
		if err == nil && selected.ID != "" {
			var bots []team.Bot
			bots, err = store.Bots(ctx, selected.ID)
			if err == nil {
				for _, b := range bots {
					if b.Role == "main" {
						actor = b.ID
						break
					}
				}
				result, err = store.UsageOverviewSince(ctx, selected.ID, actor, sinceMS)
			}
		}
		a.onMain(func() {
			a.discardStaleSettingsUsage()
			if a.settingsUsage != p || p.teamID != requested || p.rangeIdx != rangeIdx {
				return
			}
			if err != nil {
				if !p.resource.FinishError(ticket, teamMessage(err)) {
					return
				}
			} else {
				if !p.resource.FinishSuccess(ticket, result) {
					return
				}
				p.teamID, p.teamName, p.actor = selected.ID, selected.Name, actor
			}
			// Even a deleted selection must leave the roster available for retry.
			p.teams = teams
			p.syncResource()
		})
	}
	if p.work != nil {
		p.work(job)
	} else if a.win == nil {
		job()
	} else {
		go job()
	}
}

func (a *App) settingsUsageContent(c *ui.Context) {
	p := a.usageSettingsState()
	if !p.started {
		a.refreshSettingsUsage(p)
	}
	a.settingsSectionWithAction(c, "全部已记录用量", func() {
		if a.settingsAction(c, "settings-usage-refresh", "刷新用量", settingsNeutral, p.busy).Clicked() {
			a.refreshSettingsUsage(p)
		}
	}, func() {
		a.settingsNote(c, "团队执行与侧边问答的已记录 Token；支持按时间范围筛选，未知用量单独列出。", a.pal.Muted).Wrap()
		ui.Row(c).FillWidth().Gap(theme.Space2).AlignItems(ui.Center).Wrap().Children(func() {
			ui.Box(c).Disabled(p.busy).Children(func() {
				if components.Segmented(c, &p.rangeIdx, components.SegmentedOptions{
					Key:      "usage-range",
					Labels:   business.UsageWindowLabels(),
					Disabled: p.busy,
					Sound:    a.clickAudioService(),
				}) {
					a.refreshSettingsUsage(p)
				}
			})
			ui.Spacer(c)
			if a.settingsAction(c, "settings-usage-method", "统计口径", settingsNeutral, false).Checked(p.showMethod).Clicked() {
				p.showMethod = !p.showMethod
			}
		})
		name := p.teamName
		if name == "" {
			name = p.teamID
		}
		if name == "" {
			name = "尚未选择团队"
		}
		a.settingsNote(c, "所选团队："+name, a.pal.Text).Wrap().Label("用量所选团队")
		if len(p.teams) > 1 {
			labels := make([]string, len(p.teams))
			selected := ""
			for i, t := range p.teams {
				labels[i] = t.Name + " · " + t.ID
				if t.ID == p.teamID {
					selected = labels[i]
				}
			}
			if a.settingsSelect(c, "选择用量团队", &selected, labels, 0, theme.SettingsControlHeight, p.busy) {
				for i, t := range p.teams {
					if labels[i] == selected {
						p.teamID, p.teamName, p.actor = t.ID, t.Name, ""
						a.refreshSettingsUsage(p)
						break
					}
				}
			}
		}
		if p.showMethod {
			a.settingsNote(c, "仅统计所选团队已持久化的执行证据，不包含普通会话及未入库请求。", a.pal.Muted).Wrap()
			if p.actor != "" {
				a.settingsNote(c, "读取身份：Main · "+p.actor, a.pal.Muted).Wrap()
			}
			a.settingsNote(c, "范围：支持全部记录及 24 小时 / 7 天 / 30 天时间窗口（基于持久化的 Run 与问答时间戳）。", a.pal.Muted).Wrap()
			a.settingsNote(c, "未知不计作零；费用未知，SDK 估算不代表实际账单。", a.pal.Muted).Wrap()
			a.settingsNote(c, "证据项指 assistant 用量或问答尝试；整条记录缺失证据时记一项未知，不代表调用次数。", a.pal.Muted).Wrap()
		}
		if p.busy {
			bizcomponents.Loading(c, bizcomponents.LoadingProps{
				Model: bizcomponents.LoadingModel{Key: "usage-loading", Mode: bizcomponents.LoadingModeDrive, Status: bizcomponents.LoadingStatusRunning, Label: "正在读取完整用量…"},
				Sound: a.clickAudioService(),
			}).Label("用量读取状态")
		}
		if p.err != "" {
			a.settingsNote(c, p.err, a.pal.Danger).Wrap().Label("用量读取错误")
		}
		if notice := business.UndatedUsageNotice(p.rangeIdx, p.overview.UndatedMain); p.loaded && notice != "" {
			a.settingsNote(c, notice, a.pal.Muted).Wrap()
		}
		if p.loaded && p.teamID == "" {
			a.settingsNote(c, "暂无团队，请先在 Bot 管理中创建团队。", a.pal.Muted).Wrap()
		} else if p.loaded && p.overview.Main.Records == 0 && p.overview.Side.Records == 0 {
			a.settingsNote(c, "暂无已记录用量", a.pal.Muted).Label("用量空状态")
		}
	})
	if !p.loaded || p.teamID == "" || (p.overview.Main.Records == 0 && p.overview.Side.Records == 0) {
		return
	}
	// 接入 Beautiful UI Insight Cards（仅展示真实持久化汇总，不虚构趋势折线）。
	mainUsage, sideUsage := business.FormatUsageTotals(p.overview.Main), business.FormatUsageTotals(p.overview.Side)
	bizcomponents.Insight(c, bizcomponents.InsightProps{
		Model: bizcomponents.InsightModel{
			Key:    "settings-usage-insight",
			Header: "用量概览",
			Cards: []bizcomponents.InsightCard{
				{
					ID:      "main",
					Title:   "主 Run 持久化用量",
					Metric:  mainUsage.Metric,
					Summary: mainUsage.Summary(),
				},
				{
					ID:      "side",
					Title:   "侧边问答持久化用量",
					Metric:  sideUsage.Metric,
					Summary: sideUsage.Summary(),
				},
			},
		},
		PageIndex: &p.insightPage,
		Sound:     a.clickAudioService(),
	})
	ui.Row(c).FillWidth().Wrap().Gap(theme.Space4).AlignItems(ui.Start).Children(func() {
		ui.Column(c).Grow(1).Basis(theme.PaneListWidth).MinWidth(0).Children(func() {
			a.settingsSection(c, "主 Run", func() { a.settingsUsageTotals(c, mainUsage, true) })
		})
		ui.Column(c).Grow(1).Basis(theme.PaneListWidth).MinWidth(0).Children(func() {
			a.settingsSection(c, "侧边问答", func() { a.settingsUsageTotals(c, sideUsage, true) })
		})
	})
	components.Segmented(c, &p.grouping, components.SegmentedOptions{
		Key:    "usage-grouping",
		Labels: []string{"按 Bot", "按模型"},
		Sound:  a.clickAudioService(),
	})
	if p.grouping == 0 {
		a.settingsSection(c, "Bot 用量", func() {
			for i, r := range p.overview.Bots {
				a.settingsUsageRow(c, r, false, i > 0)
			}
		})
	} else {
		a.settingsSection(c, "模型用量", func() {
			a.settingsNote(c, "按请求模型分组；未提供模型的证据单独列出。", a.pal.Muted).Wrap()
			for i, r := range p.overview.Models {
				a.settingsUsageRow(c, r, true, i > 0)
			}
		})
	}
}

func (a *App) settingsUsageTotals(c *ui.Context, f business.UsageFormat, records bool) {
	ui.Text(c, f.Metric).FontSize(theme.FontTitle).FontWeight(theme.WeightLabel).TextColor(a.pal.Text).Wrap()
	if records {
		a.settingsNote(c, f.Records, a.pal.Muted).Wrap()
	}
	a.settingsNote(c, f.Evidence, a.pal.Muted).Wrap()
	if f.Breakdown != "" {
		a.settingsNote(c, f.Breakdown, a.pal.Muted).Wrap()
	}
}

func (a *App) settingsUsageRow(c *ui.Context, r team.UsageOverviewRow, model, divider bool) {
	row := ui.Column(c.Key("usage-row-" + r.ID)).FillWidth().MinWidth(0).Gap(theme.Space1)
	if divider {
		row.Padding(theme.Space2, 0, 0, 0).BorderWidth(theme.BorderHairline, 0, 0, 0).BorderColor(a.pal.LineSoft)
	}
	row.Children(func() {
		f := business.FormatUsageRow(r)
		ui.Text(c, f.Name).FontSize(theme.FontBody).FontWeight(theme.WeightLabel).TextColor(a.pal.Text).Wrap()
		if !model {
			a.settingsNote(c, r.ID, a.pal.Muted).Wrap()
		}
		a.settingsNote(c, f.Main, a.pal.Muted).Wrap()
		a.settingsNote(c, f.Side, a.pal.Muted).Wrap()
	})
}
