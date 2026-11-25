package team

import (
	"context"
	"errors"
	"sable/internal/protocol"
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

func TestValidRunResultPageShortAndChunked(t *testing.T) {
	m := func(id string) protocol.RunResultMessage { return protocol.RunResultMessage{EntryID: id, Text: "x"} }
	part := protocol.RunResultMessage{EntryID: "a", Text: "é😀", Partial: true}
	cases := []struct {
		name    string
		r       protocol.ReadRunResultResponse
		offset  int
		text    int
		chunked bool
		ok      bool
	}{
		{"full page", protocol.ReadRunResultResponse{Total: 3, Messages: []protocol.RunResultMessage{m("a"), m("b")}, NextOffset: 2}, 0, 0, false, true},
		{"short page resumes after it", protocol.ReadRunResultResponse{Total: 3, Messages: []protocol.RunResultMessage{m("a")}, NextOffset: 1}, 0, 0, false, true},
		{"short page skips an entry", protocol.ReadRunResultResponse{Total: 3, Messages: []protocol.RunResultMessage{m("a")}, NextOffset: 2}, 0, 0, false, false},
		{"empty while entries remain", protocol.ReadRunResultResponse{Total: 3, NextOffset: 0}, 0, 0, false, false},
		{"partial needs chunked", protocol.ReadRunResultResponse{Total: 3, Messages: []protocol.RunResultMessage{part}, NextOffset: 0, NextTextOffset: 3}, 0, 0, false, false},
		{"partial counts UTF-16", protocol.ReadRunResultResponse{Total: 3, Messages: []protocol.RunResultMessage{part}, NextOffset: 0, NextTextOffset: 3}, 0, 0, true, true},
		{"partial wrong cursor", protocol.ReadRunResultResponse{Total: 3, Messages: []protocol.RunResultMessage{part}, NextOffset: 1, NextTextOffset: 3}, 0, 0, true, false},
		{"continuation must echo start", protocol.ReadRunResultResponse{Total: 3, Messages: []protocol.RunResultMessage{m("a")}, NextOffset: 1}, 0, 5, true, false},
		{"partial not last", protocol.ReadRunResultResponse{Total: 3, Messages: []protocol.RunResultMessage{part, m("b")}, NextOffset: 2}, 0, 0, true, false},
	}
	for _, c := range cases {
		if got := validRunResultPage(c.r, 3, c.offset, c.text, 2, c.chunked); got != c.ok {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}
