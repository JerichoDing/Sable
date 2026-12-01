package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"sable/internal/appenv"
	"sable/internal/business"
	"sable/internal/chat"
	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/orchestration/automation"
	"sable/internal/orchestration/collab"
	"sable/internal/orchestration/queue"
	"sable/internal/protocol"
	"sable/internal/services/credentials"
	"sable/internal/theme"
)

// credentialsStore lazily opens the OS-keychain-backed MCP credential store.
func (a *App) credentialsStore() *credentials.MCPStore {
	a.credMu.Lock()
	defer a.credMu.Unlock()
	if a.mcpCreds != nil {
		return a.mcpCreds
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	metaPath := filepath.Join(appenv.DataRoot(home), "mcp-credentials.json")
	store, err := credentials.NewMCPStore(metaPath, credentials.SystemSecrets())
	if err != nil {
		return nil
	}
	a.mcpCreds = store
	return store
}

// collabHost lazily opens ~/.sable(-dev|-test)/collab.db and owns Go's
// authoritative collaboration Coordinator and NativeHost.
func (a *App) collabHost() (*collab.Coordinator, *collab.NativeHost) {
	a.orchMu.Lock()
	defer a.orchMu.Unlock()
	if a.collabCoord != nil {
		return a.collabCoord, a.collabNativeHost
	}
	path := a.collabDBPath
	if path == "" {
		var err error
		path, err = collab.DefaultDBPath()
		if err != nil {
			return nil, nil
		}
	}
	store, err := collab.Open(context.Background(), path)
	if err != nil {
		return nil, nil
	}
	coord := collab.NewCoordinator(store, &appCollabRuntime{app: a}, collab.Options{
		OnDelegationChanged: func(d collab.Delegation) {
			a.onMain(func() {
				a.refreshCollabSidebarCache(d.ParentSessionID)
				a.invalidate()
			})
		},
		OnWaitingChanged: func(parentSessionID string, waiting bool, activeCount int) {
			if !waiting && activeCount == 0 && a.msgQueue != nil {
				a.msgQueue.OnCollabSettled(parentSessionID)
			}
			a.onMain(a.invalidate)
		},
	})
	host := collab.NewNativeHost(coord)
	a.collabStore = store
	a.collabCoord = coord
	a.collabNativeHost = host
	return coord, host
}

// queueCoordinator lazily creates Go's authoritative per-session Deferred Queue.
func (a *App) queueCoordinator() *queue.Coordinator {
	a.orchMu.Lock()
	defer a.orchMu.Unlock()
	if a.msgQueue != nil {
		return a.msgQueue
	}
	a.msgQueue = queue.NewCoordinator(queue.Options{
		Dispatcher: &appQueueDispatcher{app: a},
		HasPendingCollab: func(sessionID string) bool {
			if a.collabStore == nil || sessionID == "" {
				return false
			}
			n, err := a.collabStore.CountPendingOrActiveByParent(context.Background(), sessionID)
			return err == nil && n > 0
		},
		OnChanged: func(sessionID string) {
			a.onMain(a.invalidate)
		},
		OnError: func(sessionID string, _ queue.QueuedMessage, err error) {
			if err == nil || sessionID == "" {
				return
			}
			a.onMain(func() {
				a.rangeOpenChats(func(ch *chat.Chat) bool {
					if ch != nil && ch.SessionID() == sessionID {
						ch.SetStatusError(err)
						return false
					}
					return true
				})
				a.invalidate()
			})
		},
	})
	return a.msgQueue
}

// automationNativeHost returns the NativeBridge v2 host for capability "automation".
func (a *App) automationNativeHost() *automation.NativeHost {
	a.orchMu.Lock()
	defer a.orchMu.Unlock()
	if a.autoNativeHost != nil {
		return a.autoNativeHost
	}
	if a.autoStore == nil {
		return nil
	}
	a.autoNativeHost = automation.NewNativeHost(a.autoStore, a.autoSched, automation.HostOptions{
		ListWorkspaces: func(ctx context.Context) ([]automation.WorkspaceInfo, error) {
			out := make([]automation.WorkspaceInfo, 0, len(a.projectRoots))
			for _, r := range a.projectRoots {
				out = append(out, automation.WorkspaceInfo{
					ID:        r,
					Root:      r,
					Name:      filepath.Base(r),
					IsDefault: r == a.projectRoot,
				})
			}
			return out, nil
		},
	})
	return a.autoNativeHost
}

func (a *App) closeOrchestrationServices() {
	if a.msgQueue != nil {
		a.msgQueue.Close()
	}
	if a.autoSched != nil {
		a.autoSched.Stop()
	}
	if a.autoStore != nil {
		_ = a.autoStore.Close()
	}
	if a.collabCoord != nil {
		a.collabCoord.Close()
	}
	if a.collabStore != nil {
		_ = a.collabStore.Close()
	}
}

func (a *App) refreshCollabSidebarCache(parentSessionID string) {
	if a.collabStore == nil || parentSessionID == "" {
		return
	}
	go func() {
		items, err := a.collabStore.ListByParent(context.Background(), parentSessionID, "")
		if err != nil {
			return
		}
		a.onMain(func() {
			if a.collabChildren == nil {
				a.collabChildren = map[string][]collab.Delegation{}
			}
			a.collabChildren[parentSessionID] = items
			a.invalidate()
		})
	}()
}

// appCollabRuntime connects collab.Coordinator to chat.Manager + sidecar sessions.
type appCollabRuntime struct {
	app *App
}

func (r *appCollabRuntime) StartChild(ctx context.Context, req collab.ChildStartRequest) (string, error) {
	if r.app.sessionManager == nil {
		return "", fmt.Errorf("session manager unavailable")
	}
	client := r.app.sessionManager.Client()
	if client == nil {
		return "", fmt.Errorf("sidecar not connected")
	}
	root := req.ProjectRoot
	if root == "" {
		root = r.app.projectRoot
	}
	res, err := client.CreateSession(ctx, protocol.SessionRequest{
		ProjectRoot:  root,
		Model:        req.ModelID,
		AttachedDirs: req.AttachedDirs,
	})
	if err != nil {
		return "", err
	}
	if req.ThinkingLevel != "" {
		_, _ = client.SetThinkingLevel(ctx, protocol.SetThinkingLevelRequest{
			SessionID: res.SessionID,
			Level:     req.ThinkingLevel,
		})
	}
	r.app.trackCollabChildRun(res.SessionID)
	prompt := strings.TrimSpace(req.Task)
	if req.ExpectedOutput != "" {
		prompt += "\n\nExpected output:\n" + req.ExpectedOutput
	}
	if err := client.Prompt(ctx, protocol.PromptRequest{
		SessionID: res.SessionID,
		Text:      prompt,
	}); err != nil {
		return res.SessionID, err
	}
	return res.SessionID, nil
}

func (r *appCollabRuntime) ContinueChild(ctx context.Context, req collab.ChildContinueRequest) error {
	if r.app.sessionManager == nil {
		return fmt.Errorf("session manager unavailable")
	}
	client := r.app.sessionManager.Client()
	if client == nil {
		return fmt.Errorf("sidecar not connected")
	}
	r.app.trackCollabChildRun(req.ChildSessionID)
	return client.Prompt(ctx, protocol.PromptRequest{
		SessionID: req.ChildSessionID,
		Text:      req.Message,
	})
}

func (r *appCollabRuntime) StopChild(ctx context.Context, childSessionID string) error {
	if r.app.sessionManager == nil {
		return nil
	}
	client := r.app.sessionManager.Client()
	if client == nil {
		return nil
	}
	return client.Abort(ctx, protocol.AbortRequest{SessionID: childSessionID})
}

func (r *appCollabRuntime) ResolveQuestion(ctx context.Context, childSessionID, questionID string, answers map[string]string) error {
	if r.app.sessionManager == nil {
		return fmt.Errorf("session manager unavailable")
	}
	client := r.app.sessionManager.Client()
	if client == nil {
		return fmt.Errorf("sidecar not connected")
	}
	return client.ResolveQuestion(ctx, protocol.ResolveQuestionRequest{
		SessionID:  childSessionID,
		QuestionID: questionID,
		Answers:    answers,
	})
}

func (r *appCollabRuntime) ListModels(ctx context.Context) ([]collab.ModelOption, error) {
	if r.app.sessionManager == nil {
		return nil, nil
	}
	client := r.app.sessionManager.Client()
	if client == nil {
		return nil, nil
	}
	resp, err := client.ListModels(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]collab.ModelOption, 0, len(resp.Models))
	for _, m := range resp.Models {
		out = append(out, collab.ModelOption{
			ID:             m.ID,
			Name:           m.Name,
			Provider:       m.Provider,
			ThinkingLevels: m.ThinkingLevels,
			ContextWindow:  m.ContextWindow,
		})
	}
	return out, nil
}

