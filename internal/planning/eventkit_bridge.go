package planning

import "context"

// EventKitAuthStatus maps macOS EKAuthorizationStatus values.
type EventKitAuthStatus string

const (
	EventKitAuthNotDetermined EventKitAuthStatus = "not_determined"
	EventKitAuthRestricted    EventKitAuthStatus = "restricted"
	EventKitAuthDenied        EventKitAuthStatus = "denied"
	EventKitAuthFullAccess    EventKitAuthStatus = "full_access"
	EventKitAuthWriteOnly     EventKitAuthStatus = "write_only"
	EventKitAuthUnsupported   EventKitAuthStatus = "unsupported"
)

type EventKitTarget struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Color    string `json:"color,omitempty"`
	Writable bool   `json:"writable"`
	Source   string `json:"source,omitempty"`
}

type EventKitItem struct {
	ExternalID  string `json:"externalId"`
	TargetID    string `json:"targetId"`
	Kind        string `json:"kind"` // "calendar" | "reminder"
	Title       string `json:"title"`
	Notes       string `json:"notes,omitempty"`
	StartAt     int64  `json:"startAt,omitempty"`
	EndAt       *int64 `json:"endAt,omitempty"`
	AllDay      bool   `json:"allDay,omitempty"`
	DueAt       *int64 `json:"dueAt,omitempty"`
	Completed   bool   `json:"completed,omitempty"`
	Priority    string `json:"priority,omitempty"`
	ETag        string `json:"etag,omitempty"`
	UpdatedAtMS int64  `json:"updatedAtMs,omitempty"`
}

// EventKitClient abstracts macOS EventKit so SyncCoordinator is fully testable
// without live macOS privacy permissions.
type EventKitClient interface {
	Supported() bool
	AuthorizationStatus(kind string) EventKitAuthStatus
	RequestAccess(ctx context.Context, kind string) (EventKitAuthStatus, error)
	ListTargets(ctx context.Context, kind string, writableOnly bool) ([]EventKitTarget, error)
	ListItems(ctx context.Context, kind, targetID string, fromMS, toMS int64) ([]EventKitItem, error)
	UpsertItem(ctx context.Context, item EventKitItem) (EventKitItem, error)
	RemoveItem(ctx context.Context, kind, targetID, externalID string) error
	SubscribeChanges(onChange func()) func()
}
