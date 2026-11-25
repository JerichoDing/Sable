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
	"strconv"
	"strings"
	"sync"
	"time"

	"sable/internal/pi"
	"sable/internal/protocol"
	"sable/internal/workspace"
)

type session struct {
	root       string
	active     string // user-visible active tab ID
	agentTabID string // agent's working tab ID (decoupled from user active tab)
	tabs       map[string]*tabRecord
	lastUsed   time.Time

	source            ExecutionSource
	userFocus         *UserContext
	userControl       bool
	controlGeneration uint64
	agentCancels      map[uint64]context.CancelFunc
	nextCancelID      uint64
}

// AuditEntry intentionally omits URLs, selectors, text, scripts and raw errors.
type AuditEntry struct {
	SessionID, TabID, Action string
	At                       time.Time
	Failed                   bool
}

type ControlState struct {
	UserControl  bool
	AgentRunning bool
}

type Service struct {
	mu                sync.Mutex
	launch            chan struct{}
	browser           Engine
	factory           Factory
	closed            bool
	sessions          map[string]*session
	tabRecords        map[string]*tabRecord
	tabScopes         map[string]pi.NativeScope
	foregroundSession string
	audit             []AuditEntry
	traces            []TraceEntry
	downloads         []DownloadRecord
	workbench         *workspace.Workbench
	previews          map[string]*preview
	previewCapturer   *PreviewCapturer
	now               func() time.Time

	// SearchFallbackTimeout controls how long a Google auto-search waits before
	// falling back to Bing (defaults to DefaultSearchFallbackTimeout = 3s).
	SearchFallbackTimeout time.Duration

	// OnChanged is called off the UI thread; callers must dispatch accordingly.
	OnChanged   func()
	OnPresented func(string)
	OnDownload  func(DownloadRecord)
}

func NewWithFactory(factory Factory, workbench *workspace.Workbench) *Service {
	if workbench == nil {
		workbench = workspace.New("")
	}
	return &Service{
		factory:               factory,
		workbench:             workbench,
		launch:                make(chan struct{}, 1),
		sessions:              map[string]*session{},
		tabRecords:            map[string]*tabRecord{},
		tabScopes:             map[string]pi.NativeScope{},
		previews:              map[string]*preview{},
		previewCapturer:       NewPreviewCapturer(),
		now:                   time.Now,
		SearchFallbackTimeout: DefaultSearchFallbackTimeout,
	}
}

func (s *Service) TabOwner(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tabScopes[id].SessionID
}

// SetForegroundSession marks the currently visible user session so background
// session LRU eviction never targets it.
func (s *Service) SetForegroundSession(sessionID string) {
	s.mu.Lock()
	s.foregroundSession = sessionID
	if sess := s.sessions[sessionID]; sess != nil {
		sess.lastUsed = s.now()
	}
	s.mu.Unlock()
}

// RecordUserFocus updates the lightweight UserContext snapshot (no page body)
// whenever the user manually switches to or navigates a visible tab.
func (s *Service) RecordUserFocus(sessionID, tabID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	owner := s.sessions[sessionID]
	if owner == nil {
		return
	}
	rec := owner.tabs[tabID]
	if rec == nil {
		return
	}
	meta := rec.metadata()
	if meta.Closed {
		return
	}
	rec.retained = true
	rec.lastUsed = s.now()
	owner.active = tabID
	owner.lastUsed = s.now()
	owner.userFocus = &UserContext{
		ActiveTabID: meta.ID,
		URL:         meta.URL,
		Title:       meta.Title,
	}
}

// UserContext returns the lightweight browsing focus for PromptRequest injection.
func (s *Service) UserContext(sessionID string) *UserContext {
	s.mu.Lock()
	defer s.mu.Unlock()
	owner := s.sessions[sessionID]
	if owner == nil {
		return nil
	}
	tabID := owner.active
	if tabID == "" && owner.userFocus != nil {
		tabID = owner.userFocus.ActiveTabID
	}
	if tabID != "" {
		if rec := owner.tabs[tabID]; rec != nil {
			meta := rec.metadata()
			if !meta.Closed && rec.retained {
				return &UserContext{
					ActiveTabID: meta.ID,
					URL:         meta.URL,
					Title:       meta.Title,
				}
			}
		}
	}
	return nil
}