func (a *App) trackCollabChildRun(childSessionID string) {
	if childSessionID == "" {
		return
	}
	a.orchMu.Lock()
	if a.collabChildText == nil {
		a.collabChildText = map[string]string{}
	}
	a.collabChildText[childSessionID] = ""
	a.orchMu.Unlock()
}

func (a *App) handleCollabSessionEvent(e protocol.Event) {
	if e.Replay || e.SessionID == "" {
		return
	}
	a.orchMu.Lock()
	cur, tracked := a.collabChildText[e.SessionID]
	coord := a.collabCoord
	if !tracked || coord == nil {
		a.orchMu.Unlock()
		return
	}
	switch e.Type {
	case protocol.EventMessageDelta:
		if e.Text != "" {
			a.collabChildText[e.SessionID] = cur + e.Text
		}
		a.orchMu.Unlock()
	case protocol.EventQuestionRequest:
		a.orchMu.Unlock()
		go func(sid, qid string, qs []protocol.Question) {
			_ = coord.ReportBlocker(context.Background(), sid, qid, qs)
		}(e.SessionID, e.QuestionID, e.Questions)
	case protocol.EventSessionEnd:
		text := cur
		delete(a.collabChildText, e.SessionID)
		a.orchMu.Unlock()
		status := collab.StatusFailed
		switch e.Outcome {
		case "succeeded", "completed":
			status = collab.StatusCompleted
		case "cancelled", "aborted", "stopped":
			status = collab.StatusStopped
		case "interrupted":
			status = collab.StatusInterrupted
		}
		go func(sid string, st collab.Status, res, errMsg string) {
			_ = coord.CompleteChild(context.Background(), sid, st, res, errMsg)
		}(e.SessionID, status, text, e.Error)
	default:
		a.orchMu.Unlock()
	}
}

