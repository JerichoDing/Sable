package pi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"mygo-pilot/internal/protocol"
)

// NativeScope is copied from the host's successful CreateSession request.
// Backends must use these roots, never roots or permissions embedded in Args.
type NativeScope struct {
	SessionID, ProjectRoot string
	AttachedDirs           []string
	ReadOnly               bool
}

// NativeHandler must honor ctx and check cancellation before each side effect.
// Backends own their operation queue and release any held keys/buttons on abort.
type NativeHandler func(context.Context, NativeScope, protocol.NativeCall) (any, error)
type nativeSession struct {
	scope NativeScope
	runID string
}
type nativePending struct {
	sessionID, runID string
	cancel           context.CancelFunc
}
type nativeState struct {
	handler      NativeHandler
	capabilities map[string]bool
	sessions     map[string]nativeSession
	pending      map[string]*nativePending
	sequence     int64
}

func newNativeState() nativeState {
	return nativeState{sessions: map[string]nativeSession{}, pending: map[string]*nativePending{}}
}

// SetNativeHandler explicitly advertises only implemented capabilities. A nil
// handler revokes all capabilities. Changes cancel outstanding native work.
func (c *client) SetNativeHandler(ctx context.Context, capabilities []string, handler NativeHandler) error {
	c.nativeConfigMu.Lock()
	defer c.nativeConfigMu.Unlock()
	if !slices.Contains(c.hello.Capabilities, "native-rpc-v1") {
		return fmt.Errorf("sidecar does not support native RPC")
	}
	if handler == nil {
		capabilities = nil
	}
	for _, capability := range capabilities {
		if capability != "browser" && capability != "computer" && capability != "team" {
			return fmt.Errorf("unknown native capability")
		}
	}
	c.transport.configureNative(capabilities, handler)
	var result protocol.ConfigureNativeResponse
	err := c.transport.call(ctx, "configureNative", protocol.ConfigureNativeRequest{Capabilities: append([]string{}, capabilities...)}, &result)
	if err != nil {
		c.transport.configureNative(nil, nil)
	}
	return err
}

