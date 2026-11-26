package app

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"sable/internal/business"
	"sable/internal/planning"
	"sable/internal/theme"
)

type planningEditor struct {
	entity, id, title, notes, start, end, targetID, groupID string
	priority, groupScope                                    int
	allDay                                                  bool
	tagIDs                                                  []string
	status                                                  string
	updatedAt                                               int64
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

func (a *App) editPlanTodo(t planning.Todo) {
	var due int64
	if t.DueAt != nil {
		due = *t.DueAt
	}
	gid := ""
	if t.GroupID != nil {
		gid = *t.GroupID
	}
	tagIDs := make([]string, 0, len(t.Tags))
	for _, tg := range t.Tags {
		tagIDs = append(tagIDs, tg.ID)
	}
	a.openPlanningEditor(&planningEditor{
		entity:    "todo",
		id:        t.ID,
		title:     t.Title,
		notes:     t.Notes,
		start:     planningDate(due),
		groupID:   gid,
		tagIDs:    tagIDs,
		status:    t.Status,
		updatedAt: t.UpdatedAt,
		priority:  map[string]int{"": 0, planning.PriorityLow: 1, planning.PriorityMedium: 2, planning.PriorityHigh: 3}[t.Priority],
	})
}

func (a *App) editPlanEvent(e planning.CalendarEvent) {
	var end int64
	if e.EndAt != nil {
		end = *e.EndAt
	}
	gid := ""
	if e.CalendarGroupID != nil {
		gid = *e.CalendarGroupID
	}
	tagIDs := make([]string, 0, len(e.Tags))
	for _, tg := range e.Tags {
		tagIDs = append(tagIDs, tg.ID)
	}
	a.openPlanningEditor(&planningEditor{
		entity:    "event",
		id:        e.ID,
		title:     e.Title,
		notes:     e.Notes,
		start:     planningDate(e.StartAt),
		end:       planningDate(end),
		allDay:    e.AllDay,
		groupID:   gid,
		tagIDs:    tagIDs,
		updatedAt: e.UpdatedAt,
	})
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
						if (draft.entity == "todo" && group.Kind != planning.GroupKindPlanning) || (draft.entity == "event" && group.Kind != planning.GroupKindCalendar) {
							continue
						}
						label := group.Name
						if draft.groupID == group.ID {
							label = "✓ " + label
						}
						gID := group.ID
						a.namedGhostButton(c, "planning-group-"+gID, label, saving, func() { draft.groupID = gID })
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
	var startAt int64
	if parsed.DueAt != nil {
		startAt = *parsed.DueAt
	}
	var end int64
	if draft.end != "" {
		p, err := business.BuildCreateTodoRequest(draft.title, draft.end)
		if err != nil {
			a.planErr = err.Error()
			return
		}
		if p.DueAt != nil {
			end = *p.DueAt
		}
	}
	if draft.entity == "event" && (startAt == 0 || (end > 0 && end < startAt)) {
		a.planErr = "日程需要开始时间，结束不能早于开始"
		return
	}
	if draft.entity == "reminder" && startAt == 0 {
		a.planErr = "请填写提醒时间"
		return
	}
	svc, _, _ := a.planningHost()
	if svc == nil {
		a.planErr = "规划数据库未就绪"
		return
	}
	t, ok := a.planEditorSave.Start(a.projectRoot)
	if !ok {
		return
	}
	a.planErr = ""
	snapshot := *draft
	snapshot.tagIDs = append([]string(nil), draft.tagIDs...)
	priorities := []string{"", planning.PriorityLow, planning.PriorityMedium, planning.PriorityHigh}
	prio := ""
	if snapshot.priority >= 0 && snapshot.priority < len(priorities) {
		prio = priorities[snapshot.priority]
	}
	projectRoot := a.projectRoot
	a.launchWorkspaceIO(func() func() {
		ctx := context.Background()
		var saveErr error
		switch snapshot.entity {
		case "todo":
			if snapshot.id == "" {
				var duePtr *int64
				if startAt > 0 {
					v := startAt
					duePtr = &v
				}
				var grpPtr *string
				if snapshot.groupID != "" {
					g := snapshot.groupID
					grpPtr = &g
				}
				_, saveErr = svc.CreateTodo(ctx, planning.CreateTodoInput{
					Title:       strings.TrimSpace(snapshot.title),
					Notes:       snapshot.notes,
					Priority:    prio,
					DueAt:       duePtr,
					GroupID:     grpPtr,
					WorkspaceID: projectRoot,
					TagIDs:      snapshot.tagIDs,
				})
				break
			}
			duePatch := planning.PatchNull[int64]()
			if startAt > 0 {
				duePatch = planning.PatchValue(startAt)
			}
			grpPatch := planning.PatchNull[string]()
			if snapshot.groupID != "" {
				grpPatch = planning.PatchValue(snapshot.groupID)
			}
			var exp *int64
			if snapshot.updatedAt > 0 {
				v := snapshot.updatedAt
				exp = &v
			}
			_, saveErr = svc.UpdateTodo(ctx, planning.UpdateTodoInput{
				ID:                snapshot.id,
				ExpectedUpdatedAt: exp,
				Title:             planning.PatchValue(strings.TrimSpace(snapshot.title)),
				Notes:             planning.PatchValue(snapshot.notes),
				Priority:          planning.PatchValue(prio),
				DueAt:             duePatch,
				GroupID:           grpPatch,
				TagIDs:            planning.PatchValue(snapshot.tagIDs),
			})
		case "event":
			if snapshot.id == "" {
				var endPtr *int64
				if end > 0 {
					v := end
					endPtr = &v
				}
				var grpPtr *string
				if snapshot.groupID != "" {
					g := snapshot.groupID
					grpPtr = &g
				}
				_, saveErr = svc.CreateCalendarEvent(ctx, planning.CreateCalendarEventInput{
					Title:           strings.TrimSpace(snapshot.title),
					Notes:           snapshot.notes,
					StartAt:         startAt,
					EndAt:           endPtr,
					AllDay:          snapshot.allDay,
					CalendarGroupID: grpPtr,
					WorkspaceID:     projectRoot,
					TagIDs:          snapshot.tagIDs,
				})
			} else {
				endPatch := planning.PatchNull[int64]()
				if end > 0 {
					endPatch = planning.PatchValue(end)
				}
				grpPatch := planning.PatchNull[string]()
				if snapshot.groupID != "" {
					grpPatch = planning.PatchValue(snapshot.groupID)
				}
				var exp *int64
				if snapshot.updatedAt > 0 {
					v := snapshot.updatedAt
					exp = &v
				}
				_, saveErr = svc.UpdateCalendarEvent(ctx, planning.UpdateCalendarEventInput{
					ID:                snapshot.id,
					ExpectedUpdatedAt: exp,
					Title:             planning.PatchValue(strings.TrimSpace(snapshot.title)),
					Notes:             planning.PatchValue(snapshot.notes),
					StartAt:           planning.PatchValue(startAt),
					EndAt:             endPatch,
					AllDay:            planning.PatchValue(snapshot.allDay),
					CalendarGroupID:   grpPatch,
					TagIDs:            planning.PatchValue(snapshot.tagIDs),
				})
			}
		case "group":
			kind := planning.GroupKindPlanning
			if snapshot.groupScope == 1 {
				kind = planning.GroupKindCalendar
			}
			_, saveErr = svc.CreateGroup(ctx, planning.CreateGroupInput{
				Kind: kind,
				Name: strings.TrimSpace(snapshot.title),
			})
		case "tag":
			_, saveErr = svc.CreateTag(ctx, planning.CreateTagInput{
				Name: strings.TrimSpace(snapshot.title),
			})
		case "reminder":
			_, saveErr = svc.CreateReminder(ctx, planning.CreateReminderInput{
				TargetType: planning.TargetTodo,
				TargetID:   snapshot.targetID,
				TriggerAt:  startAt,
				Origin:     planning.ReminderOriginManual,
			})
		}
		return func() {
			if !a.planEditorSave.Finish(t) {
				return
			}
			if saveErr != nil {
				a.planErr = "保存失败：" + saveErr.Error()
			} else {
				a.planEdit = nil
				a.planErr = ""
				a.requestPlanning(true)
			}
			a.invalidate()
		}
	})
}
