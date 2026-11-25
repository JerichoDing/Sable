package chat

import (
	"context"
	"fmt"
	"testing"
)

func TestManagerResourceReadyAfterFailedDialAndReconnect(t *testing.T) {
	h := managerFixture(t)
	original := dial
	t.Cleanup(func() { dial = original })
	dial = func(context.Context) (Client, error) { return nil, fmt.Errorf("permission pending") }
	ch := h.manager.Open(t.TempDir(), "resource-ready", nil)
	ready := 0
	h.manager.OnConnected = func() {
		if h.manager.Client() == nil {
			t.Fatal("resource callback ran before connection was installed")
		}
		ready++
	}
	h.manager.Connect()
	h.until(t, func() bool { return ch.ConnErr() != "" })
	if ready != 0 {
		t.Fatal("failed dial loaded resources")
	}
	dial = func(context.Context) (Client, error) { return &configuredManagerClient{h.client}, nil }
	h.manager.Connect()
	h.until(t, func() bool { return ready == 1 })
	h.manager.Connect()
	if ready != 1 {
		t.Fatal("already-connected retry loaded resources twice")
	}
	_ = h.client.Close()
	h.until(t, func() bool { return h.manager.Client() == nil })
	next := newManagerClient()
	dial = func(context.Context) (Client, error) { return &configuredManagerClient{next}, nil }
	h.manager.Connect()
	h.until(t, func() bool { return ready == 2 })
	h.manager.Close()
	rejected := newManagerClient()
	h.manager.UseClient(rejected)
	if ready != 2 || !rejected.closed {
		t.Fatal("closed manager accepted resources from late connection")
	}
}
