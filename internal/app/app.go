package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"mygo-pilot/internal/browser"
	"mygo-pilot/internal/business"
	"mygo-pilot/internal/chat"
	"mygo-pilot/internal/components"
	"mygo-pilot/internal/computer"
	"mygo-pilot/internal/notification"
	"mygo-pilot/internal/planning"
	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/services/automation"
	"mygo-pilot/internal/services/settings"
	"mygo-pilot/internal/team"
	"mygo-pilot/internal/term"
	"mygo-pilot/internal/theme"
	"mygo-pilot/internal/whale"
	"mygo-pilot/internal/workspace"
)

// 空模型表示交给 sidecar/SDK 使用当前真实默认模型；不再内置
// pilot-anthropic/glm-5.3 等假模型。
const defaultModel = ""

// App 是应用的根状态。Sable 的架构（docs/执行计划.md）：
// Go 原生 UI + 业务层在本进程，Pi Agent 经 sidecar（sidecar/）以
// JSON-RPC 提供。Chat 页在 R-M0.4 接入；渠道/设置在 R-M1。
type App struct {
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

	// settingsOpen 是设置弹窗（盖在整个窗口上，见 ui_settings_dialog.go）；
	// settingsTab 记住上次的设置 tab。
	settingsOpen                 bool
	settingsWasOpen              bool
	settingsTab                  string
	settingsQuery                string
	settingsSearchBox            ui.Handle
	settingsUnderTop             bool
	settingsOrigins              business.RouteHistory[*settingsRouteOrigin]
	settingsScrolls              map[string]*ui.ScrollState
	settingsRefocus              string
	settingsRefocusReady         bool
	frame                        frameState
	frameLayout                  frameLayout
	workspaceMenu                bool
	accountOpen                  bool
	navScroll                    ui.ScrollState
	sidebarQuery                 string
	sidebarSearchBox             ui.Handle
	searchHistory                business.HistoryQueue
	searchSave                   business.MutationGuard
	agentPresets                 []settings.AgentPreset
	presetForm                   presetFormState
	secretForm                   secretFormState
	secretAnswers                map[string]*secretAnswerDraft
	navigation                   business.RouteHistory[appRoute]
	underTop                     bool
	pinnedCollapsed              bool
	botsCollapsed                bool
	groupsCollapsed              bool
	sessionsCollapsed            bool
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

	// automation（R-M3.3）：任务存储 + 调度器。
	autoStore    *automation.Store
	autoSched    *automation.Scheduler
	autoTasks    []automation.Task
	automationUI automationUIState

	computerMu       sync.Mutex
	desktop          *computer.Service
	computerUI       computerPageState
	computerHUD      *mygo.Window
	browserMu        sync.Mutex
	managedBrowser   *browser.Service
	browserCancel    context.CancelFunc
	browserOperation uint64
	// activeBrowserTab 是浏览器页激活 tab id（PP-08）。
	activeBrowserTab string
	// browserOverride 是测试注入的 BrowserAPI（nil=生产懒启动）。
	browserOverride BrowserAPI

	// sidecarState 是侧栏底部状态行的数据源。
	muStatus     sync.RWMutex
	sidecarState connState
	// sidecarPathOverride 是设置页编辑的 sidecar 路径（保存即注入 env）。
	sidecarPathOverride string
	// vaultPathOverride 是 Obsidian Vault 根目录（PP-13）。
	vaultPathOverride string
	// projectRoots 是用户维护的多工作区根目录（PP-16）。
	projectRoots        []string
	tray                *mygo.Tray
	trayStatus          trayStatusController
	trayCompletedUnread bool
	trayFailedUnread    bool
	brandPulseEpoch     uint64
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
	cwd, _ := os.Getwd()
	home, _ := os.UserHomeDir()
	if home != "" {
		settings.EnsureDataRoot(home)
	}
	lastRoot := ""
	a := &App{nav: "chat", workbench: workspace.New("")}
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
			a.displayPrefs = chat.DisplayPreferences{ShowThinking: s.ShowThinking, EnterInsertsNewline: s.EnterInsertsNewline, BubbleWidth: s.BubbleWidth, FlatWidth: s.FlatWidth, ContentFontSize: s.ContentFontSize, CodeFontSize: s.CodeFontSize, FontFamily: s.FontFamily, CodeFontFamily: s.CodeFontFamily}.Normalized()
			a.terminalFontSize, a.terminalFontFamily = s.TerminalFontSize, s.TerminalFontFamily
			a.appearance = s.Appearance
			a.colorTheme = theme.NormalizeColorTheme(s.ColorTheme)
			a.accent, _ = theme.NormalizeAccent(s.Accent)
			a.sessionCharacters = s.SessionCharacters
			a.avatarLook, _ = whale.NormalizeLook(whale.Look{Shape: s.AvatarShape, Color: s.AvatarColor})
			a.botMotion = whale.MotionPreference(s.BotMotion)
			a.frame.width, a.frame.rail = savedSidebarWidth(s.SidebarWidth, s.SidebarLayout), s.SidebarRail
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
	a.projectRoot = startupWorkspace(cwd, home, lastRoot, a.projectRoots)
	a.term = term.NewPage(a.projectRoot)
	workspaceErr := a.ensureProjectRoot(a.projectRoot)
	a.chat = a.newChat()
	a.chat.OnToggleSplit = a.toggleSplit
	a.chat.OnFork = a.forkToSplit
	// 提醒调度器（PP-03）：30s 轮询；provider 经 chat.PI() 取当前连接。
	a.planScheduler = planning.NewScheduler(func() planning.API {
		if c := a.piClient(); c != nil {
			return c.(planning.API)
		}
		return nil
	}, newOSNotifier(), 0)
	mygo.App.WhenReady(func() {
		a.planScheduler.Start()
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
		if workspaceErr != nil {
			a.chat.SetStatusError(workspaceErr)
		}
		a.startAutomation()
		a.setupShell()
		go a.watchSidecar()
	})
	defer a.planScheduler.Stop()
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
	// 原生控件与自绘 kit 使用同一套 mygo-music 语义。
	t.Background, t.Surface, t.Text, t.TextMuted, t.Border = p.Bg, p.Card, p.Text, p.Muted, p.Hairline
	t.SurfaceHover, t.SurfacePressed = p.Hover.Over(p.Card), p.Press.Over(p.Card)
	t.Danger, t.Warning, t.Success = p.Danger, p.Warning, p.Success
	t.Font = a.displayPrefs.FontFamily
	if a.term != nil {
		a.term.SetFont(a.terminalFontFamily, theme.NormalizeUserFont(a.terminalFontSize, theme.TerminalFontDefault))
	}
	c.SetTheme(&t)
	a.appShortcuts(c)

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
	if a.sessionManager != nil {
		if a.nav != "chat" || a.settingsOpen {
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
		// side 必须在 Row 的 Children 回调内创建：在回调外创建会挂到
		// 根节点（根是纵向 Box），导致侧栏被堆在主区上方（R-M0 实测
		/// 会话页整体被挤到窗口下半部）。
		side := ui.Column(c).Width(a.frameLayout.sidebar).Shrink(0).FillHeight().Label("workspace-sidebar")
		if !c.Vibrancy() {
			// 无系统材质平台（Windows/Linux）落回侧栏底色。
			side.Background(p.Sidebar)
		}
		side.Children(func() { a.sidebar(c) })
		if !a.frameLayout.rail {
			a.sidebarResize(c)
		}
		// 主区：左边框 hairline（cloudmusic 同款，替代独立分隔线）。
		ui.Box(c.Key("main")).Grow(1).Basis(0).MinWidth(0).Fill().Background(p.Bg).
			BorderWidth(0, 0, 0, 1).BorderColor(p.Hairline).Children(func() {
			switch a.nav {
			case "terminal":
				a.term.View(c)
			case "computer":
				a.computerView(c)
			case "browser":
				a.browserView(c)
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
			case "channels":
				a.channelsView(c)
			default:
				a.chatView(c)
			}
			a.pageTop(c)
		})
	})
	// 设置弹窗盖在主界面之上（pilot 的全窗口覆盖层同构）。
	a.settingsDialog(c)
	a.providerDeleteDialog(c)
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
	chat.PlanningPort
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

func (a *App) appShortcuts(c *ui.Context) {
	c.OnShortcut(0, ui.KeyBack, a.back)
	c.OnShortcut(0, ui.KeyForward, a.goForward)
	c.OnShortcut(ui.Cmd, ui.KeyBracketLeft, a.back)
	c.OnShortcut(ui.Cmd, ui.KeyBracketRight, a.goForward)
	c.OnShortcut(ui.Cmd, ui.KeyComma, func() {
		if a.settingsOpen {
			a.settingsOpen = false
		} else {
			a.openSettingsTo("")
		}
	})
	c.OnShortcut(ui.Cmd, ui.KeyF, func() {
		if a.settingsOpen {
			a.settingsSearchBox.Focus(c)
			return
		}
		if !a.frameLayout.rail {
			a.sidebarSearchBox.Focus(c)
		} else if a.chat != nil {
			a.chat.OpenNavigationSearch("")
		}
	})
	// Proma-inspired keyboard-first power shortcuts: new session, sidebar toggle,
	// and independent reading/code/terminal font scaling (UI chrome stays crisp).
	c.OnShortcut(ui.Cmd, ui.KeyN, func() {
		if a.settingsOpen {
			return
		}
		a.newSessionFromShortcut()
	})
	c.OnShortcut(ui.Cmd, ui.KeyB, func() {
		if a.settingsOpen {
			return
		}
		a.toggleSidebar()
	})
	c.OnShortcut(ui.Cmd, ui.KeyEqual, func() { a.adjustReadingFontScale(1) })
	c.OnShortcut(ui.Cmd, ui.KeyMinus, func() { a.adjustReadingFontScale(-1) })
	c.OnShortcut(ui.Cmd, ui.Key0, a.resetReadingFontScale)
}

func (a *App) newSessionFromShortcut() {
	if a.chat == nil {
		return
	}
	a.settingsOpen = false
	a.chat.NewSession()
	a.navigate("chat")
	a.chat.FocusComposer()
	a.invalidate()
}

func (a *App) adjustReadingFontScale(delta int) {
	p := a.displayPrefs.Normalized()
	nextBody := theme.NormalizeUserFont(min(max(p.ContentFontSize+delta, theme.UserFontMin), theme.UserFontMax), theme.ContentFontDefault)
	nextCode := theme.NormalizeUserFont(min(max(p.CodeFontSize+delta, theme.UserFontMin), theme.UserFontMax), theme.CodeFontDefault)
	curTerm := theme.NormalizeUserFont(a.terminalFontSize, theme.TerminalFontDefault)
	nextTerm := theme.NormalizeUserFont(min(max(curTerm+delta, theme.UserFontMin), theme.UserFontMax), theme.TerminalFontDefault)
	if nextBody == p.ContentFontSize && nextCode == p.CodeFontSize && nextTerm == curTerm {
		return
	}
	p.ContentFontSize, p.CodeFontSize = nextBody, nextCode
	a.setDisplayPreferences(p)
	a.setTerminalFont(a.terminalFontFamily, nextTerm)
}

func (a *App) resetReadingFontScale() {
	p := a.displayPrefs.Normalized()
	curTerm := theme.NormalizeUserFont(a.terminalFontSize, theme.TerminalFontDefault)
	if p.ContentFontSize == theme.ContentFontDefault && p.CodeFontSize == theme.CodeFontDefault && curTerm == theme.TerminalFontDefault {
		return
	}
	p.ContentFontSize = theme.ContentFontDefault
	p.CodeFontSize = theme.CodeFontDefault
	a.setDisplayPreferences(p)
	a.setTerminalFont(a.terminalFontFamily, theme.TerminalFontDefault)
}

func (a *App) workspaceDialogOptions() mygo.OpenDialogOptions {
	return mygo.OpenDialogOptions{Parent: a.win, Title: "选择项目工作区", Directory: true, DefaultPath: a.projectRoot, ButtonLabel: "选择"}
}

// newChat 建一个 Chat（主会话由 Attach 连接，并排的注入共享连接）。
func (a *App) newChat() *chat.Chat {
	ch := chat.New(a.model)
	ch.Sound = a.clickAudioService()
	ch.SecretPrompts = func(c *ui.Context) { a.chatSecretPrompts(c, ch) }
	ch.MentionMembers = func() []string {
		var names []string
		for _, b := range a.teamUI.bots {
			if !b.Hidden && !b.Private {
				names = append(names, b.Name)
			}
		}
		return names
	}
	ch.NavigationSearchItems = func(query string) []chat.NavigationSearchItem { return a.navigationSearchItems(ch, query) }
	ch.OnToggleSplit, ch.OnFork = a.toggleSplit, a.forkToSplit
	ch.OnToggleSidebar = a.toggleSidebar
	ch.SidebarCollapsed = func() bool { return a.frameLayout.rail }
	ch.SetMessageStyle(a.messageStyle)
	ch.SetAvatarLook(a.avatarLook)
	ch.SetCharacterMotion(a.botMotion)
	ch.AvatarLookup = a.sessionAvatarLook
	ch.PurposeLookup = a.sessionPurpose
	ch.CharacterSettings = func(c *ui.Context) { a.sessionCharacterSettingsView(c, ch) }
	ch.WorkspaceRoot = func() string { return a.projectRoot }
	ch.ExtraArchivedItems = a.archivedTeamItems
	ch.SetDetailWidth(a.detailWidth)
	ch.OnDetailWidthChanged = func(width float32) {
		if err := a.persistSettings(func(s *settings.Settings) { s.DetailPanelWidth = width }); err != nil {
			ch.SetStatusError(err)
			return
		}
		a.detailWidth = width
		for _, other := range a.openChats() {
			if other != nil {
				other.SetDetailWidth(width)
			}
		}
	}
	ch.SetDisplayPreferences(a.displayPrefs)
	// 新建/并排会话也要拿到缓存；启动尚未加载时不清空持久化默认模型。
	if a.channelModels != nil {
		ch.SetModels(a.channelModels)
	}
	ch.OnOpenWorkspacePanel = func(kind string) { a.openConversationDock(ch, kind) }
	a.attachWorkingFolder(ch)
	ch.OnOpenCallLogs = func() { a.openSessionTransportLogs(ch) }
	ch.OnOpenChannels = func() {
		a.nav = "channels"
		a.settingsOpen = false
		a.invalidate()
	}
	ch.OnRetryModels = a.refreshModels
	if a.channelLoading || a.channelModelsError != "" {
		ch.SetModelsStatus(a.channelLoading, a.channelModelsError)
	}
	if a.term != nil {
		ch.SetAgentOutput(a.term.AgentOutput())
	}
	ch.OnCompaction = func(cp chat.CompactionCheckpoint) {
		go func() {
			_, err := a.workbench.WriteCheckpoint(cp.ProjectRoot, cp.SessionID, workspace.Checkpoint{
				SessionID: cp.SessionID, Reason: cp.Reason, CreatedAt: cp.CreatedAt,
				Summary: cp.Summary, FirstKeptEntryID: cp.FirstKeptEntryID,
				TokensBefore: cp.TokensBefore, EstimatedTokensAfter: cp.EstimatedTokensAfter,
				Details: cp.Details,
			})
			if err != nil {
				ch.SetCompactionNotice("压缩完成，但 checkpoint 写入失败：" + err.Error())
			}
		}()
	}
	// 工作台（PP-04）：会话创建成功后 Ensure 目录并回填头部入口。
	// 委派看板刷新回调（PP-06）：事件流驱动重绘。
	ch.SetOnDelegations(func() {
		a.onMain(func() { a.invalidate() })
	})
	ch.OnSessionStarted = func(projectRoot, sessionID string) {
		go func() {
			dir, err := a.workbench.Ensure(projectRoot, sessionID)
			if err != nil {
				return
			}
			ch.SetWorkbench(dir)
		}()
	}
	ch.TrustedProject = func(root string) bool {
		if a.settingsStore == nil {
			return false
		}
		prefs, err := a.settingsStore.Load()
		if err != nil {
			return false
		}
		canonical, err := filepath.EvalSymlinks(root)
		return err == nil && slices.Contains(prefs.TrustedProjects, canonical)
	}
	ch.SetAttachedDirs(a.attachedDirsForSessions())
	ch.SetVaultRoot(a.vaultRootForSessions())
	return ch
}

// toggleSidebar is the sole explicit sidebar control. A narrow layout may
// still keep the rail until there is enough room, but the saved preference is
// updated immediately.
func (a *App) toggleSidebar() {
	if a.frameLayout.rail {
		a.frame.rail = false
		a.frame.sidebarPriority = true
	} else {
		a.frame.rail = true
		a.frame.sidebarPriority = false
	}
	a.saveFramePreference()
	a.invalidate()
}

// attachedDirsForSessions 读设置的附加目录（会话授权用）。
func (a *App) attachedDirsForSessions() []string {
	if a.settingsStore == nil {
		return nil
	}
	s, err := a.settingsStore.Load()
	if err != nil {
		return nil
	}
	return s.AttachedDirs
}

func (a *App) vaultRootForSessions() string {
	return a.vaultPathOverride
}

func (a *App) ensureProjectRoot(root string) error {
	var err error
	root, err = filepath.Abs(root)
	if err != nil {
		return err
	}
	roots := append([]string(nil), a.projectRoots...)
	found := false
	for _, p := range roots {
		if p == root {
			found = true
			break
		}
	}
	if !found {
		roots = append(roots, root)
	}
	if err := a.persistSettings(func(s *settings.Settings) {
		s.ProjectRoots = roots
		s.ActiveProjectRoot = root
	}); err != nil {
		return err
	}
	a.projectRoots = roots
	return nil
}

// switchWorkspace 切换当前项目并重建项目绑定的 Chat/终端；旧会话
// sidecar 连接关闭，避免跨项目事件串线。
func (a *App) switchWorkspace(root string) error {
	root = expandHome(strings.TrimSpace(root))
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("工作区不是目录：%s", root)
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return err
	}
	if err := a.ensureProjectRoot(root); err != nil {
		return err
	}
	if root == a.projectRoot {
		return nil
	}
	if a.sessionManager != nil {
		target := a.projectChats[root]
		if !a.sessionManager.Contains(target) {
			target = a.sessionManager.Open(root, "", nil)
		}
		a.showManagedSession(nil, target)
		return nil
	}
	a.closeConversationDocks()
	// The split chat shares the old project's client. Close it before closing
	// the owner so no stale pane survives a workspace switch.
	if a.chats[1] != nil {
		a.chats[1].Close()
	}
	a.chats, a.split = [2]*chat.Chat{}, false
	if a.chat != nil {
		a.chat.Close()
	}
	if a.term != nil {
		a.term.Close()
	}
	a.projectRoot = root
	a.invalidateProjectCapabilities()
	a.resetWorkspacePages() // Invalidate requests even when pages aren't rendered between A→B→A.
	a.term = term.NewPage(root)
	a.fileRoot, a.preview, a.previewPath = nil, nil, ""
	a.chat = a.newChat()
	a.chat.OnToggleSplit = a.toggleSplit
	a.chat.OnFork = a.forkToSplit
	a.nav = "chat"
	if a.win != nil {
		a.chat.Attach(a.win, root)
	}
	a.invalidate()
	return nil
}

