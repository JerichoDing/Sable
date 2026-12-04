package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"sable/internal/appenv"
	"sable/internal/chat"
	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/protocol"
	"sable/internal/team"
	"sable/internal/theme"
	"sable/internal/whale"
)

const protectedProjectMessage = "此目录包含 Sable 数据，请添加其他项目文件夹。"

func projectReadError(root string, err error) string {
	var pathErr *os.PathError
	if errors.As(err, &pathErr) && errors.Is(err, os.ErrNotExist) && filepath.Clean(pathErr.Path) == filepath.Clean(root) {
		return "找不到项目文件夹，请确认目录位置。"
	}
	if errors.Is(err, team.ErrForbidden) {
		home, homeErr := os.UserHomeDir()
		project, projectErr := filepath.EvalSymlinks(root)
		canonicalHome, canonicalErr := filepath.EvalSymlinks(home)
		if homeErr == nil && projectErr == nil && canonicalErr == nil {
			for _, name := range appenv.DataDirNames() {
				data := filepath.Join(canonicalHome, name)
				inside := func(parent, child string) bool {
					rel, relErr := filepath.Rel(parent, child)
					return relErr == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
				}
				if inside(project, data) || inside(data, project) {
					return protectedProjectMessage
				}
			}
		}
	}
	return teamMessage(err)
}

type projectPageState struct {
	root, teamID, actor, err                     string
	loading, loaded, saving, picker, focus       bool
	newOpen, newFocus, newMenuFocus, pickerFocus bool
	retryFocus, retryFocusReady                  bool
	epoch                                        uint64
	bots                                         []team.Bot
	contexts                                     []team.Context
	draft                                        map[string]bool
}

type projectSidebarState struct {
	teamID, actor                  string
	loaded, loading, previewLoaded bool
	previewRevision                uint64
	err, statusErr                 string
	contexts                       []team.Context
	archived                       map[string]bool
	pinned                         map[string]bool
	names                          map[string]string
	groups                         map[string]string
	previews                       map[string]string
	known                          map[string]bool
}

type projectArchiveState struct {
	id, origin, teamID, actor, err, draft             string
	open, confirm, rename, move, busy, refocus, focus bool
	epoch                                             uint64
}

func (a *App) ensureProjectSidebar(root string) *projectSidebarState {
	if a.teamRuntime == nil || a.teamUI.teamID == "" || a.teamUI.actor == "" {
		return nil
	}
	if a.projectSidebar == nil {
		a.projectSidebar = make(map[string]*projectSidebarState)
	}
	state := a.projectSidebar[root]
	if state != nil && state.teamID == a.teamUI.teamID && state.actor == a.teamUI.actor {
		if a.nav == "project" && state.loaded && state.err == "" && !state.loading && !state.previewLoaded {
			a.refreshProjectSidebar(root)
			return a.projectSidebar[root]
		}
		return state
	}
	state = &projectSidebarState{teamID: a.teamUI.teamID, actor: a.teamUI.actor, loading: true}
	a.projectSidebar[root] = state
	a.loadProjectSidebar(root, state)
	return state
}

func (a *App) retryProjectSidebar(root string, state *projectSidebarState) {
	if state.loading || a.projectSidebar[root] != state {
		return
	}
	state.loading, state.err, state.statusErr = true, "", ""
	a.loadProjectSidebar(root, state)
}

func (a *App) refreshProjectSidebar(root string) {
	state := a.projectSidebar[root]
	if state == nil || state.teamID != a.teamUI.teamID || state.actor != a.teamUI.actor {
		return
	}
	next := *state
	next.loading = true
	a.projectSidebar[root] = &next
	a.loadProjectSidebar(root, &next)
}

func (a *App) refreshUncertainProjectSession(binding team.Context, actor string) {
	for root, state := range a.projectSidebar {
		if state.teamID != binding.Team || state.actor != actor {
			continue
		}
		real, err := filepath.EvalSymlinks(root)
		if root == binding.ProjectRoot || err == nil && real == binding.ProjectRoot {
			next := *state
			next.known = make(map[string]bool, len(state.known))
			for id, known := range state.known {
				if id != binding.ID {
					next.known[id] = known
				}
			}
			a.projectSidebar[root] = &next
			a.refreshProjectSidebar(root)
		}
	}
}

func (a *App) refreshProjectPreviewForRoot(root string) {
	if !a.sidebarSessionPreview && a.nav != "project" {
		if state := a.projectSidebar[root]; state != nil {
			state.previewLoaded = false
			state.previewRevision++
		}
		return
	}
	state := a.projectSidebar[root]
	if state == nil || state.teamID != a.teamUI.teamID || state.actor != a.teamUI.actor {
		a.ensureProjectSidebar(root)
		return
	}
	a.refreshProjectSidebar(root)
}

func (a *App) refreshProjectPreviewOnEvent(e protocol.Event) {
	if e.Type != protocol.EventSessionEnd && (e.Type != protocol.EventMessageEnd || e.Role != "user" && e.Role != "assistant") {
		return
	}
	for root, state := range a.projectSidebar {
		for _, binding := range state.contexts {
			if binding.SessionID == e.SessionID {
				a.refreshProjectPreviewForRoot(root)
				break
			}
		}
	}
}

func (a *App) projectContextTitle(binding team.Context, state *projectSidebarState) string {
	title := binding.ProjectTitle
	for ch := range a.rangeOpenChats {
		if ch != nil && ch.MatchesProjectContext(binding.Team, state.actor, binding.ID) {
			title = ch.CurrentTitle()
			break
		}
	}
	if state.names[binding.ID] != "" {
		title = state.names[binding.ID]
	}
	if title == "" {
		return "新会话"
	}
	return title
}

func (a *App) loadProjectSidebar(root string, state *projectSidebarState) {
	service := a.teamRuntime
	if service == nil {
		state.loading, state.err = false, "团队服务尚未就绪"
		return
	}
	includePreview := a.sidebarSessionPreview || a.nav == "project"
	previewRevision := state.previewRevision
	var client chat.Client
	if a.sessionManager != nil {
		client = a.sessionManager.Client()
	}
	a.projectJob(func() {
		ctx := context.Background()
		store, err := service.Repository(ctx)
		var contexts []team.Context
		if err == nil {
			contexts, err = store.ProjectContexts(ctx, state.teamID, state.actor, root)
		}
		archived, pinned, known := make(map[string]bool), make(map[string]bool), make(map[string]bool)
		names := make(map[string]string)
		groups := make(map[string]string)
		previews := make(map[string]string)
		statusUnavailable := false
		if err == nil && client != nil {
			if _, host, hostErr := service.ForRuntime(client); hostErr == nil {
				for _, binding := range contexts {
					if value, statusErr := host.GetSessionState(ctx, binding.Team, state.actor, binding.ID); statusErr == nil {
						archived[binding.ID], pinned[binding.ID], known[binding.ID] = value.Archived, value.Pinned, true
						names[binding.ID] = value.Name
						if value.GroupRoot != nil {
							groups[binding.ID] = *value.GroupRoot
						}
					} else {
						statusUnavailable = true
					}
					if includePreview {
						preview, previewErr := host.ProjectSessionPreview(ctx, binding.Team, state.actor, binding.ID)
						if previewErr != nil {
							preview = "预览暂不可用"
						}
						previews[binding.ID] = preview
					}
				}
			} else if len(contexts) > 0 {
				statusUnavailable = true
			}
		} else if err == nil && len(contexts) > 0 {
			statusUnavailable = true
		}
		if includePreview {
			for _, binding := range contexts {
				if _, ok := previews[binding.ID]; !ok {
					previews[binding.ID] = "预览暂不可用"
				}
			}
		}
		a.onMain(func() {
			if a.projectSidebar[root] != state {
				return
			}
			if a.teamRuntime != service {
				delete(a.projectSidebar, root)
				a.invalidate()
				return
			}
			state.loading = false
			if err == nil {
				for _, binding := range contexts {
					if !known[binding.ID] {
						if group, ok := state.groups[binding.ID]; ok {
							groups[binding.ID] = group
						}
						if name, ok := state.names[binding.ID]; ok {
							names[binding.ID] = name
						}
					}
				}
				state.loaded, state.err = true, ""
				state.contexts, state.archived, state.pinned, state.names, state.groups, state.known = contexts, archived, pinned, names, groups, known
				if includePreview && state.previewRevision == previewRevision {
					state.previews = previews
					state.previewLoaded = true
				}
				for ch := range a.rangeOpenChats {
					if ch == nil || !ch.IsProjectConversation() {
						continue
					}
					id := ch.TeamContextID()
					if known[id] && ch.MatchesProjectContext(state.teamID, state.actor, id) {
						ch.SetProjectArchived(archived[id])
						ch.SetProjectSessionName(names[id])
						if group, ok := groups[id]; ok {
							ch.SetProjectSessionGroup(&group)
						} else {
							ch.SetProjectSessionGroup(nil)
						}
					}
				}
				if statusUnavailable {
					state.statusErr = "归档状态暂不可用"
				} else {
					state.statusErr = ""
				}
			} else {
				state.err = projectReadError(root, err)
			}
			a.invalidate()
		})
	})
}

