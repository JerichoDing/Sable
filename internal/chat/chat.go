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
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"sable/internal/business"
	bizcomponents "sable/internal/business/components"
	"sable/internal/components"
	"sable/internal/orchestration/queue"
	"sable/internal/protocol"
	"sable/internal/services/settings"
	"sable/internal/theme"
	"sable/internal/whale"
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
	name          string
	workspaceRoot string // source of an explicitly selected file
	workspacePath string // relative path for a workspace context selection
	content       string
	image         *protocol.PromptImage
	preview       *ui.Bitmap
	size          int
	wireBytes     int // JSON-encoded contribution to a prompt, including file metadata
}

// message 是一条聊天消息。assistant 含 thinking/工具卡片/markdown 三层。
type message struct {
	failure                          *replyFailure
	turn                             retryConfiguration
	originalContext                  *promptContext
	automationName                   string
	automationSource, sourceExpanded bool
	id                               int
	entryID                          string
	mine                             bool
	text                             string
	quote                            string
	thinking                         string
	// thinkingOpen 保留用户对思考过程折叠面板的选择，避免每帧按 done 重置。
	thinkingOpen     bool
	thinkingOpenSet  bool
	tools            []*toolCall
	toolsExpanded    bool
	toolsExpandedSet bool
	expandedToolID   string
	done             bool
	files            []attachment
	copyFeedback     components.CopyFeedback
	linkFeedback     components.CopyFeedback
	exportBusy       bool
	actionError      string
	// model/at 是 assistant 消息头的模型短名与到达时刻（pilot 对齐：
	// 头像旁的模型名 + 时间行）。user 消息不用。
	model            string
	at               time.Time
	skillActivations []protocol.SkillActivation
	mdChunks         markdownChunkCache
}

// sessionMeta 是会话列表项（协议 SessionInfo 的 UI 投影）。
type sessionMeta struct {
	projectRoot  string
	groupRoot    *string
	id           string
	name         string
	firstMessage string
	lastMessage  string
	modified     time.Time
	messageCount int
	// current 标记当前打开的会话（含尚未落盘的新会话）。
	historyResult                              bool
	scopedResult                               bool
	current, highlighted                       bool
	searchKey                                  string
	searchIndex                                int
	archived, pinned, running, waiting, unread bool
	unresolved                                 bool
	teamSession                                bool
	outcome                                    string
}

func sessionMetaFromInfo(s protocol.SessionInfo) sessionMeta {
	return sessionMeta{id: s.ID, name: s.Name, firstMessage: s.FirstMessage, lastMessage: s.LastMessage,
		modified: time.UnixMilli(s.ModifiedMS), messageCount: s.MessageCount, archived: s.Archived, pinned: s.Pinned, groupRoot: s.GroupRoot}
}

