package team

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"mygo-pilot/internal/protocol"
	"path/filepath"
	"testing"
)

func TestUsageReceiptAtomicDedupACLAndUnknown(t *testing.T) {
	s, path := fixture(t)
	ctx := context.Background()
	rt := &testRuntime{}
	h := NewHost(s, rt)
	defer h.Disconnect()
	if _, err := h.Submit(ctx, "t", "worker", "c", "usage-run", "usage-request", Prompt{Text: "fixture"}); err != nil {
		t.Fatal(err)
	}
	binding, _ := s.ContextBinding(ctx, "t", "worker", "c")
	usage := &protocol.UsageEvidence{Model: "fixture/actual", Status: "sdk", Input: 20, Output: 8, CacheRead: 10, TotalTokens: 38, StopReason: "stop"}
	event := protocol.Event{Type: protocol.EventSessionEnd, SessionID: binding.SessionID, RunID: "usage-run", Outcome: "succeeded", Capabilities: &protocol.ExecutionCapabilities{ReadOnly: true, AdvertisedTools: []string{"read"}}, Messages: []protocol.RunMessageRef{{EntryID: "a", Role: "assistant", Usage: usage}, {EntryID: "t", Role: "tool", Tool: &protocol.ToolResultEvidence{Name: "read", CallID: "tool-call", IsError: true}}}}
	if err := h.HandleEvent(event); err != nil {
		t.Fatal(err)
	}
	if err := h.HandleEvent(event); err != nil {
		t.Fatal(err)
	}
	page, err := s.RunUsagePage(ctx, "t", "main", "c", 0, 10)
	if err != nil || len(page) != 1 || page[0].Execution == nil || page[0].Execution.Messages[0].Usage.TotalTokens != 38 || !page[0].Execution.Messages[1].Tool.IsError {
		t.Fatal(page, err)
	}
	mainContext, err := s.DirectContext(ctx, "t", "main", "main")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.RunUsagePage(ctx, "t", "worker", mainContext.ID, 0, 10); !errors.Is(err, ErrForbidden) {
		t.Fatal("foreign context allowed")
	}
	if _, err := s.RunUsagePage(ctx, "t", "worker", "c", 0, 101); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(page[0].Execution)
	if _, err := s.db.Exec("UPDATE run_execution SET evidence=? WHERE run_id='usage-run'", string(raw)); err == nil {
		t.Fatal("evidence mutable")
	}
	if _, err := h.Submit(ctx, "t", "worker", "c", "unknown-run", "unknown-request", Prompt{Text: "fixture"}); err != nil {
		t.Fatal(err)
	}
	if err := h.HandleEvent(protocol.Event{Type: protocol.EventSessionEnd, SessionID: binding.SessionID, RunID: "unknown-run", Outcome: "cancelled"}); err != nil {
		t.Fatal(err)
	}
	page, err = s.RunUsagePage(ctx, "t", "worker", "c", 0, 1)
	if err != nil || len(page) != 1 || page[0].Execution != nil || page[0].State != "cancelled" {
		t.Fatal(page, err)
	}
	next, err := s.RunUsagePage(ctx, "t", "worker", "c", page[0].Sequence, 1)
	if err != nil || len(next) != 1 || next[0].Run != "usage-run" {
		t.Fatal(next, err)
	}
	if err := h.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	restored, err := reopened.RunUsagePage(ctx, "t", "worker", "c", page[0].Sequence, 1)
	if err != nil || len(restored) != 1 {
		t.Fatal(restored, err)
	}
	restoredRaw, _ := json.Marshal(restored[0].Execution)
	if string(restoredRaw) != string(raw) {
		t.Fatal("evidence changed on reopen")
	}
}

func TestUsageMalformedEvidenceRollsBackTerminal(t *testing.T) {
	s, _ := fixture(t)
	ctx := context.Background()
	h := NewHost(s, &testRuntime{})
	defer h.Disconnect()
	h.Submit(ctx, "t", "worker", "c", "bad-run", "bad-request", Prompt{Text: "fixture"})
	b, _ := s.ContextBinding(ctx, "t", "worker", "c")
	event := protocol.Event{Type: protocol.EventSessionEnd, SessionID: b.SessionID, RunID: "bad-run", Outcome: "succeeded", Messages: []protocol.RunMessageRef{{EntryID: "bad-entry", Role: "assistant", Usage: &protocol.UsageEvidence{Status: "sdk", Input: -2}}}}
	if err := h.HandleEvent(event); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	r, _ := s.Run(ctx, "t", "bad-run")
	if r.State != "running" {
		t.Fatal(r)
	}
	var count int
	s.db.QueryRow("SELECT count(*) FROM message_ledger WHERE run_id='bad-run'").Scan(&count)
	if count != 0 {
		t.Fatal("partial references committed")
	}
	event.Messages[0].Usage = &protocol.UsageEvidence{Model: "fixture/model", Status: "unknown"}
	event.Capabilities = &protocol.ExecutionCapabilities{BotRevision: 1, Assigned: []protocol.CapabilityRevision{{Name: "missing", Kind: "mcp", Revision: 1}}}
	if err := h.HandleEvent(event); !errors.Is(err, ErrConflict) {
		t.Fatal("unknown capability history accepted", err)
	}
	event.Capabilities = nil
	if err := h.HandleEvent(event); err != nil {
		t.Fatal(err)
	}
	page, err := s.RunUsagePage(ctx, "t", "worker", "c", 0, 10)
	if err != nil || page[0].Execution.Messages[0].Usage.Status != "unknown" {
		t.Fatal(page, err)
	}
}

func TestUsageV9MigrationBackup(t *testing.T) {
	ctx := context.Background()
	path := versionOneFixture(t)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("PRAGMA foreign_keys=OFF;" + migrationV2 + ";" + migrationV3 + ";" + migrationV4 + ";" + migrationV5 + ";" + migrationV6 + ";" + migrationV7 + ";" + migrationV8 + ";" + migrationV9 + ";PRAGMA user_version=9"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	backups, _ := filepath.Glob(path + ".backups/v9-*.db")
	if len(backups) != 1 {
		t.Fatal(backups)
	}
	if _, err := s.RunUsagePage(ctx, "t", "worker", "c", 0, 10); err != nil {
		t.Fatal(err)
	}
}