// chatView 画 Chat 页（split 时左右分栏）。
func (a *App) chatView(c *ui.Context) {
	if d := a.currentDock(); d != nil {
		// Below the inline budget, use the content area and retain a visible
		// collapse action; never squeeze the composer below its minimum.
		if d.full {
			a.conversationDockView(c, d)
			return
		}
		if !a.frameLayout.inlinePanel {
			a.dockOwner.ViewInShell(c.Key("dock-chat"), false)
			w, h := c.Size()
			ui.DialogBase(c.Key("workspace-drawer"), &d.open, func(backdrop, panel ui.Element) {
				backdrop.Background(a.pal.CardShade)
				panel.Width(min(workspaceWidthPreference(d.width), w-2*theme.Space6)).Height(h-2*theme.Space6).
					Radius(theme.RadiusCard).Background(a.pal.Bg).Border(theme.BorderHairline, a.pal.Hairline)
				a.conversationDockView(c, d)
			})
			if !d.open {
				a.hideConversationDock(d)
			}
			return
		}
		pane := a.frameLayout.panelWidth
		ui.Row(c).Fill().Children(func() {
			ui.Box(c).Grow(1).Basis(0).MinWidth(0).FillHeight().Children(func() { a.dockOwner.ViewInShell(c.Key("dock-chat"), false) })
			ui.Box(c).Width(max(theme.WorkspacePanelMinWidth, pane)).Shrink(0).FillHeight().Children(func() { a.conversationDockView(c, d) })
		})
		return
	}
	if !a.split || a.chats[1] == nil {
		a.chat.ViewInShell(c, a.frameLayout.inlinePanel)
		return
	}
	ui.Row(c).Fill().Children(func() {
		ui.Box(c).Grow(1).Width(0).MinWidth(0).FillHeight().Children(func() { a.chat.ViewCompact(c.Key("primary-chat")) })
		ui.Box(c).Width(1).FillHeight().Background(a.pal.Hairline)
		ui.Box(c).Grow(1).Width(0).MinWidth(0).FillHeight().Children(func() { a.chats[1].ViewCompact(c.Key("secondary-chat")) })
	})
}