func (a *App) invalidateProjectSidebar(root string) {
	if a.projectSidebar != nil {
		delete(a.projectSidebar, root)
	}
}

// A disconnected transport cannot attest archive state. Replace each state so
// replies from its old in-flight reads cannot restore stale status, while the
// locally loaded context list stays visible.
func (a *App) disconnectProjectSidebar() {
	for root, previous := range a.projectSidebar {
		next := *previous
		next.loading = false
		next.known = make(map[string]bool)
		if len(next.contexts) > 0 {
			next.statusErr = "归档状态暂不可用"
		}
		a.projectSidebar[root] = &next
		if !next.loaded && next.err == "" {
			a.retryProjectSidebar(root, &next)
		}
	}
}

func (a *App) projectJob(job func()) {
	if a.teamUI.work != nil {
		a.teamUI.work(job)
	} else {
		go job()
	}
}

func (a *App) projectTeamReady() bool {
	return a.teamRuntime != nil && a.teamUI.loaded && a.teamUI.teamID != "" && a.teamUI.actor != "" && !a.teamUI.busy
}

func (a *App) ensureProjectPage(root string) {
	p, u := &a.projectPage, &a.teamUI
	if a.teamRuntime == nil || !u.loaded || u.teamID == "" || u.actor == "" {
		if p.root != "" || p.loaded || p.loading || p.saving {
			*p = projectPageState{epoch: p.epoch + 1}
		}
		return
	}
	if p.root == root && p.teamID == u.teamID && p.actor == u.actor && (p.loading || p.loaded || p.err != "") {
		return
	}
	p.epoch++
	*p = projectPageState{root: root, teamID: u.teamID, actor: u.actor, loading: true, epoch: p.epoch}
	epoch, teamID, actor, service := p.epoch, p.teamID, p.actor, a.teamRuntime
	a.projectJob(func() {
		ctx := context.Background()
		store, err := service.Repository(ctx)
		var bots []team.Bot
		var contexts []team.Context
		if err == nil {
			bots, err = store.ProjectBots(ctx, teamID, actor, root)
		}
		if err == nil {
			contexts, err = store.ProjectContexts(ctx, teamID, actor, root)
		}
		a.onMain(func() {
			if a.projectPage.epoch != epoch || a.teamUI.teamID != teamID || a.teamUI.actor != actor {
				return
			}
			if a.teamRuntime != service {
				*p = projectPageState{epoch: p.epoch + 1}
				a.invalidate()
				return
			}
			p.loading, p.loaded = false, err == nil
			if err != nil {
				p.err = projectReadError(root, err)
			} else {
				p.bots, p.contexts, p.err = bots, contexts, ""
				a.invalidateProjectSidebar(root)
			}
			a.invalidate()
		})
	})
}