// appQueueDispatcher connects Go's Deferred Queue to active chat sessions.
type appQueueDispatcher struct {
	app *App
}

func (d *appQueueDispatcher) Dispatch(ctx context.Context, sessionID string, item queue.QueuedMessage) (string, error) {
	if d.app.sessionManager != nil {
		return d.app.sessionManager.DispatchQueued(ctx, sessionID, item)
	}
	if d.app.chat == nil || d.app.chat.SessionID() != sessionID {
		return "", queue.ErrRunNotActive
	}
	client := d.app.sharedClient()
	if client == nil {
		return "", fmt.Errorf("sidecar not connected")
	}
	runID := fmt.Sprintf("q-%d", time.Now().UnixNano())
	err := client.Prompt(ctx, protocol.PromptRequest{
		SessionID:       sessionID,
		RunID:           runID,
		Text:            item.Text,
		Quote:           item.Quote,
		Images:          item.Images,
		Presentation:    item.Presentation,
		RolePurpose:     item.RolePurpose,
		PlanningContext: item.PlanningContext,
		VaultContext:    item.VaultContext,
		SkillMentions:   item.SkillMentions,
	})
	if err != nil {
		return "", err
	}
	return runID, nil
}

func (d *appQueueDispatcher) Steer(ctx context.Context, sessionID, runID string, item queue.QueuedMessage) error {
	var client chat.Client
	if d.app.sessionManager != nil {
		client = d.app.sessionManager.Client()
	} else if d.app.chat != nil && d.app.chat.SessionID() == sessionID {
		client = d.app.sharedClient()
	}
	if client == nil {
		return queue.ErrRunNotActive
	}
	steerer, ok := client.(interface {
		SteerSession(context.Context, protocol.SteerSessionRequest) (protocol.SteerSessionResponse, error)
	})
	if !ok {
		return queue.ErrRunNotActive
	}
	resp, err := steerer.SteerSession(ctx, protocol.SteerSessionRequest{
		SessionID:    sessionID,
		RunID:        runID,
		Text:         item.Text,
		Quote:        item.Quote,
		Images:       item.Images,
		Presentation: item.Presentation,
	})
	if err != nil {
		return err
	}
	if !resp.Accepted {
		return queue.ErrRunNotActive
	}
	return nil
}

