package app

import (
	"context"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"sable/internal/appenv"
	"sable/internal/browser"
	"sable/internal/business"
	"sable/internal/chat"
	"sable/internal/components"
	"sable/internal/computer"
	"sable/internal/messagelink"
	"sable/internal/notification"
	"sable/internal/orchestration/automation"
	"sable/internal/orchestration/collab"
	"sable/internal/orchestration/queue"
	"sable/internal/planning"
	"sable/internal/protocol"
	"sable/internal/services/credentials"
	"sable/internal/services/settings"
	"sable/internal/team"
	"sable/internal/term"
	"sable/internal/theme"
	"sable/internal/vault"
	"sable/internal/whale"
	"sable/internal/workspace"
)

// 空模型表示交给 sidecar/SDK 使用当前真实默认模型；不再内置
// pilot-anthropic/glm-5.3 等假模型。
const defaultModel = ""

// App 是应用的根状态。Sable 的架构（docs/执行计划.md）：
// Go 原生 UI + 业务层在本进程，Pi Agent 经 sidecar（sidecar/）以
// JSON-RPC 提供。Chat 页在 R-M0.4 接入；渠道/设置在 R-M1。
type App struct {
	messageLink messageLinkDispatch
	capabilityController
	plugins                 transportPluginsState
	transportLogs           *sessionTransportLogsState
	settingsGrouped         bool
	renderingSettingsDialog bool
	settingsGroupRows       int
	avatarLook              whale.Look // Legacy default; never overwritten by a session choice.
	botMotion               whale.Motion
	sessionCharacters       map[string]map[string]settings.SessionCharacter
	avatarPickerOpen        bool
	win                     *mygo.Window
	nav                     string // 当前导航页：chat、terminal、channels
	pal                     theme.Palette
	chat                    *chat.Chat
	sessionManager          *chat.Manager
	teamRuntime             *team.Service
	teamUI                  teamUIState
	teamError               string
	settingsUsage           *settingsUsageState // instance-owned settings usage snapshot
	delegation              *delegationBoard    // expanded result and cache for the current conversation
	projectChats            map[string]*chat.Chat
	term                    *term.Page

	conversationDocks   map[*chat.Chat]*conversationDock
	dockOwner           *chat.Chat
	dockTerminalFactory func(string) dockTerminal
	dockBrowserOverride dockBrowserHost
	workspaceIOLaunch   func(func() func())
	workspacePicking    bool
	workspacePicker     func(mygo.OpenDialogOptions) ([]string, error)

	// settingsOpen 显示主内容区中的设置页（见 ui_settings_dialog.go）；
	// settingsTab 记住上次的设置 tab。
	settingsOpen                 bool
	settingsModelOrigin          *chat.Chat
	settingsWasOpen              bool
	loginEnabled, loginLoaded    bool
	loginGeneration              uint64
	sidebarReveal                string
	settingsTab                  string
	settingsQuery                string
	settingsSearchBox            ui.Handle
	settingsUnderTop             bool
	settingsOrigins              business.RouteHistory[*settingsRouteOrigin]
	settingsScrolls              map[string]*ui.ScrollState
	settingsSeenTab              string
	settingsSeenRows             []string
	settingsJump                 string
	settingsRefocus              string
	settingsRefocusReady         bool
	frame                        frameState
	frameLayout                  frameLayout
	workspaceMenu                bool
	sidebarMoreOpen              bool
	accountOpen                  bool
	navScroll                    ui.ScrollState
	sidebarQuery                 string
	fileSearch                   fileSearchState
	filesQuery                   string
	filesPageSearch              fileSearchState
	sidebarSearchBox             ui.Handle
	searchHistory                business.HistoryQueue
	searchSave                   business.MutationGuard
	agentPresets                 []settings.AgentPreset
	presetForm                   presetFormState
	secretForm                   secretFormState
	activeSecretRequest          string
	secretAnswers                map[string]*secretAnswerDraft
	navigation                   business.RouteHistory[appRoute]
	underTop                     bool
	pinnedCollapsed              bool
	groupsCollapsed              bool
	sessionsCollapsed            bool
	sidebarSessionStatus         string
	sidebarSessionPreview        bool
	sidebarDisplayOpen           bool
	sidebarDisplayFocus          bool
	sidebarDisplayRefocus        bool
	actionError                  string
	toolsExpanded                bool
	completionSound              *notification.Preferences
	sounds                       *notification.Sounds
	soundError                   string
	clickSounds                  bool
	clickAudio                   *components.AudioService
	clickAudioError              string
	messageStyle                 string
	displayPrefs                 chat.DisplayPreferences
	terminalFontSize             int
	terminalFontFamily           string
	fontOptionsOpen              bool
	fontDrafts                   typographyDraft
	appearance                   string
	colorTheme                   string
	accent                       string
	accentPickerOpen             bool
	appearanceError              string
	diagnosticsMsg               string
	diagnosticsErr               bool
	diagnosticsBusy              bool
	diagnosticsExportDirOverride string
	memoryPrefs                  memoryPreferencesState
	settingsFeedback             map[string]settingsFeedback

	// model 是默认模型（渠道页可切换；settings 持久化）。
	model             string
	detailWidth       float32
	workspaceWidth    float32
	settingsStore     *settings.Store
	settingsLoadError string
	trustedProjects   []string
	// chats[0] 主会话；split 时 chats[1] 并排（共享 sidecar 连接）。
	chats [2]*chat.Chat
	split bool

	// orchestration：统一 SQLite 定时任务、协作子会话、Go 权威排队队列。
	orchMu           sync.Mutex
	autoDBPath       string
	autoHistory      automationHistory
	autoStore        *automation.Store
	autoSched        *automation.Scheduler
	autoNativeHost   *automation.NativeHost
	autoTasks        []automation.Task
	automationUI     automationUIState
	collabDBPath     string
	collabStore      *collab.Store
	collabCoord      *collab.Coordinator
	collabNativeHost *collab.NativeHost
	collabChildren   map[string][]collab.Delegation
	collabExpanded   map[string]bool
	collabChildText  map[string]string
	msgQueue         *queue.Coordinator

	// credentials：MCP 凭据收口到 Go mygo.Secrets。
	credMu   sync.Mutex
	mcpCreds *credentials.MCPStore

	// planning：Go SQLite planning.db + EventKit 双向同步。
	planMu         sync.Mutex
	planDBPath     string
	planStore      *planning.Store
	planSvc        *planning.Service
	planNativeHost *planning.NativeHost
	planSync       *planning.SyncCoordinator

	// vault：本地 Obsidian 文档库（双宿主：侧栏独立页 + 对话右侧 Vault Tab）。
	vaultMu         sync.Mutex
	vaultDataDir    string
	vaultSvc        *vault.Service
	vaultNativeHost *vault.NativeHost
	vaultUnsub      func()
	vaultUI         vaultPageState

	computerMu          sync.Mutex
	desktop             *computer.Service
	computerUI          computerPageState
	computerHUD         *mygo.Window
	browserMu           sync.Mutex
	managedBrowser      *browser.Service
	initialBrowserViews map[*mygo.WebView]chan struct{}

	// sidecarState 是侧栏底部状态行的数据源。
	muStatus     sync.RWMutex
	sidecarState connState
	// sidecarPathOverride 是设置页编辑的 sidecar 路径（保存即注入 env）。
	sidecarPathOverride string
	// vaultPathOverride 是 Obsidian Vault 根目录（PP-13）。
	vaultPathOverride string
	// projectRoots 是用户维护的多工作区根目录（PP-16）。
	projects            map[string]settings.ProjectDefinition
	projectCreate       *projectCreateForm
	projectRoots        []string
	projectCollapsed    map[string]bool
	projectSelectionKey string
	projectDetailRoot   string
	projectOpenEpoch    uint64
	projectPage         projectPageState
	projectSidebar      map[string]*projectSidebarState
	projectArchive      projectArchiveState
	tray                *mygo.Tray
	trayStatus          trayStatusController
	trayCompletedUnread bool
	trayFailedUnread    bool

	// frameTray 在 view() 期间缓存本帧托盘状态，避免每帧重复聚合所有会话。
	frameTray   *trayState
	projectRoot string

	// Workspace pages keep independent drafts, caches and operation tickets per App.
	memoryPageState
	planningPageState

	// PP-17: project-bound review state; IO seams are only set by tests.
	review         *reviewPage
	reviewOverride reviewAPI
	reviewLaunch   func(func() func())

	// 文件页状态。
	fileRoot    *fileNode
	previewPath string
	preview     *previewData
	fileMD      markdown.Options
	// workbench 是会话工作台服务（PP-04）。
	workbench *workspace.Workbench
	// planScheduler 是提醒调度器（PP-03）。
	planScheduler *planning.Scheduler
}

