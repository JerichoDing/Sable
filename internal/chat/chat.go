// Package chat 是 Chat 工作台的视图与状态层。
//
// R-M1.4 完整页：多会话侧栏（listSessions/切换/恢复/新建）、
// thinking 折叠、工具卡片状态机（tool-start/update/end）、重发、
// 附件文本（拖放文本文件）、停止（abort）、流式 markdown 渲染。
//
// 架构（docs/执行计划.md）：事件驱动 UI——事件在独立 goroutine 送达，
// 经 win.Update 合帧投递；视图层不做任何同步等待。
package chat

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"mygo-pilot/internal/business"
	bizcomponents "mygo-pilot/internal/business/components"
	"mygo-pilot/internal/components"
	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/sessions"
	"mygo-pilot/internal/theme"
	"mygo-pilot/internal/whale"
)

// ---------------------------------------------------------------------------
// 模型
// ---------------------------------------------------------------------------

// toolState 是工具卡片状态机。
type toolState int

const (
	toolRunning toolState = iota
	toolDone
	toolError
)

// toolCall 是一次工具调用（协议 tool-start/update/end 按 ID 配对）。
type toolCall struct {
	id        string
	name      string
	input     string
	result    string
	truncated bool
	state     toolState
	open      bool // 详情展开
	startedAt time.Time
	duration  time.Duration
}

// attachment holds text or a validated image; binary data never enters prompt text.
type attachment struct {
	name    string
	content string
	image   *protocol.PromptImage
	preview *ui.Bitmap
	size    int
}

// message 是一条聊天消息。assistant 含 thinking/工具卡片/markdown 三层。
type message struct {
	id       int
	mine     bool
	text     string
	thinking string
	// thinkingOpen 保留用户对思考过程折叠面板的选择，避免每帧按 done 重置。
	thinkingOpen     bool
	thinkingOpenSet  bool
	tools            []*toolCall
	toolsExpanded    bool
	toolsExpandedSet bool
	expandedToolID   string
	done             bool
	files            []attachment
	actionsOpen      bool
	copyFeedback     components.CopyFeedback
	exportBusy       bool
	actionError      string
	// model/at 是 assistant 消息头的模型短名与到达时刻（pilot 对齐：
	// 头像旁的模型名 + 时间行）。user 消息不用。
	model    string
	at       time.Time
	mdChunks markdownChunkCache
}

// sessionMeta 是会话列表项（协议 SessionInfo 的 UI 投影）。
type sessionMeta struct {
	projectRoot  string
	id           string
	name         string
	firstMessage string
	modified     time.Time
	messageCount int
	// current 标记当前打开的会话（含尚未落盘的新会话）。
	historyResult                      bool
	scopedResult                       bool
	current, highlighted               bool
	searchKey                          string
	searchIndex                        int
	archived, running, waiting, unread bool
	unresolved                         bool
	teamSession                        bool
	outcome                            string
}

func sessionMetaFromInfo(s protocol.SessionInfo) sessionMeta {
	return sessionMeta{id: s.ID, name: s.Name, firstMessage: s.FirstMessage,
		modified: time.UnixMilli(s.ModifiedMS), messageCount: s.MessageCount, archived: s.Archived}
}

// Client composes the original sidecar method set; pi.Client and existing
// test doubles need no adapter. Consumers may depend on a focused port.
type Client interface {
	SessionPort
	ApprovalPort
	ModelPort
	CapabilityPort
	MemoryPort
	PlanningPort
	DelegationPort
}

// SessionPort owns the session, transport and event stream lifecycle.
type SessionPort interface {
	CreateSession(ctx context.Context, req protocol.SessionRequest) (protocol.SessionResponse, error)
	ListSessions(ctx context.Context, req protocol.ListSessionsRequest) (protocol.ListSessionsResponse, error)
	ImportSession(ctx context.Context, req protocol.ImportSessionRequest) (protocol.SessionResponse, error)
	DeleteSession(ctx context.Context, req protocol.DeleteSessionRequest) error
	Prompt(ctx context.Context, req protocol.PromptRequest) error
	Abort(ctx context.Context, req protocol.AbortRequest) error
	CompactSession(ctx context.Context, req protocol.CompactSessionRequest) (protocol.CompactionResult, error)
	HelloInfo() protocol.Hello
	Events() <-chan protocol.Event
	Close() error
}

// ApprovalPort answers a pending request; it cannot start a prompt.
type ApprovalPort interface {
	ResolvePermission(ctx context.Context, req protocol.ResolvePermissionRequest) error
	ResolveQuestion(ctx context.Context, req protocol.ResolveQuestionRequest) error
}

// ModelPort manages model providers and session thinking depth.
type ModelPort interface {
	SubscriptionAuth(ctx context.Context, req protocol.SubscriptionAuthRequest) (protocol.SubscriptionAuthResponse, error)
	InspectProvider(ctx context.Context, req protocol.InspectProviderRequest) (protocol.InspectProviderResponse, error)
	ListModels(ctx context.Context) (protocol.ListModelsResponse, error)
	SetModelsConfig(ctx context.Context, req protocol.SetModelsConfigRequest) (protocol.ListModelsResponse, error)
	SetThinkingLevel(ctx context.Context, req protocol.SetThinkingLevelRequest) (protocol.SetThinkingLevelResponse, error)
}

// CapabilityPort configures skills and MCP servers.
type CapabilityPort interface {
	ListSkills(ctx context.Context, projectRoot string) (protocol.ListSkillsResponse, error)
	InstallSkill(ctx context.Context, req protocol.InstallSkillRequest) (protocol.InstallSkillResponse, error)
	SetSkillEnabled(ctx context.Context, req protocol.SetSkillEnabledRequest) (protocol.SkillInfo, error)
	ReadSkill(ctx context.Context, req protocol.SkillDocumentRequest) (protocol.SkillDocument, error)
	SaveSkill(ctx context.Context, req protocol.SaveSkillRequest) (protocol.SkillDocument, error)
	ListMCPServers(ctx context.Context) (protocol.ListMCPServersResponse, error)
	SetMCPConfig(ctx context.Context, servers []protocol.McpServerConfig) (protocol.ListMCPServersResponse, error)
	ReloadMCP(ctx context.Context) (protocol.ListMCPServersResponse, error)
	ConnectMCPServer(ctx context.Context, req protocol.ConnectMCPServerRequest) (protocol.ListMCPServersResponse, error)
}

// MemoryPort reads and updates workspace memory and its preferences.
type MemoryPort interface {
	ListMemory(ctx context.Context, req protocol.ListMemoryRequest) (protocol.ListMemoryResponse, error)
	ReadMemory(ctx context.Context, req protocol.ReadMemoryRequest) (protocol.ReadMemoryResponse, error)
	WriteMemory(ctx context.Context, req protocol.WriteMemoryRequest) (protocol.WriteMemoryResponse, error)
	ArchiveMemory(ctx context.Context, req protocol.ArchiveMemoryRequest) error
	GetMemoryPreferences(ctx context.Context) (protocol.MemoryPreferences, error)
	SetMemoryPreferences(ctx context.Context, prefs protocol.MemoryPreferences) (protocol.MemoryPreferences, error)
}

// PlanningPort manages todos, calendar events and reminders.
type PlanningPort interface {
	ListTodos(ctx context.Context, req protocol.ListTodosRequest) (protocol.ListTodosResponse, error)
	CreateTodo(ctx context.Context, req protocol.CreateTodoRequest) (protocol.Todo, error)
	CompleteTodo(ctx context.Context, id string) error
	ListCalendarEvents(ctx context.Context, req protocol.ListCalendarEventsRequest) (protocol.ListCalendarEventsResponse, error)
	ListReminders(ctx context.Context) (protocol.ListRemindersResponse, error)
	AckReminder(ctx context.Context, id string) error
}

// DelegationPort inspects and stops delegated runs.
type DelegationPort interface {
	ListDelegations(ctx context.Context, req protocol.ListDelegationsRequest) (protocol.ListDelegationsResponse, error)
	GetDelegationResults(ctx context.Context, req protocol.GetDelegationResultsRequest) (protocol.GetDelegationResultsResponse, error)
	StopDelegation(ctx context.Context, id string) (protocol.DelegationInfo, error)
}

// pilotStore 是 Chat 依赖的旧会话仓库能力（*sessions.Store 满足）。
type pilotStore interface {
	List() ([]sessions.Summary, error)
	Read(id string) ([]sessions.Message, error)
}

