package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"sable/internal/chat"
	"sable/internal/computer"
	"sable/internal/protocol"
	"sable/internal/theme"
)

type fakeDriverRunner struct{}

func (fakeDriverRunner) Run(_ context.Context, _ string, args []string, _ []byte) (computer.CommandResult, error) {
	if len(args) > 0 && args[0] == "--version" {
		return computer.CommandResult{Stdout: []byte("cua-driver 0.4.2\n")}, nil
	}
	if len(args) > 0 && args[0] == "permissions" {
		out, _ := json.Marshal(map[string]any{
			"accessibility":   "granted",
			"screenRecording": "granted",
		})
		return computer.CommandResult{Stdout: out}, nil
	}
	out, _ := json.Marshal(map[string]any{
		"ok":      true,
		"windows": []any{map[string]any{"id": 101, "title": "Editor", "ownerName": "TextEdit", "ownerPid": 1234}},
	})
	return computer.CommandResult{Stdout: out}, nil
}

func computerTestApp(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	tmp := t.TempDir()
	bin := filepath.Join(tmp, "CuaDriver.app", "Contents", "MacOS", "cua-driver")
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	self := computer.SelfIdentity{PID: 9999, BundleIDs: []string{"com.sable.test"}}
	driver := computer.NewDriver(computer.DriverOptions{
		Runner:       fakeDriverRunner{},
		DataDir:      filepath.Join(tmp, ".sable-test"),
		GOOS:         "darwin",
		EnvLookup:    func(string) string { return "" },
		DefaultPaths: []string{bin},
		LookPath:     func(string) (string, error) { return "", os.ErrNotExist },
		Self:         &self,
		SablePermissionProbe: func(context.Context) computer.SablePermissions {
			return computer.SablePermissions{Supported: true, ScreenRecording: computer.PermGranted, BundleID: "com.sable.test"}
		},
	})
	a := newDialogTestApp()
	a.nav = "computer"
	a.desktop = computer.NewService(computer.ServiceOptions{Driver: driver})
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

func TestUIComputerRefreshGrantSwitchAndStop(t *testing.T) {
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
	if a.desktop.Status("current").Authorized {
		t.Fatal("refresh granted Agent authority")
	}
	if a.computerRead().driver.Status != computer.InstallStatusInstalled {
		t.Fatalf("driver status = %q, want installed", a.computerRead().driver.Status)
	}
	click("computer-grant")
	waitComputerUI(t, a, tt)
	if !a.desktop.Status("current").Authorized {
		t.Fatal("grant not bound to current session")
	}
	scope := a.computerScope()
	if _, err := a.desktop.Handle(context.Background(), scope, protocol.NativeCall{
		Capability:  "computer",
		Action:      "cua_call",
		SessionID:   scope.SessionID,
		ProjectRoot: scope.ProjectRoot,
		RunID:       "run",
		Args:        map[string]any{"tool": "list_windows"},
	}); err != nil {
		t.Fatal(err)
	}
	a.chat = a.sessionManager.Open(scope.ProjectRoot, "other", nil)
	tt.Frame()
	if a.desktop.Status("other").Authorized {
		t.Fatal("switch transferred grant")
	}
	if !a.desktop.Status("current").Authorized {
		t.Fatal("switch revoked original session grant")
	}
	click("computer-stop")
	<-a.desktop.Stop()
	if a.desktop.Status("current").Authorized || !a.desktop.Status("").Revoked {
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
	// Tester clicks a disabled button without invoking its handler.
	_ = tt.Click("computer-grant")
	if a.computerRead().busy || a.desktop.Status("history").Authorized {
		t.Fatal("history created a grant")
	}
}

func TestUIComputerOnboardingAndHUDStops(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprint(dark), func(t *testing.T) {
			a, _ := computerTestApp(t)
			tt := ui.NewTester(a.view, desktopRegressionWidth, desktopRegressionHeight)
			tt.SetDark(dark)
			tt.Frame()
			if err := tt.Click("computer-onboarding-toggle"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !a.computerRead().onboarding {
				t.Fatal("onboarding toggle did not open guidance card")
			}

			scope := a.computerScope()
			if err := a.desktop.AuthorizeSession(scope); err != nil {
				t.Fatal(err)
			}
			if _, err := a.desktop.Handle(context.Background(), scope, protocol.NativeCall{
				Capability:  "computer",
				Action:      "cua_call",
				SessionID:   scope.SessionID,
				ProjectRoot: scope.ProjectRoot,
				RunID:       "hud",
				Args:        map[string]any{"tool": "list_windows"},
			}); err != nil {
				t.Fatal(err)
			}
			hud := ui.NewTester(a.computerHUDView, theme.ComputerHUDWidth, theme.ComputerHUDHeight)
			hud.SetDark(dark)
			hud.Frame()
			if err := hud.Click("computer-global-stop"); err != nil {
				t.Fatal(err)
			}
			<-a.desktop.Stop()
			if a.desktop.Status(scope.SessionID).Authorized {
				t.Fatal("HUD stop retained grant")
			}
		})
	}
}

func TestComputerHUDStartsInsideDisplayTopRight(t *testing.T) {
	for _, work := range []mygo.Rectangle{
		{X: 0, Y: 38, Width: 1512, Height: 900},
		{X: -1920, Y: -500, Width: 1920, Height: 1040},
	} {
		origin := computerHUDOrigin(work)
		if origin.Y-work.Y != int(theme.Space4) || work.X+work.Width-origin.X-theme.ComputerHUDWidth != int(theme.Space4) {
			t.Errorf("work area %+v placed floating preview at %+v", work, origin)
		}
	}
}
