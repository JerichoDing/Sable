package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"sable/internal/chat"
	"sable/internal/protocol"
	"sable/internal/team"
)

type historyResultRuntime struct {
	recordNavigationRuntime
	prompts []protocol.PromptRequest
	read    func(protocol.ReadRunResultRequest) (protocol.ReadRunResultResponse, error)
}

func (r *historyResultRuntime) Prompt(_ context.Context, p protocol.PromptRequest) error {
	r.prompts = append(r.prompts, p)
	return nil
}
func (r *historyResultRuntime) ReadRunResult(_ context.Context, q protocol.ReadRunResultRequest) (protocol.ReadRunResultResponse, error) {
	return r.read(q)
}

func historyRunTestApp(t *testing.T) (*App, *historyResultRuntime, team.GroupDelivery, *chat.Chat) {
	t.Helper()
	a := groupConversationTestApp(t)
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	a.sessionManager.TeamRecordReturn = a.teamRecordReturnAction
	t.Cleanup(a.sessionManager.Close)
	a.chat = a.sessionManager.Open(a.projectRoot, "origin", nil)
	a.chats[0] = a.chat
	ctx := context.Background()
	s, err := a.teamRuntime.Repository(ctx)
	if err != nil {
		t.Fatal(err)
	}
	rt := &historyResultRuntime{}
	host, err := a.teamRuntime.Attach(ctx, rt)
	if err != nil {
		t.Fatal(err)
	}
	u := &a.teamUI
	post, err := s.PostGroup(ctx, u.teamID, u.actor, "messages", "old-post", "old task")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = host.DrainDeliveries(ctx); err != nil {
		t.Fatal(err)
	}
	prompt := rt.prompts[0]
	var refs []protocol.RunMessageRef
	for i := 0; i < 23; i++ {
		refs = append(refs, protocol.RunMessageRef{EntryID: fmt.Sprintf("answer-%02d", i), Role: "assistant"})
	}
	if err = host.HandleEvent(protocol.Event{Type: protocol.EventSessionEnd, SessionID: prompt.SessionID, RunID: prompt.RunID, Outcome: "succeeded", Messages: refs}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.PostGroup(ctx, u.teamID, u.actor, "messages", "new-post", "new task"); err != nil {
		t.Fatal(err)
	}
	if _, err = host.DrainDeliveries(ctx); err != nil {
		t.Fatal(err)
	}
	d := post.Deliveries[0]
	d.Run = prompt.RunID
	binding, err := s.ContextBinding(ctx, u.teamID, u.actor, d.Context)
	if err != nil {
		t.Fatal(err)
	}
	latest, err := s.LatestContextRun(ctx, u.teamID, u.actor, d.Context)
	if err != nil {
		t.Fatal(err)
	}
	live, err := a.sessionManager.OpenTeam(binding, u.actor, latest)
	if err != nil {
		t.Fatal(err)
	}
	rt.read = func(q protocol.ReadRunResultRequest) (protocol.ReadRunResultResponse, error) {
		if q.RunID != prompt.RunID || q.SessionID != prompt.SessionID {
			t.Fatalf("read wrong run: %+v", q)
		}
		result := protocol.ReadRunResultResponse{RunID: q.RunID, SessionID: q.SessionID, State: "succeeded", Total: 23, NextOffset: -1}
		end := min(23, q.Offset+q.Limit)
		for i := q.Offset; i < end; i++ {
			result.Messages = append(result.Messages, protocol.RunResultMessage{EntryID: refs[i].EntryID, Text: fmt.Sprintf("Original answer %02d", i)})
		}
		if end < 23 {
			result.NextOffset = end
		}
		return result, nil
	}
	a.nav = "team"
	a.openTeamGroup(u.groups[0])
	return a, rt, d, live
}

func TestHistoricalRunReadsExactResultAndPreservesLiveConversation(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark=%v", dark), func(t *testing.T) {
			a, rt, d, live := historyRunTestApp(t)
			liveRun := live.TeamRunID()
			tt := foundationTester(a, 320, 580, func(c *ui.Context) {
				if a.nav == "chat" {
					a.chat.ViewCompact(c)
				} else {
					a.teamView(c)
				}
			})
			tt.SetDark(dark)
			scheduleClick(t, tt, "group-result-"+d.ID)
			p := a.teamUI.runPage
			if p == nil || !p.loaded || p.run.ID != d.Run || live.TeamRunID() != liveRun {
				t.Fatal("historical record changed live run or failed to load")
			}
			if _, ok := tt.Find("Original answer 00"); !ok {
				t.Fatal("missing selected run answer")
			}
			scheduleClick(t, tt, "run-record-next")
			if p.cursor.Offset != 20 || len(p.result.Messages) != 3 {
				t.Fatal("wrong next page", p)
			}
			if _, ok := tt.Find("Original answer 20"); !ok {
				t.Fatal("missing historical next page")
			}
			deepNavigationPreview(t, tt, fmt.Sprintf("historical-run-%v.png", dark))
			good := rt.read
			rt.read = func(protocol.ReadRunResultRequest) (protocol.ReadRunResultResponse, error) {
				return protocol.ReadRunResultResponse{}, errors.New("result offline")
			}
			scheduleClick(t, tt, "run-record-refresh")
			if p.err == "" || p.loaded || len(p.result.Messages) != 0 {
				t.Fatal("failed read retained stale evidence")
			}
			rt.read = func(q protocol.ReadRunResultRequest) (protocol.ReadRunResultResponse, error) {
				result, err := good(q)
				result.RunID = "different-run"
				return result, err
			}
			scheduleClick(t, tt, "重新读取")
			if !strings.Contains(p.err, "一致性核验") || p.loaded || len(p.result.Messages) != 0 {
				t.Fatal("unverified result was exposed or given a configuration error")
			}
			rt.read = good
			scheduleClick(t, tt, "重新读取")
			if p.cursor.Offset != 20 || !p.loaded {
				t.Fatal("retry lost committed page")
			}
			scheduleClick(t, tt, "run-record-current")
			if a.chat != live || live.TeamRunID() != liveRun {
				t.Fatal("explicit current conversation did not preserve current run")
			}
			scheduleClick(t, tt, "返回运行记录")
			if a.teamUI.runPage != p || p.cursor.Offset != 20 {
				t.Fatal("current conversation lost historical page")
			}
			scheduleClick(t, tt, "run-record-back")
			tt.Frame()
			if a.teamUI.runPage != nil || !tt.Focused("group-result-"+d.ID) {
				t.Fatal("historical back lost source focus")
			}
		})
	}
}

