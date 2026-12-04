// 规划页：Beautiful UI 三栏任务清单、周/月日历网格、提醒列表与 macOS EventKit 双向同步面板。
// 数据直接由本地 Go SQLite (`planning.db`) 驱动，不再经过 Sidecar Planning RPC。
package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"sable/internal/business"
	bizcomponents "sable/internal/business/components"
	"sable/internal/components"
	"sable/internal/planning"
	"sable/internal/theme"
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

type planningRow struct{ entity, id string }

type planningQuickDraft struct {
	title, due, notes, err string
	save                   business.MutationGuard
}

type planningPageState struct {
	planTab                    int // 0=清单, 1=日历, 2=提醒, 3=系统同步
	planNavOpen                bool
	planNavRefocus             bool
	planTodos                  workspaceList[[]planning.Todo]
	planEvents                 workspaceList[[]planning.CalendarEvent]
	planRems                   workspaceList[[]planning.Reminder]
	planGroups                 workspaceList[[]planning.Group]
	planTags                   workspaceList[[]planning.Tag]
	planSyncConns              []planning.NativeConnection
	planSyncConflicts          []planning.SyncConflict
	planSyncBusy               bool
	planFilter                 bizcomponents.PlanningNavSmartFilter
	planSelectedGroupID        string
	planSelectedTagID          string
	planSelectedTodoID         string
	planDetailRefocus          string
	planDueOpenID              string
	planDueMonth               time.Time
	planCalendarMode           bizcomponents.CalendarGridMode
	planCalendarAnchor         time.Time
	planEdit                   *planningEditor
	planInitial                planningEditor
	planPickerOpen             bool
	planPickerQuery            string
	planDiscard, planEditFocus bool
	planEditorSave             business.MutationGuard
	planDeleteID               planningRow
	planCompleting             map[planningRow]*business.MutationGuard
	planQuery, planErr         string
	planUndo                   struct {
		todo           planning.Todo
		previous, root string
		until          time.Time
	}
	planQuickOpen    bool
	planQuickRefocus bool
	planQuickSource  string
	planQuickEpoch   uint64
	planQuickDrafts  map[string]*planningQuickDraft
	planNewTagName   string
}

