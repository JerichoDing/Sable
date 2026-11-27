package team

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"sable/internal/protocol"
)

func TestGroupUnresolvedRunsIgnoreMessagePageAndEnforceScope(t *testing.T) {
	s, group := groupFixture(t)
	ctx := context.Background()
	binding, err := s.GroupContext(ctx, "t", "admin", group.ID, "worker")
	if err != nil {
		t.Fatal(err)
	}
	req := RunRequest{Team: "t", Actor: "admin", Context: binding.ID, ID: "old-run", Request: "old-request", Payload: []byte(`{"text":"test"}`)}
	if _, _, err := s.AcceptRun(ctx, req); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordEvent(ctx, RunEvent{Team: "t", Run: req.ID, Generation: 1, Sequence: 1, State: "interrupted"}); err != nil {
		t.Fatal(err)
	}
	second := Group{Team: "t", ID: "other-group", Name: "Other", Admin: "other", Members: []string{"other", "worker"}}
	if err := s.CreateGroup(ctx, "main", second); err != nil {
		t.Fatal(err)
	}
	secondBinding, err := s.GroupContext(ctx, "t", "other", second.ID, "worker")
	if err != nil {
		t.Fatal(err)
	}
	secondReq := RunRequest{Team: "t", Actor: "other", Context: secondBinding.ID, ID: "other-run", Request: "other-request", Payload: []byte(`{"text":"other"}`)}
	if _, _, err := s.AcceptRun(ctx, secondReq); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordEvent(ctx, RunEvent{Team: "t", Run: secondReq.ID, Generation: 1, Sequence: 1, State: "interrupted"}); err != nil {
		t.Fatal(err)
	}
	directReq := request("direct-run", "direct-request")
	if _, _, err := s.AcceptRun(ctx, directReq); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordEvent(ctx, RunEvent{Team: "t", Run: directReq.ID, Generation: 1, Sequence: 1, State: "interrupted"}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 51; i++ {
		if _, err := s.PostGroup(ctx, "t", "admin", group.ID, fmt.Sprintf("post-%d", i), "hello"); err != nil {
			t.Fatal(err)
		}
	}
	posts, err := s.GroupPosts(ctx, "t", "admin", group.ID, 50)
	if err != nil || len(posts) != 50 {
		t.Fatalf("message page: %d %v", len(posts), err)
	}
	runs, err := s.GroupUnresolvedRuns(ctx, "t", "admin", group.ID)
	if err != nil || len(runs) != 1 || runs[0].Run != req.ID || runs[0].Context != binding.ID {
		t.Fatalf("unresolved run lost: %+v %v", runs, err)
	}
	otherRuns, err := s.GroupUnresolvedRuns(ctx, "t", "other", second.ID)
	if err != nil || len(otherRuns) != 1 || otherRuns[0].Run != secondReq.ID {
		t.Fatalf("other group state leaked: %+v %v", otherRuns, err)
	}
	if _, err := s.GroupUnresolvedRuns(ctx, "t", "outsider", group.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("outsider read group state: %v", err)
	}
	if err := s.RecordEvent(ctx, RunEvent{Team: "t", Run: req.ID, Generation: 1, Sequence: 2, State: "cancelled"}); err != nil {
		t.Fatal(err)
	}
	runs, err = s.GroupUnresolvedRuns(ctx, "t", "admin", group.ID)
	if err != nil || len(runs) != 0 {
		t.Fatalf("resolved run persisted: %+v %v", runs, err)
	}
}

func groupFixture(t *testing.T) (*Store, Group) {
	t.Helper()
	s, _ := fixture(t)
	ctx := context.Background()
	for _, id := range []string{"admin", "other", "outsider"} {
		if err := s.AddBot(ctx, "t", "main", id, id); err != nil {
			t.Fatal(err)
		}
	}
	g := Group{Team: "t", ID: "group", Name: "Evidence", Admin: "admin", Members: []string{"admin", "worker"}}
	if err := s.CreateGroup(ctx, "main", g); err != nil {
		t.Fatal(err)
	}
	g, err := s.Group(ctx, "t", "main", g.ID)
	if err != nil {
		t.Fatal(err)
	}
	return s, g
}

func TestGroupAdminPermissionsTransferAndAtomicMembership(t *testing.T) {
	s, g := groupFixture(t)
	ctx := context.Background()
	if _, err := s.Group(ctx, "t", "outsider", g.ID); !errors.Is(err, ErrForbidden) {
		t.Fatal("nonmember read", err)
	}
	if groups, err := s.Groups(ctx, "t", "outsider"); err != nil || len(groups) != 0 {
		t.Fatal(groups, err)
	}
	g.Name = "Research"
	if err := s.UpdateGroup(ctx, "worker", g); !errors.Is(err, ErrForbidden) {
		t.Fatal("ordinary member managed group", err)
	}
	g.Members = []string{"worker", "other"}
	g.Admin = "other"
	if err := s.UpdateGroup(ctx, "admin", g); err != nil {
		t.Fatal("atomic transfer/removal", err)
	}
	current, err := s.Group(ctx, "t", "main", g.ID)
	if err != nil || current.Revision != 2 || current.Admin != "other" || slices.Contains(current.Members, "admin") {
		t.Fatal(current, err)
	}
	if err := s.UpdateGroup(ctx, "admin", current); !errors.Is(err, ErrForbidden) {
		t.Fatal("former admin retained rights", err)
	}
	if err := s.UpdateGroup(ctx, "other", current); err != nil {
		t.Fatal("new admin not authorized", err)
	}
	if err := s.UpdateGroup(ctx, "main", g); !errors.Is(err, ErrConflict) {
		t.Fatal("stale revision accepted", err)
	}
	if err := s.AddBot(ctx, "t", "other", "unwanted", "unwanted"); !errors.Is(err, ErrForbidden) {
		t.Fatal("group Admin gained Main", err)
	}
	if _, err := s.db.Exec("DELETE FROM group_members WHERE team_id='t' AND group_id='group' AND bot_id='other'"); err == nil {
		t.Fatal("removed last Admin")
	}
	if _, err := s.db.Exec("UPDATE groups SET admin_id='outsider' WHERE team_id='t' AND id='group'"); err == nil {
		t.Fatal("admin points outside membership")
	}
}

func TestGroupWorkDirProtectsAllEnvironmentRootsAndStore(t *testing.T) {
	s, group := groupFixture(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	group.ID = "workspace-check"
	for _, dir := range []string{".sable", ".sable-dev", ".sable-test"} {
		group.WorkDir = filepath.Join(home, dir, "nested")
		if err := os.MkdirAll(group.WorkDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := s.CreateGroup(context.Background(), "main", group); !errors.Is(err, ErrForbidden) {
			t.Fatalf("work directory in %s: %v", dir, err)
		}
	}
	group.WorkDir = filepath.Dir(s.path)
	if err := s.CreateGroup(context.Background(), "main", group); !errors.Is(err, ErrForbidden) {
		t.Fatalf("work directory containing the database: %v", err)
	}
	group.WorkDir = t.TempDir()
	if err := s.CreateGroup(context.Background(), "main", group); err != nil {
		t.Fatalf("independent work directory: %v", err)
	}
}

func TestGroupValidationRollbackAndBotDeletionGuard(t *testing.T) {
	s, g := groupFixture(t)
	ctx := context.Background()
	for _, members := range [][]string{{"admin"}, {"admin", "admin"}, {"admin", "missing"}, {"worker", "other"}} {
		bad := g
		bad.ID = "bad"
		bad.Members = members
		if err := s.CreateGroup(ctx, "main", bad); !errors.Is(err, ErrGroupConfig) {
			t.Fatal(members, err)
		}
		var count int
		s.db.QueryRow("SELECT count(*) FROM conversations WHERE id='bad'").Scan(&count)
		if count != 0 {
			t.Fatal("partial creation")
		}
	}
	g.ID = "another"
	if err := s.CreateGroup(ctx, "admin", g); !errors.Is(err, ErrForbidden) {
		t.Fatal("member created team group", err)
	}
	if err := s.DeleteBot(ctx, "t", "main", "admin", 1); !errors.Is(err, ErrGroupMember) {
		t.Fatal("deleted group Admin", err)
	}
	if err := s.Bootstrap(ctx, "foreign", "Foreign", "foreign-main", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	g.Members = []string{"admin", "foreign-main"}
	if err := s.CreateGroup(ctx, "main", g); !errors.Is(err, ErrGroupConfig) {
		t.Fatal("cross-team member", err)
	}
}

func TestGroupContextIsolationRemovalAndRejoin(t *testing.T) {
	s, g := groupFixture(t)
	ctx := context.Background()
	a, err := s.GroupContext(ctx, "t", "admin", g.ID, "worker")
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.GroupContext(ctx, "t", "admin", g.ID, "admin")
	if err != nil {
		t.Fatal(err)
	}
	direct, err := s.DirectContext(ctx, "t", "worker", "worker")
	if err != nil {
		t.Fatal(err)
	}
	if a.ID == b.ID || a.ID == direct.ID || a.SessionID == direct.SessionID || a.Kind != "group" || a.Conversation != g.ID {
		t.Fatal("shared context", a, b, direct)
	}
	second := Group{Team: "t", ID: "second", Name: "Other group", Admin: "other", Members: []string{"other", "worker"}}
	if err := s.CreateGroup(ctx, "main", second); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GroupContext(ctx, "t", "admin", second.ID, "worker"); !errors.Is(err, ErrForbidden) {
		t.Fatal("Admin escaped its group", err)
	}
	secondContext, err := s.GroupContext(ctx, "t", "other", second.ID, "worker")
	if err != nil || secondContext.ID == a.ID || secondContext.SessionID == a.SessionID {
		t.Fatal("two groups share a Bot context", secondContext, err)
	}
	if _, err := s.GroupContext(ctx, "t", "worker", g.ID, "admin"); !errors.Is(err, ErrForbidden) {
		t.Fatal("member impersonated Admin", err)
	}
	if _, err := s.ContextBinding(ctx, "t", "admin", direct.ID); !errors.Is(err, ErrForbidden) {
		t.Fatal("Admin read direct history", err)
	}
	q := RunRequest{Team: "t", Actor: "admin", ID: "group-run", Context: a.ID, Request: "group-request", Payload: []byte(`{"text":"hello"}`)}
	if _, _, err := s.AcceptRun(ctx, q); err != nil {
		t.Fatal(err)
	}
	g.Members = []string{"admin", "other"}
	if err := s.UpdateGroup(ctx, "admin", g); !errors.Is(err, ErrGroupBusy) {
		t.Fatal("removed running member", err)
	}
	if err := s.RecordEvent(ctx, RunEvent{Team: "t", Run: q.ID, Generation: 1, Sequence: 1, State: "interrupted"}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateGroup(ctx, "admin", g); !errors.Is(err, ErrGroupBusy) {
		t.Fatal("unknown run allowed membership change", err)
	}
	if err := s.RecordEvent(ctx, RunEvent{Team: "t", Run: q.ID, Generation: 1, Sequence: 2, State: "cancelled"}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateGroup(ctx, "admin", g); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ContextBinding(ctx, "t", "worker", a.ID); !errors.Is(err, ErrForbidden) {
		t.Fatal("removed member retained history access", err)
	}
	q.ID, q.Request = "later", "later"
	q.Actor = "main"
	if _, _, err := s.AcceptRun(ctx, q); !errors.Is(err, ErrForbidden) {
		t.Fatal("Main dispatched removed target", err)
	}
	if _, err := s.ContextBinding(ctx, "t", "main", a.ID); err != nil {
		t.Fatal("Main cannot inspect retained history", err)
	}
	g, _ = s.Group(ctx, "t", "main", g.ID)
	g.Members = append(g.Members, "worker")
	if err := s.UpdateGroup(ctx, "admin", g); err != nil {
		t.Fatal(err)
	}
	restored, err := s.GroupContext(ctx, "t", "admin", g.ID, "worker")
	if err != nil || restored.ID != a.ID || restored.SessionID != a.SessionID {
		t.Fatal("rejoin forked history", restored, err)
	}
}

func TestGroupConcurrentEditsKeepOneRevision(t *testing.T) {
	s, g := groupFixture(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, name := range []string{"one", "two"} {
		wg.Add(1)
		go func() { defer wg.Done(); draft := g; draft.Name = name; errs <- s.UpdateGroup(ctx, "admin", draft) }()
	}
	wg.Wait()
	close(errs)
	success, conflict := 0, 0
	for err := range errs {
		if err == nil {
			success++
		} else if errors.Is(err, ErrConflict) {
			conflict++
		} else {
			t.Fatal(err)
		}
	}
	if success != 1 || conflict != 1 {
		t.Fatal(success, conflict)
	}
}

func TestGroupHostRechecksRevokedMainBeforePrompt(t *testing.T) {
	s, g := groupFixture(t)
	ctx := context.Background()
	main, _ := s.Bot(ctx, "t", "main")
	other, _ := s.Bot(ctx, "t", "other")
	other.Role = "main"
	if err := s.UpdateBot(ctx, "main", other); err != nil {
		t.Fatal(err)
	}
	b, err := s.GroupContext(ctx, "t", "main", g.ID, "worker")
	if err != nil {
		t.Fatal(err)
	}
	runtime := &testRuntime{create: func(_ context.Context, q protocol.SessionRequest) (protocol.SessionResponse, error) {
		main.Role = "member"
		err := s.UpdateBot(ctx, "other", main)
		return protocol.SessionResponse{SessionID: q.SessionID}, err
	}}
	h := NewHost(s, runtime)
	defer h.Disconnect()
	r, err := h.Submit(ctx, "t", "main", b.ID, "revoked", "revoked", Prompt{Text: "must not run"})
	if !errors.Is(err, ErrForbidden) || r.State != "failed" || len(runtime.prompts) != 0 {
		t.Fatalf("stale authority dispatched: %+v %v prompts=%d", r, err, len(runtime.prompts))
	}
}

func TestGroupV3MigrationBackupAndRestart(t *testing.T) {
	ctx := context.Background()
	path := versionOneFixture(t)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("PRAGMA foreign_keys=OFF;" + migrationV2 + ";" + migrationV3 + ";PRAGMA user_version=3"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	g := Group{Team: "t", ID: "persisted", Name: "Persisted", Admin: "worker", Members: []string{"main", "worker"}}
	if err := s.CreateGroup(ctx, "main", g); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, err := s.Group(ctx, "t", "worker", g.ID)
	if err != nil || got.Admin != g.Admin || len(got.Members) != 2 || got.Revision != 1 {
		t.Fatal(got, err)
	}
	paths, _ := filepath.Glob(path + ".backups/v3-*.db")
	if len(paths) != 1 {
		t.Fatal(paths)
	}
	backup, err := inspectBackup(ctx, paths[0])
	if err != nil {
		t.Fatal(err)
	}
	defer backup.Close()
	var version int
	backup.db.QueryRow("PRAGMA user_version").Scan(&version)
	if version != 3 {
		t.Fatal(version)
	}
}

// A3: disposal reports what the Store did. Empty groups are deleted; groups
// with history are archived and restorable with their posts; pending work
// blocks both and leaves the group as it was.
func TestGroupDisposalReportsActualOutcome(t *testing.T) {
	s, g := groupFixture(t)
	ctx := context.Background()
	empty := Group{Team: "t", ID: "empty", Name: "Empty", Admin: "admin", Members: []string{"admin", "other"}}
	if err := s.CreateGroup(ctx, "main", empty); err != nil {
		t.Fatal(err)
	}
	if out, err := s.DeleteGroup(ctx, "t", "main", "empty"); err != nil || out != GroupDeleted {
		t.Fatal("empty group", out, err)
	}
	if _, err := s.Group(ctx, "t", "main", "empty"); err == nil {
		t.Fatal("deleted group still readable")
	}

	p := post(t, s, "busy", "@all work") // queues pending deliveries
	before, err := s.Group(ctx, "t", "main", g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeleteGroup(ctx, "t", "main", g.ID); !errors.Is(err, ErrGroupBusy) {
		t.Fatal("pending delivery did not block delete", err)
	}
	if err := s.ArchiveGroup(ctx, "t", "main", g.ID); !errors.Is(err, ErrGroupBusy) {
		t.Fatal("pending delivery did not block archive", err)
	}
	if after, _ := s.Group(ctx, "t", "main", g.ID); after.Hidden || after.Revision != before.Revision {
		t.Fatal("blocked disposal changed the group")
	}
	for _, d := range p.Deliveries {
		if _, err := s.db.ExecContext(ctx, "UPDATE group_deliveries SET state='cancelled' WHERE team_id='t' AND id=?", d.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.ArchiveGroup(ctx, "t", "admin", g.ID); !errors.Is(err, ErrForbidden) {
		t.Fatal("non-main archived a group", err)
	}
	if out, err := s.DeleteGroup(ctx, "t", "main", g.ID); err != nil || out != GroupArchived {
		t.Fatal("group with history must be archived, not deleted", out, err)
	}
	archived, err := s.Group(ctx, "t", "main", g.ID)
	if err != nil || !archived.Hidden {
		t.Fatal("archived group not kept hidden", err)
	}
	if err := s.SetGroupFlags(ctx, "t", g.ID, false, false, ""); err != nil {
		t.Fatal(err)
	}
	posts, err := s.GroupPosts(ctx, "t", "main", g.ID, 10)
	if err != nil || len(posts) != 1 || posts[0].Text != "@all work" {
		t.Fatal("restored group lost its history", posts, err)
	}
}

// A3: the delete_group tool receipt mirrors the Store outcome.
func TestDeleteGroupToolReceiptMatchesStore(t *testing.T) {
	s, g := groupFixture(t)
	ctx := context.Background()
	h := NewHost(s, &testRuntime{})
	defer h.Disconnect()
	main := Context{Team: "t", Bot: "main", Role: "main"}
	empty := Group{Team: "t", ID: "empty", Name: "Empty", Admin: "admin", Members: []string{"admin", "other"}}
	if err := s.CreateGroup(ctx, "main", empty); err != nil {
		t.Fatal(err)
	}
	got, err := h.handleGroupManageCommand(ctx, main, "", protocol.TeamGroupCommand{Action: "delete", GroupID: "empty"})
	if r, _ := got.(map[string]any); err != nil || r["outcome"] != "deleted" || r["deleted"] != true || r["archived"] != false {
		t.Fatal("empty group receipt", got, err)
	}
	p := post(t, s, "x", "@all hi")
	if _, err := h.handleGroupManageCommand(ctx, main, "", protocol.TeamGroupCommand{Action: "delete", GroupID: g.ID}); !errors.Is(err, ErrGroupBusy) {
		t.Fatal("busy group receipt", err)
	}
	for _, d := range p.Deliveries {
		if _, err := s.db.ExecContext(ctx, "UPDATE group_deliveries SET state='cancelled' WHERE team_id='t' AND id=?", d.ID); err != nil {
			t.Fatal(err)
		}
	}
	got, err = h.handleGroupManageCommand(ctx, main, "", protocol.TeamGroupCommand{Action: "delete", GroupID: g.ID})
	if r, _ := got.(map[string]any); err != nil || r["outcome"] != "archived" || r["deleted"] != false {
		t.Fatal("group with history reported as deleted", got, err)
	}
}