// openStore 打开 Pilot 旧会话仓库；变量形式便于测试替换。
var openStore = func() (pilotStore, error) { return sessions.DefaultStore() }

// dial 建立到 sidecar 的连接；变量形式便于测试替换。
var dial = func(ctx context.Context) (Client, error) {
	c, err := dialPi(ctx)
	if err != nil {
		return nil, err
	}
	return c, nil
}

// connectBackoff 是拨号失败后的自动重试间隔（首次 + 3 次重试）。
// 500ms/1s/2s 覆盖 sidecar 启动抖动与端口就绪延迟；全部失败才落
// connErr 交还用户。变量形式便于测试注入毫秒级间隔（不依赖墙钟）。
var connectBackoff = []time.Duration{
	500 * time.Millisecond,
	time.Second,
	2 * time.Second,
}

// permissionRequest 是 UI 挂起的权限确认。
type permissionRequest struct {
	expanded  bool
	id        string
	toolName  string
	toolInput string
}

// pendingQuestion 是 UI 挂起的 AskUser 提问（PP-02；同时至多一条，
// 与权限确认同理：SDK 顺序执行工具）。
type pendingQuestion struct {
	id        string
	questions []protocol.Question
}

// pilotSession 是 Pilot 旧会话列表项（internal/sessions 投影）。
type pilotSession struct {
	id, title string
	updated   time.Time
}

// ArchivedTeamItem represents a hidden/archived Team Bot or Group surfaced in
// the unified "已归档" dialog so users can reopen or restore it in 1 click.
type ArchivedTeamItem struct {
	ID, Title, Subtitle string
	Open                func()
	Restore             func()
}

// Chat 是 Chat 页状态。除 mu 保护的字段外仅主线程访问。
type Chat struct {
	// Sound emits optional click feedback when enabled in Settings.
	Sound *components.AudioService
	// TrustedProject resolves the desktop owner's decision at session creation.
	TrustedProject        func(string) bool
	team                  *teamConversation
	WorkspaceRoot         func() string
	ExtraArchivedItems    func() []ArchivedTeamItem
	SecretPrompts         func(*ui.Context)
	MentionMembers        func() []string
	OnBotDetails          func()
	OnBotCapabilities     func()
	BotSettings           func(*ui.Context)
	BotSettingsFooter     func(*ui.Context)
	BotModelPicker        func(*ui.Context, string) ui.Element
	BotDetailName         func(*ui.Context, string)
	OnDetailClosed        func()
	WorkingFolder         func(*ui.Context, ui.Element)
	OnWorkingFolderClosed func()
	manager               *Manager
	ready                 *sessionReady
	ignoreReplay          bool
	preparing, deleting   bool
	runID, lastOutcome    string
	automationGrant       *protocol.AutomationGrant
	runActive, unread     bool
	runCancel             context.CancelFunc
	directoryError        string
	lastActivity          time.Time
	avatarLook            whale.Look
	characterMotion       whale.Motion
	rolePurpose           string
	AvatarLookup          func(projectRoot, sessionID string) whale.Look
	PurposeLookup         func(projectRoot, sessionID string) string
	CharacterSettings     func(*ui.Context)
	// OnToggleSplit 由 App 注入（并排开关；nil 时按钮不显示）。
	OnToggleSplit func()
	// OnFork 由 App 注入（分叉当前会话到并排栏；nil 时按钮不显示）。
	OnFork func()
	// OnSessionStarted 由 App 注入（PP-04：会话创建成功后建工作台
	// 目录；nil 时不建）。
	OnSessionStarted func(projectRoot, sessionID string)
	// OnCompaction 由 App 注入；成功压缩后写当前工作台 checkpoint。
	OnCompaction func(CompactionCheckpoint)
	win          *mygo.Window
	pal          theme.Palette
	model        string // 下一次新会话使用的渠道模型 ID
	sessionModel string // 当前 session 实际模型（SDK resolvedModel），只用于执行结果展示
	projectRoot  string

	mu              sync.RWMutex
	client          Client
	connecting      bool
	connErr         string
	sessionID       string
	sessionRevision uint64 // advances on session or transport replacement, even if its ID is reused
	owner           bool   // 连接所有权（Attach 建立；注入的共享连接为 false）
	// closed 由 Close 置位：此后拨号、自动重连与 RetryConnect 全部
	// 让位（应用退出/页面销毁后防 sidecar 复活；app 层 shell.go 与
	// app.go 的并排关闭都走 Close）。
	closed   bool
	eventHub *eventHub

	sessions         []sessionMeta
	archivedSessions []sessionMeta
	loadingSessions  bool
	archiveOpen      bool
	archiveError     string
	archiveList      ui.ListState
	archived         bool // Last known archive flag for a live session not yet listed by the SDK.
	// planMode 是计划模式（新会话只读工具白名单；R-M2.4）。
	planMode bool
	messages []*message
	// models 保留渠道与显示名；ID 是选择的唯一标识，不能用短名判等。
	models               []protocol.ModelInfo
	modelsLoaded         bool
	modelsError          string
	modelSelector        modelSelectorState
	compactView          bool
	shellView            bool
	inlinePanel          bool
	displayPrefs         DisplayPreferences
	flatMessages         bool
	rightPanel           chatPanel
	detailAboutOpen      bool
	shareFeedback        components.CopyFeedback
	detailEditing        bool
	detailContent        func(*ui.Context)
	detailBrowser        func(*ui.Context)
	detailBrowserFocus   string
	detailBrowserRefocus bool
	detailContentClosed  func()
	detailScroll         ui.ScrollState
	detailLinkFocus      string
	detailUsage          *UsagePanel
	botSettingsOpen      bool
	botSettingsEpoch     uint64
	botCapabilityRefocus bool
	botModelRefocus      bool
	botSettingsReturn    bool
	detailRefocus        bool
	detailWidth          float32
	composerRefocus      bool
	detailWidthLimit     float32
	detailResizing       bool
	detailDrag           detailDrag
	OnDetailWidthChanged func(float32)
	detailMoreOpen       bool
	sessionDrawer        bool
	drawerSessList       ui.ListState
	navigationList       ui.ListState
	navigationRailList   ui.ListState
	navigationSearchList ui.ListState
	navigationSearchOpen bool
	navigationQuery      string
	historySearch        historyState
	history              historyReader
	backgroundOpen       bool
	backgroundList       ui.ListState
	toolsOpen            bool
	turnRail             bizcomponents.TurnRailState
	transcriptRows       []transcriptRow
	msgFirstRow          []int
	mdReveal             markdown.Reveal
	mdTheme              markdown.Theme
	mdThemePal           theme.Palette
	mdThemePrefs         DisplayPreferences
	mdThemeReady         bool
	queueSteering        int
	queueFollowUp        int
	clock                func() time.Time
	// OnOpenChannels 打开模型配置入口（App 注入）。
	OnOpenChannels func()
	// OnOpenCallLogs opens logs scoped to this chat, including split/history views.
	OnOpenCallLogs func()
	// OnOpenWorkspacePanel opens a host-owned pane beside this conversation.
	OnOpenWorkspacePanel func(string)
	// NavigationSearchItems exposes host-owned Bot, group and command routes.
	NavigationSearchItems func(query string) []NavigationSearchItem
	// OnNavigate returns the shell to chat when its persistent directory is used.
	OnNavigate func()
	// OnToggleSidebar is supplied by the application shell. In shell mode the
	// header's leading sidebar icon controls the shell rather than opening a
	// second session directory.
	OnToggleSidebar func()
	// SidebarCollapsed reports the current shell presentation for the header's
	// accessible label. It is nil outside the application shell.
	SidebarCollapsed func() bool
	OnRetryModels    func()
	// files 是 @ 引用的项目文件索引（首次 @ 时构建）。
	files *fileIndex
	// perm 是挂起中的权限请求（同时至多一条：SDK 顺序执行工具）。
	perm *permissionRequest
	// question 是挂起中的 AskUser 提问（同时至多一条，PP-02）。
	question *pendingQuestion
	// changes 是 Changes 面板状态（PP-07）。
	changes changesState
	// wtree 是 worktree 管理 Modal 状态（PP-07）。
	wtree worktreeState
	// delegations 是委派看板缓存（delegation-update 事件流维护，PP-06）。
	delegations []protocol.DelegationInfo
	// onDelegations 是看板刷新回调（App 注入；onMain 内 invalidate）。
	onDelegations func()
	// agentOutput 是 Agent bash 的只读输出投影；由 Chat 事件循环唯一写入，
	// 终端页只读，避免多个消费者竞争 Client.Events()。
	agentOutput AgentOutputSink
	// qsel 是提问横幅的选择态（题下标 → label → 选中；随新提问重置）。
	qsel business.QuestionDecision
	// pilotOpen 非空表示正在只读浏览 Pilot 旧会话（输入禁用）。
	pilotOpen string
	// attachedDirs 是会话的附加授权目录（PP-04；App 注入）。
	attachedDirs []string
	// vaultRoot 是 Obsidian Vault 根目录（PP-13；App 注入）。
	vaultRoot string
	// thinkingLevel/efficiencyMode 是当前 Chat 的新会话模型深度配置。
	thinkingLevel  string
	efficiencyMode bool
	// workbenchDir 是当前会话的工作台目录（PP-04；App 经
	// SetWorkbench 注入，头部展示/打开）。
	workbenchDir string
	// compaction 状态只影响 Chat UI；恢复真相源仍是 SDK session entry。
	compacting       bool
	compactionNotice string
	compactionKey    string
	pilotList        []pilotSession
	input            string
	pending          []attachment // 输入区待发送附件
	composer         composerState
	list             ui.ListState
	sessList         ui.ListState
	md               markdown.Options
	nextID           int
}

