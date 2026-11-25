package migration

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/sessions"
)

// fakeImporter 记录导入调用。
type fakeImporter struct {
	mu    sync.Mutex
	calls []protocol.ImportSessionRequest
}

func (f *fakeImporter) ImportSession(_ context.Context, req protocol.ImportSessionRequest) (protocol.SessionResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, req)
	return protocol.SessionResponse{SessionID: "imported"}, nil
}

func TestMigrateAll(t *testing.T) {
	dir := t.TempDir()
	store := sessions.New(dir, filepath.Join(dir, "agent-sessions.json"))
	indexPath := filepath.Join(dir, "agent-sessions.json")
	os.WriteFile(indexPath, []byte(`{"sessions":[
		{"id":"a1","title":"有消息","updatedAt":100},
		{"id":"empty","title":"空会话","updatedAt":100}
	]}`), 0o644)
	os.WriteFile(filepath.Join(dir, "a1.jsonl"), []byte(
		`{"type":"user","message":{"content":[{"type":"text","text":"旧问题"}]}}
{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"思考"},{"type":"text","text":"旧回答"}]}}
`), 0o644)
	os.WriteFile(filepath.Join(dir, "empty.jsonl"), []byte(""), 0o644)

	pi := &fakeImporter{}
	res, err := MigrateAll(context.Background(), store, pi, "/proj")
	if err != nil {
		t.Fatal(err)
	}
	if res.Imported != 1 || res.Skipped != 1 || res.Failed != 0 {
		t.Fatalf("result: %+v", res)
	}
	if len(pi.calls) != 1 {
		t.Fatalf("import calls: %d", len(pi.calls))
	}
	got := pi.calls[0]
	if got.ProjectRoot != "/proj" || len(got.Messages) != 2 {
		t.Fatalf("call: %+v", got)
	}
	if got.Messages[0].Role != "user" || got.Messages[0].Text != "旧问题" {
		t.Fatalf("msg0: %+v", got.Messages[0])
	}
	if got.Messages[1].Thinking != "思考" || got.Messages[1].Text != "旧回答" {
		t.Fatalf("msg1: %+v", got.Messages[1])
	}
}

func TestMigrateAllAlreadyCancelled(t *testing.T) {
	dir := t.TempDir()
	store := sessions.New(dir, filepath.Join(dir, "index.json"))
	if err := os.WriteFile(filepath.Join(dir, "index.json"), []byte(`{"sessions":[{"id":"a"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.jsonl"), []byte(`{"type":"user","message":{"content":[{"type":"text","text":"hello"}]}}`), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	pi := &fakeImporter{}
	res, err := MigrateAll(ctx, store, pi, "/project")
	if err != context.Canceled || len(pi.calls) != 0 || res.Imported != 0 {
		t.Fatalf("cancelled migration imported: %+v, calls=%d, err=%v", res, len(pi.calls), err)
	}
}

type cancellingImporter struct {
	cancel context.CancelFunc
	calls  int
}

func (f *cancellingImporter) ImportSession(ctx context.Context, req protocol.ImportSessionRequest) (protocol.SessionResponse, error) {
	f.calls++
	f.cancel()
	return protocol.SessionResponse{}, ctx.Err()
}

func TestMigrateAllStopsAfterCancellationDuringImport(t *testing.T) {
	dir := t.TempDir()
	store := sessions.New(dir, filepath.Join(dir, "index.json"))
	if err := os.WriteFile(filepath.Join(dir, "index.json"), []byte(`{"sessions":[{"id":"a"},{"id":"b"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a", "b"} {
		if err := os.WriteFile(filepath.Join(dir, id+".jsonl"), []byte(`{"type":"user","message":{"content":[{"type":"text","text":"hello"}]}}`), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	importer := &cancellingImporter{cancel: cancel}
	res, err := MigrateAll(ctx, store, importer, "/project")
	if err != context.Canceled || importer.calls != 1 || res.Failed != 1 || res.Imported != 0 {
		t.Fatalf("migration continued after cancel: %+v, calls=%d, err=%v", res, importer.calls, err)
	}
}
