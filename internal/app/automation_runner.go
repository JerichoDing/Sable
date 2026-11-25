package app

import (
	"context"
	"fmt"
	"mygo-pilot/internal/chat"
	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/services/automation"
	"time"
)

func (a *App) runAutomationContext(ctx context.Context, task automation.Task, report func(string, string) error) error {
	if a.sessionManager == nil {
		return fmt.Errorf("后台会话管理器尚未连接")
	}
	if task.ProjectRoot == "" {
		return &automation.RunError{Status: "needs_attention", Message: "请编辑任务并选择工作区"}
	}
	grant := protocol.AutomationGrant{TaskID: task.ID, Roots: []string{task.ProjectRoot}, Tools: []string{}, BrowserSites: []string{}, MCPTools: []string{}, CalendarTargets: []string{}}
	if task.Grant != nil {
		grant = *task.Grant
		grant.TaskID = task.ID
	}
	result, err := a.sessionManager.RunBackground(ctx, chat.BackgroundRequest{
		ProjectRoot: task.ProjectRoot, Model: task.Model, SessionID: automation.ReusableSession(task, time.Now()), Text: task.Prompt, Grant: grant,
	}, report)
	if err != nil {
		return err
	}
	if result.Outcome == "succeeded" {
		return nil
	}
	status := map[string]string{"failed": "error", "cancelled": "cancelled", "interrupted": "interrupted", "needs_attention": "needs_attention"}[result.Outcome]
	if status == "" {
		status = "error"
	}
	message := result.Error
	if message == "" {
		message = "自动化运行：" + result.Outcome
	}
	return &automation.RunError{Status: status, Message: message}
}
