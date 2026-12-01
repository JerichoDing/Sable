package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"sable/internal/appenv"
	"sable/internal/chat"
	"sable/internal/pi"
	"sable/internal/protocol"
	"sable/internal/team"
)

// e2eModel serves an OpenAI-compatible streaming endpoint so the real Pi SDK
// inside the compiled sidecar runs without network or credentials. Each reply
// carries a sequence number so the test can tell runs apart.
func e2eModel(t *testing.T) *atomic.Int32 {
	t.Helper()
	var n atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		i := n.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		chunk := func(delta, finish string) string {
			body, _ := json.Marshal(map[string]any{"id": "e2e", "object": "chat.completion.chunk", "choices": []any{map[string]any{"index": 0, "delta": json.RawMessage(delta), "finish_reason": json.RawMessage(finish)}}})
			return "data: " + string(body) + "\n\n"
		}
		fmt.Fprint(w, chunk(fmt.Sprintf(`{"content":"e2e reply %03d"}`, i), "null"))
		fmt.Fprint(w, chunk(`{}`, `"stop"`))
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(server.Close)
	model := map[string]any{"providers": map[string]any{"e2e": map[string]any{
		"baseUrl": server.URL + "/v1", "api": "openai-completions", "apiKey": "local-test-only",
		"models": []any{map[string]any{"id": "local", "name": "E2E fixture", "reasoning": false, "input": []string{"text"}, "contextWindow": 32000, "maxTokens": 1000,
			"cost": map[string]int{"input": 0, "output": 0, "cacheRead": 0, "cacheWrite": 0}}}}}}
	data, err := json.Marshal(model)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(appenv.DataRoot(os.Getenv("HOME")), "agent")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "models.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	return &n
}

// e2eSidecar connects the compiled sidecar and attaches the team Host the way
// the app's observer does. Events are pumped on the test goroutine (not in a
// background loop) so UI assertions stay deterministic.
type e2eSidecar struct {
	t     *testing.T
	ctx   context.Context
	a     *App
	store *team.Store
	host  *team.Host
	c     pi.Client
}

