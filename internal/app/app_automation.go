package app

import (
	"context"
	"fmt"
	"time"

	"sable/internal/orchestration/automation"
)

// startAutomation initializes the unified Go SQLite Automation engine
// (`~/.sable*/automation.db`) for both workspace and team bot automations.
func (a *App) startAutomation() {
	path := a.autoDBPath
	if path == "" {
		var err error
		path, err = automation.DefaultDBPath()
		if err != nil {
			return
		}
	}
	store, err := automation.Open(context.Background(), path)
	if err != nil {
		autoErr = "打开自动化数据库失败：" + err.Error()
		return
	}
	a.autoStore = store
	a.autoSched = automation.NewScheduler(store, a.runAutomationContext, automation.SchedulerOptions{
		OnChanged: func() {
			a.reloadAutoTasks()
			a.onMain(func() {
				if a.autoHistory.taskID != "" {
					a.loadAutoHistory(a.autoHistory.taskID)
				}
			})
		},
	})
	_ = a.autoSched.Recover(context.Background(), time.Now())
	if a.sessionManager != nil {
		a.sessionManager.OnAutomationTakenOver = func(id string) {
			if err := store.ReleaseSession(context.Background(), id, time.Now()); err != nil {
				autoErr = err.Error()
			}
			a.reloadAutoTasks()
		}
	}
	a.reloadAutoTasks()
	a.autoSched.Start()
}

func (a *App) runAutomationTask(t automation.Task) error {
	if a.sessionManager != nil {
		if a.sessionManager.Client() == nil {
			return fmt.Errorf("sidecar 未连接")
		}
		a.onMain(func() {
			root := t.ProjectRoot
			if root == "" {
				root = a.projectRoot
			}
			a.sessionManager.Open(root, "", nil).SendPrompt(t.Prompt)
		})
		return nil
	}
	root := t.ProjectRoot
	if root == "" || root == a.projectRoot {
		return a.chat.RunPrompt(t.Prompt)
	}
	client := a.sharedClient()
	if client == nil {
		return fmt.Errorf("sidecar 未连接")
	}
	temp := a.newChat()
	temp.SetOwner(false)
	temp.AttachClient(a.win, root, client)
	defer temp.Close()
	return temp.RunPrompt(t.Prompt)
}

func (a *App) reloadAutoTasks() {
	if a.autoStore == nil {
		return
	}
	list, err := a.autoStore.List(context.Background(), automation.ListFilter{})
	if err != nil {
		a.onMain(func() { autoErr = "读取自动化任务失败：" + err.Error(); a.invalidate() })
		return
	}
	a.onMain(func() {
		a.autoTasks = list
		a.invalidate()
	})
}