// CompactionCheckpoint 是 App/Workbench 之间的稳定交接载荷。
type CompactionCheckpoint struct {
	SessionID            string
	ProjectRoot          string
	WorkbenchDir         string
	Reason               string
	CreatedAt            time.Time
	Summary              string
	FirstKeptEntryID     string
	TokensBefore         int64
	EstimatedTokensAfter int64
	Details              any
}

// New 建 Chat。
func New(model string) *Chat {
	return &Chat{
		model:         model,
		thinkingLevel: "off",
		turnRail:      bizcomponents.NewTurnRailState(),
	}
}

// SetAgentOutput 注入 Agent bash 输出投影。传 nil 表示关闭投影；不影响
// sidecar 的执行与上下文回注。
func (ch *Chat) SetAgentOutput(sink AgentOutputSink) {
	ch.mu.Lock()
	ch.agentOutput = sink
	ch.mu.Unlock()
}

// SetCompactionNotice 供 App 报告 checkpoint 落盘错误，不改变 SDK
// compaction 已完成的状态。
func (ch *Chat) SetCompactionNotice(notice string) {
	ch.onMain(func() {
		ch.compactionNotice = notice
		ch.invalidate()
	})
}

// Attach 记录窗口引用并异步连接 sidecar；连接成功后建首个会话。
func (ch *Chat) Attach(win *mygo.Window, projectRoot string) {
	ch.win = win
	ch.mu.Lock()
	ch.projectRoot = projectRoot
	ch.mu.Unlock()
	go ch.connect(projectRoot)
}

// AttachClient 注入既有连接（App 层共享单连接的多 Chat 场景，
// R-M2.6）：不建新 sidecar 进程，直接复用；事件循环过滤本会话。
func (ch *Chat) AttachClient(win *mygo.Window, projectRoot string, c Client) {
	ch.win = win
	ch.mu.Lock()
	ch.projectRoot = projectRoot
	ch.bindClientLocked(c)
	ch.connecting = false
	ch.mu.Unlock()
	h := eventHubFor(c)
	if h != nil {
		go ch.eventLoopSubscription(h.subscribe(ch), c)
	}
	ch.NewSession()
	ch.refreshSessions()
}

func (ch *Chat) connect(projectRoot string) {
	ctx := context.Background()
	// singleflight：connecting 在 mu 内 test-and-set；Attach、
	// RetryConnect 与断连自愈并发触发时同一时刻只有一条序列在飞，
	// 后来者直接返回。closed（应用退出）也在此拦截。
	ch.mu.Lock()
	if ch.closed || ch.connecting {
		ch.mu.Unlock()
		return
	}
	ch.connecting = true
	ch.mu.Unlock()
	ch.invalidate()

	var lastErr error
	for attempt := 0; attempt <= len(connectBackoff); attempt++ {
		if attempt > 0 {
			time.Sleep(connectBackoff[attempt-1]) // 退避；期间保持 connecting=true
			ch.mu.RLock()
			stop := ch.closed || ch.client != nil
			ch.mu.RUnlock()
			if stop { // 已关闭，或 AttachClient 已注入共享连接：让位
				ch.mu.Lock()
				ch.connecting = false
				ch.mu.Unlock()
				return
			}
		}
		c, err := dial(ctx)
		if err == nil {
			ch.onConnected(c)
			return
		}
		lastErr = err
	}
	ch.mu.Lock()
	ch.connecting = false
	ch.connErr = fmt.Sprintf("%v（已自动重试 %d 次）", lastErr, len(connectBackoff))
	ch.mu.Unlock()
	ch.invalidate()
}

// onConnected 是连接成功路径（首连与重试成功共用）：置 client/owner、
// 清空 connErr（成功即清除历史错误）、起事件循环并补建首个会话
// （sessions 为空时 NewSession 兑底也在此生效）。
func (ch *Chat) onConnected(c Client) {
	ch.mu.Lock()
	if ch.closed || !ch.connecting {
		// 拨号期间归属被改变（Close，或 AttachClient 注入共享连接）：
		// 弃用冗余拨号结果并回收 sidecar 进程，不覆盖现有状态。
		ch.mu.Unlock()
		_ = c.Close()
		return
	}
	ch.bindClientLocked(c)
	ch.connecting = false
	ch.connErr = ""
	ch.owner = true
	ch.mu.Unlock()
	h := eventHubFor(c)
	if h != nil {
		go ch.eventLoopSubscription(h.subscribe(ch), c)
	}

	ch.NewSession() // 首个会话
	ch.refreshSessions()
}

// openPilotSession 只读浏览 Pilot 旧会话。
func (ch *Chat) openPilotSession(id string) {
	if ch.streaming() || ch.compacting {
		return
	}
	store, err := openStore()
	if err != nil {
		return
	}
	msgs, err := store.Read(id)
	if err != nil {
		return
	}
	ch.pilotOpen = id
	ch.messages = ch.messages[:0]
	for _, m := range msgs {
		cm := &message{
			id:       ch.next(),
			mine:     m.Role == "user",
			text:     m.Text,
			thinking: m.Thinking,
			done:     true,
		}
		for _, tu := range m.Tools {
			cm.tools = append(cm.tools, &toolCall{
				id: tu.ID, name: tu.Name, input: tu.Input, state: toolDone, open: false,
			})
		}
		ch.messages = append(ch.messages, cm)
	}
	ch.invalidate()
}

// ensureFileIndex 懒构建文件索引。
func (ch *Chat) ensureFileIndex() {
	if ch.files == nil && ch.projectRoot != "" {
		ch.files = buildFileIndex(ch.projectRoot)
	}
}

// ConnErr 返回连接失败的终态错误（重试耗尽后非空；成功连接会被
// 清空）。侧栏状态行据此区分「连接中」与「连接失败」。
func (ch *Chat) ConnErr() string {
	ch.mu.RLock()
	defer ch.mu.RUnlock()
	return ch.connErr
}

// RetryConnect 手动重连入口（连接失败时 UI 的"重连"按钮）：每次
// 调用从头开始完整的退避重试序列（重试计数随新序列重置）。幂等
// ——已连接、序列在飞或已 Close 时直接返回；connect 的 singleflight
// 兑底并发窗口（两个 RetryConnect 同时过检只出一条序列）。
func (ch *Chat) RetryConnect() {
	if ch.manager != nil {
		if ch.manager.Client() == nil {
			ch.manager.Connect()
		} else {
			ch.manager.prepare(ch)
		}
		return
	}
	ch.mu.RLock()
	c, connecting := ch.client, ch.connecting
	ch.mu.RUnlock()
	if c != nil || connecting {
		return
	}
	if ch.projectRoot == "" {
		return
	}
	go ch.connect(ch.projectRoot)
}

func (ch *Chat) newSessionWithDraft() {
	if ch.manager == nil {
		ch.NewSession()
		return
	}
	target := ch.manager.Open(ch.projectRoot, "", ch)
	target.input, target.pending = ch.input, ch.pending
	ch.input, ch.pending = "", nil
	if ch.manager.OnSelect != nil {
		ch.manager.OnSelect(ch, target)
	}
}

