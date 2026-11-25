package team

import (
	"context"
	"errors"
	"time"

	"mygo-pilot/internal/protocol"
)

type memoryRuntime interface {
	ListMemory(context.Context, protocol.ListMemoryRequest) (protocol.ListMemoryResponse, error)
	ReadMemory(context.Context, protocol.ReadMemoryRequest) (protocol.ReadMemoryResponse, error)
	WriteMemory(context.Context, protocol.WriteMemoryRequest) (protocol.WriteMemoryResponse, error)
	ArchiveMemory(context.Context, protocol.ArchiveMemoryRequest) error
}

func (h *Host) memoryBinding(ctx context.Context, team, actor, id string) (Context, memoryRuntime, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return Context{}, nil, errors.New("team runtime disconnected")
	}
	b, err := h.store.ContextBinding(ctx, team, actor, id)
	if err != nil {
		return Context{}, nil, err
	}
	r, ok := h.runtime.(memoryRuntime)
	if !ok {
		return Context{}, nil, errors.New("runtime does not support scoped memory")
	}
	return b, r, nil
}
func (b Context) memoryContext() *protocol.MemoryContext {
	return &protocol.MemoryContext{ProjectRoot: b.ProjectRoot, Scope: *b.scope()}
}
func (b Context) memoryRoot(layer string) (string, error) {
	switch layer {
	case "global":
		return "", nil
	case "project":
		return b.ProjectRoot, nil
	}
	return "", errors.New("invalid memory layer")
}

// Product callers cannot supply a filesystem root or another Bot's scope.
func (h *Host) ListMemory(ctx context.Context, team, actor, id string) (protocol.ListMemoryResponse, error) {
	b, r, err := h.memoryBinding(ctx, team, actor, id)
	if err != nil {
		return protocol.ListMemoryResponse{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return r.ListMemory(ctx, protocol.ListMemoryRequest{ProjectRoot: b.ProjectRoot, Context: b.memoryContext()})
}
func (h *Host) ReadMemory(ctx context.Context, team, actor, id, layer, name, version string) (protocol.ReadMemoryResponse, error) {
	b, r, err := h.memoryBinding(ctx, team, actor, id)
	if err != nil {
		return protocol.ReadMemoryResponse{}, err
	}
	root, err := b.memoryRoot(layer)
	if err != nil {
		return protocol.ReadMemoryResponse{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return r.ReadMemory(ctx, protocol.ReadMemoryRequest{ProjectRoot: root, Context: b.memoryContext(), Name: name, Version: version})
}
func (h *Host) WriteMemory(ctx context.Context, team, actor, id, layer, name, content, rev string) (protocol.WriteMemoryResponse, error) {
	b, r, err := h.memoryBinding(ctx, team, actor, id)
	if err != nil {
		return protocol.WriteMemoryResponse{}, err
	}
	root, err := b.memoryRoot(layer)
	if err != nil {
		return protocol.WriteMemoryResponse{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return r.WriteMemory(ctx, protocol.WriteMemoryRequest{ProjectRoot: root, Context: b.memoryContext(), Name: name, Content: content, Rev: rev, CreateOnly: rev == ""})
}
func (h *Host) ArchiveMemory(ctx context.Context, team, actor, id, name string) error {
	b, r, err := h.memoryBinding(ctx, team, actor, id)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return r.ArchiveMemory(ctx, protocol.ArchiveMemoryRequest{ProjectRoot: b.ProjectRoot, Context: b.memoryContext(), Name: name})
}
