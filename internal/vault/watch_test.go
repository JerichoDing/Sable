package vault

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestVaultWatcher_MyGoWatchFilesNotification(t *testing.T) {
	vaultDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(vaultDir, ".obsidian"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(vaultDir, "notes"), 0o755); err != nil {
		t.Fatal(err)
	}

	var invalidated atomic.Int32
	watcher := NewVaultWatcher(
		MyGoWatcherFactory,
		WatchOptions{
			Debounce: 50 * time.Millisecond,
			MaxDelay: 150 * time.Millisecond,
		},
		func(_ []WatchEvent) {
			invalidated.Add(1)
		},
	)
	defer watcher.Stop()

	subCh, unsub := watcher.Subscribe()
	defer unsub()

	if err := watcher.Start(vaultDir); err != nil {
		t.Fatalf("watcher.Start: %v", err)
	}

	// Give OS watcher a brief moment to attach.
	time.Sleep(80 * time.Millisecond)

	// Ignored directory write (.obsidian) should not trigger an event for .obsidian.
	if err := os.WriteFile(filepath.Join(vaultDir, ".obsidian", "workspace.json"), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}

	// Real note write should trigger a debounced WatchEvent batch.
	notePath := filepath.Join(vaultDir, "notes", "watched.md")
	if err := os.WriteFile(notePath, []byte("# Hello watch\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	deadline := time.After(4 * time.Second)
	seenNote := false
	for !seenNote {
		select {
		case batch := <-subCh:
			for _, ev := range batch {
				if ev.Path == ".obsidian/workspace.json" || ev.Path == ".obsidian" {
					t.Fatalf("unexpected watch event for ignored .obsidian path: %+v", ev)
				}
				if ev.Path == "notes/watched.md" {
					seenNote = true
				}
			}
		case <-deadline:
			t.Fatalf("timed out waiting for mygo.WatchFiles event for notes/watched.md")
		}
	}

	if invalidated.Load() == 0 {
		t.Fatalf("expected onChange invalidation callback to be invoked")
	}
}

type fakeFileWatcher struct {
	events chan []WatchEvent
	closed atomic.Bool
}

func (f *fakeFileWatcher) Next(ctx context.Context) ([]WatchEvent, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case batch, ok := <-f.events:
		if !ok {
			return nil, context.Canceled
		}
		return batch, nil
	}
}

func (f *fakeFileWatcher) Close() error {
	if f.closed.CompareAndSwap(false, true) {
		close(f.events)
	}
	return nil
}

func TestService_WatchInvalidatesWikiLinkIndex(t *testing.T) {
	dataDir := t.TempDir()
	vaultDir := t.TempDir()

	if err := os.MkdirAll(filepath.Join(vaultDir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(vaultDir, "docs", "existing.md"), []byte("# Existing"), 0o644); err != nil {
		t.Fatal(err)
	}

	fw := &fakeFileWatcher{events: make(chan []WatchEvent, 4)}
	svc, err := NewService(ServiceOptions{
		DataDir: dataDir,
		WatcherFactory: func(ctx context.Context, root string, opts WatchOptions) (FileWatcher, error) {
			return fw, nil
		},
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer func() { _ = svc.Close() }()

	if _, _, err := svc.Configure(VaultConfig{RootPath: vaultDir, DisplayName: "Test"}); err != nil {
		t.Fatalf("Configure: %v", err)
	}

	// Build initial WikiLink index.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := svc.WikiLinks().Build(ctx, vaultDir); err != nil {
		t.Fatalf("Build index: %v", err)
	}

	// Initially "later" is missing.
	res, err := svc.ResolveWikiLink("docs/existing.md", "later")
	if err != nil || res.Status != WikiLinkMissing {
		t.Fatalf("before create: (%+v, %v), want missing", res, err)
	}

	// Externally create nested/later.md and simulate a watch event.
	if err := os.MkdirAll(filepath.Join(vaultDir, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(vaultDir, "nested", "later.md"), []byte("# Later"), 0o644); err != nil {
		t.Fatal(err)
	}

	subCh, unsub := svc.SubscribeWatch()
	defer unsub()
	fw.events <- []WatchEvent{{Op: WatchCreate, Path: "nested/later.md"}}

	select {
	case <-subCh:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for watch fanout")
	}

	// Because watch invalidated the index, resolving "later" triggers rebuild and finds nested/later.md.
	_, err = svc.ResolveWikiLink("docs/existing.md", "later")
	if err != nil {
		t.Fatalf("ResolveWikiLink after watch: %v", err)
	}
	if err := svc.WikiLinks().WaitReady(ctx); err != nil {
		t.Fatalf("WaitReady after watch invalidation: %v", err)
	}
	res, err = svc.ResolveWikiLink("docs/existing.md", "later")
	if err != nil || res.Status != WikiLinkFound || res.RelativePath != "nested/later.md" {
		t.Fatalf("after watch rebuild: (%+v, %v), want found nested/later.md", res, err)
	}
}