// NewSession 新建会话并立即在 sidecar 创建（新 id）。
func (ch *Chat) NewSession() {
	if ch.manager != nil {
		target := ch.manager.Open(ch.projectRoot, "", ch)
		if ch.manager.OnSelect != nil {
			ch.manager.OnSelect(ch, target)
		}
		return
	}
	if ch.compacting {
		return
	}
	ch.mu.RLock()
	c := ch.client
	ch.mu.RUnlock()
	if c == nil {
		return
	}
	res, err := c.CreateSession(context.Background(), protocol.SessionRequest{
		ProjectRoot:    ch.projectRoot,
		ProjectTrusted: ch.trustFor(ch.projectRoot),
		Model:          ch.model,
		ReadOnly:       ch.planMode,
		AttachedDirs:   ch.attachedDirs,
		VaultRoot:      ch.vaultRoot,
		ThinkingLevel:  ch.thinkingLevel,
		EfficiencyMode: ch.efficiencyMode,
	})
	if err != nil {
		ch.setErr(err)
		return
	}
	ch.mu.Lock()
	ch.bindSessionLocked(res)
	ch.mu.Unlock()
	ch.messages = nil
	ch.shareFeedback = components.CopyFeedback{}
	ch.pilotOpen = ""
	ch.markCurrent(res.SessionID, true)
	if ch.OnSessionStarted != nil {
		ch.OnSessionStarted(ch.projectRoot, res.SessionID)
	}
	ch.invalidate()
}

// ForkFrom 分叉（R-M2.7）：把 parent 最近上下文（最后一条 user 与
// assistant 消息，各截 2KB）作为本会话首条 prompt 注入。调用前提：
// 本 Chat 已 AttachClient（有会话）。
func (ch *Chat) ForkFrom(parent *Chat) {
	if parent == nil || ch == nil {
		return
	}
	if parent.team != nil {
		ch.setErr(errors.New("Bot 的历史不能分叉到普通会话"))
		return
	}
	var b strings.Builder
	b.WriteString("【分叉会话】以下是父会话的最近上下文，请基于它继续：\n\n")
	lastUser, lastAssistant := "", ""
	for _, m := range parent.messages {
		if m.mine && m.text != "" {
			lastUser = m.text
		}
		if !m.mine && m.text != "" {
			lastAssistant = m.text
		}
	}
	const limit = 2 * 1024
	if lastUser != "" {
		b.WriteString("用户：")
		b.WriteString(truncateRunes(lastUser, limit))
		b.WriteString("\n\n")
	}
	if lastAssistant != "" {
		b.WriteString("助手：")
		b.WriteString(truncateRunes(lastAssistant, limit))
		b.WriteString("\n\n")
	}
	b.WriteString("（请基于以上上下文继续任务。）")
	ch.appendUser("（分叉自父会话）", nil)
	ch.promptCurrent(b.String(), nil)
}

func truncateRunes(s string, limit int) string {
	return business.TruncateChatText(s, limit)
}

// deleteSession 删除一个持久化会话（IT-2；当前会话被删时新建接续）。
func (ch *Chat) deleteSession(id string) {
	if ch.manager != nil {
		ch.manager.deleteSession(ch, ch.projectRoot, id)
		return
	}
	if ch.streaming() {
		return
	}
	ch.mu.RLock()
	c := ch.client
	ch.mu.RUnlock()
	if c == nil {
		return
	}
	go func() {
		if err := c.DeleteSession(context.Background(), protocol.DeleteSessionRequest{
			SessionID: id, ProjectRoot: ch.projectRoot,
		}); err != nil {
			return
		}
		ch.onMain(func() {
			if id == ch.currentSessionID() {
				ch.NewSession()
			}
			ch.refreshSessionsAsync()
		})
	}()
}

// RunPrompt 供自动化等外部触发（R-M3.3）：主线程新建会话 + 本地
// 用户消息 + 占位，prompt 异步下发（与手动发送同路径）。
func (ch *Chat) RunPrompt(text string) error {
	if ch.team != nil {
		return errors.New("团队自动化必须通过 Bot 调度入口执行")
	}
	if ch.manager != nil {
		ch.onMain(func() {
			target := ch.manager.Open(ch.projectRoot, "", ch)
			target.appendUser(text, nil)
			target.promptCurrent(text, nil)
		})
		return nil
	}
	ch.mu.RLock()
	c := ch.client
	ch.mu.RUnlock()
	if c == nil {
		return errors.New("sidecar 未连接")
	}
	done := make(chan error, 1)
	ch.onMain(func() {
		if ch.pilotOpen != "" {
			ch.pilotOpen = ""
		}
		ch.NewSession()
		ch.appendUser(text, nil)
		ch.promptCurrent(text, nil)
		done <- nil
	})
	select {
	case err := <-done:
		return err
	case <-time.After(15 * time.Second):
		return errors.New("自动化触发超时（UI 忙）")
	}
}

// SendPrompt submits to this already registered model (automation/fork); the
// manager holds delivery until create/restore has completed.
func (ch *Chat) SendPrompt(text string) {
	if ch.history.only || ch.streaming() || ch.deleting || ch.teamBlocked() || ch.isQueuedConversation() {
		return
	}
	ch.takeOverAutomation()
	ch.appendUser(text, nil)
	ch.promptCurrent(text, nil)
}

func (ch *Chat) SetStatusError(err error) { ch.setErr(err) }

// SetDefaultModel 仅设置后续新会话的默认值，不在渠道页点击时同步 RPC，
// 也不改变当前 session 的实际模型与消息头。模型下拉有独立的空会话即时切换语义。
func (ch *Chat) SetDefaultModel(id string) {
	if ch.team != nil {
		return
	}
	ch.model = id
	ch.invalidate()
}

// togglePlan 切换计划模式（下次新会话生效）。
func (ch *Chat) togglePlan() {
	if ch.team != nil {
		ch.setErr(errors.New("Bot 的执行配置请在团队详情中修改"))
		return
	}
	ch.planMode = !ch.planMode
	if ch.planMode || len(ch.messages) == 0 {
		ch.newSessionWithDraft()
	}
}
func (ch *Chat) openSession(id string) {
	if ch.manager != nil {
		target := ch.manager.Inspect(ch.projectRoot, id)
		if ch.manager.OnSelect != nil {
			ch.manager.OnSelect(ch, target)
		}
		return
	}
	ch.mu.RLock()
	c := ch.client
	ch.mu.RUnlock()
	if c == nil || ch.streaming() || ch.compacting || id == ch.sessionID {
		return
	}
	res, err := c.CreateSession(context.Background(), protocol.SessionRequest{
		ProjectRoot:    ch.projectRoot,
		ProjectTrusted: ch.trustFor(ch.projectRoot),
		Model:          ch.model,
		SessionID:      id,
		AttachedDirs:   ch.attachedDirs,
		VaultRoot:      ch.vaultRoot,
		ThinkingLevel:  ch.thinkingLevel,
		EfficiencyMode: ch.efficiencyMode,
	})
	if err != nil {
		ch.setErr(err)
		return
	}
	ch.mu.Lock()
	ch.bindSessionLocked(res)
	ch.mu.Unlock()
	ch.shareFeedback = components.CopyFeedback{}
	ch.messages = nil
	ch.pilotOpen = ""
	ch.markCurrent(res.SessionID, true)
	if ch.OnSessionStarted != nil {
		ch.OnSessionStarted(ch.projectRoot, res.SessionID)
	}
	ch.invalidate()
}

// refreshSessions 从 sidecar 拉会话列表。
func (ch *Chat) refreshSessions() {
	ch.mu.RLock()
	c := ch.client
	ch.mu.RUnlock()
	if c == nil {
		ch.onMain(func() { ch.loadingSessions = false })
		return
	}
	list, err := c.ListSessions(context.Background(), protocol.ListSessionsRequest{
		ProjectRoot: ch.projectRoot, Archive: "all",
	})
	ch.onMain(func() {
		ch.loadingSessions = false
		if err != nil {
			ch.directoryError = err.Error()
			return
		}
		ch.directoryError = ""
		metas := make([]sessionMeta, 0, len(list.Sessions))
		for _, info := range list.Sessions {
			meta := sessionMetaFromInfo(info)
			meta.projectRoot = ch.projectRoot
			metas = append(metas, meta)
		}
		ch.setDirectory(metas)
		// 只展示 ~/.mygo-pilot 下由当前 sidecar 管理的会话；不读取
		// 其他 Pilot/历史仓库。
		ch.pilotList = nil
	})
}

