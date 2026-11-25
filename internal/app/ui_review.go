package app

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/business"
	"mygo-pilot/internal/business/components"
	"mygo-pilot/internal/components"
	"mygo-pilot/internal/review"
	"mygo-pilot/internal/theme"
)

type reviewAPI interface {
	List(context.Context, review.Query) (review.ListPage, error)
	Read(context.Context, review.Session, review.Cursor) (review.ReadPage, error)
	Export(context.Context, review.Query, []review.Session) (string, error)
}

// One resource serializes list/read/export, so only a successful operation
// replaces its part of the last usable result. Date inputs and checkbox choices
// are live UI state, not a worker-owned copy.
type reviewPage struct {
	root, start, end string
	result           business.AsyncResource[reviewResult]
	chosen           map[string]review.Session
	err              string // local date/selection validation, independent of the loaded range
}
type reviewResult struct {
	query    review.Query
	list     review.ListPage
	current  *review.Session
	evidence review.ReadPage
	cursor   review.Cursor
	history  []review.Cursor
	report   string
}

func (a *App) reviewFor() *reviewPage {
	if a.review == nil || a.review.root != a.projectRoot {
		a.review = &reviewPage{root: a.projectRoot, chosen: map[string]review.Session{}}
	}
	return a.review
}
func (a *App) reviewClient() reviewAPI {
	if a.reviewOverride != nil {
		return a.reviewOverride
	}
	return review.New("")
}
func (a *App) reviewCurrent(p *reviewPage) bool { return a.review == p && a.projectRoot == p.root }
func (a *App) reviewWork(work func() func()) {
	if a.reviewLaunch != nil {
		a.reviewLaunch(work)
		return
	}
	a.launchWorkspaceIO(work)
}
func (a *App) loadReview(p *reviewPage, reset bool, offset int) {
	if !a.reviewCurrent(p) || p.result.Current().Busy {
		return
	}
	data := p.result.Current().Data
	q := data.query
	if reset {
		var err error
		q, err = business.ParseDateRangeQuery(p.root, p.start, p.end)
		if err != nil {
			p.err = err.Error()
			return
		}
	}
	q.Offset = offset
	t, ok := p.result.StartLoad(p.root)
	if !ok {
		return
	}
	p.err = ""
	api := a.reviewClient()
	a.reviewWork(func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		list, err := api.List(ctx, q)
		return func() {
			if !a.reviewCurrent(p) {
				return
			}
			if reset {
				data = reviewResult{}
			}
			data.list, data.query = list, q
			if !finishWorkspaceLoad(&p.result, t, data, err) {
				return
			}
			if reset && err == nil {
				clear(p.chosen)
			}
			a.invalidate()
		}
	})
}
func (a *App) readReview(p *reviewPage, meta review.Session, cursor review.Cursor, history []review.Cursor) {
	if !a.reviewCurrent(p) {
		return
	}
	t, ok := p.result.StartLoad(p.root)
	if !ok {
		return
	}
	data := p.result.Current().Data
	p.err = ""
	api := a.reviewClient()
	history = append([]review.Cursor(nil), history...)
	a.reviewWork(func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		evidence, err := api.Read(ctx, meta, cursor)
		return func() {
			data.current, data.evidence, data.cursor, data.history = &meta, evidence, cursor, history
			if a.reviewCurrent(p) && finishWorkspaceLoad(&p.result, t, data, err) {
				a.invalidate()
			}
		}
	})
}
func (a *App) exportReview(p *reviewPage) {
	if !a.reviewCurrent(p) || len(p.chosen) == 0 {
		return
	}
	t, ok := p.result.StartLoad(p.root)
	if !ok {
		return
	}
	data := p.result.Current().Data
	selected := make([]review.Session, 0, len(p.chosen))
	for _, m := range p.chosen {
		selected = append(selected, m)
	}
	sort.Slice(selected, func(i, j int) bool { return selected[i].File < selected[j].File })
	api := a.reviewClient()
	p.err = ""
	a.reviewWork(func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		path, err := api.Export(ctx, data.query, selected)
		return func() {
			data.report = path
			if a.reviewCurrent(p) && finishWorkspaceLoad(&p.result, t, data, err) {
				a.invalidate()
			}
		}
	})
}
func (a *App) toggleReviewSelection(p *reviewPage, m review.Session) {
	if !a.reviewCurrent(p) || p.result.Current().Busy {
		return
	}
	if _, ok := p.chosen[m.File]; ok {
		delete(p.chosen, m.File)
	} else if len(p.chosen) < 20 {
		p.chosen[m.File] = m
	} else {
		p.err = "每次最多导出 20 个会话"
	}
}