// Run 启动应用：主窗口沿用 cloudmusic 的窗口规格——隐藏标题栏、
// 红绿灯嵌在侧栏、侧栏系统材质、状态记忆。
func Run() error {
	home, _ := os.UserHomeDir()
	if home != "" {
		settings.EnsureDataRoot(home)
	}
	lastRoot := ""
	a := &App{nav: "chat", workbench: workspace.New("")}
	a.memoryEditorState = &memoryEditorState{}
	defer func() {
		if a.teamRuntime != nil {
			_ = a.teamRuntime.Close()
		}
	}()
	if store, err := settings.Default(); err == nil {
		a.settingsStore = store
		if s, err := store.LoadAtStartup(); err == nil {
			a.messageStyle = s.MessageStyle
			a.completionSound = s.CompletionSound
			a.clickSounds = s.ClickSounds
			a.clickAudioService().SetEnabled(s.ClickSounds)
			a.displayPrefs = chat.DisplayPreferences{HideToolCalls: s.HideToolCalls, ShowThinking: s.ShowThinking, EnterInsertsNewline: s.EnterInsertsNewline, BubbleWidth: s.BubbleWidth, FlatWidth: s.FlatWidth, ContentFontSize: s.ContentFontSize, CodeFontSize: s.CodeFontSize, FontFamily: s.FontFamily, CodeFontFamily: s.CodeFontFamily}.Normalized()
			a.terminalFontSize, a.terminalFontFamily = s.TerminalFontSize, s.TerminalFontFamily
			a.appearance = s.Appearance
			a.colorTheme = theme.NormalizeColorTheme(s.ColorTheme)
			a.accent, _ = theme.NormalizeAccent(s.Accent)
			a.sessionCharacters = s.SessionCharacters
			a.avatarLook, _ = whale.NormalizeLook(whale.Look{Shape: s.AvatarShape, Color: s.AvatarColor})
			a.botMotion = whale.MotionPreference(s.BotMotion)
			a.frame.width, a.frame.rail = savedSidebarWidth(s.SidebarWidth, s.SidebarLayout), s.SidebarRail
			a.sidebarSessionStatus = normalizeSidebarSessionStatus(s.SidebarSessionStatus)
			a.sidebarSessionPreview = s.SidebarSessionPreview
			a.detailWidth = s.DetailPanelWidth
			a.workspaceWidth = workspaceWidthPreference(s.WorkspacePanelWidth)
			if s.DefaultModel != "" {
				a.model = s.DefaultModel
			}
			if s.SidecarPath != "" {
				a.sidecarPathOverride = s.SidecarPath
				_ = os.Setenv("MYGO_PI_SIDECAR", s.SidecarPath)
			}
			if s.VaultRoot != "" {
				a.vaultPathOverride = s.VaultRoot
			}
			a.projectRoots = append([]string(nil), s.ProjectRoots...)
			a.projects = s.Projects
			a.modelLibrary = s.ModelLibrary
			a.searchHistory.Restore(s.SearchHistory, searchHistoryLimit)
			a.agentPresets = append([]settings.AgentPreset(nil), s.AgentPresets...)
			a.trustedProjects = s.TrustedProjects
			lastRoot = s.ActiveProjectRoot
		} else {
			a.settingsLoadError = err.Error()
		}
	}
	if a.model == "" {
		a.model = defaultModel
	}
	a.projectRoot = startupWorkspace(lastRoot)
	if a.projectRoot != "" {
		a.term = term.NewPage(a.projectRoot)
		a.chat = a.newChat() // The window can paint before the session manager attaches.
	}
	if err := mygo.App.RegisterURLScheme(messagelink.Scheme(appenv.Current())); err != nil {
		a.messageLink.registrationErr = err
		a.showActionError(fmt.Errorf("消息链接注册失败：%w", err))
	}
	offMessageLink := mygo.App.OnOpenURL(func(raw string) { a.onMain(func() { a.receiveMessageLink(raw) }) })
	defer offMessageLink()
	mygo.App.WhenReady(func() {
		a.startPlanningServices()
		a.win = mygo.NewWindow(mygo.WindowOptions{
			Title:         mygo.App.Name(),
			Width:         theme.WindowWidth,
			Height:        theme.WindowHeight,
			MinWidth:      theme.WindowMinWidth,
			MinHeight:     theme.WindowMinHigh,
			StateKey:      "main",
			TitleBarStyle: mygo.TitleBarHidden,
			// 与 macOS 26 的侧栏应用一致：红绿灯嵌在侧栏内角。
			TrafficLightPosition: &mygo.Point{X: 20, Y: 20},
			Vibrancy:             mygo.VibrancySidebar,
			BackgroundColor:      theme.WindowBackground,
			Content:              ui.View(a.view),
		})
		a.startSessionManager()
		a.startAutomation()
		a.setupShell()
		go a.watchSidecar()
	})
	defer a.closePlanningServices()
	defer a.closeVaultServices()
	defer a.closeOrchestrationServices()
	defer a.closeClickAudio()
	return mygo.App.Run()
}

