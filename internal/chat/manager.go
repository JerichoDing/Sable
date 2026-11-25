package chat

import (
	"context"
	"crypto/rand"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/team"
)

// Manager owns the connection and conversation models for the application.
// A pane selects a model; hiding that pane never owns or cancels its run.
// Model mutations and public Open/All/Show operations run on the UI dispatcher.
type Manager struct {
	OnGroupSelect         func(team.Context)
	OnBotAutomationSelect func(team.Context)
	// TeamRecordReturn supplies a scoped parent action for a run inspection or
	// a new working directory, including ordinary conversations.
	// The application owns navigation; Chat only renders the action.
	TeamRecordReturn func(*Chat) (string, func())
	TeamConnection   func(Client) (*team.Store, *team.Host, error)
	OnTeamChanged    func()
	// AttachObserver runs off the UI thread before a connection is published.
	// Its observer shares the existing reader, persisting events before UI delivery.
	AttachObserver        func(context.Context, Client) (EventObserver, error)
	OnObserverError       func(error)
	observer              EventObserver
	OnResourceChanged     func(protocol.Event)
	backgroundResults     map[string]chan RunCompletion
	OnAutomationTakenOver func(sessionID string)
	win                   *mygo.Window
	factory               func() *Chat
	dispatch              func(func())
	mu                    sync.Mutex // connection and the socket-to-UI mailbox only
	client                Client
	connecting, closed    bool
	events                []managedEvent
	scheduled             bool
	views                 map[string]*Chat
	visible               map[*Chat]bool
	directory             map[string][]sessionMeta
	refreshGeneration     map[string]uint64
	refreshing            map[string]int
	OnSelect              func(source, target *Chat)
	OnChanged             func()
	// OnConnected runs on the UI dispatcher for each accepted connection,
	// including retries after startup permission or process failures.
	OnConnected      func()
	OnDisconnected   func()
	OnSessionDeleted func(string)
	OnRunFinished    func(RunCompletion)
	// ConfigureClient runs off the UI thread after dialing and before any
	// CreateSession, so native tools see the host capabilities at construction.
	ConfigureClient func(context.Context, Client) error
	ProjectRoots    func() []string
	archiving       map[string]bool
}

type EventObserver interface {
	HandleEvent(protocol.Event) error
	Disconnect() error
}

type RunCompletion struct {
	ProjectRoot, SessionID, RunID, Title, Outcome, Error string
}

type managedEvent struct {
	client       Client
	event        protocol.Event
	disconnected bool
}

type sessionReady struct {
	expected  *int
	received  int
	responded bool
	done      chan struct{}
	err       error
	closed    bool
}

func NewManager(win *mygo.Window, factory func() *Chat, dispatch func(func())) *Manager {
	if factory == nil {
		factory = func() *Chat { return New("") }
	}
	if dispatch == nil {
		dispatch = func(fn func()) { fn() }
	}
	return &Manager{win: win, factory: factory, dispatch: dispatch, views: make(map[string]*Chat),
		archiving: make(map[string]bool), visible: make(map[*Chat]bool), directory: make(map[string][]sessionMeta),
		refreshGeneration: make(map[string]uint64), refreshing: make(map[string]int)}
}

func newRunID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	b[6], b[8] = (b[6]&15)|64, (b[8]&63)|128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func (m *Manager) Client() Client { m.mu.Lock(); defer m.mu.Unlock(); return m.client }

func (m *Manager) Connect() {
	m.mu.Lock()
	if m.closed || m.connecting || m.client != nil {
		m.mu.Unlock()
		return
	}
	m.connecting = true
	m.mu.Unlock()
	for _, ch := range m.views {
		ch.mu.Lock()
		ch.connecting, ch.connErr = true, ""
		ch.mu.Unlock()
	}
	m.changed()
	go func() {
		c, err := dial(context.Background())
		var observer EventObserver
		if err == nil && m.ConfigureClient != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			err = m.ConfigureClient(ctx, c)
			cancel()
			if err != nil {
				_ = c.Close()
			}
		}
		if err == nil && m.AttachObserver != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			observer, err = m.AttachObserver(ctx, c)
			cancel()
			if err != nil {
				_ = c.Close()
			}
		}
		m.dispatch(func() {
			m.mu.Lock()
			m.connecting = false
			closed := m.closed
			m.mu.Unlock()
			if closed {
				if observer != nil {
					m.observerError(observer.Disconnect())
				}
				if c != nil {
					_ = c.Close()
				}
				return
			}
			if err == nil && (!slices.Contains(c.HelloInfo().Capabilities, "session-runs") ||
				!slices.Contains(c.HelloInfo().Capabilities, "session-archive")) {
				err = fmt.Errorf("sidecar 需要更新：缺少后台会话与归档能力，请重新构建 sidecar")
				_ = c.Close()
			}
			if err != nil {
				if observer != nil {
					m.observerError(observer.Disconnect())
				}
				for _, ch := range m.views {
					ch.mu.Lock()
					ch.connecting, ch.connErr = false, err.Error()
					ch.mu.Unlock()
					m.finishReady(ch, err)
				}
				m.changed()
				return
			}
			m.useClient(c, observer)
		})
	}()
}

