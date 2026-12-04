package app

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"sable/internal/components"
	"sable/internal/orchestration/automation"
	"sable/internal/protocol"
	"sable/internal/theme"
)

// autoDraft 是新建表单草稿（包级，单窗口期可接受）。
type automationDraft struct {
	advanced                                       bool
	id, model                                      string
	sessionMode                                    int
	writeFiles, shell, memory, planning            bool
	roots, mcpTools, browserSites, calendarTargets string
	preserved                                      *automation.Task
	name, prompt, at, projectRoot, timeZone        string
	minutes                                        float64
	sched                                          int // 0 interval 1 daily 2 weekly 3 monthly 4 once
	// PP-05 扩展。
	dayOfWeek              float64 // weekly：0=周日…6=周六
	dayOfMonth             float64 // monthly：1–31
	activeStart, activeEnd string
	weekdays               [7]bool
	maxRuns                float64 // 0=不限
}

var autoDraft = automationDraft{minutes: 60, dayOfMonth: 1}

var autoErr string
var autoRunning = map[string]bool{}

// automationUIState is local to the window. Filters and the creation draft survive
// navigation; opening/cancelling creation never modifies stored tasks.
type automationUIState struct {
	creating                    bool
	filter                      int
	query, deleteID, expandedID string
}

func automationFinished(t automation.Task) bool {
	return t.RunOnce || (t.MaxRuns > 0 && t.RunCount >= t.MaxRuns)
}
func automationStatus(t automation.Task) string {
	if t.NeedsAttention {
		return "需处理"
	}
	if automationFinished(t) {
		return "已结束"
	}
	if t.Enabled {
		return "已开启"
	}
	return "已暂停"
}
func (a *App) filteredAutomations() []automation.Task {
	var tasks []automation.Task
	query := strings.ToLower(strings.TrimSpace(a.automationUI.query))
	for _, t := range a.autoTasks {
		state := 1
		if automationFinished(t) {
			state = 2
		} else if t.Enabled {
			state = 0
		}
		if a.automationUI.filter == 4 {
			if !t.NeedsAttention {
				continue
			}
		} else if a.automationUI.filter != 3 && a.automationUI.filter != state {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(t.Name+" "+t.Prompt), query) {
			continue
		}
		tasks = append(tasks, t)
	}
	sort.SliceStable(tasks, func(i, j int) bool {
		if tasks[i].Name == tasks[j].Name {
			return tasks[i].ID < tasks[j].ID
		}
		return tasks[i].Name < tasks[j].Name
	})
	return tasks
}

func (a *App) newAutomation() {
	if autoDraft.id != "" {
		autoDraft = automationDraft{minutes: 60, dayOfMonth: 1}
	}
	a.automationUI.creating = true
	autoErr = ""
}

func pendingGrantAdditions(old, next *protocol.AutomationGrant) []string {
	if next == nil {
		return nil
	}
	if old == nil {
		old = &protocol.AutomationGrant{}
	}
	var additions []string
	if next.Shell && !old.Shell {
		additions = append(additions, "执行 Shell 命令（文件、网络和进程）")
	}
	for _, scope := range []struct {
		label         string
		before, after []string
	}{
		{"目录", old.Roots, next.Roots}, {"工具", old.Tools, next.Tools}, {"网站", old.BrowserSites, next.BrowserSites}, {"MCP 工具", old.MCPTools, next.MCPTools}, {"日历", old.CalendarTargets, next.CalendarTargets},
	} {
		for _, value := range scope.after {
			if !slices.Contains(scope.before, value) {
				additions = append(additions, scope.label+" · "+value)
			}
		}
	}
	return additions
}

