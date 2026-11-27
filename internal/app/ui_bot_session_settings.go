package app

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"sable/internal/chat"
	"sable/internal/icons"
	"sable/internal/team"
	"sable/internal/theme"
)

// A draft belongs to one Chat, not the shared team management form. Navigating
// away retains it; Cancel discards it. The repository remains the ACL and
// revision authority for every save.
type botSessionSettings struct {
	form           teamUIState
	teamID, botID  string
	loaded         bool
	onlyMain       bool
	rosterSeen     uint64
	pendingModel   bool
	pendingName    bool
	nameEditing    bool
	nameFocused    bool
	nameRefocus    bool
	nameDraft      string
	nameError      string
	nameCanReload  bool
	nameReload     bool
	nameFocusInput bool
	modelVisible   func() bool
	linkRefocus    string
	original       team.Bot
}

func (s *botSessionSettings) dirty() bool {
	if !s.loaded {
		return false
	}
	draft := s.form.draft
	draft.Role = "member"
	if s.form.role == 1 {
		draft.Role = "main"
	}
	return draft != s.original
}

// A capability assignment only increments the Bot revision. Rebase this
// draft only when the refreshed Bot still has exactly the original fields and
// the revision is the one produced by that assignment.
func (s *botSessionSettings) capabilitySaved(base int64, current team.Bot) {
	if !s.loaded || s.original.Revision != base || current.Revision < base || current.Revision > base+1 {
		return
	}
	original, fresh := s.original, current
	original.Revision, original.Contexts, original.RunState, original.RunContext = 0, 0, "", ""
	fresh.Revision, fresh.Contexts, fresh.RunState, fresh.RunContext = 0, 0, "", ""
	if original != fresh {
		return
	}
	s.original.Revision, s.form.draft.Revision = current.Revision, current.Revision
	s.original.Contexts, s.form.draft.Contexts = current.Contexts, current.Contexts
	s.original.RunState, s.form.draft.RunState = current.RunState, current.RunState
	s.original.RunContext, s.form.draft.RunContext = current.RunContext, current.RunContext
}

func (a *App) attachBotSessionSettings(ch *chat.Chat, teamID, botID string) {
	if ch.BotSettings != nil {
		return
	}
	state := &botSessionSettings{teamID: teamID, botID: botID}
	state.modelVisible = func() bool {
		return a.nav == "chat" && (a.chat == ch || a.split && a.chats[1] == ch) && ch.BotDetailsVisible()
	}
	ch.OnDetailClosed = func() {
		state.linkRefocus = ""
		state.pendingModel, state.form.modelOpen, state.form.modelChoicePending = false, false, false
		state.pendingName, state.nameFocused, state.nameRefocus, state.nameReload, state.nameFocusInput = false, false, false, false, false
		if !state.nameEditing {
			state.nameError = ""
		}
	}
	ch.BotSettings = func(c *ui.Context) { a.botSessionSettingsView(c, ch, state) }
	ch.BotSettingsFooter = func(c *ui.Context) { a.botSessionSettingsFooter(c, ch, state) }
	ch.OnBotCapabilities = func() {
		bot := state.original
		if !state.loaded {
			bot = team.Bot{Team: teamID, ID: botID}
		}
		epoch := ch.BotSettingsEpoch()
		a.openBotCapabilitiesFromChat(ch, bot, state.capabilitySaved)
		if a.teamUI.capabilityReturnChat == ch {
			a.teamUI.capabilityReturnFocus = func() {
				if ch.BotSettingsEpoch() == epoch {
					ch.RefocusBotCapabilities()
				}
			}
		}
	}
	ch.BotModelPicker = func(c *ui.Context, model string) ui.Element {
		return a.botDetailModelPicker(c, ch, state, model)
	}
	ch.BotDetailName = func(c *ui.Context, name string) { a.botDetailName(c, ch, state, name) }
	ch.OnBotDetails = func() {
		state.pendingModel, state.form.modelOpen, state.form.modelChoicePending = false, false, false
		ch.OpenBotSettings()
		if !state.dirty() && !state.form.busy {
			state.loaded = false
			a.loadBotSessionSettings(state)
		}
	}
}

func (a *App) botSettingsWork(fn func()) {
	if a.teamUI.work != nil {
		a.teamUI.work(fn)
	} else {
		go fn()
	}
}