func (a *App) saveProjectBots() {
	p := &a.projectPage
	if p.saving || !p.loaded || !a.projectTeamReady() || p.teamID != a.teamUI.teamID || p.actor != a.teamUI.actor {
		return
	}
	var ids []string
	for id, selected := range p.draft {
		if selected {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	before := make([]string, 0, len(p.bots))
	for _, bot := range p.bots {
		before = append(before, bot.ID)
	}
	root, teamID, actor, epoch, service := p.root, p.teamID, p.actor, p.epoch, a.teamRuntime
	p.saving, p.err = true, ""
	a.projectJob(func() {
		ctx := context.Background()
		store, err := service.Repository(ctx)
		var bots []team.Bot
		committed := false
		if err == nil {
			err = store.SetProjectBots(ctx, teamID, actor, root, before, ids)
		}
		if err == nil {
			committed = true
			bots, err = store.ProjectBots(ctx, teamID, actor, root)
		}
		a.onMain(func() {
			if a.projectPage.epoch != epoch || a.teamUI.teamID != teamID || a.teamUI.actor != actor || a.teamRuntime != service {
				if a.projectPage.epoch == epoch && a.teamRuntime != service {
					*p = projectPageState{epoch: p.epoch + 1}
				}
				if committed && a.teamRuntime == service && a.projectPage.root == root && a.projectPage.teamID == teamID && a.projectPage.actor == actor && !a.projectPage.saving {
					// A newer view may have loaded before this older write completed.
					// Fence any in-flight read and require an authoritative refresh.
					p.epoch++
					p.loading, p.loaded, p.picker = false, false, false
					p.err = "项目 Bot 引用已更改，请重新读取后再选择。"
				}
				if err != nil {
					message := "保存项目 Bot 引用失败："
					if committed {
						message = "项目 Bot 引用已保存，但刷新失败："
					}
					a.showActionError(errors.New(message + teamMessage(err)))
				}
				a.invalidate()
				return
			}
			a.finishProjectBotsSave(bots, committed, err)
			a.invalidate()
		})
	})
}

func (a *App) finishProjectBotsSave(bots []team.Bot, committed bool, err error) {
	p := &a.projectPage
	p.saving = false
	if err == nil {
		p.bots, p.focus = bots, p.picker
		p.picker = false
		return
	}
	if committed {
		p.loaded, p.retryFocus, p.retryFocusReady = false, p.picker, false
		p.picker = false
		p.err = "引用已保存，但刷新失败，请重新读取项目：" + teamMessage(err)
		return
	}
	if errors.Is(err, team.ErrConflict) {
		p.loaded, p.retryFocus, p.picker = false, p.picker, false
		p.retryFocusReady = false
		p.err = "项目 Bot 引用已更改，请重新读取后再选择。"
		return
	}
	p.err = teamMessage(err)
}

func (a *App) openProjectContext(binding team.Context, create bool) {
	p := &a.projectPage
	if p.loading || p.saving || a.sessionManager == nil || !a.projectTeamReady() || p.teamID != a.teamUI.teamID || p.actor != a.teamUI.actor {
		return
	}
	root, teamID, actor, epoch, service, manager := p.root, p.teamID, p.actor, p.epoch, a.teamRuntime, a.sessionManager
	originNav, originChat := a.nav, a.chat
	a.projectOpenEpoch++
	openEpoch := a.projectOpenEpoch
	p.loading, p.err = true, ""
	a.projectJob(func() {
		ctx := context.Background()
		store, err := service.Repository(ctx)
		if err == nil && create {
			binding, err = store.CreateProjectContext(ctx, teamID, actor, root, binding.Bot)
		}
		var run team.Run
		if err == nil {
			run, err = store.LatestContextRun(ctx, teamID, actor, binding.ID)
		}
		a.onMain(func() {
			errorMessage := "打开项目会话失败："
			if create && binding.ID != "" {
				errorMessage = "项目会话已创建，但读取失败；请返回项目打开会话："
			} else if create {
				errorMessage = "创建项目会话失败："
			}
			if create && binding.ID != "" && a.teamRuntime == service && a.teamUI.teamID == teamID && a.teamUI.actor == actor {
				a.invalidateProjectSidebar(root)
				a.invalidate()
			}
			if a.projectPage.epoch != epoch || a.teamUI.teamID != teamID || a.teamUI.actor != actor || a.teamRuntime != service || a.sessionManager != manager {
				if a.projectPage.epoch == epoch && (a.teamRuntime != service || a.sessionManager != manager) {
					*p = projectPageState{epoch: p.epoch + 1}
					a.invalidate()
				}
				if err != nil {
					a.showActionError(errors.New(errorMessage + teamMessage(err)))
				}
				return
			}
			p.loading = false
			if err != nil {
				if a.projectOpenEpoch == openEpoch && a.nav == originNav && a.chat == originChat && (originNav != "project" || a.projectDetailRoot == root) {
					p.err = errorMessage + teamMessage(err)
				} else {
					a.showActionError(errors.New(errorMessage + teamMessage(err)))
				}
				a.invalidate()
				return
			}
			if create {
				p.contexts = append([]team.Context{binding}, p.contexts...)
			}
			if a.projectOpenEpoch != openEpoch || a.nav != originNav || a.chat != originChat || originNav == "project" && a.projectDetailRoot != root {
				a.invalidate()
				return
			}
			ch, err := manager.OpenTeam(binding, binding.Bot, run)
			if err != nil {
				p.err = err.Error()
				a.invalidate()
				return
			}
			if state := a.projectSidebar[root]; state != nil && state.teamID == teamID && state.actor == actor && state.known[binding.ID] {
				ch.SetProjectArchived(state.archived[binding.ID])
				ch.SetProjectSessionName(state.names[binding.ID])
				if group, ok := state.groups[binding.ID]; ok {
					ch.SetProjectSessionGroup(&group)
				} else {
					ch.SetProjectSessionGroup(nil)
				}
			}
			a.attachBotSessionSettings(ch, binding.Team, binding.Bot)
			ch.SetTeamMainActor(teamID, actor)
			ch.SetProjectViewer(teamID, actor)
			a.showExistingOrManagedSession(ch)
			ch.FocusComposer()
		})
	})
}

func projectSessionGroup(root string, state *projectSidebarState, id string) string {
	if group, ok := state.groups[id]; ok {
		return group
	}
	return root
}

func (a *App) projectArchiveChanged(binding team.Context, actor string, archived bool) {
	for root, state := range a.projectSidebar {
		if state.teamID != binding.Team || state.actor != actor {
			continue
		}
		if state.loading {
			real, err := filepath.EvalSymlinks(root)
			if root == binding.ProjectRoot || err == nil && real == binding.ProjectRoot {
				delete(a.projectSidebar, root)
			}
			continue
		}
		for _, row := range state.contexts {
			if row.Team == binding.Team && row.ID == binding.ID {
				if state.archived == nil {
					state.archived = make(map[string]bool)
				}
				if state.known == nil {
					state.known = make(map[string]bool)
				}
				state.archived[binding.ID], state.known[binding.ID] = archived, true
				if archived {
					delete(state.pinned, binding.ID)
				}
			}
		}
	}
	a.invalidate()
}

func projectContextVisible(state *projectSidebarState, id, filter string) bool {
	known, archived := state.known[id], state.archived[id]
	return !(filter == "archived" && (!known || !archived) || filter == "active" && known && archived)
}

func (a *App) revealProjectSession(root string, binding team.Context, actor string) {
	group := root
	if state := a.projectSidebar[root]; state != nil && state.teamID == binding.Team && state.actor == actor {
		group = projectSessionGroup(root, state, binding.ID)
	}
	if group == "" {
		a.sessionsCollapsed = false
	} else {
		if a.projectCollapsed == nil {
			a.projectCollapsed = make(map[string]bool)
			for _, project := range a.projectRoots {
				a.projectCollapsed[project] = true
			}
		}
		a.projectCollapsed[group] = false
	}
	a.sidebarReveal = "project-session:" + binding.Team + ":" + binding.ID
}

func (a *App) reportDetachedProjectSessionError(binding team.Context, actor string, err error) {
	if err != nil && a.teamUI.teamID == binding.Team && a.teamUI.actor == actor {
		a.showActionError(err)
	}
}

func (a *App) projectArchiveButton(c *ui.Context, binding team.Context, actor, root, title string, archived, pinned, known bool, origin string) (ui.Element, bool) {
	s := &a.projectArchive
	owned := s.teamID == binding.Team && s.actor == actor
	selected := owned && s.open && s.id == binding.ID && s.origin == origin
	anchor := a.rowIconButton(c.Key("project-context-actions-"+binding.ID), icons.Dots, theme.IconSmall, theme.ControlHeightPill, "项目会话操作 "+binding.ID).
		Role(ui.RolePopUpButton).Expanded(selected).Disabled(!known || owned && s.busy && s.id != binding.ID)
	if !known {
		anchor.Tooltip("连接后读取归档状态")
	}
	if owned && s.refocus && s.id == binding.ID && s.origin == origin {
		anchor.Focus()
		s.refocus = false
	}
	if anchor.Clicked() {
		if owned && s.busy {
			if selected {
				s.open = false
			}
		} else {
			*s = projectArchiveState{id: binding.ID, origin: origin, teamID: binding.Team, actor: actor, open: !selected, focus: !selected, epoch: s.epoch + 1}
		}
	}
	if !selected {
		return anchor, false
	}
	components.Popover(c, anchor, &s.open, components.PopoverOptions{Key: "project-context-actions", Width: theme.ComposerAddMenuWidth, Label: "项目会话操作"}, func(panel ui.Element) {
		panel.AttachTo(anchor, ui.AnchorBottomEnd, ui.AnchorTopEnd).FocusGroup(ui.Vertical)
		apply := func(next bool) {
			if s.busy || a.sessionManager == nil {
				return
			}
			s.busy, s.err = true, ""
			epoch := s.epoch
			a.sessionManager.SetProjectArchived(binding, actor, next, func(err error) {
				if s.epoch != epoch || s.id != binding.ID || s.origin != origin || s.teamID != binding.Team || s.actor != actor {
					a.reportDetachedProjectSessionError(binding, actor, err)
					return
				}
				s.busy = false
				if a.teamUI.teamID != binding.Team || a.teamUI.actor != actor {
					s.open = false
					return
				}
				if !s.open {
					if err != nil {
						a.showActionError(err)
					}
					return
				}
				if err != nil {
					s.err = err.Error()
				} else {
					s.open, s.refocus = false, false
					if origin == "page" {
						if state := a.projectSidebar[root]; a.nav == "project" && state != nil && state.teamID == binding.Team && state.actor == actor && a.projectDetailRoot == projectSessionGroup(root, state, binding.ID) {
							a.projectPage.newFocus = true
						}
						return
					}
					filter := normalizeSidebarSessionStatus(a.sidebarSessionStatus)
					if next && filter == "active" || !next && filter == "archived" {
						a.sidebarDisplayRefocus = true
						return
					}
					if origin == "pinned" {
						s.origin = "sidebar"
						a.revealProjectSession(root, binding, actor)
					}
					s.refocus = true
				}
			})
		}
		if s.move {
			ui.Text(c, "移动到项目").FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(a.pal.Text)
			ui.Text(c, "工作目录保持为 "+binding.ProjectRoot).FontSize(theme.FontCaption).TextColor(a.pal.Muted).SingleLine().Ellipsis("…").Tooltip(binding.ProjectRoot)
			current := root
			if state := a.projectSidebar[root]; state != nil {
				current = projectSessionGroup(root, state, binding.ID)
			}
			choices := append([]string{""}, a.projectRoots...)
			if current != "" && !slices.Contains(choices, current) {
				choices = append(choices, current)
			}
			ui.Scroll(c.Key("project-move-options")).Scrollbars(false).FillWidth().MaxHeight(theme.ProviderMenuMaxHeight).Children(func() {
				for _, destination := range choices {
					destination := destination
					label := "独立对话"
					if destination != "" {
						label = filepath.Base(destination)
					}
					row := components.MenuChoiceItem(c, "project-move-"+destination, label, destination == current, false, ui.Transparent, a.clickAudioService(), func() {
						if s.busy {
							return
						}
						if destination == current {
							s.open = false
							anchor.Focus()
							return
						}
						s.busy, s.err = true, ""
						epoch := s.epoch
						a.sessionManager.MoveProjectSession(binding, actor, destination, func(err error) {
							if err == nil && a.teamUI.teamID == binding.Team && a.teamUI.actor == actor {
								if state := a.projectSidebar[root]; state != nil && state.teamID == binding.Team && state.actor == actor {
									if state.loading {
										copy := *state
										copy.loading = false
										state = &copy
										a.projectSidebar[root] = state
									}
									if state.groups == nil {
										state.groups = make(map[string]string)
									}
									state.groups[binding.ID] = destination
								}
								if destination == "" {
									a.sessionsCollapsed = false
								} else if a.projectCollapsed != nil {
									a.projectCollapsed[destination] = false
								}
							}
							if s.epoch != epoch || s.id != binding.ID || s.origin != origin || s.teamID != binding.Team || s.actor != actor {
								a.reportDetachedProjectSessionError(binding, actor, err)
								return
							}
							s.busy = false
							if a.teamUI.teamID != binding.Team || a.teamUI.actor != actor {
								s.open = false
								return
							}
							if !s.open || !s.move {
								if err != nil {
									a.showActionError(err)
								}
								return
							}
							if err != nil {
								s.err = err.Error()
								return
							}
							s.open = false
							if origin == "page" {
								a.projectPage.newFocus = true
							} else {
								s.refocus = true
							}
						})
					}).Label("移动项目会话到 " + destination).Disabled(s.busy)
					if destination != "" {
						row.Description(destination)
						if row.Hovered() && !row.Focused() {
							row.Tooltip(destination)
						}
					}
					if s.focus && destination == current {
						row.Focus()
						row.ScrollIntoView()
						s.focus = false
					}
				}
			})
		} else if s.rename {
			ui.Text(c, "重命名会话").FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(a.pal.Text)
			submit := func() {
				if s.busy || a.sessionManager == nil {
					return
				}
				name, err := chat.ValidateSessionName(s.draft)
				if err != nil {
					s.err = err.Error()
					return
				}
				s.busy, s.err = true, ""
				epoch := s.epoch
				a.sessionManager.RenameProjectSession(binding, actor, name, func(actual string, err error) {
					if err == nil {
						for root, state := range a.projectSidebar {
							if state.teamID == binding.Team && state.actor == actor && state.known[binding.ID] {
								if state.loading {
									copy := *state
									copy.loading = false
									state = &copy
									a.projectSidebar[root] = state
								}
								if state.names == nil {
									state.names = make(map[string]string)
								}
								state.names[binding.ID] = actual
							}
						}
					}
					if s.epoch != epoch || s.id != binding.ID || s.origin != origin || s.teamID != binding.Team || s.actor != actor {
						a.reportDetachedProjectSessionError(binding, actor, err)
						return
					}
					s.busy = false
					if a.teamUI.teamID != binding.Team || a.teamUI.actor != actor {
						s.open = false
						return
					}
					if !s.open || !s.rename {
						if err != nil {
							a.showActionError(err)
						}
						return
					}
					if err != nil {
						s.err = err.Error()
						return
					}
					s.open, s.refocus = false, true
				})
			}
			input := components.TextInput(c.Key("project-session-name"), &s.draft, components.TextFieldOptions{Label: "项目会话名称", Placeholder: "输入会话名称", Disabled: s.busy, Error: s.err, OnChange: func(string) { s.err = "" }, OnSubmit: func(string) { submit() }})
			if s.focus {
				input.Focus()
				s.focus = false
			}
			ui.Row(c).FillWidth().Gap(theme.Space2).Justify(ui.End).Children(func() {
				if a.settingsAction(c, "cancel-project-rename", "取消", settingsNeutral, s.busy).Label("取消重命名项目会话").Clicked() {
					s.open = false
					anchor.Focus()
				}
				if a.settingsAction(c, "save-project-rename", "保存", settingsPrimary, s.busy).Label("保存项目会话名称").Clicked() {
					submit()
				}
			})
		} else if !s.confirm {
			rename := components.MenuItem(c, components.MenuItemOptions{Key: "project-rename-action", Label: "重命名项目会话", Icon: icons.Edit, Disabled: s.busy, OnClick: func() { s.rename, s.focus, s.draft, s.err = true, true, title, "" }})
			if s.rename {
				return
			}
			if s.focus {
				rename.Focus()
				s.focus = false
			}
			move := components.MenuItem(c, components.MenuItemOptions{Key: "project-move-action", Label: "移动项目会话", Icon: icons.Folder, Disabled: s.busy, OnClick: func() { s.move, s.focus, s.err = true, true, "" }})
			if s.move {
				return
			}
			_ = move
			if !archived {
				label := "置顶项目会话"
				if pinned {
					label = "取消置顶项目会话"
				}
				pin := components.MenuItem(c, components.MenuItemOptions{Key: "project-pin-action", Label: label, Icon: icons.Pin, Disabled: s.busy, OnClick: func() {
					if s.busy || a.sessionManager == nil {
						return
					}
					s.busy, s.err = true, ""
					epoch := s.epoch
					a.sessionManager.SetProjectPinned(binding, actor, !pinned, func(err error) {
						if err == nil {
							for root, state := range a.projectSidebar {
								if state.teamID == binding.Team && state.actor == actor && state.pinned != nil && state.known[binding.ID] {
									if state.loading {
										copy := *state
										copy.loading = false
										state = &copy
										a.projectSidebar[root] = state
									}
									state.pinned[binding.ID] = !pinned
								}
							}
						}
						if s.epoch != epoch || s.id != binding.ID || s.origin != origin || s.teamID != binding.Team || s.actor != actor {
							a.reportDetachedProjectSessionError(binding, actor, err)
							return
						}
						s.busy = false
						if a.teamUI.teamID != binding.Team || a.teamUI.actor != actor {
							s.open = false
							return
						}
						if err != nil {
							if s.open {
								s.err = err.Error()
							} else {
								a.showActionError(err)
							}
							return
						}
						if !s.open {
							return
						}
						if origin == "sidebar" && !pinned {
							s.origin = "pinned"
							a.pinnedCollapsed = false
						} else if origin == "pinned" && pinned {
							if normalizeSidebarSessionStatus(a.sidebarSessionStatus) == "archived" {
								s.open, s.refocus = false, false
								a.sidebarDisplayRefocus = true
								return
							}
							s.origin = "sidebar"
							a.revealProjectSession(root, binding, actor)
						}
						s.open, s.refocus = false, true
					})
				}})
				if s.focus {
					pin.Focus()
					s.focus = false
				}
			}
			label := "归档项目会话"
			if archived {
				label = "恢复项目会话"
			}
			item := components.MenuItem(c, components.MenuItemOptions{Key: "project-archive-action", Label: label, Icon: icons.Archive, Disabled: s.busy, OnClick: func() {
				if archived {
					apply(false)
				} else {
					s.confirm, s.focus = true, true
				}
			}})
			if s.focus {
				item.Focus()
				s.focus = false
			}
		} else {
			ui.Text(c, "归档此会话？").FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(a.pal.Text)
			ui.Text(c, "消息和草稿会保留，可随时恢复。").FontSize(theme.FontCaption).TextColor(a.pal.Muted).Wrap()
			ui.Row(c).FillWidth().Gap(theme.Space2).Justify(ui.End).Children(func() {
				cancel := a.settingsAction(c, "cancel-project-archive", "取消", settingsNeutral, s.busy).Label("取消归档项目会话")
				if s.focus {
					cancel.Focus()
					s.focus = false
				}
				if cancel.Clicked() {
					s.open = false
					anchor.Focus()
				}
				if a.settingsAction(c, "confirm-project-archive", "归档", settingsPrimary, s.busy).Label("确认归档项目会话").Clicked() {
					apply(true)
				}
			})
		}
		if s.err != "" {
			ui.Text(c, s.err).FontSize(theme.FontCaption).TextColor(a.pal.Danger).Wrap()
		}
		if panel.OverlayShortcut(0, ui.KeyEscape) {
			s.open = false
			anchor.Focus()
		}
	})
	return anchor, selected
}

func (a *App) sidebarProjectBotSessions(c *ui.Context, root string) {
	state := a.ensureProjectSidebar(root)
	if state == nil {
		return
	}
	if state.loading && !state.loaded {
		ui.Text(c, "正在读取项目会话…").FontSize(theme.FontCaption).TextColor(a.pal.Muted).Wrap()
	}
	if state.err != "" || state.statusErr != "" {
		message := state.err
		if message == "" {
			message = state.statusErr
		}
		if message == protectedProjectMessage {
			ui.Text(c, message).FontSize(theme.FontCaption).TextColor(a.pal.Danger).Wrap()
			a.namedGhostButton(c, "choose-project-sidebar-"+root, "选择其他项目文件夹", a.workspacePicking, a.chooseWorkspaceDirectoryAndSwitch)
		} else {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(theme.Space1).Children(func() {
				ui.Text(c, message).Grow(1).MinWidth(0).FontSize(theme.FontCaption).TextColor(a.pal.Danger).Wrap().Tooltip(root)
				a.ghostButton(c, "retry-project-sidebar-"+root, "重试", state.loading, func() { a.retryProjectSidebar(root, state) }).
					Label("重试项目会话 " + root).Tooltip("重新读取 " + root).Shrink(0)
			})
		}
	}
	a.sidebarGroupedProjectBotSessions(c, root)
}

func (a *App) sidebarGroupedProjectBotSessions(c *ui.Context, group string) {
	for _, root := range a.projectRoots {
		state := a.ensureProjectSidebar(root)
		if state != nil && state.loaded {
			a.sidebarProjectBotRows(c.Key("project-source-"+root), root, state, false, &group)
		}
	}
}

// sidebarProjectBotPresence mirrors the pinned-section rules: pinned active
// sessions stay outside the filtered group even when viewing archives.
func (a *App) sidebarProjectBotPresence(group, filter string) (visible, pinned bool) {
	for _, root := range a.projectRoots {
		state := a.ensureProjectSidebar(root)
		if state == nil || !state.loaded {
			continue
		}
		for _, binding := range state.contexts {
			if projectSessionGroup(root, state, binding.ID) != group {
				continue
			}
			if state.known[binding.ID] && state.pinned[binding.ID] && !state.archived[binding.ID] {
				pinned = true
			} else if projectContextVisible(state, binding.ID, filter) {
				visible = true
			}
		}
	}
	return visible, pinned
}

func (a *App) sidebarProjectBotRows(c *ui.Context, root string, state *projectSidebarState, pinnedOnly bool, group *string) {
	for _, binding := range state.contexts {
		binding := binding
		if group != nil && projectSessionGroup(root, state, binding.ID) != *group {
			continue
		}
		archived, known := state.archived[binding.ID], state.known[binding.ID]
		pinned := known && state.pinned[binding.ID] && !archived
		if pinned != pinnedOnly {
			continue
		}
		filter := normalizeSidebarSessionStatus(a.sidebarSessionStatus)
		if !pinnedOnly && !projectContextVisible(state, binding.ID, filter) {
			continue
		}
		title := a.projectContextTitle(binding, state)
		selected := !a.settingsOpen && a.nav == "chat" && a.chat != nil && a.chat.MatchesProjectContext(binding.Team, state.actor, binding.ID)
		surface := ui.Row(c.Key("sidebar-project-context-row-" + binding.ID)).FillWidth().AlignItems(ui.Center)
		surface.Children(func() {
			height := theme.ControlHeightPill
			if a.sidebarSessionPreview {
				height = theme.SessionRowHeight
			}
			row := ui.ButtonBase(c.Key("sidebar-project-context-" + binding.ID)).Grow(1).Basis(0).MinWidth(0).Height(height).
				PaddingX(theme.Space2).Gap(theme.Space2).Radius(theme.RadiusInput).AlignItems(ui.Center).Justify(ui.Start).
				Label("项目侧栏 Bot 会话 " + binding.ID).Tooltip(binding.Name + " · " + title).Checked(selected)

			if a.sidebarReveal == "project-session:"+binding.Team+":"+binding.ID {
				row.ScrollIntoView()
			}
			row.Children(func() {
				if pinnedOnly {
					ui.Icon(c, icons.Folder).Size(theme.IconSmall, theme.IconSmall).TextColor(a.pal.Muted).Shrink(0)
				}
				ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
					ui.Text(c, title).FontSize(theme.FontSecondary).TextColor(a.pal.Text).FillWidth().MinWidth(0).SingleLine().Ellipsis("…")
					if a.sidebarSessionPreview {
						preview, loaded := state.previews[binding.ID]
						if !loaded {
							preview = "正在读取…"
						} else if preview == "" {
							preview = "暂无消息"
						}
						ui.Text(c, preview).FontSize(theme.FontCaption).TextColor(a.pal.Muted).FillWidth().MinWidth(0).SingleLine().Ellipsis("…").Label("项目会话摘要 " + binding.ID + " " + preview)
					}
				})
				if known && archived {
					ui.Text(c, "已归档").FontSize(theme.FontCaption).TextColor(a.pal.Muted).Shrink(0)
				}
			})
			if row.Clicked() {
				a.openSidebarProjectContext(binding, root, state.actor, archived, known)
			}
			origin := "sidebar"
			if pinnedOnly {
				origin = "pinned"
			}
			action, open := a.projectArchiveButton(c, binding, state.actor, root, title, archived, pinned, known, origin)
			if !surface.Hovered() && !row.FocusVisible() && !action.FocusVisible() && !open {
				action.Opacity(0)
			}
			components.StyleActionRow(c, surface, selected || open, row, action)
		})
	}
}

