package planning

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"sable/internal/pi"
	"sable/internal/protocol"
)

// NativeHost exposes the 25 planning_* actions to the Sidecar over NativeBridge v2.
type NativeHost struct {
	svc *Service
}

func NewNativeHost(svc *Service) *NativeHost {
	return &NativeHost{svc: svc}
}

func isReadOnlyAction(action string) bool {
	switch action {
	case "list_todos", "get_todo",
		"list_calendar_events", "get_calendar_event",
		"list_groups", "list_tags",
		"list_active_reminders":
		return true
	}
	return false
}

func isDeleteAction(action string) bool {
	switch action {
	case "delete_todo", "delete_calendar_event", "delete_group", "delete_tag", "delete_reminder":
		return true
	}
	return false
}

func isUnattended(scope pi.NativeScope) bool {
	return scope.TriggeredBy == "automation" || scope.TriggeredBy == "delegation"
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

// Handle implements pi.NativeHandler for capability "planning".
func (h *NativeHost) Handle(ctx context.Context, scope pi.NativeScope, call protocol.NativeCall) (any, error) {
	if h == nil || h.svc == nil {
		return nil, errors.New("planning service unavailable")
	}
	if call.Capability != "planning" {
		return nil, fmt.Errorf("%w: unsupported capability %q", ErrForbidden, call.Capability)
	}
	action := strings.TrimSpace(call.Action)
	if scope.ReadOnly && !isReadOnlyAction(action) {
		return nil, fmt.Errorf("%w: plan mode forbids planning.%s", ErrForbidden, action)
	}
	if isUnattended(scope) && isDeleteAction(action) {
		return nil, fmt.Errorf("%w: unattended run cannot execute planning.%s", ErrForbidden, action)
	}

	switch action {
	// --- Todo (6) ---
	case "list_todos":
		f, err := decodeArgs[TodoFilter](call.Args)
		if err != nil {
			return nil, err
		}
		todos, err := h.svc.ListTodos(ctx, f)
		if err != nil {
			return nil, err
		}
		return map[string]any{"todos": todos}, nil

	case "get_todo":
		in, err := decodeArgs[struct{ ID string `json:"id"` }](call.Args)
		if err != nil {
			return nil, err
		}
		td, err := h.svc.GetTodo(ctx, in.ID)
		if err != nil {
			return nil, err
		}
		return map[string]any{"todo": td}, nil

	case "create_todo":
		in, err := decodeArgs[CreateTodoInput](call.Args)
		if err != nil {
			return nil, err
		}
		in.NativeConnectionID = nil // Agent cannot forge external native origin
		td, err := h.svc.CreateTodo(ctx, in)
		if err != nil {
			return nil, err
		}
		_ = h.svc.TouchTodoSession(ctx, td.ID, scope.SessionID)
		h.svc.emitAgentOp(scope.SessionID, "todo", "created", td.ID, td.Title)
		return map[string]any{"todo": td}, nil

	case "update_todo":
		in, err := decodeArgs[UpdateTodoInput](call.Args)
		if err != nil {
			return nil, err
		}
		if err := h.guardExternalTodo(ctx, scope, in.ID); err != nil {
			return nil, err
		}
		td, err := h.svc.UpdateTodo(ctx, in)
		if err != nil {
			return nil, err
		}
		_ = h.svc.TouchTodoSession(ctx, td.ID, scope.SessionID)
		h.svc.emitAgentOp(scope.SessionID, "todo", "updated", td.ID, td.Title)
		return map[string]any{"todo": td}, nil

	case "complete_todo":
		in, err := decodeArgs[struct {
			ID                string `json:"id"`
			Completed         *bool  `json:"completed,omitempty"`
			ExpectedUpdatedAt *int64 `json:"expectedUpdatedAt,omitempty"`
		}](call.Args)
		if err != nil {
			return nil, err
		}
		if err := h.guardExternalTodo(ctx, scope, in.ID); err != nil {
			return nil, err
		}
		completed := true
		if in.Completed != nil {
			completed = *in.Completed
		}
		td, err := h.svc.CompleteTodo(ctx, in.ID, completed, in.ExpectedUpdatedAt)
		if err != nil {
			return nil, err
		}
		_ = h.svc.TouchTodoSession(ctx, td.ID, scope.SessionID)
		h.svc.emitAgentOp(scope.SessionID, "todo", "completed", td.ID, td.Title)
		return map[string]any{"todo": td}, nil

	case "delete_todo":
		in, err := decodeArgs[struct{ ID string `json:"id"` }](call.Args)
		if err != nil {
			return nil, err
		}
		if err := h.guardExternalTodo(ctx, scope, in.ID); err != nil {
			return nil, err
		}
		if err := h.svc.DeleteTodo(ctx, in.ID); err != nil {
			return nil, err
		}
		h.svc.emitAgentOp(scope.SessionID, "todo", "deleted", in.ID, "")
		return map[string]any{"deleted": true, "id": in.ID}, nil

	// --- Calendar (5) ---
	case "list_calendar_events":
		f, err := decodeArgs[CalendarEventFilter](call.Args)
		if err != nil {
			return nil, err
		}
		evs, err := h.svc.ListCalendarEvents(ctx, f)
		if err != nil {
			return nil, err
		}
		return map[string]any{"events": evs}, nil

	case "get_calendar_event":
		in, err := decodeArgs[struct{ ID string `json:"id"` }](call.Args)
		if err != nil {
			return nil, err
		}
		ev, err := h.svc.GetCalendarEvent(ctx, in.ID)
		if err != nil {
			return nil, err
		}
		return map[string]any{"event": ev}, nil

	case "create_calendar_event":
		in, err := decodeArgs[CreateCalendarEventInput](call.Args)
		if err != nil {
			return nil, err
		}
		in.NativeConnectionID = nil
		ev, err := h.svc.CreateCalendarEvent(ctx, in)
		if err != nil {
			return nil, err
		}
		h.svc.emitAgentOp(scope.SessionID, "calendar_event", "created", ev.ID, ev.Title)
		return map[string]any{"event": ev}, nil

	case "update_calendar_event":
		in, err := decodeArgs[UpdateCalendarEventInput](call.Args)
		if err != nil {
			return nil, err
		}
		if err := h.guardExternalEvent(ctx, scope, in.ID); err != nil {
			return nil, err
		}
		ev, err := h.svc.UpdateCalendarEvent(ctx, in)
		if err != nil {
			return nil, err
		}
		h.svc.emitAgentOp(scope.SessionID, "calendar_event", "updated", ev.ID, ev.Title)
		return map[string]any{"event": ev}, nil

	case "delete_calendar_event":
		in, err := decodeArgs[struct{ ID string `json:"id"` }](call.Args)
		if err != nil {
			return nil, err
		}
		if err := h.guardExternalEvent(ctx, scope, in.ID); err != nil {
			return nil, err
		}
		if err := h.svc.DeleteCalendarEvent(ctx, in.ID); err != nil {
			return nil, err
		}
		h.svc.emitAgentOp(scope.SessionID, "calendar_event", "deleted", in.ID, "")
		return map[string]any{"deleted": true, "id": in.ID}, nil

	// --- Group (4) ---
	case "list_groups":
		in, err := decodeArgs[struct{ Kind string `json:"kind,omitempty"` }](call.Args)
		if err != nil {
			return nil, err
		}
		groups, err := h.svc.ListGroups(ctx, in.Kind)
		if err != nil {
			return nil, err
		}
		return map[string]any{"groups": groups}, nil

	case "create_group":
		in, err := decodeArgs[CreateGroupInput](call.Args)
		if err != nil {
			return nil, err
		}
		g, err := h.svc.CreateGroup(ctx, in)
		if err != nil {
			return nil, err
		}
		h.svc.emitAgentOp(scope.SessionID, "group", "created", g.ID, g.Name)
		return map[string]any{"group": g}, nil

	case "update_group":
		in, err := decodeArgs[UpdateGroupInput](call.Args)
		if err != nil {
			return nil, err
		}
		g, err := h.svc.UpdateGroup(ctx, in)
		if err != nil {
			return nil, err
		}
		h.svc.emitAgentOp(scope.SessionID, "group", "updated", g.ID, g.Name)
		return map[string]any{"group": g}, nil

	case "delete_group":
		in, err := decodeArgs[struct {
			ID   string `json:"id"`
			Kind string `json:"kind,omitempty"`
		}](call.Args)
		if err != nil {
			return nil, err
		}
		if err := h.svc.DeleteGroup(ctx, in.Kind, in.ID); err != nil {
			return nil, err
		}
		h.svc.emitAgentOp(scope.SessionID, "group", "deleted", in.ID, "")
		return map[string]any{"deleted": true, "id": in.ID}, nil

	// --- Tag (4) ---
	case "list_tags":
		tags, err := h.svc.ListTags(ctx)
		if err != nil {
			return nil, err
		}
		return map[string]any{"tags": tags}, nil

	case "create_tag":
		in, err := decodeArgs[CreateTagInput](call.Args)
		if err != nil {
			return nil, err
		}
		t, err := h.svc.CreateTag(ctx, in)
		if err != nil {
			return nil, err
		}
		h.svc.emitAgentOp(scope.SessionID, "tag", "created", t.ID, t.Name)
		return map[string]any{"tag": t}, nil

	case "update_tag":
		in, err := decodeArgs[UpdateTagInput](call.Args)
		if err != nil {
			return nil, err
		}
		t, err := h.svc.UpdateTag(ctx, in)
		if err != nil {
			return nil, err
		}
		h.svc.emitAgentOp(scope.SessionID, "tag", "updated", t.ID, t.Name)
		return map[string]any{"tag": t}, nil

	case "delete_tag":
		in, err := decodeArgs[struct{ ID string `json:"id"` }](call.Args)
		if err != nil {
			return nil, err
		}
		if err := h.svc.DeleteTag(ctx, in.ID); err != nil {
			return nil, err
		}
		h.svc.emitAgentOp(scope.SessionID, "tag", "deleted", in.ID, "")
		return map[string]any{"deleted": true, "id": in.ID}, nil

	// --- Reminder (6) ---
	case "list_active_reminders":
		rems, err := h.svc.ListActiveReminders(ctx)
		if err != nil {
			return nil, err
		}
		return map[string]any{"reminders": rems}, nil

	case "create_reminder":
		in, err := decodeArgs[CreateReminderInput](call.Args)
		if err != nil {
			return nil, err
		}
		r, err := h.svc.CreateReminder(ctx, in)
		if err != nil {
			return nil, err
		}
		h.svc.emitAgentOp(scope.SessionID, "reminder", "created", r.ID, "")
		return map[string]any{"reminder": r}, nil

	case "update_reminder":
		in, err := decodeArgs[UpdateReminderInput](call.Args)
		if err != nil {
			return nil, err
		}
		r, err := h.svc.UpdateReminder(ctx, in)
		if err != nil {
			return nil, err
		}
		h.svc.emitAgentOp(scope.SessionID, "reminder", "updated", r.ID, "")
		return map[string]any{"reminder": r}, nil

	case "acknowledge_reminder":
		in, err := decodeArgs[struct{ ID string `json:"id"` }](call.Args)
		if err != nil {
			return nil, err
		}
		r, err := h.svc.AcknowledgeReminder(ctx, in.ID)
		if err != nil {
			return nil, err
		}
		h.svc.emitAgentOp(scope.SessionID, "reminder", "acknowledged", r.ID, "")
		return map[string]any{"reminder": r}, nil

	case "snooze_reminder":
		in, err := decodeArgs[struct {
			ID      string `json:"id"`
			Minutes int    `json:"minutes"`
		}](call.Args)
		if err != nil {
			return nil, err
		}
		r, err := h.svc.SnoozeReminder(ctx, in.ID, in.Minutes)
		if err != nil {
			return nil, err
		}
		h.svc.emitAgentOp(scope.SessionID, "reminder", "snoozed", r.ID, "")
		return map[string]any{"reminder": r}, nil

	case "delete_reminder":
		in, err := decodeArgs[struct{ ID string `json:"id"` }](call.Args)
		if err != nil {
			return nil, err
		}
		if err := h.svc.DeleteReminder(ctx, in.ID); err != nil {
			return nil, err
		}
		h.svc.emitAgentOp(scope.SessionID, "reminder", "deleted", in.ID, "")
		return map[string]any{"deleted": true, "id": in.ID}, nil

	default:
		return nil, fmt.Errorf("%w: unknown planning action %q", ErrInvalid, action)
	}
}

func (h *NativeHost) guardExternalTodo(ctx context.Context, scope pi.NativeScope, id string) error {
	td, err := h.svc.GetTodo(ctx, id)
	if err != nil {
		return err
	}
	if td.NativeOrigin == nil {
		return nil
	}
	if isUnattended(scope) {
		return fmt.Errorf("%w: unattended run cannot modify externally synced todo %q", ErrForbidden, id)
	}
	if !td.NativeOrigin.Writable {
		return fmt.Errorf("%w: external reminder %q is read-only", ErrForbidden, td.NativeOrigin.TargetName)
	}
	return nil
}

func (h *NativeHost) guardExternalEvent(ctx context.Context, scope pi.NativeScope, id string) error {
	ev, err := h.svc.GetCalendarEvent(ctx, id)
	if err != nil {
		return err
	}
	if ev.NativeOrigin == nil {
		return nil
	}
	if isUnattended(scope) {
		return fmt.Errorf("%w: unattended run cannot modify externally synced event %q", ErrForbidden, id)
	}
	if !ev.NativeOrigin.Writable {
		return fmt.Errorf("%w: external calendar %q is read-only", ErrForbidden, ev.NativeOrigin.TargetName)
	}
	return nil
}