// sidecar 状态（侧栏底部行）。
type connState = business.SidecarState

const (
	statusOffline    = business.SidecarOffline
	statusConnecting = business.SidecarConnecting
	statusOnline     = business.SidecarOnline
	statusFailed     = business.SidecarFailed
)

func statusLabel(s connState) string { return s.Label() }

// view 是主窗口：左侧导航栏，右侧当前页（cloudmusic 同构）。
func (a *App) view(c *ui.Context) {
	// Observe owner changes even when these pages are off screen (A → B → A).
	a.discardStaleDelegation()
	a.discardStaleSettingsUsage()
	st := a.currentTrayState()
	a.frameTray = &st
	if d := a.currentDock(); d != nil && a.dockOwner.PanelOpen() {
		d.open = false
	}
	if a.sessionManager != nil {
		a.sessionManager.SetProjectPagePreview(a.nav == "project")
		for ch, d := range a.conversationDocks {
			if !a.sessionManager.Contains(ch) {
				d.close()
				delete(a.conversationDocks, ch)
			}
		}
	}

	t := *c.Theme()
	switch a.appearance {
	case "light":
		t = *ui.LightTheme()
	case "dark":
		t = *ui.DarkTheme()
	}
	a.pal = theme.PaletteFor(&t, a.accent, a.colorTheme)
	p := a.pal
	theme.UseAccent(&t, p)
	t.Radius = theme.RadiusUI
	// 原生控件与自绘 kit 使用同一套 mygo-music 语义。
	t.Background, t.Surface, t.Text, t.TextMuted, t.Border = p.Bg, p.Card, p.Text, p.Muted, p.Hairline
	t.SurfaceHover, t.SurfacePressed = p.Hover.Over(p.Card), p.Press.Over(p.Card)
	t.Danger, t.Warning, t.Success = p.Danger, p.Warning, p.Success
	t.Font = a.displayPrefs.FontFamily
	if a.term != nil {
		a.term.SetFont(a.terminalFontFamily, theme.NormalizeUserFont(a.terminalFontSize, theme.TerminalFontDefault))
	}
	c.SetTheme(&t)

	if c.Vibrancy() && (a.appearance == "" || a.appearance == "system") {
		c.Root().Background(ui.Transparent)
	} else {
		c.Root().Background(p.Bg)
	}
	frame := ui.Row(c.Key("app-frame")).Fill().AlignItems(ui.Stretch)
	// Only the window root reads Context.Size. Chat receives the remaining
	// width decision after sidebar, divider and panel budgets are deducted.
	width, _ := c.Size()
	a.frameLayout = a.resolveWindowFrame(width)
	if a.planQuickOpen && a.planQuickSource == "page" && (a.nav != "planning" || a.settingsOpen) {
		a.planQuickOpen = false
	}
	if (a.nav != "planning" || a.settingsOpen) && a.planEdit != nil && a.planEdit.entity == "group" && !a.planEditorSave.Busy() {
		a.openPlanningEditor(nil)
	}
	if a.sessionManager != nil {
		if a.nav != "chat" || a.settingsOpen || a.chat == nil {
			a.sessionManager.Show()
		} else if d := a.currentDock(); d != nil {
			if d.full || !a.frameLayout.inlinePanel {
				a.sessionManager.Show()
			} else {
				a.sessionManager.Show(a.dockOwner)
			}
		} else if a.split {
			a.sessionManager.Show(a.chat, a.chats[1])
		} else {
			a.sessionManager.Show(a.chat)
		}
	}
	frame.Children(func() {
		a.layoutInitialBrowserViews(c)
		// side 必须在 Row 的 Children 回调内创建：在回调外创建会挂到
		// 根节点（根是纵向 Box），导致侧栏被堆在主区上方（R-M0 实测
		/// 会话页整体被挤到窗口下半部）。
		if !a.frame.narrow {
			side := ui.Column(c).Width(a.frameLayout.sidebar).Shrink(0).FillHeight().Label("workspace-sidebar")
			sidebarFill := p.Sidebar
			if c.Vibrancy() {
				sidebarFill = sidebarFill.Alpha(0.85)
			}
			side.Background(sidebarFill)
			side.Children(func() { a.sidebar(c) })
			if !a.frameLayout.rail {
				a.sidebarResize(c)
			}
		}
		// 主区：左边框 hairline（cloudmusic 同款，替代独立分隔线）。
		ui.Box(c.Key("main")).Grow(1).Basis(0).MinWidth(0).Fill().Background(p.Bg).
			BorderWidth(0, 0, 0, 1).BorderColor(p.Hairline).Children(func() {
			if a.settingsOpen && (a.nav == "channels" || a.chat == nil) {
				return
			}
			if title := a.workspacePromptTitle(); title != "" {
				a.workspacePrompt(c, title)
				a.pageTop(c)
				return
			}
			switch a.nav {
			case "project":
				a.projectView(c)
			case "terminal":
				a.term.View(c)
			case "computer":
				a.computerView(c)
			case "files":
				a.filesView(c)
			case "agent":
				a.agentView(c)
			case "team":
				a.teamView(c)
			case "memory":
				a.memoryView(c)
			case "review":
				a.reviewView(c)
			case "planning":
				a.planningView(c)
			case "vault":
				a.vaultView(c)
			case "channels":
				a.channelsView(c)
			default:
				a.chatView(c)
			}
			a.pageTop(c)
		})
	})
	a.workspaceShortcuts(c)
	if a.frame.narrow && !a.frame.overlay && a.chat != nil {
		a.chat.SidebarOverlays(c)
	}
	a.navigationOverlay(c)
	a.settingsDialog(c)
	a.projectCreationDialog(c)
	if !a.settingsOpen {
		a.actionErrorNotice(c)
	}
	a.sessionTransportLogsDialog(c)
	a.syncTrayStatusEndOfFrame()
}

