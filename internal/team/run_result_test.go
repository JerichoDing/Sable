package team

import (
	"context"
	"errors"
	"mygo-pilot/internal/protocol"
	"testing"
)

type resultRuntime struct {
	testRuntime
	read func(protocol.ReadRunResultRequest) (protocol.ReadRunResultResponse, error)
}

func (r *resultRuntime) ReadRunResult(_ context.Context, q protocol.ReadRunResultRequest) (protocol.ReadRunResultResponse, error) {
	return r.read(q)
}

func TestRunResultExactReferencePaginationAndRevokedReader(t *testing.T) {
	s, _ := groupFixture(t)
	ctx := context.Background()
	post(t, s, "result", "@Worker check")
	rt := &resultRuntime{}
	h := NewHost(s, rt)
	defer h.Disconnect()
	if _, err := h.DrainDeliveries(ctx); err != nil {
		t.Fatal(err)
	}
	p := rt.prompts[0]
	if err := h.HandleEvent(protocol.Event{Type: protocol.EventSessionEnd, RunID: p.RunID, SessionID: p.SessionID, Outcome: "succeeded", Messages: []protocol.RunMessageRef{{EntryID: "answer", Role: "assistant"}}}); err != nil {
		t.Fatal(err)
	}
	rt.read = func(q protocol.ReadRunResultRequest) (protocol.ReadRunResultResponse, error) {
		if q.Scope.BotID != "worker" || q.Scope.ContextID == "c" || q.Scope.TeamID != "t" || q.RunID != p.RunID {
			t.Fatal(q)
		}
		return protocol.ReadRunResultResponse{SessionID: q.SessionID, RunID: q.RunID, State: "succeeded", Messages: []protocol.RunResultMessage{{EntryID: "answer", Text: "exact answer"}}, Total: 1, NextOffset: -1}, nil
	}
	if result, err := h.ReadRunResult(ctx, "t", "admin", p.RunID, 0, 1); err != nil || result.Messages[0].Text != "exact answer" {
		t.Fatal(result, err)
	}
	good := rt.read
	for _, mutate := range []func(*protocol.ReadRunResultResponse){
		func(r *protocol.ReadRunResultResponse) { r.Messages[0].EntryID = "another-run" },
		func(r *protocol.ReadRunResultResponse) { r.NextOffset = 0 },
		func(r *protocol.ReadRunResultResponse) { r.Total = 2 },
		func(r *protocol.ReadRunResultResponse) { r.RunID = "foreign" },
	} {
		rt.read = func(q protocol.ReadRunResultRequest) (protocol.ReadRunResultResponse, error) {
			r, e := good(q)
			mutate(&r)
			return r, e
		}
		if _, err := h.ReadRunResult(ctx, "t", "admin", p.RunID, 0, 1); !errors.Is(err, ErrConflict) {
			t.Fatal("spoofed result", err)
		}
	}
	rt.read = func(q protocol.ReadRunResultRequest) (protocol.ReadRunResultResponse, error) {
		g, e := s.Group(ctx, "t", "main", "group")
		if e != nil {
			t.Fatal(e)
		}
		g.Admin = "worker"
		g.Members = []string{"worker", "other"}
		if e = s.UpdateGroup(ctx, "main", g); e != nil {
			t.Fatal(e)
		}
		return good(q)
	}
	if _, err := h.ReadRunResult(ctx, "t", "admin", p.RunID, 0, 1); !errors.Is(err, ErrForbidden) {
		t.Fatal("revoked reader received text", err)
	}
}