func TestHistoricalReadCannotReopenDismissedPage(t *testing.T) {
	a, _, d, _ := historyRunTestApp(t)
	a.openGroupDelivery(d, "group-result-"+d.ID)
	p := a.teamUI.runPage
	var jobs []func()
	a.teamUI.work = func(job func()) { jobs = append(jobs, job) }
	tt := foundationTester(a, 320, 580, a.teamView)
	scheduleClick(t, tt, "run-record-refresh")
	if len(jobs) != 1 || !p.loading {
		t.Fatal("missing deferred read")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.teamUI.runPage != nil {
		t.Fatal("Escape could not leave loading page")
	}
	jobs[0]()
	tt.Frame()
	if a.teamUI.runPage != nil || a.nav != "team" || a.teamUI.groupOpen != "messages" {
		t.Fatal("late result reopened dismissed page")
	}
}

func createHistoryGoal(t *testing.T, a *App, id string, cancel bool) team.Goal {
	t.Helper()
	ctx := context.Background()
	s, err := a.teamRuntime.Repository(ctx)
	if err != nil {
		t.Fatal(err)
	}
	u := &a.teamUI
	g, err := s.ApplyGoal(ctx, u.teamID, u.actor, "messages", protocol.GroupGoalCommand{Action: "draft", RequestID: "draft-" + id, GoalID: id, Title: id, Objective: "Saved objective for " + id}, "", true)
	if err != nil {
		t.Fatal(err)
	}
	if cancel {
		g, err = s.ApplyGoal(ctx, u.teamID, u.actor, "messages", protocol.GroupGoalCommand{Action: "cancel", RequestID: "cancel-" + id, GoalID: id, Revision: g.Revision, Reason: "Finished inspection"}, "", true)
		if err != nil {
			t.Fatal(err)
		}
	}
	return g
}

func TestGoalHistoryPagingDetailBackAndMessageLink(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark=%v", dark), func(t *testing.T) {
			a := groupConversationTestApp(t)
			for i := 0; i < 23; i++ {
				createHistoryGoal(t, a, fmt.Sprintf("goal-%02d", i), true)
			}
			a.nav = "team"
			a.openTeamGroup(a.teamUI.groups[0])
			tt := foundationTester(a, 320, 580, a.teamView)
			tt.SetDark(dark)
			scheduleClick(t, tt, "group-goal")
			a.groupComposer().goalTitle = "keep draft"
			scheduleClick(t, tt, "group-goal-history")
			history := a.teamUI.goalArchive
			tt.Scroll(300, 450, 0, 5000)
			tt.Frame()
			foundationInside(t, foundationRect(t, tt, "goal-history-older"), 320, 580)
			scheduleClick(t, tt, "goal-history-older")
			if len(history.items) != 3 || history.items[2].ID != "goal-00" {
				t.Fatal("wrong historical page", history.items)
			}
			a.openBotCapabilities(a.teamUI.bots[0], false)
			tt.Frame()
			if a.teamUI.goalArchive != nil {
				t.Fatal("history obscured capability navigation")
			}
			scheduleClick(t, tt, "返回团队")
			if a.teamUI.goalArchive != history {
				t.Fatal("nested capability return lost history page")
			}
			scheduleClick(t, tt, "查看目标 goal-00")
			if p := a.teamUI.goalArchive; p == nil || p.goal.ID != "goal-00" || !p.loaded {
				t.Fatal("old goal replaced by latest")
			}
			if _, ok := tt.Find("goal-create"); ok {
				t.Fatal("historical goal exposed new-goal form")
			}
			deepNavigationPreview(t, tt, fmt.Sprintf("historical-goal-%v.png", dark))
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			tt.Frame()
			if a.teamUI.goalArchive != history || len(history.previous) != 1 || !tt.Focused("查看目标 goal-00") {
				t.Fatal("detail return lost page or focus")
			}
			scheduleClick(t, tt, "goal-archive-back")
			tt.Frame()
			if a.teamUI.goalArchive != nil || !a.teamUI.goalOpen || a.groupComposer().goalTitle != "keep draft" || !tt.Focused("group-goal-history") {
				t.Fatal("history return lost source draft/focus")
			}
			scheduleClick(t, tt, "group-back")
			var key string
			for _, post := range a.teamUI.groupPosts {
				if post.Goal == "goal-00" {
					key = "group-post-goal-" + post.ID
					break
				}
			}
			if key == "" {
				t.Fatal("old post missing goal reference")
			}
			scheduleClick(t, tt, key)
			if a.teamUI.goalArchive.goal.ID != "goal-00" {
				t.Fatal("message link opened new goal")
			}
			scheduleClick(t, tt, "goal-archive-back")
			tt.Frame()
			if a.teamUI.goalArchive != nil || a.teamUI.goalOpen || !tt.Focused(key) {
				t.Fatal("message link back lost source")
			}
		})
	}
}

