package chat

import (
	"sable/internal/protocol"
	"testing"
)

func TestMessageEndRetainsPiEntryIdentity(t *testing.T) {
	ch := New("")
	user := &message{id: 1, mine: true, text: "same", done: true}
	ch.messages = []*message{user}
	ch.onMessageEnd(protocol.Event{Type: protocol.EventMessageEnd, Role: "user", Text: "same", EntryID: "user-entry"})
	if len(ch.messages) != 1 || user.entryID != "user-entry" {
		t.Fatalf("live user: %+v", ch.messages)
	}
	reply := ch.newReply()
	ch.messages = append(ch.messages, reply)
	ch.onMessageEnd(protocol.Event{Type: protocol.EventMessageEnd, Role: "assistant", Text: "answer", EntryID: "assistant-entry"})
	if reply.entryID != "assistant-entry" {
		t.Fatalf("live reply entry ID: %q", reply.entryID)
	}
	ch.onMessageEnd(protocol.Event{Type: protocol.EventMessageEnd, Role: "user", Text: "same", Replay: true, EntryID: "second-user-entry"})
	if len(ch.messages) != 3 || ch.messages[2].entryID != "second-user-entry" || ch.messages[0].entryID != "user-entry" {
		t.Fatalf("replayed repeated message: %+v", ch.messages)
	}
}