// States: filter buttons use native selected/focus feedback; forms are explicit,
// failed saves retain drafts, deletion requires a second click with cancellation.
func (a *App) automationSection(c *ui.Context) {
	ui.Column(c).FillWidth().Gap(theme.Space3).Children(func() {
		if autoErr != "" {
			a.settingsNote(c, autoErr, a.pal.Danger)
		}
		if a.automationUI.creating {
			a.automationForm(c)
			return
		}
		attention := 0
		for _, task := range a.autoTasks {
			if task.NeedsAttention {
				attention++
			}
		}
		labels := []string{"已开启", "已暂停", "已结束", "全部"}
		aria := []string{"任务筛选：已开启", "任务筛选：已暂停", "任务筛选：已结束", "任务筛选：全部"}
		if attention > 0 || a.automationUI.filter == 4 {
			labels = append(labels, fmt.Sprintf("需处理（%d）", attention))
			aria = append(aria, "任务筛选：需处理")
		}
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(theme.Space2).Wrap().Children(func() {
			if components.Segmented(c, &a.automationUI.filter, components.SegmentedOptions{
				Key:        "auto-filter",
				Labels:     labels,
				AriaLabels: aria,
				Sound:      a.clickAudioService(),
			}) {
				a.automationUI.deleteID = ""
				if a.automationUI.filter == 4 {
					a.automationUI.query = ""
				}
			}
			ui.Box(c).Grow(1)
			if a.settingsAction(c, "auto-new", "新建", settingsPrimary, false).Label("新建定时任务").Clicked() {
				a.newAutomation()
			}
		})
		a.settingsInput(c, &a.automationUI.query, "搜索自动化任务", "搜索自动化任务…", false)
		tasks := a.filteredAutomations()
		if len(tasks) == 0 {
			ui.Column(c).FillWidth().PaddingY(theme.Space6).Gap(theme.Space3).AlignItems(ui.Center).
				Radius(theme.RadiusCard).Background(a.pal.Card).Border(theme.BorderHairline, a.pal.Hairline).Children(func() {
				label := []string{"没有已开启的自动化任务", "没有已暂停的自动化任务", "没有已结束的自动化任务", "暂无自动化任务", "暂无需处理的任务"}[a.automationUI.filter]
				if strings.TrimSpace(a.automationUI.query) != "" {
					label = "没有匹配的自动化任务"
				}
				ui.Text(c, label).FontSize(theme.FontSecondary).TextColor(a.pal.Muted)
				switch {
				case a.automationUI.query != "":
					a.namedGhostButton(c, "clear-auto-search", "清除搜索", false, func() { a.automationUI.query = "" })
				case len(a.autoTasks) > 0:
					a.namedGhostButton(c, "all-automations", "查看全部", false, func() { a.automationUI.filter = 3 })
				default:
					if a.settingsAction(c, "auto-empty-new", "新建自动化任务", settingsPrimary, false).Label("auto-empty-new").Clicked() {
						a.newAutomation()
					}
				}
			})
		}
		// 任务列表。
		for _, t := range tasks {
			ui.Box(c).Padding(theme.Space2, theme.Space3).Radius(theme.RadiusCard).
				Background(a.pal.Card).Border(theme.BorderHairline, a.pal.Hairline).Children(func() {
				ui.Column(c).Gap(theme.SpaceHalf).Children(func() {
					ui.Row(c).FillWidth().Gap(theme.Space2).AlignItems(ui.Center).Wrap().Children(func() {
						color := a.pal.Success
						if !t.Enabled {
							color = a.pal.Faint
						}
						ui.Box(c).Size(theme.Space2, theme.Space2).Shrink(0).Radius(theme.RadiusPill).Background(color)
						title := ui.ButtonBase(c.Key("auto-details-" + t.ID)).Label("auto-details-" + t.ID).Tooltip(t.Name).Grow(1).MinWidth(140).Radius(theme.RadiusSmall).Checked(a.automationUI.expandedID == t.ID)
						listRowFeedback(c, title, a.pal, false)
						title.Children(func() {
							ui.Text(c, t.Name).FontSize(theme.FontSecondary).FontWeight(theme.WeightLabel).TextColor(a.pal.Text).SingleLine().Ellipsis("…").MinWidth(0)
						})
						if title.Clicked() {
							if a.automationUI.expandedID == t.ID {
								a.automationUI.expandedID = ""
							} else {
								a.automationUI.expandedID = t.ID
							}
						}
						ui.Text(c, automationStatus(t)).FontSize(theme.FontCaption).TextColor(a.pal.Muted).Shrink(0)
						a.namedGhostButton(c, "auto-toggle-"+t.ID, map[bool]string{true: "暂停", false: "启用"}[t.Enabled], a.autoStore == nil || automationFinished(t), func() {
							var err error
							if t.Enabled {
								_, err = a.autoStore.Pause(context.Background(), t.ID, time.Now())
							} else {
								_, err = a.autoStore.Resume(context.Background(), t.ID, time.Now())
							}
							if err != nil {
								autoErr = err.Error()
							} else {
								autoErr = ""
								a.reloadAutoTasks()
							}
						})
						a.namedGhostButton(c, "auto-edit-"+t.ID, "编辑", false, func() { a.editAutomation(t) })
						if a.autoSched != nil && a.autoSched.Running(t.ID) {
							a.namedGhostButton(c, "auto-stop-"+t.ID, "停止", false, func() { a.autoSched.Cancel(t.ID) })
						}
						a.namedGhostButton(c, "auto-run-now-"+t.ID, map[bool]string{true: "运行中…", false: "立即运行"}[autoRunning[t.ID]], a.autoSched == nil || autoRunning[t.ID], func() { a.runAutoNow(t.ID) })
						a.namedGhostButton(c, "auto-delete-"+t.ID, map[bool]string{true: "确认删除", false: "删除"}[a.automationUI.deleteID == t.ID], a.autoStore == nil || autoRunning[t.ID], func() {
							if a.automationUI.deleteID != t.ID {
								a.automationUI.deleteID = t.ID
								return
							}
							if err := a.autoStore.Delete(context.Background(), t.ID); err != nil {
								autoErr = err.Error()
							} else {
								autoErr, a.automationUI.deleteID = "", ""
								if a.autoHistory.taskID == t.ID {
									a.autoHistory.taskID, a.autoHistory.records = "", nil
								}
								a.reloadAutoTasks()
							}
						})
						if a.automationUI.deleteID == t.ID {
							a.namedGhostButton(c, "auto-delete-cancel-"+t.ID, "取消", false, func() { a.automationUI.deleteID = "" })
						}
					})
					expanded := a.automationUI.expandedID == t.ID
					detail := ""
					switch t.Sched {
					case "interval":
						detail = fmt.Sprintf("每 %d 分钟", t.Minutes)
						if expanded && t.ActiveStart != "" {
							detail += " · 窗口 " + t.ActiveStart + "-" + t.ActiveEnd
						}
						if expanded && len(t.Weekdays) > 0 && len(t.Weekdays) < 7 {
							detail += " · 指定周内日"
						}
					case "daily":
						detail = "每天 " + t.At
					case "weekly":
						detail = "每周" + weekdayName(t.DayOfWeek) + " " + t.At
					case "monthly":
						detail = fmt.Sprintf("每月 %d 日 %s", t.DayOfMonth, t.At)
					case "once":
						detail = "一次 " + t.At
					}
					if expanded && t.MaxRuns > 0 {
						detail += fmt.Sprintf(" · 已跑 %d/%d 次", t.RunCount, t.MaxRuns)
					}
					if !t.NextDue.IsZero() {
						ui.Text(c, "下次运行 "+t.NextDue.Format("2006-01-02 15:04 MST")).FontSize(theme.FontSecondary).TextColor(a.pal.Text).Wrap()
					}
					if expanded && !t.LastRun.IsZero() {
						detail += " · 上次 " + t.LastRun.Format("01-02 15:04")
					}
					ui.Text(c, detail).FontSize(theme.FontCaption).TextColor(a.pal.Muted).Wrap()
					if expanded {
						ui.Text(c, t.Name).FontSize(theme.FontSecondary).TextColor(a.pal.Text)
						ui.Text(c, t.Prompt).FontSize(theme.FontCaption).TextColor(a.pal.Muted)
					} else if t.Prompt != "" {
						ui.Text(c, t.Prompt).FontSize(theme.FontCaption).TextColor(a.pal.Muted).SingleLine().Ellipsis("…")
					}
					if t.GrantStatus == automation.GrantPending {
						ui.Row(c).FillWidth().Gap(theme.Space2).AlignItems(ui.Center).Wrap().Children(func() {
							a.settingsNote(c, "待批准权限提升 · 确认后启用调度", a.pal.Warning)
							for _, addition := range pendingGrantAdditions(t.Grant, t.PendingGrant) {
								a.settingsNote(c, addition, a.pal.Text).Wrap()
							}
							a.namedGhostButton(c, "auto-approve-grant-"+t.ID, "批准并启用", a.autoStore == nil, func() {
								if _, err := a.autoStore.ApprovePendingGrant(context.Background(), t.ID, true, time.Now()); err != nil {
									autoErr = err.Error()
								}
								a.reloadAutoTasks()
							})
							a.namedGhostButton(c, "auto-reject-grant-"+t.ID, "拒绝", a.autoStore == nil, func() {
								if _, err := a.autoStore.RejectPendingGrant(context.Background(), t.ID, time.Now()); err != nil {
									autoErr = err.Error()
								}
								a.reloadAutoTasks()
							})
						})
					}
					if t.MissedSince > 0 {
						a.settingsNote(c, "周期任务有遗漏，最早遗漏："+time.UnixMilli(t.MissedSince).In(time.Local).Format("01-02 15:04")+"。可点击立即运行补跑一次。", a.pal.Muted).Wrap()
						a.namedGhostButton(c, "skip-missed-"+t.ID, "跳过遗漏", a.autoStore == nil, func() {
							if err := a.autoStore.DismissMissed(context.Background(), t.ID, t.MissedSince, time.Now()); err != nil {
								autoErr = err.Error()
							}
							a.reloadAutoTasks()
						})
					}
					if t.LastErr != "" {
						a.settingsNote(c, "上次运行失败："+t.LastErr, a.pal.Danger)
					}
					a.autoHistoryRow(c, t)
				})
			})
		}

	})
}

