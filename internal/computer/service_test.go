package computer

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"sync"
	"testing"
	"time"

	"mygo-pilot/internal/pi"
	"mygo-pilot/internal/protocol"
)

type fakeDesktop struct {
	mu          sync.Mutex
	permissions Permissions
	capture     Capture
	calls       []Input
	entered     chan struct{}
	blocked     bool
	held        bool
	releaseErr  error
	releases    int
}

func fakeBackend(t *testing.T) *fakeDesktop {
	t.Helper()
	var pngBytes bytes.Buffer
	if err := png.Encode(&pngBytes, image.NewRGBA(image.Rect(0, 0, 800, 400))); err != nil {
		t.Fatal(err)
	}
	return &fakeDesktop{permissions: Permissions{Supported: true, ScreenCapture: true, Input: true}, capture: Capture{Target: Target{ID: "display-left", Kind: "display", Name: "Left display", Bounds: Bounds{X: -400, Y: -100, Width: 400, Height: 200}}, Layout: "two-displays@2x", Focus: "window-a", Width: 800, Height: 400, PNG: pngBytes.Bytes()}}
}
func (b *fakeDesktop) Permissions(context.Context) (Permissions, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.permissions, nil
}
func (b *fakeDesktop) RequestPermission(context.Context, string) error { return nil }
func (b *fakeDesktop) Targets(context.Context) ([]Target, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return []Target{b.capture.Target}, nil
}
func (b *fakeDesktop) Capture(context.Context, string) (Capture, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.capture, nil
}
func (b *fakeDesktop) Input(ctx context.Context, c Capture, in Input) error {
	b.mu.Lock()
	if err := ValidateCapture(c, b.capture, in.Action == "key" || in.Action == "type"); err != nil {
		b.mu.Unlock()
		return err
	}
	if ctx.Err() != nil {
		b.mu.Unlock()
		return ctx.Err()
	}
	b.calls = append(b.calls, in)
	block := b.blocked
	b.held = block
	entered := b.entered
	b.mu.Unlock()
	if block {
		close(entered)
		<-ctx.Done()
		b.mu.Lock()
		b.held = false
		b.mu.Unlock()
		return ctx.Err()
	}
	return nil
}
func (b *fakeDesktop) ReleaseAll() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.releases++
	if b.releaseErr == nil {
		b.held = false
	}
	return b.releaseErr
}
func (b *fakeDesktop) Close() error  { return nil }
func scope(id string) pi.NativeScope { return pi.NativeScope{SessionID: id, ProjectRoot: "/project"} }
func call(s *Service, ctx context.Context, id, run, action string, args protocol.ComputerOperation) (protocol.ComputerResult, error) {
	v, err := s.Handle(ctx, scope(id), protocol.NativeCall{SessionID: id, ProjectRoot: "/project", RunID: run, Capability: "computer", Action: action, Args: args})
	if err != nil {
		return protocol.ComputerResult{}, err
	}
	return v.(protocol.ComputerResult), nil
}
func observe(t *testing.T, s *Service, id, run string) protocol.ComputerResult {
	t.Helper()
	r, err := call(s, context.Background(), id, run, "observe", protocol.ComputerOperation{})
	if err != nil {
		t.Fatal(err)
	}
	return r
}
func grantSession(t *testing.T, s *Service, id string) {
	t.Helper()
	if err := s.Grant(context.Background(), scope(id), "display-left"); err != nil {
		t.Fatal(err)
	}
}

