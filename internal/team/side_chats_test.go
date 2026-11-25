package team

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"

	"mygo-pilot/internal/protocol"
)

func sideChatFixture(t *testing.T) (*Store, *Host, *sideRuntime, SideChat) {
	t.Helper()
	s, _ := fixture(t)
	c, err := s.CreateSideChat(context.Background(), "t", "worker", "c", "side-chat")
	if err != nil {
		t.Fatal(err)
	}
	rt := &sideRuntime{ask: func(_ context.Context, r protocol.SideQuestionRequest) (protocol.SideQuestionResponse, error) {
		return protocol.SideQuestionResponse{SessionID: r.SessionID, QuestionID: r.QuestionID, State: "done", Answer: "answer: " + r.Question, Snapshot: &protocol.SideQuestionSnapshot{Revision: "snapshot", Messages: 2, HistoryTruncated: r.HistoryTruncated}}, nil
	}}
	h := NewHost(s, rt)
	t.Cleanup(func() { _ = h.Disconnect() })
	return s, h, rt, c
}
func TestSideChatsDurableHistoryDedupAndIsolation(t *testing.T) {
	s, h, rt, c := sideChatFixture(t)
	ctx := context.Background()
	base := rt.ask
	var calls int
	rt.ask = func(ctx context.Context, r protocol.SideQuestionRequest) (protocol.SideQuestionResponse, error) {
		calls++
		if r.QuestionID == "followup" && (len(r.History) != 1 || r.History[0].Answer != "answer: first") {
			t.Fatal(r.History)
		}
		return base(ctx, r)
	}
	first, err := h.SendSideQuestion(ctx, "t", "worker", "c", c.ID, "first", "first")
	if err != nil || first.State != "done" {
		t.Fatal(first, err)
	}
	retry, err := h.SendSideQuestion(ctx, "t", "worker", "c", c.ID, "first", "first")
	if err != nil || retry.ID != first.ID || calls != 1 {
		t.Fatal(retry, err, calls)
	}
	if _, err := h.SendSideQuestion(ctx, "t", "worker", "c", c.ID, "first", "changed"); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	follow, err := h.SendSideQuestion(ctx, "t", "worker", "c", c.ID, "followup", "second")
	if err != nil || len(follow.HistoryIDs) != 1 || follow.HistoryIDs[0] != "first" {
		t.Fatal(follow, err)
	}
	other, err := s.CreateSideChat(ctx, "t", "worker", "c", "other-chat")
	if err != nil {
		t.Fatal(err)
	}
	rt.ask = func(ctx context.Context, r protocol.SideQuestionRequest) (protocol.SideQuestionResponse, error) {
		if len(r.History) != 0 {
			t.Fatal("cross-chat history leak", r.History)
		}
		return base(ctx, r)
	}
	if _, err := h.SendSideQuestion(ctx, "t", "worker", "c", other.ID, "isolated", "isolated"); err != nil {
		t.Fatal(err)
	}
	if err := s.AddBot(ctx, "t", "main", "outsider", "Outside"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SideQuestions(ctx, "t", "outsider", "c", c.ID); !errors.Is(err, ErrForbidden) {
		t.Fatal("foreign history", err)
	}
	rows, err := s.SideQuestions(ctx, "t", "main", "c", c.ID)
	if err != nil || len(rows) != 2 {
		t.Fatal(rows, err)
	}
	var runs int
	if err := s.db.QueryRow("SELECT count(*) FROM runs").Scan(&runs); err != nil || runs != 0 {
		t.Fatal(runs, err)
	}
	if _, err := s.db.Exec("UPDATE side_questions SET question='rewrite' WHERE id='first'"); err == nil {
		t.Fatal("immutable question changed")
	}
	if _, err := s.db.Exec("UPDATE side_questions SET result='{}' WHERE id='first'"); err == nil {
		t.Fatal("immutable answer changed")
	}
}

func TestSideChatCancelArchiveAndLateSuccess(t *testing.T) {
	for _, archive := range []bool{false, true} {
		t.Run(fmt.Sprint(archive), func(t *testing.T) {
			s, h, rt, c := sideChatFixture(t)
			ctx := context.Background()
			entered := make(chan struct{})
			release := make(chan struct{})
			rt.ask = func(_ context.Context, r protocol.SideQuestionRequest) (protocol.SideQuestionResponse, error) {
				close(entered)
				<-release
				return protocol.SideQuestionResponse{SessionID: r.SessionID, QuestionID: r.QuestionID, State: "done", Answer: "late answer"}, nil
			}
			result := make(chan SideQuestion, 1)
			errs := make(chan error, 1)
			go func() {
				q, e := h.SendSideQuestion(ctx, "t", "worker", "c", c.ID, "pending", "question")
				result <- q
				errs <- e
			}()
			<-entered
			if _, err := h.SendSideQuestion(ctx, "t", "worker", "c", c.ID, "busy", "another"); err == nil {
				t.Fatal("concurrent question admitted")
			}
			var err error
			if archive {
				err = h.SetSideChatClosed(ctx, "t", "worker", "c", c.ID, true)
			} else {
				err = h.CancelSideQuestion(ctx, "t", "worker", "c", "pending")
			}
			if err != nil {
				t.Fatal(err)
			}
			close(release)
			q := <-result
			if err := <-errs; err != nil || q.State != "cancelled" || (q.Result != nil && q.Result.Answer != "") {
				t.Fatal(q, err)
			}
			if archive {
				if _, err := h.SendSideQuestion(ctx, "t", "worker", "c", c.ID, "closed", "new"); err == nil {
					t.Fatal("archived chat accepted")
				}
				if err := h.SetSideChatClosed(ctx, "t", "worker", "c", c.ID, false); err != nil {
					t.Fatal(err)
				}
			}
			history, err := s.SideQuestions(ctx, "t", "worker", "c", c.ID)
			if err != nil || len(history) != 1 || history[0].State != "cancelled" {
				t.Fatal(history, err)
			}
		})
	}
}

func TestSideChatCompletedHistoryWindowAndTerminalCancellation(t *testing.T) {
	s, h, rt, c := sideChatFixture(t)
	ctx := context.Background()
	base := rt.ask
	for i := 0; i < 22; i++ {
		id := fmt.Sprintf("q%d", i)
		q, err := h.SendSideQuestion(ctx, "t", "worker", "c", c.ID, id, id)
		if err != nil || q.State != "done" {
			t.Fatal(q, err)
		}
	}
	rt.ask = func(ctx context.Context, r protocol.SideQuestionRequest) (protocol.SideQuestionResponse, error) {
		if len(r.History) != 20 || !r.HistoryTruncated || r.History[0].Question != "q2" {
			t.Fatal(r.History, r.HistoryTruncated)
		}
		return base(ctx, r)
	}
	q, err := h.SendSideQuestion(ctx, "t", "worker", "c", c.ID, "last", "last")
	if err != nil || !q.HistoryTruncated {
		t.Fatal(q, err)
	}
	if err := h.CancelSideQuestion(ctx, "t", "worker", "c", q.ID); err != nil {
		t.Fatal(err)
	}
	rows, _ := s.SideQuestions(ctx, "t", "worker", "c", c.ID)
	if rows[len(rows)-1].State != "done" {
		t.Fatal("late cancel rewrote done")
	}
}

func TestSideChatConsumerExitNeverResends(t *testing.T) {
	ctx := context.Background()
	if path := os.Getenv("MYGO_SIDE_EXIT_FIXTURE"); path != "" {
		s, err := Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		b, err := s.ContextBinding(ctx, "t", "worker", "c")
		if err != nil {
			t.Fatal(err)
		}
		if _, _, created, err := s.acceptSideQuestion(ctx, b, "worker", "side", "accepted", "question"); err != nil || !created {
			t.Fatal(created, err)
		}
		os.Exit(23)
	}
	s, path := fixture(t)
	if _, err := s.CreateSideChat(ctx, "t", "worker", "c", "side"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	cmd := exec.Command(os.Args[0], "-test.run=^TestSideChatConsumerExitNeverResends$")
	cmd.Env = append(os.Environ(), "MYGO_SIDE_EXIT_FIXTURE="+path)
	output, err := cmd.CombinedOutput()
	var exited *exec.ExitError
	if !errors.As(err, &exited) || exited.ExitCode() != 23 {
		t.Fatal(string(output), err)
	}
	service := NewService(path)
	defer service.Close()
	var calls atomic.Int32
	rt := &sideRuntime{ask: func(context.Context, protocol.SideQuestionRequest) (protocol.SideQuestionResponse, error) {
		calls.Add(1)
		return protocol.SideQuestionResponse{}, nil
	}}
	h, err := service.Attach(ctx, rt)
	if err != nil {
		t.Fatal(err)
	}
	q, err := h.SendSideQuestion(ctx, "t", "worker", "c", "side", "accepted", "question")
	if err != nil || q.State != "interrupted" || calls.Load() != 0 {
		t.Fatal(q, err, calls.Load())
	}
}

func TestSideChatV8Backup(t *testing.T) {
	ctx := context.Background()
	path := versionOneFixture(t)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("PRAGMA foreign_keys=OFF;" + migrationV2 + ";" + migrationV3 + ";" + migrationV4 + ";" + migrationV5 + ";" + migrationV6 + ";" + migrationV7 + ";" + migrationV8 + ";PRAGMA user_version=8"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	backups, _ := filepath.Glob(path + ".backups/v8-*.db")
	if len(backups) != 1 {
		t.Fatal(backups)
	}
	if _, err := s.CreateSideChat(ctx, "t", "worker", "c", "upgraded"); err != nil {
		t.Fatal(err)
	}
}