func (a *App) openSidebarProjectContext(binding team.Context, root, actor string, archived, known bool) {
	if a.sessionManager == nil || a.teamRuntime == nil || a.teamUI.busy || a.teamUI.teamID != binding.Team || a.teamUI.actor != actor {
		return
	}
	originNav, originChat := a.nav, a.chat
	a.projectOpenEpoch++
	openEpoch := a.projectOpenEpoch
	service := a.teamRuntime
	a.projectJob(func() {
		ctx := context.Background()
		store, err := service.Repository(ctx)
		var run team.Run
		if err == nil {
			run, err = store.LatestContextRun(ctx, binding.Team, actor, binding.ID)
		}
		a.onMain(func() {
			if a.projectOpenEpoch != openEpoch || a.nav != originNav || a.chat != originChat || a.teamRuntime != service || a.teamUI.busy || a.teamUI.teamID != binding.Team || a.teamUI.actor != actor {
				if err != nil {
					a.showActionError(errors.New("打开项目会话失败：" + teamMessage(err)))
				}
				return
			}
			if current := a.projectSidebar[root]; current != nil && current.teamID == binding.Team && current.actor == actor {
				known, archived = current.known[binding.ID], current.archived[binding.ID]
			} else {
				known = false
			}
			if err != nil {
				a.showActionError(errors.New("打开项目会话失败：" + teamMessage(err)))
				return
			}
			ch, err := a.sessionManager.OpenTeam(binding, binding.Bot, run)
			if err != nil {
				a.showActionError(errors.New("打开项目会话失败：" + teamMessage(err)))
				return
			}
			if known {
				ch.SetProjectArchived(archived)
			}
			if state := a.projectSidebar[root]; state != nil && state.teamID == binding.Team && state.actor == actor {
				if name, ok := state.names[binding.ID]; ok {
					ch.SetProjectSessionName(name)
				} else if known {
					ch.SetProjectSessionName("")
				}
				if group, ok := state.groups[binding.ID]; ok {
					ch.SetProjectSessionGroup(&group)
				} else if known {
					ch.SetProjectSessionGroup(nil)
				}
			}
			a.attachBotSessionSettings(ch, binding.Team, binding.Bot)
			ch.SetTeamMainActor(binding.Team, actor)
			ch.SetProjectViewer(binding.Team, actor)
			group := ch.ActiveSessionGroup()
			if group == "" {
				a.sessionsCollapsed = false
			} else if a.projectCollapsed != nil {
				a.projectCollapsed[group] = false
			}
			if state := a.projectSidebar[root]; state != nil && state.teamID == binding.Team && state.actor == actor && state.known[binding.ID] && state.pinned[binding.ID] {
				a.pinnedCollapsed = false
			}
			if known {
				state := a.projectSidebar[root]
				pinned := state != nil && state.teamID == binding.Team && state.actor == actor && state.pinned[binding.ID]
				a.revealSidebarSessionStatus(archived, pinned)
			}
			a.sidebarReveal = "project-session:" + binding.Team + ":" + binding.ID
			a.showExistingOrManagedSession(ch)
			ch.FocusComposer()
		})
	})
}

