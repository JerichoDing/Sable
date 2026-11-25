package computer

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakePreviewStream struct {
	closed atomic.Bool
}

func (f *fakePreviewStream) Close() error {
	f.closed.Store(true)
	return nil
}

type fakeStreamStarter struct {
	mu      sync.Mutex
	failErr error
	started int
	onFrame func(*image.RGBA)
	onErr   func(error)
	stream  *fakePreviewStream
}

func (f *fakeStreamStarter) StartWindowStream(
	ctx context.Context,
	windowID uint64,
	maxDimension int,
	fps int,
	onFrame func(*image.RGBA),
	onErr func(error),
) (PreviewStream, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.started++
	if f.failErr != nil {
		return nil, f.failErr
	}
	f.onFrame = onFrame
	f.onErr = onErr
	f.stream = &fakePreviewStream{}
	return f.stream, nil
}

func TestPreviewStateMachineSCStreamFinishFadeoutAndOwnership(t *testing.T) {
	starter := &fakeStreamStarter{}
	var statesMu sync.Mutex
	var states []PreviewState
	var frames atomic.Int32

	pm := NewPreviewManager(PreviewOptions{
		StreamStarter:    starter,
		WindowAlive:      func(uint64) bool { return true },
		LivenessInterval: 50 * time.Millisecond,
		FinishFadeout:    40 * time.Millisecond,
		OnFrame: func(frame *image.RGBA, status PreviewStatus) {
			frames.Add(1)
		},
		OnStateChange: func(status PreviewStatus) {
			statesMu.Lock()
			states = append(states, status.State)
			statesMu.Unlock()
		},
	})
	defer pm.Close()

	// 1. Show window preview -> starts SCStream.
	st, err := pm.Show(context.Background(), "sess-a", PreviewRequest{
		Action:   "show",
		Target:   "window",
		Label:    "Calculator",
		PID:      1234,
		WindowID: 99,
	})
	if err != nil {
		t.Fatalf("Show failed: %v", err)
	}
	if st.State != PreviewStateActive || st.Source != PreviewSourceSCStream || st.Label != "Calculator" {
		t.Fatalf("unexpected Show status: %+v", st)
	}

	// 2. Another session cannot hijack active preview.
	if _, err := pm.Show(context.Background(), "sess-b", PreviewRequest{
		Action: "show", Target: "desktop",
	}); err == nil {
		t.Fatal("expected ownership lock to reject concurrent session")
	}

	// 3. Deliver a frame -> UI receives frame, but JSON PreviewStatus NEVER contains image bytes!
	starter.mu.Lock()
	deliver := starter.onFrame
	starter.mu.Unlock()
	deliver(image.NewRGBA(image.Rect(0, 0, 320, 200)))

	if frames.Load() != 1 {
		t.Fatalf("expected 1 UI frame callback, got %d", frames.Load())
	}
	statusJSON, err := json.Marshal(pm.Status())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(string(statusJSON)), "image") || strings.Contains(strings.ToLower(string(statusJSON)), "png") || len(statusJSON) > 512 {
		t.Fatalf("PreviewStatus must never contain image bytes: %s", string(statusJSON))
	}

	// 4. Update label without restarting stream.
	st, err = pm.Update(context.Background(), "sess-a", PreviewRequest{Action: "update", Label: "Calculator · 6x7"})
	if err != nil || st.Label != "Calculator · 6x7" {
		t.Fatalf("Update failed: %+v, err=%v", st, err)
	}
	if starter.started != 1 {
		t.Fatalf("label-only update should not restart SCStream, started=%d", starter.started)
	}

	// 5. Finish -> PreviewStateFinished, then auto-dismisses after fadeout timer.
	st, err = pm.Finish(context.Background(), "sess-a")
	if err != nil || st.State != PreviewStateFinished {
		t.Fatalf("Finish failed: %+v, err=%v", st, err)
	}
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if pm.Status().State == PreviewStateDismissed {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if pm.Status().State != PreviewStateDismissed {
		t.Fatalf("expected state to fade out to dismissed, got %+v", pm.Status())
	}
}