func TestGrantOwnershipCoordinatesAndConsumedCaptures(t *testing.T) {
	b := fakeBackend(t)
	s := New(b)
	defer s.Close()
	if _, err := call(s, context.Background(), "a", "1", "observe", protocol.ComputerOperation{}); err == nil {
		t.Fatal("default grant was open")
	}
	if err := s.Grant(context.Background(), scope("a"), "display-left"); err == nil {
		t.Fatal("grant allowed without global stop shortcut")
	}
	s.SetStopShortcutReady(true)
	grantSession(t, s, "a")
	grantSession(t, s, "b")
	shot := observe(t, s, "a", "1")
	if shot.Width != 800 || shot.Height != 400 || shot.ImageBase64 == "" || shot.Status.OwnerSessionID != "a" {
		t.Fatalf("observation: %+v", shot.Status)
	}
	if _, err := call(s, context.Background(), "b", "2", "observe", protocol.ComputerOperation{}); err == nil {
		t.Fatal("another controller acquired desktop")
	}
	if got := s.Status("b"); got.Target != nil {
		t.Fatal("another session saw desktop target metadata")
	}
	if _, err := call(s, context.Background(), "a", "1", "click", protocol.ComputerOperation{CaptureID: shot.CaptureID, X: 200, Y: 100}); err != nil {
		t.Fatal(err)
	}
	b.mu.Lock()
	got := b.calls[0].Point
	b.mu.Unlock()
	if got != (Point{-300, -50}) {
		t.Fatalf("negative monitor/2x transform: %+v", got)
	}
	if _, err := call(s, context.Background(), "a", "1", "click", protocol.ComputerOperation{CaptureID: shot.CaptureID}); err == nil {
		t.Fatal("capture reused after input")
	}
	s.EndRun("a", "old")
	if s.Status("a").OwnerSessionID != "a" {
		t.Fatal("late completion released current controller")
	}
	s.EndRun("a", "1")
	s.mu.Lock()
	done := s.stopped
	s.mu.Unlock()
	<-done
	observe(t, s, "b", "2")
	bad := scope("b")
	bad.ProjectRoot = "/other"
	if _, err := s.Handle(context.Background(), bad, protocol.NativeCall{SessionID: "b", ProjectRoot: "/other", RunID: "2", Capability: "computer", Action: "observe", Args: protocol.ComputerOperation{}}); err == nil {
		t.Fatal("grant reused by another project")
	}
}

func TestStopCancelsHeldInputAndQueuedWorkBeforeNextGrant(t *testing.T) {
	b := fakeBackend(t)
	s := New(b)
	defer s.Close()
	s.SetStopShortcutReady(true)
	grantSession(t, s, "a")
	shot := observe(t, s, "a", "run")
	b.mu.Lock()
	b.blocked = true
	b.entered = make(chan struct{})
	entered := b.entered
	b.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	first := make(chan error, 1)
	queued := make(chan error, 1)
	go func() {
		_, err := call(s, ctx, "a", "run", "drag", protocol.ComputerOperation{CaptureID: shot.CaptureID, X: 10, Y: 20, ToX: 30, ToY: 40})
		first <- err
	}()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("input never began")
	}
	go func() { _, err := call(s, ctx, "a", "run", "observe", protocol.ComputerOperation{}); queued <- err }()
	done := s.Stop()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("stop never released native input")
	}
	if err := <-first; !errors.Is(err, context.Canceled) {
		t.Fatalf("running input not canceled: %v", err)
	}
	if err := <-queued; err == nil {
		t.Fatal("queued work ran after stop")
	}
	b.mu.Lock()
	held, releases, calls := b.held, b.releases, len(b.calls)
	b.blocked = false
	b.mu.Unlock()
	if held || releases == 0 || calls != 1 {
		t.Fatalf("stop cleanup held=%v releases=%d calls=%d", held, releases, calls)
	}
	if s.Status("a").Granted {
		t.Fatal("emergency stop retained session authority")
	}
	grantSession(t, s, "b")
	observe(t, s, "b", "next")
}

func TestPermissionRevocationAndFailedReleaseRemainClosed(t *testing.T) {
	b := fakeBackend(t)
	s := New(b)
	defer s.Close()
	s.SetStopShortcutReady(true)
	grantSession(t, s, "a")
	shot := observe(t, s, "a", "run")
	b.mu.Lock()
	b.permissions.Input = false
	b.mu.Unlock()
	if _, err := call(s, context.Background(), "a", "run", "key", protocol.ComputerOperation{CaptureID: shot.CaptureID, Key: "Enter"}); err == nil {
		t.Fatal("input permission revocation ignored")
	}
	if s.Status("a").Granted {
		t.Fatal("revoked permissions retained grant")
	}
	s.mu.Lock()
	done := s.stopped
	s.mu.Unlock()
	<-done
	b.mu.Lock()
	b.permissions.Input = true
	b.releaseErr = errors.New("cannot release native input")
	b.mu.Unlock()
	<-s.Stop()
	if s.Status("a").Error == "" {
		t.Fatal("native release failure was hidden")
	}
	if err := s.Grant(context.Background(), scope("b"), "display-left"); err == nil {
		t.Fatal("new controller admitted after failed cleanup")
	}
	b.mu.Lock()
	b.releaseErr = nil
	b.mu.Unlock()
	<-s.Stop()
	grantSession(t, s, "b")
}