// UseClient transfers connection ownership. It is also the injection seam for
// tests; production connects through Connect's capability check.
func (m *Manager) UseClient(c Client) {
	m.useClient(c, nil)
}

func (m *Manager) observerError(err error) {
	if err != nil && m.OnObserverError != nil {
		m.OnObserverError(err)
	}
}

func (m *Manager) useClient(c Client, observer EventObserver) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		if observer != nil {
			m.observerError(observer.Disconnect())
		}
		_ = c.Close()
		return
	}
	oldObserver := m.observer
	m.client, m.observer = c, observer
	m.mu.Unlock()
	if oldObserver != nil {
		m.observerError(oldObserver.Disconnect())
	}
	if events := c.Events(); events != nil {
		go func() {
			for e := range events {
				if observer != nil {
					m.observerError(observer.HandleEvent(e))
				}
				m.enqueue(managedEvent{client: c, event: e})
			}
			if observer != nil {
				m.observerError(observer.Disconnect())
			}
			m.enqueue(managedEvent{client: c, disconnected: true})
		}()
	}
	for _, ch := range m.views {
		m.prepare(ch)
	}
	m.RefreshAll("")
	if m.OnConnected != nil {
		m.OnConnected()
	}
	m.changed()
}

// Open returns a stable model immediately, registering its ID before any RPC
// can emit replay. Empty id creates a new conversation. Existing models retain
// drafts, attachments, scroll, questions, permission prompts and output.
func (m *Manager) Open(root, id string, inherit *Chat) *Chat {
	return m.open(root, id, inherit, nil)
}

func (m *Manager) open(root, id string, inherit *Chat, scoped *teamConversation) *Chat {
	return m.openModel(root, id, inherit, scoped, true)
}

func (m *Manager) openModel(root, id string, inherit *Chat, scoped *teamConversation, prepare bool) *Chat {
	root = filepath.Clean(root)
	if id != "" {
		if existing := m.views[id]; existing != nil {
			if existing.projectRoot != root {
				existing.SetStatusError(fmt.Errorf("会话项目不匹配，未创建第二个实例"))
			}
			return existing
		}
	}
	if id == "" {
		id = newRunID()
	}
	ch := m.factory()
	ch.team = scoped
	if scoped != nil {
		ch.model = scoped.binding.Model
		ch.CharacterSettings = nil
		ch.OnFork = nil
		ch.AvatarLookup = nil
		ch.PurposeLookup = nil
	}
	ch.manager, ch.win, ch.projectRoot, ch.sessionID = m, m.win, root, id
	ch.lastActivity = time.Now()
	ch.ready = &sessionReady{done: make(chan struct{})}
	if inherit != nil {
		ch.model, ch.planMode, ch.thinkingLevel, ch.efficiencyMode = inherit.model, inherit.planMode, inherit.thinkingLevel, inherit.efficiencyMode
		ch.attachedDirs = slices.Clone(inherit.attachedDirs)
	}
	m.views[id] = ch
	ch.connecting = true
	m.updateDirectory(root)
	if prepare && m.Client() != nil {
		m.prepare(ch)
	}
	return ch
}

