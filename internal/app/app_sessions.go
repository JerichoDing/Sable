package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"sable/internal/chat"
	"sable/internal/services/settings"
	"sable/internal/term"
	"sable/internal/theme"
	"sable/internal/workspace"
)

func (a *App) workspaceDialogOptions() mygo.OpenDialogOptions {
	return mygo.OpenDialogOptions{Parent: a.win, Title: "选择项目工作区", Directory: true, DefaultPath: a.projectRoot, ButtonLabel: "选择"}
}

// newChat 建一个 Chat（主会话由 Attach 连接，并排的注入共享连接）。
func (a *App) newChat() *chat.Chat {
	ch := chat.New(a.model)
	ch.OnActionError = a.showActionError
	ch.CanCopyMessageLink = func() bool { return a.messageLink.registrationErr == nil }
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
	ch.OnNavigationSearchIntent = func() { a.fileSearch.openGeneration++; a.frame.overlay = false }
	ch.OnToggleSplit, ch.OnFork = a.toggleSplit, a.forkToSplit
	ch.OnToggleSidebar = a.toggleSidebar
	ch.SidebarToggleLabel = a.chatSidebarToggleLabel
	ch.SetMessageStyle(a.messageStyle)
	ch.SetAvatarLook(a.avatarLook)
	ch.SetCharacterMotion(a.botMotion)
	ch.AvatarLookup = a.sessionAvatarLook
	ch.PurposeLookup = a.sessionPurpose
	ch.CharacterSettings = func(c *ui.Context) { a.sessionCharacterSettingsView(c, ch) }
	ch.WorkspaceRoot = func() string { return a.projectRoot }
	ch.OnProjectOpen = a.openProject
	ch.ProjectDisplayName = a.projectName
	ch.ProjectDirectories = func(root string) []string { return a.projects[root].AdditionalDirs }
	a.attachDraftProjectSelector(ch)
	ch.ReadModelLibrary = func() settings.ModelLibrary { return a.modelLibrary }
	ch.SaveModelLibrary = func(p settings.ModelLibrary) {
		if err := a.persistSettings(func(s *settings.Settings) { s.ModelLibrary = p }); err != nil {
			a.showActionError(err)
			return
		}
		a.modelLibrary = p
	}
	ch.OnNavigationSessionReveal = a.revealSidebarSessionStatus
	ch.OnSessionMoveReveal = func(from, group, sessionID, origin string, pinned bool) string {
		if a.chat != ch || a.frameLayout.rail {
			return ""
		}
		if strings.HasPrefix(origin, "project-page") {
			if a.nav != "project" || a.projectDetailRoot != from {
				return ""
			}
		} else if a.nav != "chat" && a.nav != "project" || a.settingsOpen {
			return ""
		}
		if pinned {
			a.sidebarReveal = "session:" + sessionID
			a.pinnedCollapsed = false
			return "pinned"
		}
		if len(a.projectRoots) == 0 {
			a.sidebarReveal = "session:" + sessionID
			a.sessionsCollapsed = false
			return "sidebar"
		}
		if group == "" {
			a.sidebarReveal = "session:" + sessionID
			a.sessionsCollapsed = false
			return "project-"
		}
		if !slices.Contains(a.projectRoots, group) {
			return ""
		}
		if a.projectCollapsed == nil {
			a.projectCollapsed = make(map[string]bool)
			for _, root := range a.projectRoots {
				a.projectCollapsed[root] = true
			}
		}
		a.projectCollapsed[group] = false
		a.sidebarReveal = "session:" + sessionID
		return "project-" + group
	}
	ch.OnSessionPinReveal = func(group, sessionID, origin string, pinned bool) string {
		if a.chat != ch || a.frameLayout.rail || a.settingsOpen {
			return ""
		}
		if strings.HasPrefix(origin, "project-page") {
			if a.nav != "project" || a.projectDetailRoot != group {
				return ""
			}
			if pinned {
				return "project-page-pinned"
			}
			return "project-page"
		}
		if a.nav != "chat" && a.nav != "project" {
			return ""
		}
		if !pinned && normalizeSidebarSessionStatus(a.sidebarSessionStatus) == "archived" {
			a.sidebarDisplayRefocus = true
			return ""
		}
		return ch.OnSessionMoveReveal(group, group, sessionID, origin, pinned)
	}
	ch.OnSessionArchiveReveal = func(group, sessionID, origin string, archived bool) string {
		if a.chat != ch || a.frameLayout.rail || a.settingsOpen {
			return ""
		}
		if strings.HasPrefix(origin, "project-page") {
			if a.nav == "project" && a.projectDetailRoot == group {
				a.projectPage.newFocus = true
			}
			return ""
		}
		if a.nav != "chat" && a.nav != "project" {
			return ""
		}
		filter := normalizeSidebarSessionStatus(a.sidebarSessionStatus)
		if archived && filter == "active" || !archived && filter == "archived" {
			a.sidebarDisplayRefocus = true
			return ""
		}
		if origin == "pinned" {
			return ch.OnSessionMoveReveal(group, group, sessionID, origin, false)
		}
		return origin
	}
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
		a.openSettingsTo("models")
		a.settingsModelOrigin = ch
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
		if ch.IsProjectConversation() {
			a.refreshProjectPreviewForRoot(projectRoot)
		}
		go func() {
			dir, err := a.workbench.Ensure(projectRoot, sessionID)
			if err != nil {
				return
			}
			a.onMain(func() {
				if ch.ProjectRoot() == projectRoot && ch.SessionID() == sessionID {
					ch.SetWorkbench(dir)
				}
			})
		}()
	}
	ch.OnSessionContentChanged = func() {
		if ch.IsProjectConversation() {
			a.refreshProjectPreviewForRoot(ch.ProjectRoot())
		}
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
	ch.SetVaultAccess(a.vaultAccessForSessions())
	ch.Queue = a.queueCoordinator()
	ch.LoadCollab = a.collabDelegationInfos
	ch.StopCollab = a.stopCollabDelegation
	ch.ReadCollabFull = a.readCollabFull
	ch.RenderSessionChildren = a.renderSidebarCollabChildren
	ch.PlanningContextFor = a.planningContextFor
	ch.PlanningMentionsFor = a.planningMentionsFor
	ch.SkillMentionsFor = a.skillMentionsFor
	ch.MCPMentionsFor = a.mcpMentionsFor
	ch.VaultContextFor = a.vaultContextFor
	ch.OnSkillActivationClick = a.openSkillBySlug
	return ch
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
	if strings.TrimSpace(root) == "" {
		return fmt.Errorf("请选择工作文件夹")
	}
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
		a.browserQuietPreviewOverlay(c, a.chat)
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