func (a *App) automationForm(c *ui.Context) {
	title := "新建自动化任务"
	if autoDraft.id != "" {
		title = "编辑自动化任务"
	}
	a.settingsListSection(c, title, func() {
		a.settingsGroupedRow(c, func() {
			ui.Column(c).FillWidth().Gap(theme.Space2).Children(func() {
				ui.Text(c, "自动化任务名称").FontSize(theme.FontSecondary).TextColor(a.pal.Text)
				ui.TextInput(c, &autoDraft.name).Label("auto-name").Placeholder("例如：每日阅读摘要").FillWidth()
			})
		})
		a.settingsGroupedRow(c, func() {
			ui.Text(c, "执行内容").FontSize(theme.FontSecondary).TextColor(a.pal.Text)
			ui.TextArea(c, &autoDraft.prompt).Label("auto-prompt").Placeholder("汇总昨天的变化和今天需要处理的事项").FillWidth().Height(theme.SettingsHeaderHeight * 2)
		})
		a.settingsGroupedRow(c, func() {
			ui.Column(c).FillWidth().Gap(theme.Space3).Children(func() {
				ui.Text(c, "执行时间").FontSize(theme.FontSecondary).TextColor(a.pal.Text)
				segmented(c, &autoDraft.sched, "间隔", "每天", "每周", "每月", "一次")
				grouped := a.settingsGrouped
				a.settingsGrouped = false
				a.autoSchedFields(c)
				a.settingsGrouped = grouped
			})
		})
		a.settingsGroupedRow(c, func() {
			ui.TextInput(c, &autoDraft.projectRoot).Label("auto-project").Placeholder("工作区（留空使用当前工作区）").FillWidth()
		})
		a.automationGrantForm(c)
		a.settingsGroupedRow(c, func() {
			ui.Row(c).FillWidth().Gap(theme.Space2).Children(func() {
				ui.Box(c).Grow(1)
				a.namedGhostButton(c, "auto-create-cancel", "取消", false, func() { a.automationUI.creating = false; autoErr = "" })
				if a.settingsAction(c, "planning-auto-create", map[bool]string{true: "保存任务", false: "创建任务"}[autoDraft.id != ""], settingsPrimary, a.autoStore == nil || strings.TrimSpace(autoDraft.prompt) == "").Clicked() {
					a.createAutomation()
				}
			})
		})
	})
}

