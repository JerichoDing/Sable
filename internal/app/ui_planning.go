// 规划页（PP-03 Task 6/7）：清单/日程/提醒三页签 + 快速新建/编辑。
// 数据经规划 RPC 读取；手动刷新、规划变更事件及写入成功均会更新列表。
//
// 状态矩阵：清单/日程/提醒是非交互信息行，完成项用 ✓ + Muted；
// 过期用截止文字 + Danger；操作复用 ghostButton 的 hover/press/focus/
// disabled，保存/完成期间禁止重复提交，错误保留草稿并显示。
package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/business"
	"mygo-pilot/internal/chat"
	"mygo-pilot/internal/icons"
	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/theme"
)

// workspaceList is a project-bound listing shared by Memory and Planning.
// A committed mutation supersedes an older refresh without dropping the last
// good data (Invalidate would also clear that data). All finishes run on the UI thread.
type workspaceList[T any] struct {
	business.AsyncResource[T]
	active business.AsyncTicket
}

func finishWorkspaceLoad[T any](r *business.AsyncResource[T], t business.AsyncTicket, data T, err error) bool {
	if err != nil {
		return r.FinishError(t, err.Error())
	}
	return r.FinishSuccess(t, data)
}

func (r *workspaceList[T]) load(a *App, replace bool, fetch func() (T, error)) {
	if replace && r.Current().Busy {
		r.FinishError(r.active, "")
	}
	t, ok := r.StartLoad(a.projectRoot)
	if !ok {
		return
	}
	r.active = t
	if fetch == nil {
		r.FinishError(t, memoryDisconnected)
		a.invalidate()
		return
	}
	a.launchWorkspaceIO(func() func() {
		data, err := fetch()
		return func() {
			if a.projectRoot == t.Scope && finishWorkspaceLoad(&r.AsyncResource, t, data, err) {
				a.invalidate()
			}
		}
	})
	a.invalidate()
}

type planTodoDraft struct{ planNewTitle, planNewDue string }
type planningRow struct{ entity, id string }

type planningPageState struct {
	planTab            int
	planTodos          workspaceList[[]protocol.Todo]
	planEvents         workspaceList[[]protocol.CalendarEvent]
	planRems           workspaceList[[]protocol.PlanningReminder]
	planGroups         workspaceList[[]protocol.PlanningGroup]
	planTags           workspaceList[[]protocol.PlanningTag]
	planDraft          business.DraftForm[planTodoDraft]
	planEdit           *planningEditor
	planEditorSave     business.MutationGuard
	planDeleteID       planningRow
	planCompleting     map[planningRow]*business.MutationGuard
	planQuery, planErr string
	planningOverride   chat.PlanningPort
}

func (a *App) planningClient() chat.PlanningPort {
	if a.planningOverride != nil {
		return a.planningOverride
	}
	return a.piClient()
}

func (a *App) ensurePlanningContext() {
	if !a.planTodos.EnsureScope(a.projectRoot) {
		return
	}
	a.planEvents.EnsureScope(a.projectRoot)
	a.planRems.EnsureScope(a.projectRoot)
	a.planGroups.EnsureScope(a.projectRoot)
	a.planTags.EnsureScope(a.projectRoot)
	a.planDraft.Open(planTodoDraft{})
	a.openPlanningEditor(nil)
	a.planCompleting, a.planDeleteID = nil, planningRow{}
	a.planTab, a.planQuery = 0, ""
}

// Called at both workspace switch entry points, even if these pages are not visible.
func (a *App) resetWorkspacePages() {
	a.delegation = nil
	a.ensureMemoryContext()
	a.ensurePlanningContext()
	a.review = nil
}

func (a *App) planningLoading() bool {
	return a.planTodos.Current().Busy || a.planEvents.Current().Busy || a.planRems.Current().Busy || a.planGroups.Current().Busy || a.planTags.Current().Busy
}

func (a *App) planningLoadError() string {
	for _, err := range []string{a.planTodos.Current().Err, a.planEvents.Current().Err, a.planRems.Current().Err, a.planGroups.Current().Err, a.planTags.Current().Err} {
		if err != "" {
			return "刷新失败：" + err
		}
	}
	return ""
}