func (m *Manager) prepare(ch *Chat) {
	if ch.history.only || ch.preparing || ch.deleting {
		return
	}
	c := m.Client()
	if c == nil {
		return
	}
	if ch.ready == nil || ch.ready.closed {
		ch.ready = &sessionReady{done: make(chan struct{})}
	}
	ready := ch.ready
	ch.preparing = true
	ch.ignoreReplay = len(ch.messages) > 0 && !ch.history.resuming // Reconnect preserves the interrupted transcript.
	ch.mu.Lock()
	ch.bindClientLocked(c)
	ch.owner, ch.connecting, ch.connErr = false, true, ""
	ch.mu.Unlock()
	req := protocol.SessionRequest{ProjectRoot: ch.projectRoot, ProjectTrusted: ch.trustFor(ch.projectRoot), SessionID: ch.sessionID, ReuseLive: true,
		Model: ch.model, ReadOnly: ch.planMode, AttachedDirs: slices.Clone(ch.attachedDirs), VaultRoot: ch.vaultRoot,
		ThinkingLevel: ch.thinkingLevel, EfficiencyMode: ch.efficiencyMode}
	var scoped *teamConversation
	if ch.team != nil {
		copy := *ch.team
		scoped = &copy
	}
	reuse := !ch.history.resuming
	go func() {
		var res protocol.SessionResponse
		var latest team.Run
		var err error
		if scoped != nil {
			res, latest, err = m.prepareTeam(c, *scoped, reuse)
		} else {
			res, err = c.CreateSession(context.Background(), req)
		}
		m.dispatch(func() {
			if m.Client() != c || ch.ready != ready {
				return
			}
			if err == nil && res.SessionID != req.SessionID {
				err = fmt.Errorf("sidecar 返回了不同的会话 ID")
			}
			ch.mu.Lock()
			ch.connecting = false
			ch.preparing = false
			if err != nil {
				ch.connErr = err.Error()
				if ch.history.resuming {
					ch.history.only, ch.history.resuming = ch.team == nil, false
					ch.history.err = err.Error()
				}
			} else {
				ch.sessionModel = orDefault(res.ResolvedModel, ch.model)
			}
			ch.mu.Unlock()
			if err == nil && ch.team != nil {
				ch.applyTeamRun(latest)
			}
			if err != nil {
				m.finishReady(ch, err)
			} else {
				if ch.team != nil && ch.history.resuming && res.ReplayEvents != nil && *res.ReplayEvents == 0 {
					ch.messages = nil
					ch.list = ui.ListState{}
				}
				ready.expected, ready.responded = res.ReplayEvents, true
				m.finishReplay(ch)
			}
			if err == nil && ch.OnSessionStarted != nil {
				ch.OnSessionStarted(ch.projectRoot, ch.sessionID)
			}
			if ch.team == nil {
				m.Refresh(ch.projectRoot)
			} else {
				m.teamChanged()
			}
			m.changed()
		})
	}()
}

func (m *Manager) finishReady(ch *Chat, err error) {
	if ch.ready != nil && !ch.ready.closed {
		ch.ready.err, ch.ready.closed = err, true
		close(ch.ready.done)
	}
}

func (m *Manager) finishReplay(ch *Chat) {
	r := ch.ready
	if r != nil && r.responded && (r.expected == nil || r.received >= *r.expected) {
		ch.history.resuming = false
		m.finishReady(ch, nil)
	}
}

func (m *Manager) enqueue(e managedEvent) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.events = append(m.events, e)
	schedule := !m.scheduled
	m.scheduled = true
	m.mu.Unlock()
	if schedule {
		m.dispatch(m.drain)
	}
}

func (m *Manager) drain() {
	m.mu.Lock()
	batch := m.events
	m.events, m.scheduled = nil, false
	closed := m.closed
	m.mu.Unlock()
	if closed {
		return
	}
	for _, item := range batch {
		if m.Client() != item.client {
			continue
		}
		if item.disconnected {
			m.disconnect(item.client)
			continue
		}
		e := item.event
		if e.Type == "memory-changed" || e.Type == "planning-changed" || e.Type == "resources-changed" {
			if m.OnResourceChanged != nil {
				m.OnResourceChanged(e)
			}
			continue
		}
		ch := m.views[e.SessionID]
		if ch == nil {
			if !e.Replay && e.Type == protocol.EventSessionEnd {
				m.teamChanged()
			}
			continue
		}
		if e.Replay && ch.ready != nil {
			ch.ready.received++
		}
		if e.Replay && ch.ignoreReplay {
			m.finishReplay(ch)
			continue
		}
		if e.RunID != "" && (e.RunID != ch.runID || !ch.runActive) {
			continue
		}
		if e.Type == protocol.EventSessionEnd {
			if e.Replay {
				m.finishReplay(ch)
				continue
			}
			if ch.runActive {
				m.finishRun(ch, e)
			}
			continue
		}
		if e.Replay && ch.history.resuming {
			ch.messages = nil
			ch.list = ui.ListState{}
			ch.history.resuming = false
		}
		// Legacy replay emits thinking/tools followed by message-end, without a
		// message-start. Assemble each historical assistant message independently.
		if e.Replay && (e.Type == protocol.EventThinkingDelta || e.Type == protocol.EventToolStart ||
			(e.Type == protocol.EventMessageEnd && e.Role == "assistant")) {
			if len(ch.messages) == 0 || ch.messages[len(ch.messages)-1].mine || ch.messages[len(ch.messages)-1].done {
				ch.messages = append(ch.messages, ch.newReply())
			}
		}
		ch.handleEvent(e)
		if e.Replay {
			m.finishReplay(ch)
		}
		if e.Type == protocol.EventPermissionRequest || e.Type == protocol.EventQuestionRequest {
			m.updateDirectory(ch.projectRoot)
		}
	}
	m.changed()
}