func (a *App) loadBotSessionSettings(s *botSessionSettings) {
	u := &s.form
	if u.busy {
		return
	}
	if a.teamRuntime == nil {
		u.err = "团队存储尚未就绪"
		if s.pendingName {
			s.nameError, s.nameCanReload, s.pendingName = u.err, true, false
		}
		return
	}
	u.busy, u.err = true, ""
	rosterSeen := a.teamUI.rosterGeneration
	a.botSettingsWork(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		store, err := a.teamRuntime.Repository(ctx)
		var bot team.Bot
		var bots []team.Bot
		if err == nil {
			bot, err = store.Bot(ctx, s.teamID, s.botID)
		}
		if err == nil {
			bots, err = store.Bots(ctx, s.teamID)
		}
		a.onMain(func() {
			u.busy = false
			if err != nil {
				if s.pendingName {
					s.nameError, s.nameCanReload = teamMessage(err), true
				}
				s.pendingModel, s.pendingName = false, false
				u.err = teamMessage(err)
				a.invalidate()
				return
			}
			u.actor = ""
			mainCount := 0
			for _, b := range bots {
				if b.Role == "main" {
					mainCount++
					if u.actor == "" {
						u.actor = b.ID
					}
				}
			}
			s.onlyMain = bot.Role == "main" && mainCount == 1
			s.rosterSeen = rosterSeen
			u.draft, s.original = bot, bot
			if a.sessionManager != nil {
				for _, view := range a.sessionManager.All() {
					view.UpdateTeamBot(bot)
				}
			}
			u.role, u.roleMotion = 0, segmentMotion{}
			if bot.Role == "main" {
				u.role = 1
			}
			s.loaded = true
			if s.pendingModel && s.modelVisible != nil && s.modelVisible() {
				u.modelOpen = true
			}
			if s.pendingName && s.modelVisible != nil && s.modelVisible() {
				if !s.nameReload {
					s.nameDraft = bot.Name
				}
				s.nameEditing, s.nameFocused, s.nameFocusInput = true, false, s.nameReload
				s.nameError, s.nameCanReload = "", false
			}
			s.pendingModel = false
			s.pendingName = false
			s.nameReload = false
			a.invalidate()
		})
	})
}

// A newer team refresh can change the last-Main constraint without changing
// this Bot's revision or the user's unsaved configuration draft.
func (a *App) syncBotSettingsRoster(s *botSessionSettings) {
	u := &a.teamUI
	if !s.loaded || !u.loaded || u.teamID != s.teamID || u.rosterGeneration <= s.rosterSeen {
		return
	}
	count := 0
	actor := ""
	currentMain, found := false, false
	for _, b := range u.bots {
		if b.ID == s.botID {
			currentMain, found = b.Role == "main", true
		}
		if b.Role == "main" {
			count++
			if actor == "" {
				actor = b.ID
			}
		}
	}
	if found {
		s.onlyMain = currentMain && count == 1
		s.form.actor = actor
	}
	s.rosterSeen = u.rosterGeneration
}

func (a *App) saveBotSessionSettings(ch *chat.Chat, s *botSessionSettings, closeEditor bool) {
	a.syncBotSettingsRoster(s)
	u := &s.form
	if u.busy || !s.loaded || !s.dirty() {
		return
	}
	if s.onlyMain && u.role != 1 {
		u.err = "团队至少需要一个 Main；请先将其他 Bot 设为 Main。"
		return
	}
	b, actor := u.draft, u.actor
	editorEpoch := ch.BotSettingsEpoch()
	b.Role = "member"
	if u.role == 1 {
		b.Role = "main"
	}
	if strings.TrimSpace(b.Name) == "" || strings.TrimSpace(b.ProjectRoot) == "" {
		u.err = "请填写 Bot 名称与绝对工作目录。"
		return
	}
	if actor == "" {
		u.err = "当前身份没有权限执行此操作。"
		return
	}
	u.busy, u.err = true, ""
	a.botSettingsWork(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		store, err := a.teamRuntime.Repository(ctx)
		saved := false
		var updated team.Bot
		if err == nil {
			err = store.UpdateBot(ctx, actor, b)
			saved = err == nil
		}
		if err == nil {
			updated, err = store.Bot(ctx, b.Team, b.ID)
		}
		a.onMain(func() {
			u.busy = false
			if err != nil {
				if saved {
					s.loaded = false
					u.err = "配置已保存，但读取最新版本失败；请重新打开配置。"
				} else {
					u.err = teamMessage(err)
				}
				a.invalidate()
				return
			}
			if a.sessionManager != nil {
				for _, view := range a.sessionManager.All() {
					view.UpdateTeamBot(updated)
				}
			}
			if closeEditor && editorEpoch == ch.BotSettingsEpoch() && a.nav == "chat" && (a.chat == ch || a.split && a.chats[1] == ch) {
				s.loaded = false
				ch.BackFromBotSettings()
			} else {
				u.draft, s.original, s.loaded = updated, updated, true
			}
			a.refreshTeamAfterRun()
			a.invalidate()
		})
	})
}

