package term

import (
	"strings"
	"testing"
)

func TestAgentOutputStoreIsolatesSessionsAndReplacesSnapshots(t *testing.T) {
	s := NewAgentOutputStore()
	s.Start("session-a", "tool-1", "printf a")
	s.Update("session-a", "tool-1", "first", false)
	s.Update("session-a", "tool-1", "first\nsecond", false)
	s.Start("session-b", "tool-1", "printf b")
	s.Finish("session-b", "tool-1", "b", false, false, "")

	got := s.Snapshot()
	if len(got) != 2 {
		t.Fatalf("snapshot length = %d, want 2: %+v", len(got), got)
	}
	if got[0].SessionID != "session-a" || got[0].Output != "first\nsecond" || got[0].Status != AgentRunning {
		t.Fatalf("session-a record was not replaced: %+v", got[0])
	}
	if got[1].SessionID != "session-b" || got[1].ToolCallID != "tool-1" || got[1].Status != AgentDone {
		t.Fatalf("session-b record missing or overwritten: %+v", got[1])
	}
}

func TestAgentOutputStoreBoundsUnicodeOutput(t *testing.T) {
	s := NewAgentOutputStore()
	s.Start("s", "t", "echo")
	s.Finish("s", "t", strings.Repeat("你", maxAgentOutputBytes), false, false, "")

	got := s.Snapshot()
	if len(got) != 1 || !got[0].Truncated {
		t.Fatalf("expected truncated output: %+v", got)
	}
	if !strings.HasSuffix(got[0].Output, "…（输出已截断）") {
		t.Fatalf("missing truncation marker: %q", got[0].Output[len(got[0].Output)-30:])
	}
	if len([]byte(got[0].Output)) > maxAgentOutputBytes+len([]byte("\n…（输出已截断）")) {
		t.Fatalf("output exceeded bound: %d bytes", len([]byte(got[0].Output)))
	}
}

func TestAgentOutputStoreClearDoesNotAffectNewRecords(t *testing.T) {
	s := NewAgentOutputStore()
	s.Start("s", "t", "pwd")
	s.Clear()
	if got := s.Snapshot(); len(got) != 0 {
		t.Fatalf("snapshot after clear = %+v", got)
	}
	s.Start("s", "t2", "pwd")
	if got := s.Snapshot(); len(got) != 1 || got[0].ToolCallID != "t2" {
		t.Fatalf("store not reusable after clear: %+v", got)
	}
}
