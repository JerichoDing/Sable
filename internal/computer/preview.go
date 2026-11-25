package computer

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	PreviewStreamFPS        = 10
	PreviewMaxDimension     = 960
	PreviewSnapshotInterval = 800 * time.Millisecond
	PreviewLivenessInterval = 3 * time.Second
	PreviewFinishFadeout    = 2 * time.Second
)

// PreviewStream represents an active native capture stream (e.g. macOS SCStream).
type PreviewStream interface {
	Close() error
}

// StreamStarter starts a native 10fps/960px window capture stream.
type StreamStarter interface {
	StartWindowStream(
		ctx context.Context,
		windowID uint64,
		maxDimension int,
		fps int,
		onFrame func(*image.RGBA),
		onErr func(error),
	) (PreviewStream, error)
}

// PreviewOptions configures PreviewManager. Zero values use production defaults.
type PreviewOptions struct {
	Driver           DriverCaller
	StreamStarter    StreamStarter
	WindowAlive      func(windowID uint64) bool
	SnapshotInterval time.Duration
	LivenessInterval time.Duration
	FinishFadeout    time.Duration
	TempDir          string
	OnFrame          func(frame *image.RGBA, status PreviewStatus)
	OnStateChange    func(status PreviewStatus)
}

// PreviewManager owns the live preview state machine (`idle | active | finished | error | dismissed`),
// per-session ownership lock, ScreenCaptureKit 10fps stream, 800ms Cua snapshot fallback,
// 3s window liveness probe, and 2s finish fadeout timer.
// Preview image bytes are strictly routed to UI callbacks and NEVER returned in PreviewStatus.
type PreviewManager struct {
	driver           DriverCaller
	streamStarter    StreamStarter
	windowAlive      func(uint64) bool
	snapshotInterval time.Duration
	livenessInterval time.Duration
	finishFadeout    time.Duration
	tempDir          string

	mu            sync.Mutex
	status        PreviewStatus
	latestFrame   *image.RGBA
	gen           uint64
	stream        PreviewStream
	loopCancel    context.CancelFunc
	loopDone      chan struct{}
	fadeTimer     *time.Timer
	visible       bool
	usedSnapshot  bool
	closed        bool
	onFrame       func(*image.RGBA, PreviewStatus)
	onStateChange func(PreviewStatus)
}

// NewPreviewManager creates a PreviewManager with the given options.
func NewPreviewManager(opts PreviewOptions) *PreviewManager {
	starter := opts.StreamStarter
	if starter == nil {
		starter = newNativeStreamStarter()
	}
	alive := opts.WindowAlive
	if alive == nil {
		alive = nativeWindowAlive
	}
	snapInterval := opts.SnapshotInterval
	if snapInterval <= 0 {
		snapInterval = PreviewSnapshotInterval
	}
	liveInterval := opts.LivenessInterval
	if liveInterval <= 0 {
		liveInterval = PreviewLivenessInterval
	}
	fadeout := opts.FinishFadeout
	if fadeout <= 0 {
		fadeout = PreviewFinishFadeout
	}
	return &PreviewManager{
		driver:           opts.Driver,
		streamStarter:    starter,
		windowAlive:      alive,
		snapshotInterval: snapInterval,
		livenessInterval: liveInterval,
		finishFadeout:    fadeout,
		tempDir:          opts.TempDir,
		status: PreviewStatus{
			State:   PreviewStateIdle,
			Visible: true,
		},
		visible:       true,
		onFrame:       opts.OnFrame,
		onStateChange: opts.OnStateChange,
	}
}

// SetCallbacks updates UI notification hooks (safe to call before or during runtime).
func (m *PreviewManager) SetCallbacks(onFrame func(*image.RGBA, PreviewStatus), onStateChange func(PreviewStatus)) {
	m.mu.Lock()
	m.onFrame = onFrame
	m.onStateChange = onStateChange
	m.mu.Unlock()
}

// Status returns a JSON-safe snapshot of the preview state machine (never includes image bytes).
func (m *PreviewManager) Status() PreviewStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.status
}

// LatestFrame returns the latest captured RGBA frame (for UI rendering only) and its status.
func (m *PreviewManager) LatestFrame() (*image.RGBA, PreviewStatus) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.latestFrame, m.status
}

