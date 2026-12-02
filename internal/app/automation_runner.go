package app

import (
	"context"
	"fmt"
	"time"

	"sable/internal/chat"
	"sable/internal/orchestration/automation"
	"sable/internal/protocol"
)

func (a *App) runAutomationContext(ctx context.Context, rc automation.RunContext, report func(string, string) error) (automation.RunOutcome, error) {
	task := rc.Task
	if a.sessionManager == nil {
		return automation.RunOutcome{}, fmt.Errorf("后台会话管理器尚未连接")
	}
	if task.ProjectRoot == "" {
		return automation.RunOutcome{}, &automation.RunError{Status: "needs_attention", Message: "请编辑任务并选择工作区"}
	}
	grant := protocol.AutomationGrant{
		TaskID:          task.ID,
		Roots:           []string{task.ProjectRoot},
		Tools:           []string{},
		BrowserSites:    []string{},
		MCPTools:        []string{},
		CalendarTargets: []string{},
	}
	if task.Grant != nil {
		grant = *task.Grant
		grant.TaskID = task.ID
	}
	reuseID := rc.ReusableSessionID
	if reuseID == "" {
		reuseID = automation.ReusableSession(task, time.Now())
	}
	result, err := a.sessionManager.RunBackground(ctx, chat.BackgroundRequest{
		ProjectRoot: task.ProjectRoot,
		Model:       task.Model,
		SessionID:   reuseID,
		Text:        task.Prompt, Name: task.Name,
		Grant: grant,
	}, report)
	if err != nil {
		return automation.RunOutcome{}, err
	}
	if result.Outcome == "succeeded" {
		return automation.RunOutcome{Summary: "done"}, nil
	}
	status := map[string]string{
		"failed":          "error",
		"cancelled":       "cancelled",
		"interrupted":     "interrupted",
		"needs_attention": "needs_attention",
	}[result.Outcome]
	if status == "" {
		status = "error"
	}
	message := result.Error
	if message == "" {
		message = "自动化运行：" + result.Outcome
	}
	return automation.RunOutcome{}, &automation.RunError{Status: status, Message: message}
}
