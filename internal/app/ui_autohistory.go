// 运行历史（PP-05 Task 5）：任务卡内可展开的历史区（最近记录、状态
// 色点、错误/摘要），Agent 页自动化区就地查看（不占新导航项）。
package app

import (
	"context"
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"

	bizcomponents "sable/internal/business/components"
	"sable/internal/orchestration/automation"
	"sable/internal/theme"
)

type automationHistory struct {
	taskID     string
	records    []automation.RunRecord
	loading    bool
	err        string
	generation uint64
	expanded   map[string]bool
}

// autoHistoryRow 在任务卡内渲染「历史」按钮与展开区。
func (a *App) autoHistoryRow(c *ui.Context, t automation.Task) {
	ui.Row(c).Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
		a.namedGhostButton(c, "auto-history-"+t.ID, map[bool]string{true: "收起历史", false: "历史"}[a.autoHistory.taskID == t.ID], false, func() {
			if a.autoHistory.taskID == t.ID {
				a.autoHistory.taskID, a.autoHistory.records, a.autoHistory.loading = "", nil, false
			} else {
				a.autoHistory.taskID, a.autoHistory.records, a.autoHistory.loading = t.ID, nil, false
				a.autoHistory.expanded = map[string]bool{}
				a.loadAutoHistory(t.ID)
			}
		})
	})
	if a.autoHistory.taskID == t.ID {
		a.autoHistoryList(c)
	}
}

// autoHistoryList 展开的历史列表（接入 Beautiful UI Task Rows (List)）。
func (a *App) autoHistoryList(c *ui.Context) {
	if a.autoHistory.loading {
		bizcomponents.Loading(c, bizcomponents.LoadingProps{
			Model: bizcomponents.LoadingModel{Key: "auto-history-loading", Mode: bizcomponents.LoadingModeDrive, Status: bizcomponents.LoadingStatusRunning, Label: "加载历史中…"},
			Sound: a.clickAudioService(),
		})
		return
	}
	if a.autoHistory.err != "" {
		a.settingsNote(c, a.autoHistory.err, a.pal.Danger).Wrap()
		a.namedGhostButton(c, "auto-history-retry", "重试读取历史", false, func() { a.loadAutoHistory(a.autoHistory.taskID) })
		return
	}
	if len(a.autoHistory.records) == 0 {
		ui.Box(c).FillWidth().Padding(theme.Space2).Radius(theme.RadiusInput).
			Background(a.pal.Bg).Children(func() {
			ui.Text(c, "（暂无运行记录）").FontSize(theme.FontCaption).TextColor(a.pal.Muted)
		})
		return
	}
	rows := make([]bizcomponents.TaskRowsRow, 0, len(a.autoHistory.records))
	records := map[string]automation.RunRecord{}
	for _, r := range a.autoHistory.records {
		records[r.ID] = r
		action := ""
		if r.SessionID != "" && a.sessionManager != nil {
			action = "查看运行会话"
		}
		st := bizcomponents.TaskRowsStatusDone
		switch r.Status {
		case "error":
			st = bizcomponents.TaskRowsStatusFailed
		case "running":
			st = bizcomponents.TaskRowsStatusRunning
		case "cancelled":
			st = bizcomponents.TaskRowsStatusCancelled
		}
		dur := ""
		if r.EndAt > 0 {
			d := time.Duration(r.EndAt-r.StartAt) * time.Millisecond
			dur = fmt.Sprintf("%.1fs", d.Seconds())
		}
		rows = append(rows, bizcomponents.TaskRowsRow{
			ID:          r.ID,
			ActionLabel: action,
			Title:       time.UnixMilli(r.StartAt).Format("01-02 15:04:05"),
			Subtitle:    r.Summary,
			Meta:        dur,
			Status:      st,
			ErrorText:   r.Error,
		})
	}
	ui.Scroll(c.Key("auto-history-list")).Scrollbars(false).MaxHeight(220).FillWidth().Children(func() {
		bizcomponents.TaskRows(c, bizcomponents.TaskRowsProps{
			Model: bizcomponents.TaskRowsModel{Key: "history-records", Rows: rows}, ExpandedIDs: a.autoHistory.expanded, Sound: a.clickAudioService(),
			OnAction: func(row bizcomponents.TaskRowsRow) {
				record := records[row.ID]
				root := record.ProjectRoot
				if root == "" {
					root = a.projectRoot
				}
				target := a.sessionManager.Open(root, record.SessionID, nil)
				a.showManagedSession(a.chat, target)
				if a.chat == target {
					a.settingsOpen = false
				}
			},
		})
	})
}

// loadAutoHistory 拉历史（goroutine 安全）。
func (a *App) loadAutoHistory(taskID string) {
	a.autoHistory.generation++
	epoch := a.autoHistory.generation
	a.autoHistory.err = ""
	store := a.autoStore
	if store == nil {
		a.autoHistory.loading = false
		a.autoHistory.err = "任务存储未就绪，无法读取运行历史"
		return
	}
	a.autoHistory.loading = true
	a.launchWorkspaceIO(func() func() {
		recs, err := store.ListRuns(context.Background(), taskID, 50)
		return func() {
			if a.autoHistory.taskID == taskID && epoch == a.autoHistory.generation {
				if err != nil {
					a.autoHistory.err = "无法读取运行历史：" + err.Error()
				}
				a.autoHistory.records, a.autoHistory.loading = recs, false
				a.invalidate()
			}
		}
	})
}