// SetVisible toggles whether the preview panel is currently visible on screen.
// When false, 800ms Cua snapshot polling pauses without ending the preview session.
func (m *PreviewManager) SetVisible(visible bool) {
	m.mu.Lock()
	m.visible = visible
	m.status.Visible = visible
	st := m.status
	cb := m.onStateChange
	m.mu.Unlock()
	if cb != nil {
		cb(st)
	}
}

// Handle dispatches a PreviewRequest ("show" | "update" | "finish" | "retry" | "stop").
func (m *PreviewManager) Handle(ctx context.Context, sessionID string, req PreviewRequest) (PreviewStatus, error) {
	action := strings.ToLower(strings.TrimSpace(req.Action))
	switch action {
	case "show":
		return m.Show(ctx, sessionID, req)
	case "update":
		return m.Update(ctx, sessionID, req)
	case "finish":
		return m.Finish(ctx, sessionID)
	case "retry":
		return m.Retry(ctx, sessionID)
	case "stop":
		return m.Stop(ctx, sessionID), nil
	default:
		return m.Status(), &DriverError{
			Code:    ErrCodeInvalidArgs,
			Tool:    "preview",
			Message: fmt.Sprintf("unsupported preview action %q (expected show, update, finish, retry, or stop)", req.Action),
		}
	}
}

// Show activates the live preview for sessionID.
func (m *PreviewManager) Show(ctx context.Context, sessionID string, req PreviewRequest) (PreviewStatus, error) {
	if sessionID == "" {
		return PreviewStatus{}, &DriverError{Code: ErrCodeInvalidArgs, Tool: "preview", Message: "sessionID is required"}
	}
	if m.driver != nil {
		if err := m.driver.Self().ValidateTargetNotSelf(req.PID, ""); err != nil {
			return PreviewStatus{}, err
		}
	}
	target := normalizePreviewTarget(req)
	if target == "window" && req.WindowID == 0 && req.PID == 0 {
		return PreviewStatus{}, &DriverError{
			Code:    ErrCodeInvalidArgs,
			Tool:    "preview",
			Message: "window preview requires windowId or pid",
		}
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return PreviewStatus{}, fmt.Errorf("preview manager is closed")
	}
	if m.status.State == PreviewStateActive && m.status.SessionID != "" && m.status.SessionID != sessionID {
		owner := m.status.SessionID
		m.mu.Unlock()
		return PreviewStatus{}, fmt.Errorf("preview is currently owned by session %q", owner)
	}
	prevStream, prevCancel, prevDone := m.detachActiveLocked()
	m.cancelFadeTimerLocked()
	m.gen++
	gen := m.gen
	m.status = PreviewStatus{
		SessionID:   sessionID,
		State:       PreviewStateActive,
		Source:      PreviewSourceNone,
		Target:      target,
		Label:       strings.TrimSpace(req.Label),
		PID:         req.PID,
		WindowID:    req.WindowID,
		Visible:     m.visible,
		UpdatedAtMS: time.Now().UnixMilli(),
	}
	m.latestFrame = nil
	m.mu.Unlock()

	stopDetached(prevStream, prevCancel, prevDone)

	return m.startCapturePipeline(ctx, gen, sessionID, target, req.PID, req.WindowID)
}

// Update changes label or target for the owning session's active preview.
func (m *PreviewManager) Update(ctx context.Context, sessionID string, req PreviewRequest) (PreviewStatus, error) {
	if m.driver != nil && req.PID > 0 {
		if err := m.driver.Self().ValidateTargetNotSelf(req.PID, ""); err != nil {
			return PreviewStatus{}, err
		}
	}

	m.mu.Lock()
	if m.status.SessionID != sessionID || (m.status.State != PreviewStateActive && m.status.State != PreviewStateError) {
		m.mu.Unlock()
		return m.Status(), fmt.Errorf("session %q does not own an active preview", sessionID)
	}
	newTarget := m.status.Target
	if req.Target != "" {
		newTarget = normalizePreviewTarget(req)
	}
	newPID := m.status.PID
	if req.PID > 0 {
		newPID = req.PID
	}
	newWindowID := m.status.WindowID
	if req.WindowID > 0 {
		newWindowID = req.WindowID
	}
	newLabel := m.status.Label
	if req.Label != "" {
		newLabel = strings.TrimSpace(req.Label)
	}

	targetChanged := newTarget != m.status.Target || newPID != m.status.PID || newWindowID != m.status.WindowID
	if !targetChanged && m.status.State == PreviewStateActive {
		m.status.Label = newLabel
		m.status.UpdatedAtMS = time.Now().UnixMilli()
		st := m.status
		cb := m.onStateChange
		m.mu.Unlock()
		if cb != nil {
			cb(st)
		}
		return st, nil
	}
	m.mu.Unlock()

	return m.Show(ctx, sessionID, PreviewRequest{
		Action:   "show",
		Target:   newTarget,
		Label:    newLabel,
		PID:      newPID,
		WindowID: newWindowID,
	})
}

