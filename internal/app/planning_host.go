package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"sable/internal/business"
	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/planning"
	"sable/internal/theme"
)

// planningHost lazily opens ~/.sable(-dev|-test)/planning.db and owns the Go
// SQLite Service, NativeBridge host, EventKit SyncCoordinator, and Reminder Scheduler.
func (a *App) planningHost() (*planning.Service, *planning.NativeHost, *planning.SyncCoordinator) {
	a.planMu.Lock()
	defer a.planMu.Unlock()
	if a.planSvc != nil {
		return a.planSvc, a.planNativeHost, a.planSync
	}
	path := a.planDBPath
	if path == "" {
		var err error
		path, err = planning.DefaultDBPath()
		if err != nil {
			a.planErr = "无法定位规划数据库：" + err.Error()
			return nil, nil, nil
		}
	}
	store, err := planning.Open(context.Background(), path)
	if err != nil {
		a.planErr = "打开规划数据库失败：" + err.Error()
		return nil, nil, nil
	}
	svc := planning.NewService(store)
	host := planning.NewNativeHost(svc)
	syncCoord := planning.NewSyncCoordinator(svc, planning.NewSystemEventKitClient())
	svc.Events().Subscribe(func(ev planning.Event) {
		a.onMain(func() {
			if a.nav == "planning" {
				a.requestPlanning(true)
			} else {
				a.invalidate()
			}
		})
	})
	a.planStore = store
	a.planSvc = svc
	a.planNativeHost = host
	a.planSync = syncCoord
	return svc, host, syncCoord
}

func (a *App) startPlanningServices() {
	svc, _, syncCoord := a.planningHost()
	if svc == nil {
		return
	}
	if a.planScheduler == nil {
		a.planScheduler = planning.NewScheduler(svc, newOSNotifier(), 0)
		a.planScheduler.Start()
	}
	if syncCoord != nil {
		syncCoord.Start()
	}
}

func (a *App) closePlanningServices() {
	if a.planScheduler != nil {
		a.planScheduler.Stop()
	}
	if a.planSync != nil {
		a.planSync.Stop()
	}
	if a.planStore != nil {
		_ = a.planStore.Close()
	}
}

// planningMentionsFor powers the composer `~` / `～` typed-mention popup directly
// from Go SQLite planning.db (zero sidecar round-trip).
func (a *App) planningMentionsFor(query string) []business.MentionOption {
	svc, _, _ := a.planningHost()
	if svc == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	q := strings.TrimSpace(query)
	todos, _ := svc.ListTodos(ctx, planning.TodoFilter{Query: q, Limit: 8})
	events, _ := svc.ListCalendarEvents(ctx, planning.CalendarEventFilter{Query: q, Limit: 6})
	out := make([]business.MentionOption, 0, len(todos)+len(events))
	for _, td := range todos {
		detail := "任务"
		if td.DueAt != nil {
			detail += " · 截止 " + time.UnixMilli(*td.DueAt).Format("01-02 15:04")
		}
		out = append(out, business.MentionOption{
			Token: "todo:" + td.ID,
			Label: td.Title + " · " + detail,
		})
	}
	for _, ev := range events {
		detail := "日程 · " + time.UnixMilli(ev.StartAt).Format("01-02 15:04")
		out = append(out, business.MentionOption{
			Token: "event:" + ev.ID,
			Label: ev.Title + " · " + detail,
		})
	}
	return out
}

// planningContextFor resolves `~todo:<id>` and `~event:<id>` references in a user
// prompt and formats the untrusted XML boundary via planning.BuildReferencedPlanningPrompt.
func (a *App) planningContextFor(prompt string) string {
	if !strings.ContainsAny(prompt, "~～") {
		return ""
	}
	svc, _, _ := a.planningHost()
	if svc == nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var todos []planning.Todo
	var events []planning.CalendarEvent
	seen := map[string]bool{}
	for _, field := range strings.Fields(prompt) {
		token := strings.TrimLeft(field, "~～")
		if len(token) == len(field) {
			continue
		}
		token = strings.TrimRight(token, ",.;:!?，。；：！？)）]】")
		if token == "" || seen[token] {
			continue
		}
		seen[token] = true
		if id, ok := strings.CutPrefix(token, "todo:"); ok && id != "" {
			if td, err := svc.GetTodo(ctx, id); err == nil {
				todos = append(todos, td)
			}
		} else if id, ok := strings.CutPrefix(token, "event:"); ok && id != "" {
			if ev, err := svc.GetCalendarEvent(ctx, id); err == nil {
				events = append(events, ev)
			}
		}
	}
	return planning.BuildReferencedPlanningPrompt(todos, events, true)
}

// Each workspace owns its draft and in-flight save; switching workspaces does
// not invalidate the ticket or expose another workspace's input.
func (a *App) planningQuickDraft() *planningQuickDraft {
	if a.planQuickDrafts == nil {
		a.planQuickDrafts = make(map[string]*planningQuickDraft)
	}
	if a.planQuickDrafts[a.projectRoot] == nil {
		a.planQuickDrafts[a.projectRoot] = &planningQuickDraft{}
	}
	return a.planQuickDrafts[a.projectRoot]
}

