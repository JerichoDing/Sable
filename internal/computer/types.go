// Package computer implements the Go domain layer for Computer Use:
// Cua Driver managed execution, in-process CGo Apple Vision OCR, live preview
// state machine (ScreenCaptureKit + Cua snapshot fallback), dual-identity
// permissions, self-targeting guard, and fail-closed emergency stop.
package computer

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
)

// NativeSupported reports whether the host OS supports Cua Driver computer use.
const NativeSupported = runtime.GOOS == "darwin" || runtime.GOOS == "windows" || runtime.GOOS == "linux"

const (
	// CoordinateSpaceScreenshotTopLeft is the canonical pixel coordinate space
	// returned by ReadText (origin at screenshot top-left, 1:1 with screenshot pixels).
	CoordinateSpaceScreenshotTopLeft = "screenshot_pixels_top_left"

	DefaultReadTextTimeoutMS = 3000
	MaxReadTextTimeoutMS     = 10000
	MaxReadTextLines         = 200
	MinOCRConfidence         = 0.5
	MinWaitForTextConfidence = 0.8
	MaxWaitForTextRunes      = 200
	MaxOCRImageBytes         = 16 * 1024 * 1024 // 16 MiB
)

var (
	// ErrSelfTarget is returned when an operation attempts to target Sable's own
	// process (PID or bundle ID). MyGo UI self-operation is strictly forbidden.
	ErrSelfTarget = errors.New("targeting Sable's own process or bundle is forbidden")

	// ErrEmergencyStopped is returned while the service is stopping or revoked
	// after an emergency stop until explicitly reset by the native UI.
	ErrEmergencyStopped = errors.New("computer use is halted by emergency stop; reset required")

	// ErrSessionNotAuthorized is returned when a session has not been authorized
	// for computer use or is running in read-only mode.
	ErrSessionNotAuthorized = errors.New("computer use is not authorized for this session")

	// ErrVisionUnavailable indicates Apple Vision OCR is unsupported, unavailable,
	// or tripped its per-session circuit breaker.
	ErrVisionUnavailable = errors.New("apple vision OCR unavailable; fall back to cua-driver screenshot")
)

// NormalizedRect is a 0..1 rectangle relative to the top-left of the image.
type NormalizedRect struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// OCRTextLine represents a recognized text line in screenshot_pixels_top_left coordinates.
type OCRTextLine struct {
	Text       string  `json:"text"`
	Confidence float64 `json:"confidence"`
	X          int     `json:"x"`
	Y          int     `json:"y"`
	Width      int     `json:"width"`
	Height     int     `json:"height"`
	CenterX    int     `json:"centerX"`
	CenterY    int     `json:"centerY"`
}

// ReadTextRequest matches Plan 06 ComputerReadTextRequest.
type ReadTextRequest struct {
	PID         int             `json:"pid"`
	WindowID    uint64          `json:"windowId"`
	Session     string          `json:"session"`
	Region      *NormalizedRect `json:"region,omitempty"`
	WaitForText string          `json:"waitForText,omitempty"`
	TimeoutMS   int             `json:"timeoutMs,omitempty"`
}

// ReadTextResult matches Plan 06 ComputerReadTextResult.
type ReadTextResult struct {
	CaptureID       string        `json:"captureId"`
	Width           int           `json:"width"`
	Height          int           `json:"height"`
	CoordinateSpace string        `json:"coordinateSpace"`
	Matched         *bool         `json:"matched,omitempty"`
	Lines           []OCRTextLine `json:"lines"`
}

// PreviewRequest matches Plan 06 ComputerPreviewRequest (extended with update/retry/stop).
type PreviewRequest struct {
	Action   string `json:"action"`           // "show" | "update" | "finish" | "retry" | "stop"
	Target   string `json:"target,omitempty"` // "window" | "desktop"
	Label    string `json:"label,omitempty"`
	PID      int    `json:"pid,omitempty"`
	WindowID uint64 `json:"windowId,omitempty"`
}

// PreviewState enumerates the live preview state machine states.
type PreviewState string

const (
	PreviewStateIdle      PreviewState = "idle"
	PreviewStateActive    PreviewState = "active"
	PreviewStateFinished  PreviewState = "finished"
	PreviewStateError     PreviewState = "error"
	PreviewStateDismissed PreviewState = "dismissed"
)

// PreviewSource identifies the active capture channel for live preview.
type PreviewSource string

const (
	PreviewSourceNone     PreviewSource = ""
	PreviewSourceSCStream PreviewSource = "scstream"
	PreviewSourceSnapshot PreviewSource = "snapshot"
)