// planningView 画规划页。
func (a *App) planningView(c *ui.Context) {
	a.ensurePlanningContext()
	loading := a.planningLoading()
	a.pal = theme.PaletteFor(c.Theme())
	ui.Column(c).Fill().Padding(topBar(c)+theme.Space2, pagePad, theme.Space5, pagePad).
		Gap(theme.Space4).Children(func() {
		a.pageHeading(c, "规划", "清单、日程与提醒")
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(theme.Space2).Wrap().Children(func() {
			if segmented(c, &a.planTab, "清单", "日程", "提醒", "分组与标签") {
				a.refreshPlanning()
			}
			ui.Box(c).Grow(1)
			label := "刷新"
			if loading {
				label = "刷新中…"
			}
			a.ghostButton(c, "planning-refresh", label, loading, func() { a.refreshPlanning() })
		})
		errText := a.planErr
		if errText == "" {
			errText = a.planningLoadError()
		}
		if errText != "" {
			ui.Text(c, errText).FontSize(theme.FontCaption).TextColor(a.pal.Danger).SingleLine().Ellipsis("…").Tooltip(errText)
		}
		if a.planEdit != nil {
			a.planningEditorView(c)
			return
		}
		ui.TextInput(c, &a.planQuery).Label("planning-search").Placeholder("搜索任务或日程").FillWidth()
		switch a.planTab {
		case 3:
			a.planningMetadataView(c)
		case 1:
			a.planEventsList(c)
		case 2:
			a.planRemsList(c)
		default:
			a.planTodoTab(c)
		}
	})
}

// planTodoTab 清单页签：快速新建 + 分组列表。
func (a *App) planTodoTab(c *ui.Context) {
	ui.Column(c).Gap(theme.Space3).Fill().Children(func() {
		a.planNewTodoRow(c)
		ui.Scroll(c.Key("planning-todo-list")).Grow(1).Children(func() {
			ui.Column(c).Gap(theme.Space1).Children(func() {
				open, done := business.SplitTodos(a.planTodos.Current().Data)
				if len(open)+len(done) == 0 {
					ui.Text(c, "（暂无清单项——输入标题回车创建）").
						FontSize(theme.FontCaption).TextColor(a.pal.Muted)
				}
				a.pageSection(c, "进行中")
				for i := range open {
					a.planTodoRow(c, open[i])
				}
				if len(done) > 0 {
					a.pageSection(c, "已完成")
					for i := range done {
						a.planTodoRow(c, done[i])
					}
				}
			})
		})
	})
}

// planNewTodoRow 标题单独占行，截止与添加保持窄窗可用。
func (a *App) planNewTodoRow(c *ui.Context) {
	ui.Column(c).Shrink(0).Gap(theme.Space2).Children(func() {
		if ui.TextInput(c, &a.planDraft.Value.planNewTitle).Placeholder("新清单标题…").FillWidth().Label("planning-new-todo").Disabled(a.planDraft.Busy()).Submitted() {
			a.createPlanTodo()
		}
		ui.Row(c).Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
			ui.TextInput(c, &a.planDraft.Value.planNewDue).Placeholder("截止（如 2026-11-11 15:00）").Grow(1).MinWidth(0).Label("planning-new-due").Disabled(a.planDraft.Busy())
			label := "添加"
			if a.planDraft.Busy() {
				label = "添加中…"
			}
			a.namedGhostButton(c, "planning-add", label, a.planDraft.Busy() || strings.TrimSpace(a.planDraft.Value.planNewTitle) == "", a.createPlanTodo)
		})
	})
}