// Finish stops live capture, releases the preview session in Cua Driver, transitions
// to PreviewStateFinished, and schedules the 2-second fadeout timer to PreviewStateDismissed.
func (m *PreviewManager) Finish(ctx context.Context, sessionID string) (PreviewStatus, error) {
	m.mu.Lock()
	if m.status.State == PreviewStateIdle || m.status.State == PreviewStateDismissed {
		st := m.status
		m.mu.Unlock()
		return st, nil
	}
	if sessionID != "" && m.status.SessionID != "" && m.status.SessionID != sessionID {
		owner := m.status.SessionID
		m.mu.Unlock()
		return m.Status(), fmt.Errorf("preview is owned by session %q, not %q", owner, sessionID)
	}
	prevStream, prevCancel, prevDone := m.detachActiveLocked()
	m.cancelFadeTimerLocked()
	m.gen++
	gen := m.gen
	ownerSession := m.status.SessionID
	needEndSession := m.usedSnapshot
	m.usedSnapshot = false
	m.status.State = PreviewStateFinished
	m.status.Source = PreviewSourceNone
	m.status.Error = ""
	m.status.ErrorCode = ""
	m.status.UpdatedAtMS = time.Now().UnixMilli()
	st := m.status
	cb := m.onStateChange
	fadeDur := m.finishFadeout
	m.fadeTimer = time.AfterFunc(fadeDur, func() {
		m.dismissGeneration(gen)
	})
	m.mu.Unlock()

	stopDetached(prevStream, prevCancel, prevDone)
	if needEndSession && ownerSession != "" {
		m.endPreviewDriverSession(ownerSession)
	}
	if cb != nil {
		cb(st)
	}
	return st, nil
}

// Fail transitions the preview into PreviewStateError (e.g. window_unavailable).
func (m *PreviewManager) Fail(sessionID, errorCode, message string) PreviewStatus {
	m.mu.Lock()
	if sessionID != "" && m.status.SessionID != "" && m.status.SessionID != sessionID {
		st := m.status
		m.mu.Unlock()
		return st
	}
	prevStream, prevCancel, prevDone := m.detachActiveLocked()
	m.cancelFadeTimerLocked()
	m.gen++
	m.status.State = PreviewStateError
	m.status.Source = PreviewSourceNone
	m.status.ErrorCode = errorCode
	m.status.Error = message
	m.status.UpdatedAtMS = time.Now().UnixMilli()
	st := m.status
	cb := m.onStateChange
	m.mu.Unlock()

	stopDetached(prevStream, prevCancel, prevDone)
	if cb != nil {
		cb(st)
	}
	return st
}

// Retry restarts capture for the current preview target after an error (UI "重试预览").
func (m *PreviewManager) Retry(ctx context.Context, sessionID string) (PreviewStatus, error) {
	m.mu.Lock()
	st := m.status
	m.mu.Unlock()

	if st.SessionID == "" {
		return st, fmt.Errorf("no preview session to retry")
	}
	if sessionID != "" && st.SessionID != sessionID {
		return st, fmt.Errorf("preview is owned by session %q", st.SessionID)
	}
	return m.Show(ctx, st.SessionID, PreviewRequest{
		Action:   "show",
		Target:   st.Target,
		Label:    st.Label,
		PID:      st.PID,
		WindowID: st.WindowID,
	})
}

// Stop immediately terminates capture and dismisses the preview owned by sessionID.
func (m *PreviewManager) Stop(ctx context.Context, sessionID string) PreviewStatus {
	m.mu.Lock()
	if sessionID != "" && m.status.SessionID != "" && m.status.SessionID != sessionID {
		st := m.status
		m.mu.Unlock()
		return st
	}
	return m.stopLockedAndRelease()
}

