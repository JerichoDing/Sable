package app

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/business"
	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/theme"
)

type planningEditor struct {
	entity, id, title, notes, start, end, targetID, groupID string
	priority, groupScope                                    int
	allDay                                                  bool
	tagIDs                                                  []string
	status                                                  string
}

type planningEditorAPI interface {
	UpdateTodo(context.Context, protocol.UpdateTodoRequest) (protocol.Todo, error)
	CreateCalendarEvent(context.Context, protocol.CreateCalendarEventRequest) (protocol.CalendarEvent, error)
	UpdateCalendarEvent(context.Context, protocol.UpdateCalendarEventRequest) (protocol.CalendarEvent, error)
	CreateReminder(context.Context, protocol.CreateReminderRequest) (protocol.PlanningReminder, error)
	MutatePlanning(context.Context, protocol.PlanningMutation) error
	ListPlanningGroups(context.Context) (protocol.ListGroupsResponse, error)
	ListPlanningTags(context.Context) (protocol.ListTagsResponse, error)
	CreatePlanningGroup(context.Context, protocol.CreateGroupRequest) (protocol.PlanningGroup, error)
	CreatePlanningTag(context.Context, string) (protocol.PlanningTag, error)
}

func (a *App) planningEditorClient() planningEditorAPI {
	client, _ := a.planningClient().(planningEditorAPI)
	return client
}
func planningDate(ms int64) string {
	if ms == 0 {
		return ""
	}
	return time.UnixMilli(ms).Format("2006-01-02 15:04")
}

// Opening/cancelling an editor creates a new owner even for the same row.
func (a *App) openPlanningEditor(d *planningEditor) {
	a.planEditorSave.Invalidate()
	a.planEdit, a.planErr = d, ""
}

func (a *App) editPlanTodo(t protocol.Todo) {
	a.openPlanningEditor(&planningEditor{entity: "todo", id: t.ID, title: t.Title, notes: t.Notes, start: planningDate(t.DueAt), groupID: t.GroupID, tagIDs: append([]string{}, t.TagIDs...), status: t.Status, priority: map[string]int{"": 0, "low": 1, "medium": 2, "high": 3}[t.Priority]})
}
func (a *App) editPlanEvent(e protocol.CalendarEvent) {
	a.openPlanningEditor(&planningEditor{entity: "event", id: e.ID, title: e.Title, notes: e.Notes, start: planningDate(e.StartAt), end: planningDate(e.EndAt), allDay: e.AllDay, groupID: e.GroupID, tagIDs: append([]string{}, e.TagIDs...)})
}