// SetSessionExecutionSource overrides the execution source for a session.
func (s *Service) SetSessionExecutionSource(sessionID string, src ExecutionSource) {
	s.mu.Lock()
	if sess := s.sessions[sessionID]; sess != nil {
		sess.source = src
	}
	s.mu.Unlock()
}

// SessionExecutionSource returns who owns active execution in sessionID.
func (s *Service) SessionExecutionSource(sessionID string) ExecutionSource {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sess := s.sessions[sessionID]; sess != nil && sess.source != "" {
		return sess.source
	}
	return SourceUser
}

// IsSessionRunning returns true while at least one Agent browser call is active.
func (s *Service) IsSessionRunning(sessionID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.sessions[sessionID]
	return sess != nil && len(sess.agentCancels) > 0
}

// CancelSession immediately interrupts all in-flight Agent operations and
// stops network loading on every tab owned by sessionID.
func (s *Service) CancelSession(sessionID string) {
	var cancels []context.CancelFunc
	var tabs []Tab

	s.mu.Lock()
	if sess := s.sessions[sessionID]; sess != nil {
		for id, fn := range sess.agentCancels {
			cancels = append(cancels, fn)
			delete(sess.agentCancels, id)
		}
		for _, rec := range sess.tabs {
			if !rec.tab.CachedMetadata().Closed {
				tabs = append(tabs, rec.tab)
			}
		}
		s.appendTraceLocked(TraceEntry{
			Kind:      "lifecycle",
			SessionID: sessionID,
			Action:    "cancel_session",
			At:        s.now(),
		})
	}
	s.mu.Unlock()

	for _, fn := range cancels {
		fn()
	}
	for _, t := range tabs {
		if stoppable, ok := t.(StoppableTab); ok {
			stoppable.StopLoading()
		}
	}
	if s.OnChanged != nil {
		s.OnChanged()
	}
}

// CloseSession cancels in-flight work, closes all tabs & previews owned by
// sessionID, and removes the session state.
func (s *Service) CloseSession(sessionID string) error {
	s.CancelSession(sessionID)

	var toClose []Tab
	var previews []*preview

	s.mu.Lock()
	sess := s.sessions[sessionID]
	if sess != nil {
		for id, rec := range sess.tabs {
			if !rec.tab.CachedMetadata().Closed {
				toClose = append(toClose, rec.tab)
			}
			if p := s.previews[id]; p != nil {
				previews = append(previews, p)
				delete(s.previews, id)
			}
			delete(s.tabRecords, id)
			delete(s.tabScopes, id)
		}
		delete(s.sessions, sessionID)
		s.appendTraceLocked(TraceEntry{
			Kind:      "lifecycle",
			SessionID: sessionID,
			Action:    "close_session",
			At:        s.now(),
		})
	}
	s.mu.Unlock()

	for _, p := range previews {
		p.close()
	}
	for _, t := range toClose {
		s.previewCapturer.Invalidate(t.ID())
		_ = t.Close()
	}
	if s.OnChanged != nil {
		s.OnChanged()
	}
	return nil
}

// UserOperation is called only by native UI actions. Agent requests must use
// Handle with their transport-authenticated scope instead of selecting an owner.
func (s *Service) UserOperation(ctx context.Context, id, action string, args protocol.BrowserOperation) (protocol.BrowserResult, error) {
	canonical := NormalizeAction(action)
	if canonical == "close_tab" {
		if err := ctx.Err(); err != nil {
			return protocol.BrowserResult{}, err
		}
		_, rec, err := s.nativeTab(id)
		if err != nil {
			return protocol.BrowserResult{}, err
		}
		if err := rec.tab.Close(); err != nil {
			return protocol.BrowserResult{}, err
		}
		s.closeTabPreview(id)
		s.previewCapturer.Invalidate(id)
		meta := rec.metadata()
		s.mu.Lock()
		s.appendAuditLocked(AuditEntry{SessionID: rec.sessionID, TabID: id, Action: action, At: s.now()})
		s.mu.Unlock()
		if s.OnChanged != nil {
			s.OnChanged()
		}
		return Result{Tab: &meta}.ToProtocol(), nil
	}
	s.mu.Lock()
	scope, ok := s.tabScopes[id]
	s.mu.Unlock()
	if !ok {
		return protocol.BrowserResult{}, fmt.Errorf("tab owner unavailable")
	}
	op := operationFromProtocol(args)
	op.TabID = id
	res, err := s.handle(ctx, scope, protocol.NativeCall{
		SessionID:   scope.SessionID,
		ProjectRoot: scope.ProjectRoot,
		Capability:  "browser",
		Action:      action,
		Args:        op,
	}, true)
	if err != nil {
		return protocol.BrowserResult{}, err
	}
	return res.ToProtocol(), nil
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
		native.SetDownloadHandler(s.recordDownload)
	}
	b.SetOnChanged(func() {
		if s.OnChanged != nil {
			s.OnChanged()
		}
	})
	return b, nil
}

