package automation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"sable/internal/pi"
	"sable/internal/protocol"
)

// WorkspaceInfo describes an available workspace for list_workspaces.
type WorkspaceInfo struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Root      string `json:"root"`
	IsDefault bool   `json:"isDefault,omitempty"`
}

// HostOptions configures Automation NativeHost.
type HostOptions struct {
	ListWorkspaces func(ctx context.Context) ([]WorkspaceInfo, error)
	ManagedBaseDir string
	Now            func() time.Time
	TaskIDForScope func(ctx context.Context, scope pi.NativeScope) (string, error)
}

// NativeHost exposes the 7 automation_* actions over NativeBridge v2.
type NativeHost struct {
	store          *Store
	scheduler      *Scheduler
	listWorkspaces func(ctx context.Context) ([]WorkspaceInfo, error)
	managedBaseDir string
	now            func() time.Time
	taskIDForScope func(ctx context.Context, scope pi.NativeScope) (string, error)
}

// NewNativeHost constructs a NativeHost for capability "automation".
func NewNativeHost(store *Store, scheduler *Scheduler, opts HostOptions) *NativeHost {
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	baseDir := opts.ManagedBaseDir
	if baseDir == "" && scheduler != nil {
		baseDir = scheduler.managedBaseDir
	}
	return &NativeHost{
		store:          store,
		scheduler:      scheduler,
		listWorkspaces: opts.ListWorkspaces,
		managedBaseDir: baseDir,
		now:            now,
		taskIDForScope: opts.TaskIDForScope,
	}
}

func isReadOnlyAction(action string) bool {
	switch action {
	case "list_workspaces", "list_automations", "get_automation":
		return true
	default:
		return false
	}
}

