package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"sable/internal/appenv"
	"sable/internal/chat"
	"sable/internal/computer"
	"sable/internal/pi"
	"sable/internal/protocol"
	"sable/internal/team"
	"sable/internal/term"
)

func (a *App) startSessionManager() {
	a.projectChats = make(map[string]*chat.Chat)
	a.sessionManager = chat.NewManager(a.win, a.newChat, a.onMain)
	a.sessionManager.SetSidebarPreview(a.sidebarSessionPreview)
	a.sessionManager.OnSelect = a.showManagedSession
	a.sessionManager.OnGroupSelect = a.openTeamGroupFromChat
	a.sessionManager.OnBotAutomationSelect = a.openBotAutomationsFromChat
	a.sessionManager.TeamRecordReturn = a.teamRecordReturnAction
	a.sessionManager.ProjectRoots = func() []string { return a.projectRoots }
	a.sessionManager.OnChanged = a.invalidate
	a.sessionManager.TeamConnection = func(c chat.Client) (*team.Store, *team.Host, error) {
		if a.teamRuntime == nil {
			return nil, nil, fmt.Errorf("团队运行服务未就绪")
		}
		return a.teamRuntime.ForRuntime(c)
	}
	a.sessionManager.OnTeamChanged = a.refreshTeamAfterRun
	a.sessionManager.OnProjectArchiveChanged = a.projectArchiveChanged
	a.sessionManager.OnProjectStateUncertain = a.refreshUncertainProjectSession
	a.sessionManager.OnConnected = func() { a.loadConnectedResources(); a.dispatchMessageLink() }
	a.sessionManager.OnRunFinished = a.runFinished
	a.sessionManager.OnDisconnected = func() {
		a.invalidateConnectionCapabilities()
		a.disconnectProjectSidebar()
		a.computerHost().Stop()
	}
	a.sessionManager.OnSessionDeleted = a.forgetDeletedSession
	// Store lifetime follows the application, while each observer/Host belongs
	// to exactly one sidecar connection. Opening it creates no team identities.
	if a.teamRuntime == nil {
		home, err := os.UserHomeDir()
		path := ""
		if err == nil {
			path = filepath.Join(appenv.DataRoot(home), "team.db")
		}
		a.teamRuntime = team.NewService(path)
	}
	a.sessionManager.AttachObserver = func(ctx context.Context, c chat.Client) (chat.EventObserver, error) {
		if !slices.Contains(c.HelloInfo().Capabilities, "scoped-run-receipts") || !slices.Contains(c.HelloInfo().Capabilities, "scoped-team-goals") || !slices.Contains(c.HelloInfo().Capabilities, "scoped-team-handoffs") {
			a.reportTeamError(fmt.Errorf("团队功能需要更新 sidecar：缺少群目标或持久运行结果能力"))
			return nil, nil // Existing single-chat operation remains available.
		}
		h, err := a.teamRuntime.Attach(ctx, c)
		if err != nil {
			a.reportTeamError(err)
			return nil, nil
		}
		if err := h.ReconcilePending(ctx); err != nil {
			a.reportTeamError(err)
			return h, nil // Persistence remains attached even if a receipt is corrupt.
		}
		a.onMain(func() { a.teamError = ""; a.invalidate() })
		return h, nil
	}
	a.sessionManager.OnObserverError = a.reportTeamError
	a.sessionManager.OnSessionEvent = func(e protocol.Event) {
		a.handleCollabSessionEvent(e)
		a.refreshProjectPreviewOnEvent(e)
	}
	host := a.browserHost()
	desktop := a.computerHost()
	a.sessionManager.ConfigureClient = func(ctx context.Context, c chat.Client) error {
		if native, ok := c.(interface {
			SetNativeHandler(context.Context, []string, pi.NativeHandler) error
		}); ok {
			_, planHost, _ := a.planningHost()
			_, vaultHost := a.vaultHost()
			_, collabHost := a.collabHost()
			capabilities := []string{"browser"}
			if planHost != nil {
				capabilities = append(capabilities, "planning")
			}
			if vaultHost != nil {
				capabilities = append(capabilities, "vault")
			}
			if collabHost != nil {
				capabilities = append(capabilities, "collab")
			}
			if a.automationNativeHost() != nil {
				capabilities = append(capabilities, "automation")
			}
			if slices.Contains(c.HelloInfo().Capabilities, "scoped-team-goals") {
				capabilities = append(capabilities, "team")
			}
			if computer.NativeSupported {
				capabilities = append(capabilities, "computer")
			}
			return native.SetNativeHandler(ctx, capabilities, func(ctx context.Context, scope pi.NativeScope, call protocol.NativeCall) (any, error) {
				switch call.Capability {
				case "planning":
					if planHost == nil {
						return nil, fmt.Errorf("planning native host unavailable")
					}
					return planHost.Handle(ctx, scope, call)
				case "vault":
					if vaultHost == nil {
						return nil, fmt.Errorf("vault native host unavailable")
					}
					return vaultHost.Handle(ctx, scope, call)
				case "collab":
					if collabHost == nil {
						return nil, fmt.Errorf("collab native host unavailable")
					}
					return collabHost.Handle(ctx, scope, call)
				case "automation":
					ah := a.automationNativeHost()
					if ah == nil {
						return nil, fmt.Errorf("automation native host unavailable")
					}
					return ah.Handle(ctx, scope, call)
				case "team":
					_, h, err := a.teamRuntime.ForRuntime(c)
					if err != nil {
						return nil, err
					}
					result, err := h.HandleTeamCall(ctx, scope.SessionID, call.RunID, call.Action, call.Args)
					a.onMain(a.refreshTeamAfterRun)
					return result, err
				case "computer":
					return desktop.Handle(ctx, scope, call)
				default:
					return host.Handle(ctx, scope, call)
				}
			})
		}
		return nil // Test/echo clients may not implement native execution.
	}
	a.sessionManager.OnResourceChanged = func(e protocol.Event) {
		switch e.Type {
		case protocol.EventMemoryChanged:
			if e.MemoryContext != nil {
				for _, ch := range a.sessionManager.All() {
					ch.TeamMemoryChanged(e)
				}
				return
			}
			a.projectMemoryChanged(e)
		case protocol.EventPlanningChanged:
			if a.nav == "planning" {
				a.requestPlanning(true)
			}
		case protocol.EventResourcesChanged:
			a.loadSkills()
			a.loadMCP()
		}
	}
	a.chat = a.sessionManager.Open(a.projectRoot, "", nil)
	if a.messageLink.registrationErr != nil {
		a.chat.SetStatusError(fmt.Errorf("消息链接注册失败：%w", a.messageLink.registrationErr))
	}
	a.chats[0], a.projectChats[a.projectRoot] = a.chat, a.chat
	a.sessionManager.Show(a.chat)
	if a.messageLink.pending != nil {
		a.messageLink.pending.origin = a.teamNavigationOrigin()
	}
	a.sessionManager.Connect()
}