func (a *App) createAutomation() {
	if a.autoStore == nil || strings.TrimSpace(autoDraft.prompt) == "" {
		return
	}
	t, err := automationTaskFromDraft(autoDraft, a.projectRoot)
	if err != nil {
		autoErr = err.Error()
		return
	}
	if _, err := a.autoStore.Upsert(context.Background(), t, time.Now()); err != nil {
		autoErr = err.Error()
		a.invalidate()
		return
	}
	autoErr = ""
	autoDraft = automationDraft{minutes: 60, dayOfMonth: 1}
	a.automationUI.creating = false
	a.automationUI.filter, a.automationUI.query = 0, ""
	a.reloadAutoTasks()
}

func automationTaskFromDraft(draft automationDraft, projectRoot string) (automation.Task, error) {
	t := automation.Task{
		ID:          draft.id,
		OwnerKind:   automation.OwnerWorkspace,
		TimeZone:    strings.TrimSpace(draft.timeZone),
		Model:       strings.TrimSpace(draft.model),
		SessionMode: []automation.SessionMode{automation.SessionModeDaily, automation.SessionModeReuse, automation.SessionModeNew}[draft.sessionMode],
		Name:        orDefault2(draft.name, "未命名任务"),
		Prompt:      draft.prompt,
		ProjectRoot: strings.TrimSpace(draft.projectRoot),
		Enabled:     true,
	}
	if t.ProjectRoot == "" {
		t.ProjectRoot = projectRoot
	}
	t.ProjectRoot = filepath.Clean(t.ProjectRoot)
	if !filepath.IsAbs(t.ProjectRoot) {
		return automation.Task{}, fmt.Errorf("请选择绝对工作区路径")
	}
	grant := &protocol.AutomationGrant{TaskID: t.ID, Roots: append([]string{t.ProjectRoot}, automationLines(draft.roots)...), Tools: []string{}, Shell: draft.shell,
		BrowserSites: automationLines(draft.browserSites), MCPTools: automationLines(draft.mcpTools), CalendarTargets: automationLines(draft.calendarTargets)}
	if draft.writeFiles {
		grant.Tools = append(grant.Tools, "write", "edit")
	}
	if draft.memory {
		grant.Tools = append(grant.Tools, "memory_write")
	}
	if draft.planning {
		grant.Tools = append(grant.Tools, "planning_create_todo", "planning_update_todo", "planning_complete_todo", "planning_create_event", "planning_create_reminder", "planning_ack_reminder")
	}
	t.Grant = grant
	if previous := draft.preserved; previous != nil {
		t.Enabled, t.RunCount, t.RunOnce = previous.Enabled, previous.RunCount, previous.RunOnce
		t.LastRun, t.LastSessionID, t.LastSessionConfig = previous.LastRun, previous.LastSessionID, previous.LastSessionConfig
	}
	switch draft.sched {
	case 0:
		t.Sched = automation.Interval
		t.Minutes = int(draft.minutes)
		t.ActiveStart, t.ActiveEnd = strings.TrimSpace(draft.activeStart), strings.TrimSpace(draft.activeEnd)
		var wd []int
		for i, on := range draft.weekdays {
			if on {
				wd = append(wd, i)
			}
		}
		if len(wd) > 0 && len(wd) < 7 {
			t.Weekdays = wd
		}
	case 1:
		t.Sched = automation.Daily
		t.At = draft.at
	case 2:
		t.Sched = automation.Weekly
		t.At = draft.at
		t.DayOfWeek = int(draft.dayOfWeek)
	case 3:
		t.Sched = automation.Monthly
		t.At = draft.at
		t.DayOfMonth = int(draft.dayOfMonth)
	case 4:
		t.Sched = automation.Once
		t.At = draft.at
	}
	if draft.maxRuns > 0 {
		t.MaxRuns = int(draft.maxRuns)
	}
	return t, nil
}

