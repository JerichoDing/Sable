package app

import (
	"fmt"
	"path/filepath"

	"sable/internal/services/automation"
)

// startAutomation 装配定时任务：存储 + 调度器（Runner=主 Chat 新会话）。
func (a *App) startAutomation() {
	store, err := automation.Default()
	if err != nil {
		return
	}
	a.autoStore = store
	a.autoSched = automation.NewContextScheduler(store, a.runAutomationContext)
	a.autoSched.OnChanged = func() {
		a.reloadAutoTasks()
		a.onMain(func() {
			if autoHistoryOpen != "" {
				a.loadAutoHistory(autoHistoryOpen)
			}
		})
	}
	if a.sessionManager != nil {
		a.sessionManager.OnAutomationTakenOver = func(id string) {
			if err := store.ReleaseSession(id); err != nil {
				autoErr = err.Error()
			}
			a.reloadAutoTasks()
		}
	}

	a.reloadAutoTasks()
	// 运行历史（PP-05）：与 automations.json 同级 runs/ 目录。
	a.autoSched.SetHistory(automation.NewHistory(filepath.Join(a.autoStore.Path(), "..", "runs")))
	a.autoSched.Start()
}

// reloadAutoTasks 刷新任务列表缓存（主线程）。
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
	list, err := a.autoStore.Load()
	if err != nil {
		a.onMain(func() { autoErr = "读取自动化任务失败：" + err.Error(); a.invalidate() })
		return
	}
	a.onMain(func() {
		a.autoTasks = list
		a.invalidate()
	})
}