// StopAll immediately stops any active preview regardless of owner (used by emergency stop).
func (m *PreviewManager) StopAll(ctx context.Context) PreviewStatus {
	m.mu.Lock()
	return m.stopLockedAndRelease()
}

// Close shuts down the preview manager cleanly.
func (m *PreviewManager) Close() error {
	m.mu.Lock()
	m.closed = true
	m.stopLockedAndRelease()
	return nil
}

// BringToFront activates the currently previewed app window via Cua Driver (single-click HUD action).
func (m *PreviewManager) BringToFront(ctx context.Context) error {
	m.mu.Lock()
	pid := m.status.PID
	m.mu.Unlock()
	if pid <= 0 {
		return fmt.Errorf("no target application PID for preview")
	}
	if m.driver == nil {
		return fmt.Errorf("driver unavailable")
	}
	_, err := m.driver.Call(ctx, "bring_to_front", map[string]any{"pid": pid})
	return err
}

func (m *PreviewManager) stopLockedAndRelease() PreviewStatus {
	prevStream, prevCancel, prevDone := m.detachActiveLocked()
	m.cancelFadeTimerLocked()
	m.gen++
	ownerSession := m.status.SessionID
	needEndSession := m.usedSnapshot
	m.usedSnapshot = false
	m.status = PreviewStatus{
		State:       PreviewStateDismissed,
		Visible:     m.visible,
		UpdatedAtMS: time.Now().UnixMilli(),
	}
	m.latestFrame = nil
	st := m.status
	cb := m.onStateChange
	m.mu.Unlock()

	stopDetached(prevStream, prevCancel, prevDone)
	if needEndSession && ownerSession != "" {
		m.endPreviewDriverSession(ownerSession)
	}
	if cb != nil {
		cb(st)
	}
	return st
}

func (m *PreviewManager) dismissGeneration(gen uint64) {
	m.mu.Lock()
	if m.gen != gen || m.status.State != PreviewStateFinished {
		m.mu.Unlock()
		return
	}
	m.fadeTimer = nil
	m.status = PreviewStatus{
		State:       PreviewStateDismissed,
		Visible:     m.visible,
		UpdatedAtMS: time.Now().UnixMilli(),
	}
	m.latestFrame = nil
	st := m.status
	cb := m.onStateChange
	m.mu.Unlock()
	if cb != nil {
		cb(st)
	}
}

func (m *PreviewManager) startCapturePipeline(ctx context.Context, gen uint64, sessionID, target string, pid int, windowID uint64) (PreviewStatus, error) {
	// macOS window preview prefers native ScreenCaptureKit SCStream (10fps / 960px).
	if target == "window" && windowID > 0 && m.streamStarter != nil {
		stream, err := m.streamStarter.StartWindowStream(
			ctx,
			windowID,
			PreviewMaxDimension,
			PreviewStreamFPS,
			func(frame *image.RGBA) {
				m.deliverFrame(gen, frame)
			},
			func(streamErr error) {
				m.handleStreamError(gen, sessionID, target, pid, windowID, streamErr)
			},
		)
		if err == nil && stream != nil {
			loopCtx, cancel := context.WithCancel(context.Background())
			done := make(chan struct{})
			m.mu.Lock()
			if m.gen != gen || m.closed {
				m.mu.Unlock()
				cancel()
				_ = stream.Close()
				return m.Status(), nil
			}
			m.stream = stream
			m.loopCancel = cancel
			m.loopDone = done
			m.status.Source = PreviewSourceSCStream
			m.status.UpdatedAtMS = time.Now().UnixMilli()
			st := m.status
			cb := m.onStateChange
			m.mu.Unlock()

			go m.runLivenessLoop(loopCtx, done, gen, sessionID, windowID)
			if cb != nil {
				cb(st)
			}
			return st, nil
		}
		// Seamless fallback to 800ms Cua Driver snapshot channel when SCStream fails.
	}

	return m.startSnapshotLoop(gen, sessionID, target, pid, windowID)
}

