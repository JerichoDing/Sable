package computer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"path/filepath"
	"strings"
	"sync"

	"sable/internal/pi"
	"sable/internal/protocol"
)

// ServiceOptions configures a Computer Use host Service.
type ServiceOptions struct {
	Driver         *Driver
	Vision         *VisionService
	Preview        *PreviewManager
	OnChanged      func()
	OnControlStart func(context.Context) error
	OnPreviewFrame func(frame *image.RGBA, status PreviewStatus)
	OnPreviewState func(status PreviewStatus)
}

type inflightEntry struct {
	sessionID string
	runID     string
	cancel    context.CancelFunc
}

type sessionGrant struct {
	projectRoot string
}

// Service is the Go NativeHost for the "computer" capability.
// It coordinates Cua Driver managed execution, in-process Apple Vision OCR,
// live preview streaming, dual-identity permissions, and fail-closed emergency stop.
type Service struct {
	driver  *Driver
	vision  *VisionService
	preview *PreviewManager

	mu            sync.Mutex
	grants        map[string]sessionGrant
	ownerSession  string
	inflight      map[uint64]inflightEntry
	nextInflight  uint64
	stopState     StopState
	stopDone      chan struct{}
	stopErr       error
	shortcutReady bool
	closed        bool
	lastInstall   DriverInstallation
	installLoaded bool

	// OnChanged is called off the UI thread whenever state transitions occur.
	OnChanged func()
	// OnControlStart presents the persistent preview/stop HUD before active control begins.
	OnControlStart func(context.Context) error
}

// New creates a default Service with production macOS/cross-platform implementations.
func New() *Service {
	return NewService(ServiceOptions{})
}

// NewService creates a Service with customizable dependencies (for production or tests).
func NewService(opts ServiceOptions) *Service {
	driver := opts.Driver
	if driver == nil {
		driver = NewDriver(DriverOptions{})
	}
	vision := opts.Vision
	if vision == nil {
		vision = NewVisionService(VisionOptions{Driver: driver})
	}
	preview := opts.Preview
	if preview == nil {
		preview = NewPreviewManager(PreviewOptions{
			Driver:        driver,
			OnFrame:       opts.OnPreviewFrame,
			OnStateChange: opts.OnPreviewState,
		})
	}
	s := &Service{
		driver:         driver,
		vision:         vision,
		preview:        preview,
		grants:         map[string]sessionGrant{},
		inflight:       map[uint64]inflightEntry{},
		stopState:      StopStateReady,
		OnChanged:      opts.OnChanged,
		OnControlStart: opts.OnControlStart,
	}
	if opts.OnPreviewFrame != nil || opts.OnPreviewState != nil || opts.OnChanged != nil {
		s.bindPreviewCallbacks(opts.OnPreviewFrame, opts.OnPreviewState)
	}
	return s
}

func (s *Service) bindPreviewCallbacks(onFrame func(*image.RGBA, PreviewStatus), onState func(PreviewStatus)) {
	s.preview.SetCallbacks(onFrame, func(st PreviewStatus) {
		if onState != nil {
			onState(st)
		}
		s.changed()
	})
}

// Driver returns the underlying Cua Driver manager.
func (s *Service) Driver() *Driver { return s.driver }

// Vision returns the underlying Apple Vision OCR service.
func (s *Service) Vision() *VisionService { return s.vision }

// Preview returns the underlying Live Preview state machine.
func (s *Service) Preview() *PreviewManager { return s.preview }

func (s *Service) changed() {
	s.mu.Lock()
	cb := s.OnChanged
	s.mu.Unlock()
	if cb != nil {
		cb()
	}
}

// SetStopShortcutReady records whether the global emergency stop shortcut (⌘+Shift+Esc) is armed.
// Losing the global shortcut immediately triggers an emergency stop.
func (s *Service) SetStopShortcutReady(ready bool) {
	s.mu.Lock()
	s.shortcutReady = ready
	s.mu.Unlock()
	if !ready {
		s.EmergencyStop()
		return
	}
	s.changed()
}