func (a *App) ensurePlanningContext() {
	if !a.planTodos.EnsureScope(a.projectRoot) {
		return
	}
	a.planEvents.EnsureScope(a.projectRoot)
	a.planRems.EnsureScope(a.projectRoot)
	a.planGroups.EnsureScope(a.projectRoot)
	a.planTags.EnsureScope(a.projectRoot)
	a.planQuickOpen, a.planQuickRefocus = false, false
	a.openPlanningEditor(nil)
	a.planCompleting, a.planDeleteID = nil, planningRow{}
	a.planTab, a.planQuery = 0, ""
	a.planFilter = bizcomponents.PlanningNavFilterAll
	a.planSelectedGroupID, a.planSelectedTagID, a.planSelectedTodoID = "", "", ""
	a.planCalendarAnchor = time.Now()
	a.requestPlanning(true)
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

func (a *App) refreshPlanning() {
	a.planErr = ""
	a.requestPlanning(true)
}

func (a *App) requestPlanning(replace bool) {
	a.ensurePlanningContext()
	svc, _, syncCoord := a.planningHost()
	if svc == nil {
		return
	}
	a.planTodos.load(a, replace, func() ([]planning.Todo, error) {
		return svc.ListTodos(context.Background(), planning.TodoFilter{IncludeCompleted: true, Limit: 200})
	})
	a.planEvents.load(a, replace, func() ([]planning.CalendarEvent, error) {
		return svc.ListCalendarEvents(context.Background(), planning.CalendarEventFilter{Limit: 200})
	})
	a.planRems.load(a, replace, func() ([]planning.Reminder, error) {
		return svc.ListActiveReminders(context.Background())
	})
	a.planGroups.load(a, replace, func() ([]planning.Group, error) {
		return svc.ListGroups(context.Background(), "")
	})
	a.planTags.load(a, replace, func() ([]planning.Tag, error) {
		return svc.ListTags(context.Background())
	})
	if syncCoord != nil {
		scope := a.projectRoot
		a.launchWorkspaceIO(func() func() {
			conns, err := syncCoord.ListNativeConnections(context.Background())
			conflicts, cerr := syncCoord.ListConflicts(context.Background())
			return func() {
				if a.projectRoot != scope {
					return
				}
				if err != nil && a.planErr == "" {
					a.planErr = "读取系统同步连接失败：" + err.Error()
				} else if cerr != nil && a.planErr == "" {
					a.planErr = "读取同步冲突失败：" + cerr.Error()
				}
				if err == nil {
					a.planSyncConns = conns
				}
				if cerr == nil {
					a.planSyncConflicts = conflicts
				}
				a.invalidate()
			}
		})
	}
}

func (a *App) planRowBusy(entity, id string) bool {
	if a.planCompleting == nil {
		return false
	}
	g := a.planCompleting[planningRow{entity, id}]
	return g != nil && g.Busy()
}

func (a *App) planRowGuard(entity, id string) *business.MutationGuard {
	if a.planCompleting == nil {
		a.planCompleting = map[planningRow]*business.MutationGuard{}
	}
	k := planningRow{entity, id}
	if a.planCompleting[k] == nil {
		a.planCompleting[k] = &business.MutationGuard{}
	}
	return a.planCompleting[k]
}

// planningView renders the Beautiful UI 3-pane Planning workspace.
func (a *App) planningView(c *ui.Context) {
	a.ensurePlanningContext()
	width, _ := c.Size()
	if a.planEdit != nil && a.planEdit.entity == "group" && (a.planTab != 0 || (width-a.frameLayout.sidebar-2*pagePad < theme.NarrowViewportWidth && !a.planNavOpen)) && !a.planEditorSave.Busy() {
		a.openPlanningEditor(nil)
	}
	if a.planFilter == "" {
		a.planFilter = bizcomponents.PlanningNavFilterAll
	}
	if a.planCalendarAnchor.IsZero() {
		a.planCalendarAnchor = time.Now()
	}
	loading := a.planningLoading()
	a.pal = theme.PaletteFor(c.Theme())
	ui.Column(c).Fill().Padding(topBar(c)+theme.Space2, pagePad, theme.Space5, pagePad).
		Gap(theme.Space3).Children(func() {
		a.pageHeading(c, "规划", "任务清单、日历网格、提醒与系统同步")
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(theme.Space2).Wrap().Children(func() {
			if segmented(c, &a.planTab, "清单", "日历", "提醒", "系统同步") {
				a.planNavOpen = false
				a.refreshPlanning()
			}
			ui.Box(c).Grow(1)
			quick := a.ghostButton(c, "planning-quick-capture", "新建任务", false, func() { a.togglePlanningQuickCapture("page") }).Label("planning-quick-capture")
			a.planningQuickCapturePopover(c, quick, "page")
			label := "刷新"
			if loading {
				label = "刷新中…"
			}
			a.ghostButton(c, "planning-refresh", label, loading, a.refreshPlanning)
		})
		errText := a.planErr
		if errText == "" {
			errText = a.planningLoadError()
		}
		if errText != "" {
			ui.Text(c, errText).FontSize(theme.FontCaption).TextColor(a.pal.Danger).SingleLine().Ellipsis("…").Tooltip(errText)
		}
		if draft := a.planningQuickDraft(); !a.planQuickOpen && draft.err != "" {
			ui.Text(c, draft.err).Label("新建任务错误").FontSize(theme.FontCaption).TextColor(a.pal.Danger).SingleLine().Ellipsis("…").Tooltip(draft.err)
		}
		search := ui.TextInput(c, &a.planQuery).Label("planning-search").Placeholder("搜索任务、日程或标签…").FillWidth()
		protectIMEEscape(search)
		switch a.planTab {
		case 1:
			a.planCalendarTab(c)
		case 2:
			a.planRemsList(c)
		case 3:
			a.planSyncTab(c)
		default:
			a.planThreePaneTodoTab(c)
		}
	})
	a.planningEditorOverlay(c)
}

func (a *App) planThreePaneTodoTab(c *ui.Context) {
	todoState := a.planTodos.Current()
	todos := todoState.Data
	groups := a.planGroups.Current().Data
	tags := a.planTags.Current().Data
	now := time.Now()
	endToday := time.Date(now.Year(), now.Month(), now.Day(), 23, 59, 59, 0, now.Location()).UnixMilli()
	endWeek := endToday + 7*24*3600*1000

	var counts bizcomponents.PlanningNavCounts
	groupCounts := map[string]int{}
	tagCounts := map[string]int{}
	groupNames := map[string]string{}
	for _, g := range groups {
		groupNames[g.ID] = g.Name
	}
	for _, td := range todos {
		counts.All++
		if td.GroupID != nil && *td.GroupID != "" {
			groupCounts[*td.GroupID]++
		}
		for _, tg := range td.Tags {
			tagCounts[tg.ID]++
		}
		if td.Status == planning.TodoStatusCompleted {
			counts.Completed++
			continue
		}
		if td.Status == planning.TodoStatusInProgress {
			counts.Active++
		}
		if td.DueAt != nil {
			if *td.DueAt <= endToday {
				counts.Today++
			}
			if *td.DueAt <= endWeek {
				counts.Week++
			}
		}
	}
	navGroups := make([]bizcomponents.PlanningNavGroupItem, 0, len(groups))
	for i, g := range groups {
		if g.Kind == planning.GroupKindPlanning || g.Kind == "" {
			navGroups = append(navGroups, bizcomponents.PlanningNavGroupItem{
				ID:       g.ID,
				Name:     g.Name,
				ColorIdx: i,
				Count:    groupCounts[g.ID],
			})
		}
	}
	navTags := make([]bizcomponents.PlanningNavTagItem, 0, len(tags))
	for _, tg := range tags {
		navTags = append(navTags, bizcomponents.PlanningNavTagItem{
			ID:    tg.ID,
			Name:  tg.Name,
			Count: tagCounts[tg.ID],
		})
	}

	filtered := a.filteredPlanTodos(todos, endToday, endWeek)
	if a.planSelectedTodoID != "" {
		visible := false
		for _, td := range filtered {
			visible = visible || td.ID == a.planSelectedTodoID
		}
		if !visible {
			a.planSelectedTodoID, a.planDueOpenID = "", ""
		}
	}

	w, _ := c.Size()
	narrow := w-a.frameLayout.sidebar-2*pagePad < theme.NarrowViewportWidth

	navigation := func() {
		bizcomponents.PlanningNav(c, bizcomponents.PlanningNavProps{
			Model: bizcomponents.PlanningNavModel{
				Key:             "planning-nav",
				ActiveFilter:    a.planFilter,
				SelectedGroupID: a.planSelectedGroupID,
				SelectedTagID:   a.planSelectedTagID,
				Counts:          counts,
				Groups:          navGroups,
				Tags:            navTags,
			},
			Sound: a.clickAudioService(),
			OnSelectFilter: func(f bizcomponents.PlanningNavSmartFilter) {
				a.planFilter = f
				a.planSelectedGroupID = ""
				a.planSelectedTagID = ""
				if narrow {
					a.planNavOpen, a.planNavRefocus = false, true
				}
			},
			OnSelectGroup: func(id string) {
				a.planSelectedGroupID = id
				a.planSelectedTagID = ""
				if narrow {
					a.planNavOpen, a.planNavRefocus = false, true
				}
			},
			OnSelectTag: func(id string) {
				if a.planSelectedTagID == id {
					a.planSelectedTagID = ""
				} else {
					a.planSelectedTagID = id
				}
				if narrow {
					a.planNavOpen, a.planNavRefocus = false, true
				}
			},
			OnStartAddGroup: func() {
				a.openPlanningEditor(&planningEditor{entity: "group"})
			},
			GroupEditor: func(anchor ui.Element) { a.planningGroupEditorPopover(c, anchor) },
		})
	}
	if !narrow {
		a.planNavOpen = false
	}
	ui.Row(c.Key("planning-three-pane")).Fill().Gap(theme.Space3).AlignItems(ui.Stretch).Children(func() {
		if !narrow {
			ui.Box(c.Key("planning-nav-pane")).Width(210).Shrink(0).FillHeight().Children(navigation)
		}

		// Middle pane: Quick create + TodoRow list
		ui.Column(c.Key("planning-center-pane")).Grow(1).Basis(0).MinWidth(0).FillHeight().Gap(theme.Space2).Children(func() {
			if narrow {
				anchor := a.ghostButton(c, "planning-nav-popup", "筛选与分组", false, func() { a.planNavOpen = !a.planNavOpen }).Label("规划筛选与分组").Role(ui.RolePopUpButton).Expanded(a.planNavOpen)
				if a.planNavRefocus {
					anchor.Focus()
					a.planNavRefocus = false
				}
				components.Popover(c, anchor, &a.planNavOpen, components.PopoverOptions{Key: "planning-nav-menu", Width: theme.SidebarWidth, Label: "规划筛选与分组菜单"}, func(panel ui.Element) {
					panel.AttachTo(anchor, ui.AnchorBottomStart, ui.AnchorTopStart)
					ui.Scroll(c.Key("planning-nav-menu-scroll")).Scrollbars(false).FillWidth().MaxHeight(min(theme.SidebarSearchHeight, func() float32 { _, h := c.Size(); return h / 2 }())).Children(navigation)
				})
			}
			filter := -1
			if a.planSelectedGroupID == "" && a.planSelectedTagID == "" {
				switch a.planFilter {
				case bizcomponents.PlanningNavFilterAll:
					filter = 0
				case bizcomponents.PlanningNavFilterPending:
					filter = 1
				case bizcomponents.PlanningNavFilterActive:
					filter = 2
				case bizcomponents.PlanningNavFilterCompleted:
					filter = 3
				}
			}
			if segmented(c, &filter, "全部任务", "待处理", "进行中", "已完成") {
				a.planFilter = []bizcomponents.PlanningNavSmartFilter{bizcomponents.PlanningNavFilterAll, bizcomponents.PlanningNavFilterPending, bizcomponents.PlanningNavFilterActive, bizcomponents.PlanningNavFilterCompleted}[filter]
				a.planSelectedGroupID, a.planSelectedTagID = "", ""
			}
			if strings.TrimSpace(a.planQuery) != "" {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
					ui.Text(c, itoa(len(filtered))+" 个任务")
					if len(filtered) == 0 {
						a.ghostButton(c, "clear-task-search", "清除搜索", false, func() { a.planQuery = "" })
					}
				})
			}
			if undo := a.planUndo; undo.root == a.projectRoot && now.Before(undo.until) {
				a.ghostButton(c, "undo-task-state", "撤销上次状态更改", false, func() { a.setTodoStatus(undo.todo, undo.previous, false) })
			}
			ui.Scroll(c.Key("planning-todo-list")).Scrollbars(false).Grow(1).FillWidth().Children(func() {
				ui.Column(c).FillWidth().Gap(theme.Space1).Children(func() {
					if len(filtered) == 0 {
						message := "暂无匹配的任务，请调整搜索或筛选条件。"
						switch {
						case !todoState.Loaded && todoState.Busy:
							message = "正在加载任务…"
						case !todoState.Loaded && (todoState.Err != "" || a.planErr != ""):
							message = "任务加载失败，请点击刷新重试。"
						case !todoState.Loaded:
							message = "尚未加载任务，请点击刷新。"
						case len(todos) == 0 && strings.TrimSpace(a.planQuery) == "" && a.planSelectedGroupID == "" && a.planSelectedTagID == "" && a.planFilter == bizcomponents.PlanningNavFilterAll:
							message = "还没有任务，可点击“新建任务”添加。"
						}
						ui.Text(c, message).Label("任务列表状态").Description(message).
							FontSize(theme.FontCaption).TextColor(a.pal.Muted)
						return
					}
					for i := range filtered {
						td := filtered[i]
						var dueLabel string
						overdue := false
						if td.DueAt != nil {
							dueLabel = time.UnixMilli(*td.DueAt).Format("01-02 15:04")
							overdue = td.Status != planning.TodoStatusCompleted && *td.DueAt < now.UnixMilli()
						}
						gName := ""
						if td.GroupID != nil {
							gName = groupNames[*td.GroupID]
						}
						extBadge := ""
						if td.NativeOrigin != nil {
							extBadge = td.NativeOrigin.TargetName
						}
						todoCopy := td
						bizcomponents.TodoRow(c, bizcomponents.TodoRowProps{
							Model: bizcomponents.TodoRowModel{
								ID:            td.ID,
								Title:         td.Title,
								NotePreview:   truncate(td.Notes, 60),
								Completed:     td.Status == planning.TodoStatusCompleted,
								Priority:      bizcomponents.TodoRowPriority(td.Priority),
								DueLabel:      dueLabel,
								Overdue:       overdue,
								GroupName:     gName,
								ExternalBadge: extBadge,
								Selected:      td.ID == a.planSelectedTodoID,
								Focus:         td.ID == a.planDetailRefocus,
								Busy:          a.planRowBusy("todo", td.ID),
							},
							Sound: a.clickAudioService(),
							OnToggle: func(_ string, done bool) {
								a.togglePlanTodo(todoCopy, done)
							},
							OnSelect: func(_ string) {
								a.planDueOpenID = ""
								if a.planSelectedTodoID == todoCopy.ID {
									a.planSelectedTodoID = ""
								} else {
									a.planSelectedTodoID = todoCopy.ID
								}
							},
							OnDelete: func(_ string) {
								a.planDeleteID = planningRow{"todo", todoCopy.ID}
								a.planErr = ""
							},
							DeletePopover: func(anchor ui.Element) { a.planTodoDeletePopover(c, anchor, todoCopy) },
						})
						if a.planDetailRefocus == td.ID {
							a.planDetailRefocus = ""
						}
						if td.ID == a.planSelectedTodoID {
							a.planTodoInlineDetail(c, td, now)
						}
					}
				})
			})
		})

	})
}