func (a *App) projectBotPicker(c *ui.Context) {
	p := &a.projectPage
	anchor := a.settingsAction(c, "project-bots", "引用 Bot", settingsNeutral, !p.loaded || !a.projectTeamReady()).Label("引用项目 Bot")
	if p.saving {
		anchor.Description("正在保存项目 Bot")
	}
	if p.focus {
		anchor.Focus()
		p.focus = false
	}
	if anchor.Clicked() && !p.saving {
		if p.picker {
			p.picker = false
		} else {
			a.openProjectBotPicker()
		}
	}
	components.Popover(c, anchor, &p.picker, components.PopoverOptions{Key: "project-bot-picker", Width: theme.ComposerMenuWidth, Label: "选择项目 Bot"}, func(panel ui.Element) {
		panel.AttachTo(anchor, ui.AnchorBottomEnd, ui.AnchorTopEnd).FocusGroup(ui.Vertical)
		ui.Text(c, "选择项目 Bot").FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(a.pal.Text)
		ui.Text(c, "选择要在此项目中使用的 Bot；已有会话不受影响。").FontSize(theme.FontCaption).TextColor(a.pal.Muted).Wrap()
		ui.Scroll(c.Key("project-bot-options")).Scrollbars(false).FillWidth().MaxHeight(theme.ProviderMenuMaxHeight).Children(func() {
			count := 0
			for _, bot := range a.teamUI.bots {
				linked := slices.ContainsFunc(p.bots, func(existing team.Bot) bool { return existing.ID == bot.ID })
				if bot.Private || bot.Team != p.teamID || bot.Hidden && !linked {
					continue
				}
				bot := bot
				count++
				name := bot.Name
				if bot.Hidden {
					name += "（已隐藏）"
				}
				row := ui.ButtonBase(c.Key("project-bot-choice-"+bot.ID)).Role(ui.RoleMenuItemCheckBox).Label("选择项目 Bot "+bot.Name).
					Checked(p.draft[bot.ID]).Disabled(p.saving || !a.projectTeamReady()).FillWidth().MinHeight(theme.SessionRowHeight).
					Padding(theme.Space1, theme.Space2).Gap(theme.Space2).Radius(theme.RadiusInput).AlignItems(ui.Center).Justify(ui.Start)
				description := bot.RoleTitle
				if bot.Hidden {
					if description != "" {
						description += " · "
					}
					description += "已隐藏，仍被此项目引用"
				}
				if description != "" {
					row.Description(description)
				}
				if row.Hovered() && !row.Focused() {
					row.Tooltip(name)
				}
				listRowFeedback(c, row, a.pal, p.draft[bot.ID])
				row.Children(func() {
					ui.Box(c).Size(theme.SidebarBotAvatar, theme.SidebarBotAvatar).Shrink(0).Children(func() {
						whale.View(c, whale.Options{Look: teamLook(bot), Size: theme.SidebarBotAvatar, State: teamWhaleState(bot), Motion: a.botMotion, ID: bot.Team + "\x00" + bot.ID})
					})
					ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
						ui.Text(c, name).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(a.pal.Text).SingleLine().Ellipsis("…")
						if bot.RoleTitle != "" {
							ui.Text(c, bot.RoleTitle).FontSize(theme.FontCaption).TextColor(a.pal.Muted).SingleLine().Ellipsis("…")
						}
					})
					if p.draft[bot.ID] {
						ui.Icon(c, icons.Check).Size(theme.IconBody, theme.IconBody).TextColor(a.pal.AccentInk).Shrink(0)
					}
				})
				if row.Clicked() {
					components.EmitAudio(a.clickAudioService(), components.EventPress)
					p.draft[bot.ID] = !p.draft[bot.ID]
				}
				if p.pickerFocus {
					row.Focus()
					p.pickerFocus = false
				}
			}
			if count == 0 {
				ui.Text(c, "暂无可引用的 Bot").FontSize(theme.FontCaption).TextColor(a.pal.Muted)
			}
		})
		if p.err != "" {
			ui.Text(c, p.err).FontSize(theme.FontCaption).TextColor(a.pal.Danger).Wrap()
		}
		ui.Row(c).FillWidth().Gap(theme.Space2).Justify(ui.End).Children(func() {
			cancel := a.settingsAction(c, "cancel-project-bots", "取消", settingsNeutral, p.saving).Label("取消选择项目 Bot")
			if p.pickerFocus {
				cancel.Focus()
				p.pickerFocus = false
			}
			if cancel.Clicked() {
				p.picker = false
				anchor.Focus()
			}
			if a.settingsAction(c, "save-project-bots", "应用", settingsPrimary, p.saving || !a.projectTeamReady()).Label("应用项目 Bot").Clicked() {
				a.saveProjectBots()
			}
		})
		if panel.OverlayShortcut(0, ui.KeyEscape) {
			p.picker = false
			anchor.Focus()
		}
	})
}

