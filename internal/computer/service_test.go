package computer

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"sable/internal/pi"
	"sable/internal/protocol"
)

func testNativeScope(sessionID string) pi.NativeScope {
	return pi.NativeScope{
		SessionID:   sessionID,
		ProjectRoot: "/project",
	}
}

func makeTestService(t *testing.T, fn func(ctx context.Context, bin string, args []string, stdin []byte) (CommandResult, error)) (*Service, *mockRunner) {
	t.Helper()
	tmp := t.TempDir()
	bin := createFakeDriverBinary(t, filepath.Join(tmp, "CuaDriver.app", "Contents", "MacOS", "cua-driver"))
	runner := &mockRunner{fn: fn}
	self := SelfIdentity{PID: 8888, BundleIDs: []string{"com.sable.app"}}
	driver := NewDriver(DriverOptions{
		Runner:       runner,
		DataDir:      filepath.Join(tmp, ".sable-test"),
		GOOS:         "darwin",
		EnvLookup:    func(string) string { return "" },
		DefaultPaths: []string{bin},
		LookPath:     func(string) (string, error) { return "", os.ErrNotExist },
		Self:         &self,
		SablePermissionProbe: func(context.Context) SablePermissions {
			return SablePermissions{Supported: true, ScreenRecording: PermGranted, BundleID: "com.sable.app"}
		},
	})
	rec := &fakeRecognizer{
		fn: func(ctx context.Context, pngBytes []byte, region *NormalizedRect) (int, int, []RawOCRObservation, error) {
			return 320, 200, []RawOCRObservation{
				{Text: "OK", Confidence: 0.96, X: 0.2, Y: 0.4, Width: 0.1, Height: 0.1},
			}, nil
		},
	}
	vision := NewVisionService(VisionOptions{
		Driver:       driver,
		Recognizer:   rec,
		PollInterval: 5 * time.Millisecond,
		TempDir:      tmp,
	})
	preview := NewPreviewManager(PreviewOptions{
		Driver:           driver,
		StreamStarter:    &fakeStreamStarter{},
		WindowAlive:      func(uint64) bool { return true },
		SnapshotInterval: 20 * time.Millisecond,
		LivenessInterval: 50 * time.Millisecond,
		FinishFadeout:    30 * time.Millisecond,
		TempDir:          tmp,
	})
	svc := NewService(ServiceOptions{
		Driver:  driver,
		Vision:  vision,
		Preview: preview,
	})
	return svc, runner
}