func decodeArgs[T any](raw any) (T, error) {
	var v T
	if raw == nil {
		return v, nil
	}
	var data []byte
	switch r := raw.(type) {
	case json.RawMessage:
		if len(r) == 0 {
			return v, nil
		}
		data = r
	case []byte:
		if len(r) == 0 {
			return v, nil
		}
		data = r
	default:
		var err error
		data, err = json.Marshal(raw)
		if err != nil {
			return v, fmt.Errorf("%w: %v", ErrInvalid, err)
		}
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return v, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	return v, nil
}

// GrantRequest captures optional capability requests from Agent tool calls.
type GrantRequest struct {
	AllowProjectWrite bool     `json:"allowProjectWrite,omitempty"`
	Roots             []string `json:"roots,omitempty"`
	Tools             []string `json:"tools,omitempty"`
	Shell             bool     `json:"shell,omitempty"`
	MCPTools          []string `json:"mcpTools,omitempty"`
	BrowserSites      []string `json:"browserSites,omitempty"`
	CalendarTargets   []string `json:"calendarTargets,omitempty"`
}

func isWriteTool(tool string) bool {
	switch strings.ToLower(strings.TrimSpace(tool)) {
	case "write", "edit", "patch", "bash", "shell", "delete", "move", "create":
		return true
	default:
		return false
	}
}

func buildBaselineGrant(taskID, projectRoot, notesDir string) *protocol.AutomationGrant {
	roots := []string{}
	if projectRoot != "" {
		roots = append(roots, filepath.Clean(projectRoot))
	}
	if notesDir != "" && !slices.Contains(roots, filepath.Clean(notesDir)) {
		roots = append(roots, filepath.Clean(notesDir))
	}
	return &protocol.AutomationGrant{
		TaskID: taskID,
		Roots:  roots,
	}
}

func buildRequestedGrant(taskID, projectRoot, notesDir string, req *GrantRequest) (*protocol.AutomationGrant, []string) {
	base := buildBaselineGrant(taskID, projectRoot, notesDir)
	if req == nil {
		return base, nil
	}
	g := *base
	g.Roots = slices.Clone(base.Roots)
	var escalated []string

	if req.AllowProjectWrite {
		for _, wt := range []string{"write", "edit"} {
			if !slices.Contains(g.Tools, wt) {
				g.Tools = append(g.Tools, wt)
			}
		}
		escalated = append(escalated, "project_write")
	}
	for _, t := range req.Tools {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		if !slices.Contains(g.Tools, t) {
			g.Tools = append(g.Tools, t)
		}
		if isWriteTool(t) && !slices.Contains(escalated, "project_write") {
			escalated = append(escalated, "project_write")
		}
	}
	if req.Shell {
		g.Shell = true
		escalated = append(escalated, "shell")
	}
	for _, m := range req.MCPTools {
		m = strings.TrimSpace(m)
		if m != "" && !slices.Contains(g.MCPTools, m) {
			g.MCPTools = append(g.MCPTools, m)
		}
	}
	if len(g.MCPTools) > 0 {
		escalated = append(escalated, "mcp")
	}
	for _, site := range req.BrowserSites {
		site = strings.TrimSpace(site)
		if site != "" && !slices.Contains(g.BrowserSites, site) {
			g.BrowserSites = append(g.BrowserSites, site)
		}
	}
	if len(g.BrowserSites) > 0 {
		escalated = append(escalated, "browser")
	}
	for _, cal := range req.CalendarTargets {
		cal = strings.TrimSpace(cal)
		if cal != "" && !slices.Contains(g.CalendarTargets, cal) {
			g.CalendarTargets = append(g.CalendarTargets, cal)
		}
	}
	if len(g.CalendarTargets) > 0 {
		escalated = append(escalated, "calendar")
	}
	for _, r := range req.Roots {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		cleaned := filepath.Clean(r)
		if !slices.Contains(g.Roots, cleaned) {
			g.Roots = append(g.Roots, cleaned)
			if !slices.Contains(escalated, "extra_roots") {
				escalated = append(escalated, "extra_roots")
			}
		}
	}
	return &g, escalated
}

func detectEscalationOverExisting(existing *protocol.AutomationGrant, requested *protocol.AutomationGrant, notesDir string) []string {
	if requested == nil {
		return nil
	}
	var old protocol.AutomationGrant
	if existing != nil {
		old = *existing
	}
	var escalated []string
	if requested.Shell && !old.Shell {
		escalated = append(escalated, "shell")
	}
	for _, t := range requested.Tools {
		if !slices.Contains(old.Tools, t) && isWriteTool(t) {
			if !slices.Contains(escalated, "project_write") {
				escalated = append(escalated, "project_write")
			}
		}
	}
	for _, m := range requested.MCPTools {
		if !slices.Contains(old.MCPTools, m) {
			if !slices.Contains(escalated, "mcp") {
				escalated = append(escalated, "mcp")
			}
		}
	}
	for _, s := range requested.BrowserSites {
		if !slices.Contains(old.BrowserSites, s) {
			if !slices.Contains(escalated, "browser") {
				escalated = append(escalated, "browser")
			}
		}
	}
	for _, c := range requested.CalendarTargets {
		if !slices.Contains(old.CalendarTargets, c) {
			if !slices.Contains(escalated, "calendar") {
				escalated = append(escalated, "calendar")
			}
		}
	}
	allowedRoots := slices.Clone(old.Roots)
	if notesDir != "" {
		allowedRoots = append(allowedRoots, filepath.Clean(notesDir))
	}
	for _, r := range requested.Roots {
		if !slices.Contains(allowedRoots, filepath.Clean(r)) {
			if !slices.Contains(escalated, "extra_roots") {
				escalated = append(escalated, "extra_roots")
			}
		}
	}
	return escalated
}

func (h *NativeHost) resolveCurrentTaskID(ctx context.Context, scope pi.NativeScope, runID string) (string, error) {
	if h.taskIDForScope != nil {
		if id, err := h.taskIDForScope(ctx, scope); err == nil && id != "" {
			return id, nil
		}
	}
	if h.scheduler != nil {
		if id := h.scheduler.ActiveTaskIDForRunOrSession(runID, scope.SessionID); id != "" {
			return id, nil
		}
	}
	return h.store.FindTaskIDByRunOrSession(ctx, runID, scope.SessionID)
}

// Handle implements pi.NativeHandler for capability "automation" exposing 7 actions:
// list_workspaces, list_automations, get_automation, create_automation,
// update_automation, delete_automation, run_automation_now.
func (h *NativeHost) Handle(ctx context.Context, scope pi.NativeScope, call protocol.NativeCall) (any, error) {
	if h == nil || h.store == nil {
		return nil, errors.New("automation store unavailable")
	}
	if call.Capability != "automation" {
		return nil, fmt.Errorf("%w: unsupported capability %q", ErrForbidden, call.Capability)
	}
	action := strings.TrimSpace(call.Action)
	if scope.ReadOnly && !isReadOnlyAction(action) {
		return nil, fmt.Errorf("%w: plan mode forbids automation.%s", ErrForbidden, action)
	}

	switch action {
	case "list_workspaces":
		return h.handleListWorkspaces(ctx, scope)
	case "list_automations":
		return h.handleListAutomations(ctx, call.Args)
	case "get_automation":
		return h.handleGetAutomation(ctx, scope, call.RunID, call.Args)
	case "create_automation":
		return h.handleCreateAutomation(ctx, scope, call.Args)
	case "update_automation":
		return h.handleUpdateAutomation(ctx, scope, call.RunID, call.Args)
	case "delete_automation":
		return h.handleDeleteAutomation(ctx, scope, call.Args)
	case "run_automation_now":
		return h.handleRunAutomationNow(ctx, scope, call.RunID, call.Args)
	default:
		return nil, fmt.Errorf("%w: unknown automation action %q", ErrInvalid, action)
	}
}

func (h *NativeHost) handleListWorkspaces(ctx context.Context, scope pi.NativeScope) (any, error) {
	if h.listWorkspaces != nil {
		ws, err := h.listWorkspaces(ctx)
		if err != nil {
			return nil, err
		}
		return map[string]any{"workspaces": ws}, nil
	}
	ws := []WorkspaceInfo{}
	if scope.ProjectRoot != "" {
		ws = append(ws, WorkspaceInfo{
			ID:        scope.ProjectRoot,
			Name:      filepath.Base(scope.ProjectRoot),
			Root:      scope.ProjectRoot,
			IsDefault: true,
		})
	}
	return map[string]any{"workspaces": ws}, nil
}

func (h *NativeHost) handleListAutomations(ctx context.Context, rawArgs any) (any, error) {
	f, err := decodeArgs[ListFilter](rawArgs)
	if err != nil {
		return nil, err
	}
	tasks, err := h.store.List(ctx, f)
	if err != nil {
		return nil, err
	}
	return map[string]any{"automations": tasks}, nil
}

func (h *NativeHost) handleGetAutomation(ctx context.Context, scope pi.NativeScope, runID string, rawArgs any) (any, error) {
	in, err := decodeArgs[struct {
		ID        string `json:"id,omitempty"`
		RunsLimit int    `json:"runsLimit,omitempty"`
	}](rawArgs)
	if err != nil {
		return nil, err
	}
	id := strings.TrimSpace(in.ID)
	if id == "" && scope.TriggeredBy == "automation" {
		id, err = h.resolveCurrentTaskID(ctx, scope, runID)
		if err != nil {
			return nil, err
		}
	}
	if id == "" {
		return nil, fmt.Errorf("%w: id is required", ErrInvalid)
	}
	task, err := h.store.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	limit := in.RunsLimit
	if limit <= 0 {
		limit = 10
	}
	runs, err := h.store.ListRuns(ctx, id, limit)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"automation": task,
		"runs":       runs,
	}, nil
}