func (s *Service) recordDownload(rec DownloadRecord) {
	s.mu.Lock()
	sessionID := s.tabScopes[rec.TabID].SessionID
	s.downloads = append(s.downloads, rec)
	if len(s.downloads) > 100 {
		s.downloads = slices.Clone(s.downloads[len(s.downloads)-100:])
	}
	s.appendTraceLocked(TraceEntry{
		Kind:      "download",
		SessionID: sessionID,
		TabID:     rec.TabID,
		Action:    "download_" + rec.Status,
		Detail:    rec.SuggestedName,
		Failed:    rec.Status == "failed" || rec.Status == "blocked",
		At:        rec.At,
	})
	cb := s.OnDownload
	changed := s.OnChanged
	s.mu.Unlock()
	if cb != nil {
		cb(rec)
	}
	if changed != nil {
		changed()
	}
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

// CloseBrowser closes the browser container while keeping the host service usable.
// Existing tab IDs remain closed; an explicit new tab creates a fresh container.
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
	out := make([]AuditEntry, 0, len(s.audit))
	for _, entry := range s.audit {
		if sessionID == "" || entry.SessionID == sessionID {
			out = append(out, entry)
		}
	}
	return out
}

func (s *Service) Traces(sessionID string) []TraceEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]TraceEntry, 0, len(s.traces))
	for _, entry := range s.traces {
		if sessionID == "" || entry.SessionID == sessionID {
			out = append(out, entry)
		}
	}
	return out
}

func (s *Service) Downloads(sessionID string) []DownloadRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]DownloadRecord, 0, len(s.downloads))
	for _, rec := range s.downloads {
		if sessionID == "" || s.tabScopes[rec.TabID].SessionID == sessionID {
			out = append(out, rec)
		}
	}
	return out
}

func (s *Service) Handle(ctx context.Context, scope pi.NativeScope, call protocol.NativeCall) (any, error) {
	return s.handle(ctx, scope, call, false)
}

// NewUserTab creates a permanently retained user tab. It remains available even
// while the user has taken over control from the Agent.
func (s *Service) NewUserTab(ctx context.Context, scope pi.NativeScope) (protocol.BrowserResult, error) {
	res, err := s.handle(ctx, scope, protocol.NativeCall{
		SessionID:   scope.SessionID,
		ProjectRoot: scope.ProjectRoot,
		Capability:  "browser",
		Action:      "new_tab",
		Args:        Operation{Present: true},
	}, true)
	if err != nil {
		return protocol.BrowserResult{}, err
	}
	return res.ToProtocol(), nil
}

func (s *Service) Control(id string) ControlState {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec := s.tabRecords[id]
	if rec == nil {
		return ControlState{}
	}
	owner := s.sessions[rec.sessionID]
	if owner == nil {
		return ControlState{}
	}
	return ControlState{
		UserControl:  owner.userControl,
		AgentRunning: len(owner.agentCancels) > 0,
	}
}

// SetUserControl is native-UI-only. Taking over cancels in-flight Agent operations
// and rejects queued/new Agent operations for every tab in this session.
func (s *Service) SetUserControl(id string, enabled bool) error {
	var cancels []context.CancelFunc
	s.mu.Lock()
	rec := s.tabRecords[id]
	if rec == nil || s.closed {
		s.mu.Unlock()
		return fmt.Errorf("tab owner unavailable")
	}
	owner := s.sessions[rec.sessionID]
	if owner == nil {
		s.mu.Unlock()
		return fmt.Errorf("tab owner unavailable")
	}
	owner.userControl = enabled
	if enabled {
		owner.controlGeneration++
		for cid, fn := range owner.agentCancels {
			cancels = append(cancels, fn)
			delete(owner.agentCancels, cid)
		}
	}
	s.mu.Unlock()
	for _, fn := range cancels {
		fn()
	}
	if s.OnChanged != nil {
		s.OnChanged()
	}
	return nil
}