func (a *App) createPlanTodo() {
	a.ensurePlanningContext()
	if a.planDraft.Busy() {
		return
	}
	var req protocol.CreateTodoRequest
	t, err := a.planDraft.Start(a.projectRoot, func(d planTodoDraft) error {
		var err error
		req, err = business.BuildCreateTodoRequest(d.planNewTitle, d.planNewDue)
		return err
	})
	if err != nil {
		a.planErr = err.Error()
		a.invalidate()
		return
	}
	client := a.planningClient()
	if client == nil {
		err = fmt.Errorf("sidecar 未连接，草稿已保留")
		a.planDraft.Finish(t, err)
		a.planErr = err.Error()
		a.invalidate()
		return
	}
	a.planErr = ""
	a.launchWorkspaceIO(func() func() {
		_, err := client.CreateTodo(context.Background(), req)
		return func() {
			if a.projectRoot != t.Scope || !a.planDraft.Finish(t, err) {
				return
			}
			if err != nil {
				a.planErr = err.Error()
			} else {
				if !a.planDraft.Dirty() {
					a.planDraft.Open(planTodoDraft{})
				}
				a.requestPlanning(true)
			}
			a.invalidate()
		}
	})
	a.invalidate()
}

// planTodoRow 一行清单项。
func (a *App) planTodoRow(c *ui.Context, t protocol.Todo) {
	if !a.matchesPlanning(t.Title, t.Notes) {
		return
	}
	row := ui.Row(c.Key("todo-item-"+t.ID)).FillWidth().
		Padding(theme.Space2, theme.Space3).Radius(theme.RadiusCard).
		Gap(theme.Space2).AlignItems(ui.Center).Wrap().Label("todo-item-" + t.ID)
	if row.Hovered() {
		row.Background(a.pal.Hover)
	}
	titleColor := a.pal.Text
	if t.Status == "completed" {
		titleColor = a.pal.Muted
	}
	row.Children(func() {
		// 完成按钮（左侧圆点语义）。
		done := t.Status == "completed"
		overdue := !done && t.DueAt > 0 && t.DueAt < time.Now().UnixMilli()
		dot := a.pal.Hairline
		if done {
			dot = a.pal.Success
		} else if overdue {
			dot = a.pal.Danger
		}
		mark := icons.Circle
		if done {
			mark = icons.CheckCircle
		}
		ui.Icon(c, mark).Size(theme.IconBody, theme.IconBody).TextColor(dot).Shrink(0)
		ui.Text(c, t.Title).FontSize(theme.FontBody).TextColor(titleColor).
			SingleLine().Ellipsis("…").Tooltip(t.Title).Grow(1).MinWidth(140)
		if t.Priority != "" {
			ui.Text(c, t.Priority).FontSize(theme.FontCaption).TextColor(a.pal.Muted)
		}
		if t.DueAt > 0 {
			dueCol := a.pal.Muted
			if overdue {
				dueCol = a.pal.Danger
			}
			ui.Text(c, dueLabel(t.DueAt)).FontSize(theme.FontCaption).TextColor(dueCol)
		}
		a.namedGhostButton(c, "planning-edit-"+t.ID, "编辑", a.planRowBusy("todo", t.ID), func() { a.editPlanTodo(t) })
		a.namedGhostButton(c, "planning-remind-"+t.ID, "提醒", a.planRowBusy("todo", t.ID), func() { a.openPlanningEditor(&planningEditor{entity: "reminder", title: t.Title, targetID: t.ID}) })
		a.planDeleteButton(c, "todo", t.ID)
		if done {
			a.namedGhostButton(c, "todo-restore-"+t.ID, "恢复", a.planRowBusy("todo", t.ID), func() { a.mutatePlan(protocol.PlanningMutation{Entity: "todo", Action: "restore", ID: t.ID}) })
		}
		if !done {
			a.namedGhostButton(c, "todo-complete-"+t.ID, "完成", a.planRowBusy("todo", t.ID), func() { a.completePlanTodo(t.ID) })
		}
	})
}