// AuthorizeSession enables Computer Use for a live writable session (native-UI-only).
func (s *Service) AuthorizeSession(scope pi.NativeScope) error {
	if scope.ReadOnly || scope.SessionID == "" || scope.ProjectRoot == "" {
		return fmt.Errorf("a writable live conversation is required to authorize computer use")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return fmt.Errorf("computer service is closed")
	}
	if s.stopState != StopStateReady {
		return ErrEmergencyStopped
	}
	if !s.shortcutReady {
		return fmt.Errorf("computer use is unavailable until the global stop shortcut is ready")
	}
	s.grants[scope.SessionID] = sessionGrant{projectRoot: filepath.Clean(scope.ProjectRoot)}
	s.vision.ResetSessionCircuit(scope.SessionID)
	go s.changed()
	return nil
}

// RevokeSession removes Computer Use authorization for one session and stops its preview/calls.
func (s *Service) RevokeSession(ctx context.Context, sessionID string) {
	if sessionID == "" {
		return
	}
	var toCancel []context.CancelFunc
	s.mu.Lock()
	delete(s.grants, sessionID)
	if s.ownerSession == sessionID {
		s.ownerSession = ""
	}
	for id, entry := range s.inflight {
		if entry.sessionID == sessionID {
			toCancel = append(toCancel, entry.cancel)
			delete(s.inflight, id)
		}
	}
	s.mu.Unlock()

	for _, cancel := range toCancel {
		cancel()
	}
	s.preview.Stop(ctx, sessionID)
	_ = s.driver.RevokeSession(ctx, sessionID)
	s.changed()
}

// IsSessionAuthorized reports whether sessionID currently holds an active grant.
func (s *Service) IsSessionAuthorized(sessionID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.stopState != StopStateReady || !s.shortcutReady {
		return false
	}
	_, ok := s.grants[sessionID]
	return ok
}

// Stop aliases EmergencyStop for callers hooking the global stop shortcut.
func (s *Service) Stop() <-chan struct{} {
	return s.EmergencyStop()
}

// EmergencyStop immediately cancels all in-flight operations, revokes all session grants,
// stops all live previews, runs `cua-driver revoke --all`, and latches the service into
// fail-closed `stopping` -> `revoked` state until ResetEmergencyStop is called by UI.
func (s *Service) EmergencyStop() <-chan struct{} {
	var toCancel []context.CancelFunc
	s.mu.Lock()
	if s.stopState == StopStateStopping && s.stopDone != nil {
		done := s.stopDone
		s.mu.Unlock()
		return done
	}
	done := make(chan struct{})
	s.stopState = StopStateStopping
	s.stopDone = done
	s.stopErr = nil
	s.grants = map[string]sessionGrant{}
	s.ownerSession = ""
	for id, entry := range s.inflight {
		toCancel = append(toCancel, entry.cancel)
		delete(s.inflight, id)
	}
	s.mu.Unlock()

	// Cancel every in-flight operation immediately before any subprocess I/O.
	for _, cancel := range toCancel {
		cancel()
	}
	s.changed()

	go func() {
		defer close(done)
		bg := context.Background()
		s.preview.StopAll(bg)
		revokeErr := s.driver.RevokeAll(bg)

		s.mu.Lock()
		s.stopErr = revokeErr
		s.stopState = StopStateRevoked
		s.mu.Unlock()
		s.changed()
	}()

	return done
}

// ResetEmergencyStop clears the fail-closed `revoked` latch (native UI action only).
// It refuses to reset while an emergency stop is still in the `stopping` phase.
func (s *Service) ResetEmergencyStop() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return fmt.Errorf("computer service is closed")
	}
	if s.stopState == StopStateStopping {
		s.mu.Unlock()
		return fmt.Errorf("emergency stop is still in progress")
	}
	s.stopState = StopStateReady
	s.stopErr = nil
	s.stopDone = nil
	s.mu.Unlock()
	s.changed()
	return nil
}

