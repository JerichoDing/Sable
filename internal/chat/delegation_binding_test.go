package chat

import (
	"errors"
	"testing"
	"time"

	"sable/internal/protocol"
)

func TestDelegationReadAndStopRejectTransportABA(t *testing.T) {
	ch := New("")
	queue := make(chan func(), 1)
	ch.manager = NewManager(nil, nil, func(fn func()) { queue <- fn })
	ch.LoadCollab = func(parentID string) ([]protocol.DelegationInfo, error) {
		return []protocol.DelegationInfo{{ID: parentID}}, nil
	}
	ch.StopCollab = func(id string) error {
		return errors.New(id)
	}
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
	a := newFakeClient()
	b := newFakeClient()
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