func TestStaleLayoutFocusAndInvalidImageCoordinates(t *testing.T) {
	b := fakeBackend(t)
	s := New(b)
	defer s.Close()
	s.SetStopShortcutReady(true)
	grantSession(t, s, "a")
	shot := observe(t, s, "a", "1")
	b.mu.Lock()
	b.capture.Layout = "monitor unplugged"
	b.mu.Unlock()
	if _, err := call(s, context.Background(), "a", "1", "click", protocol.ComputerOperation{CaptureID: shot.CaptureID, X: 1, Y: 1}); err == nil {
		t.Fatal("stale display layout used")
	}
	shot = observe(t, s, "a", "1")
	b.mu.Lock()
	b.capture.Focus = "another-app"
	b.mu.Unlock()
	if _, err := call(s, context.Background(), "a", "1", "type", protocol.ComputerOperation{CaptureID: shot.CaptureID, Text: "private text"}); err == nil {
		t.Fatal("typing followed changed focus")
	}
	shot = observe(t, s, "a", "1")
	if _, err := call(s, context.Background(), "a", "1", "click", protocol.ComputerOperation{CaptureID: shot.CaptureID, X: 800, Y: 0}); err == nil {
		t.Fatal("out-of-image click accepted")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.calls) != 0 {
		t.Fatal("invalid input reached native execution")
	}
}

type grantRaceBackend struct {
	*fakeDesktop
	refreshing, proceed chan struct{}
}

func (b *grantRaceBackend) Targets(ctx context.Context) ([]Target, error) {
	close(b.refreshing)
	select {
	case <-b.proceed:
		return b.fakeDesktop.Targets(ctx)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
func TestStopInvalidatesPendingGrantAndHUDMustBeReady(t *testing.T) {
	b := &grantRaceBackend{fakeDesktop: fakeBackend(t), refreshing: make(chan struct{}), proceed: make(chan struct{})}
	s := New(b)
	defer s.Close()
	s.SetStopShortcutReady(true)
	granted := make(chan error, 1)
	go func() { granted <- s.Grant(context.Background(), scope("a"), "display-left") }()
	<-b.refreshing
	<-s.Stop()
	close(b.proceed)
	if err := <-granted; err == nil || s.Status("a").Granted {
		t.Fatal("late grant revived authority after stop")
	}

	other := New(fakeBackend(t))
	defer other.Close()
	other.SetStopShortcutReady(true)
	grantSession(t, other, "a")
	entered := make(chan struct{})
	released := make(chan struct{})
	other.OnControlStart = func(ctx context.Context) error {
		close(entered)
		select {
		case <-released:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	done := make(chan error, 1)
	go func() {
		_, err := call(other, context.Background(), "a", "1", "observe", protocol.ComputerOperation{})
		done <- err
	}()
	<-entered
	select {
	case <-done:
		t.Fatal("observation returned before stop panel was shown")
	default:
	}
	stopped := other.Stop()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("stop during HUD readiness: %v", err)
	}
	<-stopped
}

func TestInputCleanupFailureRevokesAndLatchesUntilExplicitStop(t *testing.T) {
	b := fakeBackend(t)
	s := New(b)
	defer s.Close()
	s.SetStopShortcutReady(true)
	grantSession(t, s, "a")
	shot := observe(t, s, "a", "1")
	b.mu.Lock()
	b.capture.Focus = "changed"
	b.releaseErr = errors.New("release failed")
	b.mu.Unlock()
	if _, err := call(s, context.Background(), "a", "1", "key", protocol.ComputerOperation{CaptureID: shot.CaptureID, Key: "Enter"}); err == nil {
		t.Fatal("native rejection hidden")
	}
	if st := s.Status("a"); st.Error == "" || st.Granted || st.OwnerSessionID != "" {
		t.Fatalf("unsafe cleanup status: %+v", st)
	}
	if err := s.Grant(context.Background(), scope("b"), "display-left"); err == nil {
		t.Fatal("failed cleanup admitted another controller")
	}
	b.mu.Lock()
	b.releaseErr = nil
	b.mu.Unlock()
	<-s.Stop()
	grantSession(t, s, "b")
}