func (d *appQueueDispatcher) Abort(ctx context.Context, sessionID, runID string) error {
	if d.app.sessionManager != nil {
		err := d.app.sessionManager.AbortRunForInterrupt(ctx, sessionID, runID)
		if err == nil || errors.Is(err, queue.ErrRunNotActive) {
			return err
		}
		return err
	}
	if d.app.chat == nil || d.app.chat.SessionID() != sessionID {
		return queue.ErrRunNotActive
	}
	client := d.app.sharedClient()
	if client == nil {
		return queue.ErrRunNotActive
	}
	return client.Abort(ctx, protocol.AbortRequest{
		SessionID: sessionID,
		RunID:     runID,
	})
}

func (a *App) collabDelegationInfos(parentID string) ([]protocol.DelegationInfo, error) {
	if parentID == "" {
		return nil, nil
	}
	_, _ = a.collabHost()
	if a.collabStore == nil {
		return nil, nil
	}
	items, err := a.collabStore.ListByParent(context.Background(), parentID, "")
	if err != nil {
		return nil, err
	}
	out := make([]protocol.DelegationInfo, 0, len(items))
	for _, d := range items {
		out = append(out, protocol.DelegationInfo{
			ID:             d.ID,
			ParentID:       d.ParentSessionID,
			SessionID:      d.ChildSessionID,
			Title:          d.Title,
			Role:           d.Role,
			Model:          d.ModelID,
			Status:         string(d.Status),
			Task:           d.Task,
			ExpectedOutput: d.ExpectedOutput,
			StartedAt:      d.StartedAt,
			EndedAt:        d.EndedAt,
			Error:          d.Error,
			ResultPreview:  d.ResultPreview,
		})
	}
	return out, nil
}

func (a *App) stopCollabDelegation(id string) error {
	coord, _ := a.collabHost()
	if coord == nil || a.collabStore == nil {
		return fmt.Errorf("协作服务未就绪")
	}
	rec, err := a.collabStore.GetDelegation(context.Background(), id)
	if err != nil {
		return err
	}
	_, err = coord.Stop(context.Background(), rec.ParentSessionID, id)
	return err
}

func (a *App) readCollabFull(id string) (string, error) {
	_, _ = a.collabHost()
	if a.collabStore == nil {
		return "", fmt.Errorf("协作存储未就绪")
	}
	rec, err := a.collabStore.GetDelegation(context.Background(), id)
	if err != nil {
		return "", err
	}
	if rec.ResultText != "" {
		return rec.ResultText, nil
	}
	return rec.ResultPreview, nil
}