func executionSourceForScope(scope pi.NativeScope) ExecutionSource {
	switch strings.ToLower(strings.TrimSpace(scope.TriggeredBy)) {
	case "automation", "schedule", "cron", "trigger":
		return SourceAutomation
	case "delegation", "subagent", "agent", "team":
		return SourceDelegation
	default:
		return SourceUser
	}
}

func (s *Service) getOrCreateSessionLocked(scope pi.NativeScope) (*session, error) {
	if s.closed {
		return nil, fmt.Errorf("browser service closed")
	}
	owner := s.sessions[scope.SessionID]
	if owner == nil {
		owner = &session{
			root:         scope.ProjectRoot,
			tabs:         map[string]*tabRecord{},
			lastUsed:     s.now(),
			source:       executionSourceForScope(scope),
			agentCancels: map[uint64]context.CancelFunc{},
		}
		s.sessions[scope.SessionID] = owner
	} else {
		if owner.root != scope.ProjectRoot {
			return nil, fmt.Errorf("browser project mismatch")
		}
		owner.lastUsed = s.now()
		if src := executionSourceForScope(scope); src != SourceUser {
			owner.source = src
		}
	}
	return owner, nil
}

func (s *Service) createManagedTab(ctx context.Context, scope pi.NativeScope, retained, openedByAgent, openedByPopup bool, rawURL string) (Result, error) {
	b, err := s.Browser(ctx)
	if err != nil {
		return Result{}, err
	}
	t, err := b.NewTabContext(ctx)
	if err != nil {
		return Result{}, err
	}

	var evictTabs []Tab
	var evictPreviews []*preview
	s.mu.Lock()
	owner, err := s.getOrCreateSessionLocked(scope)
	if err != nil {
		s.mu.Unlock()
		_ = t.Close()
		return Result{}, err
	}
	rec := &tabRecord{
		id:            t.ID(),
		sessionID:     scope.SessionID,
		tab:           t,
		opGate:        make(chan struct{}, 1),
		retained:      retained,
		openedByAgent: openedByAgent,
		openedByPopup: openedByPopup,
		lastUsed:      s.now(),
		inFlight:      1, // protected while initial navigation runs
	}
	owner.tabs[t.ID()] = rec
	s.tabRecords[t.ID()] = rec
	s.tabScopes[t.ID()] = scope
	if openedByAgent {
		owner.agentTabID = t.ID()
		if retained {
			owner.active = t.ID()
		}
	} else if retained {
		owner.active = t.ID()
		if owner.agentTabID == "" {
			owner.agentTabID = t.ID()
		}
	}
	evictTabs, evictPreviews = s.enforceTabLRULocked()
	bgTabs, bgPreviews := s.enforceBackgroundSessionLRULocked(scope.SessionID)
	evictTabs = append(evictTabs, bgTabs...)
	evictPreviews = append(evictPreviews, bgPreviews...)
	s.mu.Unlock()

	for _, p := range evictPreviews {
		p.close()
	}
	for _, old := range evictTabs {
		s.previewCapturer.Invalidate(old.ID())
		_ = old.Close()
	}

	go func() {
		<-t.Done()
		s.closeTabPreview(t.ID())
		s.previewCapturer.Invalidate(t.ID())
		if s.OnChanged != nil {
			s.OnChanged()
		}
	}()

	defer func() {
		s.mu.Lock()
		rec.inFlight--
		rec.lastUsed = s.now()
		s.mu.Unlock()
	}()

	if rawURL != "" {
		if _, err := s.navigateTab(ctx, t, Operation{URL: rawURL}, scope.SessionID); err != nil {
			_ = t.Close()
			return Result{}, err
		}
	}

	s.mu.Lock()
	meta := rec.metadata()
	activeID := owner.active
	agentID := owner.agentTabID
	src := owner.source
	if !openedByAgent && retained {
		owner.userFocus = &UserContext{ActiveTabID: meta.ID, URL: meta.URL, Title: meta.Title}
	}
	s.mu.Unlock()

	return Result{
		Tab:             &meta,
		ActiveTabID:     activeID,
		AgentTabID:      agentID,
		ExecutionSource: src,
		Presented:       retained && openedByAgent,
	}, nil
}

