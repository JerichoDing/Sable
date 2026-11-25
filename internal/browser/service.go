// Package browser owns managed browser tabs on behalf of host-authenticated
// sessions. Pi tool orchestration remains in the sidecar.
package browser

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"mygo-pilot/internal/pi"
	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/workspace"
)

type session struct {
	root   string
	gate   chan struct{}
	active string
	tabs   map[string]Tab
	// Protected by Service.mu; the operation gate protects tab selection.
	userControl       bool
	agentCancel       context.CancelFunc
	controlGeneration uint64
}

// AuditEntry intentionally omits URLs, selectors, text, scripts and raw errors.
type AuditEntry struct {
	SessionID, TabID, Action string
	At                       time.Time
	Failed                   bool
}
type Service struct {
	mu        sync.Mutex
	launch    chan struct{}
	browser   Engine
	factory   Factory
	closed    bool
	sessions  map[string]*session
	tabScopes map[string]pi.NativeScope
	audit     []AuditEntry
	workbench *workspace.Workbench
	previews  map[string]*preview
	// OnChanged is called off the UI thread; callers must dispatch accordingly.
	OnChanged   func()
	OnPresented func(string)
}

func NewWithFactory(factory Factory, workbench *workspace.Workbench) *Service {
	if workbench == nil {
		workbench = workspace.New("")
	}
	return &Service{factory: factory, workbench: workbench, launch: make(chan struct{}, 1), sessions: map[string]*session{}, tabScopes: map[string]pi.NativeScope{}, previews: map[string]*preview{}}
}
func (s *Service) TabOwner(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tabScopes[id].SessionID
}

// UserOperation is called only by native UI actions. Agent requests must use
// Handle with their transport-authenticated scope instead of selecting an owner.
func (s *Service) UserOperation(ctx context.Context, id, action string, args protocol.BrowserOperation) (protocol.BrowserResult, error) {
	if action == "close" {
		if err := ctx.Err(); err != nil {
			return protocol.BrowserResult{}, err
		}
		_, tab, err := s.nativeTab(id)
		if err != nil {
			return protocol.BrowserResult{}, err
		}
		// Closing the exact target interrupts its pending page operation,
		// without waiting behind the session gate or affecting other targets.
		if err := tab.Close(); err != nil {
			return protocol.BrowserResult{}, err
		}
		meta := tab.CachedMetadata()
		s.mu.Lock()
		s.audit = append(s.audit, AuditEntry{SessionID: s.tabScopes[id].SessionID, TabID: id, Action: action, At: time.Now()})
		if len(s.audit) > 200 {
			s.audit = slices.Clone(s.audit[len(s.audit)-200:])
		}
		s.mu.Unlock()
		if s.OnChanged != nil {
			s.OnChanged()
		}
		return protocol.BrowserResult{Tab: &meta}, nil
	}
	s.mu.Lock()
	scope, ok := s.tabScopes[id]
	s.mu.Unlock()
	if !ok {
		return protocol.BrowserResult{}, fmt.Errorf("tab owner unavailable")
	}
	args.TabID = id
	v, err := s.handle(ctx, scope, protocol.NativeCall{SessionID: scope.SessionID, ProjectRoot: scope.ProjectRoot, Capability: "browser", Action: action, Args: args}, true)
	if err != nil {
		return protocol.BrowserResult{}, err
	}
	return v.(protocol.BrowserResult), nil
}
func (s *Service) Existing() Engine {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.browser != nil && s.browser.Closed() {
		return nil
	}
	return s.browser
}
func (s *Service) Browser(ctx context.Context) (Engine, error) {
	select {
	case s.launch <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-s.launch }()
	s.mu.Lock()
	b, closed := s.browser, s.closed
	s.mu.Unlock()
	if closed {
		return nil, fmt.Errorf("browser service closed")
	}
	if b != nil && !b.Closed() {
		return b, nil
	}
	if b != nil {
		b.Close()
		s.mu.Lock()
		if s.browser == b {
			s.browser = nil
		}
		s.mu.Unlock()
	}
	b, err := s.factory(ctx)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		b.Close()
		return nil, fmt.Errorf("browser service closed")
	}
	s.browser = b
	s.mu.Unlock()
	if native, ok := b.(*NativeEngine); ok {
		native.SetPopupHandler(s.openPopup)
	}
	b.SetOnChanged(func() {
		if s.OnChanged != nil {
			s.OnChanged()
		}
	})
	return b, nil
}
func (s *Service) Close() {
	s.mu.Lock()
	s.closed = true
	b := s.browser
	s.browser = nil
	previews := s.previews
	s.previews = nil
	s.mu.Unlock()
	for _, p := range previews {
		p.close()
	}
	if b != nil {
		b.Close()
	}
}

