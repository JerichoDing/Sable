package app

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"sable/internal/business"
	"sable/internal/components"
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
	a.planPickerOpen, a.planPickerQuery = false, ""
	a.planEdit, a.planErr = d, ""
	a.planDiscard, a.planEditFocus = false, false
	a.planInitial = planningEditor{}
	if d != nil {
		if d.allDay {
			d.start = planDateOnly(d.start)
			d.end = planDateOnly(d.end)
		}
		a.planInitial = *d
		a.planInitial.tagIDs = slices.Clone(d.tagIDs)
	}
}

func (a *App) requestPlanningClose() {
	if a.planEdit == nil || a.planEditorSave.Busy() {
		return
	}
	if reflect.DeepEqual(a.planInitial, *a.planEdit) {
		a.openPlanningEditor(nil)
		return
	}
	a.planDiscard = true
}

func (a *App) planningDiscardDialog(c *ui.Context) {
	if !a.planDiscard {
		return
	}
	components.ConfirmDialog(c, &a.planDiscard, components.ConfirmDialogOptions{
		Key: "planning-discard", Title: "放弃规划修改？", Summary: "关闭后将丢弃这次编辑的内容。", ConfirmLabel: "放弃", CancelLabel: "继续编辑", Danger: true,
		OnCancel: func() { a.planEditFocus = true }, OnConfirm: func() { a.openPlanningEditor(nil) },
	})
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
func (a *App) planningEditorFields(c *ui.Context, draft *planningEditor, saving bool) {
	ui.Column(c).FillWidth().Gap(theme.Space3).Disabled(saving).Children(func() {
		titleInput := ui.TextInput(c, &draft.title).Label("planning-edit-title").Placeholder("标题或名称").FillWidth().Disabled(saving)
		if draft.entity == "group" || draft.entity == "event" {
			titleInput.AutoFocus()
		}
		if a.planEditFocus {
			titleInput.Focus()
			a.planEditFocus = false
		}
		submit := func(field ui.Element) {
			protectIMEEscape(field)
			if !saving && !a.planDiscard && !field.Composing() && field.Submitted() {
				a.savePlanningEditor(draft)
			}
		}
		submit(titleInput)
		if draft.entity == "todo" || draft.entity == "event" {
			notes := ui.TextArea(c, &draft.notes).Label("planning-edit-notes").Placeholder("备注").FillWidth().Height(theme.ControlHeightRow * 3).Disabled(saving)
			protectIMEEscape(notes)
			if !saving && !a.planDiscard && !notes.Composing() && (notes.Shortcut(ui.Cmd, ui.KeyEnter) || notes.Shortcut(ui.Ctrl, ui.KeyEnter)) {
				a.savePlanningEditor(draft)
			}
			startLabel, endLabel := "截止时间", "结束时间"
			format := "YYYY-MM-DD HH:MM"
			if draft.entity == "event" {
				startLabel = "开始时间"
				if ui.Checkbox(c, &draft.allDay, "全天日程").Label("planning-edit-allday").Changed() && draft.allDay {
					draft.start = planDateOnly(draft.start)
					draft.end = planDateOnly(draft.end)
				}
				if draft.allDay {
					startLabel, endLabel, format = "开始日期", "结束日期", "YYYY-MM-DD"
				}
			}
			ui.Text(c, startLabel).FontSize(theme.FontSecondary)
			start := ui.TextInput(c, &draft.start).Label("planning-edit-start").Placeholder(format).FillWidth().Disabled(saving)
			submit(start)
			if draft.entity == "todo" {
				segmented(c, &draft.priority, "无优先级", "低", "中", "高")
			} else {
				ui.Text(c, endLabel).FontSize(theme.FontSecondary)
				end := ui.TextInput(c, &draft.end).Label("planning-edit-end").Placeholder(format).FillWidth().Disabled(saving)
				submit(end)
				if draft.allDay && draft.start != "" {
					end := draft.end
					if end == "" {
						end = draft.start
					}
					ui.Text(c, "全天 · "+draft.start+" 至 "+end).FontSize(theme.FontCaption)
				}
			}
			a.planningClassificationPicker(c, draft, saving)
		}
		if draft.entity == "group" {
			segmented(c, &draft.groupScope, "任务分组", "日程分组")
		}
		if draft.entity == "reminder" {
			trigger := ui.TextInput(c, &draft.start).Label("planning-edit-trigger").Placeholder("提醒时间：YYYY-MM-DD HH:MM").FillWidth()
			submit(trigger)
		}
	})
}

func planDateOnly(text string) string {
	if t, err := time.ParseInLocation("2006-01-02 15:04", text, time.Local); err == nil {
		return t.Format(time.DateOnly)
	}
	return text
}

func (a *App) planningClassificationPicker(c *ui.Context, d *planningEditor, saving bool) {
	groupName := "不分组"
	var tags []string
	for _, g := range a.planGroups.Current().Data {
		if g.ID == d.groupID {
			groupName = g.Name
		}
	}
	for _, t := range a.planTags.Current().Data {
		if slices.Contains(d.tagIDs, t.ID) {
			tags = append(tags, t.Name)
		}
	}
	caption := groupName
	if len(tags) > 0 {
		caption += " · " + strings.Join(tags, "、")
	}
	ui.Text(c, caption).Wrap().FontSize(theme.FontSecondary)
	a.namedGhostButton(c, "plan-classification", map[bool]string{true: "收起分组和标签", false: "选择分组和标签"}[a.planPickerOpen], saving, func() { a.planPickerOpen = !a.planPickerOpen; a.planPickerQuery = "" })
	if !a.planPickerOpen {
		return
	}
	field := ui.TextInput(c, &a.planPickerQuery).Label("筛选分组和标签").Placeholder("搜索分组或标签").FillWidth()
	protectIMEEscape(field)
	q := strings.ToLower(strings.TrimSpace(a.planPickerQuery))
	ui.Scroll(c.Key("plan-classification-options")).MaxHeight(theme.ProviderMenuMaxHeight).FillWidth().Children(func() {
		ui.Column(c).FillWidth().Gap(theme.Space1).Children(func() {
			a.namedGhostButton(c, "planning-group-none", "不分组", saving, func() { d.groupID = "" })
			for _, g := range a.planGroups.Current().Data {
				if (d.entity == "todo" && g.Kind != planning.GroupKindPlanning) || (d.entity == "event" && g.Kind != planning.GroupKindCalendar) || !strings.Contains(strings.ToLower(g.Name), q) {
					continue
				}
				label := g.Name
				if d.groupID == g.ID {
					label = "✓ " + label
				}
				a.namedGhostButton(c, "planning-group-"+g.ID, label, saving, func() { d.groupID = g.ID })
			}
			for _, t := range a.planTags.Current().Data {
				if !strings.Contains(strings.ToLower(t.Name), q) {
					continue
				}
				selected := slices.Contains(d.tagIDs, t.ID)
				if ui.Checkbox(c.Key("planning-tag-"+t.ID), &selected, t.Name).Disabled(saving).Changed() {
					if selected {
						d.tagIDs = append(d.tagIDs, t.ID)
					} else {
						d.tagIDs = slices.DeleteFunc(d.tagIDs, func(id string) bool { return id == t.ID })
					}
				}
			}
		})
	})
}

func (a *App) planningEditorActions(c *ui.Context, draft *planningEditor, saving bool) {
	if a.planErr != "" {
		a.settingsNote(c, a.planErr, a.pal.Danger).Label("规划编辑错误")
	}
	ui.Row(c).FillWidth().Gap(theme.Space2).Justify(ui.End).Children(func() {
		a.namedGhostButton(c, "planning-edit-cancel", "取消", saving, a.requestPlanningClose)
		if a.settingsAction(c, "planning-edit-save", "保存", settingsPrimary, saving).Clicked() {
			a.savePlanningEditor(draft)
		}
	})
}

// Group creation has two fields and stays next to its entry point.
func (a *App) planningGroupEditorPopover(c *ui.Context, anchor ui.Element) {
	draft := a.planEdit
	if draft == nil || draft.entity != "group" {
		return
	}
	open, saving, hadConfirmation := true, a.planEditorSave.Busy(), a.planDiscard
	components.Popover(c, anchor, &open, components.PopoverOptions{Key: "planning-group-editor", Width: theme.ComposerMenuWidth, Label: "新建分组表单"}, func(panel ui.Element) {
		panel.AttachTo(anchor, ui.AnchorTopEnd, ui.AnchorBottomEnd).Gap(theme.Space2)
		ui.Text(c, "新建分组").FontSize(theme.FontSecondary).FontWeight(theme.WeightLabel).TextColor(a.pal.Text)
		a.planningEditorFields(c, draft, saving)
		a.planningEditorActions(c, draft, saving)
		if a.planEdit != draft && !saving {
			anchor.Focus()
		}
	})
	if !open && !hadConfirmation && !saving && a.planEdit == draft {
		a.requestPlanningClose()
	}
	a.planningDiscardDialog(c)
}

// Tasks have six fields; events have seven. Preserve the underlying page and
// keep actions reachable while the editor body scrolls.
func (a *App) planningEditorOverlay(c *ui.Context) {
	draft := a.planEdit
	if draft == nil || draft.entity == "group" {
		return
	}
	open, saving, hadConfirmation := true, a.planEditorSave.Busy(), a.planDiscard
	w, h := c.Size()
	drawer := draft.entity == "todo"
	ui.DialogBase(c.Key("planning-editor-overlay"), &open, func(backdrop, panel ui.Element) {
		backdrop.Background(a.pal.SettingsScrim)
		if drawer {
			backdrop.AlignItems(ui.End).Justify(ui.Start)
			panel.Width(min(theme.ProviderConfirmWidth, w-theme.Space4)).Height(h).Padding(topBar(c)+theme.Space3, theme.Space4, theme.Space4, theme.Space4)
		} else {
			backdrop.Padding(topBar(c)+theme.Space3, theme.Space4, theme.Space4, theme.Space4)
			panel.Width(min(theme.FormModalWidth, w-2*theme.Space4)).Height(min(theme.FormModalHeight, h-topBar(c)-theme.Space3-theme.Space4)).Padding(theme.Space4).Radius(theme.RadiusPopover)
		}

		panel.Background(a.pal.Bg).Border(theme.BorderHairline, a.pal.Hairline).Label("规划编辑表单")
		ui.Column(c).Fill().MinHeight(0).Gap(theme.Space3).Children(func() {
			title := "编辑任务"
			if draft.entity == "event" {
				title = "编辑日程"
			}
			if draft.id == "" {
				if draft.entity == "event" {
					title = "新建日程"
				} else {
					title = "新建任务"
				}
			}
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Text(c, title).FontSize(theme.FontSection).FontWeight(theme.WeightLabel).TextColor(a.pal.Text).Grow(1).MinWidth(0)
				if !drawer {
					components.ModalActions(c, components.ModalActionsOptions{OnSave: func() { a.savePlanningEditor(draft) }, SaveLabel: "保存日程", Disabled: saving, OnClose: a.requestPlanningClose, Sound: a.clickAudioService()})
				}
			})
			ui.Scroll(c.Key("planning-editor-scroll")).Scrollbars(false).FillWidth().Grow(1).MinHeight(0).Children(func() { a.planningEditorFields(c, draft, saving) })
			if drawer {
				ui.Column(c).FillWidth().Shrink(0).Gap(theme.Space2).Children(func() { a.planningEditorActions(c, draft, saving) })
			} else if a.planErr != "" {
				a.settingsNote(c, a.planErr, a.pal.Danger).Label("规划编辑错误")
			}
		})
	})
	if !open && !hadConfirmation && !saving && a.planEdit == draft {
		a.requestPlanningClose()
	}
	a.planningDiscardDialog(c)
}

func (a *App) savePlanningEditor(draft *planningEditor) {
	a.ensurePlanningContext()
	if draft == nil || a.planEdit != draft || a.planRowBusy(draft.entity, draft.id) {
		return
	}
	if draft.entity == "event" && draft.allDay {
		for _, v := range []string{draft.start, draft.end} {
			if v != "" {
				if _, err := time.Parse(time.DateOnly, v); err != nil {
					a.planErr = "全天日程请使用 YYYY-MM-DD 日期"
					return
				}
			}
		}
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