func TestHistoricalRunRejectsMismatchedContext(t *testing.T) {
	a, _, d, live := historyRunTestApp(t)
	ctx := context.Background()
	s, _ := a.teamRuntime.Repository(ctx)
	var otherBot string
	for _, b := range a.teamUI.bots {
		if b.ID != a.teamUI.actor {
			otherBot = b.ID
			break
		}
	}
	binding, err := s.GroupContext(ctx, d.Team, a.teamUI.actor, "messages", otherBot)
	if err != nil {
		t.Fatal(err)
	}
	run, _, err := s.AcceptRun(ctx, team.RunRequest{Team: d.Team, Actor: a.teamUI.actor, Context: binding.ID, ID: "other-run", Request: "other-request", Payload: []byte(`{"text":"other task"}`)})
	if err != nil {
		t.Fatal(err)
	}
	d.Run = run.ID
	liveID := live.TeamRunID()
	a.openGroupDelivery(d, "source")
	if a.teamUI.err == "" || a.teamUI.runPage != nil || a.nav != "team" || live.TeamRunID() != liveID {
		t.Fatal("mismatched run changed the viewed context")
	}
}

func TestGoalReplacedDuringRunInspectionReturnsToOriginalGoal(t *testing.T) {
	for _, duringRead := range []bool{false, true} {
		t.Run(fmt.Sprintf("during-read=%v", duringRead), func(t *testing.T) { testGoalReplacementReturn(t, duringRead) })
	}
}