// CloseBrowser closes the visible browser but keeps the host service usable.
// Existing tab IDs remain closed; an explicit new tab creates a new container.
func (s *Service) CloseBrowser() {
	s.launch <- struct{}{}
	defer func() { <-s.launch }()
	s.mu.Lock()
	b := s.browser
	s.browser = nil
	previews := s.previews
	s.previews = map[string]*preview{}
	s.mu.Unlock()
	for _, p := range previews {
		p.close()
	}
	if b != nil {
		b.Close()
	}
	if s.OnChanged != nil {
		s.OnChanged()
	}
}
func (s *Service) Audit(sessionID string) []AuditEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []AuditEntry{}
	for _, entry := range s.audit {
		if sessionID == "" || entry.SessionID == sessionID {
			out = append(out, entry)
		}
	}
	return out
}

func (s *Service) Handle(ctx context.Context, scope pi.NativeScope, call protocol.NativeCall) (value any, err error) {
	return s.handle(ctx, scope, call, false)
}

// NewUserTab retains transport ownership without treating a native click as
// an Agent operation. It remains available while the user has taken control.
func (s *Service) NewUserTab(ctx context.Context, scope pi.NativeScope) (protocol.BrowserResult, error) {
	v, err := s.handle(ctx, scope, protocol.NativeCall{SessionID: scope.SessionID, ProjectRoot: scope.ProjectRoot, Capability: "browser", Action: "new", Args: protocol.BrowserOperation{}}, true)
	if err != nil {
		return protocol.BrowserResult{}, err
	}
	return v.(protocol.BrowserResult), nil
}

type ControlState struct{ UserControl, AgentRunning bool }

func (s *Service) Control(id string) ControlState {
	s.mu.Lock()
	defer s.mu.Unlock()
	owner := s.sessions[s.tabScopes[id].SessionID]
	if owner == nil {
		return ControlState{}
	}
	return ControlState{UserControl: owner.userControl, AgentRunning: owner.agentCancel != nil}
}

// SetUserControl is native-UI-only. Taking over cancels the current operation
// and rejects queued/new Agent operations for every tab in this session.
// Returning control allows future requests; canceled work is never replayed.
func (s *Service) SetUserControl(id string, enabled bool) error {
	s.mu.Lock()
	owner := s.sessions[s.tabScopes[id].SessionID]
	if owner == nil || s.closed {
		s.mu.Unlock()
		return fmt.Errorf("tab owner unavailable")
	}
	owner.userControl = enabled
	if enabled {
		owner.controlGeneration++
		if owner.agentCancel != nil {
			owner.agentCancel()
		}
	}
	s.mu.Unlock()
	if s.OnChanged != nil {
		s.OnChanged()
	}
	return nil
}