func TestPreviewSCStreamFallbackToSnapshotLivenessErrorAndRetry(t *testing.T) {
	pngBytes := makeTestPNG(t, 200, 120)
	var snapCalls atomic.Int32
	var endSessionCalled atomic.Bool
	var alive atomic.Bool
	alive.Store(true)

	driver := &fakeDriverCaller{
		self: SelfIdentity{PID: 9999},
		fn: func(ctx context.Context, tool string, args map[string]any) (CuaCallResult, error) {
			switch tool {
			case "get_window_state":
				snapCalls.Add(1)
				if outPath, ok := args["screenshot_out_file"].(string); ok {
					_ = os.WriteFile(outPath, pngBytes, 0o600)
				}
				return CuaCallResult{
					Tool: tool,
					Data: map[string]any{"screenshot_file_path": args["screenshot_out_file"]},
				}, nil
			case "end_session":
				endSessionCalled.Store(true)
				return CuaCallResult{Tool: tool}, nil
			default:
				return CuaCallResult{Tool: tool}, nil
			}
		},
	}

	starter := &fakeStreamStarter{failErr: errors.New("SCStream unavailable on macOS 13")}
	pm := NewPreviewManager(PreviewOptions{
		Driver:           driver,
		StreamStarter:    starter,
		WindowAlive:      func(uint64) bool { return alive.Load() },
		SnapshotInterval: 15 * time.Millisecond,
		LivenessInterval: 20 * time.Millisecond,
		FinishFadeout:    30 * time.Millisecond,
		TempDir:          t.TempDir(),
	})
	defer pm.Close()

	// SCStream failure seamlessly falls back to snapshot polling.
	st, err := pm.Show(context.Background(), "s-snap", PreviewRequest{
		Action: "show", Target: "window", Label: "WeChat", PID: 500, WindowID: 77,
	})
	if err != nil {
		t.Fatalf("Show fallback failed: %v", err)
	}
	if st.Source != PreviewSourceSnapshot {
		t.Fatalf("expected snapshot fallback source, got %+v", st)
	}

	// Wait for at least one snapshot frame.
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if pm.Status().FrameCount >= 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if pm.Status().FrameCount < 1 {
		t.Fatal("expected snapshot poller to deliver at least 1 frame")
	}

	// Visibility false pauses snapshot polling.
	pm.SetVisible(false)
	time.Sleep(25 * time.Millisecond)
	pausedAt := snapCalls.Load()
	time.Sleep(50 * time.Millisecond)
	if snapCalls.Load() != pausedAt {
		t.Fatalf("snapshot polling did not pause when hidden: before=%d after=%d", pausedAt, snapCalls.Load())
	}
	pm.SetVisible(true)

	// Window disappearing transitions to PreviewStateError("window_unavailable").
	alive.Store(false)
	deadline = time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if pm.Status().State == PreviewStateError {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	errSt := pm.Status()
	if errSt.State != PreviewStateError || errSt.ErrorCode != "window_unavailable" {
		t.Fatalf("expected error(window_unavailable), got %+v", errSt)
	}

	// Retry recovers back to PreviewStateActive once window is available again.
	alive.Store(true)
	st, err = pm.Retry(context.Background(), "s-snap")
	if err != nil || st.State != PreviewStateActive {
		t.Fatalf("Retry failed: %+v, err=%v", st, err)
	}

	// Finish calls end_session for preview driver session.
	if _, err := pm.Finish(context.Background(), "s-snap"); err != nil {
		t.Fatalf("Finish failed: %v", err)
	}
	if !endSessionCalled.Load() {
		t.Fatal("expected Finish to invoke end_session for preview snapshot session")
	}
}
