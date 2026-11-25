package computer

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

type recordedCmd struct {
	Bin   string
	Args  []string
	Stdin string
}

type mockRunner struct {
	mu   sync.Mutex
	cmds []recordedCmd
	fn   func(ctx context.Context, bin string, args []string, stdin []byte) (CommandResult, error)
}

func (m *mockRunner) Run(ctx context.Context, bin string, args []string, stdin []byte) (CommandResult, error) {
	m.mu.Lock()
	m.cmds = append(m.cmds, recordedCmd{
		Bin:   bin,
		Args:  append([]string(nil), args...),
		Stdin: string(stdin),
	})
	fn := m.fn
	m.mu.Unlock()
	if fn == nil {
		return CommandResult{}, nil
	}
	return fn(ctx, bin, args, stdin)
}

func (m *mockRunner) Commands() []recordedCmd {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]recordedCmd(nil), m.cmds...)
}

func createFakeDriverBinary(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDriverBinaryDiscoveryPriorityAndCacheInvalidation(t *testing.T) {
	tmp := t.TempDir()
	dataDir := filepath.Join(tmp, ".sable-test")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}

	envBin := createFakeDriverBinary(t, filepath.Join(tmp, "env", "cua-driver"))
	cfgBin1 := createFakeDriverBinary(t, filepath.Join(tmp, "cfg1", "cua-driver"))
	cfgBin2 := createFakeDriverBinary(t, filepath.Join(tmp, "cfg2", "cua-driver"))
	defaultBin := createFakeDriverBinary(t, filepath.Join(tmp, "Applications", "CuaDriver.app", "Contents", "MacOS", "cua-driver"))
	pathBin := createFakeDriverBinary(t, filepath.Join(tmp, "pathbin", "cua-driver"))

	envVars := map[string]string{}
	d := NewDriver(DriverOptions{
		DataDir:      dataDir,
		GOOS:         "darwin",
		EnvLookup:    func(k string) string { return envVars[k] },
		DefaultPaths: []string{defaultBin},
		LookPath:     func(name string) (string, error) { return pathBin, nil },
	})

	// 1. Env override wins.
	envVars["SABLE_CUA_DRIVER_PATH"] = envBin
	got, src, err := d.ResolveBinary()
	if err != nil || got != envBin || src != "env" {
		t.Fatalf("env override: got (%q, %q, %v), want (%q, env, nil)", got, src, err, envBin)
	}

	// Reject non-cua-driver basename in env override.
	envVars["SABLE_CUA_DRIVER_PATH"] = "/bin/sh"
	if _, _, err := d.ResolveBinary(); err == nil {
		t.Fatal("expected invalid basename in env override to fail")
	}

	// 2. computer-use.md config wins over default & PATH.
	delete(envVars, "SABLE_CUA_DRIVER_PATH")
	cfgPath := filepath.Join(dataDir, "computer-use.md")
	if err := os.WriteFile(cfgPath, []byte("---\ndriver_path: "+cfgBin1+"\n---\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, src, err = d.ResolveBinary()
	if err != nil || got != cfgBin1 || src != "config" {
		t.Fatalf("config resolve: got (%q, %q, %v), want (%q, config, nil)", got, src, err, cfgBin1)
	}

	// Updating computer-use.md (changing size/mtime/ctime) invalidates cache automatically.
	if err := os.WriteFile(cfgPath, []byte("driver_path: \""+cfgBin2+"\"\n# extra bytes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, src, err = d.ResolveBinary()
	if err != nil || got != cfgBin2 || src != "config" {
		t.Fatalf("config cache invalidation: got (%q, %q, %v), want (%q, config, nil)", got, src, err, cfgBin2)
	}

	// Invalid basename in computer-use.md falls through to platform default.
	if err := os.WriteFile(cfgPath, []byte("driver_path: /usr/bin/python3\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, src, err = d.ResolveBinary()
	if err != nil || got != defaultBin || src != "default" {
		t.Fatalf("default fallback: got (%q, %q, %v), want (%q, default, nil)", got, src, err, defaultBin)
	}
	if bundle := deriveBundlePath(got); !strings.HasSuffix(bundle, "CuaDriver.app") {
		t.Fatalf("deriveBundlePath(%q) = %q", got, bundle)
	}

	// Removing default falls through to PATH.
	if err := os.Remove(defaultBin); err != nil {
		t.Fatal(err)
	}
	got, src, err = d.ResolveBinary()
	if err != nil || got != pathBin || src != "path" {
		t.Fatalf("PATH fallback: got (%q, %q, %v), want (%q, path, nil)", got, src, err, pathBin)
	}
}

func TestDriverDetectInstallationAndUpdateCheck(t *testing.T) {
	tmp := t.TempDir()
	bin := createFakeDriverBinary(t, filepath.Join(tmp, "CuaDriver.app", "Contents", "MacOS", "cua-driver"))

	runner := &mockRunner{}
	d := NewDriver(DriverOptions{
		Runner:       runner,
		DataDir:      filepath.Join(tmp, ".sable-test"),
		GOOS:         "darwin",
		EnvLookup:    func(string) string { return "" },
		DefaultPaths: []string{bin},
		LookPath:     func(string) (string, error) { return "", os.ErrNotExist },
	})

	runner.fn = func(ctx context.Context, b string, args []string, stdin []byte) (CommandResult, error) {
		if len(args) == 1 && args[0] == "--version" {
			return CommandResult{Stdout: []byte("cua-driver 0.17.0\n")}, nil
		}
		if len(args) >= 2 && args[0] == "check-update" {
			// Include noisy WARN log lines before JSON payload to test extraction.
			return CommandResult{
				Stdout: []byte("WARN proxy warning\n{\"current_version\":\"0.17.0\",\"latest_version\":\"0.59.3\",\"update_available\":true,\"release_notes_url\":\"https://github.com/trycua/cua/releases/tag/v0.59.3\",\"source\":\"github_releases\"}\n"),
			}, nil
		}
		return CommandResult{}, errors.New("unexpected command")
	}

	inst := d.DetectInstallation(context.Background())
	if inst.Status != InstallStatusInstalled || inst.Version != "0.17.0" || !strings.HasSuffix(inst.BundlePath, "CuaDriver.app") {
		t.Fatalf("unexpected installation: %+v", inst)
	}

	upd, err := d.CheckUpdate(context.Background(), true)
	if err != nil {
		t.Fatalf("CheckUpdate error: %v", err)
	}
	if !upd.UpdateAvailable || upd.CurrentVersion != "0.17.0" || upd.LatestVersion != "0.59.3" {
		t.Fatalf("unexpected update info: %+v", upd)
	}
	// Verify --no-cache was passed.
	cmds := runner.Commands()
	last := cmds[len(cmds)-1]
	if strings.Join(last.Args, " ") != "check-update --json --no-cache" {
		t.Fatalf("unexpected check-update args: %v", last.Args)
	}

	// Bad version output -> needs_attention.
	runner.fn = func(ctx context.Context, b string, args []string, stdin []byte) (CommandResult, error) {
		return CommandResult{Stdout: []byte("something-else 1.0\n")}, nil
	}
	inst = d.DetectInstallation(context.Background())
	if inst.Status != InstallStatusNeedsAttention {
		t.Fatalf("expected needs_attention for bad version output, got %+v", inst)
	}

	// Daily jitter bounds: 22h .. 26h.
	if min := NextDailyUpdateDelay(0); min != 22*time.Hour {
		t.Fatalf("min jitter = %v, want 22h", min)
	}
	if max := NextDailyUpdateDelay(1); max != 26*time.Hour {
		t.Fatalf("max jitter = %v, want 26h", max)
	}
}

func TestDriverDualIdentityPermissions(t *testing.T) {
	tmp := t.TempDir()
	bin := createFakeDriverBinary(t, filepath.Join(tmp, "CuaDriver.app", "Contents", "MacOS", "cua-driver"))
	runner := &mockRunner{
		fn: func(ctx context.Context, b string, args []string, stdin []byte) (CommandResult, error) {
			if strings.Join(args, " ") == "permissions status --json" {
				return CommandResult{Stdout: []byte(`{
					"accessibility": true,
					"screen_recording": false,
					"direct_capture_status": "not_checked",
					"source": {
						"attribution": "driver-daemon",
						"bundle_id": "com.trycua.driver",
						"executable": "/Applications/CuaDriver.app/Contents/MacOS/cua-driver"
					}
				}`)}, nil
			}
			return CommandResult{}, errors.New("unexpected")
		},
	}

	d := NewDriver(DriverOptions{
		Runner:       runner,
		DataDir:      filepath.Join(tmp, ".sable-test"),
		GOOS:         "darwin",
		EnvLookup:    func(string) string { return "" },
		DefaultPaths: []string{bin},
		LookPath:     func(string) (string, error) { return "", os.ErrNotExist },
		SablePermissionProbe: func(context.Context) SablePermissions {
			// Sable only tracks Screen Recording (never Accessibility).
			return SablePermissions{
				Supported:       true,
				ScreenRecording: PermGranted,
				BundleID:        "com.sable.app",
				BundlePath:      "/Applications/Sable.app",
			}
		},
	})

	dual := d.DualPermissions(context.Background())
	if dual.Sable.ScreenRecording != PermGranted || dual.Sable.BundleID != "com.sable.app" {
		t.Fatalf("unexpected Sable permissions: %+v", dual.Sable)
	}
	if !dual.Driver.Installed || dual.Driver.Accessibility != PermGranted || dual.Driver.ScreenRecording != PermDenied || dual.Driver.BundleID != "com.trycua.driver" {
		t.Fatalf("unexpected Driver permissions: %+v", dual.Driver)
	}

	// Verify string `"unknown"` values when daemon is stopped.
	runner.fn = func(ctx context.Context, b string, args []string, stdin []byte) (CommandResult, error) {
		return CommandResult{Stdout: []byte(`{"accessibility":"unknown","screen_recording":"unknown"}`)}, nil
	}
	dp := d.DriverPermissions(context.Background())
	if dp.Accessibility != PermUnknown || dp.ScreenRecording != PermUnknown {
		t.Fatalf("expected unknown permission states, got %+v", dp)
	}
}

func TestDriverCallErrorClassificationENOENTRetryAndSelfTargetGuard(t *testing.T) {
	tmp := t.TempDir()
	bin1 := createFakeDriverBinary(t, filepath.Join(tmp, "bin1", "cua-driver"))
	bin2 := createFakeDriverBinary(t, filepath.Join(tmp, "bin2", "cua-driver"))
	cfgPath := filepath.Join(tmp, ".sable-test", "computer-use.md")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte("driver_path: "+bin1+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	calls := 0
	runner := &mockRunner{}
	self := SelfIdentity{PID: 4242, BundleIDs: []string{"com.sable.app", "com.sable.app.dev"}}
	d := NewDriver(DriverOptions{
		Runner:       runner,
		DataDir:      filepath.Dir(cfgPath),
		GOOS:         "darwin",
		EnvLookup:    func(string) string { return "" },
		DefaultPaths: []string{bin2},
		LookPath:     func(string) (string, error) { return "", os.ErrNotExist },
		Self:         &self,
	})

	// 1. Self-targeting guard blocks own PID, own bundle ID, and nested run_steps.
	if _, err := d.Call(context.Background(), "click", map[string]any{"pid": 4242, "x": 10, "y": 20}); !errors.Is(err, ErrSelfTarget) {
		t.Fatalf("expected ErrSelfTarget for own PID, got %v", err)
	}
	if _, err := d.Call(context.Background(), "launch_app", map[string]any{"bundle_id": "COM.SABLE.APP.DEV"}); !errors.Is(err, ErrSelfTarget) {
		t.Fatalf("expected ErrSelfTarget for own bundle ID, got %v", err)
	}
	if _, err := d.Call(context.Background(), "run_steps", map[string]any{
		"steps": []any{
			map[string]any{"tool": "click", "args": map[string]any{"pid": 4242}},
		},
	}); !errors.Is(err, ErrSelfTarget) {
		t.Fatalf("expected ErrSelfTarget for nested run_steps, got %v", err)
	}
	if len(runner.Commands()) != 0 {
		t.Fatalf("self-targeted calls must never invoke subprocess, got %d calls", len(runner.Commands()))
	}

	// 2. ENOENT invalidates cache and retries once with newly resolved binary.
	runner.fn = func(ctx context.Context, bin string, args []string, stdin []byte) (CommandResult, error) {
		calls++
		if calls == 1 {
			_ = os.Remove(bin1)
			return CommandResult{ExitCode: -1}, syscall.ENOENT
		}
		return CommandResult{Stdout: []byte(`{"success":true,"capture_id":"cap-99","landed_on_target":true}`)}, nil
	}
	res, err := d.Call(context.Background(), "click", map[string]any{"pid": 9999, "x": 5, "y": 5})
	if err != nil {
		t.Fatalf("ENOENT retry failed: %v", err)
	}
	if calls != 2 || res.CaptureID != "cap-99" {
		t.Fatalf("expected 2 attempts and capture_id=cap-99, got calls=%d res=%+v", calls, res)
	}

	// 3. Test all 8 error classifications.
	cases := []struct {
		name     string
		res      CommandResult
		runErr   error
		wantCode DriverErrorCode
	}{
		{
			name:     "permission_denied",
			res:      CommandResult{Stdout: []byte(`{"isError":true,"error":"Accessibility permission not granted"}`)},
			wantCode: ErrCodePermissionDenied,
		},
		{
			name:     "window_unavailable",
			res:      CommandResult{Stdout: []byte(`{"success":false,"code":"window_id_not_found","error":"window closed"}`)},
			wantCode: ErrCodeWindowUnavailable,
		},
		{
			name:     "action_not_landed",
			res:      CommandResult{Stdout: []byte(`{"success":true,"landed_on_target":false,"error":"click missed window"}`)},
			wantCode: ErrCodeActionNotLanded,
		},
		{
			name:     "timeout",
			runErr:   context.DeadlineExceeded,
			wantCode: ErrCodeTimeout,
		},
		{
			name:     "canceled",
			runErr:   context.Canceled,
			wantCode: ErrCodeCanceled,
		},
		{
			name:     "invalid_args",
			res:      CommandResult{Stdout: []byte(`{"isError":true,"error":"invalid_arg: missing required field x"}`)},
			wantCode: ErrCodeInvalidArgs,
		},
		{
			name:     "execution_failed",
			res:      CommandResult{ExitCode: 1, Stderr: []byte("daemon crashed unexpectedly")},
			runErr:   errors.New("exit status 1"),
			wantCode: ErrCodeExecutionFailed,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runner.fn = func(ctx context.Context, bin string, args []string, stdin []byte) (CommandResult, error) {
				return tc.res, tc.runErr
			}
			_, err := d.Call(context.Background(), "click", map[string]any{"pid": 1234})
			var derr *DriverError
			if !errors.As(err, &derr) {
				t.Fatalf("expected *DriverError, got %T: %v", err, err)
			}
			if derr.Code != tc.wantCode {
				t.Fatalf("got code %q, want %q (err=%v)", derr.Code, tc.wantCode, err)
			}
		})
	}

	// Verify JSON payload formatting for RevokeAll.
	runner.fn = func(ctx context.Context, bin string, args []string, stdin []byte) (CommandResult, error) {
		return CommandResult{Stdout: []byte(`{"revoked":true}`)}, nil
	}
	if err := d.RevokeAll(context.Background()); err != nil {
		t.Fatalf("RevokeAll failed: %v", err)
	}
	lastCmd := runner.Commands()[len(runner.Commands())-1]
	if strings.Join(lastCmd.Args, " ") != "revoke --all" {
		t.Fatalf("unexpected revoke args: %v", lastCmd.Args)
	}

	// Verify Windows passes JSON via stdin instead of argv.
	winBin := createFakeDriverBinary(t, filepath.Join(tmp, "win", "cua-driver.exe"))
	var capturedStdin string
	var capturedArgs []string
	winDriver := NewDriver(DriverOptions{
		Runner: &mockRunner{
			fn: func(ctx context.Context, bin string, args []string, stdin []byte) (CommandResult, error) {
				capturedArgs = args
				capturedStdin = string(stdin)
				return CommandResult{Stdout: []byte(`{"success":true}`)}, nil
			},
		},
		GOOS:         "windows",
		EnvLookup:    func(k string) string { return "" },
		DefaultPaths: []string{winBin},
		LookPath:     func(string) (string, error) { return "", os.ErrNotExist },
	})
	// Use a Windows-style path check only via mock Stat.
	winDriver.stat = func(string) (os.FileInfo, error) { return os.Stat(winBin) }
	winDriver.defaultPaths = []string{`C:\Programs\Cua\cua-driver.exe`}
	if _, err := winDriver.Call(context.Background(), "type_text", map[string]any{"text": "hello \"world\""}); err != nil {
		t.Fatalf("windows call failed: %v", err)
	}
	if strings.Join(capturedArgs, " ") != "call type_text -" {
		t.Fatalf("expected stdin args on windows, got %v", capturedArgs)
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(capturedStdin), &decoded); err != nil || decoded["text"] != `hello "world"` {
		t.Fatalf("unexpected windows stdin JSON: %q", capturedStdin)
	}
}
