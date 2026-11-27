package team

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"sable/internal/protocol"
	"slices"
	"sync"
	"testing"
)

func TestGroupMentionRoutingBoundaries(t *testing.T) {
	bots := []Bot{{ID: "a", Name: "Writer"}, {ID: "b", Name: "新 Bot"}, {ID: "c", Name: "新 Bot 2"}, {ID: "d", Name: "Docs"}}
	for _, tt := range []struct {
		text string
		want []string
		bad  bool
	}{
		{"hello", []string{"a"}, false},
		{"@新 Bot 2，@WRITER @Writer", []string{"c", "a"}, false},
		{"`@新 Bot` [@Writer](https://example.test) user@Writer @docs/guide.md", []string{"a"}, false},
		{"```\n@新 Bot 2\n``` @新 Bot", []string{"b"}, false},
		{"``` @新 Bot", []string{"a"}, false},
		{"@Writer-long", nil, true}, {"@unknown", nil, true},
		{"@all", []string{"c", "b", "a", "d"}, false},
	} {
		t.Run(tt.text, func(t *testing.T) {
			got, err := groupTargets(tt.text, bots, "a")
			if tt.bad {
				if !errors.Is(err, ErrGroupPost) {
					t.Fatal(got, err)
				}
				return
			}
			var ids []string
			for _, b := range got {
				ids = append(ids, b.ID)
			}
			if err != nil || !slices.Equal(ids, tt.want) {
				t.Fatal(ids, err)
			}
		})
	}
}

func post(t *testing.T, s *Store, id, text string) GroupPost {
	t.Helper()
	p, err := s.PostGroup(context.Background(), "t", "main", "group", id, text)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestGroupConfirmedMentionsKeepIdentitySeparateFromBody(t *testing.T) {
	bots := []Bot{{ID: "a", Name: "Review"}, {ID: "b", Name: "Review plan"}, {ID: "c", Name: "all"}}
	selected := GroupMention{Bot: "a", Name: "Review"}
	for _, tt := range []struct {
		text     string
		mentions []GroupMention
		want     []string
	}{
		{"plan", []GroupMention{selected}, []string{"a"}},
		{"@Review plan @Review", []GroupMention{selected}, []string{"a", "b"}},
		{"", []GroupMention{{Name: "all"}}, []string{"b", "a", "c"}},
		{"", []GroupMention{{Bot: "c", Name: "all"}}, []string{"c"}},
		{"plan", []GroupMention{{Bot: "removed", Name: "Review"}}, nil},
		{"plan", []GroupMention{{Bot: "b", Name: "Review"}}, nil},
	} {
		targets, err := groupTargetsWithMode(tt.text, bots, "c", "everyone", nil, tt.mentions...)
		if tt.want == nil && !errors.Is(err, ErrGroupPost) || tt.want != nil && err != nil {
			t.Fatal(tt, err)
		}
		var got []string
		for _, target := range targets {
			got = append(got, target.ID)
		}
		if !slices.Equal(got, tt.want) {
			t.Fatalf("%+v: got %v", tt, got)
		}
	}
}

func TestGroupPostAtomicDedupAndACL(t *testing.T) {
	s, g := groupFixture(t)
	ctx := context.Background()
	p := post(t, s, "p", "@all work")
	if len(p.Deliveries) != 2 {
		t.Fatal(p)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := s.PostGroup(ctx, "t", "main", g.ID, "p", "@all work")
			if err != nil || got.Sequence != p.Sequence {
				t.Error(got, err)
			}
		}()
	}
	wg.Wait()
	if _, err := s.PostGroup(ctx, "t", "main", g.ID, "p", "changed"); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if _, err := s.PostGroup(ctx, "t", "worker", g.ID, "member", "@admin peer"); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	if _, err := s.PostGroup(ctx, "t", "main", g.ID, "bad", "@outsider work"); !errors.Is(err, ErrGroupPost) {
		t.Fatal(err)
	}
	posts, err := s.GroupPosts(ctx, "t", "worker", g.ID, 0)
	if err != nil || len(posts) != 1 {
		t.Fatal(posts, err)
	}
	if _, err := s.GroupPosts(ctx, "t", "outsider", g.ID, 0); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	for _, d := range p.Deliveries {
		if d.State != "pending" || d.Run != "" || d.Context == "c" {
			t.Fatal(d)
		}
	}
	if _, err := s.db.Exec("UPDATE group_posts SET body='changed'"); err == nil {
		t.Fatal("mutable user post")
	}
	if _, err := s.db.Exec("UPDATE group_deliveries SET state='accepted'"); err == nil {
		t.Fatal("accepted without a run")
	}
}

