package team

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

func versionOneFixture(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "team.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	s := &Store{db: db}
	defer s.Close()
	if _, err := db.Exec(schema + "; PRAGMA application_id=1297699924; PRAGMA user_version=1;"); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := s.Bootstrap(ctx, "t", "Team", "main", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	// Build the historic schema directly; current CRUD uses newer columns.
	if _, err := db.Exec("INSERT INTO bots(team_id,id,workspace_id,role,name) VALUES ('t','worker','default','member','Worker')"); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateContext(ctx, "t", "main", "worker", "c"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.AcceptRun(ctx, request("run", "request")); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordEvent(ctx, RunEvent{Team: "t", Run: "run", Generation: 1, Sequence: 1, State: "running", Messages: []MessageRef{{ID: "entry", Role: "user", SDKEntry: "entry"}}}); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestMigrationV2BacksUpAndPreservesLedgerConstraints(t *testing.T) {
	path := versionOneFixture(t)
	ctx := context.Background()
	v1db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	v1 := &Store{db: v1db}
	if err := v1.RecordEvent(ctx, RunEvent{Team: "t", Run: "run", Generation: 1, Sequence: 2, State: "failed"}); err != nil {
		t.Fatal(err)
	}
	continued := request("resumed", "resumed-request")
	continued.ResumeOf = "run"
	if _, _, err := v1.AcceptRun(ctx, continued); err != nil {
		t.Fatal(err)
	}
	if err := v1.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if resumed, err := s.Run(ctx, "t", "resumed"); err != nil || resumed.ResumeOf != "run" {
		t.Fatal("self-referencing resume binding lost", resumed, err)
	}
	var version, enabled, count int
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != schemaVersion {
		t.Fatal(version, err)
	}
	if err := s.db.QueryRow("PRAGMA foreign_keys").Scan(&enabled); err != nil || enabled != 1 {
		t.Fatal(enabled, err)
	}
	if err := s.db.QueryRow("SELECT count(*) FROM message_ledger WHERE run_id='run'").Scan(&count); err != nil || count != 1 {
		t.Fatal("ledger lost", count, err)
	}
	if _, err := s.db.Exec("INSERT INTO message_ledger VALUES ('t','c','absent','foreign','user','foreign')"); err == nil {
		t.Fatal("foreign keys disabled after migration")
	}
	if _, err := s.db.Exec("UPDATE runs SET request_payload='{}' WHERE id='run'"); err == nil {
		t.Fatal("identity trigger lost")
	}
	backups, err := filepath.Glob(path + ".backups/v1-*.db")
	if err != nil || len(backups) != 1 {
		t.Fatal("missing upgrade backup", backups, err)
	}
	backup, err := sql.Open("sqlite", backups[0])
	if err != nil {
		t.Fatal(err)
	}
	defer backup.Close()
	if err := backup.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 1 {
		t.Fatal("backup was migrated", version, err)
	}
	if err := backup.QueryRow("SELECT count(*) FROM run_events").Scan(&count); err != nil || count != 2 {
		t.Fatal("backup omitted events", count, err)
	}
	if info, err := os.Stat(backups[0]); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("backup permissions", info, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopen, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopen.Close()
	after, _ := filepath.Glob(path + ".backups/v1-*.db")
	if len(after) != 1 {
		t.Fatal("current database was migrated again")
	}
}

func TestMigrationFailureRollsBackRebuildAndBackupFailurePreventsMigration(t *testing.T) {
	for _, mode := range []string{"sql", "backup"} {
		t.Run(mode, func(t *testing.T) {
			path := versionOneFixture(t)
			upgrade := migrationV2 + "; INSERT INTO missing_table VALUES (1);"
			if mode == "backup" {
				if err := os.WriteFile(path+".backups", []byte("occupied"), 0600); err != nil {
					t.Fatal(err)
				}
				upgrade = migrationV2
			}
			if s, err := openWithMigration(context.Background(), path, upgrade); err == nil {
				s.Close()
				t.Fatal("failure not surfaced")
			}
			db, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			var version, count int
			if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 1 {
				t.Fatal("partial version", version, err)
			}
			if err := db.QueryRow("SELECT count(*) FROM message_ledger").Scan(&count); err != nil || count != 1 {
				t.Fatal("ledger changed", count, err)
			}
			if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE name='run_resolutions'").Scan(&count); err != nil || count != 0 {
				t.Fatal("partial schema", count, err)
			}
		})
	}
}