func TestServiceNativeHostDispatchAndAuthorization(t *testing.T) {
	pngBytes := makeTestPNG(t, 320, 200)
	svc, _ := makeTestService(t, func(ctx context.Context, bin string, args []string, stdin []byte) (CommandResult, error) {
		if len(args) >= 2 && args[0] == "permissions" {
			return CommandResult{Stdout: []byte(`{"accessibility":true,"screen_recording":true}`)}, nil
		}
		if len(args) >= 3 && args[0] == "call" && args[1] == "get_window_state" {
			var m map[string]any
			_ = json.Unmarshal([]byte(args[2]), &m)
			if outFile, ok := m["screenshot_out_file"].(string); ok {
				_ = os.WriteFile(outFile, pngBytes, 0o600)
			}
			return CommandResult{Stdout: []byte(`{"success":true,"capture_id":"cap-ocr-1","screenshot_frame_valid":true}`)}, nil
		}
		if len(args) >= 2 && args[0] == "call" {
			return CommandResult{Stdout: []byte(`{"success":true,"capture_id":"cap-cua-1","landed_on_target":true}`)}, nil
		}
		if len(args) >= 1 && args[0] == "revoke" {
			return CommandResult{Stdout: []byte(`{"revoked":true}`)}, nil
		}
		return CommandResult{Stdout: []byte(`cua-driver 0.17.0`)}, nil
	})
	defer svc.Close()

	sc := testNativeScope("s1")

	// Status & permissions are readable before authorization.
	if _, err := svc.Handle(context.Background(), sc, protocol.NativeCall{
		SessionID: "s1", ProjectRoot: "/project", RunID: "r1", Capability: "computer", Action: "status",
	}); err != nil {
		t.Fatalf("status failed: %v", err)
	}
	permsAny, err := svc.Handle(context.Background(), sc, protocol.NativeCall{
		SessionID: "s1", ProjectRoot: "/project", RunID: "r1", Capability: "computer", Action: "permissions",
	})
	if err != nil {
		t.Fatalf("permissions failed: %v", err)
	}
	perms := permsAny.(DualPermissions)
	if perms.Sable.ScreenRecording != PermGranted || perms.Driver.Accessibility != PermGranted {
		t.Fatalf("unexpected dual permissions: %+v", perms)
	}

	// Unauthorized session is rejected for cua_call / read_text / preview(show).
	if _, err := svc.Handle(context.Background(), sc, protocol.NativeCall{
		SessionID: "s1", ProjectRoot: "/project", RunID: "r1", Capability: "computer", Action: "cua_call",
		Args: CuaCallRequest{Tool: "click", Args: map[string]any{"pid": 123}},
	}); err == nil {
		t.Fatal("expected unauthorized cua_call to fail")
	}

	// Cannot authorize before global stop shortcut is armed.
	if err := svc.AuthorizeSession(sc); err == nil {
		t.Fatal("expected AuthorizeSession to fail when stop shortcut is not ready")
	}
	svc.SetStopShortcutReady(true)
	if err := svc.AuthorizeSession(sc); err != nil {
		t.Fatalf("AuthorizeSession failed: %v", err)
	}

	// Legacy pure-pixel actions are deleted and must be rejected.
	for _, legacy := range []string{"observe", "click", "move", "drag", "scroll", "type", "key", "focus"} {
		if _, err := svc.Handle(context.Background(), sc, protocol.NativeCall{
			SessionID: "s1", ProjectRoot: "/project", RunID: "r1", Capability: "computer", Action: legacy,
		}); err == nil {
			t.Fatalf("legacy pure-pixel action %q should be rejected", legacy)
		}
	}

	// cua_call succeeds and enforces self-target guard.
	resAny, err := svc.Handle(context.Background(), sc, protocol.NativeCall{
		SessionID: "s1", ProjectRoot: "/project", RunID: "r1", Capability: "computer", Action: "cua_call",
		Args: CuaCallRequest{Tool: "click", Args: map[string]any{"pid": 2000, "x": 10, "y": 20}},
	})
	if err != nil {
		t.Fatalf("cua_call failed: %v", err)
	}
	if resAny.(CuaCallResult).CaptureID != "cap-cua-1" {
		t.Fatalf("unexpected cua_call result: %+v", resAny)
	}
	if _, err := svc.Handle(context.Background(), sc, protocol.NativeCall{
		SessionID: "s1", ProjectRoot: "/project", RunID: "r1", Capability: "computer", Action: "cua_call",
		Args: CuaCallRequest{Tool: "click", Args: map[string]any{"pid": 8888}},
	}); !errors.Is(err, ErrSelfTarget) {
		t.Fatalf("expected ErrSelfTarget on self PID, got %v", err)
	}

	// read_text succeeds and returns screenshot_pixels_top_left lines bound to captureId.
	ocrAny, err := svc.Handle(context.Background(), sc, protocol.NativeCall{
		SessionID: "s1", ProjectRoot: "/project", RunID: "r1", Capability: "computer", Action: "read_text",
		Args: ReadTextRequest{PID: 2000, WindowID: 44, Session: "s1"},
	})
	if err != nil {
		t.Fatalf("read_text failed: %v", err)
	}
	ocr := ocrAny.(ReadTextResult)
	if ocr.CaptureID != "cap-ocr-1" || ocr.CoordinateSpace != CoordinateSpaceScreenshotTopLeft || len(ocr.Lines) != 1 || ocr.Lines[0].Text != "OK" {
		t.Fatalf("unexpected read_text result: %+v", ocr)
	}

	// preview show/finish returns metadata only.
	pvAny, err := svc.Handle(context.Background(), sc, protocol.NativeCall{
		SessionID: "s1", ProjectRoot: "/project", RunID: "r1", Capability: "computer", Action: "preview",
		Args: PreviewRequest{Action: "show", Target: "window", Label: "Notes", PID: 2000, WindowID: 44},
	})
	if err != nil {
		t.Fatalf("preview show failed: %v", err)
	}
	if pvAny.(PreviewStatus).State != PreviewStateActive {
		t.Fatalf("unexpected preview status: %+v", pvAny)
	}
}

