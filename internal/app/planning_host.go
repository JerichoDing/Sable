package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"sable/internal/business"
	"sable/internal/components"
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

// openPlanningQuickCapture toggles the ⌘⇧T floating quick-capture sheet.
func (a *App) openPlanningQuickCapture() {
	a.planQuickOpen = !a.planQuickOpen
	if a.planQuickOpen {
		a.planQuickErr = ""
	}
	a.invalidate()
}

// planningQuickCaptureDialog renders the ⌘⇧T floating quick-capture modal for
// instant Todo creation from any page.
func (a *App) planningQuickCaptureDialog(c *ui.Context) {
	if !a.planQuickOpen {
		return
	}
	p := a.pal
	ui.DialogBase(c.Key("planning-quick-capture"), &a.planQuickOpen, func(backdrop, panel ui.Element) {
		backdrop.Background(p.SettingsScrim)
		components.DialogEntrance(c, panel, theme.Space3)
		panel.Width(440).Padding(theme.Space4).Gap(theme.Space3).
			Background(p.Bg).Radius(theme.RadiusCard).Border(theme.BorderHairline, p.Hairline).
			Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
					ui.Text(c, "快速记录任务").FontSize(theme.FontBody).FontWeight(theme.WeightLabel).TextColor(p.Text)
					ui.Text(c, "⌘⇧T").FontSize(theme.FontCaption).TextColor(p.Muted)
				})
				titleIn := ui.TextInput(c, &a.planQuickTitle).Label("quick-todo-title").
					Placeholder("输入任务标题，回车立即保存…").FillWidth().AutoFocus()
				ui.TextInput(c, &a.planQuickDue).Label("quick-todo-due").
					Placeholder("截止时间（可选）：YYYY-MM-DD HH:MM").FillWidth()
				if a.planQuickErr != "" {
					ui.Text(c, a.planQuickErr).FontSize(theme.FontCaption).TextColor(p.Danger).Wrap()
				}
				submit := func() {
					title := strings.TrimSpace(a.planQuickTitle)
					if title == "" {
						a.planQuickErr = "请输入任务标题"
						return
					}
					req, err := business.BuildCreateTodoRequest(title, a.planQuickDue)
					if err != nil {
						a.planQuickErr = err.Error()
						return
					}
					svc, _, _ := a.planningHost()
					if svc == nil {
						a.planQuickErr = "规划数据库未就绪"
						return
					}
					_, err = svc.CreateTodo(context.Background(), planning.CreateTodoInput{
						Title:       req.Title,
						DueAt:       req.DueAt,
						WorkspaceID: a.projectRoot,
					})
					if err != nil {
						a.planQuickErr = fmt.Sprintf("保存失败：%v", err)
						return
					}
					a.planQuickTitle = ""
					a.planQuickDue = ""
					a.planQuickErr = ""
					a.planQuickOpen = false
					a.requestPlanning(true)
					a.invalidate()
				}
				if titleIn.Submitted() {
					submit()
				}
				ui.Row(c).FillWidth().Justify(ui.End).Gap(theme.Space2).Children(func() {
					a.namedGhostButton(c, "quick-todo-cancel", "取消", false, func() {
						a.planQuickOpen = false
						a.planQuickErr = ""
					})
					if a.settingsAction(c, "quick-todo-save", "保存任务", settingsPrimary, strings.TrimSpace(a.planQuickTitle) == "").Clicked() {
						submit()
					}
				})
			})
	})
}