func (s *Service) handle(ctx context.Context, scope pi.NativeScope, call protocol.NativeCall, user bool) (res Result, err error) {
	if scope.ReadOnly || scope.SessionID == "" || strings.ContainsAny(scope.SessionID, "/\\") || scope.SessionID == "." || scope.SessionID == ".." || scope.ProjectRoot == "" || scope.SessionID != call.SessionID || scope.ProjectRoot != call.ProjectRoot || call.Capability != "browser" {
		return Result{}, fmt.Errorf("browser scope denied")
	}
	if err = ctx.Err(); err != nil {
		return Result{}, err
	}

	args, err := decodeOperation(call.Args)
	if err != nil {
		return Result{}, err
	}
	action := NormalizeAction(call.Action)

	s.mu.Lock()
	owner, err := s.getOrCreateSessionLocked(scope)
	if err != nil {
		s.mu.Unlock()
		return Result{}, err
	}
	if user {
		s.foregroundSession = scope.SessionID
	}
	controlGen := owner.controlGeneration
	var cancelID uint64
	var opCancel context.CancelFunc
	if !user && action != "list_tabs" {
		if owner.userControl || owner.controlGeneration != controlGen {
			s.mu.Unlock()
			return Result{}, fmt.Errorf("browser is under user control; wait until the user returns control")
		}
		ctx, opCancel = context.WithCancel(ctx)
		owner.nextCancelID++
		cancelID = owner.nextCancelID
		owner.agentCancels[cancelID] = opCancel
	}
	execSource := owner.source
	s.mu.Unlock()

	if opCancel != nil {
		if s.OnChanged != nil {
			s.OnChanged()
		}
		defer func() {
			opCancel()
			s.mu.Lock()
			if cur := s.sessions[scope.SessionID]; cur != nil {
				delete(cur.agentCancels, cancelID)
			}
			s.mu.Unlock()
			if s.OnChanged != nil {
				s.OnChanged()
			}
		}()
	}

	defer func() {
		s.mu.Lock()
		s.appendAuditLocked(AuditEntry{
			SessionID: scope.SessionID,
			TabID:     args.TabID,
			Action:    action,
			At:        s.now(),
			Failed:    err != nil,
		})
		s.appendTraceLocked(TraceEntry{
			Kind:      "action",
			SessionID: scope.SessionID,
			TabID:     args.TabID,
			Action:    action,
			Failed:    err != nil,
			At:        s.now(),
		})
		s.mu.Unlock()
		if s.OnChanged != nil {
			s.OnChanged()
		}
	}()

	// Session-level actions that do not target a single existing tab.
	switch action {
	case "list_tabs":
		s.mu.Lock()
		tabs := make([]TabMetadata, 0, len(owner.tabs))
		for _, rec := range owner.tabs {
			tabs = append(tabs, rec.metadata())
		}
		sortTabMetadata(tabs)
		activeID := owner.active
		agentID := owner.agentTabID
		s.mu.Unlock()
		return Result{
			Tabs:            tabs,
			ActiveTabID:     activeID,
			AgentTabID:      agentID,
			ExecutionSource: execSource,
		}, nil

	case "close_session":
		if err = s.CloseSession(scope.SessionID); err != nil {
			return Result{}, err
		}
		return Result{ExecutionSource: execSource}, nil

	case "new_tab":
		retained := user || args.Present
		res, err = s.createManagedTab(ctx, scope, retained, !user, false, args.URL)
		if err != nil {
			return Result{}, err
		}
		if res.Tab != nil {
			args.TabID = res.Tab.ID
			if !user && args.Present && s.OnPresented != nil {
				s.OnPresented(res.Tab.ID)
			}
		}
		return res, nil

	case "preview_open":
		return s.handlePreviewOpen(ctx, scope, owner, args, user, execSource)
	}

	// Tab-scoped actions: resolve target tabRecord without holding session-wide lock.
	s.mu.Lock()
	targetID := args.TabID
	if targetID == "" {
		if user {
			targetID = owner.active
		} else if owner.agentTabID != "" {
			targetID = owner.agentTabID
		} else {
			targetID = owner.active
		}
	}
	rec := owner.tabs[targetID]
	if rec == nil {
		s.mu.Unlock()
		return Result{}, fmt.Errorf("tab is not owned by this session; create a tab first")
	}
	if rec.tab.CachedMetadata().Closed {
		s.mu.Unlock()
		return Result{}, fmt.Errorf("tab was closed; choose or create a tab explicitly")
	}
	rec.inFlight++
	rec.lastUsed = s.now()
	args.TabID = rec.id
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		rec.inFlight--
		rec.lastUsed = s.now()
		s.mu.Unlock()
	}()

	// Per-tab serial operation queue (does not block other tabs in the same session).
	select {
	case rec.opGate <- struct{}{}:
	case <-ctx.Done():
		return Result{}, ctx.Err()
	}
	defer func() { <-rec.opGate }()

	if err = ctx.Err(); err != nil {
		return Result{}, err
	}
	if rec.tab.CachedMetadata().Closed {
		return Result{}, fmt.Errorf("tab was closed; choose or create a tab explicitly")
	}

	switch action {
	case "close_tab":
		if err = rec.tab.Close(); err != nil {
			return Result{}, err
		}
		s.closeTabPreview(rec.id)
		s.previewCapturer.Invalidate(rec.id)
		s.mu.Lock()
		meta := rec.metadata()
		activeID := owner.active
		agentID := owner.agentTabID
		s.mu.Unlock()
		return Result{Tab: &meta, ActiveTabID: activeID, AgentTabID: agentID, ExecutionSource: execSource}, nil

	case "select_tab":
		s.mu.Lock()
		if user {
			owner.active = rec.id
			rec.retained = true
			meta := rec.metadata()
			owner.userFocus = &UserContext{ActiveTabID: meta.ID, URL: meta.URL, Title: meta.Title}
		} else {
			owner.agentTabID = rec.id
			if args.Present {
				rec.retained = true
				owner.active = rec.id
			}
		}
		meta := rec.metadata()
		activeID := owner.active
		agentID := owner.agentTabID
		s.mu.Unlock()
		if args.Present && s.OnPresented != nil {
			s.OnPresented(rec.id)
		}
		return Result{
			Tab:             &meta,
			ActiveTabID:     activeID,
			AgentTabID:      agentID,
			ExecutionSource: execSource,
			Presented:       args.Present,
		}, nil

	case "present":
		if _, err = rec.tab.Execute(ctx, "present", args); err != nil {
			return Result{}, err
		}
		s.mu.Lock()
		rec.retained = true
		owner.active = rec.id
		meta := rec.metadata()
		activeID := owner.active
		agentID := owner.agentTabID
		s.mu.Unlock()
		if s.OnPresented != nil {
			s.OnPresented(rec.id)
		}
		return Result{
			Tab:             &meta,
			ActiveTabID:     activeID,
			AgentTabID:      agentID,
			ExecutionSource: execSource,
			Presented:       true,
		}, nil

	case "navigate":
		r, navErr := s.navigateTab(ctx, rec.tab, args, scope.SessionID)
		if navErr != nil {
			return Result{}, navErr
		}
		s.mu.Lock()
		if args.Present || user {
			rec.retained = true
			owner.active = rec.id
		}
		rec.localPreviewPath = ""
		meta := rec.metadata()
		if user {
			owner.userFocus = &UserContext{ActiveTabID: meta.ID, URL: meta.URL, Title: meta.Title}
		}
		activeID := owner.active
		agentID := owner.agentTabID
		s.mu.Unlock()
		if !user && args.Present && s.OnPresented != nil {
			s.OnPresented(rec.id)
		}
		r.Tab = &meta
		r.ActiveTabID = activeID
		r.AgentTabID = agentID
		r.ExecutionSource = execSource
		r.Presented = args.Present
		return r, nil

	case "upload":
		paths := args.FilePaths
		if len(paths) == 0 {
			paths = args.Paths
		}
		payloads, uploadErr := ReadAuthorizedUploadFiles(ctx, scope, paths, MaxUploadFileBytes)
		if uploadErr != nil {
			return Result{}, uploadErr
		}
		args.UploadFiles = payloads
	}

	// Validate ref generation before dispatching ref-based actions so stale refs
	// from previous observations or navigations fail fast.
	if err = validateRefsForAction(action, args, rec.tab.CachedMetadata().Generation); err != nil {
		return Result{}, err
	}

	r, err := rec.tab.Execute(ctx, action, args)
	if err != nil {
		return Result{}, err
	}

	s.mu.Lock()
	meta := rec.metadata()
	if user && (action == "back" || action == "forward" || action == "reload") {
		owner.userFocus = &UserContext{ActiveTabID: meta.ID, URL: meta.URL, Title: meta.Title}
	}
	activeID := owner.active
	agentID := owner.agentTabID
	s.mu.Unlock()

	r.Tab = &meta
	r.ActiveTabID = activeID
	r.AgentTabID = agentID
	r.ExecutionSource = execSource

	if len(r.PNG) > 0 {
		path, saveErr := s.saveArtifact(ctx, scope, r.PNG)
		if saveErr != nil {
			return Result{}, saveErr
		}
		r.ArtifactPath = path
		r.ImageBase64 = base64.StdEncoding.EncodeToString(r.PNG)
		r.MimeType = "image/png"
	}
	return r, nil
}