// PreviewStatus is the JSON-safe metadata returned to tools and UI.
// It deliberately never contains raw or base64 image bytes.
type PreviewStatus struct {
	SessionID   string        `json:"sessionId,omitempty"`
	State       PreviewState  `json:"state"`
	Source      PreviewSource `json:"source,omitempty"`
	Target      string        `json:"target,omitempty"`
	Label       string        `json:"label,omitempty"`
	PID         int           `json:"pid,omitempty"`
	WindowID    uint64        `json:"windowId,omitempty"`
	ErrorCode   string        `json:"errorCode,omitempty"`
	Error       string        `json:"error,omitempty"`
	Visible     bool          `json:"visible"`
	FrameCount  uint64        `json:"frameCount,omitempty"`
	Width       int           `json:"width,omitempty"`
	Height      int           `json:"height,omitempty"`
	UpdatedAtMS int64         `json:"updatedAtMs,omitempty"`
}

// CuaCallRequest is the NativeBridge payload for managed `cua-driver call` proxying.
type CuaCallRequest struct {
	Tool    string         `json:"tool"`
	Args    map[string]any `json:"args,omitempty"`
	Session string         `json:"session,omitempty"`
}

// CuaCallResult is the structured result returned by Driver.Call and `cua_call`.
type CuaCallResult struct {
	Tool           string         `json:"tool"`
	Data           map[string]any `json:"data,omitempty"`
	RawText        string         `json:"rawText,omitempty"`
	CaptureID      string         `json:"captureId,omitempty"`
	LandedOnTarget *bool          `json:"landedOnTarget,omitempty"`
	DegradedReason string         `json:"degradedReason,omitempty"`
}

// InstallStatus describes the Cua Driver binary installation state.
type InstallStatus string

const (
	InstallStatusInstalled      InstallStatus = "installed"
	InstallStatusNotInstalled   InstallStatus = "not_installed"
	InstallStatusNeedsAttention InstallStatus = "needs_attention"
	InstallStatusUnsupported    InstallStatus = "unsupported"
)

// DriverInstallation reports discovery and version check results for cua-driver.
type DriverInstallation struct {
	Status     InstallStatus `json:"status"`
	BinaryPath string        `json:"binaryPath,omitempty"`
	BundlePath string        `json:"bundlePath,omitempty"`
	Source     string        `json:"source,omitempty"` // "env" | "config" | "default" | "path"
	Version    string        `json:"version,omitempty"`
	Error      string        `json:"error,omitempty"`
}

// DriverUpdateInfo reports GitHub Releases update status from `cua-driver check-update --json`.
type DriverUpdateInfo struct {
	CurrentVersion  string `json:"currentVersion,omitempty"`
	LatestVersion   string `json:"latestVersion,omitempty"`
	UpdateAvailable bool   `json:"updateAvailable"`
	ReleaseNotesURL string `json:"releaseNotesUrl,omitempty"`
	InstallCommand  string `json:"installCommand,omitempty"`
	CheckedAt       string `json:"checkedAt,omitempty"`
	CacheHit        bool   `json:"cacheHit,omitempty"`
	Source          string `json:"source,omitempty"`
	Error           string `json:"error,omitempty"`
}

// PermissionState is a tri-state permission indicator.
type PermissionState string

const (
	PermGranted PermissionState = "granted"
	PermDenied  PermissionState = "denied"
	PermUnknown PermissionState = "unknown"
)

// SablePermissions reflects Sable's own TCC identity.
// Sable ONLY requires Screen Recording (for live preview); it NEVER requires Accessibility.
type SablePermissions struct {
	Supported       bool            `json:"supported"`
	ScreenRecording PermissionState `json:"screenRecording"`
	BundlePath      string          `json:"bundlePath,omitempty"`
	BundleID        string          `json:"bundleId,omitempty"`
	Reason          string          `json:"reason,omitempty"`
}

// DriverPermissions reflects CuaDriver.app's TCC identity queried via `cua-driver permissions status --json`.
type DriverPermissions struct {
	Installed           bool            `json:"installed"`
	BundlePath          string          `json:"bundlePath,omitempty"`
	BundleID            string          `json:"bundleId,omitempty"`
	Attribution         string          `json:"attribution,omitempty"`
	Accessibility       PermissionState `json:"accessibility"`
	ScreenRecording     PermissionState `json:"screenRecording"`
	DirectCaptureStatus string          `json:"directCaptureStatus,omitempty"`
	DirectCaptureError  string          `json:"directCaptureError,omitempty"`
	Error               string          `json:"error,omitempty"`
}

// DualPermissions reports both Sable app permissions and CuaDriver.app permissions separately.
type DualPermissions struct {
	Platform string            `json:"platform"`
	Sable    SablePermissions  `json:"sable"`
	Driver   DriverPermissions `json:"driver"`
}

// StopState tracks the emergency stop latch.
type StopState string

const (
	StopStateReady    StopState = "ready"
	StopStateStopping StopState = "stopping"
	StopStateRevoked  StopState = "revoked"
)

// ServiceStatus summarizes the runtime state of the Computer Use host service.
type ServiceStatus struct {
	Supported         bool               `json:"supported"`
	VisionSupported   bool               `json:"visionSupported"`
	SCStreamSupported bool               `json:"scStreamSupported"`
	Authorized        bool               `json:"authorized"`
	OwnerSessionID    string             `json:"ownerSessionId,omitempty"`
	InFlightCount     int                `json:"inFlightCount"`
	StopState         StopState          `json:"stopState"`
	Stopping          bool               `json:"stopping"`
	Revoked           bool               `json:"revoked"`
	StopShortcutReady bool               `json:"stopShortcutReady"`
	Error             string             `json:"error,omitempty"`
	Driver            DriverInstallation `json:"driver"`
	Preview           PreviewStatus      `json:"preview"`
}

