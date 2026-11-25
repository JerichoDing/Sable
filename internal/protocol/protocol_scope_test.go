package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSessionScopeRoundTrip(t *testing.T) {
	const wire = `{"projectRoot":"/fixture","scope":{"teamId":"team","botId":"bot","contextId":"context"}}`
	var req SessionRequest
	if err := json.Unmarshal([]byte(wire), &req); err != nil {
		t.Fatal(err)
	}
	if req.Scope == nil || *req.Scope != (SessionScope{TeamID: "team", BotID: "bot", ContextID: "context"}) {
		t.Fatalf("scope lost: %+v", req.Scope)
	}
	data, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	var restored SessionRequest
	if err = json.Unmarshal(data, &restored); err != nil || *restored.Scope != *req.Scope {
		t.Fatal("scope round trip", err)
	}
	data, _ = json.Marshal(SessionRequest{ProjectRoot: "/fixture"})
	if strings.Contains(string(data), "scope") {
		t.Fatal("legacy request gained scope")
	}
}