// loadPilotSessions 拉 Pilot 旧会话（最近 20 条，失败静默——旧数据
// 不存在属正常）。
func (ch *Chat) loadPilotSessions() {
	store, err := sessions.DefaultStore()
	if err != nil {
		return
	}
	list, err := store.List()
	if err != nil || len(list) == 0 {
		return
	}
	if len(list) > 20 {
		list = list[:20]
	}
	out := make([]pilotSession, 0, len(list))
	for _, s := range list {
		out = append(out, pilotSession{id: s.ID, title: s.Title, updated: s.UpdatedAt})
	}
	ch.pilotList = out
}

// markCurrent 把当前会话置顶标记为 current；onlyCurrent 时为尚未
// 落盘的新会话补一个占位项。
func (ch *Chat) markCurrent(id string, placeholder bool) {
	if id == "" {
		return
	}
	found := false
	for i := range ch.sessions {
		ch.sessions[i].current = ch.sessions[i].id == id
		found = found || ch.sessions[i].current
	}
	ch.archived = false
	for i := range ch.archivedSessions {
		ch.archivedSessions[i].current = ch.archivedSessions[i].id == id
		ch.archived = ch.archived || ch.archivedSessions[i].current
	}
	if placeholder && !found && !ch.archived {
		ch.sessions = append([]sessionMeta{{
			id:      id,
			name:    "新会话",
			current: true,
		}}, ch.sessions...)
	}
}

// ---------------------------------------------------------------------------
// 事件循环与状态机
// ---------------------------------------------------------------------------

// eventLoop 消费事件流并在主线程更新消息（16ms 合帧）。
func (ch *Chat) eventLoop(c Client) {
	h := eventHubFor(c)
	if h != nil {
		ch.eventLoopSubscription(h.subscribe(ch), c)
		return
	}
	// Non-comparable test clients cannot be keyed in a shared hub.
	if c.Events() == nil {
		return
	}
	events := make(chan protocol.Event)
	go func() {
		for e := range c.Events() {
			events <- e
		}
		close(events)
	}()
	ch.eventLoopSubscription(&eventSubscription{events: events, done: make(chan struct{})}, c)
}

func (ch *Chat) eventLoopSubscription(sub *eventSubscription, c Client) {
	var dirty bool
	flush := func() { dirty = false; ch.invalidate() }

	for {
		var e protocol.Event
		select {
		case <-sub.done:
			return
		case next, ok := <-sub.events:
			if !ok {
				ch.onDisconnect(c)
				return
			}
			e = next
		}
		if e.SessionID != ch.currentSessionID() {
			continue // 其它会话的事件（多会话恢复场景 R-M1.5 路由）
		}
		ch.handleEvent(e)
		if !dirty {
			dirty = true
			ch.onMain(func() { flush() })
			time.Sleep(16 * time.Millisecond)
		}
	}

}

// handleEvent mutates one conversation; Manager invokes it on the UI dispatcher.
func (ch *Chat) handleEvent(e protocol.Event) {
	switch e.Type {
	case protocol.EventMessageStart:
		ch.onMessageStart(e)
	case protocol.EventMessageDelta:
		ch.onDelta(e)
	case protocol.EventThinkingDelta:
		ch.onThinking(e)
	case protocol.EventToolStart:
		ch.onToolStart(e)
	case protocol.EventToolUpdate:
		ch.onToolUpdate(e)
	case protocol.EventToolEnd:
		ch.onToolEnd(e)
	case protocol.EventMessageEnd:
		ch.onMessageEnd(e)
	case protocol.EventPermissionRequest:
		ch.onPermissionRequest(e)
	case protocol.EventQuestionRequest:
		ch.onQuestionRequest(e)
	case protocol.EventDelegationUpdate:
		ch.onDelegationUpdate(e)
	case protocol.EventAgentEnd:
		ch.onAgentEnd(e)
	case protocol.EventSessionEnd:
		ch.onSessionEnd(e)
	case protocol.EventCompactionStart:
		ch.onCompactionStart(e)
	case protocol.EventCompactionEnd:
		ch.onCompactionEnd(e)
	case protocol.EventThinkingLevelChanged:
		ch.thinkingLevel = e.ThinkingLevel
	case protocol.EventQueueUpdate:
		ch.queueSteering = max(0, e.Steering)
		ch.queueFollowUp = max(0, e.FollowUp)
	default:
		return // agent-start 暂不驱动 UI
	}
}

// onDisconnect 处理事件流终结：client 一致性检查防旧连接的残留
// 事件循环误清新连接（重连就位后旧循环才退出的窗口）；closed 时
// 不写 connErr（退出中不闪错误态）。
func (ch *Chat) onDisconnect(c Client) {
	ch.mu.Lock()
	if ch.client != c {
		ch.mu.Unlock()
		return
	}
	reconnect := ch.owner && !ch.closed && ch.projectRoot != ""
	ch.bindClientLocked(nil)
	ch.connecting = false
	ch.owner = false
	if !ch.closed {
		ch.connErr = "sidecar 连接已断开"
	}
	ch.mu.Unlock()
	ch.invalidate()
	if reconnect {
		go ch.connect(ch.projectRoot)
	}
}

// onPermissionRequest 挂起权限确认（UI 弹窗）。
func (ch *Chat) onPermissionRequest(e protocol.Event) {
	ch.perm = &permissionRequest{
		id:        e.RequestID,
		toolName:  e.ToolName,
		toolInput: e.ToolInput,
	}
}

// onDelegationUpdate 委派状态迁移（PP-06）：更新缓存并通知 UI 刷新。
func (ch *Chat) onDelegationUpdate(e protocol.Event) {
	if e.Delegation == nil {
		return
	}
	ch.mu.Lock()
	d := *e.Delegation
	for i := range ch.delegations {
		if ch.delegations[i].ID == d.ID {
			ch.delegations[i] = d
			ch.mu.Unlock()
			ch.notifyDelegations()
			return
		}
	}
	ch.delegations = append([]protocol.DelegationInfo{d}, ch.delegations...)
	ch.mu.Unlock()
	ch.notifyDelegations()
}

// Delegations 返回当前缓存快照（UI 看板用；主动刷新走 LoadDelegations）。
func (ch *Chat) Delegations() []protocol.DelegationInfo {
	ch.mu.Lock()
	defer ch.mu.Unlock()
	out := make([]protocol.DelegationInfo, len(ch.delegations))
	copy(out, ch.delegations)
	return out
}

// SetDelegationsForTesting 注入看板缓存（仅测试）。
func (ch *Chat) SetDelegationsForTesting(ds []protocol.DelegationInfo) {
	ch.mu.Lock()
	ch.delegations = ds
	ch.mu.Unlock()
}

// LoadDelegations 主动拉全量看板（进入 Agent 页时）。
func (ch *Chat) LoadDelegations(parentID string) {
	_, _, revision, client := ch.SessionBinding()
	if client == nil {
		return
	}
	go func() {
		res, err := client.ListDelegations(context.Background(), protocol.ListDelegationsRequest{SessionID: parentID})
		if err == nil {
			ch.onMain(func() {
				ch.mu.Lock()
				if ch.closed || revision != ch.sessionRevision {
					ch.mu.Unlock()
					return
				}
				ch.delegations = res.Delegations
				ch.mu.Unlock()
				ch.notifyDelegations()
			})
		}
	}()
}

// ProjectRoot 返回当前项目根（Changes 面板/工作台等 UI 用）。
func (ch *Chat) ProjectRoot() string {
	ch.mu.RLock()
	defer ch.mu.RUnlock()
	return ch.projectRoot
}

// SessionBinding atomically identifies the session and transport used for a
// host-side read. A standalone Chat can be rebound to the same ID between frames.
func (ch *Chat) SessionBinding() (project, session string, revision uint64, client Client) {
	ch.mu.RLock()
	defer ch.mu.RUnlock()
	return ch.projectRoot, ch.sessionID, ch.sessionRevision, ch.client
}

// bindClientLocked invalidates scoped UI reads on the transport transition,
// not on a later frame. Re-preparing a view on the same pointer client leaves
// its cache alone. Non-comparable value clients are conservatively a new binding.
func (ch *Chat) bindClientLocked(c Client) {
	if (c == nil || reflect.ValueOf(c).Comparable()) && c == ch.client {
		return
	}
	ch.client = c
	ch.sessionRevision++
	ch.delegations = nil
}