// Details stay with their task on both narrow and wide windows.
func (a *App) planTodoInlineDetail(c *ui.Context, td planning.Todo, now time.Time) {
	root := ui.Column(c.Key("planning-detail-pane")).FillWidth().Shrink(0).
		Padding(theme.Space3).Gap(theme.Space3).Radius(theme.RadiusCard).
		Background(a.pal.Card).Border(theme.BorderHairline, a.pal.Hairline)
	root.Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(theme.Space2).Children(func() {
			ui.Text(c, td.Title).FontSize(theme.FontBody).FontWeight(theme.WeightLabel).
				TextColor(a.pal.Text).Wrap().Grow(1).MinWidth(0)
			a.namedGhostButton(c, "planning-detail-edit", "编辑", false, func() { a.editPlanTodo(td) })
			a.namedGhostButton(c, "planning-detail-close", "收起", false, func() { a.planSelectedTodoID, a.planDetailRefocus, a.planDueOpenID = "", td.ID, "" })
		})
		labels := []string{"待处理", "进行中", "已完成"}
		states := []string{planning.TodoStatusOpen, planning.TodoStatusInProgress, planning.TodoStatusCompleted}
		choice := labels[0]
		for i, status := range states {
			if td.Status == status {
				choice = labels[i]
			}
		}
		if ui.Select(c.Key("todo-state-"+td.ID), &choice, labels).Label("任务状态").Disabled(a.planRowBusy("todo", td.ID)).Changed() {
			for i, label := range labels {
				if label == choice {
					a.setTodoStatus(td, states[i], true)
					break
				}
			}
		}
		if td.Notes != "" {
			ui.Text(c, td.Notes).FontSize(theme.FontSecondary).TextColor(a.pal.Muted).Wrap()
		}
		var curDue *time.Time
		if td.DueAt != nil {
			t := time.UnixMilli(*td.DueAt)
			curDue = &t
		}
		dueText := "未设置截止时间"
		if curDue != nil {
			dueText = curDue.Format("2006-01-02 15:04")
		}
		ui.Row(c).FillWidth().Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "截止时间").FontSize(theme.FontCaption).TextColor(a.pal.Muted)
			anchor := a.ghostButton(c, "planning-due-"+td.ID, dueText, a.planRowBusy("todo", td.ID), func() {
				if a.planDueOpenID == td.ID {
					a.planDueOpenID = ""
				} else {
					a.planDueOpenID = td.ID
					a.planDueMonth = time.Time{}
				}
			}).Label("设置任务截止时间 " + td.Title).Role(ui.RolePopUpButton).Expanded(a.planDueOpenID == td.ID)
			open := a.planDueOpenID == td.ID
			components.Popover(c, anchor, &open, components.PopoverOptions{Key: "planning-due-picker", Width: theme.QuickCaptureWidth, Label: "选择任务截止日期"}, func(panel ui.Element) {
				panel.AttachTo(anchor, ui.AnchorBottomStart, ui.AnchorTopStart)
				bizcomponents.DateTimePicker(c, bizcomponents.DateTimePickerProps{
					Model:         bizcomponents.DateTimePickerModel{Key: "todo-due-" + td.ID, Value: curDue, Month: a.planDueMonth, Now: now},
					Sound:         a.clickAudioService(),
					OnMonthChange: func(month time.Time) { a.planDueMonth = month },
					OnChange:      func(next *time.Time) { a.updateTodoDueAt(td, next); a.planDueOpenID = ""; anchor.Focus() },
				})
			})
			if !open && a.planDueOpenID == td.ID {
				a.planDueOpenID = ""
			}
		})
		remItems := make([]bizcomponents.ReminderListItem, 0, len(td.Reminders))
		for _, r := range td.Reminders {
			remItems = append(remItems, bizcomponents.ReminderListItem{
				ID:           r.ID,
				Title:        r.Origin,
				TimeLabel:    time.UnixMilli(r.TriggerAt).Format("01-02 15:04"),
				Status:       r.Status,
				Acknowledged: r.Status == planning.ReminderStatusAcknowledged,
			})
		}
		bizcomponents.ReminderList(c, bizcomponents.ReminderListProps{
			Model: bizcomponents.ReminderListModel{
				Key:   "todo-rems-" + td.ID,
				Title: "提醒",
				Items: remItems,
			},
			Sound: a.clickAudioService(),
			OnAddPreset: func(offsetMinutes int) {
				offset := time.Duration(offsetMinutes) * time.Minute
				base := now.Add(time.Hour)
				if curDue != nil {
					base = curDue.Add(offset)
				} else if offset > 0 {
					base = now.Add(offset)
				}
				a.createTodoReminder(td.ID, base)
			},
			OnDelete: func(remID string) {
				a.deletePlanReminder(remID)
			},
			OnAck: func(remID string) {
				a.acknowledgePlanReminder(remID)
			},
			OnSnooze: func(remID string, minutes int) {
				a.snoozePlanReminder(remID, minutes)
			},
		})
	})
	if root.FocusWithin() && root.OverlayShortcut(0, ui.KeyEscape) {
		a.planSelectedTodoID, a.planDetailRefocus, a.planDueOpenID = "", td.ID, ""
	}
}