func testGoalReplacementReturn(t *testing.T, duringRead bool) {
	a := groupConversationTestApp(t)
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	a.sessionManager.TeamRecordReturn = a.teamRecordReturnAction
	t.Cleanup(a.sessionManager.Close)
	a.chat = a.sessionManager.Open(a.projectRoot, "origin", nil)
	a.chats[0] = a.chat
	g := createHistoryGoal(t, a, "old-goal", false)
	ctx := context.Background()
	s, _ := a.teamRuntime.Repository(ctx)
	var err error
	g, err = s.ApplyGoal(ctx, g.Team, a.teamUI.actor, g.Group, protocol.GroupGoalCommand{Action: "start", RequestID: "start-old", GoalID: g.ID, Revision: g.Revision, Title: g.Plan.Title, Objective: g.Plan.Objective, Acceptance: "Evidence", Stages: []protocol.GroupGoalStageSpec{{Title: "Check", Acceptance: "Evidence", Tasks: []protocol.GroupGoalTaskSpec{{Bot: "Research", Task: "Inspect"}}}}}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	host, err := a.teamRuntime.Attach(ctx, recordNavigationRuntime{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = host.DrainDeliveries(ctx); err != nil {
		t.Fatal(err)
	}
	a.nav = "team"
	a.openTeamGroup(a.teamUI.groups[0])
	tt := foundationTester(a, 880, 700, func(c *ui.Context) {
		if a.nav == "chat" {
			a.chat.ViewCompact(c)
		} else {
			a.teamView(c)
		}
	})
	scheduleClick(t, tt, "group-goal")
	key := "goal-result-" + a.teamUI.goal.Plan.Stages[0].Tasks[0].Delivery
	var jobs []func()
	if duringRead {
		a.teamUI.work = func(job func()) { jobs = append(jobs, job) }
	}
	scheduleClick(t, tt, key)
	if !duringRead && a.nav != "chat" {
		t.Fatal("goal run did not open", a.teamUI.err)
	}
	if _, err = s.ApplyGoal(ctx, g.Team, a.teamUI.actor, g.Group, protocol.GroupGoalCommand{Action: "cancel", RequestID: "cancel-old", GoalID: g.ID, Revision: g.Revision, Reason: "Replaced"}, "", true); err != nil {
		t.Fatal(err)
	}
	createHistoryGoal(t, a, "new-goal", false)
	label := "返回群目标"
	if duringRead {
		if len(jobs) != 1 {
			t.Fatal("missing deferred run lookup")
		}
		jobs[0]()
		if len(jobs) != 2 {
			t.Fatal("original goal was not reloaded after replacement")
		}
		jobs[1]()
		a.teamUI.work = func(job func()) { job() }
		label = "返回历史目标"
	} else {
		a.refreshTeam()
	}
	tt.Frame()
	scheduleClick(t, tt, label)
	tt.Frame()
	p := a.teamUI.goalArchive
	if p == nil || p.goal.ID != g.ID || p.goal.State != "cancelled" || !tt.Focused(key) {
		t.Fatal("return substituted new goal or retained stale state")
	}
	if _, ok := tt.Find("goal-pause"); ok {
		t.Fatal("archived goal has mutation controls")
	}
	scheduleClick(t, tt, "goal-archive-back")
	tt.Frame()
	if a.teamUI.goalArchive != nil || a.teamUI.goalOpen || !tt.Focused("group-goal") {
		t.Fatal("old goal back did not return to group messages")
	}
}

// A2: when the first read of the next page fails, 重新读取 retries that page
// rather than the last one that succeeded.
func TestRunRecordRetryContinuesFailedNextPage(t *testing.T) {
	a, rt, d, _ := historyRunTestApp(t)
	tt := foundationTester(a, 320, 580, a.teamView)
	scheduleClick(t, tt, "group-result-"+d.ID)
	p := a.teamUI.runPage
	good := rt.read
	rt.read = func(protocol.ReadRunResultRequest) (protocol.ReadRunResultResponse, error) {
		return protocol.ReadRunResultResponse{}, errors.New("result offline")
	}
	scheduleClick(t, tt, "run-record-next")
	if p.err == "" || p.loaded {
		t.Fatal("failed next page looked loaded")
	}
	rt.read = good
	scheduleClick(t, tt, "run-record-refresh")
	if !p.loaded || p.cursor.Offset != 20 || p.retry != nil {
		t.Fatalf("retry went to %+v instead of the failed page", p.cursor)
	}
	if _, ok := tt.Find("Original answer 20"); !ok {
		t.Fatal("retry did not show the 21st reply")
	}
	scheduleClick(t, tt, "run-record-previous")
	if p.cursor.Offset != 0 {
		t.Fatal("previous lost the first page after a retried next")
	}
}

// A2: a reply larger than one page arrives in parts and the reader still
// reaches the last reply; every part is shown once and in order.
func TestRunRecordChunkedReplyReachesLastEntry(t *testing.T) {
	a, rt, d, _ := historyRunTestApp(t)
	var asked []protocol.ReadRunResultRequest
	rt.read = func(q protocol.ReadRunResultRequest) (protocol.ReadRunResultResponse, error) {
		asked = append(asked, q)
		r := protocol.ReadRunResultResponse{RunID: q.RunID, SessionID: q.SessionID, State: "succeeded", Total: 23}
		switch {
		case q.Offset == 0 && q.TextOffset == 0:
			r.Messages = []protocol.RunResultMessage{{EntryID: "answer-00", Text: "long-part-1", Partial: true}}
			r.NextOffset, r.NextTextOffset = 0, len("long-part-1")
		case q.Offset == 0:
			// The rest of entry 0 plus entries 1..21; the byte budget ends early.
			r.Messages = []protocol.RunResultMessage{{EntryID: "answer-00", Text: "long-part-2", TextOffset: q.TextOffset}}
			for i := 1; i <= 21; i++ {
				r.Messages = append(r.Messages, protocol.RunResultMessage{EntryID: fmt.Sprintf("answer-%02d", i), Text: fmt.Sprintf("Original answer %02d", i)})
			}
			r.Messages = r.Messages[:20]
			r.NextOffset = 20
		default:
			for i := q.Offset; i < 23; i++ {
				r.Messages = append(r.Messages, protocol.RunResultMessage{EntryID: fmt.Sprintf("answer-%02d", i), Text: fmt.Sprintf("Original answer %02d", i)})
			}
			r.NextOffset = -1
		}
		return r, nil
	}
	tt := foundationTester(a, 320, 580, a.teamView)
	scheduleClick(t, tt, "group-result-"+d.ID)
	p := a.teamUI.runPage
	if !p.loaded || !p.result.Messages[0].Partial {
		t.Fatalf("first part not shown: %+v", p.err)
	}
	scheduleClick(t, tt, "run-record-next")
	if !p.loaded || p.cursor != (team.RunResultCursor{Offset: 0, Text: len("long-part-1")}) {
		t.Fatalf("continuation cursor %+v err %q", p.cursor, p.err)
	}
	if _, ok := tt.Find("long-part-2"); !ok {
		t.Fatal("rest of the long reply missing")
	}
	scheduleClick(t, tt, "run-record-next")
	if !p.loaded || p.cursor.Offset != 20 || p.result.NextOffset != -1 {
		t.Fatalf("did not reach last page: %+v %q", p.cursor, p.err)
	}
	if _, ok := tt.Find("Original answer 22"); !ok {
		t.Fatal("last reply unreachable")
	}
	for _, q := range asked {
		if !q.Chunked {
			t.Fatal("record page must request chunked reads")
		}
	}
}