// Client composes the original sidecar method set; pi.Client and existing
// test doubles need no adapter. Consumers may depend on a focused port.
type Client interface {
	SessionPort
	ApprovalPort
	ModelPort
	CapabilityPort
	MemoryPort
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
	SetSessionModel(ctx context.Context, req protocol.SetSessionModelRequest) (protocol.SetSessionModelResponse, error)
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

// ArchivedTeamItem represents a hidden/archived Team Bot or Group surfaced in
// the unified "已归档" dialog so users can reopen or restore it in 1 click.
type ArchivedTeamItem struct {
	ID, Title, Subtitle string
	Open                func()
	Restore             func()
}

// Chat 是 Chat 页状态。除 mu 保护的字段外仅主线程访问。
type Chat struct {
	ReadModelLibrary                 func() settings.ModelLibrary
	SaveModelLibrary                 func(settings.ModelLibrary)
	authFailedModel                  string
	missingModelID, missingModelName string
	latestFailure, confirmRetry      *replyFailure
	retryUser                        *message
	submittedDraft                   *submittedComposerDraft
	activeAttemptUser                *message
	contextUsageRatio                *float64
	sessionCostUSD                   *float64
	topicUI                          topicUIState
	messageMenu                      messageMenuState
	messageEdit                      messageEditState
	messageDeleteBusy                bool
	messageLink                      messageLinkState

	// Sound emits optional click feedback when enabled in Settings.
	Sound *components.AudioService
	// TrustedProject resolves the desktop owner's decision at session creation.
	TrustedProject     func(string) bool
	team               *teamConversation
	WorkspaceRoot      func() string
	CanCopyMessageLink func() bool
	OnProjectOpen      func(string)
	OnActionError      func(error)
	// OnSessionMoveReveal opens the destination list and returns its row origin.
	OnSessionMoveReveal       func(from, group, sessionID, origin string, pinned bool) string
	OnSessionPinReveal        func(group, sessionID, origin string, pinned bool) string
	OnSessionArchiveReveal    func(group, sessionID, origin string, archived bool) string
	OnNavigationSessionReveal func(archived, pinned bool)
	OnNavigationSearchIntent  func()
	ExtraArchivedItems        func() []ArchivedTeamItem
	SecretPrompts             func(*ui.Context)
	MentionMembers            func() []string
	OnBotDetails              func()
	OnBotCapabilities         func()
	BotSettings               func(*ui.Context)
	BotSettingsFooter         func(*ui.Context)
	BotModelPicker            func(*ui.Context, string) ui.Element
	BotDetailName             func(*ui.Context, string)
	OnDetailClosed            func()
	DraftProjectSelector      func(*ui.Context)
	ProjectDisplayName        func(string) string
	ProjectDirectories        func(string) []string
	WorkingFolder             func(*ui.Context, ui.Element)
	OnWorkingFolderClosed     func()
	manager                   *Manager
	ready                     *sessionReady
	ignoreReplay              bool
	preparing, deleting       bool
	modelChanging             bool
	modelChangeEpoch          uint64
	modelUncertain            bool
	nextModel                 string
	stopping                  bool
	runID, lastOutcome        string
	automationGrant           *protocol.AutomationGrant
	runActive, unread         bool
	runCancel                 context.CancelFunc
	directoryError            string
	groupRoot                 *string
	initialGroupPending       bool
	lastActivity              time.Time
	avatarLook                whale.Look
	characterMotion           whale.Motion
	rolePurpose               string
	AvatarLookup              func(projectRoot, sessionID string) whale.Look
	PurposeLookup             func(projectRoot, sessionID string) string
	CharacterSettings         func(*ui.Context)
	// OnToggleSplit 由 App 注入（并排开关；nil 时按钮不显示）。
	OnToggleSplit func()
	// OnFork 由 App 注入（分叉当前会话到并排栏；nil 时按钮不显示）。
	OnFork func()
	// OnSessionStarted 由 App 注入（PP-04：会话创建成功后建工作台
	// 目录；nil 时不建）。
	OnSessionStarted func(projectRoot, sessionID string)
	// OnSessionContentChanged reports local transcript mutations after persistence.
	OnSessionContentChanged func()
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

	sessions           []sessionMeta
	archivedSessions   []sessionMeta
	loadingSessions    bool
	archiveOpen        bool
	archiveError       string
	sessionActions     sessionActionState
	sessionActionEpoch uint64
	archiveList        ui.ListState
	archived           bool   // Last known archive flag for a live session not yet listed by the SDK.
	pinned             bool   // Last known pin for a live session not yet listed by the SDK.
	manualSessionName  string // Preserves a renamed live session before it appears on disk.
	// planMode 是计划模式（新会话只读工具白名单；R-M2.4）。
	planMode   bool
	fullAccess bool
	messages   []*message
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
	find                 transcriptFind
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
	// SidebarActive reports whether the shell is currently displaying this chat.
	SidebarActive func() bool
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
	// attachedDirs 是会话的附加授权目录（PP-04；App 注入）。
	attachedDirs []string
	// vaultAccess 是当前活跃 Obsidian Vault 访问策略（App 注入，替代旧裸 VaultRoot）。
	vaultAccess     *protocol.VaultAccess
	planningEnabled *bool
	calendarEnabled *bool
	// Go-owned collab hooks（替代已删除的 sidecar delegation RPC）。
	LoadCollab            func(parentID string) ([]protocol.DelegationInfo, error)
	StopCollab            func(id string) error
	ReadCollabFull        func(id string) (string, error)
	RenderSessionChildren func(c *ui.Context, parentSessionID string)
	// Prompt enrichment hooks（计划一 ~ 引用、计划三 Vault 上下文、计划四 Skill 激活跳转）。
	PlanningContextFor     func(text string) string
	PlanningMentionsFor    func(query string) []business.MentionOption
	SkillMentionsFor       func(query string) []business.MentionOption
	MCPMentionsFor         func(query string) []business.MentionOption
	VaultContextFor        func() *protocol.VaultUserContext
	OnSkillActivationClick func(slug string)
	// Queue 是 Go 权威延迟发送队列协调器（运行中按 Enter 排队，右侧点击插队立即中断执行）。
	Queue *queue.Coordinator
	// 当前会话由 sidecar 返回可用档位；速度按回合发送。
	modelControls  protocol.ModelControls
	serviceTier    string
	thinkingLevel  string
	efficiencyMode bool
	// workbenchDir 是当前会话的工作台目录（PP-04；App 经
	// SetWorkbench 注入，头部展示/打开）。
	workbenchDir string
	// compaction 状态只影响 Chat UI；恢复真相源仍是 SDK session entry。
	compacting        bool
	compactionNotice  string
	compactionKey     string
	input             string
	textOnlyModel     bool         // actual SDK model for this session, guarded by mu
	pending           []attachment // 输入区待发送附件
	attachmentPreview *attachmentPreview
	composer          composerState
	list              ui.ListState
	transcriptScroll  ui.ScrollState
	sessList          ui.ListState
	md                markdown.Options
	nextID            int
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
		model:        model,
		flatMessages: true,
		turnRail:     bizcomponents.NewTurnRailState(),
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

// SetVaultAccess 注入活跃 Obsidian Vault 访问策略（新会话生效）。
func (ch *Chat) SetVaultAccess(access *protocol.VaultAccess) {
	if access == nil {
		ch.vaultAccess = nil
		return
	}
	cp := *access
	cp.AllowedRoots = append([]string(nil), access.AllowedRoots...)
	ch.vaultAccess = &cp
}

// SetPlanningPolicy 设置会话是否挂载 planning/calendar 工具。
func (ch *Chat) SetPlanningPolicy(planning, calendar bool) {
	p, cal := planning, calendar
	ch.planningEnabled = &p
	ch.calendarEnabled = &cal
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
	CompactSession(ctx context.Context, req protocol.CompactSessionRequest) (protocol.CompactionResult, error)
	ImportSession(ctx context.Context, req protocol.ImportSessionRequest) (protocol.SessionResponse, error)
	HelloInfo() protocol.Hello
} {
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
