package team

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"sable/internal/protocol"
)

func saveTestCapability(t *testing.T, s *Store, actor string, in CapabilityInput) CapabilitySummary {
	t.Helper()
	c, err := s.SaveCapability(context.Background(), actor, in)
	if err != nil {
		t.Fatal(err)
	}
	return c
}
func testSkill(name string) CapabilityInput {
	return CapabilityInput{Team: "t", Name: name, Kind: "skill", Spec: CapabilitySpec{Skill: "# Work\nRead the task and summarize the evidence."}}
}
func testMCP(name string) CapabilityInput {
	return CapabilityInput{Team: "t", Name: name, Kind: "mcp", Spec: CapabilitySpec{MCP: &protocol.McpServerConfig{Type: "stdio", Command: "fixture-mcp", Env: map[string]string{"TOKEN": "fixture-secret-do-not-log"}}}}
}
func botRevision(t *testing.T, s *Store, id string) int64 {
	t.Helper()
	b, err := s.Bot(context.Background(), "t", id)
	if err != nil {
		t.Fatal(err)
	}
	return b.Revision
}
func assignTestCapabilities(t *testing.T, s *Store, bot string, names ...string) {
	t.Helper()
	if err := s.AssignBotCapabilities(context.Background(), "t", "main", bot, botRevision(t, s, bot), names); err != nil {
		t.Fatal(err)
	}
}

