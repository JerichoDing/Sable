package chat

import (
	"context"
	"crypto/rand"
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"sable/internal/protocol"
	"sable/internal/team"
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
	TeamRecordReturn        func(*Chat) (string, func())
	TeamConnection          func(Client) (*team.Store, *team.Host, error)
	OnTeamChanged           func()
	OnProjectArchiveChanged func(team.Context, string, bool)
	OnProjectStateUncertain func(team.Context, string)
	// AttachObserver runs off the UI thread before a connection is published.
	// Its observer shares the existing reader, persisting events before UI delivery.
	AttachObserver        func(context.Context, Client) (EventObserver, error)
	OnObserverError       func(error)
	observer              EventObserver
	OnResourceChanged     func(protocol.Event)
	OnSessionEvent        func(protocol.Event)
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
	ConfigureClient    func(context.Context, Client) error
	ProjectRoots       func() []string
	archiving          map[string]bool
	archiveRevision    map[string]uint64
	promptAcceptance   map[string]map[chan struct{}]struct{}
	archiveAcceptance  map[string]chan struct{}
	sidebarPreview     bool
	projectPagePreview bool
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
		archiving: make(map[string]bool), archiveRevision: make(map[string]uint64), visible: make(map[*Chat]bool), directory: make(map[string][]sessionMeta),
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
	oldClient, oldObserver := m.client, m.observer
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
		if oldClient != nil && oldClient != c {
			if ch.history.loading {
				ch.history.generation++
				ch.history.loading = false
				m.readHistory(ch, true)
			}
			if h := &ch.historySearch; h.loading || h.pending {
				h.invalidate()
				h.loading, h.pending = false, false
				if ch.navigationSearchOpen {
					ch.searchHistory(false)
				}
			}
		}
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
		ch.model, ch.planMode, ch.fullAccess, ch.thinkingLevel, ch.efficiencyMode = inherit.model, inherit.planMode, inherit.fullAccess, inherit.thinkingLevel, inherit.efficiencyMode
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
	if ch.modelChanging {
		ch.modelChanging, ch.modelUncertain = false, true
		ch.modelChangeEpoch++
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
		Model: ch.model, ReadOnly: ch.planMode, FullAccess: ch.fullAccess, AttachedDirs: slices.Clone(ch.attachedDirs), Vault: ch.vaultAccess,
		PlanningEnabled: ch.planningEnabled, CalendarEnabled: ch.calendarEnabled,
		ThinkingLevel: ch.thinkingLevel, EfficiencyMode: ch.efficiencyMode}
	// Reconnect the model that actually owns this conversation. During a cold
	// history resume the SDK restores the branch's model and thinking entry.
	if ch.history.resuming || ch.modelUncertain {
		req.Model, req.ThinkingLevel = "", ""
	} else if ch.sessionModel != "" {
		req.Model = ch.sessionModel
	}
	var scoped *teamConversation
	if ch.team != nil {
		copy := *ch.team
		scoped = &copy
	}
	reuse := !ch.history.resuming
	initialGroupPending := ch.initialGroupPending && scoped == nil
	go func() {
		var res protocol.SessionResponse
		var latest team.Run
		var err error
		if scoped != nil {
			res, latest, err = m.prepareTeam(c, *scoped, reuse)
		} else {
			res, err = c.CreateSession(context.Background(), req)
			if err == nil && res.SessionID == req.SessionID && initialGroupPending {
				if mover, ok := c.(sessionMoveClient); ok {
					err = mover.MoveSession(context.Background(), protocol.MoveSessionRequest{ProjectRoot: req.ProjectRoot, SessionID: req.SessionID, GroupRoot: ""})
				} else {
					err = fmt.Errorf("会话分组服务未连接")
				}
			}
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
				ch.applySessionBinding(res)
				if initialGroupPending {
					ch.initialGroupPending = false
				}
				if ch.modelUncertain && res.ResolvedModel != "" && ch.team == nil {
					ch.model = res.ResolvedModel
				}
				ch.modelUncertain = false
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
		if err != nil {
			ch.messageLink.waiting = false
		}
	}
}

func (m *Manager) finishReplay(ch *Chat) {
	r := ch.ready
	if r != nil && r.responded && (r.expected == nil || r.received >= *r.expected) {
		ch.history.resuming = false
		m.finishReady(ch, nil)
		ch.advanceMessageLink()
	}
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
		ch.stopMentionFiles()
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
