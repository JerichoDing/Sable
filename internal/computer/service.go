package computer

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"path/filepath"
	"slices"
	"sync"

	"mygo-pilot/internal/pi"
	"mygo-pilot/internal/protocol"
)

type grant struct {
	root, target string
	targetInfo   Target
	ctx          context.Context
	cancel       context.CancelFunc
}
type lease struct {
	session, run string
	ctx          context.Context
	cancel       context.CancelFunc
	capture      Capture
	captureID    string
	busy         bool
}

type Service struct {
	mu                    sync.Mutex
	backend               Backend
	gate                  chan struct{}
	grants                map[string]*grant
	owner                 *lease
	stopping              bool
	stopped               chan struct{}
	closed, shortcutReady bool
	cleanupError          error
	grantEpoch            uint64
	previewCancel         context.CancelFunc
	permissions           Permissions
	// Called off the UI thread. UI callers must dispatch invalidation.
	OnChanged func()
	// Must present a persistent stop surface before native control begins.
	OnControlStart func(context.Context) error
}

func New(backend Backend) *Service {
	return &Service{backend: backend, gate: make(chan struct{}, 1), grants: map[string]*grant{}}
}
func (s *Service) changed() {
	if s.OnChanged != nil {
		s.OnChanged()
	}
}
func (s *Service) SetStopShortcutReady(ready bool) {
	s.mu.Lock()
	s.shortcutReady = ready
	s.mu.Unlock()
	if !ready {
		s.Stop()
	}
	s.changed()
}
func (s *Service) Refresh(ctx context.Context) (Permissions, []Target, error) {
	p, err := s.backend.Permissions(ctx)
	if err != nil {
		return p, nil, err
	}
	s.mu.Lock()
	s.permissions = p
	s.mu.Unlock()
	if !p.Supported || !p.ScreenCapture {
		return p, nil, nil
	}
	targets, err := s.backend.Targets(ctx)
	return p, targets, err
}
func (s *Service) RequestPermission(ctx context.Context, kind string) error {
	if kind != "screen" && kind != "input" {
		return fmt.Errorf("unknown desktop permission")
	}
	return s.backend.RequestPermission(ctx, kind)
}

// Grant is native-UI-only. No tool can grant itself authority or change target.
func (s *Service) Grant(ctx context.Context, scope pi.NativeScope, targetID string) error {
	if scope.ReadOnly || scope.SessionID == "" || scope.ProjectRoot == "" {
		return fmt.Errorf("a writable live conversation is required")
	}
	s.mu.Lock()
	epoch := s.grantEpoch
	s.mu.Unlock()
	p, targets, err := s.Refresh(ctx)
	if err != nil {
		return err
	}
	if !p.Supported || !p.ScreenCapture || !p.Input {
		return fmt.Errorf("screen capture and input permissions are required")
	}
	index := slices.IndexFunc(targets, func(t Target) bool { return t.ID == targetID })
	if index < 0 {
		return fmt.Errorf("target no longer available; refresh targets")
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	if s.closed || s.stopping || s.cleanupError != nil || !s.shortcutReady || epoch != s.grantEpoch || ctx.Err() != nil {
		s.mu.Unlock()
		return fmt.Errorf("desktop control is unavailable until the global stop shortcut is ready")
	}
	if s.owner != nil {
		s.mu.Unlock()
		return fmt.Errorf("stop the current desktop controller before changing grants")
	}
	if old := s.grants[scope.SessionID]; old != nil {
		old.cancel()
	}
	gc, cancel := context.WithCancel(context.Background())
	s.grants[scope.SessionID] = &grant{root: filepath.Clean(scope.ProjectRoot), target: targetID, targetInfo: targets[index], ctx: gc, cancel: cancel}
	s.mu.Unlock()
	s.changed()
	return nil
}
func (s *Service) Status(sessionID string) protocol.ComputerStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := protocol.ComputerStatus{Granted: s.grants[sessionID] != nil, Stopping: s.stopping, StopShortcutReady: s.shortcutReady}
	if g := s.grants[sessionID]; g != nil {
		t := g.targetInfo
		st.Target = &t
	}
	if s.cleanupError != nil {
		st.Error = s.cleanupError.Error()
	}
	if s.owner != nil {
		if sessionID != "" && sessionID != s.owner.session {
			st.Target = nil
		}
		st.OwnerSessionID = s.owner.session
		st.Busy = s.owner.busy
		if sessionID == "" || sessionID == s.owner.session {
			if g := s.grants[s.owner.session]; g != nil {
				t := g.targetInfo
				st.Target = &t
			}
		}
	}
	return st
}
func (s *Service) result(sessionID string) protocol.ComputerResult {
	st := s.Status(sessionID)
	s.mu.Lock()
	p := s.permissions
	s.mu.Unlock()
	return protocol.ComputerResult{Status: st, Permissions: p}
}
func (s *Service) Revoke(sessionID string) {
	s.mu.Lock()
	s.grantEpoch++
	if g := s.grants[sessionID]; g != nil {
		g.cancel()
		delete(s.grants, sessionID)
	}
	if s.owner != nil && s.owner.session == sessionID {
		s.stopLocked()
	}
	s.mu.Unlock()
	s.changed()
}

