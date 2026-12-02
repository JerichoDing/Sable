package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"sable/internal/protocol"
	"time"
)

type BackgroundRequest struct {
	ProjectRoot, SessionID, Model, Text, Name string
	Grant                                     protocol.AutomationGrant
}

// RunBackground is called from a worker; all view mutations stay on the UI
// dispatcher. It returns only after the run's terminal event or cancellation.
func (m *Manager) RunBackground(ctx context.Context, req BackgroundRequest, report func(string, string) error) (RunCompletion, error) {
	done := make(chan RunCompletion, 1)
	started := make(chan error, 1)
	var target *Chat
	var runID, sessionID string
	m.dispatch(func() {
		if err := ctx.Err(); err != nil {
			started <- err
			return
		}
		if m.Client() == nil {
			started <- fmt.Errorf("sidecar 未连接")
			return
		}
		// Grant memory is owned by this run, never by an editable form.
		data, err := json.Marshal(req.Grant)
		if err != nil {
			started <- err
			return
		}
		var grant protocol.AutomationGrant
		if err = json.Unmarshal(data, &grant); err != nil {
			started <- err
			return
		}
		inherit := &Chat{model: req.Model, attachedDirs: append([]string{}, grant.Roots...)}
		target = m.Open(req.ProjectRoot, req.SessionID, inherit)
		if target.projectRoot != req.ProjectRoot || target.history.only || target.runActive {
			started <- fmt.Errorf("自动化目标会话不可用或仍在运行")
			return
		}
		target.automationGrant = &grant
		target.appendUser(req.Text, nil)
		target.lastUser().automationSource = true
		target.lastUser().automationName = req.Name
		target.messages = append(target.messages, target.newReply())
		runID, sessionID = newRunID(), target.sessionID
		runCtx, cancel := context.WithCancel(ctx)
		target.runID, target.runActive, target.runCancel, target.lastOutcome = runID, true, cancel, ""
		target.lastActivity = time.Now()
		if m.backgroundResults == nil {
			m.backgroundResults = map[string]chan RunCompletion{}
		}
		m.backgroundResults[runID] = done
		if err = report(sessionID, runID); err != nil {
			m.finishRun(target, protocol.Event{SessionID: sessionID, RunID: runID, Outcome: "failed", Error: err.Error()})
			started <- err
			return
		}
		m.updateDirectory(req.ProjectRoot)
		m.submit(target, protocol.PromptRequest{SessionID: sessionID, RunID: runID, Text: req.Text, Presentation: &protocol.MessagePresentation{Text: req.Text, Attachments: []protocol.TextAttachment{}, AutomationSource: true, AutomationName: req.Name}, Automation: &grant}, runCtx)
		started <- nil
		m.changed()
	})
	select {
	case err := <-started:
		if err != nil {
			return RunCompletion{}, err
		}
	case <-ctx.Done():
		return RunCompletion{}, ctx.Err()
	}
	select {
	case result := <-done:
		return result, nil
	case <-ctx.Done():
		m.dispatch(func() {
			delete(m.backgroundResults, runID)
			if target.runID == runID && target.runActive {
				target.stop()
			}
		})
		// Abort the actual SDK operation; run identity prevents stopping a newer run.
		if client := m.Client(); client != nil {
			stop, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_ = client.Abort(stop, protocol.AbortRequest{SessionID: sessionID, RunID: runID})
		}
		return RunCompletion{}, ctx.Err()
	}
}

func (ch *Chat) takeOverAutomation() {
	if ch.automationGrant == nil {
		return
	}
	ch.automationGrant = nil
	if ch.manager != nil && ch.manager.OnAutomationTakenOver != nil {
		ch.manager.OnAutomationTakenOver(ch.sessionID)
	}
}