func (m *Manager) finishRun(ch *Chat, e protocol.Event) {
	if !ch.runActive || e.RunID != ch.runID {
		return
	}
	ch.runActive, ch.lastOutcome = false, e.Outcome
	if ch.team != nil {
		ch.team.run.ID, ch.team.run.State = e.RunID, e.Outcome
		m.teamChanged()
	}
	if ch.runCancel != nil {
		ch.runCancel()
		ch.runCancel = nil
	}
	ch.unread = !m.visible[ch]
	ch.onSessionEnd(e)
	for _, msg := range ch.messages {
		msg.done = true
		for _, tool := range msg.tools {
			if tool.state == toolRunning {
				tool.state = toolError
			}
		}
	}
	ch.perm = nil
	m.updateDirectory(ch.projectRoot)
	if result := m.backgroundResults[e.RunID]; result != nil {
		delete(m.backgroundResults, e.RunID)
		result <- RunCompletion{ProjectRoot: ch.projectRoot, SessionID: ch.sessionID, RunID: e.RunID, Outcome: e.Outcome, Error: e.Error}
	}
	if m.OnRunFinished != nil {
		m.OnRunFinished(RunCompletion{ProjectRoot: ch.projectRoot, SessionID: ch.sessionID,
			RunID: e.RunID, Title: ch.currentTitle(), Outcome: e.Outcome, Error: e.Error})
	}
}

func (m *Manager) disconnect(c Client) {
	m.mu.Lock()
	if m.client != c {
		m.mu.Unlock()
		return
	}
	m.client = nil
	m.mu.Unlock()
	if m.OnDisconnected != nil {
		m.OnDisconnected()
	}
	for _, ch := range m.views {
		ch.mu.Lock()
		ch.bindClientLocked(nil)
		ch.connecting, ch.connErr = false, "sidecar 连接已断开；任务不会自动重跑"
		ch.preparing, ch.deleting = false, false
		ch.mu.Unlock()
		if ch.compacting {
			ch.compacting, ch.compactionNotice = false, "压缩被连接中断；可重连后检查历史"
		}
		m.finishReady(ch, fmt.Errorf("sidecar 连接已断开"))
		if ch.runActive {
			m.finishRun(ch, protocol.Event{SessionID: ch.sessionID, RunID: ch.runID,
				Outcome: "interrupted", Error: "连接中断，已保留收到的输出"})
		}
		// History RPCs may still complete after the transport closes. Release
		// their controls now and invalidate those results without losing drafts
		// or the last successfully loaded transcript/search results.
		if ch.history.loading {
			ch.history.generation++
			ch.history.loading = false
			ch.history.err = "历史读取被连接中断；请重连后重试"
		}
		if h := &ch.historySearch; h.loading || h.pending {
			h.invalidate()
			h.loading, h.pending = false, false
			h.err = "历史搜索被连接中断；请重连后重试"
		}
		ch.perm = nil
		ch.cancelQuestion()
	}
	_ = c.Close()
}

