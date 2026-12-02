package planning

import (
	"bytes"
	"encoding/json"
	"errors"
)

var (
	ErrNotFound  = errors.New("planning item not found")
	ErrConflict  = errors.New("planning item was modified concurrently")
	ErrForbidden = errors.New("planning operation forbidden")
	ErrInvalid   = errors.New("invalid planning input")
	ErrVersion   = errors.New("unsupported planning database version")
)

const (
	TodoStatusOpen       = "open"
	TodoStatusInProgress = "in_progress"
	TodoStatusCompleted  = "completed"

	PriorityLow    = "low"
	PriorityMedium = "medium"
	PriorityHigh   = "high"

	TargetTodo          = "todo"
	TargetCalendarEvent = "calendar_event"

	ReminderStatusPending      = "pending"
	ReminderStatusDelivered    = "delivered"
	ReminderStatusAcknowledged = "acknowledged"

	ReminderOriginManual    = "manual"
	ReminderOriginTodoDueAt = "todo_due_at"

	GroupKindPlanning = "planning"
	GroupKindCalendar = "calendar"

	SyncKindCalendar = "calendar"
	SyncKindReminder = "reminder"

	SyncDirectionBidirectional = "bidirectional"
	SyncDirectionPushOnly      = "push_only"

	ConflictKeepSable  = "keep_sable"
	ConflictKeepSystem = "keep_system"
)

// Patch represents a tri-state JSON field: omitted (Set=false), explicit null
// (Set=true, Value=nil), or explicit value (Set=true, Value!=nil).
type Patch[T any] struct {
	Set   bool
	Value *T
}

func (p *Patch[T]) UnmarshalJSON(data []byte) error {
	p.Set = true
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		p.Value = nil
		return nil
	}
	var v T
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	p.Value = &v
	return nil
}

func PatchValue[T any](v T) Patch[T] { return Patch[T]{Set: true, Value: &v} }
func PatchNull[T any]() Patch[T]     { return Patch[T]{Set: true, Value: nil} }

type Group struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"` // "planning" | "calendar"
	Name      string `json:"name"`
	Color     string `json:"color"`
	SortOrder int    `json:"sortOrder"`
	CreatedAt int64  `json:"createdAt"`
	UpdatedAt int64  `json:"updatedAt"`
}

type Tag struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Color     string `json:"color"`
	CreatedAt int64  `json:"createdAt"`
	UpdatedAt int64  `json:"updatedAt"`
}

type NativeOrigin struct {
	ConnectionID string `json:"connectionId"`
	Kind         string `json:"kind"` // "calendar" | "reminder"
	TargetID     string `json:"targetId"`
	TargetName   string `json:"targetName"`
	Writable     bool   `json:"writable"`
}

type SessionLink struct {
	TodoID         string `json:"todoId"`
	SessionID      string `json:"sessionId"`
	FirstTouchedAt int64  `json:"firstTouchedAt"`
	LastTouchedAt  int64  `json:"lastTouchedAt"`
}

type Reminder struct {
	ID             string `json:"id"`
	TargetType     string `json:"targetType"`
	TargetID       string `json:"targetId"`
	TriggerAt      int64  `json:"triggerAt"`
	SnoozedUntil   *int64 `json:"snoozedUntil,omitempty"`
	Status         string `json:"status"`
	Origin         string `json:"origin"`
	AcknowledgedAt *int64 `json:"acknowledgedAt,omitempty"`
	LastNotifiedAt *int64 `json:"lastNotifiedAt,omitempty"`
	CreatedAt      int64  `json:"createdAt"`
	UpdatedAt      int64  `json:"updatedAt"`
}

