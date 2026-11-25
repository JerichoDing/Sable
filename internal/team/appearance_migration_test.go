package team

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

func TestMigrationV3PreservesV2AndBacksUp(t *testing.T) {
	path := versionOneFixture(t)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("PRAGMA foreign_keys=OFF;" + migrationV2 + ";PRAGMA user_version=2"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	ctx := context.Background()
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	b, err := s.Bot(ctx, "t", "worker")
	if err != nil || b.AvatarShape != "" || b.AvatarColor != "" || b.Contexts != 1 || b.RunState != "running" {
		t.Fatalf("v2 state changed: %+v %v", b, err)
	}
	backups, err := filepath.Glob(path + ".backups/v2-*.db")
	if err != nil || len(backups) != 1 {
		t.Fatal(backups, err)
	}
	backup, err := inspectBackup(ctx, backups[0])
	if err != nil {
		t.Fatal(err)
	}
	defer backup.Close()
	var version, count int
	if err := backup.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 2 {
		t.Fatal(version, err)
	}
	if err := s.db.QueryRow("SELECT count(*) FROM message_ledger").Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
	if _, err := s.db.Exec("UPDATE bots SET avatar_shape=? WHERE id='worker'", strings.Repeat("x", 65)); err == nil {
		t.Fatal("shape bound lost")
	}
}