func (m *Manager) submit(ch *Chat, req protocol.PromptRequest, ctx context.Context) {
	if ch.team != nil {
		m.submitTeam(ch, req, ctx)
		return
	}
	ready := ch.ready
	go func() {
		var err error
		select {
		case <-ready.done:
			err = ready.err
		case <-ctx.Done():
			err = ctx.Err()
		}
		if err == nil {
			if c := m.Client(); c != nil {
				err = c.Prompt(ctx, req)
			} else {
				err = fmt.Errorf("sidecar 未连接")
			}
		}
		if ctx.Err() != nil {
			if c := m.Client(); c != nil {
				_ = c.Abort(context.Background(), protocol.AbortRequest{SessionID: req.SessionID, RunID: req.RunID})
			}
		}
		if err == nil {
			m.dispatch(func() { m.Refresh(ch.projectRoot) })
		}
		if err != nil {
			m.dispatch(func() {
				outcome := "failed"
				message := err.Error()
				if ctx.Err() != nil {
					outcome, message = "cancelled", ""
				}
				m.finishRun(ch, protocol.Event{Type: protocol.EventSessionEnd, SessionID: req.SessionID,
					RunID: req.RunID, Outcome: outcome, Error: message})
				m.changed()
			})
		}
	}()
}

// RangeViews visits open conversations on the UI dispatcher. Callers that may
// open or remove views while iterating can use the snapshot returned by All.
func (m *Manager) RangeViews(yield func(*Chat) bool) {
	for _, ch := range m.views {
		if !yield(ch) {
			return
		}
	}
}

func (m *Manager) All() []*Chat {
	out := make([]*Chat, 0, len(m.views))
	for ch := range m.RangeViews {
		out = append(out, ch)
	}
	return out
}

func (m *Manager) Contains(ch *Chat) bool { return ch != nil && m.views[ch.sessionID] == ch }

func (m *Manager) deleteSession(source *Chat, root, id string) {
	if target := m.views[id]; target != nil && target.team != nil {
		source.SetStatusError(fmt.Errorf("Bot 专属会话保留运行账本，不能从普通会话入口删除"))
		return
	}
	c := m.Client()
	if c == nil {
		source.SetStatusError(fmt.Errorf("sidecar 未连接"))
		return
	}
	target := m.views[id]
	if target != nil {
		if target.projectRoot != root || target.runActive || target.preparing || target.deleting {
			source.SetStatusError(fmt.Errorf("请先等待会话打开或停止任务，再删除会话"))
			return
		}
		target.deleting = true
	}
	m.refreshGeneration[root]++
	go func() {
		err := c.DeleteSession(context.Background(), protocol.DeleteSessionRequest{SessionID: id, ProjectRoot: root})
		m.dispatch(func() {
			if m.Client() != c {
				return
			}
			if err != nil {
				if target != nil {
					target.deleting = false
				}
				source.SetStatusError(err)
				m.changed()
				return
			}
			delete(m.views, id)
			m.directory[root] = slices.DeleteFunc(m.directory[root], func(s sessionMeta) bool { return s.id == id })
			if target != nil && m.visible[target] && m.OnSelect != nil {
				m.OnSelect(target, m.Open(root, "", nil))
			}
			if m.OnSessionDeleted != nil {
				m.OnSessionDeleted(id)
			}
			delete(m.visible, target)
			m.updateDirectory(root)
			m.Refresh(root)
			m.changed()
		})
	}()
}

func (m *Manager) Show(chats ...*Chat) {
	if len(chats) == len(m.visible) {
		same := true
		for _, ch := range chats {
			if !m.visible[ch] {
				same = false
				break
			}
		}
		if same {
			return
		}
	}
	m.visible = make(map[*Chat]bool)
	for _, ch := range chats {
		if ch != nil {
			m.visible[ch], ch.unread = true, false
			m.updateDirectory(ch.projectRoot)
		}
	}
}

func (m *Manager) RefreshAll(primary string) {
	seen := make(map[string]bool)
	var roots []string
	add := func(r string) {
		r = strings.TrimSpace(r)
		if r == "" {
			return
		}
		clean := filepath.Clean(r)
		if !seen[clean] {
			seen[clean] = true
			roots = append(roots, clean)
		}
	}
	add(primary)
	for _, ch := range m.views {
		if ch != nil && ch.team == nil {
			add(ch.projectRoot)
		}
	}
	if m.ProjectRoots != nil {
		for _, r := range m.ProjectRoots() {
			add(r)
		}
	}
	for _, r := range roots {
		m.Refresh(r)
	}
}