func (m *PreviewManager) startSnapshotLoop(gen uint64, sessionID, target string, pid int, windowID uint64) (PreviewStatus, error) {
	loopCtx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})

	m.mu.Lock()
	if m.gen != gen || m.closed {
		m.mu.Unlock()
		cancel()
		return m.Status(), nil
	}
	m.loopCancel = cancel
	m.loopDone = done
	m.usedSnapshot = true
	m.status.Source = PreviewSourceSnapshot
	m.status.UpdatedAtMS = time.Now().UnixMilli()
	st := m.status
	cb := m.onStateChange
	m.mu.Unlock()

	go m.runSnapshotPoller(loopCtx, done, gen, sessionID, target, pid, windowID)
	if cb != nil {
		cb(st)
	}
	return st, nil
}

func (m *PreviewManager) handleStreamError(gen uint64, sessionID, target string, pid int, windowID uint64, streamErr error) {
	m.mu.Lock()
	if m.gen != gen || m.status.State != PreviewStateActive {
		m.mu.Unlock()
		return
	}
	// Detach broken stream before deciding fallback vs error.
	prevStream, prevCancel, prevDone := m.detachActiveLocked()
	m.mu.Unlock()
	stopDetached(prevStream, prevCancel, prevDone)

	if windowID > 0 && m.windowAlive != nil && !m.windowAlive(windowID) {
		m.failGeneration(gen, "window_unavailable", "target window closed or unavailable")
		return
	}

	// Fallback to snapshot polling if driver is available; otherwise mark error.
	if m.driver != nil {
		_, _ = m.startSnapshotLoop(gen, sessionID, target, pid, windowID)
		return
	}
	msg := "preview stream interrupted"
	if streamErr != nil {
		msg = streamErr.Error()
	}
	m.failGeneration(gen, "stream_error", msg)
}

func (m *PreviewManager) runLivenessLoop(ctx context.Context, done chan struct{}, gen uint64, sessionID string, windowID uint64) {
	defer close(done)
	if windowID == 0 || m.windowAlive == nil {
		<-ctx.Done()
		return
	}
	ticker := time.NewTicker(m.livenessInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !m.windowAlive(windowID) {
				m.failGeneration(gen, "window_unavailable", fmt.Sprintf("window %d closed or unavailable", windowID))
				return
			}
		}
	}
}

func (m *PreviewManager) runSnapshotPoller(ctx context.Context, done chan struct{}, gen uint64, sessionID, target string, pid int, windowID uint64) {
	defer close(done)
	snapTicker := time.NewTicker(m.snapshotInterval)
	defer snapTicker.Stop()

	var livenessCh <-chan time.Time
	var livenessTicker *time.Ticker
	if target == "window" && windowID > 0 && m.windowAlive != nil {
		livenessTicker = time.NewTicker(m.livenessInterval)
		defer livenessTicker.Stop()
		livenessCh = livenessTicker.C
	}

	// Immediate first frame capture when visible.
	if m.isVisible() {
		if !m.pollSnapshotOnce(ctx, gen, sessionID, target, pid, windowID) {
			return
		}
	}

	for {
		select {
		case <-ctx.Done():
			return
		case <-livenessCh:
			if !m.windowAlive(windowID) {
				m.failGeneration(gen, "window_unavailable", fmt.Sprintf("window %d closed or unavailable", windowID))
				return
			}
		case <-snapTicker.C:
			if !m.isVisible() {
				continue
			}
			if !m.pollSnapshotOnce(ctx, gen, sessionID, target, pid, windowID) {
				return
			}
		}
	}
}

func (m *PreviewManager) pollSnapshotOnce(ctx context.Context, gen uint64, sessionID, target string, pid int, windowID uint64) bool {
	if m.driver == nil {
		return true
	}
	tmpPath, err := m.tempPreviewPNGPath()
	if err != nil {
		return true
	}
	defer os.Remove(tmpPath)

	tool := "get_desktop_state"
	args := map[string]any{
		"display_only":               true,
		"include_accessibility_tree": false,
		"max_image_dimension":        PreviewMaxDimension,
		"session":                    previewDriverSessionName(sessionID),
		"screenshot_out_file":        tmpPath,
	}
	if target == "window" {
		tool = "get_window_state"
		if pid > 0 {
			args["pid"] = pid
		}
		if windowID > 0 {
			args["window_id"] = windowID
		}
	}

	callRes, callErr := m.driver.Call(ctx, tool, args)
	if ctx.Err() != nil {
		return false
	}
	if callErr != nil {
		var derr *DriverError
		if errors.As(callErr, &derr) && derr.Code == ErrCodeWindowUnavailable {
			m.failGeneration(gen, "window_unavailable", derr.Message)
			return false
		}
		return true
	}
	pngBytes, rerr := readCapturedPNG(callRes.Data, tmpPath)
	if rerr != nil || ValidatePNGBytes(pngBytes) != nil {
		return true
	}
	img, derr := png.Decode(bytes.NewReader(pngBytes))
	if derr != nil {
		return true
	}
	rgba := toRGBA(img)
	m.deliverFrame(gen, rgba)
	return true
}