func newE2ESidecar(t *testing.T, ctx context.Context, a *App) *e2eSidecar {
	t.Helper()
	if _, err := os.Stat(filepath.Join("..", "..", "sidecar", "dist", "pi-sidecar")); err != nil && os.Getenv("MYGO_PI_SIDECAR") == "" {
		t.Skip("sidecar/dist/pi-sidecar not built; run scripts/e2e.sh")
	}
	c, err := pi.Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	host, err := a.teamRuntime.Attach(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { host.Disconnect() })
	s, err := a.teamRuntime.Repository(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return &e2eSidecar{t: t, ctx: ctx, a: a, store: s, host: host, c: c}
}

// settle dispatches queued group work and forwards sidecar events until no
// delivery in the group is pending or running, then refreshes the UI state.
func (e *e2eSidecar) settle(group string) []team.GroupPost {
	e.t.Helper()
	for {
		if _, err := e.host.DrainDeliveries(e.ctx); err != nil {
			e.t.Fatal("drain", err)
		}
		posts, err := e.store.GroupPosts(e.ctx, e.a.teamUI.teamID, e.a.teamUI.actor, group, 500)
		if err != nil {
			e.t.Fatal(err)
		}
		busy, states := 0, map[string]int{}
		for _, p := range posts {
			for _, d := range p.Deliveries {
				states[d.State+"/"+d.Outcome+"/"+d.Reason]++
				// Accepted deliveries carry their run's state in Outcome.
				if d.State == "pending" || (d.State == "accepted" && (d.Outcome == "" || d.Outcome == "accepted" || d.Outcome == "running" || d.Outcome == "cancelling")) {
					busy++
				}
			}
		}
		if busy == 0 {
			e.a.refreshTeam()
			return posts
		}
		select {
		case ev, open := <-e.c.Events():
			if !open {
				e.t.Fatal("sidecar disconnected")
			}
			if err := e.host.HandleEvent(ev); err != nil {
				e.t.Fatal("handle event", err)
			}
		case <-time.After(30 * time.Second):
			e.t.Fatalf("timed out with %d deliveries in flight: %v", busy, states)
		case <-e.ctx.Done():
			e.t.Fatal(e.ctx.Err())
		}
	}
}

// TestE2EGroupLifecycleRealSidecar walks the next-phase acceptance path
// through the UI against the compiled sidecar and the real Pi SDK:
// build a team and group → set a group goal and dispatch its tasks → @all
// message → page back to the oldest posts → open an old run's full record
// → archive the group → restore it from the archived list with history intact.
func TestE2EGroupLifecycleRealSidecar(t *testing.T) {
	if testing.Short() {
		t.Skip("e2e")
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("SABLE_ENV", "test")
	t.Setenv("PI_SIDECAR_SESSION_MODE", "")
	requests := e2eModel(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	// 1. Team: Main Bot plus two members, created through the team forms.
	a := groupTestApp(t)
	u := &a.teamUI
	a.nav = "team"
	tt := foundationTester(a, 1000, 1100, a.teamView)
	tt.Frame()

	// 2. Group: created through the group form with Research as Admin.
	scheduleClick(t, tt, "team-group-new")
	scheduleClick(t, tt, "编辑群名称")
	tt.Type("E2E group")
	scheduleClick(t, tt, "群成员 Research")
	scheduleClick(t, tt, "群 Admin Research")
	scheduleClick(t, tt, "群成员 Writer")
	scheduleClick(t, tt, "team-group-save")
	if u.err != "" || len(u.groups) != 1 {
		t.Fatalf("create group: err=%q groups=%d", u.err, len(u.groups))
	}
	g := u.groups[0]

	sc := newE2ESidecar(t, ctx, a)
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	a.sessionManager.TeamRecordReturn = a.teamRecordReturnAction
	t.Cleanup(a.sessionManager.Close)
	a.chat = a.sessionManager.Open(a.projectRoot, "origin", nil)
	a.chats[0] = a.chat
	bots, err := sc.store.Bots(ctx, u.teamID)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	for _, b := range bots {
		names[b.Name] = b.ID
		b.Model = "e2e/local"
		if err := sc.store.UpdateBot(ctx, u.actor, b); err != nil {
			t.Fatal("set fixture model", b.Name, err)
		}
	}

	// 3. History: 55 Admin-routed posts, each answered by a real SDK run.
	for i := 1; i <= 55; i++ {
		if _, err := sc.store.PostGroup(ctx, g.Team, u.actor, g.ID, fmt.Sprintf("seed-%03d", i), fmt.Sprintf("seed message %03d", i)); err != nil {
			t.Fatal(err)
		}
	}
	posts := sc.settle(g.ID)
	for _, p := range posts {
		for _, d := range p.Deliveries {
			if d.Outcome != "succeeded" {
				t.Fatalf("seed delivery %s ended %s/%s (%s)", d.ID, d.State, d.Outcome, d.Reason)
			}
		}
	}

	// The directory preview reads the same persisted messages produced by the
	// SDK-backed group workflow, and refreshes after the deliveries settle.
	tt.Frame()
	scheduleClick(t, tt, "刷新群聊预览")
	if !tt.HasText("seed message 055") {
		t.Fatal("group directory preview missed the latest stored message")
	}

	// 4. Group goal: drafted in the goal panel, planned by the Admin with one
	// task per member, dispatched and executed through the sidecar.
	selectTeamGroupAction(t, a, tt, g.ID, "team-group-open-")
	scheduleClick(t, tt, "group-goal")
	scheduleClick(t, tt, "编辑目标标题")
	tt.Type("Ship release notes")
	scheduleClick(t, tt, "编辑目标说明")
	tt.Type("Collect changes and draft notes")
	scheduleClick(t, tt, "goal-create")
	if u.err != "" || u.goal.State != "draft" {
		t.Fatalf("goal draft: err=%q goal=%+v", u.err, u.goal)
	}
	goal, err := sc.store.ApplyGoal(ctx, g.Team, names["Research"], g.ID, protocol.GroupGoalCommand{
		Action: "start", RequestID: "e2e-start", GoalID: u.goal.ID, Revision: u.goal.Revision,
		Title: "Ship release notes", Objective: "Collect changes and draft notes", Acceptance: "Notes drafted",
		Stages: []protocol.GroupGoalStageSpec{{Title: "Draft", Acceptance: "Each member reports", Tasks: []protocol.GroupGoalTaskSpec{
			{Bot: names["Research"], Task: "List the changes"}, {Bot: names["Writer"], Task: "Draft the notes"},
		}}},
	}, "", false)
	if err != nil {
		t.Fatal("admin plan", err)
	}
	sc.settle(g.ID)
	after, err := sc.store.Goal(ctx, g.Team, u.actor, g.ID, goal.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range after.Plan.Stages[0].Tasks {
		if task.Delivery == "" {
			t.Fatalf("goal task for %s was never dispatched", task.Bot)
		}
	}

	// 5. @all message from the composer reaches every member.
	scheduleClick(t, tt, "group-messages")
	scheduleClick(t, tt, "群消息输入")
	tt.Type("@all 汇报进度")
	scheduleClick(t, tt, "group-send")
	if u.err != "" {
		t.Fatal("send", u.err)
	}
	posts = sc.settle(g.ID)
	last := posts[len(posts)-1]
	if last.Text != "@all 汇报进度" || len(last.Deliveries) != len(g.Members) {
		t.Fatalf("@all post: %+v", last)
	}
	for _, d := range last.Deliveries {
		if d.Outcome != "succeeded" {
			t.Fatalf("@all delivery to %s ended %s/%s (%s)", d.Name, d.State, d.Outcome, d.Reason)
		}
	}

	// 6. Paging: the group opens on the newest page; older pages reach seed-001.
	a.openTeamGroup(u.groups[0])
	tt.Frame()
	if !u.groupHasOlder {
		t.Fatal("first page claims there is no older history")
	}
	for i := 0; u.groupHasOlder; i++ {
		if i > 5 {
			t.Fatal("paging never reached the first post")
		}
		scheduleClick(t, tt, "group-load-older")
		tt.Frame()
	}
	first := u.groupPosts[0]
	if first.Text != "seed message 001" {
		t.Fatalf("oldest loaded post = %q", first.Text)
	}

	// 7. Run record: the oldest post's run opens with the SDK's actual reply.
	d := first.Deliveries[0]
	tt.Scroll(500, 500, 0, -1e6) // the oldest post sits above the paging anchor
	tt.Frame()
	scheduleClick(t, tt, "group-result-"+d.ID)
	tt.Frame()
	p := u.runPage
	if p == nil || !p.loaded || p.err != "" || p.run.ID != d.Run {
		t.Fatalf("run record did not load: page=%+v err=%q nav=%q chat=%v", p, u.err, a.nav, a.chat.TeamRunID())
	}
	if len(p.result.Messages) == 0 || !strings.HasPrefix(p.result.Messages[len(p.result.Messages)-1].Text, "e2e reply ") {
		t.Fatalf("run record lacks the model reply: %+v", p.result.Messages)
	}
	scheduleClick(t, tt, "run-record-back")
	tt.Frame()

	// 8. Archive from the group form; the group is hidden with history kept.
	total := len(posts)
	scheduleClick(t, tt, "group-config-inline")
	scheduleClick(t, tt, "team-group-archive")
	scheduleClick(t, tt, "确认归档群聊")
	if u.err != "" || !u.groups[0].Hidden || !strings.Contains(u.groupNotice, "已归档") {
		t.Fatalf("archive: err=%q hidden=%v notice=%q", u.err, u.groups[0].Hidden, u.groupNotice)
	}

	// 9. Restore through the archived list entry the sidebar renders.
	restored := false
	for _, item := range a.archivedTeamItems() {
		if item.ID == "group-"+g.ID {
			item.Restore()
			restored = true
		}
	}
	if !restored || u.groups[0].Hidden {
		t.Fatal("archived list did not restore the group")
	}
	posts, err = sc.store.GroupPosts(ctx, g.Team, u.actor, g.ID, 500)
	if err != nil || len(posts) != total {
		t.Fatalf("restored group has %d posts, want %d (%v)", len(posts), total, err)
	}
	t.Logf("e2e: %d model requests, %d posts", requests.Load(), total)
}
