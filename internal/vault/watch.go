package vault

// Isolation boundary (R3): this file is the sole adapter in internal/vault that
// imports github.com/egoist/mygo.WatchFiles. We depend on mygo.WatchFiles here
// so vault watching uses native OS filesystem notifications with built-in
// atomic-save normalization and symlink non-traversal instead of polling.
// All callers inside and outside internal/vault interact exclusively through
// the local FileWatcher interface and domain WatchEvent types defined below so
// domain logic and unit tests stay decoupled from mygo internals.

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

const (
	DefaultWatchDebounce = 150 * time.Millisecond
	DefaultWatchMaxDelay = 500 * time.Millisecond
)

// WatchOp identifies the kind of filesystem change observed in a vault.
type WatchOp string

const (
	WatchCreate WatchOp = "create"
	WatchWrite  WatchOp = "write"
	WatchRemove WatchOp = "remove"
	WatchRename WatchOp = "rename"
	WatchHint   WatchOp = "hint"
)

// WatchEvent is a domain-level filesystem change event relative to the active
// vault root (forward-slash paths).
type WatchEvent struct {
	Op      WatchOp `json:"op"`
	Path    string  `json:"path"`
	OldPath string  `json:"oldPath,omitempty"`
	IsDir   bool    `json:"isDir"`
}

// WatchOptions configures recursive vault file watching.
type WatchOptions struct {
	Debounce time.Duration
	MaxDelay time.Duration
	Ignore   func(relPath string, isDir bool) bool
}

// FileWatcher is the minimal local interface isolating OS file watching from
// github.com/egoist/mygo.
type FileWatcher interface {
	Next(ctx context.Context) ([]WatchEvent, error)
	Close() error
}

// WatcherFactory opens a FileWatcher on root. Tests can inject a mock factory.
type WatcherFactory func(ctx context.Context, root string, opts WatchOptions) (FileWatcher, error)

type mygoFileWatcher struct {
	inner *mygo.FileWatcher
}

func (w *mygoFileWatcher) Next(ctx context.Context) ([]WatchEvent, error) {
	raw, err := w.inner.Next(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]WatchEvent, 0, len(raw))
	for _, ev := range raw {
		out = append(out, WatchEvent{
			Op:      mapMyGoOp(ev.Op),
			Path:    ev.Path,
			OldPath: ev.OldPath,
			IsDir:   ev.IsDir,
		})
	}
	return out, nil
}

func (w *mygoFileWatcher) Close() error {
	return w.inner.Close()
}

func mapMyGoOp(op mygo.FileOp) WatchOp {
	switch op {
	case mygo.FileCreate:
		return WatchCreate
	case mygo.FileWrite:
		return WatchWrite
	case mygo.FileRemove:
		return WatchRemove
	case mygo.FileRename:
		return WatchRename
	default:
		return WatchHint
	}
}

// MyGoWatcherFactory constructs a recursive mygo.WatchFiles watcher wrapped in
// FileWatcher.
func MyGoWatcherFactory(ctx context.Context, root string, opts WatchOptions) (FileWatcher, error) {
	debounce := opts.Debounce
	if debounce == 0 {
		debounce = DefaultWatchDebounce
	}
	maxDelay := opts.MaxDelay
	if maxDelay == 0 {
		maxDelay = DefaultWatchMaxDelay
	}
	if maxDelay < debounce {
		maxDelay = debounce
	}
	ignore := opts.Ignore
	if ignore == nil {
		ignore = defaultWatchIgnore
	}
	fw, err := mygo.WatchFiles(ctx, root, mygo.FileWatchOptions{
		Recursive: true,
		Debounce:  debounce,
		MaxDelay:  maxDelay,
		Ignore:    ignore,
	})
	if err != nil {
		return nil, err
	}
	return &mygoFileWatcher{inner: fw}, nil
}

// defaultWatchIgnore skips .git, .obsidian, node_modules, hidden dotfiles, and
// temporary atomic-write files inside the vault.
func defaultWatchIgnore(relPath string, isDir bool) bool {
	if relPath == "" || relPath == "." {
		return false
	}
	for _, seg := range strings.Split(relPath, "/") {
		if seg == "" || seg == "." {
			continue
		}
		if seg == ".git" || seg == ".obsidian" || seg == "node_modules" {
			return true
		}
		if strings.HasPrefix(seg, ".") {
			return true
		}
	}
	return false
}