// piClient 借 Chat 的 sidecar 连接（渠道页与 Chat 共用一条连接）。
func (a *App) piClient() piClientRef {
	if a.sessionManager != nil {
		return a.sessionManager.Client()
	}
	if a.chat != nil {
		return a.chat.PI()
	}
	return nil
}

// piClientRef 是 App 各页共用的 sidecar 能力子集（chat.PI 返回）。
type piClientRef = interface {
	chat.ModelPort
	chat.CapabilityPort
	chat.MemoryPort
	CompactSession(ctx context.Context, req protocol.CompactSessionRequest) (protocol.CompactionResult, error)
	ImportSession(ctx context.Context, req protocol.ImportSessionRequest) (protocol.SessionResponse, error)
	HelloInfo() protocol.Hello
}

// invalidate 触发主窗口重绘（必须显式调用 win.Invalidate 唤醒渲染帧）。
// 托盘状态读取各会话的主线程状态，只在 view()（主线程）里同步，不在此处调用：
// invalidate 会被后台 goroutine 调用。
func (a *App) invalidate() {
	if a.win != nil {
		a.win.Update(func() { a.win.Invalidate() })
	}
}

// onMain 在主线程执行 fn 并标记主窗口需要重绘。
func (a *App) onMain(fn func()) {
	if a.win != nil {
		a.win.Update(func() {
			fn()
			a.win.Invalidate()
		})
		return
	}
	fn()
}

// watchSidecar 轮询 sidecar 连接状态驱动侧栏状态行（仅在变化时重绘）。
func (a *App) watchSidecar() {
	for {
		time.Sleep(2 * time.Second)
		next := statusOffline
		if a.sessionManager != nil && a.sessionManager.Client() != nil {
			next = statusOnline
		} else if a.chat != nil {
			if a.chat.PI() != nil {
				next = statusOnline
			} else if a.chat.ConnErr() != "" {
				// 重试耗尽后的终态（connecting 已落定）：显式失败，
				// 侧栏文案引导点击重试。
				next = statusFailed
			} else {
				next = statusConnecting
			}
		}
		a.muStatus.Lock()
		changed := a.sidecarState != next
		a.sidecarState = next
		a.muStatus.Unlock()
		if changed {
			a.invalidate()
		}
	}
}