// Explicit editor states: editable/saving/error. Save failures retain every
// draft field; cancel never mutates storage. Native controls supply focus states.
func (a *App) planningEditorView(c *ui.Context) {
	draft, saving := a.planEdit, a.planEditorSave.Busy()
	ui.Scroll(c.Key("planning-editor-scroll")).Grow(1).Children(func() {
		ui.Column(c).FillWidth().Gap(theme.Space3).Disabled(saving).Children(func() {
			ui.TextInput(c, &draft.title).Label("planning-edit-title").Placeholder("标题或名称").FillWidth().Disabled(saving)
			if draft.entity == "todo" || draft.entity == "event" {
				ui.TextArea(c, &draft.notes).Label("planning-edit-notes").Placeholder("备注").FillWidth().Height(theme.ControlHeightRow * 3).Disabled(saving)
				ui.TextInput(c, &draft.start).Label("planning-edit-start").Placeholder("截止或开始时间：YYYY-MM-DD HH:MM").FillWidth().Disabled(saving)
				if draft.entity == "todo" {
					segmented(c, &draft.priority, "无优先级", "低", "中", "高")
				} else {
					ui.TextInput(c, &draft.end).Label("planning-edit-end").Placeholder("结束时间：YYYY-MM-DD HH:MM").FillWidth().Disabled(saving)
					ui.Checkbox(c, &draft.allDay, "全天日程").Label("planning-edit-allday")
				}
				ui.Row(c).Wrap().Gap(theme.Space2).Children(func() {
					a.namedGhostButton(c, "planning-group-none", "不分组", saving, func() { draft.groupID = "" })
					for _, group := range a.planGroups.Current().Data {
						if (draft.entity == "todo" && group.Scope != "todo") || (draft.entity == "event" && group.Scope != "calendar") {
							continue
						}
						label := group.Name
						if draft.groupID == group.ID {
							label = "✓ " + label
						}
						a.namedGhostButton(c, "planning-group-"+group.ID, label, saving, func() { draft.groupID = group.ID })
					}
				})
				ui.Row(c).Wrap().Gap(theme.Space2).Children(func() {
					for _, tag := range a.planTags.Current().Data {
						selected := false
						for _, id := range draft.tagIDs {
							selected = selected || id == tag.ID
						}
						if ui.Checkbox(c.Key("planning-tag-"+tag.ID), &selected, tag.Name).Disabled(saving).Changed() {
							var ids []string
							for _, id := range draft.tagIDs {
								if id != tag.ID {
									ids = append(ids, id)
								}
							}
							if selected {
								ids = append(ids, tag.ID)
							}
							draft.tagIDs = ids
						}
					}
				})
			}
			if draft.entity == "group" {
				segmented(c, &draft.groupScope, "任务分组", "日程分组")
			}
			if draft.entity == "reminder" {
				ui.TextInput(c, &draft.start).Label("planning-edit-trigger").Placeholder("提醒时间：YYYY-MM-DD HH:MM").FillWidth()
			}
			ui.Row(c).Gap(theme.Space2).Children(func() {
				a.namedGhostButton(c, "planning-edit-cancel", "取消", saving, func() { a.openPlanningEditor(nil) })
				a.namedGhostButton(c, "planning-edit-save", "保存", saving, func() { a.savePlanningEditor(draft) })
			})
		})
	})
}
func (a *App) savePlanningEditor(draft *planningEditor) {
	a.ensurePlanningContext()
	if draft == nil || a.planEdit != draft || a.planRowBusy(draft.entity, draft.id) {
		return
	}
	parsed, err := business.BuildCreateTodoRequest(draft.title, draft.start)
	if err != nil {
		a.planErr = err.Error()
		return
	}
	var end int64
	if draft.end != "" {
		p, err := business.BuildCreateTodoRequest(draft.title, draft.end)
		if err != nil {
			a.planErr = err.Error()
			return
		}
		end = p.DueAt
	}
	if draft.entity == "event" && (parsed.DueAt == 0 || end > 0 && end < parsed.DueAt) {
		a.planErr = "日程需要开始时间，结束不能早于开始"
		return
	}
	if draft.entity == "reminder" && parsed.DueAt == 0 {
		a.planErr = "请填写提醒时间"
		return
	}
	client := a.planningEditorClient()
	if client == nil {
		a.planErr = "规划服务未连接"
		return
	}
	t, ok := a.planEditorSave.Start(a.projectRoot)
	if !ok {
		return
	}
	a.planErr = ""
	snapshot := *draft
	snapshot.tagIDs = append([]string(nil), draft.tagIDs...)
	a.launchWorkspaceIO(func() func() {
		var err error
		switch snapshot.entity {
		case "todo":
			_, err = client.UpdateTodo(context.Background(), protocol.UpdateTodoRequest{Todo: protocol.Todo{ID: snapshot.id, Title: parsed.Title, Notes: snapshot.notes, DueAt: parsed.DueAt, Status: snapshot.status, Priority: []string{"", "low", "medium", "high"}[snapshot.priority], GroupID: snapshot.groupID, TagIDs: snapshot.tagIDs}})
		case "event":
			event := protocol.CalendarEvent{ID: snapshot.id, Title: parsed.Title, Notes: snapshot.notes, StartAt: parsed.DueAt, EndAt: end, AllDay: snapshot.allDay, GroupID: snapshot.groupID, TagIDs: snapshot.tagIDs}
			if snapshot.id == "" {
				_, err = client.CreateCalendarEvent(context.Background(), protocol.CreateCalendarEventRequest{Title: event.Title, Notes: event.Notes, StartAt: event.StartAt, EndAt: event.EndAt, AllDay: event.AllDay, GroupID: event.GroupID, TagIDs: event.TagIDs})
			} else {
				_, err = client.UpdateCalendarEvent(context.Background(), protocol.UpdateCalendarEventRequest{CalendarEvent: event})
			}
		case "group":
			if snapshot.id == "" {
				_, err = client.CreatePlanningGroup(context.Background(), protocol.CreateGroupRequest{Name: parsed.Title, Scope: []string{"todo", "calendar"}[snapshot.groupScope]})
			} else {
				err = client.MutatePlanning(context.Background(), protocol.PlanningMutation{Entity: "group", Action: "update", ID: snapshot.id, Name: parsed.Title})
			}
		case "tag":
			if snapshot.id == "" {
				_, err = client.CreatePlanningTag(context.Background(), parsed.Title)
			} else {
				err = client.MutatePlanning(context.Background(), protocol.PlanningMutation{Entity: "tag", Action: "update", ID: snapshot.id, Name: parsed.Title})
			}
		case "reminder":
			_, err = client.CreateReminder(context.Background(), protocol.CreateReminderRequest{TargetType: []string{"todo", "calendar_event"}[snapshot.groupScope], TargetID: snapshot.targetID, TriggerAt: parsed.DueAt})
		}
		return func() {
			if a.projectRoot != t.Scope || a.planEdit != draft || !a.planEditorSave.Finish(t) {
				return
			}
			if err != nil {
				a.planErr = err.Error()
			} else {
				a.openPlanningEditor(nil)
				a.requestPlanning(true)
			}
			a.invalidate()
		}
	})
	a.invalidate()
}