func (m *PreviewManager) deliverFrame(gen uint64, frame *image.RGBA) {
	if frame == nil {
		return
	}
	m.mu.Lock()
	if m.gen != gen || m.status.State != PreviewStateActive {
		m.mu.Unlock()
		return
	}
	m.latestFrame = frame
	m.status.FrameCount++
	m.status.Width = frame.Bounds().Dx()
	m.status.Height = frame.Bounds().Dy()
	m.status.UpdatedAtMS = time.Now().UnixMilli()
	st := m.status
	cb := m.onFrame
	m.mu.Unlock()
	if cb != nil {
		cb(frame, st)
	}
}

func (m *PreviewManager) failGeneration(gen uint64, errorCode, message string) {
	m.mu.Lock()
	if m.gen != gen || m.status.State != PreviewStateActive {
		m.mu.Unlock()
		return
	}
	stream := m.stream
	m.stream = nil
	cancel := m.loopCancel
	m.loopCancel = nil
	m.loopDone = nil
	m.status.State = PreviewStateError
	m.status.Source = PreviewSourceNone
	m.status.ErrorCode = errorCode
	m.status.Error = message
	m.status.UpdatedAtMS = time.Now().UnixMilli()
	st := m.status
	cb := m.onStateChange
	m.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if stream != nil {
		_ = stream.Close()
	}
	if cb != nil {
		cb(st)
	}
}

func (m *PreviewManager) isVisible() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.visible
}

func (m *PreviewManager) detachActiveLocked() (PreviewStream, context.CancelFunc, chan struct{}) {
	s := m.stream
	c := m.loopCancel
	d := m.loopDone
	m.stream = nil
	m.loopCancel = nil
	m.loopDone = nil
	return s, c, d
}

func (m *PreviewManager) cancelFadeTimerLocked() {
	if m.fadeTimer != nil {
		m.fadeTimer.Stop()
		m.fadeTimer = nil
	}
}

func stopDetached(stream PreviewStream, cancel context.CancelFunc, done chan struct{}) {
	if cancel != nil {
		cancel()
	}
	if stream != nil {
		_ = stream.Close()
	}
	if done != nil {
		<-done
	}
}

func (m *PreviewManager) endPreviewDriverSession(sessionID string) {
	if m.driver == nil || sessionID == "" {
		return
	}
	ectx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, _ = m.driver.Call(ectx, "end_session", map[string]any{
		"session": previewDriverSessionName(sessionID),
	})
}

func (m *PreviewManager) tempPreviewPNGPath() (string, error) {
	dir := m.tempDir
	if dir == "" {
		dir = os.TempDir()
	}
	var rnd [12]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return "", err
	}
	return filepath.Join(dir, "sable-preview-"+hex.EncodeToString(rnd[:])+".png"), nil
}

func previewDriverSessionName(sessionID string) string {
	return "sable-preview-" + sessionID
}

func normalizePreviewTarget(req PreviewRequest) string {
	t := strings.ToLower(strings.TrimSpace(req.Target))
	if t == "desktop" || t == "window" {
		return t
	}
	if req.WindowID > 0 || req.PID > 0 {
		return "window"
	}
	return "desktop"
}

func toRGBA(src image.Image) *image.RGBA {
	if rgba, ok := src.(*image.RGBA); ok {
		return rgba
	}
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	return dst
}

// EncodePreviewFramePNG is a UI-only helper; never call from LLM tool paths.
func EncodePreviewFramePNG(frame *image.RGBA) ([]byte, error) {
	if frame == nil {
		return nil, fmt.Errorf("no preview frame available")
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, frame); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