func (s *Service) handlePreviewOpen(ctx context.Context, scope pi.NativeScope, owner *session, args Operation, user bool, execSource ExecutionSource) (Result, error) {
	p, err := newPreview(scope, args.Path, args.HTML)
	if err != nil {
		return Result{}, err
	}

	// Determine target tab:
	// 1) Explicit args.TabID if provided
	// 2) Same-path reusable tab via FindReusablePreviewTab (when path is local file/dir)
	// 3) Current active/agent tab if open, OR create a new managed tab automatically
	var rec *tabRecord
	reused := false

	s.mu.Lock()
	if args.TabID != "" {
		rec = owner.tabs[args.TabID]
		if rec == nil {
			s.mu.Unlock()
			p.close()
			return Result{}, fmt.Errorf("tab is not owned by this session; create a tab first")
		}
		if rec.tab.CachedMetadata().Closed {
			s.mu.Unlock()
			p.close()
			return Result{}, fmt.Errorf("tab was closed; choose or create a tab explicitly")
		}
	} else if p.canonicalPath != "" {
		if existingTab, ok := s.findReusablePreviewTabLocked(scope.SessionID, p.canonicalPath); ok {
			rec = owner.tabs[existingTab.ID()]
			reused = true
		}
	}
	if rec == nil && args.TabID == "" && !reused {
		// Check if the session's current agent/active tab is open and reusable when no canonical path match exists.
		candID := owner.agentTabID
		if candID == "" {
			candID = owner.active
		}
		if candID != "" {
			if cand := owner.tabs[candID]; cand != nil && !cand.tab.CachedMetadata().Closed {
				// If cand already shows a different local preview path, open a fresh tab instead of clobbering it.
				if p.canonicalPath == "" || cand.localPreviewPath == "" || cand.localPreviewPath == p.canonicalPath {
					rec = cand
				}
			}
		}
	}
	if rec != nil {
		rec.inFlight++
		rec.lastUsed = s.now()
	}
	s.mu.Unlock()

	if rec == nil {
		retained := user || args.Present
		created, createErr := s.createManagedTab(ctx, scope, retained, !user, false, "")
		if createErr != nil {
			p.close()
			return Result{}, createErr
		}
		s.mu.Lock()
		rec = owner.tabs[created.Tab.ID]
		if rec != nil {
			rec.inFlight++
			rec.lastUsed = s.now()
		}
		s.mu.Unlock()
		if rec == nil {
			p.close()
			return Result{}, fmt.Errorf("created preview tab unavailable")
		}
	}

	defer func() {
		s.mu.Lock()
		rec.inFlight--
		rec.lastUsed = s.now()
		s.mu.Unlock()
	}()

	select {
	case rec.opGate <- struct{}{}:
	case <-ctx.Done():
		p.close()
		return Result{}, ctx.Err()
	}
	defer func() { <-rec.opGate }()

	navArgs := args
	navArgs.URL = p.url
	r, err := rec.tab.Execute(ctx, "navigate", navArgs)
	if err != nil {
		p.close()
		return Result{}, err
	}

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		p.close()
		return Result{}, fmt.Errorf("browser service closed")
	}
	old := s.previews[rec.id]
	s.previews[rec.id] = p
	rec.localPreviewPath = p.canonicalPath
	if args.Present || user {
		rec.retained = true
		owner.active = rec.id
	}
	if !user {
		owner.agentTabID = rec.id
	}
	meta := rec.metadata()
	activeID := owner.active
	agentID := owner.agentTabID
	s.mu.Unlock()

	if old != nil {
		old.close()
	}
	if !user && args.Present && s.OnPresented != nil {
		s.OnPresented(rec.id)
	}

	r.Tab = &meta
	r.ActiveTabID = activeID
	r.AgentTabID = agentID
	r.ExecutionSource = execSource
	r.Presented = args.Present
	r.Reused = reused
	return r, nil
}