// planEventsList 日程页签（按日分组）。
func (a *App) planEventsList(c *ui.Context) {
	planEvents := a.planEvents.Current().Data
	a.namedGhostButton(c, "planning-new-event", "新建日程", false, func() { a.openPlanningEditor(&planningEditor{entity: "event"}) })
	ui.Scroll(c.Key("planning-event-list")).Grow(1).Children(func() {
		ui.Column(c).Gap(theme.Space1).Children(func() {
			if len(planEvents) == 0 {
				ui.Text(c, "（暂无日程）").FontSize(theme.FontCaption).TextColor(a.pal.Muted)
			}
			var lastDay string
			for _, ev := range planEvents {
				if !a.matchesPlanning(ev.Title, ev.Notes) {
					continue
				}
				date := time.UnixMilli(ev.StartAt)
				day := date.Format("2006-01-02") + " 周" + weekdayName(int(date.Weekday()))
				if day != lastDay {
					lastDay = day
					a.pageSection(c, day)
				}
				row := ui.Row(c.Key("event-item-"+ev.ID)).FillWidth().
					Padding(theme.Space2, theme.Space3).Radius(theme.RadiusCard).
					Gap(theme.Space2).AlignItems(ui.Center).Wrap().Label("event-item-" + ev.ID)
				if row.Hovered() {
					row.Background(a.pal.Hover)
				}
				row.Children(func() {
					ui.Text(c, time.UnixMilli(ev.StartAt).Format("15:04")).
						FontSize(theme.FontCaption).FontWeight(theme.WeightLabel).
						TextColor(a.pal.AccentInk)
					ui.Text(c, ev.Title).FontSize(theme.FontBody).TextColor(a.pal.Text).
						SingleLine().Ellipsis("…").Tooltip(ev.Title).Grow(1).MinWidth(140)
					a.namedGhostButton(c, "planning-edit-"+ev.ID, "编辑", a.planRowBusy("event", ev.ID), func() { a.editPlanEvent(ev) })
					a.namedGhostButton(c, "planning-remind-"+ev.ID, "提醒", a.planRowBusy("event", ev.ID), func() {
						a.openPlanningEditor(&planningEditor{entity: "reminder", title: ev.Title, targetID: ev.ID, groupScope: 1})
					})
					a.planDeleteButton(c, "event", ev.ID)
				})
			}
		})
	})
}

// planRemsList 提醒页签。
func (a *App) planRemsList(c *ui.Context) {
	planRems := a.planRems.Current().Data
	ui.Scroll(c.Key("planning-reminder-list")).Grow(1).Children(func() {
		ui.Column(c).Gap(theme.Space1).Children(func() {
			if len(planRems) == 0 {
				ui.Text(c, "（暂无提醒）").FontSize(theme.FontCaption).TextColor(a.pal.Muted)
			}
			for _, r := range planRems {
				row := ui.Row(c.Key("reminder-item-"+r.ID)).FillWidth().
					Padding(theme.Space2, theme.Space3).Radius(theme.RadiusCard).
					Gap(theme.Space2).AlignItems(ui.Center).Wrap().Label("reminder-item-" + r.ID)
				if row.Hovered() {
					row.Background(a.pal.Hover)
				}
				row.Children(func() {
					dot := a.pal.Success
					if !r.Acked {
						dot = a.pal.Warning
					}
					ui.Box(c).Size(theme.Space2, theme.Space2).Shrink(0).Radius(theme.RadiusPill).Background(dot)
					ui.Text(c, time.UnixMilli(r.TriggerAt).Format("01-02 15:04")).
						FontSize(theme.FontCaption).TextColor(a.pal.Muted)
					targetText := fmt.Sprintf("%s（%s）", r.TargetType, r.TargetID)
					ui.Text(c, targetText).
						FontSize(theme.FontBody).TextColor(a.pal.Text).SingleLine().Ellipsis("…").Tooltip(targetText).Grow(1).MinWidth(120)
					status := "待触发"
					if r.DeliveredAt > 0 {
						status = "待确认"
					}
					if r.Acked {
						status = "已确认"
					}
					ui.Text(c, status).FontSize(theme.FontCaption).TextColor(a.pal.Muted)
					if !r.Acked {
						a.namedGhostButton(c, "reminder-ack-"+r.ID, "确认", a.planRowBusy("reminder", r.ID), func() { a.ackPlanReminder(r.ID) })
						a.namedGhostButton(c, "reminder-snooze-"+r.ID, "推迟10分钟", a.planRowBusy("reminder", r.ID), func() {
							a.mutatePlan(protocol.PlanningMutation{Entity: "reminder", Action: "snooze", ID: r.ID, TriggerAt: time.Now().Add(10 * time.Minute).UnixMilli()})
						})
					}
					a.planDeleteButton(c, "reminder", r.ID)
				})
			}
		})
	})
}