// EndRun releases the global controller but retains that conversation's grant.
// A late terminal event cannot release a newer run's lease.
func (s *Service) EndRun(sessionID, runID string) {
	s.mu.Lock()
	if s.owner != nil && s.owner.session == sessionID && (runID == "" || s.owner.run == runID) {
		s.stopLocked()
	}
	s.mu.Unlock()
	s.changed()
}

// Stop immediately revokes all grants and cancels queued/active work. Cleanup
// holds the operation gate, so no next controller can race a late key release.
func (s *Service) Stop() <-chan struct{} {
	s.mu.Lock()
	s.grantEpoch++
	for _, g := range s.grants {
		g.cancel()
	}
	clear(s.grants)
	done := s.stopLocked()
	s.mu.Unlock()
	s.changed()
	return done
}
func (s *Service) stopLocked() <-chan struct{} {
	if s.previewCancel != nil {
		s.previewCancel()
	}
	if s.stopping {
		return s.stopped
	}
	if s.owner != nil {
		s.owner.cancel()
		s.owner = nil
	}
	s.stopping = true
	s.stopped = make(chan struct{})
	done := s.stopped
	go func() {
		s.gate <- struct{}{}
		err := s.backend.ReleaseAll()
		<-s.gate
		s.mu.Lock()
		s.stopping = false
		s.cleanupError = err
		close(done)
		s.mu.Unlock()
		s.changed()
	}()
	return done
}
func (s *Service) Close() error {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	<-s.Stop()
	s.mu.Lock()
	err := s.cleanupError
	s.mu.Unlock()
	return errors.Join(err, s.backend.Close())
}

