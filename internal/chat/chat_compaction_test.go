package chat

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/theme"
)

func TestCompactionEventsDoNotCreateMessagesAndCheckpointOnce(t *testing.T) {
	ch := New("")
	ch.sessionID = "s-compact"
	var got []CompactionCheckpoint
	ch.OnCompaction = func(cp CompactionCheckpoint) { got = append(got, cp) }

	feedEvent(ch, protocol.Event{Type: protocol.EventCompactionStart, SessionID: "s-compact", CompactionReason: "manual"})
	if !ch.compacting || ch.compactionNotice == "" {
		t.Fatalf("compaction start state = compacting=%v notice=%q", ch.compacting, ch.compactionNotice)
	}
	feedEvent(ch, protocol.Event{
		Type: protocol.EventCompactionEnd, SessionID: "s-compact", CompactionReason: "manual",
		CompactionSummary: "保留 API 约束", FirstKeptEntryID: "entry-7", TokensBefore: 1200, EstimatedTokensAfter: 400,
	})
	if ch.compacting || len(ch.messages) != 0 || len(got) != 1 {
		t.Fatalf("compaction result state: compacting=%v messages=%d checkpoints=%d", ch.compacting, len(ch.messages), len(got))
	}
	if got[0].Summary != "保留 API 约束" || got[0].TokensBefore != 1200 {
		t.Fatalf("checkpoint = %+v", got[0])
	}
	// RPC fallback/重复事件不应重复写 checkpoint。
	ch.applyCompactionResult("s-compact", protocol.CompactionResult{
		Summary: "保留 API 约束", FirstKeptEntryID: "entry-7", TokensBefore: 1200, EstimatedTokensAfter: 400,
	}, "manual")
	if len(got) != 1 {
		t.Fatalf("duplicate checkpoint count = %d", len(got))
	}
}

func TestCompactionErrorDoesNotWriteCheckpoint(t *testing.T) {
	ch := New("")
	var called bool
	ch.OnCompaction = func(CompactionCheckpoint) { called = true }
	feedEvent(ch, protocol.Event{Type: protocol.EventCompactionStart, SessionID: "s", CompactionReason: "manual"})
	feedEvent(ch, protocol.Event{Type: protocol.EventCompactionEnd, SessionID: "s", CompactionReason: "manual", Error: "no model"})
	if called || ch.compacting || ch.compactionNotice != "压缩失败：no model" {
		t.Fatalf("error compaction state: called=%v compacting=%v notice=%q", called, ch.compacting, ch.compactionNotice)
	}
}

func TestCompactionHeaderButtonTriggersManualCompact(t *testing.T) {
	ch := New("")
	fake := newFakeClient()
	ch.mu.Lock()
	ch.client = fake
	ch.sessionID = "s-ui"
	ch.mu.Unlock()
	tt := ui.NewTester(ch.View, theme.WindowWidth, theme.WindowHeight)
	tt.Frame()
	if err := tt.Click("会话工具"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("compact-session"); err != nil {
		t.Fatalf("compact button click: %v", err)
	}
	for i := 0; i < 20 && ch.compacting; i++ {
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	if ch.compactionNotice == "" {
		t.Fatal("compact button did not produce state notice")
	}
}

func TestCompactUsesCurrentSessionAndClient(t *testing.T) {
	ch := New("")
	fake := newFakeClient()
	ch.mu.Lock()
	ch.client = fake
	ch.sessionID = "s-manual"
	ch.mu.Unlock()
	ch.Compact("保留错误处理")
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if !ch.compacting {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if ch.compacting || ch.compactionNotice == "" {
		t.Fatalf("manual compact did not settle: compacting=%v notice=%q", ch.compacting, ch.compactionNotice)
	}
}

// Compile-time guard that the fake path still satisfies Client after protocol additions.
var _ Client = (*fakeClient)(nil)
var _ = context.Background
