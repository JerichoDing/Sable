// 运行历史（PP-05 Task 5）：任务卡内可展开的历史区（最近记录、状态
// 色点、错误/摘要），Agent 页自动化区就地查看（不占新导航项）。
package app

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"

	bizcomponents "mygo-pilot/internal/business/components"
	"mygo-pilot/internal/services/automation"
	"mygo-pilot/internal/theme"
)

// autoHistoryOpen 记录展开中的任务 ID（同时至多一个）。
var autoHistoryOpen string

// autoHistoryCache 是展开时拉取的记录缓存（新→旧）。
var autoHistoryCache []automation.RunRecord
var autoHistoryLoading bool

// autoHistoryRow 在任务卡内渲染「历史」按钮与展开区。
func (a *App) autoHistoryRow(c *ui.Context, t automation.Task) {
	ui.Row(c).Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
		a.namedGhostButton(c, "auto-history-"+t.ID, map[bool]string{true: "收起历史", false: "历史"}[autoHistoryOpen == t.ID], false, func() {
			if autoHistoryOpen == t.ID {
				autoHistoryOpen, autoHistoryCache, autoHistoryLoading = "", nil, false
			} else {
				autoHistoryOpen, autoHistoryCache, autoHistoryLoading = t.ID, nil, false
				a.loadAutoHistory(t.ID)
			}
		})
	})
	if autoHistoryOpen == t.ID {
		a.autoHistoryList(c)
	}
}

// autoHistoryList 展开的历史列表（接入 Beautiful UI Task Rows (List)）。
func (a *App) autoHistoryList(c *ui.Context) {
	if autoHistoryLoading {
		bizcomponents.Loading(c, bizcomponents.LoadingProps{
			Model: bizcomponents.LoadingModel{Key: "auto-history-loading", Mode: bizcomponents.LoadingModeDrive, Status: bizcomponents.LoadingStatusRunning, Label: "加载历史中…"},
			Sound: a.clickAudioService(),
		})
		return
	}
	if len(autoHistoryCache) == 0 {
		ui.Box(c).FillWidth().Padding(theme.Space2).Radius(theme.RadiusInput).
			Background(a.pal.Bg).Children(func() {
			ui.Text(c, "（暂无运行记录）").FontSize(theme.FontCaption).TextColor(a.pal.Muted)
		})
		return
	}
	rows := make([]bizcomponents.TaskRowsRow, 0, len(autoHistoryCache))
	for _, r := range autoHistoryCache {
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
			ID:        r.ID,
			Title:     time.UnixMilli(r.StartAt).Format("01-02 15:04:05"),
			Subtitle:  r.Summary,
			Meta:      dur,
			Status:    st,
			ErrorText: r.Error,
		})
	}
	ui.Scroll(c.Key("auto-history-list")).MaxHeight(220).FillWidth().Children(func() {
		ui.Column(c).FillWidth().Gap(theme.Space2).Children(func() {
			bizcomponents.TaskRows(c, bizcomponents.TaskRowsProps{
				Model: bizcomponents.TaskRowsModel{
					Key:  "auto-history-rows",
					Rows: rows,
				},
				Sound: a.clickAudioService(),
			})
			for _, r := range autoHistoryCache {
				record := r
				if record.SessionID != "" && a.sessionManager != nil {
					a.namedGhostButton(c, "auto-result-"+record.ID, "查看运行会话", false, func() {
						root := record.ProjectRoot
						if root == "" {
							root = a.projectRoot
						}
						target := a.sessionManager.Open(root, record.SessionID, nil)
						a.showManagedSession(a.chat, target)
					})
				}
			}
		})
	})
}

// loadAutoHistory 拉历史（goroutine 安全）。
func (a *App) loadAutoHistory(taskID string) {
	if a.autoSched == nil {
		return
	}
	autoHistoryLoading = true
	go func() {
		// History 经 Scheduler 持有；此处直接读实例。
		h := a.autoSched.History()
		var recs []automation.RunRecord
		if h != nil {
			recs = h.List(taskID)
		}
		a.onMain(func() {
			if autoHistoryOpen == taskID {
				autoHistoryCache, autoHistoryLoading = recs, false
				a.invalidate()
			}
		})
	}()
}