// autoSchedFields 按调度类型动态渲染专属字段（PP-05）。
func (a *App) autoSchedFields(c *ui.Context) { a.automationScheduleFields(c, &autoDraft) }

func (a *App) automationScheduleFields(c *ui.Context, draft *automationDraft) {
	a.settingsInput(c, &draft.timeZone, "任务时区", "默认使用当前时区，例如 Asia/Shanghai", false)

	switch draft.sched {
	case 0: // interval：间隔 + 窗口 + 周内日 + 限次
		ui.Row(c).FillWidth().Gap(theme.Space2).AlignItems(ui.Center).Wrap().Children(func() {
			ui.Text(c, "间隔（分钟）").FontSize(theme.FontSecondary).TextColor(a.pal.Text).Grow(1)
			ui.NumberInput(c, &draft.minutes, 1, 1440, 1).Width(theme.SettingsSliderWidth).Label("auto-minutes")
		})
		ui.Row(c).FillWidth().Gap(theme.Space2).AlignItems(ui.Center).Wrap().Children(func() {
			ui.Text(c, "限次（0=不限）").FontSize(theme.FontSecondary).TextColor(a.pal.Text).Grow(1)
			ui.NumberInput(c, &draft.maxRuns, 0, 9999, 1).Width(theme.SettingsSliderWidth).Label("auto-maxruns")
		})
		ui.Row(c).FillWidth().Gap(theme.Space2).Wrap().Children(func() {
			ui.Text(c, "每日窗口").FontSize(theme.FontCaption).TextColor(a.pal.Muted)
			ui.TextInput(c, &draft.activeStart).Placeholder("09:00").Width(theme.ControlHeightRow * 3).Label("auto-window-start")
			ui.Text(c, "至").FontSize(theme.FontCaption).TextColor(a.pal.Muted)
			ui.TextInput(c, &draft.activeEnd).Placeholder("17:00").Width(theme.ControlHeightRow * 3).Label("auto-window-end")
			ui.Box(c).Grow(1)
		})
		ui.Row(c).Wrap().Gap(theme.Space1).Children(func() {
			ui.Text(c, "运行日").FontSize(theme.FontCaption).TextColor(a.pal.Muted)
			for i, name := range []string{"日", "一", "二", "三", "四", "五", "六"} {
				ui.Checkbox(c.Key(fmt.Sprintf("auto-weekday-%d", i)), &draft.weekdays[i], name).Label("auto-weekday-" + name)
			}
			ui.Box(c).Grow(1)
		})
	case 1: // daily
		ui.Row(c).FillWidth().Gap(theme.Space2).Wrap().Children(func() {
			ui.Text(c, "时刻").FontSize(theme.FontCaption).TextColor(a.pal.Muted)
			ui.TextInput(c, &draft.at).Label("auto-at").Placeholder("09:30").Grow(1)
		})
	case 2: // weekly
		ui.Row(c).FillWidth().Gap(theme.Space2).Wrap().Children(func() {
			ui.Text(c, "星期").FontSize(theme.FontCaption).TextColor(a.pal.Muted)
			days := []string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}
			day := days[min(6, max(0, int(draft.dayOfWeek)))]
			if ui.Select(c.Key("weekly-day"), &day, days).Label("auto-day-of-week").Changed() {
				draft.dayOfWeek = float64(slices.Index(days, day))
			}
			ui.Text(c, "时刻").FontSize(theme.FontCaption).TextColor(a.pal.Muted)
			ui.TextInput(c, &draft.at).Label("auto-at").Placeholder("09:30").Grow(1).MinWidth(theme.ControlHeightPill * 2)
		})
	case 3: // monthly
		ui.Row(c).FillWidth().Gap(theme.Space2).Wrap().Children(func() {
			ui.Text(c, "日期（1-31）").FontSize(theme.FontCaption).TextColor(a.pal.Muted)
			ui.NumberInput(c, &draft.dayOfMonth, 1, 31, 1).Width(theme.ControlHeightPill * 2).Label("auto-dom")
			ui.Text(c, "时刻").FontSize(theme.FontCaption).TextColor(a.pal.Muted)
			ui.TextInput(c, &draft.at).Label("auto-at").Placeholder("09:30").Grow(1).MinWidth(theme.ControlHeightPill * 2)
		})
	case 4: // once
		ui.Row(c).Gap(theme.Space2).Children(func() {
			ui.Text(c, "时刻").FontSize(theme.FontCaption).TextColor(a.pal.Muted)
			ui.TextInput(c, &draft.at).Label("auto-at").Placeholder("2026-11-08 09:00").Grow(1)
		})
	}
}