func TestServiceEmergencyStopCancelsInFlightRevokesAndFailsClosed(t *testing.T) {
	started := make(chan struct{})
	var revokedAll atomic.Bool

	svc, _ := makeTestService(t, func(ctx context.Context, bin string, args []string, stdin []byte) (CommandResult, error) {
		if len(args) >= 2 && args[0] == "revoke" && args[1] == "--all" {
			revokedAll.Store(true)
			return CommandResult{Stdout: []byte(`{"revoked":true}`)}, nil
		}
		if len(args) >= 2 && args[0] == "call" {
			close(started)
			<-ctx.Done()
			return CommandResult{}, ctx.Err()
		}
		return CommandResult{Stdout: []byte(`{"success":true}`)}, nil
	})
	defer svc.Close()

	sc := testNativeScope("s-stop")
	svc.SetStopShortcutReady(true)
	if err := svc.AuthorizeSession(sc); err != nil {
		t.Fatal(err)
	}

	// Start a blocking in-flight cua_call.
	callDone := make(chan error, 1)
	go func() {
		_, err := svc.Handle(context.Background(), sc, protocol.NativeCall{
			SessionID: "s-stop", ProjectRoot: "/project", RunID: "r1", Capability: "computer", Action: "cua_call",
			Args: CuaCallRequest{Tool: "click", Args: map[string]any{"pid": 3000}},
		})
		callDone <- err
	}()

	<-started

	// Trigger Emergency Stop (simulating ⌘+Shift+Esc).
	stopDone := svc.EmergencyStop()

	// In-flight call must cancel immediately!
	select {
	case err := <-callDone:
		if err == nil {
			t.Fatal("expected in-flight cua_call to fail after emergency stop")
		}
	case <-time.After(time.Second):
		t.Fatal("in-flight cua_call was not canceled immediately by emergency stop")
	}

	<-stopDone

	if !revokedAll.Load() {
		t.Fatal("expected emergency stop to execute `cua-driver revoke --all`")
	}

	st := svc.Status("s-stop")
	if st.StopState != StopStateRevoked || !st.Revoked || st.Authorized {
		t.Fatalf("expected revoked fail-closed status, got %+v", st)
	}

	// Subsequent calls and re-authorization MUST be fail-closed rejected until ResetEmergencyStop().
	if err := svc.AuthorizeSession(sc); !errors.Is(err, ErrEmergencyStopped) {
		t.Fatalf("expected ErrEmergencyStopped on re-authorize before reset, got %v", err)
	}
	if _, err := svc.Handle(context.Background(), sc, protocol.NativeCall{
		SessionID: "s-stop", ProjectRoot: "/project", RunID: "r2", Capability: "computer", Action: "cua_call",
		Args: CuaCallRequest{Tool: "click", Args: map[string]any{"pid": 3000}},
	}); !errors.Is(err, ErrEmergencyStopped) {
		t.Fatalf("expected ErrEmergencyStopped on subsequent cua_call, got %v", err)
	}
	if _, err := svc.Handle(context.Background(), sc, protocol.NativeCall{
		SessionID: "s-stop", ProjectRoot: "/project", RunID: "r2", Capability: "computer", Action: "preview",
		Args: PreviewRequest{Action: "show", Target: "desktop"},
	}); !errors.Is(err, ErrEmergencyStopped) {
		t.Fatalf("expected ErrEmergencyStopped on subsequent preview(show), got %v", err)
	}

	// Explicit UI ResetEmergencyStop unlocks readiness (still requires explicit re-authorization).
	if err := svc.ResetEmergencyStop(); err != nil {
		t.Fatalf("ResetEmergencyStop failed: %v", err)
	}
	if st := svc.Status("s-stop"); st.StopState != StopStateReady || st.Authorized {
		t.Fatalf("expected ready+unauthorized after reset, got %+v", st)
	}
	if err := svc.AuthorizeSession(sc); err != nil {
		t.Fatalf("AuthorizeSession after reset failed: %v", err)
	}
}
