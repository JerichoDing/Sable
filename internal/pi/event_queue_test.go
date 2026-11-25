package pi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"mygo-pilot/internal/protocol"
)

func TestTransportReplayDoesNotLoseEventsOrBlockRPC(t *testing.T) {
	const count = 12000 // Exceeds the old 4096-event eviction threshold.
	release := make(chan struct{})
	defer close(release)
	serverErr := make(chan error, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			serverErr <- err
			return
		}
		defer ws.Close()
		var req protocol.Request
		if err := ws.ReadJSON(&req); err != nil {
			serverErr <- err
			return
		}
		for i := 0; i < count; i++ {
			err := ws.WriteJSON(protocol.Notification{JSONRPC: "2.0", Method: "event", Params: protocol.Event{
				Type: protocol.EventMessageDelta, SessionID: "background", Text: strconv.Itoa(i),
			}})
			if err != nil {
				serverErr <- err
				return
			}
		}
		if err := ws.WriteJSON(protocol.Response{JSONRPC: "2.0", ID: req.ID, Result: map[string]string{"ok": "yes"}}); err != nil {
			serverErr <- err
			return
		}
		serverErr <- nil
		<-release
	}))
	defer server.Close()
	u, _ := url.Parse(server.URL)
	port, _ := strconv.Atoi(u.Port())
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tr, err := dialTransport(ctx, port)
	if err != nil {
		t.Fatal(err)
	}
	defer tr.close()
	var result map[string]string
	// No event consumer exists until the RPC returns. Blocking the socket on
	// event delivery deadlocks here; dropping old events breaks the check below.
	if err := tr.call(ctx, "probe", nil, &result); err != nil {
		t.Fatal(err)
	}
	if result["ok"] != "yes" {
		t.Fatalf("response: %v", result)
	}
	if err := <-serverErr; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < count; i++ {
		select {
		case e, ok := <-tr.events:
			if !ok || e.Text != strconv.Itoa(i) {
				t.Fatalf("event %d: %+v open=%v", i, e, ok)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}

func TestEventQueueDrainsOnDisconnectAndCancelsWithoutConsumer(t *testing.T) {
	q := newEventQueue()
	for i := 0; i < 5000; i++ {
		q.push(protocol.Event{Text: strconv.Itoa(i)})
	}
	q.finish()
	count := 0
	for e := range q.out {
		if e.Text != strconv.Itoa(count) {
			t.Fatal(fmt.Sprintf("event %d: %s", count, e.Text))
		}
		count++
	}
	if count != 5000 {
		t.Fatalf("drained %d", count)
	}
	q = newEventQueue()
	for i := 0; i < 5000; i++ {
		q.push(protocol.Event{})
	}
	q.cancel()
	q.cancel() // Shutdown is idempotent.
	for range q.out {
	}
}