func (t *transport) configureNative(capabilities []string, handler NativeHandler) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, pending := range t.native.pending {
		pending.cancel()
	}
	t.native.handler = handler
	t.native.capabilities = map[string]bool{}
	for _, capability := range capabilities {
		t.native.capabilities[capability] = true
	}
}
func (t *transport) registerNativeSession(req protocol.SessionRequest, id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, exists := t.native.sessions[id]; exists {
		return
	} // Reuse cannot expand the original grant.
	t.native.sessions[id] = nativeSession{scope: NativeScope{SessionID: id, ProjectRoot: filepath.Clean(req.ProjectRoot), AttachedDirs: slices.Clone(req.AttachedDirs), ReadOnly: req.ReadOnly}}
}
func (t *transport) beginNativeRun(req *protocol.PromptRequest) error {
	if req.RunID == "" {
		var b [16]byte
		if _, err := rand.Read(b[:]); err != nil {
			return err
		}
		req.RunID = hex.EncodeToString(b[:])
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	session, ok := t.native.sessions[req.SessionID]
	if !ok {
		return nil
	} // Sidecar returns the unknown-session error; host authority remains absent.
	if session.runID != "" {
		return fmt.Errorf("session already running")
	}
	session.runID = req.RunID
	t.native.sessions[req.SessionID] = session
	return nil
}
func (t *transport) endNativeRun(sessionID, runID string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.endNativeRunLocked(sessionID, runID)
}
func (t *transport) endNativeRunLocked(sessionID, runID string) {
	session, ok := t.native.sessions[sessionID]
	if !ok || (runID != "" && session.runID != runID) {
		return
	}
	for _, p := range t.native.pending {
		if p.sessionID == sessionID && (runID == "" || p.runID == runID) {
			p.cancel()
		}
	}
	session.runID = ""
	t.native.sessions[sessionID] = session
}
func (t *transport) forgetNativeSession(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.endNativeRunLocked(id, "")
	delete(t.native.sessions, id)
}
func (t *transport) cancelNative(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if p := t.native.pending[id]; p != nil {
		p.cancel()
	}
}

func (t *transport) nativeError(id string, code int, message string) {
	_ = t.writeJSON(protocol.NativeResponse{JSONRPC: "2.0", ID: id, Error: &protocol.Error{Code: code, Message: message}})
}

// Accept on the socket reader, execute off it. This preserves event/RPC flow
// even while a native backend is waiting for Chrome, an OS API, or cancellation.
func (t *transport) handleNative(req protocol.NativeRequest) {
	sequence, err := strconv.ParseInt(strings.TrimPrefix(req.ID, "native:"), 10, 64)
	if err != nil || sequence < 1 || req.ID != "native:"+strconv.FormatInt(sequence, 10) {
		go t.nativeError(req.ID, -32600, "invalid native request ID")
		return
	}
	p := req.Params
	t.mu.Lock()
	reject := func(code int, message string) { t.mu.Unlock(); go t.nativeError(req.ID, code, message) }
	if t.closed {
		t.mu.Unlock()
		return
	}
	if sequence <= t.native.sequence {
		reject(-32600, "duplicate or stale native request ID")
		return
	}
	t.native.sequence = sequence
	if req.JSONRPC != "2.0" || req.Method != "native.call" || p.Action == "" || p.SessionID == "" || p.RunID == "" {
		reject(-32602, "invalid native call")
		return
	}
	if !t.native.capabilities[p.Capability] || t.native.handler == nil {
		reject(-32601, "native capability unavailable")
		return
	}
	session, ok := t.native.sessions[p.SessionID]
	if !ok || session.runID != p.RunID || session.scope.ProjectRoot != p.ProjectRoot {
		reject(-32001, "native session or run does not own this operation")
		return
	}
	// Plan mode cannot gain desktop/browser side effects via a forged tool call.
	if session.scope.ReadOnly {
		reject(-32001, "native execution is disabled in plan mode")
		return
	}
	if len(t.native.pending) >= 64 {
		reject(-32003, "too many native calls")
		return
	}
	timeout := p.TimeoutMS
	if timeout == 0 {
		timeout = 30000
	}
	if timeout < 1 || timeout > 120000 {
		reject(-32602, "invalid native timeout")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeout)*time.Millisecond)
	pending := &nativePending{sessionID: p.SessionID, runID: p.RunID, cancel: cancel}
	t.native.pending[req.ID] = pending
	handler, scope := t.native.handler, session.scope
	scope.AttachedDirs = slices.Clone(scope.AttachedDirs)
	t.mu.Unlock()
	type result struct {
		value any
		err   error
	}
	done := make(chan result, 1)
	go func() {
		r := result{}
		func() {
			defer func() {
				if recover() != nil {
					r.err = fmt.Errorf("native backend failed")
				}
			}()
			if ctx.Err() != nil {
				r.err = ctx.Err()
				return
			}
			r.value, r.err = handler(ctx, scope, p)
		}()
		done <- r
		t.mu.Lock()
		delete(t.native.pending, req.ID)
		t.mu.Unlock()
	}()
	go func() {
		defer cancel()
		var r result
		select {
		case r = <-done:
		case <-ctx.Done():
			r.err = ctx.Err()
		}
		if ctx.Err() != nil {
			r.err = ctx.Err()
		}
		if r.err != nil {
			code := -32603
			if ctx.Err() != nil {
				code = -32800
			}
			t.nativeError(req.ID, code, r.err.Error())
			return
		}
		if r.value == nil {
			r.value = map[string]any{}
		}
		_ = t.writeJSON(protocol.NativeResponse{JSONRPC: "2.0", ID: req.ID, Result: r.value})
	}()
}