// SelfIdentity holds the current Sable process identity used to block self-targeting.
type SelfIdentity struct {
	PID       int
	BundleIDs []string
}

var defaultSableBundleIDs = []string{
	"com.sable.app",
	"com.sable.app.dev",
	"com.sable.app.test",
	"dev.sable.app",
	"ai.sable.app",
	"com.mygo.sable",
	"com.mygo.sable.test",
}

// DefaultSelfIdentity constructs the active Sable process identity.
func DefaultSelfIdentity() SelfIdentity {
	ids := make([]string, 0, len(defaultSableBundleIDs)+1)
	seen := map[string]bool{}
	add := func(id string) {
		id = strings.ToLower(strings.TrimSpace(id))
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		ids = append(ids, id)
	}
	if nativeID, _ := currentAppBundleInfo(); nativeID != "" {
		add(nativeID)
	}
	for _, id := range defaultSableBundleIDs {
		add(id)
	}
	return SelfIdentity{
		PID:       os.Getpid(),
		BundleIDs: ids,
	}
}

// IsSelfPID reports whether pid matches Sable's own process ID.
func (id SelfIdentity) IsSelfPID(pid int) bool {
	return pid > 0 && id.PID > 0 && pid == id.PID
}

// IsSelfBundleID reports whether bundleID matches Sable's own bundle ID.
func (id SelfIdentity) IsSelfBundleID(bundleID string) bool {
	norm := strings.ToLower(strings.TrimSpace(bundleID))
	if norm == "" {
		return false
	}
	for _, selfID := range id.BundleIDs {
		if norm == strings.ToLower(strings.TrimSpace(selfID)) {
			return true
		}
	}
	return false
}

// ValidateTargetNotSelf returns an error wrapping ErrSelfTarget if pid or bundleID targets Sable.
func (id SelfIdentity) ValidateTargetNotSelf(pid int, bundleID string) error {
	if id.IsSelfPID(pid) {
		return &DriverError{
			Code:    ErrCodeInvalidArgs,
			Message: fmt.Sprintf("refusing to target Sable's own PID (%d): %v", pid, ErrSelfTarget),
			Err:     ErrSelfTarget,
		}
	}
	if id.IsSelfBundleID(bundleID) {
		return &DriverError{
			Code:    ErrCodeInvalidArgs,
			Message: fmt.Sprintf("refusing to target Sable's own bundle ID (%s): %v", bundleID, ErrSelfTarget),
			Err:     ErrSelfTarget,
		}
	}
	return nil
}

// ValidateCuaArgsNotSelf recursively inspects Cua Driver call arguments (including
// nested run_steps arrays) and blocks any attempt to target Sable's own PID or bundle ID.
func (id SelfIdentity) ValidateCuaArgsNotSelf(tool string, args map[string]any) error {
	if len(args) == 0 {
		return nil
	}
	return id.inspectArgsMap(tool, args, 0)
}

func (id SelfIdentity) inspectArgsMap(tool string, m map[string]any, depth int) error {
	if depth > 8 || m == nil {
		return nil
	}
	for _, key := range []string{"pid", "target_pid", "owner_pid", "process_id"} {
		if v, ok := m[key]; ok {
			if pid, ok := parseIntValue(v); ok {
				if err := id.ValidateTargetNotSelf(pid, ""); err != nil {
					return err
				}
			}
		}
	}
	for _, key := range []string{"bundle_id", "bundleId", "app_bundle_id", "target_bundle_id", "app_id", "app"} {
		if v, ok := m[key]; ok {
			if s, ok := v.(string); ok {
				if err := id.ValidateTargetNotSelf(0, s); err != nil {
					return err
				}
			}
		}
	}
	// Check nested maps/slices (e.g. run_steps: [{tool, args}, ...]).
	for _, key := range []string{"steps", "actions", "args", "params", "target"} {
		v, ok := m[key]
		if !ok || v == nil {
			continue
		}
		switch typed := v.(type) {
		case map[string]any:
			if err := id.inspectArgsMap(tool, typed, depth+1); err != nil {
				return err
			}
		case []any:
			for _, item := range typed {
				if sub, ok := item.(map[string]any); ok {
					if err := id.inspectArgsMap(tool, sub, depth+1); err != nil {
						return err
					}
				}
			}
		case []map[string]any:
			for _, sub := range typed {
				if err := id.inspectArgsMap(tool, sub, depth+1); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func parseIntValue(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case int32:
		return int(n), true
	case uint64:
		return int(n), true
	case float64:
		if float64(int(n)) == n {
			return int(n), true
		}
	case string:
		if i, err := strconv.Atoi(strings.TrimSpace(n)); err == nil {
			return i, true
		}
	}
	return 0, false
}