// A dismissed quick-capture error remains reachable even when the user is on
// another page. The action reopens the same draft beside the planning entry.
func (a *App) planningQuickErrorAction(c *ui.Context, rail bool) {
	draft := a.planningQuickDraft()
	if draft.err == "" || a.planQuickOpen || draft.save.Busy() || (a.nav == "planning" && !a.settingsOpen) {
		return
	}
	var button ui.Element
	if rail {
		button = a.iconButton(c.Key("planning-quick-error"), icons.AlertCircle, theme.IconNav, a.pal.Danger, "任务未保存，继续编辑").Size(theme.SidebarRailRow, theme.SidebarRailRow)
	} else {
		button = a.settingsAction(c, "planning-quick-error", "任务未保存 · 继续编辑", settingsDanger, false).Label("任务未保存，继续编辑")
	}
	button.Description(draft.err).Tooltip(draft.err)
	if button.Clicked() {
		a.togglePlanningQuickCapture("sidebar")
	}
}

// The keyboard shortcut anchors quick capture to the persistent planning entry.
func (a *App) openPlanningQuickCapture() { a.togglePlanningQuickCapture("sidebar") }

func (a *App) togglePlanningQuickCapture(source string) {
	draft := a.planningQuickDraft()
	if a.planQuickOpen && a.planQuickSource == source {
		a.planQuickOpen = false
	} else {
		a.planQuickOpen, a.planQuickSource = true, source
		a.planQuickEpoch++
		if !draft.save.Busy() {
			draft.err = ""
		}
	}
	a.invalidate()
}

func (a *App) planningQuickCapturePopover(c *ui.Context, anchor ui.Element, source string) {
	if a.planQuickRefocus && a.planQuickSource == source {
		anchor.Focus()
		a.planQuickRefocus = false
	}
	if !a.planQuickOpen || a.planQuickSource != source {
		return
	}
	draft := a.planningQuickDraft()
	busy := draft.save.Busy()
	components.Popover(c, anchor, &a.planQuickOpen, components.PopoverOptions{Key: "planning-quick-capture-popover", Width: theme.QuickCaptureWidth, Label: "新建任务"}, func(panel ui.Element) {
		if source == "sidebar" {
			panel.AttachTo(anchor, ui.AnchorTopEnd, ui.AnchorTopStart)
		} else {
			panel.AttachTo(anchor, ui.AnchorBottomEnd, ui.AnchorTopEnd)
		}
		panel.Gap(theme.Space3)
		ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			ui.Text(c, "新建任务").FontSize(theme.FontBody).FontWeight(theme.WeightLabel).TextColor(a.pal.Text)
			ui.Text(c, "⌘⇧T").FontSize(theme.FontCaption).TextColor(a.pal.Muted)
		})
		titleIn := ui.TextInput(c, &draft.title).Label("quick-todo-title").Placeholder("输入任务标题，回车立即保存…").FillWidth().Disabled(busy).AutoFocus()
		protectIMEEscape(titleIn)
		notesIn := ui.TextArea(c, &draft.notes).Label("quick-todo-notes").Placeholder("任务说明（可选）").FillWidth().Height(theme.ControlHeightRow * 3).Disabled(busy)
		protectIMEEscape(notesIn)
		dueIn := ui.TextInput(c, &draft.due).Label("quick-todo-due").Placeholder("截止时间（可选）：YYYY-MM-DD HH:MM").FillWidth().Disabled(busy)
		protectIMEEscape(dueIn)
		if draft.err != "" {
			ui.Text(c, draft.err).FontSize(theme.FontCaption).TextColor(a.pal.Danger).Wrap()
		}
		if busy {
			ui.Text(c, "正在保存任务…").Label("任务保存中").FontSize(theme.FontCaption).TextColor(a.pal.Muted)
		}
		submit := func() {
			title := strings.TrimSpace(draft.title)
			if title == "" {
				draft.err = "请输入任务标题"
				return
			}
			req, err := business.BuildCreateTodoRequest(title, draft.due)
			if err != nil {
				draft.err = err.Error()
				return
			}
			svc, _, _ := a.planningHost()
			if svc == nil {
				draft.err = "规划数据库未就绪"
				return
			}
			ticket, ok := draft.save.Start(a.projectRoot)
			if !ok {
				return
			}
			root, notes, openEpoch := a.projectRoot, draft.notes, a.planQuickEpoch
			var group *string
			if source == "page" && a.planSelectedGroupID != "" {
				id := a.planSelectedGroupID
				group = &id
			}
			draft.err = ""
			a.launchWorkspaceIO(func() func() {
				_, err := svc.CreateTodo(context.Background(), planning.CreateTodoInput{Title: req.Title, Notes: notes, DueAt: req.DueAt, WorkspaceID: root, GroupID: group})
				return func() {
					if !draft.save.Finish(ticket) {
						return
					}
					if err != nil {
						draft.err = fmt.Sprintf("保存失败：%v", err)
					} else {
						draft.title, draft.notes, draft.due, draft.err = "", "", "", ""
						if a.projectRoot == root {
							if a.planQuickEpoch == openEpoch {
								a.planQuickRefocus = a.planQuickOpen && a.planQuickSource == source
								a.planQuickOpen = false
							}
							a.requestPlanning(true)
						}
					}
					a.invalidate()
				}
			})
		}
		if titleIn.Submitted() {
			submit()
		}
		ui.Row(c).FillWidth().Justify(ui.End).Gap(theme.Space2).Children(func() {
			if a.settingsAction(c, "quick-todo-cancel", "取消", settingsNeutral, busy).Clicked() {
				a.planQuickOpen = false
				draft.err = ""
				anchor.Focus()
			}
			if a.settingsAction(c, "quick-todo-save", "保存任务", settingsPrimary, busy || strings.TrimSpace(draft.title) == "").Clicked() {
				submit()
			}
		})
	})
}