func (m *Manager) archivedRowsFor(primaryRoot string) ([]sessionMeta, bool) {
	primary := ""
	if strings.TrimSpace(primaryRoot) != "" {
		primary = filepath.Clean(primaryRoot)
	}
	seenRoots := make(map[string]bool)
	var roots []string
	addRoot := func(r string) {
		r = strings.TrimSpace(r)
		if r == "" {
			return
		}
		clean := filepath.Clean(r)
		if !seenRoots[clean] {
			seenRoots[clean] = true
			roots = append(roots, clean)
		}
	}
	addRoot(primary)
	if m.ProjectRoots != nil {
		for _, r := range m.ProjectRoots() {
			addRoot(r)
		}
	}
	for r := range m.directory {
		addRoot(r)
	}
	seenIDs := make(map[string]bool)
	var out []sessionMeta
	for _, r := range roots {
		metas := slices.Clone(m.directory[r])
		for _, ch := range m.views {
			if ch == nil || ch.team != nil || filepath.Clean(ch.projectRoot) != r || !ch.archived {
				continue
			}
			if !slices.ContainsFunc(metas, func(s sessionMeta) bool { return s.id == ch.sessionID }) {
				metas = append(metas, sessionMeta{
					projectRoot: r,
					id:          ch.sessionID,
					name:        "新会话",
					modified:    ch.lastActivity,
					archived:    true,
				})
			}
		}
		for _, s := range metas {
			if !s.archived || seenIDs[s.id] {
				continue
			}
			seenIDs[s.id] = true
			s.projectRoot = r
			if primary != "" && r != primary {
				s.historyResult = true
			}
			out = append(out, s)
		}
	}
	slices.SortStableFunc(out, func(a, b sessionMeta) int {
		if n := b.modified.Compare(a.modified); n != 0 {
			return n
		}
		return strings.Compare(a.id, b.id)
	})
	loading := false
	if m.Client() != nil && primary != "" {
		_, loaded := m.directory[primary]
		loading = m.refreshing[primary] > 0 || !loaded
	}
	return out, loading
}

func (m *Manager) Refresh(root string) {
	if strings.TrimSpace(root) != "" {
		root = filepath.Clean(root)
	}
	c := m.Client()
	if c == nil {
		return
	}
	if m.refreshing == nil {
		m.refreshing = make(map[string]int)
	}
	m.refreshing[root]++
	m.refreshGeneration[root]++
	generation := m.refreshGeneration[root]
	m.changed()
	go func() {
		result, err := c.ListSessions(context.Background(), protocol.ListSessionsRequest{ProjectRoot: root, Archive: "all"})
		m.dispatch(func() {
			if m.refreshing[root] > 1 {
				m.refreshing[root]--
			} else {
				delete(m.refreshing, root)
			}
			if m.Client() != c || m.refreshGeneration[root] != generation {
				m.changed()
				return
			}
			if err != nil {
				for _, ch := range m.views {
					if canonicalProject(ch.projectRoot) == canonicalProject(root) {
						ch.directoryError = err.Error()
					}
				}
				m.changed()
				return
			}
			metas := make([]sessionMeta, 0, len(result.Sessions))
			for _, info := range result.Sessions {
				meta := sessionMetaFromInfo(info)
				meta.projectRoot = root
				metas = append(metas, meta)
			}
			m.directory[root] = metas
			for _, ch := range m.views {
				if canonicalProject(ch.projectRoot) == canonicalProject(root) {
					ch.directoryError = ""
				}
			}
			m.updateDirectory(root)
			m.changed()
		})
	}()
}

func (m *Manager) updateDirectory(root string) {
	metas := slices.Clone(m.directory[root])
	for _, ch := range m.views {
		if ch.projectRoot != root || ch.team != nil {
			continue
		}
		i := slices.IndexFunc(metas, func(s sessionMeta) bool { return s.id == ch.sessionID })
		if i < 0 {
			if ch.history.only {
				continue
			}
			metas = append([]sessionMeta{{id: ch.sessionID, name: "新会话", archived: ch.archived}}, metas...)
			i = 0
		}
		s := &metas[i]
		s.projectRoot = root
		if ch.lastActivity.After(s.modified) {
			s.modified = ch.lastActivity
		}
		s.running, s.waiting, s.unread, s.outcome = ch.runActive, ch.perm != nil || ch.question != nil, ch.unread, ch.lastOutcome
		if s.firstMessage == "" {
			for _, msg := range ch.messages {
				if msg.mine {
					s.firstMessage, s.name = sessionPreview(msg.text), ""
					break
				}
			}
		}
	}
	slices.SortStableFunc(metas, func(a, b sessionMeta) int {
		if n := b.modified.Compare(a.modified); n != 0 {
			return n
		}
		if a.id < b.id {
			return -1
		}
		if a.id > b.id {
			return 1
		}
		return 0
	})
	for _, ch := range m.views {
		if ch.projectRoot != root {
			continue
		}
		ch.setDirectory(metas)
	}
}