func (a *App) openProjectBotPicker() {
	p := &a.projectPage
	if !p.loaded || p.saving || !a.projectTeamReady() || p.teamID != a.teamUI.teamID || p.actor != a.teamUI.actor {
		return
	}
	p.err = ""
	p.picker, p.pickerFocus = true, true
	p.draft = make(map[string]bool)
	for _, b := range p.bots {
		p.draft[b.ID] = true
	}
}

func (a *App) projectNewConversation(c *ui.Context) {
	p := &a.projectPage
	anchor := a.iconButton(c.Key("project-new-session"), icons.Plus, theme.IconSmall, a.pal.Muted, "新建项目会话").Disabled(!p.loaded || p.loading || p.saving || !a.projectTeamReady())
	if p.newFocus {
		anchor.Focus()
		p.newFocus = false
	}
	if anchor.Clicked() {
		p.newOpen = !p.newOpen
		p.newMenuFocus = p.newOpen
	}
	components.Popover(c, anchor, &p.newOpen, components.PopoverOptions{Key: "project-new-menu", Width: theme.ComposerMenuWidth, Label: "选择负责的 Bot"}, func(panel ui.Element) {
		panel.AttachTo(anchor, ui.AnchorBottomEnd, ui.AnchorTopEnd).FocusGroup(ui.Vertical)
		ui.Text(c, "选择负责的 Bot").FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(a.pal.Text)
		if len(p.bots) == 0 {
			ui.Text(c, "先为项目引用 Bot，再开始会话。").FontSize(theme.FontCaption).TextColor(a.pal.Muted).Wrap()
			row := a.settingsAction(c, "new-project-reference-bot", "引用 Bot", settingsNeutral, p.saving || !a.projectTeamReady()).Label("为新会话引用 Bot")
			if p.newMenuFocus {
				row.Focus()
				p.newMenuFocus = false
			}
			if row.Clicked() {
				p.newOpen = false
				a.openProjectBotPicker()
			}
		}
		ui.Scroll(c.Key("new-project-bot-options")).Scrollbars(false).FillWidth().MaxHeight(theme.ProviderMenuMaxHeight).Children(func() {
			for _, bot := range p.bots {
				bot := bot
				row := ui.ButtonBase(c.Key("new-project-bot-"+bot.ID)).Role(ui.RoleMenuItem).Label("项目新会话 Bot "+bot.Name).
					Disabled(!a.projectTeamReady()).FillWidth().MinHeight(theme.SessionRowHeight).Padding(theme.Space1, theme.Space2).Gap(theme.Space2).
					Radius(theme.RadiusInput).AlignItems(ui.Center).Justify(ui.Start)
				if bot.RoleTitle != "" {
					row.Description(bot.RoleTitle)
				}
				if row.Hovered() && !row.Focused() {
					row.Tooltip(bot.Name)
				}
				listRowFeedback(c, row, a.pal, false)
				row.Children(func() {
					ui.Box(c).Size(theme.SidebarBotAvatar, theme.SidebarBotAvatar).Shrink(0).Children(func() {
						whale.View(c, whale.Options{Look: teamLook(bot), Size: theme.SidebarBotAvatar, State: teamWhaleState(bot), Motion: a.botMotion, ID: bot.Team + "\x00" + bot.ID})
					})
					ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
						ui.Text(c, bot.Name).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(a.pal.Text).SingleLine().Ellipsis("…")
						if bot.RoleTitle != "" {
							ui.Text(c, bot.RoleTitle).FontSize(theme.FontCaption).TextColor(a.pal.Muted).SingleLine().Ellipsis("…")
						}
					})
				})
				if row.Clicked() {
					components.EmitAudio(a.clickAudioService(), components.EventPress)
					p.newOpen = false
					a.openProjectContext(team.Context{Bot: bot.ID}, true)
				}
				if p.newMenuFocus {
					row.Focus()
					p.newMenuFocus = false
				}
			}
		})
		if panel.OverlayShortcut(0, ui.KeyEscape) {
			p.newOpen = false
			p.newFocus = true
		}
	})
}