// A standalone model is reused on a session switch; none of its old delegation
// rows (including their stop actions) belong to the new binding. Caller holds mu.
func (ch *Chat) bindSessionLocked(res protocol.SessionResponse) {
	ch.sessionID = res.SessionID
	ch.sessionModel = orDefault(res.ResolvedModel, ch.model)
	ch.sessionRevision++
	ch.delegations = nil
}

// SetOnDelegations 注入看板刷新回调（App 装配时）。
func (ch *Chat) SetOnDelegations(fn func()) {
	ch.mu.Lock()
	ch.onDelegations = fn
	ch.mu.Unlock()
}

// StopDelegationByID 停止委派（UI 看板按钮；结果经事件流刷新）。
func (ch *Chat) StopDelegationByID(id string) {
	_, _, revision, client := ch.SessionBinding()
	if client == nil {
		return
	}
	go func() {
		if _, err := client.StopDelegation(context.Background(), id); err != nil {
			ch.onMain(func() {
				ch.mu.Lock()
				if ch.closed || ch.sessionRevision != revision {
					ch.mu.Unlock()
					return
				}
				ch.connErr = err.Error()
				ch.mu.Unlock()
				ch.invalidate()
			})
		}
	}()
}

// GetDelegationFull 精读委派全文（UI「全文」展开）。
func (ch *Chat) GetDelegationFull(id string) (string, error) {
	ch.mu.RLock()
	client := ch.client
	ch.mu.RUnlock()
	if client == nil {
		return "", nil
	}
	res, err := client.GetDelegationResults(context.Background(), protocol.GetDelegationResultsRequest{ID: id, Full: true})
	if err != nil {
		return "", err
	}
	return res.FullText, nil
}

// notifyDelegations 触发 UI 回调（onMain）。
func (ch *Chat) notifyDelegations() {
	ch.mu.RLock()
	notify := ch.onDelegations
	ch.mu.RUnlock()
	if notify != nil {
		notify()
	}
}

// onQuestionRequest 挂起 AskUser 提问（UI 横幅）。
func (ch *Chat) onQuestionRequest(e protocol.Event) {
	ch.question = &pendingQuestion{id: e.QuestionID, questions: e.Questions}
	ch.qsel = nil // a new request always starts unanswered
}

// cancelQuestion 取消挂起提问（回合结束/会话终止；sidecar flush 已
// 把工具结果标记为取消，UI 只需收尾）。
func (ch *Chat) cancelQuestion() {
	if ch.question == nil {
		return
	}
	ch.question = nil
	ch.qsel = nil
	ch.messages = append(ch.messages, &message{
		id: ch.next(), text: "（提问已取消）", done: true,
	})
}

// onAgentEnd 回合终态：非重试的 agent-end 表示本次 prompt 结束——
// 若仍有挂起提问（abort 场景），收尾为已取消气泡。
func (ch *Chat) onAgentEnd(e protocol.Event) {
	if e.WillRetry {
		return
	}
	ch.queueSteering, ch.queueFollowUp = 0, 0
	ch.cancelQuestion()
}

// resolveQuestion 提交用户选择（UI 横幅调用）。
func (ch *Chat) resolveQuestion(answers map[string]string) {
	q := ch.question
	ch.question = nil
	ch.qsel = nil
	if ch.manager != nil {
		ch.manager.updateDirectory(ch.projectRoot)
	}
	if q == nil {
		return
	}
	ch.mu.RLock()
	c := ch.client
	sid := ch.sessionID
	ch.mu.RUnlock()
	if c == nil {
		return
	}
	go func() {
		_ = c.ResolveQuestion(context.Background(), protocol.ResolveQuestionRequest{
			SessionID: sid, QuestionID: q.id, Answers: answers,
		})
	}()
}

// resolvePermission 裁决（UI 按钮调用）。
func (ch *Chat) resolvePermission(choice business.PermissionDecision) {
	p := ch.perm
	ch.perm = nil
	if ch.manager != nil {
		ch.manager.updateDirectory(ch.projectRoot)
	}
	if p == nil {
		return
	}
	ch.mu.RLock()
	c := ch.client
	sid := ch.sessionID
	ch.mu.RUnlock()
	if c == nil {
		return
	}
	req := choice.Request(sid, p.id)
	go func() { _ = c.ResolvePermission(context.Background(), req) }()
}

func (ch *Chat) currentSessionID() string {
	ch.mu.RLock()
	defer ch.mu.RUnlock()
	return ch.sessionID
}

// onMessageStart：assistant 新占位；user echo 去重（本地已加）。
func (ch *Chat) onMessageStart(e protocol.Event) {
	if e.Role == "user" {
		return
	}
	if ch.manager != nil && len(ch.messages) > 0 {
		last := ch.messages[len(ch.messages)-1]
		if !last.mine && !last.done && last.text == "" && last.thinking == "" && len(last.tools) == 0 {
			return
		}
	}
	ch.messages = append(ch.messages, ch.newReply())
}

// newReply 建 assistant 占位（记录模型与时刻，供消息头显示）。
func (ch *Chat) newReply() *message {
	return &message{id: ch.next(), model: orDefault(ch.sessionModel, ch.model), at: time.Now()}
}

// onDelta 追加流式文本到当前 assistant 消息。
func (ch *Chat) onDelta(e protocol.Event) {
	if m := ch.streamingReply(); m != nil {
		m.text += e.Text
	}
}

// onThinking 追加思考文本。
func (ch *Chat) onThinking(e protocol.Event) {
	if m := ch.streamingReply(); m != nil {
		m.thinking += e.Text
	}
}

// onToolStart 记工具卡片（挂在当前 assistant 消息；无占位则补）。
func (ch *Chat) onToolStart(e protocol.Event) {
	m := ch.streamingReply()
	if m == nil {
		m = ch.newReply()
		ch.messages = append(ch.messages, m)
	}
	tc := &toolCall{
		id: e.ToolCallID, name: e.ToolName, input: e.ToolInput, state: toolRunning,
	}
	if !e.Replay {
		tc.startedAt = ch.now()
	}
	m.tools = append(m.tools, tc)
	if isShellTool(e.ToolName) {
		if sink := ch.agentOutputSink(); sink != nil && !e.Replay && !ch.history.only {
			sink.Start(ch.eventSessionID(e), e.ToolCallID, shellCommand(e.ToolInput))
		}
	}
}

func (ch *Chat) onToolUpdate(e protocol.Event) {
	if tc := ch.findTool(e.ToolCallID); tc != nil {
		if e.ToolInput != "" && e.ToolInput != "{}" {
			tc.input = e.ToolInput
		}
		name := e.ToolName
		if name == "" {
			name = tc.name
		}
		if isShellTool(name) {
			out := shellToolOutput(e.ToolResult)
			tc.result, tc.truncated = out.Text, out.Truncated
			if sink := ch.agentOutputSink(); sink != nil && !e.Replay && !ch.history.only {
				sink.Update(ch.eventSessionID(e), e.ToolCallID, out.Text, out.Truncated)
			}
		} else {
			tc.result = e.ToolResult
		}
	}
}

func (ch *Chat) onToolEnd(e protocol.Event) {
	if tc := ch.findTool(e.ToolCallID); tc != nil {
		name := e.ToolName
		if name == "" {
			name = tc.name
		}
		if isShellTool(name) {
			out := shellToolOutput(e.ToolResult)
			tc.result, tc.truncated = out.Text, out.Truncated
			if sink := ch.agentOutputSink(); sink != nil && !e.Replay && !ch.history.only {
				errText := ""
				if e.ToolIsError {
					errText = out.Text
				}
				sink.Finish(ch.eventSessionID(e), e.ToolCallID, out.Text, e.ToolIsError, out.Truncated, errText)
			}
		} else {
			tc.result = e.ToolResult
		}
		if e.ToolIsError {
			tc.state = toolError
		} else {
			tc.state = toolDone
		}
		if !tc.startedAt.IsZero() && !e.Replay {
			if d := ch.now().Sub(tc.startedAt); d > 0 {
				tc.duration = d
			}
		}
	}
}

func (ch *Chat) now() time.Time {
	if ch.clock != nil {
		return ch.clock()
	}
	return time.Now()
}

func (ch *Chat) agentOutputSink() AgentOutputSink {
	ch.mu.RLock()
	defer ch.mu.RUnlock()
	return ch.agentOutput
}

func (ch *Chat) eventSessionID(e protocol.Event) string {
	if e.SessionID != "" {
		return e.SessionID
	}
	return ch.currentSessionID()
}