func (h *NativeHost) handleCreateAutomation(ctx context.Context, scope pi.NativeScope, rawArgs any) (any, error) {
	// HARD-FORBID recursive creation inside automation runs.
	if scope.TriggeredBy == "automation" {
		return nil, ErrRecursiveAutomation
	}
	if scope.TriggeredBy == "delegation" {
		return nil, fmt.Errorf("%w: delegation sessions cannot create automations", ErrForbidden)
	}

	in, err := decodeArgs[struct {
		Name                string        `json:"name"`
		Prompt              string        `json:"prompt"`
		ProjectRoot         string        `json:"projectRoot,omitempty"`
		OwnerKind           OwnerKind     `json:"ownerKind,omitempty"`
		OwnerID             string        `json:"ownerId,omitempty"`
		TeamID              string        `json:"teamId,omitempty"`
		Model               string        `json:"model,omitempty"`
		Sched               Schedule      `json:"sched"`
		Minutes             int           `json:"minutes,omitempty"`
		At                  string        `json:"at,omitempty"`
		DayOfWeek           int           `json:"dayOfWeek,omitempty"`
		DayOfMonth          int           `json:"dayOfMonth,omitempty"`
		ActiveStart         string        `json:"activeStart,omitempty"`
		ActiveEnd           string        `json:"activeEnd,omitempty"`
		Weekdays            []int         `json:"weekdays,omitempty"`
		TimeZone            string        `json:"timeZone,omitempty"`
		SessionMode         SessionMode   `json:"sessionMode,omitempty"`
		ResultAttentionMode AttentionMode `json:"resultAttentionMode,omitempty"`
		MaxRuns             int           `json:"maxRuns,omitempty"`
		Enabled             *bool         `json:"enabled,omitempty"`
		SourceSessionID     *string       `json:"sourceSessionId,omitempty"`
		Grant               *GrantRequest `json:"grant,omitempty"`
		// Flat convenience escalation flags matching LLM tool schemas:
		AllowProjectWrite bool     `json:"allowProjectWrite,omitempty"`
		Shell             bool     `json:"shell,omitempty"`
		MCPTools          []string `json:"mcpTools,omitempty"`
	}](rawArgs)
	if err != nil {
		return nil, err
	}

	projectRoot := strings.TrimSpace(in.ProjectRoot)
	if projectRoot == "" {
		projectRoot = scope.ProjectRoot
	}
	ownerKind := in.OwnerKind
	ownerID := strings.TrimSpace(in.OwnerID)
	teamID := strings.TrimSpace(in.TeamID)
	if ownerKind == "" {
		if scope.Scope != nil {
			ownerKind = OwnerBot
			ownerID = scope.Scope.BotID
			teamID = scope.Scope.TeamID
		} else {
			ownerKind = OwnerWorkspace
			if ownerID == "" {
				ownerID = projectRoot
			}
		}
	}

	taskID := newID("auto")
	sourceSessionID := scope.SessionID
	if in.SourceSessionID != nil {
		sourceSessionID = strings.TrimSpace(*in.SourceSessionID)
	}

	t := Task{
		ID:                  taskID,
		OwnerKind:           ownerKind,
		OwnerID:             ownerID,
		TeamID:              teamID,
		Name:                strings.TrimSpace(in.Name),
		Prompt:              strings.TrimSpace(in.Prompt),
		ProjectRoot:         projectRoot,
		Model:               strings.TrimSpace(in.Model),
		Sched:               in.Sched,
		Minutes:             in.Minutes,
		At:                  strings.TrimSpace(in.At),
		DayOfWeek:           in.DayOfWeek,
		DayOfMonth:          in.DayOfMonth,
		ActiveStart:         strings.TrimSpace(in.ActiveStart),
		ActiveEnd:           strings.TrimSpace(in.ActiveEnd),
		Weekdays:            in.Weekdays,
		TimeZone:            strings.TrimSpace(in.TimeZone),
		SessionMode:         in.SessionMode,
		SourceSessionID:     sourceSessionID,
		ResultAttentionMode: in.ResultAttentionMode,
		MaxRuns:             in.MaxRuns,
	}
	t.NormalizeDefaults()

	baseDir := h.managedBaseDir
	if baseDir == "" {
		baseDir, _ = DefaultManagedBaseDir()
	}
	notesDir, _ := ManagedTaskDir(baseDir, t)

	grantReq := mergeFlatGrantRequest(in.Grant, in.AllowProjectWrite, in.Shell, in.MCPTools)
	baselineGrant := buildBaselineGrant(taskID, projectRoot, notesDir)
	requestedGrant, escalated := buildRequestedGrant(taskID, projectRoot, notesDir, grantReq)

	if len(escalated) > 0 {
		// Privilege escalation gated as pending_grant requiring explicit user confirmation.
		t.Grant = baselineGrant
		t.PendingGrant = requestedGrant
		t.GrantStatus = GrantPending
		t.Enabled = false
		t.NeedsAttention = true
		t.AttentionReason = fmt.Sprintf("等待用户确认授权：%s", strings.Join(escalated, ", "))
	} else {
		t.Grant = baselineGrant
		t.GrantStatus = GrantApproved
		if in.Enabled != nil {
			t.Enabled = *in.Enabled
		} else {
			t.Enabled = true
		}
	}

	saved, err := h.store.Upsert(ctx, t, h.now())
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"automation":            saved,
		"status":                string(saved.GrantStatus),
		"requiresConfirmation":  saved.GrantStatus == GrantPending,
		"escalatedCapabilities": escalated,
	}, nil
}