func (s *Service) navigateTab(ctx context.Context, tab Tab, args Operation, sessionID string) (Result, error) {
	target, err := NormalizeNavigationTarget(args.URL)
	if err != nil {
		return Result{}, err
	}
	if !target.IsSearchQuery {
		args.URL = target.PrimaryURL
		return tab.Execute(ctx, "navigate", args)
	}

	timeout := s.SearchFallbackTimeout
	if timeout <= 0 {
		timeout = target.FallbackTimeout
	}
	primaryArgs := args
	primaryArgs.URL = target.PrimaryURL
	primaryCtx, cancel := context.WithTimeout(ctx, timeout)
	r, err := tab.Execute(primaryCtx, "navigate", primaryArgs)
	cancel()
	if err == nil {
		return r, nil
	}
	// If the caller canceled the overall request, do not retry with Bing.
	if ctx.Err() != nil {
		return Result{}, ctx.Err()
	}
	s.mu.Lock()
	s.appendTraceLocked(TraceEntry{
		Kind:      "action",
		SessionID: sessionID,
		TabID:     tab.ID(),
		Action:    "search_fallback_bing",
		Detail:    "google->bing",
		At:        s.now(),
	})
	s.mu.Unlock()

	fallbackArgs := args
	fallbackArgs.URL = target.FallbackURL
	return tab.Execute(ctx, "navigate", fallbackArgs)
}