// runAutoNow 立即运行（PP-05）。
func (a *App) runAutoNow(id string) {
	if a.autoSched == nil || autoRunning[id] {
		return
	}
	autoRunning[id], autoErr = true, ""
	go func() {
		_, err := a.autoSched.RunNow(context.Background(), id)
		a.onMain(func() {
			delete(autoRunning, id)
			if err != nil {
				autoErr = err.Error()
			}
			a.reloadAutoTasks()
			a.invalidate()
		})
	}()
}

// weekdayName 中文星期名。
func weekdayName(w int) string {
	names := []string{"日", "一", "二", "三", "四", "五", "六"}
	if w < 0 || w > 6 {
		return "?"
	}
	return names[w]
}

func automationLines(text string) []string {
	out := []string{}
	for _, value := range strings.Split(text, "\n") {
		if value = strings.TrimSpace(value); value != "" {
			out = append(out, value)
		}
	}
	return out
}
func (a *App) automationGrantForm(c *ui.Context) { a.automationGrantFields(c, &autoDraft, false) }

func (a *App) automationGrantFields(c *ui.Context, draft *automationDraft, botBound bool) {
	a.settingsGroupedRow(c, func() {
		a.namedGhostButton(c, "auto-grant-expand", map[bool]string{true: "收起会话与任务授权", false: "会话与任务授权"}[draft.advanced], false, func() { draft.advanced = !draft.advanced })
		if !draft.advanced {
			a.settingsNote(c, "默认同日复用；写文件、Shell 和外部工具需要在此授权", a.pal.Muted)
		}
	})
	if !draft.advanced {
		return
	}
	a.settingsGroupedRow(c, func() {
		ui.Column(c).FillWidth().Gap(theme.Space2).Children(func() {
			if !botBound {
				ui.TextInput(c, &draft.model).Label("auto-model").Placeholder("模型（留空使用默认模型）").FillWidth()
			}
			ui.Text(c, "运行会话").FontSize(theme.FontSecondary).TextColor(a.pal.Text)
			a.settingsSegmentSized(c, &draft.sessionMode, true, "同日复用", "长期复用", "每次新建")
			ui.Text(c, "本任务授权；修改只影响后续运行").FontSize(theme.FontSecondary).TextColor(a.pal.Text)
			ui.Checkbox(c, &draft.writeFiles, "修改授权目录内文件").Label("auto-grant-write")
			ui.Checkbox(c, &draft.shell, "执行 Shell 命令（可访问文件、网络及启动进程）").Label("auto-grant-shell")
			ui.Checkbox(c, &draft.memory, "维护长期记忆").Label("auto-grant-memory")
			ui.Checkbox(c, &draft.planning, "创建和更新本地任务及日程").Label("auto-grant-planning")
			ui.TextArea(c, &draft.roots).NoWrap().Label("auto-grant-roots").Placeholder("附加授权目录，每行一个绝对路径").FillWidth().Height(theme.ControlHeightRow * 2)
			ui.TextArea(c, &draft.mcpTools).NoWrap().Label("auto-grant-mcp").Placeholder("允许调用的 MCP 工具名称，每行一个；留空不授权").FillWidth().Height(theme.ControlHeightRow * 2)
		})
	})
}
func (a *App) editAutomation(t automation.Task) {
	autoDraft = automationDraftFromTask(t)
	a.automationUI.creating = true
	autoErr = ""
}