func (h *NativeHost) handleUpdateAutomation(ctx context.Context, scope pi.NativeScope, runID string, rawArgs any) (any, error) {
	if scope.TriggeredBy == "delegation" {
		return nil, fmt.Errorf("%w: delegation sessions cannot update automations", ErrForbidden)
	}

	in, err := decodeArgs[struct {
		ID                  string         `json:"id,omitempty"`
		Name                *string        `json:"name,omitempty"`
		Prompt              *string        `json:"prompt,omitempty"`
		ProjectRoot         *string        `json:"projectRoot,omitempty"`
		Model               *string        `json:"model,omitempty"`
		Sched               *Schedule      `json:"sched,omitempty"`
		Minutes             *int           `json:"minutes,omitempty"`
		At                  *string        `json:"at,omitempty"`
		DayOfWeek           *int           `json:"dayOfWeek,omitempty"`
		DayOfMonth          *int           `json:"dayOfMonth,omitempty"`
		ActiveStart         *string        `json:"activeStart,omitempty"`
		ActiveEnd           *string        `json:"activeEnd,omitempty"`
		Weekdays            *[]int         `json:"weekdays,omitempty"`
		TimeZone            *string        `json:"timeZone,omitempty"`
		SessionMode         *SessionMode   `json:"sessionMode,omitempty"`
		ResultAttentionMode *AttentionMode `json:"resultAttentionMode,omitempty"`
		MaxRuns             *int           `json:"maxRuns,omitempty"`
		Enabled             *bool          `json:"enabled,omitempty"`
		Grant               *GrantRequest  `json:"grant,omitempty"`
		AllowProjectWrite   bool           `json:"allowProjectWrite,omitempty"`
		Shell               bool           `json:"shell,omitempty"`
		MCPTools            []string       `json:"mcpTools,omitempty"`
	}](rawArgs)
	if err != nil {
		return nil, err
	}

	id := strings.TrimSpace(in.ID)
	if scope.TriggeredBy == "automation" {
		currentID, resolveErr := h.resolveCurrentTaskID(ctx, scope, runID)
		if resolveErr != nil {
			return nil, fmt.Errorf("%w: unable to identify current automation task", ErrForbidden)
		}
		if id == "" {
			id = currentID
		} else if id != currentID {
			return nil, fmt.Errorf("%w: automation runs may only self-update their own task", ErrForbidden)
		}
	}
	if id == "" {
		return nil, fmt.Errorf("%w: id is required", ErrInvalid)
	}

	old, err := h.store.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	t := old
	if in.Name != nil {
		t.Name = strings.TrimSpace(*in.Name)
	}
	if in.Prompt != nil {
		t.Prompt = strings.TrimSpace(*in.Prompt)
	}
	if in.ProjectRoot != nil {
		t.ProjectRoot = strings.TrimSpace(*in.ProjectRoot)
	}
	if in.Model != nil {
		t.Model = strings.TrimSpace(*in.Model)
	}
	if in.Sched != nil {
		t.Sched = *in.Sched
	}
	if in.Minutes != nil {
		t.Minutes = *in.Minutes
	}
	if in.At != nil {
		t.At = strings.TrimSpace(*in.At)
	}
	if in.DayOfWeek != nil {
		t.DayOfWeek = *in.DayOfWeek
	}
	if in.DayOfMonth != nil {
		t.DayOfMonth = *in.DayOfMonth
	}
	if in.ActiveStart != nil {
		t.ActiveStart = strings.TrimSpace(*in.ActiveStart)
	}
	if in.ActiveEnd != nil {
		t.ActiveEnd = strings.TrimSpace(*in.ActiveEnd)
	}
	if in.Weekdays != nil {
		t.Weekdays = slices.Clone(*in.Weekdays)
	}
	if in.TimeZone != nil {
		t.TimeZone = strings.TrimSpace(*in.TimeZone)
	}
	if in.SessionMode != nil {
		t.SessionMode = *in.SessionMode
	}
	if in.ResultAttentionMode != nil {
		t.ResultAttentionMode = *in.ResultAttentionMode
	}
	if in.MaxRuns != nil {
		t.MaxRuns = *in.MaxRuns
	}
	if in.Enabled != nil {
		t.Enabled = *in.Enabled
	}

	baseDir := h.managedBaseDir
	if baseDir == "" {
		baseDir, _ = DefaultManagedBaseDir()
	}
	notesDir, _ := ManagedTaskDir(baseDir, t)

	var escalated []string
	grantReq := mergeFlatGrantRequest(in.Grant, in.AllowProjectWrite, in.Shell, in.MCPTools)
	if grantReq != nil {
		requestedGrant, _ := buildRequestedGrant(t.ID, t.ProjectRoot, notesDir, grantReq)
		escalated = detectEscalationOverExisting(old.Grant, requestedGrant, notesDir)
		if len(escalated) > 0 {
			// Preserve existing approved grant; stage escalation as pending_grant.
			t.Grant = old.Grant
			t.PendingGrant = requestedGrant
			t.GrantStatus = GrantPending
			t.Enabled = false
			t.NeedsAttention = true
			t.AttentionReason = fmt.Sprintf("等待用户确认提权授权：%s", strings.Join(escalated, ", "))
		} else {
			t.Grant = requestedGrant
		}
	}

	saved, err := h.store.Upsert(ctx, t, h.now())
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"automation":            saved,
		"status":                string(saved.GrantStatus),
		"requiresConfirmation":  saved.GrantStatus == GrantPending,
		"escalatedCapabilities": escalated,
	}, nil
}