type Todo struct {
	ID                 string        `json:"id"`
	Title              string        `json:"title"`
	Notes              string        `json:"notes"`
	Status             string        `json:"status"`
	Priority           string        `json:"priority"`
	DueAt              *int64        `json:"dueAt,omitempty"`
	GroupID            *string       `json:"groupId,omitempty"`
	WorkspaceID        string        `json:"workspaceId,omitempty"`
	NativeConnectionID *string       `json:"nativeConnectionId,omitempty"`
	NativeOrigin       *NativeOrigin `json:"nativeOrigin,omitempty"`
	Tags               []Tag         `json:"tags,omitempty"`
	Reminders          []Reminder    `json:"reminders,omitempty"`
	SessionLinks       []SessionLink `json:"sessionLinks,omitempty"`
	CreatedAt          int64         `json:"createdAt"`
	UpdatedAt          int64         `json:"updatedAt"`
	CompletedAt        *int64        `json:"completedAt,omitempty"`
}

type CalendarEvent struct {
	ID                 string        `json:"id"`
	Title              string        `json:"title"`
	Notes              string        `json:"notes"`
	StartAt            int64         `json:"startAt"`
	EndAt              *int64        `json:"endAt,omitempty"`
	AllDay             bool          `json:"allDay"`
	CalendarGroupID    *string       `json:"calendarGroupId,omitempty"`
	WorkspaceID        string        `json:"workspaceId,omitempty"`
	TodoID             *string       `json:"todoId,omitempty"`
	NativeConnectionID *string       `json:"nativeConnectionId,omitempty"`
	NativeOrigin       *NativeOrigin `json:"nativeOrigin,omitempty"`
	Tags               []Tag         `json:"tags,omitempty"`
	Reminders          []Reminder    `json:"reminders,omitempty"`
	CreatedAt          int64         `json:"createdAt"`
	UpdatedAt          int64         `json:"updatedAt"`
}

// Filters & Mutation Inputs

type TodoFilter struct {
	Status           string `json:"status,omitempty"` // "" | "all" | "open" | "completed"
	Priority         string `json:"priority,omitempty"`
	GroupID          string `json:"groupId,omitempty"`
	TagID            string `json:"tagId,omitempty"`
	WorkspaceID      string `json:"workspaceId,omitempty"`
	DueBefore        *int64 `json:"dueBefore,omitempty"`
	DueAfter         *int64 `json:"dueAfter,omitempty"`
	Query            string `json:"query,omitempty"`
	IncludeCompleted bool   `json:"includeCompleted,omitempty"`
	Limit            int    `json:"limit,omitempty"`
}

type CreateTodoInput struct {
	Title              string   `json:"title"`
	Notes              string   `json:"notes,omitempty"`
	Priority           string   `json:"priority,omitempty"`
	DueAt              *int64   `json:"dueAt,omitempty"`
	GroupID            *string  `json:"groupId,omitempty"`
	WorkspaceID        string   `json:"workspaceId,omitempty"`
	TagIDs             []string `json:"tagIds,omitempty"`
	NativeConnectionID *string  `json:"nativeConnectionId,omitempty"`
}

type UpdateTodoInput struct {
	ID                string          `json:"id"`
	ExpectedUpdatedAt *int64          `json:"expectedUpdatedAt,omitempty"`
	Title             Patch[string]   `json:"title"`
	Notes             Patch[string]   `json:"notes"`
	Status            Patch[string]   `json:"status"`
	Priority          Patch[string]   `json:"priority"`
	DueAt             Patch[int64]    `json:"dueAt"`
	GroupID           Patch[string]   `json:"groupId"`
	WorkspaceID       Patch[string]   `json:"workspaceId"`
	TagIDs            Patch[[]string] `json:"tagIds"`
}

type CalendarEventFilter struct {
	From            *int64 `json:"from,omitempty"`
	To              *int64 `json:"to,omitempty"`
	CalendarGroupID string `json:"calendarGroupId,omitempty"`
	TagID           string `json:"tagId,omitempty"`
	WorkspaceID     string `json:"workspaceId,omitempty"`
	TodoID          string `json:"todoId,omitempty"`
	Query           string `json:"query,omitempty"`
	Limit           int    `json:"limit,omitempty"`
}

