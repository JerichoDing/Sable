package team

import (
	"context"
	"database/sql"
	"errors"
	"mygo-pilot/internal/testutil"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
)

func TestCommittedRunSurvivesProcessExit(t *testing.T) {
	ctx := context.Background()
	if path := os.Getenv("MYGO_TEAM_CRASH_FIXTURE"); path != "" {
		s, err := Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.AcceptRun(ctx, request("crash-run", "crash-request")); err != nil {
			t.Fatal(err)
		}
		os.Exit(23) // Exit without Close/checkpoint, after committing intent.
	}
	s, path := fixture(t)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestCommittedRunSurvivesProcessExit$")
	cmd.Env = append(os.Environ(), "MYGO_TEAM_CRASH_FIXTURE="+path)
	output, err := cmd.CombinedOutput()
	var exited *exec.ExitError
	if !errors.As(err, &exited) || exited.ExitCode() != 23 {
		t.Fatalf("child did not reach crash boundary: %v %s", err, output)
	}
	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if err := reopened.RecoverInterrupted(ctx, "t"); err != nil {
		t.Fatal(err)
	}
	r, reused, err := reopened.AcceptRun(ctx, request("fresh-id", "crash-request"))
	if err != nil || !reused || r.ID != "crash-run" || r.State != "interrupted" {
		t.Fatalf("crash recovery: %+v %v %v", r, reused, err)
	}
}

func fixture(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "team.db")
	s, err := openWithCredentials(context.Background(), path, migrationV2, &testutil.Credentials{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if err = s.Bootstrap(context.Background(), "t", "Team", "main", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if err = s.AddBot(context.Background(), "t", "main", "worker", "Worker"); err != nil {
		t.Fatal(err)
	}
	if err = s.CreateContext(context.Background(), "t", "main", "worker", "c"); err != nil {
		t.Fatal(err)
	}
	return s, path
}
func request(id, key string) RunRequest {
	return RunRequest{Team: "t", Actor: "worker", Context: "c", ID: id, Request: key, Payload: []byte(`{"text":"hello","options":{"b":2,"a":1}}`)}
}

func TestRunConcurrentDedupAcrossConnections(t *testing.T) {
	s, path := fixture(t)
	ctx := context.Background()
	other, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	var wg sync.WaitGroup
	results := make(chan error, 16)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			store := s
			if i%2 == 0 {
				store = other
			}
			r, _, err := store.AcceptRun(ctx, request("run", "key"))
			if err == nil && r.ID != "run" {
				err = errors.New("changed identity")
			}
			results <- err
		}(i)
	}
	wg.Wait()
	close(results)
	for err := range results {
		if err != nil {
			t.Fatal(err)
		}
	}
	retry := request("different-id", "key")
	retry.Payload = []byte(`{ "options": {"a":1, "b":2}, "text":"hello" }`)
	if r, reused, err := s.AcceptRun(ctx, retry); err != nil || !reused || r.ID != "run" {
		t.Fatalf("canonical retry: %+v %v %v", r, reused, err)
	}
	retry.Payload = []byte(`{"text":"different"}`)
	if _, _, err := s.AcceptRun(ctx, retry); !errors.Is(err, ErrConflict) {
		t.Fatal("payload conflict accepted", err)
	}
	if _, _, err := s.AcceptRun(ctx, request("second", "second")); err == nil {
		t.Fatal("second context consumer accepted")
	}
	var n int
	if err := s.db.QueryRow("SELECT count(*) FROM audit WHERE action='accept_run'").Scan(&n); err != nil || n != 1 {
		t.Fatal("duplicate audit", n, err)
	}
}

