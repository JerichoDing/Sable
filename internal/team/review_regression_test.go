package team

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sable/internal/testutil"
	"strings"
	"testing"
	"time"

	"sable/internal/protocol"
)

func TestModelCreateReceiptsAndHostOwnedRoots(t *testing.T) {
	s, _ := fixture(t)
	h := &Host{store: s}
	ctx := context.Background()
	caller := Context{Team: "t", Bot: "main", Role: "main", ProjectRoot: "/ignored"}
	if err := decodeStrictCommand(map[string]string{"action": "create", "projectRoot": "/untrusted"}, &protocol.TeamBotCommand{}); err == nil {
		t.Fatal("accepted model-provided bot directory")
	}
	if err := decodeStrictCommand(map[string]string{"action": "create", "workDir": "/untrusted"}, &protocol.TeamGroupCommand{}); err == nil {
		t.Fatal("accepted model-provided group directory")
	}
	cmd := protocol.TeamBotCommand{Action: "create", RequestID: "req", Name: "New"}
	one, err := h.handleTeamBotCommand(ctx, caller, "run", cmd)
	if err != nil {
		t.Fatal(err)
	}
	two, err := h.handleTeamBotCommand(ctx, caller, "run", cmd)
	if err != nil || one.(map[string]any)["id"] != two.(map[string]any)["id"] {
		t.Fatal(two, err)
	}
	if one.(map[string]any)["projectRoot"] == caller.ProjectRoot {
		t.Fatal("inherited conversation override")
	}
	cmd.Name = "different"
	if _, err = h.handleTeamBotCommand(ctx, caller, "run", cmd); !errors.Is(err, ErrConflict) {
		t.Fatal("changed request accepted", err)
	}
}
func TestGroupWorkDirRejectsProtectedAndFreezesAfterBinding(t *testing.T) {
	s, g := groupFixture(t)
	ctx := context.Background()
	for _, root := range []string{".", string(filepath.Separator), filepath.Dir(s.path)} {
		g.WorkDir = root
		if err := s.UpdateGroup(ctx, "main", g); err == nil {
			t.Fatal("accepted", root)
		}
	}
	if _, err := s.GroupContext(ctx, "t", "main", g.ID, "admin"); err != nil {
		t.Fatal(err)
	}
	g.WorkDir = t.TempDir()
	if err := s.UpdateGroup(ctx, "main", g); err == nil {
		t.Fatal("changed bound workspace")
	}
}
func TestVaultSaveAndBindUseConsistentLockOrder(t *testing.T) {
	s, _ := fixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	start := make(chan struct{})
	done := make(chan error, 2)
	go func() {
		<-start
		for i := 0; i < 12; i++ {
			if err := s.SaveSecret(ctx, "t", "sample", "fixture-secret", "purpose", true, nil); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	go func() {
		<-start
		for i := 0; i < 12; i++ {
			if _, _, err := s.bindContext(ctx, "t", "main", "c", "", true); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	close(start)
	for i := 0; i < 2; i++ {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	redact, err := s.historyRedactor("t")
	if err != nil || strings.Contains(redact("command fixture-secret"), "fixture-secret") {
		t.Fatal("historical value visible", err)
	}
	if err := s.SaveSecret(ctx, "t", "tiny", "abc", "", true, nil); err == nil {
		t.Fatal("short secret saved")
	}
}

func TestHistoryRedactsAttachmentPresentationAndPreviews(t *testing.T) {
	s, _ := fixture(t)
	if err := s.SaveSecret(context.Background(), "t", "sample", "fixture-secret", "purpose", true, nil); err != nil {
		t.Fatal(err)
	}
	redact, err := s.historyRedactor("t")
	if err != nil {
		t.Fatal(err)
	}
	rows := []protocol.SessionInfo{{Name: "fixture-secret", FirstMessage: "fixture-secret", LastMessage: "fixture-secret"}}
	events := []protocol.Event{{Text: "fixture-secret", Quote: "fixture-secret", Images: []protocol.PromptImage{{Name: "fixture-secret.png"}}, Presentation: &protocol.MessagePresentation{Text: "fixture-secret", Attachments: []protocol.TextAttachment{{Name: "fixture-secret.txt", Content: "fixture-secret"}}}}}
	redactSessionRows(rows, redact)
	redactHistoryEvents(events, redact)
	encoded, err := json.Marshal(struct {
		Rows   []protocol.SessionInfo
		Events []protocol.Event
	}{rows, events})
	if err != nil || strings.Contains(string(encoded), "fixture-secret") {
		t.Fatalf("secret remained in history: %s (%v)", encoded, err)
	}
}
func TestDBOnlyRestorePreservesExistingVault(t *testing.T) {
	dest, src := restoreFixture(t)
	vault := dest + ".secrets.json"
	if err := os.WriteFile(vault, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := RestoreBackup(context.Background(), src, dest); err == nil {
		t.Fatal("restored over unrelated vault")
	}
	if b, err := os.ReadFile(vault); err != nil || string(b) != "fixture" {
		t.Fatal("destination vault changed", err)
	}
}

func TestWALUsageSnapshotDoesNotBlockWriter(t *testing.T) {
	s, _ := fixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	start := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- s.readSnapshot(ctx, func(tx *sql.Tx) error {
			var n int
			if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM bots").Scan(&n); err != nil {
				return err
			}
			close(start)
			select {
			case <-release:
			case <-ctx.Done():
				return ctx.Err()
			}
			var again int
			if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM bots").Scan(&again); err != nil {
				return err
			}
			if n != again {
				return errors.New("snapshot changed during concurrent mutation")
			}
			return nil
		})
	}()
	select {
	case <-start:
	case err := <-done:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	err := s.AddBot(ctx, "t", "main", "wal-fixture", "WAL fixture")
	close(release)
	if snapshotErr := <-done; snapshotErr != nil {
		t.Fatal(snapshotErr)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func TestLegacyVaultMigratesAndRestoreRequiresReentry(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "team.db")
	keys := &testutil.Credentials{}
	open := func(path string) *Store {
		s, err := openWithCredentials(ctx, path, migrationV2, keys)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open(path)
	if err := s.Bootstrap(ctx, "t", "Test", "main", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("INSERT INTO secret_metadata(team_id,name,purpose,scope,created_at,updated_at,last_used_at) VALUES ('t','TEST','fixture','all',1,1,0)"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	const value = "fixture-only-password"
	if err := os.WriteFile(path+".secrets.json", []byte(`{"t":{"TEST":"`+value+`"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	s = open(path)
	if _, err := os.Lstat(path + ".secrets.json"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("legacy plaintext survived", err)
	}
	values, err := s.credentialValues(ctx, s.db, "t", "")
	if err != nil || len(values) != 1 || values[0].Value != value {
		t.Fatal("credential unavailable after conversion", err)
	}
	backup := filepath.Join(t.TempDir(), "backup.db")
	if err := s.Backup(ctx, backup); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveSecret(ctx, "t", "TEST", "replacement-value", "changed", true, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := RestoreBackup(ctx, backup, path); err != nil {
		t.Fatal(err)
	}
	s = open(path)
	defer s.Close()
	meta, err := s.Secrets(ctx, "t")
	if err != nil || len(meta) != 1 || !meta[0].NeedsEntry {
		t.Fatal("restore omitted reentry indication", err)
	}
	values, err = s.credentialValues(ctx, s.db, "t", "")
	if err != nil || len(values) != 0 {
		t.Fatal("restored database obtained pre-restore values", err)
	}
	if err := s.SaveSecret(ctx, "t", "TEST", "entered-again", "fixture", true, nil); err != nil {
		t.Fatal(err)
	}
}

func TestWakeBudgetTracksFanoutAndDurableDepth(t *testing.T) {
	s, _ := fixture(t)
	ctx := context.Background()
	wake := func(parent string, children ...string) error {
		return s.transaction(ctx, func(tx *sql.Tx) error { return reserveWakes(ctx, tx, "t", parent, children) })
	}
	parent := "user-turn"
	for i := 0; i < maxWakeDepth; i++ {
		next := fmt.Sprintf("child-%d", i)
		if err := wake(parent, next); err != nil {
			t.Fatal(err)
		}
		if err := wake(parent, next); err != nil {
			t.Fatal("retry consumed budget", err)
		}
		parent = next
	}
	if err := wake(parent, "one-too-deep"); !errors.Is(err, ErrWakeBudget) {
		t.Fatal("fifth hop accepted", err)
	}
	for i := 0; i < maxTaskWakes-maxWakeDepth-1; i++ {
		if err := wake("user-turn", fmt.Sprintf("sibling-%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := wake("user-turn", "overflow-1", "overflow-2"); !errors.Is(err, ErrWakeBudget) {
		t.Fatal("fanout accepted beyond limit", err)
	}
	if err := wake("user-turn", "last-slot"); err != nil {
		t.Fatal("partial fanout consumed final slot", err)
	}
	if err := wake("last-slot", "overflow"); !errors.Is(err, ErrWakeBudget) {
		t.Fatal("cumulative budget bypass", err)
	}
	if err := wake("another-user-turn", "independent"); err != nil {
		t.Fatal("unrelated user task blocked", err)
	}
}