func (h *NativeHost) handleDeleteAutomation(ctx context.Context, scope pi.NativeScope, rawArgs any) (any, error) {
	if scope.TriggeredBy == "automation" || scope.TriggeredBy == "delegation" {
		return nil, fmt.Errorf("%w: unattended run cannot delete automations", ErrForbidden)
	}
	in, err := decodeArgs[struct {
		ID string `json:"id"`
	}](rawArgs)
	if err != nil {
		return nil, err
	}
	id := strings.TrimSpace(in.ID)
	if id == "" {
		return nil, fmt.Errorf("%w: id is required", ErrInvalid)
	}
	if err := h.store.Delete(ctx, id); err != nil {
		return nil, err
	}
	return map[string]any{"deleted": true, "id": id}, nil
}

func (h *NativeHost) handleRunAutomationNow(ctx context.Context, scope pi.NativeScope, runID string, rawArgs any) (any, error) {
	if h.scheduler == nil {
		return nil, errors.New("automation scheduler unavailable")
	}
	in, err := decodeArgs[struct {
		ID string `json:"id"`
	}](rawArgs)
	if err != nil {
		return nil, err
	}
	id := strings.TrimSpace(in.ID)
	if id == "" {
		return nil, fmt.Errorf("%w: id is required", ErrInvalid)
	}
	if scope.TriggeredBy == "automation" {
		if currentID, err := h.resolveCurrentTaskID(ctx, scope, runID); err == nil && currentID == id {
			return nil, fmt.Errorf("%w: automation run cannot recursively trigger itself", ErrForbidden)
		}
	}
	task, err := h.store.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if task.GrantStatus == GrantPending {
		return nil, ErrPendingGrant
	}
	rec, err := h.scheduler.TriggerNow(ctx, id)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"accepted": true,
		"taskId":   id,
		"runId":    rec.ID,
		"status":   rec.Status,
	}, nil
}

func mergeFlatGrantRequest(req *GrantRequest, allowWrite, shell bool, mcpTools []string) *GrantRequest {
	if req == nil && !allowWrite && !shell && len(mcpTools) == 0 {
		return nil
	}
	var out GrantRequest
	if req != nil {
		out = *req
		out.Roots = slices.Clone(req.Roots)
		out.Tools = slices.Clone(req.Tools)
		out.MCPTools = slices.Clone(req.MCPTools)
		out.BrowserSites = slices.Clone(req.BrowserSites)
		out.CalendarTargets = slices.Clone(req.CalendarTargets)
	}
	if allowWrite {
		out.AllowProjectWrite = true
	}
	if shell {
		out.Shell = true
	}
	if len(mcpTools) > 0 {
		out.MCPTools = append(out.MCPTools, mcpTools...)
	}
	return &out
}