func (s *Service) Handle(parent context.Context, scope pi.NativeScope, call protocol.NativeCall) (any, error) {
	if scope.ReadOnly || scope.SessionID == "" || scope.ProjectRoot == "" || call.Capability != "computer" || call.SessionID != scope.SessionID || filepath.Clean(call.ProjectRoot) != filepath.Clean(scope.ProjectRoot) {
		return nil, fmt.Errorf("desktop operation scope denied")
	}
	if err := parent.Err(); err != nil {
		return nil, err
	}
	args, err := decodeOperation(call.Args)
	if err != nil {
		return nil, err
	}
	if call.Action == "status" {
		return s.result(scope.SessionID), nil
	}
	if call.Action == "stop" {
		s.Revoke(scope.SessionID)
		return s.result(scope.SessionID), nil
	}
	if !slices.Contains([]string{"observe", "focus", "click", "move", "drag", "scroll", "type", "key"}, call.Action) {
		return nil, fmt.Errorf("unknown desktop action")
	}
	s.mu.Lock()
	g := s.grants[scope.SessionID]
	if s.closed || s.stopping || s.cleanupError != nil || !s.shortcutReady || g == nil || g.root != filepath.Clean(scope.ProjectRoot) {
		s.mu.Unlock()
		return nil, fmt.Errorf("desktop control is not granted; use the native Computer Use panel")
	}
	if s.owner != nil && (s.owner.session != scope.SessionID || s.owner.run != call.RunID) {
		s.mu.Unlock()
		return nil, fmt.Errorf("desktop is controlled by another conversation/run")
	}
	if s.owner == nil {
		lc, cancel := context.WithCancel(g.ctx)
		s.owner = &lease{session: scope.SessionID, run: call.RunID, ctx: lc, cancel: cancel}
	}
	owner := s.owner
	s.mu.Unlock()
	ctx, cancel := context.WithCancel(parent)
	stop := context.AfterFunc(owner.ctx, cancel)
	if owner.ctx.Err() != nil {
		cancel()
	}
	defer func() { stop(); cancel() }()
	select {
	case s.gate <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() {
		s.mu.Lock()
		owner.busy = false
		s.mu.Unlock()
		<-s.gate
		if ctx.Err() != nil {
			s.EndRun(scope.SessionID, call.RunID)
		}
		s.changed()
	}()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	owner.busy = true
	s.mu.Unlock()
	s.changed()
	if s.OnControlStart != nil {
		if err := s.OnControlStart(ctx); err != nil {
			s.EndRun(scope.SessionID, call.RunID)
			return nil, err
		}
	}
	p, err := s.backend.Permissions(ctx)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.permissions = p
	s.mu.Unlock()
	if !p.Supported || !p.ScreenCapture || !p.Input {
		s.Revoke(scope.SessionID)
		return nil, fmt.Errorf("desktop permissions were revoked")
	}
	if call.Action == "observe" {
		capture, err := s.backend.Capture(ctx, g.target)
		if err != nil {
			return nil, err
		}
		if capture.Target.ID != g.target {
			return nil, fmt.Errorf("capture target changed")
		}
		config, err := png.DecodeConfig(bytes.NewReader(capture.PNG))
		if err != nil || config.Width != capture.Width || config.Height != capture.Height || capture.Width <= 0 || capture.Height <= 0 || len(capture.PNG) > 32*1024*1024 {
			return nil, fmt.Errorf("invalid native desktop screenshot")
		}
		var random [16]byte
		if _, err = rand.Read(random[:]); err != nil {
			return nil, err
		}
		id := hex.EncodeToString(random[:])
		s.mu.Lock()
		if s.owner != owner || ctx.Err() != nil {
			s.mu.Unlock()
			return nil, context.Canceled
		}
		owner.capture = capture
		owner.capture.PNG = nil
		owner.captureID = id
		s.mu.Unlock()
		r := s.result(scope.SessionID)
		r.Status.Busy = false
		r.CaptureID = id
		r.Width = capture.Width
		r.Height = capture.Height
		r.ImageBase64 = base64.StdEncoding.EncodeToString(capture.PNG)
		r.MimeType = "image/png"
		return r, nil
	}
	s.mu.Lock()
	capture := owner.capture
	valid := args.CaptureID != "" && args.CaptureID == owner.captureID && s.owner == owner
	// Each input consumes its observation, even if native execution later fails.
	if valid {
		owner.captureID = ""
	}
	s.mu.Unlock()
	if !valid {
		return nil, fmt.Errorf("stale or missing screenshot; observe before each input")
	}
	input, err := makeInput(capture, call.Action, args)
	if err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if err = s.backend.Input(ctx, capture, input); err != nil {
		// Finish cleanup under the same gate. A normal stale-observation error
		// can immediately re-observe; a failed key release must latch closed.
		cleanup := s.backend.ReleaseAll()
		if cleanup != nil {
			s.mu.Lock()
			s.cleanupError = cleanup
			if s.owner == owner {
				owner.cancel()
				s.owner = nil
			}
			if current := s.grants[scope.SessionID]; current == g {
				g.cancel()
				delete(s.grants, scope.SessionID)
			}
			s.mu.Unlock()
		}
		return nil, errors.Join(err, cleanup)
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	r := s.result(scope.SessionID)
	r.Status.Busy = false
	return r, nil
}

func decodeOperation(value any) (protocol.ComputerOperation, error) {
	var args protocol.ComputerOperation
	data, err := json.Marshal(value)
	if err != nil {
		return args, err
	}
	if len(data) > 64*1024 {
		return args, fmt.Errorf("desktop operation too large")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&args); err != nil {
		return args, fmt.Errorf("invalid desktop operation: %w", err)
	}
	return args, nil
}
func makeInput(c Capture, action string, a protocol.ComputerOperation) (Input, error) {
	in := Input{Action: action, Text: a.Text, Key: a.Key, Modifiers: slices.Clone(a.Modifiers), Button: a.Button, ClickCount: a.ClickCount, DeltaX: a.DeltaX, DeltaY: a.DeltaY}
	if in.Button == "" {
		in.Button = "left"
	}
	if in.ClickCount == 0 {
		in.ClickCount = 1
	}
	if !slices.Contains([]string{"left", "right", "middle"}, in.Button) || in.ClickCount < 1 || in.ClickCount > 2 {
		return in, fmt.Errorf("invalid mouse button or click count")
	}
	if len(a.Text) > 10000 || len(a.Modifiers) > 4 {
		return in, fmt.Errorf("desktop input exceeds limit")
	}
	for _, m := range a.Modifiers {
		if !slices.Contains([]string{"control", "alt", "meta", "shift"}, m) {
			return in, fmt.Errorf("invalid keyboard modifier")
		}
	}
	if !finite(a.DeltaX) || !finite(a.DeltaY) || a.DeltaX < -10000 || a.DeltaX > 10000 || a.DeltaY < -10000 || a.DeltaY > 10000 {
		return in, fmt.Errorf("invalid scroll delta")
	}
	var err error
	if action == "click" || action == "move" || action == "drag" || action == "scroll" {
		in.Point, err = imagePoint(c, a.X, a.Y)
		if err != nil {
			return in, err
		}
	}
	if action == "drag" {
		in.To, err = imagePoint(c, a.ToX, a.ToY)
		if err != nil {
			return in, err
		}
	}
	if action == "key" && a.Key == "" {
		return in, fmt.Errorf("key is required")
	}
	return in, nil
}

// Preview is native-UI-only and does not create a grant, lease or model capture ID.
func (s *Service) Preview(ctx context.Context, targetID string) (Capture, error) {
	select {
	case s.gate <- struct{}{}:
	case <-ctx.Done():
		return Capture{}, ctx.Err()
	}
	defer func() { <-s.gate }()
	s.mu.Lock()
	unavailable := s.closed || s.stopping || s.owner != nil
	ctx, cancel := context.WithCancel(ctx)
	s.previewCancel = cancel
	s.mu.Unlock()
	defer func() { cancel(); s.mu.Lock(); s.previewCancel = nil; s.mu.Unlock() }()
	if unavailable {
		return Capture{}, fmt.Errorf("stop desktop control before previewing")
	}
	return s.backend.Capture(ctx, targetID)
}