// Lists settle independently: a failing metadata RPC cannot erase cached
// groups/tags or hide a successful update to the task list.
func (a *App) refreshPlanning() { a.requestPlanning(false) }
func (a *App) requestPlanning(replace bool) {
	a.ensurePlanningContext()
	if !replace && a.planningLoading() {
		return
	}
	client := a.planningClient()
	if client == nil {
		a.planTodos.load(a, replace, nil)
		return
	}
	ctx := context.Background()
	a.planTodos.load(a, replace, func() ([]protocol.Todo, error) {
		res, err := client.ListTodos(ctx, protocol.ListTodosRequest{})
		return res.Todos, err
	})
	a.planEvents.load(a, replace, func() ([]protocol.CalendarEvent, error) {
		res, err := client.ListCalendarEvents(ctx, protocol.ListCalendarEventsRequest{})
		return res.Events, err
	})
	a.planRems.load(a, replace, func() ([]protocol.PlanningReminder, error) {
		res, err := client.ListReminders(ctx)
		return res.Reminders, err
	})
	if extra, ok := client.(planningEditorAPI); ok {
		a.planGroups.load(a, replace, func() ([]protocol.PlanningGroup, error) {
			res, err := extra.ListPlanningGroups(ctx)
			return res.Groups, err
		})
		a.planTags.load(a, replace, func() ([]protocol.PlanningTag, error) {
			res, err := extra.ListPlanningTags(ctx)
			return res.Tags, err
		})
	}
}

func (a *App) planRowBusy(entity, id string) bool {
	if d := a.planEdit; d != nil && d.entity == entity && d.id == id && a.planEditorSave.Busy() {
		return true
	}
	guard := a.planCompleting[planningRow{entity, id}]
	return guard != nil && guard.Busy()
}

func (a *App) runPlanMutation(key planningRow, write func() error) {
	if a.planRowBusy(key.entity, key.id) {
		return
	}
	if a.planCompleting == nil {
		a.planCompleting = make(map[planningRow]*business.MutationGuard)
	}
	guard := a.planCompleting[key]
	if guard == nil {
		guard = new(business.MutationGuard)
		a.planCompleting[key] = guard
	}
	t, ok := guard.Start(a.projectRoot)
	if !ok {
		return
	}
	a.planErr = ""
	a.launchWorkspaceIO(func() func() {
		err := write()
		return func() {
			if a.projectRoot != t.Scope || a.planCompleting[key] != guard || !guard.Finish(t) {
				return
			}
			delete(a.planCompleting, key)
			if err != nil {
				a.planErr = err.Error()
			} else {
				if a.planDeleteID == key {
					a.planDeleteID = planningRow{}
				}
				a.requestPlanning(true)
			}
			a.invalidate()
		}
	})
	a.invalidate()
}

func (a *App) completePlanTodo(id string) {
	a.ensurePlanningContext()
	client := a.planningClient()
	if client == nil {
		a.planErr = "sidecar 未连接"
		a.invalidate()
		return
	}
	a.runPlanMutation(planningRow{"todo", id}, func() error { return client.CompleteTodo(context.Background(), id) })
}

// dueLabel 截止倒计时（过期标红由调用方配色）。
func dueLabel(ms int64) string {
	d := time.Until(time.UnixMilli(ms))
	if d < 0 {
		return "已过期"
	}
	if d < time.Hour {
		return fmt.Sprintf("%d 分钟后", int(d.Minutes()))
	}
	if d < 24*time.Hour {
		return fmt.Sprintf("%d 小时后", int(d.Hours()))
	}
	return time.UnixMilli(ms).Format("01-02")
}

func (a *App) ackPlanReminder(id string) {
	a.ensurePlanningContext()
	client := a.planningClient()
	if client == nil {
		a.planErr = "sidecar 未连接"
		a.invalidate()
		return
	}
	a.runPlanMutation(planningRow{"reminder", id}, func() error { return client.AckReminder(context.Background(), id) })
}
