package sqlitepoc

import (
	"database/sql"
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

//go:embed team-schema.sql
var teamSchema string

// This harness deliberately lives in the independent spike, not production.
func candidateDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec("PRAGMA foreign_keys=ON; PRAGMA journal_mode=WAL; PRAGMA synchronous=FULL; PRAGMA busy_timeout=5000;"); err != nil {
		t.Fatal(err)
	}
	return db
}

func migrateCandidate(db *sql.DB, ddl string) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version int
	if err = tx.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version > 1 {
		return fmt.Errorf("unsupported team schema %d", version)
	}
	if version == 0 {
		if _, err = tx.Exec(ddl); err != nil {
			return err
		}
		if _, err = tx.Exec("PRAGMA user_version=1"); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func seedCandidate(t *testing.T, db *sql.DB) {
	t.Helper()
	for _, team := range []string{"a", "b"} {
		for _, q := range []string{
			"INSERT INTO teams VALUES (?, 'Team')",
			"INSERT INTO workspaces VALUES (?, 'w', '/fixture')",
			"INSERT INTO bots(team_id,id,workspace_id,role,name) VALUES (?, 'main','w','main','Main')",
			"INSERT INTO bots(team_id,id,workspace_id,role,name) VALUES (?, 'worker','w','member','Worker')",
			"INSERT INTO conversations VALUES (?, 'chat', 'direct')",
			"INSERT INTO contexts(team_id,id,conversation_id,bot_id) VALUES (?, 'c', 'chat', 'main')",
			"INSERT INTO contexts(team_id,id,conversation_id,bot_id) VALUES (?, 'd', 'chat', 'worker')",
		} {
			if _, err := db.Exec(q, team); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestTeamCandidateMigrationAtomicAndVersionGuard(t *testing.T) {
	db := candidateDB(t, filepath.Join(t.TempDir(), "team.db"))
	if err := migrateCandidate(db, teamSchema+"; INVALID SQL"); err == nil {
		t.Fatal("fault accepted")
	}
	var n int
	if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE name='teams'").Scan(&n); err != nil || n != 0 {
		t.Fatal("partial migration survived", err)
	}
	if err := migrateCandidate(db, teamSchema); err != nil {
		t.Fatal(err)
	}
	seedCandidate(t, db)
	if err := migrateCandidate(db, "invalid but should not rerun"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("PRAGMA user_version=2"); err != nil {
		t.Fatal(err)
	}
	if err := migrateCandidate(db, teamSchema); err == nil {
		t.Fatal("newer schema silently downgraded")
	}
	if err := db.QueryRow("SELECT count(*) FROM bots").Scan(&n); err != nil || n != 4 {
		t.Fatal("version error altered data", err)
	}
}

func TestTeamCandidateScopesAndLastMain(t *testing.T) {
	db := candidateDB(t, filepath.Join(t.TempDir(), "team.db"))
	if err := migrateCandidate(db, teamSchema); err != nil {
		t.Fatal(err)
	}
	seedCandidate(t, db)
	if _, err := db.Exec("INSERT INTO workspaces VALUES ('b','only-b','/b')"); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		"UPDATE bots SET workspace_id='only-b' WHERE team_id='a' AND id='worker'",
		"DELETE FROM bots WHERE team_id='a' AND id='main'",
		"UPDATE bots SET role='member' WHERE team_id='a' AND id='main'",
		"INSERT INTO contexts(team_id,id,conversation_id,bot_id) VALUES ('a','duplicate','chat','main')",
	} {
		if _, err := db.Exec(q); err == nil {
			t.Fatalf("invalid mutation accepted: %s", q)
		}
	}
	// Promoting another Main permits demotion; role enforcement isn't UI-only.
	if _, err := db.Exec("UPDATE bots SET role='main' WHERE team_id='a' AND id='worker'; UPDATE bots SET role='member' WHERE team_id='a' AND id='main'"); err != nil {
		t.Fatal(err)
	}
}

const insertCandidateRun = "INSERT INTO runs(team_id,id,context_id,request_id,payload_hash,generation,state) VALUES ('a',?,'c',?,'hash',1,'accepted')"

func TestTeamCandidateConcurrentRunAndRecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "team.db")
	db := candidateDB(t, path)
	if err := migrateCandidate(db, teamSchema); err != nil {
		t.Fatal(err)
	}
	seedCandidate(t, db)
	var wg sync.WaitGroup
	results := make(chan error, 16)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := db.Exec(insertCandidateRun, fmt.Sprint(i), fmt.Sprint(i))
			results <- err
		}(i)
	}
	wg.Wait()
	close(results)
	winners := 0
	for err := range results {
		if err == nil {
			winners++
		}
	}
	if winners != 1 {
		t.Fatalf("consumer winners=%d", winners)
	}
	var id, request string
	if err := db.QueryRow("SELECT id, request_id FROM runs").Scan(&id, &request); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE runs SET state='running'; UPDATE runs SET state='interrupted'"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db = candidateDB(t, path)
	if err := migrateCandidate(db, teamSchema); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(insertCandidateRun, "new", "new"); err == nil {
		t.Fatal("uncertain interrupted run allowed replay")
	}
	if _, err := db.Exec("UPDATE runs SET state='running'"); err == nil {
		t.Fatal("blind resume accepted")
	}
	if _, err := db.Exec("UPDATE runs SET state='cancelled'"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(insertCandidateRun, "retry", request); err == nil {
		t.Fatal("committed request dedup lost on reopen")
	}
	if _, err := db.Exec(insertCandidateRun, "new", "new"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE runs SET state='running' WHERE id=?", id); err == nil {
		t.Fatal("terminal run reopened")
	}
	if _, err := db.Exec("INSERT INTO message_ledger VALUES ('a','d',?,'m','assistant','sdk-entry')", id); err == nil {
		t.Fatal("message crossed Bot context")
	}
	if _, err := db.Exec("INSERT INTO run_events VALUES ('a',?,1,2,'terminal','{}')", id); err == nil {
		t.Fatal("old generation event accepted")
	}
	if _, err := db.Exec("UPDATE runs SET request_id='rebound' WHERE id=?", id); err == nil {
		t.Fatal("durable request identity was mutable")
	}
}

func TestTeamCandidateBackupAndCorruptionProtection(t *testing.T) {
	dir := t.TempDir()
	db := candidateDB(t, filepath.Join(dir, "team.db"))
	if err := migrateCandidate(db, teamSchema); err != nil {
		t.Fatal(err)
	}
	seedCandidate(t, db)
	backup := filepath.Join(dir, "backup.db")
	if _, err := db.Exec("VACUUM INTO ?", backup); err != nil {
		t.Fatal(err)
	}
	restored := candidateDB(t, backup)
	var n int
	if err := restored.QueryRow("SELECT count(*) FROM bots").Scan(&n); err != nil || n != 4 {
		t.Fatal("snapshot lost committed bots", err)
	}
	if err := migrateCandidate(restored, teamSchema); err != nil {
		t.Fatal(err)
	}
	corrupt := filepath.Join(dir, "corrupt.db")
	original := []byte("intentionally corrupt database")
	if err := os.WriteFile(corrupt, original, 0600); err != nil {
		t.Fatal(err)
	}
	broken, err := sql.Open("sqlite", corrupt)
	if err != nil {
		t.Fatal(err)
	}
	defer broken.Close()
	if err := migrateCandidate(broken, teamSchema); err == nil {
		t.Fatal("corrupt data silently replaced")
	}
	after, err := os.ReadFile(corrupt)
	if err != nil || string(after) != string(original) {
		t.Fatal("corrupt input modified", err)
	}
}
