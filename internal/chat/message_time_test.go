package chat

import (
	"mygo-pilot/internal/protocol"
	"testing"
	"time"
)

func TestMessageTimeUsesPersistedDateAcrossReplay(t *testing.T) {
	ch := New("")
	stamp := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC).UnixMilli()
	applyHistoryEvent(ch, protocol.Event{Type: protocol.EventMessageEnd, Role: "user", Replay: true, Text: "old user", MessageTS: stamp, TS: stamp + 86400000})
	applyHistoryEvent(ch, protocol.Event{Type: protocol.EventMessageEnd, Role: "assistant", Replay: true, Text: "old answer", MessageTS: stamp + 1000, TS: stamp + 86400000})
	if len(ch.messages) != 2 || ch.messages[0].at.UnixMilli() != stamp || ch.messages[1].at.UnixMilli() != stamp+1000 {
		t.Fatal("replay replaced persisted time")
	}
	ch.messages[len(ch.messages)-1].done = true
	applyHistoryEvent(ch, protocol.Event{Type: protocol.EventMessageEnd, Role: "assistant", Replay: true, Text: "undated", TS: stamp})
	if !ch.messages[len(ch.messages)-1].at.IsZero() {
		t.Fatal("missing history date fabricated")
	}
}