// EndRun cancels any in-flight native calls associated with a finished session run.
func (s *Service) EndRun(sessionID, runID string) {
	var toCancel []context.CancelFunc
	s.mu.Lock()
	for id, entry := range s.inflight {
		if entry.sessionID == sessionID && (runID == "" || entry.runID == runID) {
			toCancel = append(toCancel, entry.cancel)
			delete(s.inflight, id)
		}
	}
	if runID == "" && s.ownerSession == sessionID {
		s.ownerSession = ""
	}
	s.mu.Unlock()
	for _, cancel := range toCancel {
		cancel()
	}
}

// Close shuts down the service, executing emergency stop revocation and closing preview.
func (s *Service) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	s.mu.Unlock()

	<-s.EmergencyStop()
	return s.preview.Close()
}

// Refresh probes driver installation and dual-identity permissions (used by Settings UI).
func (s *Service) Refresh(ctx context.Context) (DriverInstallation, DualPermissions) {
	inst := s.driver.DetectInstallation(ctx)
	perms := s.driver.DualPermissions(ctx)
	s.mu.Lock()
	s.lastInstall = inst
	s.installLoaded = true
	s.mu.Unlock()
	s.changed()
	return inst, perms
}

// Permissions queries both Sable app (Screen Recording only) and CuaDriver.app permissions.
func (s *Service) Permissions(ctx context.Context) DualPermissions {
	return s.driver.DualPermissions(ctx)
}

// CheckUpdate checks for newer cua-driver releases via GitHub Releases.
func (s *Service) CheckUpdate(ctx context.Context, noCache bool) (DriverUpdateInfo, error) {
	return s.driver.CheckUpdate(ctx, noCache)
}

// Status returns a snapshot of the service status for sessionID (or global if sessionID == "").
func (s *Service) Status(sessionID string) ServiceStatus {
	s.mu.Lock()
	_, granted := s.grants[sessionID]
	st := ServiceStatus{
		Supported:         NativeSupported,
		VisionSupported:   VisionSupported,
		SCStreamSupported: SCStreamSupported,
		Authorized:        granted && s.stopState == StopStateReady && s.shortcutReady && !s.closed,
		OwnerSessionID:    s.ownerSession,
		InFlightCount:     len(s.inflight),
		StopState:         s.stopState,
		Stopping:          s.stopState == StopStateStopping,
		Revoked:           s.stopState == StopStateRevoked,
		StopShortcutReady: s.shortcutReady,
		Driver:            s.lastInstall,
	}
	if s.stopErr != nil {
		st.Error = s.stopErr.Error()
	}
	s.mu.Unlock()
	st.Preview = s.preview.Status()
	return st
}

