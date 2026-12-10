package app

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"sable/internal/business"
	"sable/internal/business/components"
	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/review"
	"sable/internal/theme"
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
	root, start, end  string
	result            business.AsyncResource[reviewResult]
	chosen            map[string]review.Session
	err               string // local date/selection validation, independent of the loaded range
	refocus, expanded string
	revealEvidence    bool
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
func (a *App) loadReviewOnEntry() {
	if a.workspacePromptTitle() != "" {
		return
	}
	p := a.reviewFor()
	s := p.result.Current()
	if !s.Loaded && !s.Busy && s.Err == "" {
		a.loadReview(p, true, 0)
	}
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
			if err == nil {
				p.expanded = ""
				for key, m := range p.chosen {
					if !q.Start.IsZero() && m.Modified.Before(q.Start) || !q.End.IsZero() && !m.Modified.Before(q.End) {
						delete(p.chosen, key)
					}
				}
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
				if err == nil {
					p.expanded, p.revealEvidence = meta.File, true
				}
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

// The selected session expands beneath the list; export selection remains independent.
// Busy rows are disabled, while failures retain the last successful evidence.
func (a *App) reviewView(c *ui.Context) {
	a.pal = theme.PaletteFor(c.Theme())
	p := a.reviewFor()
	snapshot := p.result.Current()
	data, errText := snapshot.Data, p.err
	titles := make(map[string]string)
	if a.chat != nil {
		for _, item := range a.chat.SidebarSessionMatches("") {
			if item.ProjectRoot == p.root && item.SessionID != "" {
				titles[item.SessionID] = item.Title
			}
		}
	}
	titleFor := func(meta review.Session) string {
		if title := strings.TrimSpace(titles[meta.ID]); title != "" {
			return title
		}
		return meta.ID
	}
	if errText == "" {
		errText = snapshot.Err
	}
	ui.Column(c).Fill().Padding(topBar(c)+theme.Space2, pagePad, theme.Space5, pagePad).Gap(theme.Space2).Children(func() {
		a.pageHeading(c, "回顾", "回到之前的工作，查看对话与支持结论的依据。")
		ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
			ui.TextInput(c, &p.start).Label("review-start").Placeholder("开始 YYYY-MM-DD（可空）").Grow(1).MinWidth(theme.TeamCardMinWidth)
			ui.TextInput(c, &p.end).Label("review-end").Placeholder("结束 YYYY-MM-DD（可空）").Grow(1).MinWidth(theme.TeamCardMinWidth)
			if len(p.chosen) > 0 {
				ui.Text(c, "应用后仅保留日期范围内的选择").Wrap().FontSize(theme.FontCaption)
			}
			a.namedGhostButton(c, "review-load", "应用日期范围", snapshot.Busy, func() { a.loadReview(p, true, 0) })
			if p.start != "" || p.end != "" {
				a.namedGhostButton(c, "review-clear-dates", "清除日期", snapshot.Busy, func() { p.start, p.end = "", ""; a.loadReview(p, true, 0) })
			}
		})
		ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "从上下文中找回思路 · 选择会话查看记录，或导出所选内容").FontSize(theme.FontCaption).TextColor(a.pal.Muted).Grow(1).MinWidth(0).Wrap()
			a.namedGhostButton(c, "review-export", fmt.Sprintf("导出所选（%d/20）", len(p.chosen)), snapshot.Busy || len(p.chosen) == 0, func() { a.exportReview(p) })
			if snapshot.Busy {
				bizcomponents.Loading(c, bizcomponents.LoadingProps{Model: bizcomponents.LoadingModel{Key: "review-loading", Mode: bizcomponents.LoadingModeDrive, Status: bizcomponents.LoadingStatusRunning, Label: "处理中…"}, Sound: a.clickAudioService()})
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
			ui.Text(c, "当前项目："+p.root+" · "+start+" 至 "+end+" · 按最后更新时间筛选").FontSize(theme.FontCaption).TextColor(a.pal.Muted).SingleLine().Ellipsis("…").Tooltip(p.root)
		}
		if errText != "" {
			ui.Text(c, errText).FontSize(theme.FontCaption).TextColor(a.pal.Danger).FillWidth().SingleLine().Ellipsis("…").Tooltip(errText)
		}
		if data.report != "" {
			ui.Row(c).FillWidth().Gap(theme.Space2).Children(func() {
				ui.Text(c, data.report).FontSize(theme.FontCaption).TextColor(a.pal.Muted).SingleLine().Ellipsis("…").Tooltip(data.report).Grow(1).MinWidth(0)
				a.namedGhostButton(c, "review-open-report", "打开报告", false, func() { c.Services().OpenURL(review.FileURL(data.report)) })
			})
		}
		ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
			ui.Text(c, fmt.Sprintf("最近会话 · %d 个结果", data.list.Total)).FontSize(theme.FontSecondary).FontWeight(theme.WeightLabel).TextColor(a.pal.Text).Grow(1)
			a.namedGhostButton(c, "review-list-prev", "上一页", snapshot.Busy || data.query.Offset == 0, func() { a.loadReview(p, false, max(0, data.query.Offset-review.PageSize)) })
			a.namedGhostButton(c, "review-list-next", "下一页", snapshot.Busy || !data.list.HasMore, func() { a.loadReview(p, false, data.query.Offset+review.PageSize) })
		})
		if data.list.Skipped > 0 {
			ui.Text(c, fmt.Sprintf("跳过 %d 个无效或其他项目的文件", data.list.Skipped)).FontSize(theme.FontCaption).TextColor(a.pal.Muted)
		}
		ui.Scroll(c.Key("review-sessions")).Scrollbars(false).Grow(1).MinHeight(0).FillWidth().Gap(theme.Space2).Children(func() {
			if len(data.list.Sessions) == 0 {
				message := "还没有会话记录。"
				if snapshot.Busy && !snapshot.Loaded {
					message = "正在加载会话…"
				} else if !snapshot.Loaded && snapshot.Err != "" {
					message = "会话加载失败，请重新应用日期范围。"
				} else if !snapshot.Loaded {
					message = "尚未加载会话。"
				} else if data.list.Total > 0 && data.query.Offset > 0 {
					message = "当前页没有会话，请返回上一页。"
				} else if !data.query.Start.IsZero() || !data.query.End.IsZero() {
					message = "所选日期范围内没有会话，请调整日期。"
				}
				ui.Text(c, message).Label("回顾列表状态").Description(message).FontSize(theme.FontBody).TextColor(a.pal.Muted)
			}
			for _, m := range data.list.Sessions {
				meta := m
				title := titleFor(meta)
				selected := data.current != nil && p.expanded == meta.File && data.current.File == meta.File
				ui.Row(c.Key("review-row-"+meta.File)).FillWidth().Gap(theme.Space2).AlignItems(ui.Center).Padding(theme.Space2).
					Radius(theme.RadiusInput).Background(a.pal.Card).Border(theme.BorderHairline, a.pal.Hairline).Children(func() {
					checked := false
					if _, ok := p.chosen[meta.File]; ok {
						checked = true
					}
					components.Checkbox(c, &checked, components.CheckboxOptions{Key: "review-select-" + meta.File, Label: "选择会话 " + title, IconOnly: true, Disabled: snapshot.Busy, OnChange: func(bool) { a.toggleReviewSelection(p, meta) }}).Description("会话 ID " + meta.ID)
					row := ui.ButtonBase(c.Key("review-read-" + meta.File)).Label("查看会话 " + title).Description("会话 ID " + meta.ID).Grow(1).Basis(0).MinWidth(0).
						Padding(theme.Space2).Gap(theme.Space2).Radius(theme.RadiusInput).AlignItems(ui.Center).AccessSelected(selected).Expanded(selected).Disabled(snapshot.Busy)
					listRowFeedback(c, row, a.pal, selected)
					if p.refocus == meta.File {
						row.Focus().ScrollIntoView()
						p.refocus = ""
					}
					row.Children(func() {
						ui.Icon(c, icons.FileText).Size(theme.IconSmall, theme.IconSmall).TextColor(a.pal.Muted).Shrink(0)
						ui.Column(c).Grow(1).MinWidth(0).Gap(theme.Space1).Children(func() {
							ui.Text(c, title).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(a.pal.Text).SingleLine().Ellipsis("…").Tooltip(title)
							ui.Text(c, meta.Modified.Format("2006-01-02 15:04")).FontSize(theme.FontCaption).TextColor(a.pal.Muted).SingleLine()
						})
						ui.Icon(c, icons.ChevronRight).Size(theme.IconSmall, theme.IconSmall).TextColor(a.pal.Muted).Shrink(0)
					})
					if row.Clicked() {
						if selected {
							p.expanded = ""
						} else {
							a.readReview(p, meta, review.Cursor{}, nil)
						}
					}
				})
			}
			if data.current != nil && p.expanded == data.current.File {
				a.reviewEvidence(c, p, data, titleFor(*data.current), snapshot.Busy)
			}
		})
	})
}