type CreateCalendarEventInput struct {
	Title              string   `json:"title"`
	Notes              string   `json:"notes,omitempty"`
	StartAt            int64    `json:"startAt"`
	EndAt              *int64   `json:"endAt,omitempty"`
	AllDay             bool     `json:"allDay,omitempty"`
	CalendarGroupID    *string  `json:"calendarGroupId,omitempty"`
	WorkspaceID        string   `json:"workspaceId,omitempty"`
	TodoID             *string  `json:"todoId,omitempty"`
	TagIDs             []string `json:"tagIds,omitempty"`
	NativeConnectionID *string  `json:"nativeConnectionId,omitempty"`
}

type UpdateCalendarEventInput struct {
	ID                string          `json:"id"`
	ExpectedUpdatedAt *int64          `json:"expectedUpdatedAt,omitempty"`
	Title             Patch[string]   `json:"title"`
	Notes             Patch[string]   `json:"notes"`
	StartAt           Patch[int64]    `json:"startAt"`
	EndAt             Patch[int64]    `json:"endAt"`
	AllDay            Patch[bool]     `json:"allDay"`
	CalendarGroupID   Patch[string]   `json:"calendarGroupId"`
	WorkspaceID       Patch[string]   `json:"workspaceId"`
	TodoID            Patch[string]   `json:"todoId"`
	TagIDs            Patch[[]string] `json:"tagIds"`
}

type CreateGroupInput struct {
	Kind      string `json:"kind"` // "planning" | "calendar"
	Name      string `json:"name"`
	Color     string `json:"color,omitempty"`
	SortOrder int    `json:"sortOrder,omitempty"`
}

type UpdateGroupInput struct {
	ID        string        `json:"id"`
	Kind      string        `json:"kind"` // "planning" | "calendar"
	Name      Patch[string] `json:"name"`
	Color     Patch[string] `json:"color"`
	SortOrder Patch[int]    `json:"sortOrder"`
}

type CreateTagInput struct {
	Name  string `json:"name"`
	Color string `json:"color,omitempty"`
}

type UpdateTagInput struct {
	ID    string        `json:"id"`
	Name  Patch[string] `json:"name"`
	Color Patch[string] `json:"color"`
}

type CreateReminderInput struct {
	TargetType string `json:"targetType"`
	TargetID   string `json:"targetId"`
	TriggerAt  int64  `json:"triggerAt"`
	Origin     string `json:"origin,omitempty"`
}

type UpdateReminderInput struct {
	ID        string       `json:"id"`
	TriggerAt Patch[int64] `json:"triggerAt"`
}

// EventKit Sync Models (Phase 4)

type SyncProfile struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"` // "calendar" | "reminder"
	Enabled    bool   `json:"enabled"`
	TargetID   string `json:"targetId"`
	TargetName string `json:"targetName"`
	Direction  string `json:"direction"`
	CreatedAt  int64  `json:"createdAt"`
	UpdatedAt  int64  `json:"updatedAt"`
}

type NativeConnection struct {
	ID           string `json:"id"`
	Kind         string `json:"kind"` // "calendar" | "reminder"
	TargetID     string `json:"targetId"`
	TargetName   string `json:"targetName"`
	Color        string `json:"color"`
	Writable     bool   `json:"writable"`
	Enabled      bool   `json:"enabled"`
	LastSyncedAt int64  `json:"lastSyncedAt"`
	CreatedAt    int64  `json:"createdAt"`
	UpdatedAt    int64  `json:"updatedAt"`
}

type SyncConflict struct {
	ID             string `json:"id"`
	SourceKind     string `json:"sourceKind"` // "profile" | "connection"
	SourceID       string `json:"sourceId"`
	LocalType      string `json:"localType"`
	LocalID        string `json:"localId"`
	ExternalID     string `json:"externalId"`
	LocalSnapshot  string `json:"localSnapshot"`
	RemoteSnapshot string `json:"remoteSnapshot"`
	DetectedAt     int64  `json:"detectedAt"`
	ResolvedAt     *int64 `json:"resolvedAt,omitempty"`
	Resolution     string `json:"resolution,omitempty"`
}