// onMessageEnd 用全文兜底（协议带完整文本）。role=user 是实时 echo
// （本地已有同文本消息，跳过）或历史回放（本地没有，补一条完成态）。
func (ch *Chat) onMessageEnd(e protocol.Event) {
	applyTime := func(m *message) {
		if e.MessageTS > 0 {
			m.at = time.UnixMilli(e.MessageTS)
		} else if e.Replay || strings.HasPrefix(e.MessageID, "hist-") {
			m.at = time.Time{}
		}
	}
	if e.Role == "user" {
		if last := ch.lastUser(); last == nil || last.text != e.Text || e.Replay || strings.HasPrefix(e.MessageID, "hist-") {
			ch.appendUser(e.Text, replayImages(e.Images))
		}
		if m := ch.lastUser(); m != nil {
			applyTime(m)
		}
		return
	}
	if m := ch.streamingReply(); m != nil {
		applyTime(m)
		if e.Text != "" {
			m.text = e.Text
		}
		if ch.manager != nil {
			m.done = true
		}
	}
}

// lastUser 取最后一条用户消息。
func (ch *Chat) lastUser() *message {
	for i := len(ch.messages) - 1; i >= 0; i-- {
		if ch.messages[i].mine {
			return ch.messages[i]
		}
	}
	return nil
}

// onSessionEnd 收尾当前流式消息。
func (ch *Chat) onSessionEnd(e protocol.Event) {
	var m *message
	if n := len(ch.messages); n > 0 && !ch.messages[n-1].mine && !ch.messages[n-1].done {
		m = ch.messages[n-1]
	}
	if m == nil && e.Error != "" {
		m = ch.newReply()
		ch.messages = append(ch.messages, m)
	}
	if m != nil {
		if e.Error != "" {
			m.text += "\n\n> ⚠️ " + e.Error
		}
		m.done = true
	}
	ch.cancelQuestion() // 会话终止：挂起提问一并收尾
	ch.perm = nil
	ch.refreshSessionsAsync()
}

func (ch *Chat) onCompactionStart(e protocol.Event) {
	ch.compacting = true
	ch.compactionNotice = "正在压缩上下文…"
}

func (ch *Chat) onCompactionEnd(e protocol.Event) {
	ch.compacting = false
	if e.CompactionAborted || e.Error != "" || e.CompactionSummary == "" {
		if e.Error != "" {
			ch.compactionNotice = "压缩失败：" + e.Error
		} else if e.CompactionAborted {
			ch.compactionNotice = "压缩已取消"
		}
		return
	}
	ch.applyCompactionResult(e.SessionID, protocol.CompactionResult{
		Summary:              e.CompactionSummary,
		FirstKeptEntryID:     e.FirstKeptEntryID,
		TokensBefore:         e.TokensBefore,
		EstimatedTokensAfter: e.EstimatedTokensAfter,
		Details:              e.CompactionDetails,
	}, e.CompactionReason)
}

func (ch *Chat) applyCompactionResult(sessionID string, result protocol.CompactionResult, reason string) {
	key := sessionID + "\\x00" + result.FirstKeptEntryID + "\\x00" + result.Summary
	ch.compacting = false
	ch.compactionNotice = fmt.Sprintf("已压缩上下文（约 %d → %d tokens）", result.TokensBefore, result.EstimatedTokensAfter)
	if key == ch.compactionKey {
		return
	}
	ch.compactionKey = key
	if ch.OnCompaction != nil {
		ch.OnCompaction(CompactionCheckpoint{
			SessionID:            sessionID,
			ProjectRoot:          ch.projectRoot,
			WorkbenchDir:         ch.workbenchDir,
			Reason:               reason,
			CreatedAt:            time.Now(),
			Summary:              result.Summary,
			FirstKeptEntryID:     result.FirstKeptEntryID,
			TokensBefore:         result.TokensBefore,
			EstimatedTokensAfter: result.EstimatedTokensAfter,
			Details:              result.Details,
		})
	}
}

// CycleThinkingLevel 在当前会话中循环 thinking 档位；SDK 会按模型能力
// clamp，返回的实际档位经 RPC/事件回填。
func (ch *Chat) CycleThinkingLevel() {
	if ch.history.only {
		return
	}
	levels := []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}
	idx := 0
	for i, level := range levels {
		if level == ch.thinkingLevel {
			idx = i
			break
		}
	}
	next := levels[(idx+1)%len(levels)]
	ch.mu.RLock()
	client, sid := ch.client, ch.sessionID
	ch.mu.RUnlock()
	if client == nil || sid == "" {
		ch.thinkingLevel = next
		return
	}
	ch.launchUIWork(func() {
		res, err := client.SetThinkingLevel(context.Background(), protocol.SetThinkingLevelRequest{SessionID: sid, Level: next})
		ch.onMain(func() {
			if err == nil {
				ch.thinkingLevel = res.Level
			}
			ch.invalidate()
		})
	})
}

func (ch *Chat) ToggleEfficiencyMode() {
	if ch.team != nil {
		return
	}
	ch.efficiencyMode = !ch.efficiencyMode
	ch.compactionNotice = map[bool]string{true: "效率模式已开启（新会话生效）", false: "效率模式已关闭（新会话生效）"}[ch.efficiencyMode]
	ch.invalidate()
}

func (ch *Chat) ThinkingLevel() string { return ch.thinkingLevel }
func (ch *Chat) EfficiencyMode() bool  { return ch.efficiencyMode }

// Compact 请求手动压缩。SDK 会先中止当前 Agent 回合，因此 UI 只在
// 当前 Chat 空闲时允许调用；恢复和下一轮上下文仍由 SDK 管理。
func (ch *Chat) Compact(customInstructions string) {
	if ch.teamBlocked() {
		return
	}
	if ch.history.only {
		return
	}
	if ch.streaming() || ch.compacting {
		return
	}
	ch.mu.RLock()
	c, sid := ch.client, ch.sessionID
	ch.mu.RUnlock()
	if c == nil || sid == "" {
		return
	}
	ch.compacting = true
	ch.compactionNotice = "正在压缩上下文…"
	ch.invalidate()
	ch.launchUIWork(func() {
		result, err := c.CompactSession(context.Background(), protocol.CompactSessionRequest{
			SessionID: sid, CustomInstructions: customInstructions,
		})
		ch.onMain(func() {
			if ch.currentSessionID() != sid {
				return
			}
			if err != nil {
				ch.compacting = false
				ch.compactionNotice = "压缩失败：" + err.Error()
				ch.invalidate()
				return
			}
			// 正常路径由 compaction-end 事件先落 checkpoint；若事件因
			// 断连/拥塞缺失，RPC 响应仍是可幂等应用的 fallback。
			ch.applyCompactionResult(sid, result, "manual")
			ch.invalidate()
		})
	})
}

func (ch *Chat) findTool(id string) *toolCall {
	for i := len(ch.messages) - 1; i >= 0; i-- {
		for _, tc := range ch.messages[i].tools {
			if tc.id == id {
				return tc
			}
		}
	}
	return nil
}