func (a *App) reportTeamError(err error) {
	if err == nil {
		return
	}
	a.teamRuntime.Report(err)
	a.onMain(func() { a.teamError = err.Error(); a.invalidate() })
}

// Connection readiness, rather than a startup deadline, owns resource loading.
// A reconnect must not overwrite an unsaved memory-preferences draft.
func (a *App) loadConnectedResources() {
	a.projectSidebar = nil
	if _, h, err := a.teamRuntime.Snapshot(); err == nil && h != nil {
		h.StartDeliveries(func(err error) {
			a.onMain(func() {
				_, current, _ := a.teamRuntime.Snapshot()
				if current != h {
					return
				}
				if err != nil {
					a.teamUI.deliveryErr = "团队投递暂未完成，可刷新重试；已接受的任务不会重复执行。" + err.Error()
				} else {
					a.teamUI.deliveryErr = ""
				}
				a.refreshTeamAfterRun()
			})
		}, func(ctx context.Context, b team.Context, r team.Run, response *protocol.SessionResponse) error {
			done := make(chan error, 1)
			a.onMain(func() {
				if ctx.Err() != nil {
					done <- ctx.Err()
					return
				}
				_, current, _ := a.teamRuntime.Snapshot()
				if current != h {
					done <- fmt.Errorf("团队运行连接已变化")
					return
				}
				done <- a.sessionManager.TrackQueuedRun(b, r, response)
			})
			select {
			case err := <-done:
				return err
			case <-ctx.Done():
				return ctx.Err()
			}
		})
	}
	a.refreshTeamAfterRun()
	// Supersede an in-flight request belonging to the disconnected sidecar.
	a.invalidateConnectionCapabilities()
	a.refreshModels()
	a.loadSkills()
	a.loadMCP()
	if !a.memoryPrefs.busy && (!a.memoryPrefs.loaded || a.memoryPrefs.current == a.memoryPrefs.draft) {
		a.loadMemoryPreferences()
	}
}