func (a *App) reviewEvidence(c *ui.Context, p *reviewPage, data reviewResult, titleText string, busy bool) {
	ui.Column(c.Key("review-evidence")).FillWidth().Shrink(0).Padding(theme.Space3).Gap(theme.Space2).
		Radius(theme.RadiusCard).Background(a.pal.Card).Border(theme.BorderHairline, a.pal.Hairline).Children(func() {
		ui.Row(c).FillWidth().Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
			title := ui.Text(c, titleText).FontSize(theme.FontBody).FontWeight(theme.WeightLabel).TextColor(a.pal.Text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
			if p.revealEvidence {
				title.ScrollIntoView()
				p.revealEvidence = false
			}
			a.namedGhostButton(c, "review-evidence-close", "收起", busy, func() { p.refocus, p.expanded = data.current.File, "" })
		})
		ui.Text(c, fmt.Sprintf("会话证据 · 第 %d 段（每条最多 %d 字符）", len(data.history)+1, review.TextLimit)).FontSize(theme.FontCaption).TextColor(a.pal.Muted)
		ui.Row(c).FillWidth().Wrap().Gap(theme.Space1).Children(func() {
			a.namedGhostButton(c, "review-evidence-prev", "上一段", busy || len(data.history) == 0, func() { n := len(data.history); a.readReview(p, *data.current, data.history[n-1], data.history[:n-1]) })
			a.namedGhostButton(c, "review-evidence-next", "下一段", busy || !data.evidence.HasMore, func() {
				a.readReview(p, *data.current, data.evidence.Next, append(append([]review.Cursor(nil), data.history...), data.cursor))
			})
		})
		for _, warning := range data.evidence.Warnings {
			ui.Text(c, warning).FontSize(theme.FontCaption).TextColor(a.pal.Warning).Wrap()
		}
		if len(data.evidence.Entries) == 0 && !busy {
			ui.Text(c, "这一段没有可显示的记录。").FontSize(theme.FontSecondary).TextColor(a.pal.Muted).Wrap()
		}
		for _, ev := range data.evidence.Entries {
			ui.Text(c, fmt.Sprintf("%s · JSONL 行 %d", ev.Role, ev.Line)).FontSize(theme.FontSecondary).FontWeight(theme.WeightLabel).TextColor(a.pal.Muted)
			ui.Text(c, ev.Text).FontSize(theme.FontBody).TextColor(a.pal.Text).Wrap().Selectable()
			if len(ev.ToolNames) > 0 {
				ui.Text(c, "工具调用名称："+strings.Join(ev.ToolNames, ", ")).FontSize(theme.FontCaption).TextColor(a.pal.Muted).Wrap()
			}
			if ev.Truncated {
				ui.Text(c, "此条已截断，请核对原始记录").FontSize(theme.FontCaption).TextColor(a.pal.Warning)
			}
		}
	})
}