func (a *App) projectTeamStatus(c *ui.Context) {
	u := &a.teamUI
	if a.projectTeamReady() {
		return
	}
	ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
		message := ""
		switch {
		case a.teamRuntime == nil:
			message = "团队服务尚未就绪，暂时无法引用 Bot。"
		case u.busy || !u.loaded && u.err == "":
			message = "正在读取团队，完成后即可使用项目 Bot。"
		case u.err != "":
			message = "无法读取团队：" + u.err
		case len(u.teams) == 0:
			message = "先创建团队和 Bot，再将 Bot 引用到项目。"
		default:
			message = "当前团队没有可用的管理身份，请打开团队管理检查。"
		}
		ui.Text(c, message).Label("项目团队状态").Description(message).FontSize(theme.FontCaption).TextColor(a.pal.Muted).Wrap().Grow(1).MinWidth(0)
		switch {
		case a.teamRuntime == nil || u.busy || !u.loaded && u.err == "":
		case u.err != "":
			if a.settingsAction(c, "重试读取项目团队", "重试", settingsNeutral, false).Clicked() {
				a.refreshTeam()
			}
		case len(u.teams) == 0:
			hasDraft := a.hasTeamDraft("bot") || u.mode != "" || u.groupMode != ""
			label := "创建团队"
			if hasDraft {
				label = "返回团队草稿"
			}
			if a.settingsAction(c, "为项目创建团队", label, settingsNeutral, false).Clicked() {
				a.navigate("team")
				if !hasDraft {
					a.newTeamBot(true)
				}
			}
		default:
			if a.settingsAction(c, "打开项目团队管理", "打开团队", settingsNeutral, false).Clicked() {
				a.navigate("team")
			}
		}
	})
}