func (a *App) forgetDeletedSession(id string) {
	a.computerHost().RevokeSession(context.Background(), id)
	for ch := range a.conversationDocks {
		if ch.SessionID() == id {
			a.closeConversationDock(ch)
		}
	}
	for root, ch := range a.projectChats {
		if ch.SessionID() == id {
			delete(a.projectChats, root)
		}
	}
	if ch := a.chats[1]; ch != nil && ch.SessionID() == id {
		a.split, a.chats[1] = false, nil
	}
	if a.chat != nil && a.chat.SessionID() == id {
		a.chat = a.sessionManager.Open(a.projectRoot, "", nil)
		a.chats[0], a.projectChats[a.projectRoot] = a.chat, a.chat
		a.discardStaleDelegation()
	}
}

// Only presentation resources follow the selected project. Conversation models
// and their common sidecar remain owned by sessionManager until application exit.
// Re-entering an already visible conversation should retain its split layout.
func (a *App) showExistingOrManagedSession(target *chat.Chat) {
	if target == nil {
		return
	}
	a.projectOpenEpoch++
	if target != a.chat && (!a.split || target != a.chats[1]) {
		a.showManagedSession(nil, target)
		return
	}
	a.teamUI.recordReturn = nil
	if a.nav == "team" {
		a.clearTeamRouteHistory()
	}
	a.nav = "chat"
	if a.sessionManager != nil {
		if a.split {
			a.sessionManager.Show(a.chat, a.chats[1])
		} else {
			a.sessionManager.Show(a.chat)
		}
	}
	a.invalidate()
}

func (a *App) showManagedSession(source, target *chat.Chat) {
	a.frame.overlay = false
	if target == nil {
		return
	}
	a.projectOpenEpoch++
	if a.nav == "project" {
		a.navigation.Push(a.currentRoute())
	}
	a.clearTrayUnread()
	root := target.ProjectRoot()
	if root != a.projectRoot {
		if err := a.ensureProjectRoot(root); err != nil {
			target.SetStatusError(err)
			return
		}
		for _, ch := range a.openChats() {
			ch.SetAgentOutput(nil)
		}
		if a.term != nil {
			a.term.Close()
		}
		a.term = term.NewPage(root)
		a.projectRoot = root
		a.resetWorkspacePages()
		a.invalidateProjectCapabilities()
		a.fileRoot, a.preview, a.previewPath = nil, nil, ""
		a.split, a.chats[1] = false, nil
	}
	a.teamUI.recordReturn = nil
	if source != nil && a.split && source == a.chats[1] {
		// A model is rendered once, so ListState/TextInput state never has two
		// simultaneous layout owners. Selecting the primary collapses the split.
		if target == a.chat {
			a.split, a.chats[1] = false, nil
		} else {
			a.chats[1] = target
		}
	} else {
		if target == a.chats[1] {
			a.split, a.chats[1] = false, nil
		}
		a.chat, a.chats[0] = target, target
	}
	// Two selections can run before the next frame; fence the old board now.
	a.discardStaleDelegation()
	if a.projectChats == nil {
		a.projectChats = make(map[string]*chat.Chat)
	}
	if !a.chat.IsTeam() {
		a.projectChats[root] = a.chat
	}
	if a.term != nil {
		for _, ch := range a.openChats() {
			if ch.ProjectRoot() == root {
				ch.SetAgentOutput(a.term.AgentOutput())
			}
		}
	}
	if a.nav == "team" {
		a.clearTeamRouteHistory()
	}
	a.nav = "chat"
	if a.split {
		a.sessionManager.Show(a.chat, a.chats[1])
	} else {
		a.sessionManager.Show(a.chat)
	}
	a.invalidate()
}

// rangeOpenChats lets frame rendering inspect hidden and visible sessions
// without copying the manager's entire collection on every frame.
func (a *App) rangeOpenChats(yield func(*chat.Chat) bool) {
	if a.sessionManager != nil {
		a.sessionManager.RangeViews(yield)
		return
	}
	for _, ch := range a.chats {
		if !yield(ch) {
			return
		}
	}
}

// Preferences and model catalog updates also reach hidden conversation models.
func (a *App) openChats() []*chat.Chat {
	if a.sessionManager != nil {
		return a.sessionManager.All()
	}
	return a.chats[:]
}