func (s *Service) handle(ctx context.Context, scope pi.NativeScope, call protocol.NativeCall, user bool) (value any, err error) {
	if scope.ReadOnly || scope.SessionID == "" || strings.ContainsAny(scope.SessionID, "/\\") || scope.SessionID == "." || scope.SessionID == ".." || scope.ProjectRoot == "" || scope.SessionID != call.SessionID || scope.ProjectRoot != call.ProjectRoot || call.Capability != "browser" {
		return nil, fmt.Errorf("browser scope denied")
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(call.Args)
	if err != nil {
		return nil, err
	}
	if len(raw) > 2*1024*1024 {
		return nil, fmt.Errorf("browser arguments too large")
	}
	var args protocol.BrowserOperation
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&args); err != nil {
		return nil, fmt.Errorf("invalid browser arguments: %w", err)
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, fmt.Errorf("browser service closed")
	}
	owner := s.sessions[scope.SessionID]
	if owner == nil {
		owner = &session{root: scope.ProjectRoot, gate: make(chan struct{}, 1), tabs: map[string]Tab{}}
		s.sessions[scope.SessionID] = owner
	}
	controlGeneration := owner.controlGeneration
	s.mu.Unlock()
	if owner.root != scope.ProjectRoot {
		return nil, fmt.Errorf("browser project mismatch")
	}
	select {
	case owner.gate <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-owner.gate }()
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if !user && call.Action != "tabs" {
		s.mu.Lock()
		if owner.userControl || owner.controlGeneration != controlGeneration {
			s.mu.Unlock()
			return nil, fmt.Errorf("browser is under user control; wait until the user returns control")
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		owner.agentCancel = cancel
		s.mu.Unlock()
		if s.OnChanged != nil {
			s.OnChanged()
		}
		defer func() {
			cancel()
			s.mu.Lock()
			owner.agentCancel = nil
			s.mu.Unlock()
			if s.OnChanged != nil {
				s.OnChanged()
			}
		}()
	}
	defer func() {
		s.mu.Lock()
		s.audit = append(s.audit, AuditEntry{SessionID: scope.SessionID, TabID: args.TabID, Action: call.Action, At: time.Now(), Failed: err != nil})
		if len(s.audit) > 200 {
			s.audit = slices.Clone(s.audit[len(s.audit)-200:])
		}
		s.mu.Unlock()
		if s.OnChanged != nil {
			s.OnChanged()
		}
	}()
	if call.Action == "tabs" {
		result := protocol.BrowserResult{ActiveTabID: owner.active, Tabs: []protocol.BrowserTab{}}
		for _, t := range owner.tabs {
			result.Tabs = append(result.Tabs, t.CachedMetadata())
		}
		slices.SortFunc(result.Tabs, func(a, b protocol.BrowserTab) int {
			if a.ID < b.ID {
				return -1
			}
			if a.ID > b.ID {
				return 1
			}
			return 0
		})
		return result, nil
	}
	if call.Action == "new" {
		b, e := s.Browser(ctx)
		if e != nil {
			return nil, e
		}
		t, e := b.NewTabContext(ctx)
		if e != nil {
			return nil, e
		}
		s.mu.Lock()
		owner.tabs[t.ID()] = t
		s.tabScopes[t.ID()] = scope
		s.mu.Unlock()
		go func() {
			<-t.Done()
			s.mu.Lock()
			p := s.previews[t.ID()]
			delete(s.previews, t.ID())
			s.mu.Unlock()
			if p != nil {
				p.close()
			}
			if s.OnChanged != nil {
				s.OnChanged()
			}
		}()
		owner.active = t.ID()
		args.TabID = t.ID()
		if args.URL != "" {
			if _, e = t.Execute(ctx, "navigate", args); e != nil {
				_ = t.Close()
				return nil, e
			}
		}
		meta := t.CachedMetadata()
		return protocol.BrowserResult{Tab: &meta, ActiveTabID: owner.active}, nil
	}
	if args.TabID == "" {
		args.TabID = owner.active
	}
	t := owner.tabs[args.TabID]
	if t == nil {
		return nil, fmt.Errorf("tab is not owned by this session; create a tab first")
	}
	if t.CachedMetadata().Closed {
		return nil, fmt.Errorf("tab was closed; choose or create a tab explicitly")
	}
	if call.Action == "close" {
		if e := t.Close(); e != nil {
			return nil, e
		}
		s.mu.Lock()
		p := s.previews[t.ID()]
		delete(s.previews, t.ID())
		s.mu.Unlock()
		if p != nil {
			p.close()
		}
		meta := t.CachedMetadata()
		return protocol.BrowserResult{Tab: &meta, ActiveTabID: owner.active}, nil
	}
	if call.Action == "select_tab" {
		owner.active = t.ID()
		meta := t.CachedMetadata()
		return protocol.BrowserResult{Tab: &meta, ActiveTabID: owner.active}, nil
	}
	if call.Action == "upload" {
		paths, cleanup, e := prepareUpload(ctx, scope, args.Paths)
		if e != nil {
			return nil, e
		}
		defer cleanup()
		args.Paths = paths
	}
	if call.Action == "download" {
		download, e := t.Download(ctx, args)
		if e != nil {
			return nil, e
		}
		path, e := s.saveNamedArtifact(ctx, scope, download.Data, download.Filename)
		if e != nil {
			return nil, e
		}
		meta := t.CachedMetadata()
		return protocol.BrowserResult{Tab: &meta, ActiveTabID: owner.active, ArtifactPath: path}, nil
	}
	action := call.Action
	var pendingPreview *preview
	if action == "preview" {
		p, e := newPreview(scope, args.Path, args.HTML)
		if e != nil {
			return nil, e
		}
		pendingPreview = p
		args.URL = p.url
		action = "navigate"
	}
	r, e := t.Execute(ctx, action, args)
	if e != nil {
		if pendingPreview != nil {
			pendingPreview.close()
		}
		return nil, e
	}
	if action == "present" && s.OnPresented != nil {
		s.OnPresented(t.ID())
	}
	if pendingPreview != nil {
		s.mu.Lock()
		closed := s.closed
		old := s.previews[t.ID()]
		if !closed {
			s.previews[t.ID()] = pendingPreview
		}
		s.mu.Unlock()
		if old != nil {
			old.close()
		}
		if closed {
			pendingPreview.close()
			return nil, fmt.Errorf("browser service closed")
		}
	}
	result := protocol.BrowserResult{Tab: &r.Tab, ActiveTabID: owner.active, Observation: r.Observation, Text: r.Text, Value: r.Value}
	if len(r.PNG) > 0 {
		path, e := s.saveArtifact(ctx, scope, r.PNG)
		if e != nil {
			return nil, e
		}
		result.ArtifactPath = path
		result.ImageBase64 = base64.StdEncoding.EncodeToString(r.PNG)
		result.MimeType = "image/png"
	}
	return result, nil
}

func (s *Service) saveArtifact(ctx context.Context, scope pi.NativeScope, data []byte) (string, error) {
	return s.saveNamedArtifact(ctx, scope, data, "screenshot.png")
}
func (s *Service) saveNamedArtifact(ctx context.Context, scope pi.NativeScope, data []byte, filename string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	base := s.workbench.Base()
	if err := os.MkdirAll(base, 0700); err != nil {
		return "", err
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return "", err
	}
	defer root.Close()
	// Full session hash prevents collisions between legacy eight-character
	// workbench directory names. Root-relative I/O rejects escaping symlinks.
	sum := sha256.Sum256([]byte(scope.SessionID))
	sub := filepath.Join(workspace.Slugify(scope.ProjectRoot), scope.SessionID[:min(8, len(scope.SessionID))], "generated", "browser", hex.EncodeToString(sum[:]))
	if err = root.MkdirAll(sub, 0700); err != nil {
		return "", err
	}
	// A server-suggested name is display metadata, never an output path.
	filename = filepath.Base(strings.ReplaceAll(filename, "\\", "/"))
	filename = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"|?*`, r) {
			return '_'
		}
		return r
	}, filename)
	if filename == "" || filename == "." || filename == ".." || len(filename) > 180 {
		filename = "download.bin"
	}
	name := filepath.Join(sub, fmt.Sprintf("%d-%s", time.Now().UnixNano(), filename))
	f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	_, err = f.Write(data)
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		_ = root.Remove(name)
		return "", err
	}
	return filepath.Join(base, name), nil
}
