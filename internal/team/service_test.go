package team

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"mygo-pilot/internal/protocol"
)

func TestServiceOwnershipAndConnectionReplacement(t *testing.T) {
	s, path := fixture(t)
	_ = s.Close()
	ctx := context.Background()
	service := NewService(path)
	defer service.Close()
	runtime := &testRuntime{}
	first, err := service.Attach(ctx, runtime)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := first.Submit(ctx, "t", "worker", "c", "run", "request", Prompt{Text: "fixture"}); err != nil {
		t.Fatal(err)
	}
	competitor := NewService(path)
	defer competitor.Close()
	if _, err := competitor.Attach(ctx, runtime); !errors.Is(err, ErrInUse) {
		t.Fatal("second owner accepted", err)
	}
	store, _, err := service.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	r, err := store.Run(ctx, "t", "run")
	if err != nil || r.State != "running" {
		t.Fatal("competitor interrupted owner", r, err)
	}
	second, err := service.Attach(ctx, runtime)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := first.Submit(ctx, "t", "worker", "c", "late", "late", Prompt{Text: "late"}); err == nil {
		t.Fatal("old host accepted work")
	}
	p := runtime.prompts[0]
	if err := first.HandleEvent(protocol.Event{Type: protocol.EventSessionEnd, SessionID: p.SessionID, RunID: p.RunID, Outcome: "succeeded"}); err != nil {
		t.Fatal(err)
	}
	r, err = second.Submit(ctx, "t", "worker", "c", "retry", "request", Prompt{Text: "fixture"})
	if err != nil || r.State != "interrupted" || len(runtime.prompts) != 1 {
		t.Fatal("reconnect repeated work", r, err)
	}
	if err := service.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := second.Submit(ctx, "t", "worker", "c", "late", "late", Prompt{Text: "late"}); err == nil {
		t.Fatal("closed service accepted work")
	}
	if _, err := competitor.Attach(ctx, runtime); err != nil {
		t.Fatal("lock not released", err)
	}
}

func TestServiceProcessKillReleasesLockAndRecoversIntent(t *testing.T) {
	ctx := context.Background()
	if path := os.Getenv("MYGO_TEAM_OWNER_FIXTURE"); path != "" {
		service := NewService(path)
		if _, err := service.Attach(ctx, &testRuntime{}); err != nil {
			t.Fatal(err)
		}
		store, _, _ := service.Snapshot()
		if _, _, err := store.AcceptRun(ctx, request("crashed", "crashed")); err != nil {
			t.Fatal(err)
		}
		fmt.Println("team-owner-ready")
		var b [1]byte
		_, _ = os.Stdin.Read(b[:]) // Parent holds this pipe until killing the process.
		os.Exit(24)
	}
	s, path := fixture(t)
	_ = s.Close()
	cmd := exec.Command(os.Args[0], "-test.run=^TestServiceProcessKillReleasesLockAndRecoversIntent$")
	cmd.Env = append(os.Environ(), "MYGO_TEAM_OWNER_FIXTURE="+path)
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	scanner := bufio.NewScanner(output)
	if !scanner.Scan() || scanner.Text() != "team-owner-ready" {
		t.Fatal("child did not commit intent", scanner.Text(), scanner.Err())
	}
	service := NewService(path)
	defer service.Close()
	if _, err := service.Attach(ctx, &testRuntime{}); !errors.Is(err, ErrInUse) {
		t.Fatal("live process lock ignored", err)
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err == nil {
		t.Fatal("child was not killed")
	}
	if _, err := service.Attach(ctx, &testRuntime{}); err != nil {
		t.Fatal(err)
	}
	store, _, _ := service.Snapshot()
	r, err := store.Run(ctx, "t", "crashed")
	if err != nil || r.State != "interrupted" {
		t.Fatal("crash recovery lost intent", r, err)
	}
}

func TestServiceFailedOpenReleasesLockAndPreservesFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "broken.db")
	before := []byte("not a database")
	if err := os.WriteFile(path, before, 0600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		service := NewService(path)
		_, err := service.Attach(context.Background(), &testRuntime{})
		if err == nil || errors.Is(err, ErrInUse) {
			t.Fatal("failed open leaked lock", err)
		}
		_ = service.Close()
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(before) {
		t.Fatal("corrupt file overwritten", err)
	}
}