// A clean detail opens the model menu after a fresh revision/actor read.
// A retained dirty draft opens the editor instead, so this shortcut never
// commits unrelated fields. A failed save leaves that draft available there.
func (a *App) botDetailModelPicker(c *ui.Context, ch *chat.Chat, s *botSessionSettings, model string) ui.Element {
	u := &s.form
	if !s.loaded && !u.busy {
		u.draft.Model = model
	}
	anchor := a.teamModelPickerPresentation(c, u, true, model, func() {
		if u.modelOpen {
			u.modelOpen = false
			return
		}
		if s.dirty() {
			ch.OpenBotSettingsFromModel()
			return
		}
		u.modelQuery, u.modelHighlighted, u.modelChoicePending, u.modelGroups = "", false, false, nil
		s.pendingModel = true
		a.loadBotSessionSettings(s)
	}, func(id string) {
		if id == u.draft.Model {
			return
		}
		u.draft.Model = id
		a.saveBotSessionSettings(ch, s, false)
	})
	if u.err != "" {
		a.settingsNote(c, u.err, a.pal.Danger).Label("Bot 模型配置错误")
	}
	return anchor
}

// Each keyed card enters after its predecessor. Delay uses the fast motion
// semantic token; reduced motion skips both translation and fade.
func (a *App) botSettingsSection(c *ui.Context, key string, index int, body func()) {
	section := ui.Column(c.Key("bot-settings-section-" + key)).FillWidth()
	if !c.Preferences().ReduceMotion {
		motion := ui.Snappy
		motion.Delay = time.Duration(min(index, 4)) * theme.DetailStaggerStep
		section.Transition(ui.ElementTransition{Colors: true, Animation: &motion, Enter: &ui.Motion{X: theme.Space4}})
	}
	section.Children(body)
}

// Card controls retain the native focus ring; the shared picker supplies
// hover, press, selected and disabled states. Busy locks all mutation controls.
func (a *App) botSessionSettingsView(c *ui.Context, ch *chat.Chat, s *botSessionSettings) {
	if ch.TakeDetailFocus("bot-settings-memory") {
		s.linkRefocus = "bot-settings-memory"
	}
	a.syncBotSettingsRoster(s)
	u := &s.form
	ui.Column(c).FillWidth().Gap(theme.Space4).Children(func() {
		if u.busy {
			a.settingsNote(c, "正在读取或保存配置…", a.pal.Muted)
		}
		if !s.loaded && !u.busy && a.settingsAction(c, "bot-settings-retry", "重新读取", settingsNeutral, false).Label("重新读取 Bot 配置").Clicked() {
			a.loadBotSessionSettings(s)
		}
		// Keep the parent mounted during loading, so freshly loaded cards have
		// stable identities and can enter without animating subsequent edits.
		ui.Column(c.Key("bot-settings-sections")).FillWidth().Gap(theme.Space4).Disabled(u.busy).Children(func() {
			if !s.loaded {
				return
			}
			a.botSettingsSection(c, "identity", 0, func() { a.teamAvatarPickerPresentation(c, u, true, ch.AvatarState()) })
			a.botSettingsSection(c, "profile", 1, func() {
				a.settingsListSection(c, "资料", func() {
					a.settingsGroupedRow(c, func() { a.teamField(c, "Bot 名称", &u.draft.Name, "") })
					a.settingsGroupedRow(c, func() { a.teamField(c, "职责头衔（选填）", &u.draft.RoleTitle, "例如：前端工程师") })
				})
			})
			a.botSettingsSection(c, "model", 2, func() {
				a.settingsListSection(c, "模型", func() {
					a.settingsGroupedRow(c, func() { a.teamModelPickerFor(c, u) })
				})
			})
			a.botSettingsSection(c, "folder", 3, func() {
				a.settingsListSection(c, "工作文件夹", func() {
					a.settingsGroupedRow(c, func() {
						a.teamProjectRootField(c, &u.draft.ProjectRoot, s.original.Contexts > 0)
					})
				})
			})
			a.botSettingsSection(c, "instructions", 4, func() {
				a.settingsListSection(c, "说明", func() {
					a.settingsGroupedRow(c, func() {
						input := ui.TextArea(c, &u.draft.Instructions).Label("Bot 角色说明").Placeholder("描述职责、工作方式和交付要求").FillWidth().Height(theme.SettingsHeaderHeight * 2)
						protectIMEEscape(input)
					})
				})
			})
			a.botSettingsSection(c, "role", 5, func() {
				a.settingsListSection(c, "团队角色", func() {
					a.settingsGroupedRow(c, func() {
						ui.Column(c).FillWidth().Gap(theme.Space2).Children(func() {
							a.settingsSegmentWithMotion(c, &u.role, true, &u.roleMotion, "普通 Bot", "Main")
							if s.onlyMain {
								a.settingsNote(c, "团队至少需要一个 Main；请先将其他 Bot 设为 Main。", a.pal.Muted)
							}
						})
					})
				})
			})
			a.botSettingsSection(c, "privacy", 6, func() {
				a.settingsListSection(c, "私密与密钥", func() {
					isMain := u.role == 1
					if isMain && u.draft.Private {
						u.draft.Private = false
					}
					hint := "启用后隔离此 Bot 目录，其他成员不可读写"
					if isMain {
						hint = "普通成员可启用应用层目录保护。Pilot 会检查真实路径；此设置不提供操作系统沙箱。"
					}
					a.settingsRow(c, "私密 Bot", hint, func() {
						a.settingsSwitch(c, &u.draft.Private, "切换私密 Bot", isMain)
					})
					a.botSessionSettingsLink(c, "bot-settings-secrets", "管理团队密钥库", &s.linkRefocus, func() {
						a.settingsTab, a.settingsOpen = "secrets", true
					})
				})
			})
			a.botSettingsSection(c, "capabilities", 7, func() {
				a.settingsListSection(c, "能力", func() {
					a.botSessionSettingsLink(c, "bot-settings-capabilities", "管理 Bot 能力", &s.linkRefocus, func() {
						epoch := ch.BotSettingsEpoch()
						a.openBotCapabilitiesFromChat(ch, s.original, s.capabilitySaved)
						if a.teamUI.capabilityReturnChat == ch {
							a.teamUI.capabilityReturnFocus = func() {
								if ch.BotSettingsEpoch() == epoch {
									s.linkRefocus = "bot-settings-capabilities"
								}
							}
						}
					})
				})
			})
			if ch.CanBotMemory() {
				a.botSettingsSection(c, "memory", 6, func() {
					a.settingsListSection(c, "记忆", func() {
						a.botSessionSettingsLink(c, "bot-settings-memory", "管理 Bot 的记忆", &s.linkRefocus, ch.OpenBotMemory)
					})
				})
			}
			if ch.CanBotAutomations() {
				a.botSettingsSection(c, "automation", 7, func() {
					a.settingsListSection(c, "定时任务", func() {
						a.botSessionSettingsLink(c, "bot-settings-automation", "管理 Bot 定时任务", &s.linkRefocus, func() {
							epoch := ch.BotSettingsEpoch()
							ch.OpenBotAutomations()
							if a.teamUI.automationReturnChat == ch {
								a.teamUI.automationReturnFocus = func() {
									if ch.BotSettingsEpoch() == epoch {
										s.linkRefocus = "bot-settings-automation"
									}
								}
							}
						})
					})
				})
			}
		})
	})
}