func automationDraftFromTask(t automation.Task) automationDraft {
	draft := automationDraft{timeZone: t.TimeZone, id: t.ID, name: t.Name, prompt: t.Prompt, projectRoot: t.ProjectRoot, model: t.Model, minutes: float64(t.Minutes), at: t.At,
		dayOfWeek: float64(t.DayOfWeek), dayOfMonth: float64(t.DayOfMonth), activeStart: t.ActiveStart, activeEnd: t.ActiveEnd, maxRuns: float64(t.MaxRuns), preserved: &t}
	draft.sched = map[automation.Schedule]int{automation.Interval: 0, automation.Daily: 1, automation.Weekly: 2, automation.Monthly: 3, automation.Once: 4}[t.Sched]
	draft.sessionMode = map[automation.SessionMode]int{automation.SessionModeDaily: 0, automation.SessionModeReuse: 1, "": 2, automation.SessionModeNew: 2}[t.SessionMode]
	for _, day := range t.Weekdays {
		if day >= 0 && day < 7 {
			draft.weekdays[day] = true
		}
	}
	if g := t.Grant; g != nil {
		draft.shell = g.Shell
		for _, tool := range g.Tools {
			switch tool {
			case "write", "edit":
				draft.writeFiles = true
			case "memory_write":
				draft.memory = true
			case "planning_create_todo":
				draft.planning = true
			}
		}
		var roots []string
		for _, root := range g.Roots {
			if root != t.ProjectRoot {
				roots = append(roots, root)
			}
		}
		draft.roots, draft.mcpTools = strings.Join(roots, "\n"), strings.Join(g.MCPTools, "\n")
		draft.browserSites, draft.calendarTargets = strings.Join(g.BrowserSites, "\n"), strings.Join(g.CalendarTargets, "\n")
	}
	return draft
}