func (a *App) filteredPlanTodos(todos []planning.Todo, endToday, endWeek int64) []planning.Todo {
	q := strings.ToLower(strings.TrimSpace(a.planQuery))
	out := make([]planning.Todo, 0, len(todos))
	for _, td := range todos {
		if a.planFilter == bizcomponents.PlanningNavFilterPending && td.Status != planning.TodoStatusOpen || a.planFilter == bizcomponents.PlanningNavFilterActive && td.Status != planning.TodoStatusInProgress {
			continue
		}
		if a.planFilter == bizcomponents.PlanningNavFilterCompleted {
			if td.Status != planning.TodoStatusCompleted {
				continue
			}
		} else {
			if a.planFilter != bizcomponents.PlanningNavFilterAll && td.Status == planning.TodoStatusCompleted {
				continue
			}
			if a.planFilter == bizcomponents.PlanningNavFilterToday && (td.DueAt == nil || *td.DueAt > endToday) {
				continue
			}
			if a.planFilter == bizcomponents.PlanningNavFilterWeek && (td.DueAt == nil || *td.DueAt > endWeek) {
				continue
			}
		}
		if a.planSelectedGroupID != "" && (td.GroupID == nil || *td.GroupID != a.planSelectedGroupID) {
			continue
		}
		if a.planSelectedTagID != "" {
			matched := false
			for _, tg := range td.Tags {
				if tg.ID == a.planSelectedTagID {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		if q != "" && !strings.Contains(strings.ToLower(td.Title+" "+td.Notes), q) {
			continue
		}
		out = append(out, td)
	}
	return out
}

func (a *App) togglePlanTodo(td planning.Todo, completed bool) {
	status := planning.TodoStatusOpen
	if completed {
		status = planning.TodoStatusCompleted
	}
	a.setTodoStatus(td, status, true)
}

func (a *App) setTodoStatus(td planning.Todo, status string, remember bool) {
	svc, _, _ := a.planningHost()
	if svc == nil {
		return
	}
	g := a.planRowGuard("todo", td.ID)
	t, ok := g.Start(a.projectRoot)
	if !ok {
		return
	}
	exp, root := td.UpdatedAt, a.projectRoot
	a.launchWorkspaceIO(func() func() {
		current, err := svc.UpdateTodo(context.Background(), planning.UpdateTodoInput{ID: td.ID, ExpectedUpdatedAt: &exp, Status: planning.PatchValue(status)})
		return func() {
			g.Finish(t)
			if err != nil {
				a.planErr = "更新任务状态失败：" + err.Error()
			} else {
				a.planErr = ""
				if remember {
					a.planUndo.todo, a.planUndo.previous, a.planUndo.root, a.planUndo.until = current, td.Status, root, time.Now().Add(8*time.Second)
				} else {
					a.planUndo.until = time.Time{}
				}
				a.requestPlanning(true)
			}
			a.invalidate()
		}
	})
}

func (a *App) updateTodoDueAt(td planning.Todo, next *time.Time) {
	svc, _, _ := a.planningHost()
	if svc == nil {
		return
	}
	exp := td.UpdatedAt
	var duePatch planning.Patch[int64]
	if next == nil {
		duePatch = planning.PatchNull[int64]()
	} else {
		duePatch = planning.PatchValue(next.UnixMilli())
	}
	a.launchWorkspaceIO(func() func() {
		_, err := svc.UpdateTodo(context.Background(), planning.UpdateTodoInput{
			ID:                td.ID,
			ExpectedUpdatedAt: &exp,
			DueAt:             duePatch,
		})
		return func() {
			if err != nil {
				a.planErr = "更新截止时间失败：" + err.Error()
			} else {
				a.planErr = ""
				a.requestPlanning(true)
			}
			a.invalidate()
		}
	})
}

func (a *App) planTodoDeletePopover(c *ui.Context, anchor ui.Element, td planning.Todo) {
	row := planningRow{"todo", td.ID}
	open := a.planDeleteID == row
	busy := a.planRowBusy(row.entity, row.id)
	components.Popover(c, anchor, &open, components.PopoverOptions{Key: "planning-delete-" + td.ID, Width: theme.ComposerMenuWidth, Label: "删除任务确认"}, func(panel ui.Element) {
		panel.AttachTo(anchor, ui.AnchorBottomEnd, ui.AnchorTopEnd).Gap(theme.Space2)
		a.settingsNote(c, "删除此任务？此操作无法撤销。", a.pal.Muted)
		if a.planErr != "" {
			a.settingsError(c, "删除任务错误", a.planErr)
		}
		ui.Row(c).FillWidth().Gap(theme.Space2).Justify(ui.End).Children(func() {
			if a.settingsAction(c, "planning-delete-cancel", "取消", settingsNeutral, busy).Label("取消删除任务").Clicked() {
				open = false
				anchor.Focus()
			}
			if a.settingsAction(c, "planning-delete-confirm", "确认删除", settingsDanger, busy).Label("确认删除任务").Clicked() {
				a.deletePlanTodo(td.ID)
			}
		})
	})
	if !open && !busy && a.planDeleteID == row {
		a.planDeleteID = planningRow{}
	}
}

func (a *App) deletePlanTodo(id string) {
	svc, _, _ := a.planningHost()
	if svc == nil {
		return
	}
	g := a.planRowGuard("todo", id)
	ticket, ok := g.Start(a.projectRoot)
	if !ok {
		return
	}
	scope := a.projectRoot
	a.launchWorkspaceIO(func() func() {
		err := svc.DeleteTodo(context.Background(), id)
		return func() {
			if !g.Finish(ticket) || a.projectRoot != scope {
				return
			}
			if err != nil {
				a.planErr = "删除任务失败：" + err.Error()
			} else {
				if a.planSelectedTodoID == id {
					a.planSelectedTodoID = ""
				}
				if a.planDeleteID == (planningRow{"todo", id}) {
					a.planDeleteID = planningRow{}
				}
				a.planErr = ""
				a.requestPlanning(true)
			}
			a.invalidate()
		}
	})
}

func (a *App) createTodoReminder(todoID string, trigger time.Time) {
	svc, _, _ := a.planningHost()
	if svc == nil {
		return
	}
	a.launchWorkspaceIO(func() func() {
		_, err := svc.CreateReminder(context.Background(), planning.CreateReminderInput{
			TargetType: planning.TargetTodo,
			TargetID:   todoID,
			TriggerAt:  trigger.UnixMilli(),
			Origin:     planning.ReminderOriginManual,
		})
		return func() {
			if err != nil {
				a.planErr = "添加提醒失败：" + err.Error()
			} else {
				a.requestPlanning(true)
			}
			a.invalidate()
		}
	})
}

func (a *App) deletePlanReminder(id string) {
	svc, _, _ := a.planningHost()
	if svc == nil {
		return
	}
	a.launchWorkspaceIO(func() func() {
		err := svc.DeleteReminder(context.Background(), id)
		return func() {
			if err != nil {
				a.planErr = "删除提醒失败：" + err.Error()
			} else {
				a.requestPlanning(true)
			}
			a.invalidate()
		}
	})
}

func (a *App) acknowledgePlanReminder(id string) {
	svc, _, _ := a.planningHost()
	if svc == nil {
		return
	}
	a.launchWorkspaceIO(func() func() {
		_, err := svc.AcknowledgeReminder(context.Background(), id)
		return func() {
			if err != nil {
				a.planErr = "确认提醒失败：" + err.Error()
			} else {
				a.requestPlanning(true)
			}
			a.invalidate()
		}
	})
}

func (a *App) snoozePlanReminder(id string, minutes int) {
	svc, _, _ := a.planningHost()
	if svc == nil {
		return
	}
	a.launchWorkspaceIO(func() func() {
		_, err := svc.SnoozeReminder(context.Background(), id, minutes)
		return func() {
			if err != nil {
				a.planErr = "推迟提醒失败：" + err.Error()
			} else {
				a.requestPlanning(true)
			}
			a.invalidate()
		}
	})
}

func (a *App) planCalendarTab(c *ui.Context) {
	events := a.planEvents.Current().Data
	todos := a.planTodos.Current().Data
	entries := make([]bizcomponents.CalendarGridEntry, 0, len(events)+len(todos))
	for i, ev := range events {
		end := time.UnixMilli(ev.StartAt).Add(time.Hour)
		if ev.EndAt != nil && *ev.EndAt > ev.StartAt {
			end = time.UnixMilli(*ev.EndAt)
		}
		entries = append(entries, bizcomponents.CalendarGridEntry{
			ID:       "ev:" + ev.ID,
			Title:    ev.Title,
			Start:    time.UnixMilli(ev.StartAt),
			End:      end,
			AllDay:   ev.AllDay,
			Kind:     bizcomponents.CalendarGridKindEvent,
			ColorIdx: i,
		})
	}
	for i, td := range todos {
		if td.DueAt == nil || td.Status == planning.TodoStatusCompleted {
			continue
		}
		t := time.UnixMilli(*td.DueAt)
		entries = append(entries, bizcomponents.CalendarGridEntry{
			ID:       "td:" + td.ID,
			Title:    td.Title,
			Start:    t,
			End:      t.Add(30 * time.Minute),
			Kind:     bizcomponents.CalendarGridKindTodo,
			ColorIdx: i,
		})
	}
	ui.Column(c).Fill().Gap(theme.Space2).Children(func() {
		ui.Row(c).FillWidth().Justify(ui.End).Children(func() {
			a.namedGhostButton(c, "planning-new-event", "新建日程", false, func() {
				a.openPlanningEditor(&planningEditor{entity: "event", start: time.Now().Format("2006-01-02 15:04")})
			})
		})
		bizcomponents.CalendarGrid(c, bizcomponents.CalendarGridProps{
			Model: bizcomponents.CalendarGridModel{
				Key:        "planning-cal-grid",
				Mode:       a.planCalendarMode,
				AnchorDate: a.planCalendarAnchor,
				Entries:    entries,
			},
			Sound: a.clickAudioService(),
			OnModeChange: func(m bizcomponents.CalendarGridMode) {
				a.planCalendarMode = m
			},
			OnNavigate: func(next time.Time) {
				a.planCalendarAnchor = next
			},
			OnSelectEntry: func(entry bizcomponents.CalendarGridEntry) {
				id := entry.ID
				if evID, ok := strings.CutPrefix(id, "ev:"); ok {
					for _, ev := range events {
						if ev.ID == evID {
							a.editPlanEvent(ev)
							return
						}
					}
				} else if tdID, ok := strings.CutPrefix(id, "td:"); ok {
					for _, td := range todos {
						if td.ID == tdID {
							a.editPlanTodo(td)
							return
						}
					}
				}
			},
			OnCreateAtSlot: func(at, _ time.Time) {
				a.openPlanningEditor(&planningEditor{entity: "event", start: at.Format("2006-01-02 15:04")})
			},
		})
	})
}

func (a *App) planRemsList(c *ui.Context) {
	rems := a.planRems.Current().Data
	items := make([]bizcomponents.ReminderListItem, 0, len(rems))
	for _, r := range rems {
		items = append(items, bizcomponents.ReminderListItem{
			ID:           r.ID,
			Title:        r.TargetType + " · " + r.Origin,
			TimeLabel:    time.UnixMilli(r.TriggerAt).Format("01-02 15:04"),
			Status:       r.Status,
			Acknowledged: r.Status == planning.ReminderStatusAcknowledged,
		})
	}
	ui.Scroll(c.Key("planning-rems-scroll")).Scrollbars(false).Grow(1).FillWidth().Children(func() {
		bizcomponents.ReminderList(c, bizcomponents.ReminderListProps{
			Model: bizcomponents.ReminderListModel{
				Key:   "planning-active-rems",
				Title: "待触发提醒",
				Items: items,
			},
			Sound:    a.clickAudioService(),
			OnDelete: a.deletePlanReminder,
			OnAck:    a.acknowledgePlanReminder,
			OnSnooze: a.snoozePlanReminder,
		})
	})
}

func (a *App) planSyncTab(c *ui.Context) {
	_, _, syncCoord := a.planningHost()
	calStatus := bizcomponents.NativeSyncAuthUnsupported
	remStatus := bizcomponents.NativeSyncAuthUnsupported
	if syncCoord != nil && syncCoord.Client() != nil {
		calStatus = bizcomponents.NativeSyncAuthStatus(syncCoord.Client().AuthorizationStatus(planning.SyncKindCalendar))
		remStatus = bizcomponents.NativeSyncAuthStatus(syncCoord.Client().AuthorizationStatus(planning.SyncKindReminder))
	}
	conns := make([]bizcomponents.NativeSyncConnectionItem, 0, len(a.planSyncConns))
	for _, cn := range a.planSyncConns {
		last := ""
		if cn.LastSyncedAt > 0 {
			last = time.UnixMilli(cn.LastSyncedAt).Format("01-02 15:04")
		}
		conns = append(conns, bizcomponents.NativeSyncConnectionItem{
			ID:         cn.ID,
			Name:       cn.TargetName,
			Kind:       cn.Kind,
			Enabled:    cn.Enabled,
			LastSynced: last,
		})
	}
	conflicts := make([]bizcomponents.NativeSyncConflictItem, 0, len(a.planSyncConflicts))
	for _, cf := range a.planSyncConflicts {
		conflicts = append(conflicts, bizcomponents.NativeSyncConflictItem{
			ID:            cf.SourceKind + ":" + cf.ID,
			Title:         fmt.Sprintf("%s (%s)", cf.LocalType, cf.LocalID),
			LocalSummary:  truncate(cf.LocalSnapshot, 80),
			RemoteSummary: truncate(cf.RemoteSnapshot, 80),
		})
	}
	ui.Scroll(c.Key("planning-sync-scroll")).Scrollbars(false).Grow(1).FillWidth().Children(func() {
		bizcomponents.NativeSyncPanel(c, bizcomponents.NativeSyncPanelProps{
			Model: bizcomponents.NativeSyncPanelModel{
				Key:           "planning-eventkit-sync",
				CalendarAuth:  calStatus,
				RemindersAuth: remStatus,
				Connections:   conns,
				Conflicts:     conflicts,
				Syncing:       a.planSyncBusy,
			},
			Sound: a.clickAudioService(),
			OnRequestAuth: func(kind string) {
				if syncCoord == nil || syncCoord.Client() == nil {
					return
				}
				syncKind := planning.SyncKindCalendar
				label := "日历"
				if kind == "reminders" || kind == planning.SyncKindReminder {
					syncKind = planning.SyncKindReminder
					label = "提醒事项"
				}
				a.launchWorkspaceIO(func() func() {
					_, err := syncCoord.Client().RequestAccess(context.Background(), syncKind)
					return func() {
						if err != nil {
							a.planErr = "请求" + label + "权限失败：" + err.Error()
						}
						a.requestPlanning(true)
					}
				})
			},
			OnToggleConnection: func(id string, enabled bool) {
				if syncCoord == nil {
					return
				}
				for _, cn := range a.planSyncConns {
					if cn.ID == id {
						cn.Enabled = enabled
						connCopy := cn
						a.launchWorkspaceIO(func() func() {
							_, err := syncCoord.UpsertNativeConnection(context.Background(), connCopy)
							return func() {
								if err != nil {
									a.planErr = "更新同步连接失败：" + err.Error()
								}
								a.requestPlanning(true)
							}
						})
						return
					}
				}
			},
			OnSyncNow: func() {
				if syncCoord == nil || a.planSyncBusy {
					return
				}
				a.planSyncBusy = true
				a.launchWorkspaceIO(func() func() {
					err := syncCoord.SyncNow(context.Background())
					return func() {
						a.planSyncBusy = false
						if err != nil {
							a.planErr = "同步失败：" + err.Error()
						} else {
							a.planErr = ""
						}
						a.requestPlanning(true)
					}
				})
			},
			OnResolveConflict: func(compoundID, choice string) {
				res := planning.ConflictKeepSable
				if choice == "remote" {
					res = planning.ConflictKeepSystem
				}
				a.resolvePlanSyncConflict(compoundID, res)
			},
		})
	})
}

func (a *App) resolvePlanSyncConflict(compoundID, resolution string) {
	_, _, syncCoord := a.planningHost()
	if syncCoord == nil {
		return
	}
	sourceKind, id, ok := strings.Cut(compoundID, ":")
	if !ok {
		return
	}
	a.launchWorkspaceIO(func() func() {
		err := syncCoord.ResolveConflict(context.Background(), sourceKind, id, resolution)
		return func() {
			if err != nil {
				a.planErr = "解决冲突失败：" + err.Error()
			}
			a.requestPlanning(true)
		}
	})
}