func TestTerminalTransactionRollbackReplayAndGeneration(t *testing.T) {
	s, _ := fixture(t)
	ctx := context.Background()
	r, _, err := s.AcceptRun(ctx, request("run", "key"))
	if err != nil {
		t.Fatal(err)
	}
	e := RunEvent{Team: "t", Run: r.ID, Generation: r.Generation, Sequence: 1, State: "running"}
	if err = s.RecordEvent(ctx, e); err != nil {
		t.Fatal(err)
	}
	e.Sequence = 2
	e.State = "succeeded"
	e.Messages = []MessageRef{{ID: "m", Role: "invalid", SDKEntry: "entry"}}
	if err = s.RecordEvent(ctx, e); err == nil {
		t.Fatal("invalid ledger accepted")
	}
	r, err = s.Run(ctx, "t", "run")
	if err != nil || r.State != "running" {
		t.Fatal("partial terminal commit", r, err)
	}
	e.Messages[0].Role = "assistant"
	e.Generation++
	if err = s.RecordEvent(ctx, e); !errors.Is(err, ErrConflict) {
		t.Fatal("stale binding accepted", err)
	}
	e.Generation--
	e.Sequence = 3
	if err = s.RecordEvent(ctx, e); !errors.Is(err, ErrConflict) {
		t.Fatal("event gap accepted", err)
	}
	e.Sequence = 2
	if err = s.RecordEvent(ctx, e); err != nil {
		t.Fatal(err)
	}
	if err = s.RecordEvent(ctx, e); err != nil {
		t.Fatal("terminal replay failed", err)
	}
	e.Messages[0].SDKEntry = "other"
	if err = s.RecordEvent(ctx, e); !errors.Is(err, ErrConflict) {
		t.Fatal("conflicting replay accepted", err)
	}
	e.Sequence = 3
	e.State = "running"
	e.Messages = nil
	if err = s.RecordEvent(ctx, e); err == nil {
		t.Fatal("terminal reopened")
	}
}

func TestRecoveryBackupAndAuthorization(t *testing.T) {
	s, path := fixture(t)
	ctx := context.Background()
	if err := s.AddBot(ctx, "t", "worker", "bad", "bad"); !errors.Is(err, ErrForbidden) {
		t.Fatal("member escalated", err)
	}
	q := request("run", "key")
	q.Actor = "unknown"
	if _, _, err := s.AcceptRun(ctx, q); !errors.Is(err, ErrForbidden) {
		t.Fatal("unknown actor accepted", err)
	}
	if err := s.CreateContext(ctx, "t", "main", "missing", "orphan"); err == nil {
		t.Fatal("missing Bot accepted")
	}
	var n int
	s.db.QueryRow("SELECT count(*) FROM conversations WHERE id='orphan'").Scan(&n)
	if n != 0 {
		t.Fatal("partial context persisted")
	}
	if _, _, err := s.AcceptRun(ctx, request("run", "key")); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if err = reopened.RecoverInterrupted(ctx, "t"); err != nil {
		t.Fatal(err)
	}
	if r, reused, err := reopened.AcceptRun(ctx, request("retry", "key")); err != nil || !reused || r.State != "interrupted" {
		t.Fatal("recovery lost intent", r, reused, err)
	}
	if _, _, err := reopened.AcceptRun(ctx, request("new", "new")); err == nil {
		t.Fatal("uncertain run replayed")
	}
	backup := filepath.Join(t.TempDir(), "snapshot.db")
	if err = reopened.Backup(ctx, backup); err != nil {
		t.Fatal(err)
	}
	if err = reopened.Backup(ctx, backup); !errors.Is(err, os.ErrExist) {
		t.Fatal("backup overwrote destination", err)
	}
	restored, err := Open(ctx, backup)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	if r, err := restored.Run(ctx, "t", "run"); err != nil || r.Payload == "" || r.State != "interrupted" {
		t.Fatal("backup lost intent", r, err)
	}
}

func TestRejectUnknownNewerAndCorruptDatabases(t *testing.T) {
	ctx := context.Background()
	for _, kind := range []string{"newer", "unrecognized", "corrupt"} {
		t.Run(kind, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "db")
			if kind == "corrupt" {
				if err := os.WriteFile(path, []byte("corrupt fixture"), 0600); err != nil {
					t.Fatal(err)
				}
			} else {
				db, err := sql.Open("sqlite", path)
				if err != nil {
					t.Fatal(err)
				}
				stmt := "CREATE TABLE unrelated(value TEXT); INSERT INTO unrelated VALUES ('retain')"
				if kind == "newer" {
					stmt += "; PRAGMA user_version=99"
				}
				if _, err = db.Exec(stmt); err != nil {
					t.Fatal(err)
				}
				db.Close()
			}
			before, _ := os.ReadFile(path)
			if s, err := Open(ctx, path); err == nil {
				s.Close()
				t.Fatal("unsupported store accepted")
			}
			after, _ := os.ReadFile(path)
			if string(before) != string(after) {
				t.Fatal("rejected file changed")
			}
		})
	}
}