// streamingReply 找最后一条未完成的 assistant 消息。
func (ch *Chat) streamingReply() *message {
	for i := len(ch.messages) - 1; i >= 0; i-- {
		if !ch.messages[i].mine {
			return ch.messages[i]
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// 发送 / 停止 / 重发
// ---------------------------------------------------------------------------

// send 提交输入（主线程）。/stress 走本地压测流。
func (ch *Chat) send() {
	if !ch.canSend() {
		return
	}
	text := strings.TrimSpace(ch.input)
	ch.takeOverAutomation()
	files := ch.pending
	ch.input = ""
	ch.pending = nil
	ch.composer.notice = ""
	ch.composer.plusOpen = false
	ch.appendUser(text, files)

	if text == "/stress" && len(files) == 0 && ch.team == nil {
		go ch.stressFeed()
		return
	}
	ch.promptCurrent(text, files)
}

// promptCurrent keeps images as typed SDK content blocks, including resend.
func (ch *Chat) promptCurrent(text string, files []attachment) {
	if ch.history.only || (ch.manager != nil && ch.runActive) || ch.teamBlocked() || ch.isQueuedConversation() {
		return
	}
	ch.messages = append(ch.messages, ch.newReply())
	full := text
	var images []protocol.PromptImage
	for _, f := range files {
		if f.image != nil {
			images = append(images, *f.image)
			continue
		}
		lang := strings.TrimPrefix(filepath.Ext(f.name), ".")
		full += fmt.Sprintf("\n\n**附件：%s**\n\n```%s\n%s\n```", f.name, lang, f.content)
	}
	ch.mu.RLock()
	c := ch.client
	sid := ch.sessionID
	ch.mu.RUnlock()
	purpose := ch.RolePurpose()
	if ch.manager != nil {
		if ch.team != nil {
			ch.team.draftText, ch.team.draftFiles = text, slices.Clone(files)
		}
		ctx, cancel := context.WithCancel(context.Background())
		ch.lastActivity = time.Now()
		ch.runID, ch.runActive, ch.runCancel, ch.lastOutcome = newRunID(), true, cancel, ""
		ch.manager.updateDirectory(ch.projectRoot)
		ch.manager.submit(ch, protocol.PromptRequest{SessionID: sid, RunID: ch.runID, Text: full, Images: images, RolePurpose: purpose, Automation: ch.automationGrant}, ctx)
		return
	}
	if c == nil {
		ch.applyEnd(sid, "sidecar 未连接")
		return
	}
	go func() {
		if err := c.Prompt(context.Background(), protocol.PromptRequest{
			SessionID: sid, Text: full, Images: images, RolePurpose: purpose,
		}); err != nil {
			ch.onMain(func() { ch.applyEnd(sid, err.Error()) })
		}
	}()
}

// resend 重发最后一条用户消息：截断其后的消息再发。
func (ch *Chat) resend() {
	if ch.history.only || ch.team != nil {
		return
	}
	last := -1
	for i, m := range ch.messages {
		if m.mine {
			last = i
		}
	}
	if last < 0 || ch.streaming() {
		return
	}
	ch.takeOverAutomation()
	m := ch.messages[last]
	ch.messages = ch.messages[:last]
	ch.appendUser(m.text, m.files)
	ch.promptCurrent(m.text, m.files)
}

func (ch *Chat) appendUser(text string, files []attachment) {
	ch.messages = append(ch.messages, &message{
		id: ch.next(), mine: true, text: text, done: true, files: files, at: time.Now(),
	})
}

// stop 停止当前回合：下发 abort；终态由 session-end/agent-end 事件
// 收尾（挂起提问一并取消）。
func (ch *Chat) stop() {
	if ch.team != nil {
		ch.manager.stopTeam(ch)
		return
	}
	ch.mu.RLock()
	c := ch.client
	sid := ch.sessionID
	ch.mu.RUnlock()
	runID := ch.runID
	if ch.manager != nil && ch.runCancel != nil {
		ch.runCancel()
	}
	if c == nil {
		ch.applyEnd(sid, "")
		return
	}
	go func() {
		err := c.Abort(context.Background(), protocol.AbortRequest{SessionID: sid, RunID: runID})
		if err != nil {
			ch.onMain(func() { ch.setErr(fmt.Errorf("停止失败：%w", err)) })
		}
	}()
}

func (ch *Chat) applyEnd(sessionID, errText string) {
	if m := ch.streamingReply(); m != nil {
		if errText != "" {
			m.text += "\n\n> ⚠️ " + errText
		}
		m.done = true
	}
}

// removeAttachment 移除待发送附件。
func (ch *Chat) removeAttachment(i int) {
	ch.pending = append(ch.pending[:i], ch.pending[i+1:]...)
}

// ---------------------------------------------------------------------------
// 压测（/stress）
// ---------------------------------------------------------------------------

// stressFeed 本地喂入 ~50KB 混合 markdown，16ms/帧流式节奏。
func (ch *Chat) stressFeed() {
	ch.onMain(func() {
		ch.appendUser("/stress", nil)
		ch.messages = append(ch.messages, ch.newReply())
	})
	for chunk := range streamChunks(stressDoc, 96, 16*time.Millisecond) {
		chunk := chunk
		ch.onMain(func() {
			r := ch.streamingReply()
			if r != nil {
				r.text += chunk
			}
		})
	}
	ch.onMain(func() { ch.applyEnd("", "") })
}

// ---------------------------------------------------------------------------
// 杂项
// ---------------------------------------------------------------------------

func (ch *Chat) next() int { ch.nextID++; return ch.nextID }

// shortModel 取模型 ID 的短名（去掉厂商前缀，消息头与模型 chip 共用）。
func shortModel(id string) string {
	if id == "" {
		return "自动"
	}
	if i := strings.Index(id, "/"); i >= 0 {
		return id[i+1:]
	}
	return id
}

// SetAttachedDirs 注入附加授权目录（新会话生效；PP-04）。
func (ch *Chat) SetAttachedDirs(dirs []string) {
	ch.attachedDirs = dirs
}

// SetVaultRoot 注入 Obsidian Vault 根目录（新会话生效；PP-13）。
func (ch *Chat) SetVaultRoot(root string) {
	ch.vaultRoot = root
}

// SetWorkbench 注入工作台目录（头部展示；PP-04）。
func (ch *Chat) SetWorkbench(dir string) {
	ch.workbenchDir = dir
	ch.configureMediaLoader()
	ch.invalidate()
}

// PI 暴露 sidecar 客户端（App 各页复用；仅读连接，不接管生命周期）。
func (ch *Chat) PI() interface {
	ModelPort
	CapabilityPort
	MemoryPort
	PlanningPort
	DelegationPort
	CompactSession(ctx context.Context, req protocol.CompactSessionRequest) (protocol.CompactionResult, error)
	ImportSession(ctx context.Context, req protocol.ImportSessionRequest) (protocol.SessionResponse, error)
	HelloInfo() protocol.Hello
} {
	ch.mu.RLock()
	defer ch.mu.RUnlock()
	return ch.client
}

// PIImporter 是迁移工具的面（ImportSession）。
func (ch *Chat) PIImporter() interface {
	ImportSession(ctx context.Context, req protocol.ImportSessionRequest) (protocol.SessionResponse, error)
} {
	ch.mu.RLock()
	defer ch.mu.RUnlock()
	return ch.client
}

// Close 关闭 sidecar 连接。owner=false（注入的共享连接）时不关闭
// ——生命周期归 App 层（R-M2.6）。置 closed：此后拨号、自动重连与
// RetryConnect 全部让位（防应用退出/页面销毁后 sidecar 复活）。
func (ch *Chat) Close() {
	if ch.manager != nil {
		return
	} // Pane disposal is not conversation disposal.
	ch.mu.Lock()
	ch.closed = true
	c, owner := ch.client, ch.owner
	h := ch.eventHub
	ch.mu.Unlock()
	if h != nil {
		h.unsubscribe(ch)
	}
	if c != nil && owner {
		_ = c.Close()
	}
}

// SharedClient 暴露连接给并排 Chat 注入（App 层协调；注入方须
// SetOwner(false) 防误关）。
func (ch *Chat) SharedClient() Client {
	ch.mu.RLock()
	defer ch.mu.RUnlock()
	return ch.client
}

// SetOwner 标记连接所有权（Attach 建立的为 owner）。
func (ch *Chat) SetOwner(v bool) {
	ch.mu.Lock()
	ch.owner = v
	ch.mu.Unlock()
}

func (ch *Chat) setErr(err error) {
	ch.mu.Lock()
	ch.connErr = err.Error()
	ch.mu.Unlock()
	ch.invalidate()
}

func (ch *Chat) refreshSessionsAsync() {
	if ch.manager != nil {
		ch.onMain(func() { ch.manager.Refresh(ch.projectRoot) })
		return
	}
	go ch.refreshSessions()
}

// launchUIWork keeps blocking work off the native event thread. A standalone
// headless Chat has no dispatcher: its caller owns all model access, so work
// must complete synchronously (the same contract as attachFiles/onMain).
// Managed/headed views retain asynchronous execution and UI-dispatched results.
func (ch *Chat) launchUIWork(work func()) {
	if ch.manager == nil && ch.win == nil {
		work()
		return
	}
	go work()
}

// onMain 在主线程执行 fn；无窗口（测试）时同步执行。
func (ch *Chat) onMain(fn func()) {
	if ch.manager != nil {
		ch.manager.dispatch(fn)
		return
	}
	if ch.win != nil {
		ch.win.Update(fn)
		return
	}
	fn()
}

func (ch *Chat) invalidate() { ch.onMain(func() {}) }

func (ch *Chat) streaming() bool {
	if ch.manager != nil && ch.runActive {
		return true
	}
	return len(ch.messages) > 0 && !ch.messages[len(ch.messages)-1].done
}

func (ch *Chat) trustFor(root string) bool {
	return ch.TrustedProject != nil && ch.TrustedProject(root)
}