func (a *App) mutatePlan(req protocol.PlanningMutation) {
	a.ensurePlanningContext()
	if a.planRowBusy(req.Entity, req.ID) {
		return
	}
	client := a.planningEditorClient()
	if client == nil {
		a.planErr = "规划服务未连接"
		return
	}
	key := planningRow{req.Entity, req.ID}
	if req.Action == "delete" && a.planDeleteID != key {
		a.planDeleteID = key
		a.invalidate()
		return
	}
	a.runPlanMutation(key, func() error { return client.MutatePlanning(context.Background(), req) })
}
func (a *App) planDeleteButton(c *ui.Context, entity, id string) {
	key := planningRow{entity, id}
	label := "删除"
	if a.planDeleteID == key {
		label = "确认删除"
	}
	busy := a.planRowBusy(entity, id)
	a.namedGhostButton(c, "planning-delete-"+id, label, busy, func() { a.mutatePlan(protocol.PlanningMutation{Entity: entity, Action: "delete", ID: id}) })
	if a.planDeleteID == key {
		a.namedGhostButton(c, "planning-delete-cancel-"+id, "取消", busy, func() { a.planDeleteID = planningRow{} })
	}
}
func (a *App) planningMetadataView(c *ui.Context) {
	ui.Row(c).Gap(theme.Space2).Children(func() {
		a.namedGhostButton(c, "planning-new-group", "新建分组", false, func() { a.openPlanningEditor(&planningEditor{entity: "group"}) })
		a.namedGhostButton(c, "planning-new-tag", "新建标签", false, func() { a.openPlanningEditor(&planningEditor{entity: "tag"}) })
	})
	ui.Scroll(c.Key("planning-metadata")).Grow(1).Children(func() {
		ui.Column(c).FillWidth().Gap(theme.Space2).Children(func() {
			for _, group := range a.planGroups.Current().Data {
				ui.Row(c).FillWidth().Gap(theme.Space2).Children(func() {
					ui.Text(c, group.Name).FontSize(theme.FontBody).TextColor(a.pal.Text).Grow(1)
					a.namedGhostButton(c, "planning-edit-"+group.ID, "编辑", a.planRowBusy("group", group.ID), func() {
						a.openPlanningEditor(&planningEditor{entity: "group", id: group.ID, title: group.Name, groupScope: map[string]int{"todo": 0, "calendar": 1}[group.Scope]})
					})
					a.planDeleteButton(c, "group", group.ID)
				})
			}
			for _, tag := range a.planTags.Current().Data {
				ui.Row(c).FillWidth().Gap(theme.Space2).Children(func() {
					ui.Text(c, tag.Name).FontSize(theme.FontBody).TextColor(a.pal.Text).Grow(1)
					a.namedGhostButton(c, "planning-edit-"+tag.ID, "编辑", a.planRowBusy("tag", tag.ID), func() { a.openPlanningEditor(&planningEditor{entity: "tag", id: tag.ID, title: tag.Name}) })
					a.planDeleteButton(c, "tag", tag.ID)
				})
			}
		})
	})
}
func (a *App) matchesPlanning(title, notes string) bool {
	planQuery := a.planQuery
	return planQuery == "" || strings.Contains(strings.ToLower(title+" "+notes), strings.ToLower(strings.TrimSpace(planQuery)))
}