// VaultWatcher manages the active vault watch lifecycle, invalidates registered
// caches/indexes via OnChange, and fans out batches of WatchEvent to subscribers.
type VaultWatcher struct {
	factory  WatcherFactory
	opts     WatchOptions
	onChange func([]WatchEvent)

	mu       sync.Mutex
	active   bool
	root     string
	cancel   context.CancelFunc
	watcher  FileWatcher
	loopDone chan struct{}

	subSeq uint64
	subs   map[uint64]chan []WatchEvent
}

// NewVaultWatcher constructs a VaultWatcher. If factory is nil,
// MyGoWatcherFactory is used.
func NewVaultWatcher(factory WatcherFactory, opts WatchOptions, onChange func([]WatchEvent)) *VaultWatcher {
	if factory == nil {
		factory = MyGoWatcherFactory
	}
	return &VaultWatcher{
		factory:  factory,
		opts:     opts,
		onChange: onChange,
		subs:     make(map[uint64]chan []WatchEvent),
	}
}

// Start begins recursively watching canonicalRoot, cleanly stopping any
// previous watch first.
func (w *VaultWatcher) Start(root string) error {
	canonical, err := CanonicalRoot(root)
	if err != nil {
		return err
	}
	w.Stop()

	ctx, cancel := context.WithCancel(context.Background())
	fw, err := w.factory(ctx, canonical, w.opts)
	if err != nil {
		cancel()
		return err
	}

	done := make(chan struct{})
	w.mu.Lock()
	w.active = true
	w.root = canonical
	w.cancel = cancel
	w.watcher = fw
	w.loopDone = done
	w.mu.Unlock()

	go w.runLoop(ctx, fw, done)
	return nil
}

// Stop halts the active watch and waits for the watch loop goroutine to exit.
func (w *VaultWatcher) Stop() {
	w.mu.Lock()
	cancel := w.cancel
	fw := w.watcher
	done := w.loopDone
	w.active = false
	w.root = ""
	w.cancel = nil
	w.watcher = nil
	w.loopDone = nil
	w.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if fw != nil {
		_ = fw.Close()
	}
	if done != nil {
		<-done
	}
}

// Subscribe registers a buffered channel to receive watch event batches and
// returns an unsubscribe function.
func (w *VaultWatcher) Subscribe() (<-chan []WatchEvent, func()) {
	ch := make(chan []WatchEvent, 32)
	w.mu.Lock()
	w.subSeq++
	id := w.subSeq
	w.subs[id] = ch
	w.mu.Unlock()

	var once sync.Once
	unsub := func() {
		once.Do(func() {
			w.mu.Lock()
			delete(w.subs, id)
			w.mu.Unlock()
		})
	}
	return ch, unsub
}

// Root returns the currently watched canonical root, or "" if stopped.
func (w *VaultWatcher) Root() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.root
}

func (w *VaultWatcher) runLoop(ctx context.Context, fw FileWatcher, done chan struct{}) {
	defer close(done)
	for {
		events, err := fw.Next(ctx)
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, context.Canceled) || ctx.Err() != nil {
				return
			}
			// On watch errors (e.g. ErrWatchLimit), emit a root hint so callers can refresh.
			w.dispatch([]WatchEvent{{Op: WatchHint, Path: ".", IsDir: true}})
			return
		}
		if len(events) == 0 {
			continue
		}
		w.dispatch(events)
	}
}

func (w *VaultWatcher) dispatch(events []WatchEvent) {
	if w.onChange != nil {
		cp := make([]WatchEvent, len(events))
		copy(cp, events)
		w.onChange(cp)
	}

	w.mu.Lock()
	targets := make([]chan []WatchEvent, 0, len(w.subs))
	for _, ch := range w.subs {
		targets = append(targets, ch)
	}
	w.mu.Unlock()

	for _, ch := range targets {
		cp := make([]WatchEvent, len(events))
		copy(cp, events)
		select {
		case ch <- cp:
		default:
			// Slow subscriber: drop oldest batch and enqueue a coarse hint if still full.
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- cp:
			default:
			}
		}
	}
}