func TestCapabilityApprovalAssignmentAndSecretProjection(t *testing.T) {
	s, _ := fixture(t)
	ctx := context.Background()
	saveTestCapability(t, s, "worker", testMCP("notes-server"))
	saveTestCapability(t, s, "worker", testSkill("summarize"))
	saveTestCapability(t, s, "worker", CapabilityInput{Team: "t", Name: "research", Kind: "pack", Spec: CapabilitySpec{Items: []string{"summarize", "notes-server"}}})
	rev := botRevision(t, s, "worker")
	if err := s.AssignBotCapabilities(ctx, "t", "worker", "worker", rev, []string{"summarize"}); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	if err := s.AssignBotCapabilities(ctx, "t", "main", "worker", rev, []string{"research"}); !errors.Is(err, ErrCapabilityApproval) {
		t.Fatal(err)
	}
	if botRevision(t, s, "worker") != rev {
		t.Fatal("failed assignment revised Bot")
	}
	if err := s.ApproveCapability(ctx, "t", "worker", "notes-server", 1); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	if err := s.ApproveCapability(ctx, "t", "main", "notes-server", 1); err != nil {
		t.Fatal(err)
	}
	assignTestCapabilities(t, s, "worker", "research", "summarize")
	snapshot, err := s.BotCapabilitySnapshot(ctx, "t", "worker", "worker", rev+1)
	if err != nil || len(snapshot.Selected) != 2 || len(snapshot.Expanded) != 2 || snapshot.Expanded[0] != (CapabilityRef{"notes-server", 2}) {
		t.Fatal(snapshot, err)
	}
	assignTestCapabilities(t, s, "worker", "summarize", "research")
	if botRevision(t, s, "worker") != rev+1 {
		t.Fatal("same selection changed revision")
	}
	if _, err := s.BotCapabilitySnapshot(ctx, "t", "worker", "worker", rev); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if _, err := s.BotCapabilitySnapshot(ctx, "t", "worker", "main", botRevision(t, s, "main")); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	if err := s.AddBot(ctx, "t", "main", "outsider", "Outsider"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CapabilityDefinition(ctx, "t", "outsider", "notes-server", 0); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	list, err := s.Capabilities(ctx, "t", "outsider")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(list)
	if strings.Contains(string(raw), "fixture-secret") || strings.Contains(string(raw), "fixture-mcp") {
		t.Fatal("catalog exposed executable configuration")
	}
	if _, err := s.Capabilities(ctx, "foreign-team", "worker"); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	var auditSecrets int
	if err := s.db.QueryRow("SELECT count(*) FROM audit WHERE detail LIKE '%fixture-secret%'").Scan(&auditSecrets); err != nil || auditSecrets != 0 {
		t.Fatal(auditSecrets, err)
	}
	// A changed command must not reuse approval while a Bot uses the server via a pack.
	changed := testMCP("notes-server")
	changed.Revision = 2
	changed.Spec.MCP.Command = "changed-server"
	if _, err := s.SaveCapability(ctx, "main", changed); !errors.Is(err, ErrCapabilityInUse) {
		t.Fatal(err)
	}
	assignTestCapabilities(t, s, "worker")
	updated := saveTestCapability(t, s, "main", changed)
	if updated.Approved || updated.Revision != 3 {
		t.Fatal(updated)
	}
	if err := s.AssignBotCapabilities(ctx, "t", "main", "worker", botRevision(t, s, "worker"), []string{"notes-server"}); !errors.Is(err, ErrCapabilityApproval) {
		t.Fatal(err)
	}
	old, err := s.CapabilityDefinition(ctx, "t", "main", "notes-server", 2)
	if err != nil || !old.Approved || old.Spec.MCP.Command != "fixture-mcp" {
		t.Fatal("approval history lost", err)
	}
}

func TestCapabilityCreatorCannotRewriteOtherBotViaPack(t *testing.T) {
	s, _ := fixture(t)
	ctx := context.Background()
	skill := testSkill("summarize")
	saveTestCapability(t, s, "worker", skill)
	pack := CapabilityInput{Team: "t", Name: "research", Kind: "pack", Spec: CapabilitySpec{Items: []string{"summarize"}}}
	saveTestCapability(t, s, "worker", pack)
	assignTestCapabilities(t, s, "main", "research")
	mainRev := botRevision(t, s, "main")
	skill.Revision = 1
	skill.Spec.Skill = "changed instructions"
	if _, err := s.SaveCapability(ctx, "worker", skill); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	pack.Revision = 1
	pack.Description = "changed pack"
	if _, err := s.SaveCapability(ctx, "worker", pack); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	if err := s.ArchiveCapability(ctx, "t", "worker", "summarize", 1); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	saveTestCapability(t, s, "main", skill)
	if botRevision(t, s, "main") != mainRev+1 {
		t.Fatal("indirect consumer was not revised")
	}
	var old string
	if err := s.db.QueryRow("SELECT snapshot FROM bot_capability_revisions WHERE team_id='t' AND bot_id='main' AND bot_revision=?", mainRev).Scan(&old); err != nil {
		t.Fatal(err)
	}
	var snapshot CapabilitySnapshot
	if err := json.Unmarshal([]byte(old), &snapshot); err != nil || snapshot.Expanded[0].Revision != 1 {
		t.Fatal(snapshot, err)
	}
	now, err := s.BotCapabilitySnapshot(ctx, "t", "main", "main", mainRev+1)
	if err != nil || now.Expanded[0].Revision != 2 {
		t.Fatal(now, err)
	}
	// Edits cannot silently add an unapproved MCP to an already assigned pack.
	saveTestCapability(t, s, "worker", testMCP("pending-server"))
	pack.Spec.Items = append(pack.Spec.Items, "pending-server")
	if _, err := s.SaveCapability(ctx, "main", pack); !errors.Is(err, ErrCapabilityApproval) {
		t.Fatal(err)
	}
	retained, err := s.CapabilityDefinition(ctx, "t", "main", "research", 0)
	if err != nil || retained.Revision != 1 || len(retained.Spec.Items) != 1 || botRevision(t, s, "main") != mainRev+1 {
		t.Fatal(retained.CapabilitySummary, err)
	}
}

func TestCapabilityBusyConsumersRollBackAllChanges(t *testing.T) {
	for _, side := range []bool{false, true} {
		name := "primary"
		if side {
			name = "side"
		}
		t.Run(name, func(t *testing.T) {
			s, _ := fixture(t)
			ctx := context.Background()
			skill := testSkill("summarize")
			saveTestCapability(t, s, "main", skill)
			assignTestCapabilities(t, s, "main", "summarize")
			assignTestCapabilities(t, s, "worker", "summarize")
			mainRev, workerRev := botRevision(t, s, "main"), botRevision(t, s, "worker")
			if side {
				chat, err := s.CreateSideChat(ctx, "t", "worker", "c", "qa")
				if err != nil {
					t.Fatal(err)
				}
				binding, err := s.ContextBinding(ctx, "t", "worker", "c")
				if err != nil {
					t.Fatal(err)
				}
				if _, _, _, err := s.acceptSideQuestion(ctx, binding, "worker", chat.ID, "q", "question"); err != nil {
					t.Fatal(err)
				}
			} else {
				if _, _, err := s.AcceptRun(ctx, request("busy", "busy")); err != nil {
					t.Fatal(err)
				}
			}
			skill.Revision = 1
			skill.Spec.Skill = "changed"
			if _, err := s.SaveCapability(ctx, "main", skill); !errors.Is(err, ErrBotBusy) {
				t.Fatal(err)
			}
			if err := s.AssignBotCapabilities(ctx, "t", "main", "worker", workerRev, nil); !errors.Is(err, ErrBotBusy) {
				t.Fatal(err)
			}
			c, err := s.CapabilityDefinition(ctx, "t", "main", "summarize", 0)
			if err != nil || c.Revision != 1 || botRevision(t, s, "main") != mainRev || botRevision(t, s, "worker") != workerRev {
				t.Fatal(c.CapabilitySummary, err)
			}
			var count int
			if err := s.db.QueryRow("SELECT count(*) FROM capability_revisions").Scan(&count); err != nil || count != 1 {
				t.Fatal(count, err)
			}
		})
	}
}

func TestCapabilityArchiveDependenciesCopyAndReopen(t *testing.T) {
	s, path := fixture(t)
	ctx := context.Background()
	saveTestCapability(t, s, "main", testSkill("summarize"))
	saveTestCapability(t, s, "main", CapabilityInput{Team: "t", Name: "research", Kind: "pack", Spec: CapabilitySpec{Items: []string{"summarize"}}})
	assignTestCapabilities(t, s, "worker", "research")
	if err := s.CopyBot(ctx, "t", "main", "worker", botRevision(t, s, "worker"), "copy", "Copy"); err != nil {
		t.Fatal(err)
	}
	copied, err := s.BotCapabilitySnapshot(ctx, "t", "main", "copy", 1)
	if err != nil || len(copied.Selected) != 1 || len(copied.Expanded) != 1 {
		t.Fatal(copied, err)
	}
	if err := s.ArchiveCapability(ctx, "t", "main", "research", 1); !errors.Is(err, ErrCapabilityInUse) {
		t.Fatal(err)
	}
	assignTestCapabilities(t, s, "worker")
	assignTestCapabilities(t, s, "copy")
	if err := s.DeleteBot(ctx, "t", "main", "copy", botRevision(t, s, "copy")); !errors.Is(err, ErrBotCapabilityHistory) {
		t.Fatal(err)
	}
	if err := s.ArchiveCapability(ctx, "t", "main", "summarize", 1); !errors.Is(err, ErrCapabilityInUse) {
		t.Fatal(err)
	}
	if err := s.ArchiveCapability(ctx, "t", "main", "research", 1); err != nil {
		t.Fatal(err)
	}
	if err := s.ArchiveCapability(ctx, "t", "main", "summarize", 1); err != nil {
		t.Fatal(err)
	}
	if err := s.AssignBotCapabilities(ctx, "t", "main", "worker", botRevision(t, s, "worker"), []string{"research"}); !errors.Is(err, ErrCapabilityConfig) {
		t.Fatal(err)
	}
	if _, err := s.SaveCapability(ctx, "main", testSkill("summarize")); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		"UPDATE capability_revisions SET definition='{}'", "DELETE FROM capability_revisions",
		"UPDATE bot_capability_revisions SET snapshot='{}'", "DELETE FROM bot_capability_revisions",
		"UPDATE capabilities SET name='renamed',revision=revision+1 WHERE name='research'",
	} {
		if _, err := s.db.Exec(stmt); err == nil {
			t.Fatalf("history writable: %s", stmt)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	old, err := reopened.CapabilityDefinition(ctx, "t", "main", "summarize", 1)
	if err != nil || old.Archived || old.Spec.Skill != testSkill("summarize").Spec.Skill {
		t.Fatal(old.CapabilitySummary, err)
	}
	archived, err := reopened.CapabilityDefinition(ctx, "t", "main", "summarize", 0)
	if err != nil || !archived.Archived || archived.Revision != 2 {
		t.Fatal(archived.CapabilitySummary, err)
	}
	current, err := reopened.BotCapabilitySnapshot(ctx, "t", "main", "copy", 2)
	if err != nil || len(current.Selected) != 0 {
		t.Fatal(current, err)
	}
}

func TestCapabilityRevisionConcurrentWriters(t *testing.T) {
	s, path := fixture(t)
	ctx := context.Background()
	saveTestCapability(t, s, "worker", testSkill("summarize"))
	other, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i, store := range []*Store{s, other} {
		wg.Add(1)
		go func(i int, store *Store) {
			defer wg.Done()
			in := testSkill("summarize")
			in.Revision = 1
			in.Description = []string{"first", "second"}[i]
			_, err := store.SaveCapability(ctx, "worker", in)
			errs <- err
		}(i, store)
	}
	wg.Wait()
	close(errs)
	successes, conflicts := 0, 0
	for err := range errs {
		if err == nil {
			successes++
		} else if errors.Is(err, ErrConflict) {
			conflicts++
		} else {
			t.Fatal(err)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatal(successes, conflicts)
	}
	c, err := s.CapabilityDefinition(ctx, "t", "main", "summarize", 0)
	if err != nil || c.Revision != 2 {
		t.Fatal(c.CapabilitySummary, err)
	}
}

func TestCapabilityRejectsAmbiguousDefinitionsAndNestedPacks(t *testing.T) {
	s, _ := fixture(t)
	ctx := context.Background()
	saveTestCapability(t, s, "main", testSkill("summarize"))
	saveTestCapability(t, s, "main", CapabilityInput{Team: "t", Name: "research", Kind: "pack", Spec: CapabilitySpec{Items: []string{"summarize"}}})
	for _, items := range [][]string{{"research"}, {"missing"}, {"summarize", "summarize"}, {"nested"}} {
		if _, err := s.SaveCapability(ctx, "main", CapabilityInput{Team: "t", Name: "nested", Kind: "pack", Spec: CapabilitySpec{Items: items}}); !errors.Is(err, ErrCapabilityConfig) {
			t.Fatal(items, err)
		}
	}
	for _, mutate := range []func(*CapabilityInput){
		func(in *CapabilityInput) { in.Name = "../escape" },
		func(in *CapabilityInput) { in.Spec.Skill = "mixed kind" },
		func(in *CapabilityInput) { in.Spec.MCP.Name = "foreign-prefix" },
		func(in *CapabilityInput) { in.Spec.MCP.Command = "cmd\x00arg" },
		func(in *CapabilityInput) { in.Spec.MCP.Cwd = "relative" },
		func(in *CapabilityInput) { in.Spec.MCP.Disabled = true },
		func(in *CapabilityInput) {
			in.Spec.MCP = &protocol.McpServerConfig{Type: "http", URL: "https://user:secret@example.invalid"}
		},
		func(in *CapabilityInput) {
			in.Spec.MCP = &protocol.McpServerConfig{Type: "http", URL: "https://example.invalid", Headers: map[string]string{"Authorization": "a\r\nInjected: b"}}
		},
		func(in *CapabilityInput) {
			in.Spec.MCP = &protocol.McpServerConfig{Type: "http", URL: "https://example.invalid", OAuth: &protocol.OAuthMeta{AuthorizeURL: "https://example.invalid/auth"}}
		},
		func(in *CapabilityInput) {
			in.Spec.MCP = &protocol.McpServerConfig{Type: "sse", URL: "https://example.invalid/sse"}
		},
	} {
		in := testMCP("invalid-server")
		mutate(&in)
		if _, err := s.SaveCapability(ctx, "main", in); !errors.Is(err, ErrCapabilityConfig) {
			t.Fatal(err)
		}
	}
	sseIn := testMCP("legacy-sse")
	sseIn.Spec.MCP = &protocol.McpServerConfig{Type: "sse", URL: "https://example.invalid/sse"}
	if _, err := s.SaveCapability(ctx, "main", sseIn); !errors.Is(err, ErrUnsupportedMCPTransport) || !strings.Contains(err.Error(), "不再支持") {
		t.Fatalf("expected unsupported SSE transport error, got %v", err)
	}
	if _, err := s.db.Exec("INSERT INTO capability_pack_items VALUES ('t','research','research')"); err == nil {
		t.Fatal("SQL permitted nested pack")
	}
}

func TestCapabilityV10MigrationBackup(t *testing.T) {
	ctx := context.Background()
	path := versionOneFixture(t)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("PRAGMA foreign_keys=OFF;" + migrationV2 + ";" + migrationV3 + ";" + migrationV4 + ";" + migrationV5 + ";" + migrationV6 + ";" + migrationV7 + ";" + migrationV8 + ";" + migrationV9 + ";" + migrationV10 + ";PRAGMA user_version=10"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	backups, _ := filepath.Glob(path + ".backups/v10-*.db")
	if len(backups) != 1 {
		t.Fatal(backups)
	}
	backup, err := sql.Open("sqlite", backups[0])
	if err != nil {
		t.Fatal(err)
	}
	defer backup.Close()
	var before, after int
	if err := backup.QueryRow("PRAGMA user_version").Scan(&before); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&after); err != nil || before != 10 || after != schemaVersion {
		t.Fatal(before, after, err)
	}
	list, err := s.Capabilities(ctx, "t", "main")
	if err != nil || len(list) != 0 {
		t.Fatal(list, err)
	}
	b, err := s.Bot(ctx, "t", "worker")
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := s.BotCapabilitySnapshot(ctx, "t", "worker", "worker", b.Revision)
	if err != nil || len(snapshot.Expanded) != 0 {
		t.Fatal(snapshot, err)
	}
	var oldName, newName string
	if err := backup.QueryRow("SELECT name FROM bots WHERE team_id='t' AND id='worker'").Scan(&oldName); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow("SELECT name FROM bots WHERE team_id='t' AND id='worker'").Scan(&newName); err != nil || newName != oldName {
		t.Fatal(err)
	}
}

func TestCapabilityMemberCannotExpandOwnAssignedPack(t *testing.T) {
	s, _ := fixture(t)
	ctx := context.Background()
	saveTestCapability(t, s, "worker", testSkill("summarize"))
	saveTestCapability(t, s, "main", testMCP("privileged-server"))
	if err := s.ApproveCapability(ctx, "t", "main", "privileged-server", 1); err != nil {
		t.Fatal(err)
	}
	pack := CapabilityInput{Team: "t", Name: "research", Kind: "pack", Spec: CapabilitySpec{Items: []string{"summarize"}}}
	saveTestCapability(t, s, "worker", pack)
	assignTestCapabilities(t, s, "worker", "research")
	revision := botRevision(t, s, "worker")
	pack.Revision = 1
	pack.Spec.Items = append(pack.Spec.Items, "privileged-server")
	if _, err := s.SaveCapability(ctx, "worker", pack); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	snapshot, err := s.BotCapabilitySnapshot(ctx, "t", "worker", "worker", revision)
	if err != nil || len(snapshot.Expanded) != 1 || snapshot.Expanded[0].Name != "summarize" {
		t.Fatal(snapshot, err)
	}
	// Main may make this explicit change, atomically recording the new Bot revision.
	saveTestCapability(t, s, "main", pack)
	snapshot, err = s.BotCapabilitySnapshot(ctx, "t", "worker", "worker", revision+1)
	if err != nil || len(snapshot.Expanded) != 2 {
		t.Fatal(snapshot, err)
	}
}

func TestCapabilityCombinedManifestLimitRollsBackAssignment(t *testing.T) {
	s, _ := fixture(t)
	names := []string{"alpha", "bravo", "charlie", "delta", "echo"}
	for _, name := range names {
		in := testSkill(name)
		in.Spec.Skill = strings.Repeat("x", 240*1024)
		saveTestCapability(t, s, "main", in)
	}
	rev := botRevision(t, s, "worker")
	if err := s.AssignBotCapabilities(context.Background(), "t", "main", "worker", rev, names); !errors.Is(err, ErrCapabilityConfig) {
		t.Fatal(err)
	}
	current, err := s.BotCapabilitySnapshot(context.Background(), "t", "worker", "worker", rev)
	if err != nil || len(current.Selected) != 0 {
		t.Fatal(current, err)
	}
}
