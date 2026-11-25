package chat

import (
	"context"
	"errors"
	"testing"
	"time"

	"mygo-pilot/internal/protocol"
)

type delegationBindingClient struct{ *fakeClient }

func (*delegationBindingClient) ListDelegations(_ context.Context, req protocol.ListDelegationsRequest) (protocol.ListDelegationsResponse, error) {
	return protocol.ListDelegationsResponse{Delegations: []protocol.DelegationInfo{{ID: req.SessionID}}}, nil
}

func (*delegationBindingClient) StopDelegation(_ context.Context, id string) (protocol.DelegationInfo, error) {
	return protocol.DelegationInfo{}, errors.New(id)
}

func TestDelegationReadAndStopRejectTransportABA(t *testing.T) {
	ch := New("")
	queue := make(chan func(), 1)
	ch.manager = NewManager(nil, nil, func(fn func()) { queue <- fn })
	next := func() func() {
		t.Helper()
		select {
		case f := <-queue:
			return f
		case <-time.After(time.Second * 5):
			t.Fatal("delegation worker never dispatched its reply")
			return nil
		}
	}
	a := &delegationBindingClient{newFakeClient()}
	b := &delegationBindingClient{newFakeClient()}
	bind := func(c Client) {
		ch.mu.Lock()
		ch.bindClientLocked(c)
		ch.mu.Unlock()
	}
	bind(a)
	ch.LoadDelegations("stale list")
	oldList := next()
	ch.StopDelegationByID("stale stop")
	oldStop := next()
	bind(b)
	bind(a)
	oldList()
	oldStop()
	if len(ch.Delegations()) != 0 || ch.connErr != "" {
		t.Fatal("old transport reply repopulated the board or replaced the current error")
	}
	ch.LoadDelegations("current list")
	apply := next()
	bind(a) // preparing another operation on the same transport is not a rebind
	apply()
	ch.StopDelegationByID("current stop")
	next()()
	if rows := ch.Delegations(); len(rows) != 1 || rows[0].ID != "current list" || ch.connErr != "current stop" {
		t.Fatalf("current replies were lost: rows=%+v error=%q", rows, ch.connErr)
	}
}