// toggleSplit 开关并排会话（R-M2.6）：并排 Chat 注入共享连接。
func (a *App) toggleSplit() {
	if a.split {
		// 收起：释放第二栏（共享连接不关）。
		if a.chats[1] != nil {
			a.closeConversationDock(a.chats[1])
			a.chats[1].Close()
			a.chats[1] = nil
		}
		a.split = false
		if a.sessionManager != nil {
			a.sessionManager.Show(a.chat)
		}
		a.invalidate()
		return
	}
	if a.sessionManager != nil {
		a.chats[1] = a.sessionManager.Open(a.projectRoot, "", a.chat)
		a.split = true
		a.sessionManager.Show(a.chat, a.chats[1])
		a.invalidate()
		return
	}
	second := a.newChat()
	if pi := a.sharedClient(); pi != nil {
		second.SetOwner(false)
		second.AttachClient(a.win, a.projectRoot, pi)
		a.chats[1] = second
		a.split = true
	}
	a.invalidate()
}

// forkToSplit 分叉当前主会话到并排栏（R-M2.7）：开并排 + 上下文注入。
func (a *App) forkToSplit() {
	if a.sessionManager != nil {
		a.chats[1] = a.sessionManager.Open(a.projectRoot, "", a.chat)
		a.split = true
		a.chats[1].ForkFrom(a.chat)
		a.sessionManager.Show(a.chat, a.chats[1])
		a.invalidate()
		return
	}
	if a.split && a.chats[1] != nil {
		// 已开并排：直接在第二栏分叉（重建会话注入）。
		a.chats[1].NewSession()
		a.chats[1].ForkFrom(a.chat)
		return
	}
	a.toggleSplit()
	if a.chats[1] != nil {
		a.chats[1].ForkFrom(a.chat)
	}
}

