package connectors

import (
	"mygo-pilot/internal/protocol"
	"testing"
)

func TestMergeEditsKeepsUnseenAndExternallyChangedEntries(t *testing.T) {
	a := protocol.McpServerConfig{Name: "a", Command: "node"}
	b := protocol.McpServerConfig{Name: "b", Command: "node"}
	c := protocol.McpServerConfig{Name: "c", Command: "node"}
	d := protocol.McpServerConfig{Name: "d", Command: "node"}
	changedA, changedB := a, b
	changedA.Description = "external"
	changedB.Description = "editor"
	got, err := MergeEdits([]protocol.McpServerConfig{a, b, c}, []protocol.McpServerConfig{a, changedB, d}, []protocol.McpServerConfig{changedA, b, c, {Name: "unseen", Command: "bun"}})
	if err != nil || len(got) != 4 || got[0].Description != "external" || got[1].Description != "editor" || got[2].Name != "unseen" || got[3].Name != "d" {
		t.Fatalf("delta merge: %+v %v", got, err)
	}
	got, err = MergeEdits(nil, []protocol.McpServerConfig{d}, []protocol.McpServerConfig{a})
	if err != nil || len(got) != 2 || got[0].Name != "a" {
		t.Fatal("initially empty cache erased existing configuration")
	}
}
func TestMergeEditsRejectsConflictingUpdateDeleteAndAdd(t *testing.T) {
	original := protocol.McpServerConfig{Name: "same", Command: "node"}
	edited, external := original, original
	edited.Command = "bun"
	external.Command = "python"
	for _, tc := range []struct{ base, next, current []protocol.McpServerConfig }{
		{[]protocol.McpServerConfig{original}, []protocol.McpServerConfig{edited}, []protocol.McpServerConfig{external}},
		{[]protocol.McpServerConfig{original}, nil, []protocol.McpServerConfig{external}},
		{nil, []protocol.McpServerConfig{edited}, []protocol.McpServerConfig{external}},
		{[]protocol.McpServerConfig{original}, []protocol.McpServerConfig{edited}, nil},
	} {
		if _, err := MergeEdits(tc.base, tc.next, tc.current); err == nil {
			t.Fatal("concurrent conflict accepted")
		}
	}
	if !EqualConfig(original, protocol.McpServerConfig{Name: "same", Command: "node", Env: map[string]string{}, Args: []string{}}) {
		t.Fatal("empty optional values caused false conflict")
	}
}
