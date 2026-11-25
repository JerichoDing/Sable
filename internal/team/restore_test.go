package team

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func restoreFixture(t *testing.T) (string, string) {
	t.Helper()
	s, path := fixture(t)
	backup := filepath.Join(t.TempDir(), "backup.db")
	if err := s.Backup(context.Background(), backup); err != nil {
		t.Fatal(err)
	}
	if err := s.AddBot(context.Background(), "t", "main", "later", "Later"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	return path, backup
}

func assertRestored(t *testing.T, path string) {
	t.Helper()
	s, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var count int
	if err := s.db.QueryRow("SELECT count(*) FROM bots WHERE id='later'").Scan(&count); err != nil || count != 0 {
		t.Fatal("wrong snapshot installed", count, err)
	}
	if err := s.db.QueryRow("SELECT count(*) FROM bots WHERE id='main'").Scan(&count); err != nil || count != 1 {
		t.Fatal("snapshot incomplete", count, err)
	}
}

func TestRestoreInstallsSnapshotAndPreservesPreviousDatabase(t *testing.T) {
	path, backup := restoreFixture(t)
	ctx := context.Background()
	owner := NewService(path)
	if _, err := owner.Attach(ctx, &testRuntime{}); err != nil {
		t.Fatal(err)
	}
	if _, err := RestoreBackup(ctx, backup, path); !errors.Is(err, ErrInUse) {
		t.Fatal("live store replaced", err)
	}
	if err := owner.Close(); err != nil {
		t.Fatal(err)
	}
	result, err := RestoreBackup(ctx, backup, path)
	if err != nil {
		t.Fatal(err)
	}
	assertRestored(t, path)
	previous, err := inspectBackup(ctx, filepath.Join(result.PreviousDirectory, "database.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer previous.Close()
	var count int
	if err := previous.db.QueryRow("SELECT count(*) FROM bots WHERE id='later'").Scan(&count); err != nil || count != 1 {
		t.Fatal("previous state not preserved", count, err)
	}
	if _, err := os.Stat(path + ".restore.json"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("completed marker retained", err)
	}
}

func TestInterruptedRestoreRejectsOpenAndResumesSameSnapshot(t *testing.T) {
	for _, phase := range []string{"prepared", "wal-removed", "installed"} {
		t.Run(phase, func(t *testing.T) {
			path, backup := restoreFixture(t)
			ctx := context.Background()
			failure := errors.New("injected installation interruption")
			result, err := restoreBackup(ctx, backup, path, func(at string) error {
				if at == phase {
					return failure
				}
				return nil
			})
			if !errors.Is(err, failure) {
				t.Fatal(err)
			}
			if s, err := Open(ctx, path); !errors.Is(err, ErrRestorePending) {
				if s != nil {
					s.Close()
				}
				t.Fatal("mixed state opened", err)
			}
			if _, err := RestoreBackup(ctx, backup, path); !errors.Is(err, ErrRestorePending) {
				t.Fatal("pending snapshot replaced", err)
			}
			resumed, err := ResumeRestore(ctx, path)
			if err != nil || resumed.PreviousDirectory != result.PreviousDirectory {
				t.Fatal("recovery changed backup", resumed, err)
			}
			assertRestored(t, path)
		})
	}
}

func TestRestoreCorruptTargetPreservesRawFilesAndRejectsBadSource(t *testing.T) {
	_, backup := restoreFixture(t)
	path := filepath.Join(t.TempDir(), "broken.db")
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.WriteFile(path+suffix, []byte("damaged"+suffix), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := RestoreBackup(context.Background(), path, path+".other"); err == nil {
		t.Fatal("corrupt source accepted")
	}
	result, err := RestoreBackup(context.Background(), backup, path)
	if err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		data, err := os.ReadFile(filepath.Join(result.PreviousDirectory, "database.db"+suffix))
		if err != nil || string(data) != "damaged"+suffix {
			t.Fatal("damaged evidence lost", suffix, err)
		}
	}
	assertRestored(t, path)
}

func TestRestoreUpgradesOnlyCopyAndRefusesModifiedPreparedSnapshot(t *testing.T) {
	ctx := context.Background()
	source := versionOneFixture(t)
	before, err := fileDigest(source)
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "installed.db")
	if _, err := RestoreBackup(ctx, source, target); err != nil {
		t.Fatal(err)
	}
	after, err := fileDigest(source)
	if err != nil || after != before {
		t.Fatal("source backup mutated", err)
	}
	s, err := Open(ctx, target)
	if err != nil {
		t.Fatal(err)
	}
	var version int
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != schemaVersion {
		t.Fatal(version, err)
	}
	s.Close()
	path, backup := restoreFixture(t)
	result, err := restoreBackup(ctx, backup, path, func(string) error { return errors.New("stop") })
	if err == nil {
		t.Fatal("fault not reached")
	}
	stage := filepath.Join(filepath.Dir(result.PreviousDirectory), "replacement.db")
	if err := os.WriteFile(stage, []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ResumeRestore(ctx, path); err == nil {
		t.Fatal("modified recovery source installed")
	}
	if s, err := Open(ctx, path); !errors.Is(err, ErrRestorePending) {
		if s != nil {
			s.Close()
		}
		t.Fatal("damaged recovery marker bypassed", err)
	}
}

func TestRestoreRejectsInvalidBackupBeforeTouchingTarget(t *testing.T) {
	for _, mode := range []string{"newer", "schema", "wal"} {
		t.Run(mode, func(t *testing.T) {
			path, backup := restoreFixture(t)
			before, err := fileDigest(path)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "wal" {
				if err := os.WriteFile(backup+"-wal", []byte("unmerged WAL"), 0600); err != nil {
					t.Fatal(err)
				}
			} else {
				db, err := sql.Open("sqlite", backup)
				if err != nil {
					t.Fatal(err)
				}
				stmt := "PRAGMA user_version=99"
				if mode == "schema" {
					stmt = "DROP TRIGGER immutable_run_identity"
				}
				_, err = db.Exec(stmt)
				db.Close()
				if err != nil {
					t.Fatal(err)
				}
			}
			if _, err := RestoreBackup(context.Background(), backup, path); err == nil {
				t.Fatal("invalid source accepted")
			}
			after, err := fileDigest(path)
			if err != nil || after != before {
				t.Fatal("target modified", err)
			}
			if _, err := os.Stat(path + ".restore.json"); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("failed validation published a restore", err)
			}
		})
	}
}
