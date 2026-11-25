package app

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/chat"
	"mygo-pilot/internal/computer"
	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/theme"
)

type computerUIBackend struct {
	mu      sync.Mutex
	target  computer.Target
	capture computer.Capture
	inputs  int
}

func (b *computerUIBackend) Permissions(context.Context) (computer.Permissions, error) {
	return computer.Permissions{Supported: true, ScreenCapture: true, Input: true}, nil
}
func (b *computerUIBackend) RequestPermission(context.Context, string) error { return nil }
func (b *computerUIBackend) Targets(context.Context) ([]computer.Target, error) {
	return []computer.Target{b.target}, nil
}
func (b *computerUIBackend) Capture(context.Context, string) (computer.Capture, error) {
	return b.capture, nil
}
func (b *computerUIBackend) Input(context.Context, computer.Capture, computer.Input) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.inputs++
	return nil
}
func (b *computerUIBackend) ReleaseAll() error { return nil }
func (b *computerUIBackend) Close() error      { return nil }
func computerTestApp(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	a := newDialogTestApp()
	a.nav = "computer"
	target := computer.Target{ID: "screen", Name: "测试显示器", Kind: "display", Bounds: computer.Bounds{Width: 800, Height: 600}}
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 80, 60))); err != nil {
		t.Fatal(err)
	}
	b := &computerUIBackend{target: target, capture: computer.Capture{Target: target, Width: 80, Height: 60, PNG: data.Bytes(), Layout: "layout", Focus: "window"}}
	a.desktop = computer.New(b)
	a.desktop.SetStopShortcutReady(true)
	t.Cleanup(func() { a.desktop.Close() })
	a.sessionManager = chat.NewManager(nil, a.newChat, func(fn func()) { fn() })
	a.chat = a.sessionManager.Open(t.TempDir(), "current", nil)
	tt := ui.NewTester(a.view, theme.WindowWidth, theme.WindowHeight)
	tt.Frame()
	return a, tt
}
func waitComputerUI(t *testing.T, a *App, tt *ui.Tester) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for a.computerRead().busy {
		if time.Now().After(deadline) {
			t.Fatal("computer UI did not settle")
		}
		time.Sleep(time.Millisecond)
	}
	tt.Frame()
	if err := a.computerRead().err; err != "" {
		t.Fatal(err)
	}
}
func TestUIComputerPreviewGrantSwitchAndStop(t *testing.T) {
	a, tt := computerTestApp(t)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click("computer-refresh")
	waitComputerUI(t, a, tt)
	click("computer-target-screen")
	click("computer-preview")
	waitComputerUI(t, a, tt)
	if a.desktop.Status("current").Granted {
		t.Fatal("preview granted Agent authority")
	}
	if a.computerRead().preview == nil {
		t.Fatal("preview missing")
	}
	click("computer-grant")
	waitComputerUI(t, a, tt)
	if !a.desktop.Status("current").Granted {
		t.Fatal("grant not bound to current session")
	}
	scope := a.computerScope()
	if _, err := a.desktop.Handle(context.Background(), scope, protocol.NativeCall{Capability: "computer", Action: "observe", SessionID: scope.SessionID, ProjectRoot: scope.ProjectRoot, RunID: "run", Args: protocol.ComputerOperation{}}); err != nil {
		t.Fatal(err)
	}
	a.chat = a.sessionManager.Open(scope.ProjectRoot, "other", nil)
	tt.Frame()
	if a.desktop.Status("other").Granted {
		t.Fatal("switch transferred grant")
	}
	if a.desktop.Status("").OwnerSessionID != "current" {
		t.Fatal("switch changed controller")
	}
	click("computer-stop")
	<-a.desktop.Stop()
	if a.desktop.Status("current").Granted || a.desktop.Status("").OwnerSessionID != "" {
		t.Fatal("stop did not revoke authority")
	}
}
func TestUIComputerHistoryCannotGrant(t *testing.T) {
	a, tt := computerTestApp(t)
	a.chat = a.sessionManager.Inspect(a.chat.ProjectRoot(), "history")
	tt.Frame()
	if a.chat.CanControlComputer() {
		t.Fatal("history writable")
	}
	if err := tt.Click("computer-refresh"); err != nil {
		t.Fatal(err)
	}
	waitComputerUI(t, a, tt)
	if err := tt.Click("computer-target-screen"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// Tester clicks a disabled button without invoking its handler.
	_ = tt.Click("computer-grant")
	if a.computerRead().busy || a.desktop.Status("history").Granted {
		t.Fatal("history created a grant")
	}
}

func TestUIComputerManyTargetsKeepActionsReachableAndHUDStops(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprint(dark), func(t *testing.T) {
			a, _ := computerTestApp(t)
			targets := make([]computer.Target, 20)
			for i := range targets {
				targets[i] = computer.Target{ID: fmt.Sprint(i), Name: fmt.Sprintf("测试窗口 %d · 长标题布局与选择验证", i), Kind: "window", Bounds: computer.Bounds{Width: 800, Height: 600}}
			}
			a.computerWrite(func(v *computerPageState) {
				v.loaded = true
				v.permissions = computer.Permissions{Supported: true, ScreenCapture: true, Input: true}
				v.targets = targets
			})
			tt := ui.NewTester(a.view, theme.WindowMinWidth, theme.WindowMinHigh)
			tt.SetDark(dark)
			tt.Frame()
			list, ok := tt.Find("computer-target-list")
			if !ok {
				t.Fatal("target list missing")
			}
			tt.Scroll(list.X+list.W/2, list.Y+list.H/2, 0, 2000)
			tt.Frame()
			if err := tt.Click("computer-target-19"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if a.computerRead().selected != "19" {
				t.Fatal("scrolling did not select final target")
			}
			tt.Scroll(float32(theme.WindowMinWidth)-theme.Space2, float32(theme.WindowMinHigh)/2, 0, 2000)
			tt.Frame()
			for _, label := range []string{"computer-preview", "computer-grant", "computer-revoke"} {
				r, ok := tt.Find(label)
				if !ok || r.X < 0 || r.Y < 0 || r.X+r.W > float32(theme.WindowMinWidth) || r.Y+r.H > float32(theme.WindowMinHigh) {
					t.Fatalf("%s clipped: %+v", label, r)
				}
			}
			if dir := os.Getenv("PILOT_COMPUTER_PREVIEWS"); dir != "" {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				writeBotIdentityPNG(t, filepath.Join(dir, fmt.Sprintf("computer-%v.png", dark)), tt.Image())
			}

			if err := a.desktop.Grant(context.Background(), a.computerScope(), "screen"); err != nil {
				t.Fatal(err)
			}
			scope := a.computerScope()
			if _, err := a.desktop.Handle(context.Background(), scope, protocol.NativeCall{Capability: "computer", Action: "observe", SessionID: scope.SessionID, ProjectRoot: scope.ProjectRoot, RunID: "hud", Args: protocol.ComputerOperation{}}); err != nil {
				t.Fatal(err)
			}
			hud := ui.NewTester(a.computerHUDView, theme.ComputerHUDWidth, theme.ComputerHUDHeight)
			hud.SetDark(dark)
			hud.Frame()
			if dir := os.Getenv("PILOT_COMPUTER_PREVIEWS"); dir != "" {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				writeBotIdentityPNG(t, filepath.Join(dir, fmt.Sprintf("computer-hud-%v.png", dark)), hud.Image())
			}
			if err := hud.Click("computer-global-stop"); err != nil {
				t.Fatal(err)
			}
			<-a.desktop.Stop()
			if a.desktop.Status(scope.SessionID).Granted {
				t.Fatal("HUD stop retained grant")
			}
		})
	}
}
