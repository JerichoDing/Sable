package team

import (
	"context"
	"errors"
	"mygo-pilot/internal/protocol"
	"reflect"
	"testing"
)

type memoryTestRuntime struct {
	testRuntime
	lists    []protocol.ListMemoryRequest
	reads    []protocol.ReadMemoryRequest
	writes   []protocol.WriteMemoryRequest
	archives []protocol.ArchiveMemoryRequest
}

func (r *memoryTestRuntime) ListMemory(_ context.Context, p protocol.ListMemoryRequest) (protocol.ListMemoryResponse, error) {
	r.lists = append(r.lists, p)
	return protocol.ListMemoryResponse{}, nil
}
func (r *memoryTestRuntime) ReadMemory(_ context.Context, p protocol.ReadMemoryRequest) (protocol.ReadMemoryResponse, error) {
	r.reads = append(r.reads, p)
	return protocol.ReadMemoryResponse{}, nil
}
func (r *memoryTestRuntime) WriteMemory(_ context.Context, p protocol.WriteMemoryRequest) (protocol.WriteMemoryResponse, error) {
	r.writes = append(r.writes, p)
	return protocol.WriteMemoryResponse{}, nil
}
func (r *memoryTestRuntime) ArchiveMemory(_ context.Context, p protocol.ArchiveMemoryRequest) error {
	r.archives = append(r.archives, p)
	return nil
}

func TestHostMemoryDerivesScopeAndRefusesForeignActor(t *testing.T) {
	s, _ := fixture(t)
	ctx := context.Background()
	r := &memoryTestRuntime{}
	h := NewHost(s, r)
	defer h.Disconnect()
	if err := s.AddBot(ctx, "t", "main", "other", "Other"); err != nil {
		t.Fatal(err)
	}
	binding, err := s.ContextBinding(ctx, "t", "worker", "c")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.ListMemory(ctx, "t", "other", "c"); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	if _, err = h.WriteMemory(ctx, "t", "other", "c", "project", "x", "stolen", ""); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	if len(r.lists)+len(r.writes) != 0 {
		t.Fatal("unauthorized RPC")
	}
	if _, err = h.ListMemory(ctx, "t", "main", "c"); err != nil {
		t.Fatal(err)
	}
	if _, err = h.ReadMemory(ctx, "t", "worker", "c", "global", "topic.md", "v"); err != nil {
		t.Fatal(err)
	}
	if _, err = h.WriteMemory(ctx, "t", "worker", "c", "project", "topic.md", "draft", ""); err != nil {
		t.Fatal(err)
	}
	if _, err = h.WriteMemory(ctx, "t", "main", "c", "global", "topic.md", "draft", "old-rev"); err != nil {
		t.Fatal(err)
	}
	if err = h.ArchiveMemory(ctx, "t", "worker", "c", "topic.md"); err != nil {
		t.Fatal(err)
	}
	for _, scope := range []*protocol.MemoryContext{r.lists[0].Context, r.reads[0].Context, r.writes[0].Context, r.writes[1].Context, r.archives[0].Context} {
		if scope == nil || scope.ProjectRoot != binding.ProjectRoot || scope.Scope.TeamID != "t" || scope.Scope.BotID != "worker" || scope.Scope.ContextID != "c" {
			t.Fatal(scope)
		}
	}
	if r.reads[0].ProjectRoot != "" || r.reads[0].Version != "v" || r.writes[0].ProjectRoot != binding.ProjectRoot || !r.writes[0].CreateOnly || r.writes[1].CreateOnly || r.writes[1].Rev != "old-rev" {
		t.Fatal("layer/revision lost")
	}
	if _, err = h.ReadMemory(ctx, "t", "worker", "c", "other", "topic.md", ""); err == nil {
		t.Fatal("invalid layer accepted")
	}
	h.Disconnect()
	if _, err = h.ListMemory(ctx, "t", "main", "c"); err == nil {
		t.Fatal("closed Host accepted request")
	}
}

func TestDirectContextStableIndependentAndAuthorized(t *testing.T) {
	s, _ := fixture(t)
	ctx := context.Background()
	a, err := s.DirectContext(ctx, "t", "main", "main")
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.DirectContext(ctx, "t", "worker", "worker")
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.DirectContext(ctx, "t", "main", "worker")
	if err != nil {
		t.Fatal(err)
	}
	if a.ID == b.ID || a.SessionID == b.SessionID || !reflect.DeepEqual(b, again) {
		t.Fatal("context identity changed or shared")
	}
	if _, err = s.DirectContext(ctx, "t", "worker", "main"); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	if _, err = s.DirectContext(ctx, "t", "missing", "missing"); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
}