// renderSidebarCollabChildren renders Go-managed collaboration child sessions
// under their parent session row as a collapsible sidebar tree.
func (a *App) renderSidebarCollabChildren(c *ui.Context, parentSessionID string) {
	if parentSessionID == "" || len(a.collabChildren) == 0 {
		return
	}
	children := a.collabChildren[parentSessionID]
	if len(children) == 0 {
		return
	}
	if a.collabExpanded == nil {
		a.collabExpanded = map[string]bool{}
	}
	expanded := a.collabExpanded[parentSessionID]
	p := a.pal
	chev := icons.ChevronRight
	if expanded {
		chev = icons.ChevronDown
	}
	toggle := ui.ButtonBase(c.Key("collab-tree-toggle-"+parentSessionID)).
		FillWidth().Height(theme.ControlHeightSegmented).Padding(0, theme.Space2, 0, theme.Space5).
		Gap(theme.Space1).Radius(theme.RadiusInput).AlignItems(ui.Center).Justify(ui.Start).
		FocusRing(false).Label(fmt.Sprintf("协作子会话 %s (%d)", parentSessionID, len(children)))
	if toggle.Hovered() || toggle.FocusVisible() {
		toggle.Background(p.Hover)
	}
	toggle.Children(func() {
		ui.Icon(c, chev).Size(theme.IconXS, theme.IconXS).TextColor(p.Muted).Shrink(0)
		ui.Text(c, fmt.Sprintf("%d 个协作子会话", len(children))).
			FontSize(theme.FontCaption).TextColor(p.Muted).SingleLine().Ellipsis("…")
	})
	if toggle.Clicked() {
		a.collabExpanded[parentSessionID] = !expanded
		a.invalidate()
	}
	if !expanded {
		return
	}
	for _, child := range children {
		childCopy := child
		title := strings.TrimSpace(childCopy.Title)
		if title == "" {
			title = strings.TrimSpace(childCopy.Role)
		}
		if title == "" {
			title = childCopy.ID
		}
		dotColor := p.Muted
		switch childCopy.Status {
		case collab.StatusRunning, collab.StatusPending:
			dotColor = p.Accent
		case collab.StatusBlocked:
			dotColor = p.Warning
		case collab.StatusCompleted:
			dotColor = p.Success
		case collab.StatusFailed, collab.StatusInterrupted:
			dotColor = p.Danger
		}
		row := ui.ButtonBase(c.Key("collab-child-"+childCopy.ID)).
			FillWidth().Height(theme.ControlHeightRow).Padding(0, theme.Space2, 0, theme.Space6).
			Gap(theme.Space2).Radius(theme.RadiusInput).AlignItems(ui.Center).Justify(ui.Start).
			FocusRing(false).Label("子会话 " + title).Tooltip(childCopy.Task)
		if row.Hovered() || row.FocusVisible() {
			row.Background(p.Hover)
		}
		row.Children(func() {
			ui.Box(c).Size(theme.PulseDotSize, theme.PulseDotSize).Radius(theme.RadiusPill).Shrink(0).Background(dotColor)
			ui.Text(c, title).FontSize(theme.FontCaption).TextColor(p.Text).
				Grow(1).Shrink(1).MinWidth(0).SingleLine().Ellipsis("…")
			if childCopy.Role != "" {
				components.Badge(c, components.BadgeOptions{
					Text:    childCopy.Role,
					Variant: components.BadgeNeutral,
					Pill:    true,
				})
			}
		})
		if row.Clicked() && childCopy.ChildSessionID != "" && a.sessionManager != nil {
			root := childCopy.ProjectRoot
			if root == "" {
				root = a.projectRoot
			}
			target := a.sessionManager.Open(root, childCopy.ChildSessionID, a.chat)
			a.showManagedSession(a.chat, target)
		}
	}
}

func (a *App) skillMentionsFor(query string) []business.MentionOption {
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]business.MentionOption, 0, len(a.agentSkills))
	for _, sk := range a.agentSkills {
		if !skillEnabled(sk) {
			continue
		}
		slug := skillIDForUI(sk)
		if q != "" && !strings.Contains(strings.ToLower(sk.Name+" "+slug+" "+sk.Description), q) {
			continue
		}
		label := "/" + slug
		if sk.Description != "" {
			label += " · " + sk.Description
		}
		out = append(out, business.MentionOption{Token: slug, Label: label})
		if len(out) >= 10 {
			break
		}
	}
	return out
}

func (a *App) mcpMentionsFor(query string) []business.MentionOption {
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]business.MentionOption, 0, len(a.mcpConfig))
	for _, sc := range a.mcpConfig {
		if sc.Disabled {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(sc.Name+" "+sc.Description), q) {
			continue
		}
		label := "#" + sc.Name
		if sc.Description != "" {
			label += " · " + sc.Description
		}
		out = append(out, business.MentionOption{Token: sc.Name, Label: label})
		if len(out) >= 10 {
			break
		}
	}
	return out
}

func (a *App) openSkillBySlug(slug string) {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return
	}
	a.settingsOpen = false
	a.nav = "agent"
	for _, sk := range a.agentSkills {
		if skillIDForUI(sk) == slug || strings.EqualFold(sk.Name, slug) {
			a.openSkill(sk)
			return
		}
	}
	a.invalidate()
}