// Project grouping is independent of the SDK working directory. Selecting a
// session therefore delegates to the manager that owns its original context.
func (a *App) projectView(c *ui.Context) {
	root := a.projectDetailRoot
	a.ensureProjectPage(root)
	p := &a.projectPage
	status := a.ensureProjectSidebar(root)
	name := a.projectName(root)
	if name == "." || name == string(filepath.Separator) {
		name = root
	}
	ui.Scroll(c.Key("project-page")).Scrollbars(false).Fill().Label("项目详情").Children(func() {
		ui.Column(c).FillWidth().Padding(topBar(c)+theme.Space5, pagePad, theme.Space5, pagePad).Gap(theme.Space4).Children(func() {
			ui.Row(c.Key("project-heading")).FillWidth().Gap(theme.Space3).AlignItems(ui.Start).Margin(0, 0, theme.Space4, 0).Children(func() {
				ui.Box(c).Size(theme.ControlHeightAccount, theme.ControlHeightAccount).Shrink(0).Radius(theme.RadiusCard).
					Background(a.pal.Card).Border(theme.BorderHairline, a.pal.Hairline).Center().Children(func() {
					ui.Icon(c, icons.Folder).Size(theme.IconBody, theme.IconBody).TextColor(a.pal.Muted)
				})
				ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(theme.Space1).Children(func() {
					ui.Text(c, name).FontSize(pageTitleSize(c)).FontWeight(theme.WeightBold).TextColor(a.pal.Text).FillWidth().MinWidth(0).SingleLine().Ellipsis("…").Tooltip(name)
					ui.Text(c, root).FontSize(theme.FontCaption).TextColor(a.pal.Muted).FillWidth().MinWidth(0).SingleLine().Ellipsis("…").Tooltip(root).Label("项目路径 " + root)
				})
			})
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Column(c).Grow(1).Gap(theme.Space1).Children(func() {
					ui.Text(c, "项目 Bots").FontSize(theme.FontBody).FontWeight(theme.WeightMedium).TextColor(a.pal.Text)
					ui.Text(c, "引用工作空间中的 Bot，在多个项目中复用。").FontSize(theme.FontCaption).TextColor(a.pal.Muted).Wrap()
				})
				a.projectBotPicker(c)
			})
			a.projectTeamStatus(c)
			if p.loading && !p.loaded {
				ui.Text(c, "正在读取项目…").FontSize(theme.FontCaption).TextColor(a.pal.Muted)
			}
			if p.loaded && p.err == "" && len(p.bots) == 0 {
				ui.Text(c, "还没有引用 Bot，可从工作空间中选择。").FontSize(theme.FontSecondary).TextColor(a.pal.Muted).Wrap()
			}
			if p.loaded && len(p.bots) > 0 {
				ui.Column(c.Key("project-bot-list")).FillWidth().Radius(theme.RadiusCard).Background(a.pal.Card).Border(theme.BorderHairline, a.pal.Hairline).Children(func() {
					for i, bot := range p.bots {
						bot := bot
						row := ui.Row(c.Key("project-bot-" + bot.ID)).FillWidth().Padding(theme.Space3).AlignItems(ui.Center).Gap(theme.Space3)
						if i > 0 {
							row.BorderWidth(theme.BorderHairline, 0, 0, 0).BorderColor(a.pal.Hairline)
						}
						row.Children(func() {
							ui.Box(c).Size(theme.SidebarBotAvatar, theme.SidebarBotAvatar).Shrink(0).Children(func() {
								whale.View(c, whale.Options{Look: teamLook(bot), Size: theme.SidebarBotAvatar, State: teamWhaleState(bot), Motion: a.botMotion, ID: bot.Team + "\x00" + bot.ID})
							})
							ui.Column(c).Grow(1).MinWidth(0).Children(func() {
								ui.Text(c, bot.Name).FontSize(theme.FontSecondary).TextColor(a.pal.Text).SingleLine().Ellipsis("…")
								if bot.RoleTitle != "" {
									ui.Text(c, bot.RoleTitle).FontSize(theme.FontCaption).TextColor(a.pal.Muted).SingleLine().Ellipsis("…")
								}
							})
							if a.iconButton(c.Key("project-chat-"+bot.ID), iconChat, theme.IconSmall, a.pal.Muted, "开始会话 "+bot.Name).Disabled(p.loading || p.saving || !a.projectTeamReady()).Clicked() {
								a.openProjectContext(team.Context{Bot: bot.ID}, true)
							}
						})
					}
				})
			}
			if p.err != "" && !p.picker {
				ui.Row(c).FillWidth().Gap(theme.Space2).AlignItems(ui.Center).Wrap().Children(func() {
					ui.Text(c, p.err).FontSize(theme.FontCaption).TextColor(a.pal.Danger).Grow(1).MinWidth(0).Wrap()
					label, action := "重新读取项目", func() { p.loaded = false; p.err = ""; a.ensureProjectPage(root) }
					if p.err == protectedProjectMessage {
						label, action = "选择其他项目文件夹", a.chooseWorkspaceDirectoryAndSwitch
					}
					retry := a.ghostButton(c, "project-retry", label, p.loading || a.workspacePicking, action).Label(label).Shrink(0)
					if p.retryFocus {
						if p.retryFocusReady {
							retry.Focus()
							p.retryFocus, p.retryFocusReady = false, false
						} else {
							p.retryFocusReady = true
							a.invalidate()
						}
					}
				})
			}
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Column(c).Grow(1).Gap(theme.Space1).Children(func() {
					ui.Text(c, "项目会话").FontSize(theme.FontBody).FontWeight(theme.WeightMedium).TextColor(a.pal.Text)
					ui.Text(c, "与这个项目相关的对话和任务。").FontSize(theme.FontCaption).TextColor(a.pal.Muted).Wrap()
				})
				a.projectNewConversation(c)
			})
			if status != nil && (status.err != "" || status.statusErr != "") {
				message := status.err
				if message == "" {
					message = status.statusErr
				}
				ui.Row(c).FillWidth().Gap(theme.Space2).AlignItems(ui.Center).Wrap().Children(func() {
					ui.Text(c, message).Label("项目会话状态错误").Description(message).FontSize(theme.FontCaption).TextColor(a.pal.Danger).Grow(1).MinWidth(0).Wrap()
					a.ghostButton(c, "retry-project-status", "重试项目会话状态", status.loading, func() { a.retryProjectSidebar(root, status) }).Label("retry-project-status").Shrink(0)
				})
			}
			other := a.teamRuntime != nil && a.teamUI.teamID != "" && a.teamUI.actor != "" && (!p.loaded || p.err != "" || (status != nil && (status.loading || status.err != "" || status.statusErr != "")))
			visibleBotSessions, pinnedBotSessions := a.sidebarProjectBotPresence(root, "active")
			other = other || visibleBotSessions || pinnedBotSessions
			ui.Column(c.Key("project-session-card")).FillWidth().Padding(theme.Space2).Radius(theme.RadiusCard).Background(a.pal.Card).Border(theme.BorderHairline, a.pal.Hairline).Children(func() {
				if a.chat != nil {
					a.chat.ProjectSessions(c.Key("project-session-list"), root, other)
				}
				for _, source := range a.projectRoots {
					source := source
					state := a.ensureProjectSidebar(source)
					if state == nil || !state.loaded {
						continue
					}
					for _, binding := range state.contexts {
						binding := binding
						if projectSessionGroup(source, state, binding.ID) != root || !projectContextVisible(state, binding.ID, "active") {
							continue
						}
						title := a.projectContextTitle(binding, state)
						surface := ui.Row(c.Key("project-page-context-row-" + binding.ID)).FillWidth().AlignItems(ui.Center)
						surface.Children(func() {
							row := ui.ButtonBase(c.Key("project-context-" + binding.ID)).Grow(1).Basis(0).MinWidth(0).Height(theme.SessionRowHeight).
								PaddingX(theme.Space2).Gap(theme.Space3).Radius(theme.RadiusInput).AlignItems(ui.Center).Justify(ui.Start).
								Label("项目 Bot 会话 " + binding.ID).Description(title + " · " + binding.Name).Disabled(p.loading || !a.projectTeamReady())

							row.Children(func() {
								ui.Icon(c, icons.Folder).Size(theme.IconSmall, theme.IconSmall).TextColor(a.pal.Muted).Shrink(0)
								ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
									ui.Text(c, title).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(a.pal.Text).FillWidth().MinWidth(0).SingleLine().Ellipsis("…")
									preview, loaded := state.previews[binding.ID]
									if !loaded {
										preview = "正在读取…"
									} else if preview == "" {
										preview = "暂无消息"
									}
									ui.Text(c, binding.Name+" · "+preview).FontSize(theme.FontCaption).TextColor(a.pal.Muted).FillWidth().MinWidth(0).SingleLine().Ellipsis("…").Label("项目详情会话摘要 " + binding.ID + " " + preview)
								})
							})
							if row.Clicked() {
								a.openSidebarProjectContext(binding, source, state.actor, state.archived[binding.ID], state.known[binding.ID])
							}
							action, open := a.projectArchiveButton(c, binding, state.actor, source, title, state.archived[binding.ID], state.pinned[binding.ID], state.known[binding.ID], "page")
							components.StyleActionRow(c, surface, open, row, action)
						})
					}
				}
			})
		})
	})
}