// State matrix: busy disables actions; current evidence and checked selection
// are separate. Reuses ghostButton (hover/press/focus/disabled) and theme tokens.
func (a *App) reviewView(c *ui.Context) {
	a.pal = theme.PaletteFor(c.Theme())
	p := a.reviewFor()
	snapshot := p.result.Current()
	data, errText := snapshot.Data, p.err
	if errText == "" {
		errText = snapshot.Err
	}
	ui.Column(c).Fill().Padding(topBar(c)+theme.Space2, pagePad, theme.Space5, pagePad).Gap(theme.Space2).Children(func() {
		a.pageHeading(c, "会话回顾", "离线证据 · 不创建 Agent 会话 · 不发送历史数据")
		ui.Text(c, "当前项目："+p.root).FontSize(theme.FontCaption).TextColor(a.pal.Muted).SingleLine().Ellipsis("…").Tooltip(p.root)
		ui.Text(c, "按会话最后更新时间筛选（本地日期，含结束当天）；导出读取所选会话的全部证据页。").FontSize(theme.FontCaption).TextColor(a.pal.Muted)
		ui.Row(c).Gap(theme.Space2).Children(func() {
			ui.TextInput(c, &p.start).Label("review-start").Placeholder("开始 YYYY-MM-DD（可空）").Grow(1)
			ui.TextInput(c, &p.end).Label("review-end").Placeholder("结束 YYYY-MM-DD（可空）").Grow(1)
		})
		ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).Children(func() {
			a.namedGhostButton(c, "review-load", "加载/重置", snapshot.Busy, func() { a.loadReview(p, true, 0) })
			a.namedGhostButton(c, "review-export", fmt.Sprintf("导出所选（%d/20）", len(p.chosen)), snapshot.Busy || len(p.chosen) == 0, func() { a.exportReview(p) })
			if snapshot.Busy {
				bizcomponents.Loading(c, bizcomponents.LoadingProps{
					Model: bizcomponents.LoadingModel{Key: "review-loading", Mode: bizcomponents.LoadingModeDrive, Status: bizcomponents.LoadingStatusRunning, Label: "处理中…"},
					Sound: a.clickAudioService(),
				})
			}
		})
		if snapshot.Loaded {
			start, end := "不限", "不限"
			if !data.query.Start.IsZero() {
				start = data.query.Start.Format("2006-01-02")
			}
			if !data.query.End.IsZero() {
				end = data.query.End.AddDate(0, 0, -1).Format("2006-01-02")
			}
			ui.Text(c, "已加载范围："+start+" 至 "+end+"；修改日期后请重新加载。").FontSize(theme.FontCaption).TextColor(a.pal.Muted)
		}
		if errText != "" {
			ui.Text(c, errText).FontSize(theme.FontCaption).TextColor(a.pal.Danger).FillWidth().SingleLine().Ellipsis("…").Tooltip(errText)
		}
		if data.report != "" {
			ui.Row(c).Gap(theme.Space2).Children(func() {
				ui.Text(c, data.report).FontSize(theme.FontCaption).TextColor(a.pal.Muted).SingleLine().Ellipsis("…").Tooltip(data.report).Grow(1)
				a.namedGhostButton(c, "review-open-report", "打开报告", false, func() { c.Services().OpenURL(review.FileURL(data.report)) })
			})
		}
		ui.Row(c).Grow(1).FillWidth().Gap(theme.Space4).Children(func() {
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).FillHeight().Gap(theme.Space2).Children(func() {
				ui.Text(c, fmt.Sprintf("会话：%d · 跳过无效/异项目文件：%d", data.list.Total, data.list.Skipped)).FontSize(theme.FontCaption).TextColor(a.pal.Muted)
				ui.Row(c).FillWidth().Wrap().Gap(theme.Space1).Children(func() {
					a.namedGhostButton(c, "review-list-prev", "上一页", snapshot.Busy || data.query.Offset == 0, func() { a.loadReview(p, false, max(0, data.query.Offset-review.PageSize)) })
					a.namedGhostButton(c, "review-list-next", "下一页", snapshot.Busy || !data.list.HasMore, func() { a.loadReview(p, false, data.query.Offset+review.PageSize) })
				})
				ui.Scroll(c.Key("review-sessions")).Grow(1).FillWidth().Gap(theme.Space1).Children(func() {
					if len(data.list.Sessions) == 0 {
						ui.Text(c, "没有会话，或尚未加载").FontSize(theme.FontBody).TextColor(a.pal.Muted)
					}
					for _, m := range data.list.Sessions {
						meta := m
						components.Box(c.Key(meta.File), components.SurfaceOptions{
							Tone:    components.SurfaceToneCard,
							Padding: theme.Space2 + theme.SpaceHalf,
							Gap:     theme.Space1,
						}, func() {
							ui.Text(c, meta.ID).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(a.pal.Text).SingleLine().Ellipsis("…").Tooltip(meta.ID)
							ui.Text(c, meta.Modified.Format("2006-01-02 15:04")).FontSize(theme.FontCaption).TextColor(a.pal.Muted)
							ui.Row(c).FillWidth().Wrap().Gap(theme.Space1).Children(func() {
								label := "选择导出"
								if _, ok := p.chosen[meta.File]; ok {
									label = "✓ 已选择"
								}
								a.namedGhostButton(c, "review-select-"+meta.File, label, snapshot.Busy, func() { a.toggleReviewSelection(p, meta) })
								a.namedGhostButton(c, "review-read-"+meta.File, "查看证据", snapshot.Busy, func() { a.readReview(p, meta, review.Cursor{}, nil) })
							})
						})
					}
				})
			})
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).FillHeight().Gap(theme.Space2).Children(func() {
				ui.Text(c, fmt.Sprintf("证据页 %d（每条最多 %d 字符）", len(data.history)+1, review.TextLimit)).FontSize(theme.FontCaption).TextColor(a.pal.Muted)
				ui.Row(c).FillWidth().Wrap().Gap(theme.Space1).Children(func() {
					a.namedGhostButton(c, "review-evidence-prev", "上一段", snapshot.Busy || data.current == nil || len(data.history) == 0, func() { n := len(data.history); a.readReview(p, *data.current, data.history[n-1], data.history[:n-1]) })
					a.namedGhostButton(c, "review-evidence-next", "下一段", snapshot.Busy || data.current == nil || !data.evidence.HasMore, func() {
						a.readReview(p, *data.current, data.evidence.Next, append(append([]review.Cursor(nil), data.history...), data.cursor))
					})
				})
				ui.Scroll(c.Key("review-evidence")).Grow(1).FillWidth().Gap(theme.Space2).Children(func() {
					if data.current == nil {
						ui.Text(c, "选择会话查看原文证据").FontSize(theme.FontBody).TextColor(a.pal.Muted)
					}
					for _, warning := range data.evidence.Warnings {
						ui.Text(c, warning).FontSize(theme.FontCaption).TextColor(a.pal.Warning)
					}
					for _, ev := range data.evidence.Entries {
						ui.Text(c, fmt.Sprintf("%s · JSONL 行 %d", ev.Role, ev.Line)).FontSize(theme.FontSecondary).FontWeight(theme.WeightLabel).TextColor(a.pal.Muted)
						// Display evidence as selectable text, not executable/interactive Markdown.
						ui.Text(c, ev.Text).FontSize(theme.FontBody).TextColor(a.pal.Text).Selectable()
						if len(ev.ToolNames) > 0 {
							ui.Text(c, "工具调用名称："+strings.Join(ev.ToolNames, ", ")).FontSize(theme.FontCaption).TextColor(a.pal.Muted)
						}
						if ev.Truncated {
							ui.Text(c, "此条已截断，请核对原始记录").FontSize(theme.FontCaption).TextColor(a.pal.Warning)
						}
					}
				})
			})
		})
	})
}