func TestGroupQueueFIFOAndNoDuplicateAfterLostAcknowledgement(t *testing.T) {
	s, _ := groupFixture(t)
	ctx := context.Background()
	p := post(t, s, "p", "@Worker first")
	post(t, s, "q", "@Worker second")
	runtime := &testRuntime{}
	h := NewHost(s, runtime)
	defer h.Disconnect()
	if _, err := h.DrainDeliveries(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := h.DrainDeliveries(ctx); err != nil || len(runtime.prompts) != 1 {
		t.Fatal(len(runtime.prompts), err)
	}
	first := runtime.prompts[0]
	if first.RunID != p.Deliveries[0].ID {
		t.Fatal(first)
	}
	end := protocol.Event{Type: protocol.EventSessionEnd, RunID: first.RunID, SessionID: first.SessionID, Outcome: "succeeded", Messages: []protocol.RunMessageRef{{EntryID: "answer", Role: "assistant"}}}
	if err := h.HandleEvent(end); err != nil {
		t.Fatal(err)
	}
	if err := h.HandleEvent(end); err != nil {
		t.Fatal(err)
	}
	runtime.prompt = func(p protocol.PromptRequest) error { return errors.New("lost ack") }
	if _, err := h.DrainDeliveries(ctx); err == nil {
		t.Fatal("expected lost acknowledgement")
	}
	if len(runtime.prompts) != 2 {
		t.Fatal(runtime.prompts)
	}
	if err := h.Disconnect(); err != nil {
		t.Fatal(err)
	}
	next := NewHost(s, runtime)
	defer next.Disconnect()
	if _, err := next.DrainDeliveries(ctx); err != nil || len(runtime.prompts) != 2 {
		t.Fatal("replayed accepted work", err)
	}
	posts, err := s.GroupPosts(ctx, "t", "main", "group", 0)
	if err != nil || posts[0].Deliveries[0].Outcome != "succeeded" || len(posts[0].Deliveries[0].Messages) != 1 || posts[1].Deliveries[0].Outcome != "interrupted" {
		t.Fatal(posts, err)
	}
}

func TestGroupQueueChangedMembershipCancelsWithoutRetargeting(t *testing.T) {
	s, g := groupFixture(t)
	ctx := context.Background()
	p := post(t, s, "p", "@all work")
	g.Admin = "other"
	g.Members = []string{"other", "worker"}
	if err := s.UpdateGroup(ctx, "main", g); err != nil {
		t.Fatal(err)
	}
	// Same retry key is still the original immutable target manifest.
	got := post(t, s, "p", "@all work")
	if got.Revision != p.Revision {
		t.Fatal(got)
	}
	runtime := &testRuntime{}
	h := NewHost(s, runtime)
	defer h.Disconnect()
	if _, err := h.DrainDeliveries(ctx); err != nil {
		t.Fatal(err)
	}
	if len(runtime.prompts) != 0 || len(runtime.creates) != 0 {
		t.Fatal("stale target executed")
	}
	posts, _ := s.GroupPosts(ctx, "t", "main", g.ID, 0)
	for _, d := range posts[0].Deliveries {
		if d.State != "cancelled" || d.Run != "" || d.Reason == "" {
			t.Fatal(d)
		}
	}
}

func TestGroupDeliveryAcceptanceAtomicAndCrashRecovery(t *testing.T) {
	s, g := groupFixture(t)
	ctx := context.Background()
	p := post(t, s, "p", "@Worker crash")
	d := p.Deliveries[0]
	payload, _ := json.Marshal(Prompt{Text: p.Text})
	req := RunRequest{Team: "t", Actor: "main", ID: d.ID, Request: d.ID, Context: d.Context, Payload: payload, delivery: d.ID}
	bad := req
	bad.ID = "forged"
	if r, _, err := s.AcceptRun(ctx, bad); !errors.Is(err, ErrConflict) || r.ID != "" {
		t.Fatal(r, err)
	}
	if _, err := s.Run(ctx, "t", "forged"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("partial accepted run", err)
	}
	r, _, err := s.AcceptRun(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if r.State != "accepted" {
		t.Fatal(r)
	}
	// Crash after committing acceptance but before SDK creation: never retry.
	if err := s.recoverAll(ctx); err != nil {
		t.Fatal(err)
	}
	runtime := &testRuntime{}
	h := NewHost(s, runtime)
	defer h.Disconnect()
	if _, err := h.DrainDeliveries(ctx); err != nil || len(runtime.creates) != 0 {
		t.Fatal(err)
	}
	posts, _ := s.GroupPosts(ctx, "t", "main", g.ID, 0)
	if posts[0].Deliveries[0].State != "accepted" || posts[0].Deliveries[0].Outcome != "interrupted" {
		t.Fatal(posts)
	}
}

func TestGroupQueueConcurrentConsumersAndIndependentScopes(t *testing.T) {
	s, _ := groupFixture(t)
	ctx := context.Background()
	post(t, s, "p", "@all work")
	runtime := &testRuntime{}
	h := NewHost(s, runtime)
	defer h.Disconnect()
	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := h.DrainDeliveries(ctx); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if len(runtime.prompts) != 2 || len(runtime.creates) != 2 {
		t.Fatal(runtime.prompts)
	}
	a, b := runtime.creates[0], runtime.creates[1]
	if a.SessionID == b.SessionID || a.Scope.ContextID == b.Scope.ContextID || a.Scope.BotID == b.Scope.BotID {
		t.Fatal(a, b)
	}
}

func TestGroupV4MigrationAndPendingRestart(t *testing.T) {
	ctx := context.Background()
	path := versionOneFixture(t)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("PRAGMA foreign_keys=OFF;" + migrationV2 + ";" + migrationV3 + ";" + migrationV4 + ";PRAGMA user_version=4"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CreateGroup(ctx, "main", Group{Team: "t", ID: "group", Name: "Group", Admin: "worker", Members: []string{"main", "worker"}}); err != nil {
		t.Fatal(err)
	}
	post(t, s, "p", "restart")
	s.Close()
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	runtime := &testRuntime{}
	h := NewHost(s, runtime)
	defer h.Disconnect()
	if _, err := h.DrainDeliveries(ctx); err != nil || len(runtime.prompts) != 1 {
		t.Fatal(err, runtime.prompts)
	}
	paths, _ := filepath.Glob(path + ".backups/v4-*.db")
	if len(paths) != 1 {
		t.Fatal(paths)
	}
	backup, err := inspectBackup(ctx, paths[0])
	if err != nil {
		t.Fatal(err)
	}
	defer backup.Close()
	var version int
	if err := backup.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 4 {
		t.Fatal(version, err)
	}
}

func TestGroupRenamePreservesQueuedDelivery(t *testing.T) {
	s, g := groupFixture(t)
	p := post(t, s, "rename", "@Worker work")
	g.Name = "Renamed"
	if err := s.UpdateGroup(context.Background(), "main", g); err != nil {
		t.Fatal(err)
	}
	d := p.Deliveries[0]
	payload, _ := json.Marshal(Prompt{Text: p.Text})
	if _, _, err := s.AcceptRun(context.Background(), RunRequest{Team: "t", Actor: "main", ID: d.ID, Request: d.ID, Context: d.Context, Payload: payload, delivery: d.ID}); err != nil {
		t.Fatal(err)
	}
}

func TestGroupDeliveryStaleAcceptanceRollsBackRunAndOutbox(t *testing.T) {
	s, g := groupFixture(t)
	ctx := context.Background()
	p := post(t, s, "p", "@Worker work")
	d := p.Deliveries[0]
	g.Mode = "everyone" // Routing changes invalidate the captured targets.
	if err := s.UpdateGroup(ctx, "main", g); err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(Prompt{Text: p.Text})
	r, _, err := s.AcceptRun(ctx, RunRequest{Team: "t", Actor: "main", ID: d.ID, Request: d.ID, Context: d.Context, Payload: payload, delivery: d.ID})
	if !errors.Is(err, ErrDeliveryStale) || r.ID != "" {
		t.Fatal(r, err)
	}
	if _, err := s.Run(ctx, "t", d.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("partial Run survived", err)
	}
	posts, _ := s.GroupPosts(ctx, "t", "main", g.ID, 0)
	if posts[0].Deliveries[0].State != "pending" || posts[0].Deliveries[0].Run != "" {
		t.Fatal("partial acknowledgement", posts)
	}
}

func TestGroupQueueRevocationDuringCreateKeepsFailedRunVisible(t *testing.T) {
	s, _ := groupFixture(t)
	ctx := context.Background()
	p := post(t, s, "p", "@Worker work")
	other, _ := s.Bot(ctx, "t", "other")
	other.Role = "main"
	if err := s.UpdateBot(ctx, "main", other); err != nil {
		t.Fatal(err)
	}
	main, _ := s.Bot(ctx, "t", "main")
	runtime := &testRuntime{create: func(_ context.Context, q protocol.SessionRequest) (protocol.SessionResponse, error) {
		main.Role = "member"
		err := s.UpdateBot(ctx, "other", main)
		return protocol.SessionResponse{SessionID: q.SessionID}, err
	}}
	h := NewHost(s, runtime)
	defer h.Disconnect()
	var observed []string
	h.deliveryObserver = func(_ context.Context, b Context, r Run, res *protocol.SessionResponse) error {
		observed = append(observed, r.State)
		return nil
	}
	if _, err := h.DrainDeliveries(ctx); err != nil {
		t.Fatal(err)
	}
	if len(runtime.prompts) != 0 {
		t.Fatal("revoked Main dispatched prompt")
	}
	r, err := s.Run(ctx, "t", p.Deliveries[0].ID)
	if err != nil || r.State != "failed" || !slices.Contains(observed, "failed") {
		t.Fatal(r, observed, err)
	}
	posts, err := s.GroupPosts(ctx, "t", "other", "group", 0)
	if err != nil || posts[0].Deliveries[0].State != "accepted" || posts[0].Deliveries[0].Outcome != "failed" {
		t.Fatal(posts, err)
	}
}