// Handle implements pi.NativeHandler for the "computer" capability.
func (s *Service) Handle(ctx context.Context, scope pi.NativeScope, call protocol.NativeCall) (any, error) {
	if call.Capability != "computer" {
		return nil, fmt.Errorf("unexpected native capability %q", call.Capability)
	}
	if call.SessionID != scope.SessionID || filepath.Clean(call.ProjectRoot) != filepath.Clean(scope.ProjectRoot) {
		return nil, fmt.Errorf("computer session scope mismatch")
	}

	action := strings.ToLower(strings.TrimSpace(call.Action))
	switch action {
	case "status":
		return s.Status(scope.SessionID), nil

	case "permissions":
		return s.Permissions(ctx), nil

	case "detect", "driver_status":
		inst := s.driver.DetectInstallation(ctx)
		s.mu.Lock()
		s.lastInstall = inst
		s.installLoaded = true
		s.mu.Unlock()
		return inst, nil

	case "emergency_stop", "stop":
		done := s.EmergencyStop()
		select {
		case <-done:
		case <-ctx.Done():
		}
		return s.Status(scope.SessionID), nil

	case "cua_call":
		if err := s.requireAuthorized(scope); err != nil {
			return nil, err
		}
		req, err := decodeStrict[CuaCallRequest](call.Args)
		if err != nil {
			return nil, &DriverError{Code: ErrCodeInvalidArgs, Tool: "cua_call", Message: err.Error(), Err: err}
		}
		if err := s.ensureControlSurface(ctx); err != nil {
			return nil, err
		}
		callCtx, finish := s.beginInflight(ctx, scope.SessionID, call.RunID)
		defer finish()

		args := req.Args
		if req.Session != "" {
			copied := make(map[string]any, len(args)+1)
			for k, v := range args {
				copied[k] = v
			}
			if _, exists := copied["session"]; !exists {
				copied["session"] = req.Session
			}
			args = copied
		}
		return s.driver.Call(callCtx, req.Tool, args)

	case "read_text":
		if err := s.requireAuthorized(scope); err != nil {
			return nil, err
		}
		req, err := decodeStrict[ReadTextRequest](call.Args)
		if err != nil {
			return nil, &DriverError{Code: ErrCodeInvalidArgs, Tool: "read_text", Message: err.Error(), Err: err}
		}
		callCtx, finish := s.beginInflight(ctx, scope.SessionID, call.RunID)
		defer finish()
		return s.vision.ReadText(callCtx, scope.SessionID, req)

	case "preview":
		req, err := decodeStrict[PreviewRequest](call.Args)
		if err != nil {
			return nil, &DriverError{Code: ErrCodeInvalidArgs, Tool: "preview", Message: err.Error(), Err: err}
		}
		subAction := strings.ToLower(strings.TrimSpace(req.Action))
		if subAction == "finish" || subAction == "stop" {
			return s.preview.Handle(ctx, scope.SessionID, req)
		}
		if err := s.requireAuthorized(scope); err != nil {
			return nil, err
		}
		if err := s.ensureControlSurface(ctx); err != nil {
			return nil, err
		}
		// PreviewStatus is JSON-safe metadata and NEVER carries image bytes to LLM output.
		return s.preview.Handle(ctx, scope.SessionID, req)

	default:
		return nil, &DriverError{
			Code:    ErrCodeInvalidArgs,
			Tool:    action,
			Message: fmt.Sprintf("unsupported computer action %q", call.Action),
		}
	}
}

func (s *Service) requireAuthorized(scope pi.NativeScope) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return fmt.Errorf("computer service is closed")
	}
	if s.stopState != StopStateReady {
		return ErrEmergencyStopped
	}
	if !s.shortcutReady {
		return fmt.Errorf("computer use is unavailable until the global stop shortcut is ready")
	}
	if scope.ReadOnly {
		return ErrSessionNotAuthorized
	}
	grant, ok := s.grants[scope.SessionID]
	if !ok || grant.projectRoot != filepath.Clean(scope.ProjectRoot) {
		return ErrSessionNotAuthorized
	}
	if s.ownerSession != "" && s.ownerSession != scope.SessionID && len(s.inflight) > 0 {
		return fmt.Errorf("computer use is busy in another session (%s)", s.ownerSession)
	}
	return nil
}

func (s *Service) ensureControlSurface(ctx context.Context) error {
	s.mu.Lock()
	hook := s.OnControlStart
	s.mu.Unlock()
	if hook == nil {
		return nil
	}
	return hook(ctx)
}

func (s *Service) beginInflight(ctx context.Context, sessionID, runID string) (context.Context, func()) {
	callCtx, cancel := context.WithCancel(ctx)
	s.mu.Lock()
	if s.stopState != StopStateReady || s.closed {
		s.mu.Unlock()
		cancel()
		return callCtx, func() {}
	}
	s.nextInflight++
	id := s.nextInflight
	s.inflight[id] = inflightEntry{sessionID: sessionID, runID: runID, cancel: cancel}
	s.ownerSession = sessionID
	s.mu.Unlock()
	s.changed()

	return callCtx, func() {
		cancel()
		s.mu.Lock()
		delete(s.inflight, id)
		if len(s.inflight) == 0 && s.ownerSession == sessionID {
			s.ownerSession = ""
		}
		s.mu.Unlock()
		s.changed()
	}
}

func decodeStrict[T any](value any) (T, error) {
	var out T
	if value == nil {
		return out, nil
	}
	if direct, ok := value.(T); ok {
		return direct, nil
	}
	data, err := json.Marshal(value)
	if err != nil {
		return out, err
	}
	if len(data) > 256*1024 {
		return out, fmt.Errorf("computer operation payload too large")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&out); err != nil {
		return out, fmt.Errorf("invalid computer payload: %w", err)
	}
	return out, nil
}