// sharedClient 借主 Chat 的连接注入并排 Chat（标记非 owner）。
func (a *App) sharedClient() chat.Client {
	if a.sessionManager != nil {
		return a.sessionManager.Client()
	}
	if a.chat == nil {
		return nil
	}
	return a.chat.SharedClient()
}

// startAutomation 装配定时任务：存储 + 调度器（Runner=主 Chat 新会话）。
func (a *App) startAutomation() {
	store, err := automation.Default()
	if err != nil {
		return
	}
	a.autoStore = store
	a.autoSched = automation.NewContextScheduler(store, a.runAutomationContext)
	a.autoSched.OnChanged = func() {
		a.reloadAutoTasks()
		a.onMain(func() {
			if autoHistoryOpen != "" {
				a.loadAutoHistory(autoHistoryOpen)
			}
		})
	}
	if a.sessionManager != nil {
		a.sessionManager.OnAutomationTakenOver = func(id string) {
			if err := store.ReleaseSession(id); err != nil {
				autoErr = err.Error()
			}
			a.reloadAutoTasks()
		}
	}

	a.reloadAutoTasks()
	// 运行历史（PP-05）：与 automations.json 同级 runs/ 目录。
	a.autoSched.SetHistory(automation.NewHistory(filepath.Join(a.autoStore.Path(), "..", "runs")))
	a.autoSched.Start()
}