// Both sidebar modes and the archive use the same ordered directory snapshot.
func (ch *Chat) setDirectory(metas []sessionMeta) {
	ch.sessions, ch.archivedSessions = nil, nil
	id := ch.currentSessionID()
	for _, s := range metas {
		s.current = s.id == id
		if s.current {
			ch.archived = s.archived
		}
		if s.archived {
			ch.archivedSessions = append(ch.archivedSessions, s)
		} else {
			ch.sessions = append(ch.sessions, s)
		}
	}
}

func (ch *Chat) hasBackgroundActivity() bool {
	return ch.runActive || ch.AwaitingUser() || ch.unread || ch.AwaitingRunReconciliation()
}

// BackgroundTaskCount reads the same activity as the directory without sorting
// or resolving conversation titles on every sidebar frame.
func (ch *Chat) BackgroundTaskCount() int {
	count := 0
	if ch.manager != nil {
		for _, view := range ch.manager.views {
			if view.hasBackgroundActivity() {
				count++
			}
		}
	}
	return count
}

func (m *Manager) backgroundRows() []sessionMeta {
	var rows []sessionMeta
	for _, ch := range m.views {
		if !ch.hasBackgroundActivity() {
			continue
		}
		description := ch.projectRoot
		if ch.team != nil {
			switch {
			case ch.team.binding.Kind == "group":
				description = "群聊 · " + orDefault(ch.team.binding.GroupName, "未命名群聊")
			case ch.team.binding.AutomationTask != "":
				description = "定时任务"
			default:
				description = "Bot 会话"
			}
		}
		rows = append(rows, sessionMeta{id: ch.sessionID, projectRoot: ch.projectRoot, name: ch.currentTitle(),
			firstMessage: description, running: ch.runActive, waiting: ch.perm != nil || ch.question != nil,
			archived: ch.archived, unresolved: ch.AwaitingRunReconciliation(), unread: ch.unread, outcome: ch.lastOutcome, modified: ch.lastActivity, teamSession: ch.team != nil})
	}
	slices.SortStableFunc(rows, func(a, b sessionMeta) int { return b.modified.Compare(a.modified) })
	return rows
}

func (m *Manager) changed() {
	if m.OnChanged != nil {
		m.OnChanged()
	}
}

func (m *Manager) Close() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	c := m.client
	observer := m.observer
	m.client, m.events = nil, nil
	m.mu.Unlock()
	for _, ch := range m.views {
		if ch.runCancel != nil {
			ch.runCancel()
		}
		m.finishReady(ch, fmt.Errorf("应用已关闭"))
		ch.mu.Lock()
		ch.closed = true
		ch.mu.Unlock()
	}
	if c != nil {
		_ = c.Close()
	}
	if observer != nil {
		m.observerError(observer.Disconnect())
	}
}

func sessionPreview(text string) string {
	r := []rune(strings.Join(strings.Fields(text), " "))
	if len(r) > 200 {
		return string(r[:200]) + "…"
	}
	return string(r)
}

func canonicalProject(root string) string {
	if real, err := filepath.EvalSymlinks(root); err == nil {
		return filepath.Clean(real)
	}
	return filepath.Clean(root)
}

// UpdateProjectTrust reopens idle ordinary sessions against the new trust policy.
func (m *Manager) UpdateProjectTrust(root string) {
	for _, ch := range m.All() {
		if ch.team == nil && canonicalProject(ch.projectRoot) == canonicalProject(root) {
			m.prepare(ch)
		}
	}
}

func (m *Manager) ProjectTrustBusy(root string) bool {
	for _, ch := range m.All() {
		if ch.team == nil && canonicalProject(ch.projectRoot) == canonicalProject(root) && (ch.streaming() || ch.preparing || ch.compacting) {
			return true
		}
	}
	return false
}