// Card link states: transparent default, neutral hover and press, native focus;
// its containing form disables navigation while saving or loading.
func (a *App) botSessionSettingsLink(c *ui.Context, key, label string, refocus *string, action func()) {
	b := ui.ButtonBase(c.Key(key)).Label(label).FillWidth().MinHeight(theme.SettingsControlHeight).
		PaddingX(theme.Space3).Gap(theme.Space2).Radius(theme.RadiusInput).AlignItems(ui.Center)
	listRowFeedback(c, b, a.pal, false)
	if *refocus == key {
		b.Focus().ScrollIntoView()
		*refocus = ""
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(theme.FontSecondary).TextColor(a.pal.Text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
		ui.Icon(c, icons.ChevronRight).Size(theme.IconSmall, theme.IconSmall).Shrink(0).TextColor(a.pal.Muted)
	})
	if b.Clicked() {
		action()
	}
}

func (a *App) botSessionSettingsFooter(c *ui.Context, ch *chat.Chat, s *botSessionSettings) {
	u := &s.form
	if u.err != "" {
		a.settingsNote(c, u.err, a.pal.Danger).Label("Bot 配置错误")
	}
	if !s.loaded {
		return
	}
	if s.dirty() && u.err == "" {
		a.settingsNote(c, "有未保存的修改", a.pal.Muted).Label("Bot 配置未保存")
	}
	ui.Row(c).FillWidth().Gap(theme.Space2).Children(func() {
		ui.Spacer(c)
		if a.settingsAction(c, "bot-settings-cancel", "取消", settingsNeutral, u.busy).Label("取消 Bot 配置").Clicked() {
			s.loaded = false
			u.avatarOpen, u.modelOpen, u.modelQuery = false, false, ""
			ch.BackFromBotSettings()
		}
		if a.settingsAction(c, "bot-settings-save", "保存", settingsPrimary, u.busy || u.actor == "" || !s.dirty() || s.onlyMain && u.role != 1).Label("保存 Bot 配置").Clicked() {
			a.saveBotSessionSettings(ch, s, true)
		}
	})
}