// reloadAutoTasks 刷新任务列表缓存（主线程）。
func (a *App) runAutomationTask(t automation.Task) error {
	if a.sessionManager != nil {
		if a.sessionManager.Client() == nil {
			return fmt.Errorf("sidecar 未连接")
		}
		a.onMain(func() {
			root := t.ProjectRoot
			if root == "" {
				root = a.projectRoot
			}
			a.sessionManager.Open(root, "", nil).SendPrompt(t.Prompt)
		})
		return nil
	}
	root := t.ProjectRoot
	if root == "" || root == a.projectRoot {
		return a.chat.RunPrompt(t.Prompt)
	}
	client := a.sharedClient()
	if client == nil {
		return fmt.Errorf("sidecar 未连接")
	}
	temp := a.newChat()
	temp.SetOwner(false)
	temp.AttachClient(a.win, root, client)
	defer temp.Close()
	return temp.RunPrompt(t.Prompt)
}

func (a *App) reloadAutoTasks() {
	if a.autoStore == nil {
		return
	}
	list, err := a.autoStore.Load()
	if err != nil {
		a.onMain(func() { autoErr = "读取自动化任务失败：" + err.Error(); a.invalidate() })
		return
	}
	a.onMain(func() {
		a.autoTasks = list
		a.invalidate()
	})
}

// watchSidecar 轮询 sidecar 连接状态驱动侧栏状态行（仅在变化时重绘）。
func (a *App) watchSidecar() {
	for {
		time.Sleep(2 * time.Second)
		next := statusOffline
		if a.chat != nil {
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