func (s *Service) closeTabPreview(tabID string) {
	s.mu.Lock()
	p := s.previews[tabID]
	delete(s.previews, tabID)
	s.mu.Unlock()
	if p != nil {
		p.close()
	}
}

func (s *Service) appendAuditLocked(entry AuditEntry) {
	s.audit = append(s.audit, entry)
	if len(s.audit) > 200 {
		s.audit = slices.Clone(s.audit[len(s.audit)-200:])
	}
}

func (s *Service) appendTraceLocked(entry TraceEntry) {
	s.traces = append(s.traces, entry)
	if len(s.traces) > 200 {
		s.traces = slices.Clone(s.traces[len(s.traces)-200:])
	}
}

func decodeOperation(rawArgs any) (Operation, error) {
	if rawArgs == nil {
		return Operation{}, nil
	}
	if op, ok := rawArgs.(Operation); ok {
		return op, nil
	}
	if op, ok := rawArgs.(protocol.BrowserOperation); ok {
		return operationFromProtocol(op), nil
	}
	raw, err := json.Marshal(rawArgs)
	if err != nil {
		return Operation{}, err
	}
	if len(raw) > 2*1024*1024 {
		return Operation{}, fmt.Errorf("browser arguments too large")
	}
	var args Operation
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&args); err != nil {
		return Operation{}, fmt.Errorf("invalid browser arguments: %w", err)
	}
	return args, nil
}

func validateRefsForAction(action string, args Operation, tabGeneration uint64) error {
	if tabGeneration == 0 {
		return nil
	}
	var refs []string
	switch action {
	case "click", "act", "fill", "hover":
		refs = append(refs, args.Ref)
	case "drag":
		if args.SourceRef != "" {
			refs = append(refs, args.SourceRef)
		} else {
			refs = append(refs, args.Ref)
		}
		if args.TargetRef != "" {
			refs = append(refs, args.TargetRef)
		} else {
			refs = append(refs, args.ToRef)
		}
	case "press", "type", "scroll", "extract", "select_option", "upload":
		if args.Ref != "" {
			refs = append(refs, args.Ref)
		}
	}
	for _, ref := range refs {
		if refGen, ok := parseRefGeneration(ref); ok && refGen != tabGeneration {
			return fmt.Errorf("stale element reference %q (generation %d != %d); observe again", ref, refGen, tabGeneration)
		}
	}
	return nil
}

// parseRefGeneration parses the monotonic generation number from refs formatted "g<gen>-e<seq>".
func parseRefGeneration(ref string) (uint64, bool) {
	if !strings.HasPrefix(ref, "g") {
		return 0, false
	}
	dash := strings.IndexByte(ref, '-')
	if dash <= 1 {
		return 0, false
	}
	gen, err := strconv.ParseUint(ref[1:dash], 10, 64)
	if err != nil {
		return 0, false
	}
	return gen, true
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
	filename = SanitizeDownloadFilename(filename)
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
