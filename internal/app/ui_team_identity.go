package app

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"

	"sable/internal/business"
	"sable/internal/chat"
	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/protocol"
	"sable/internal/team"
	"sable/internal/theme"
	"sable/internal/whale"
)

func teamLook(b team.Bot) whale.Look {
	look, ok := whale.NormalizeLook(whale.Look{Shape: b.AvatarShape, Color: b.AvatarColor})
	if !ok {
		return whale.Look{}
	}
	return look
}

func teamWhaleState(b team.Bot) whale.State {
	switch b.RunState {
	case "running", "cancelling":
		return whale.Working
	case "accepted", "interrupted", "needs_attention":
		return whale.Waiting
	case "failed":
		return whale.Alert
	default:
		return whale.Idle
	}
}

// Read-only identity: activity animates even when the surrounding page is
// busy; hover feedback is available only while the page can accept input.
func (a *App) teamContextAvatar(c *ui.Context, bot team.Bot, busy bool) {
	if bot.ID == "" {
		return
	}
	state, status := teamBotActivity(bot, a.teamBotSignals())
	whale.View(c, whale.Options{Look: teamLook(bot), Size: theme.BotAvatarSize, State: state,
		Motion: a.botMotion, Live: true, Pet: !busy, ID: bot.Team + "\x00" + bot.ID,
		Label: "Bot 状态：" + bot.Name + "，" + status})
}

type teamBotKey struct{ team, bot string }
type teamBotSignals struct {
	pending, unresolved, active *chat.Chat
}

// A directory lookup may finish after the user has navigated elsewhere.
// Retain the selected pane and team subpage as the routing origin.
type teamNavigationOrigin struct {
	nav, group, capability, automation string
	chat, secondary                    *chat.Chat
	split                              bool
	routeDepth                         int
	teamID                             string
	goal, handoff                      bool
	tab                                int
	epoch                              uint64
	runPage                            *teamRunPage
	goalArchive                        *teamGoalArchive
}

func (a *App) teamNavigationOrigin() teamNavigationOrigin {
	u := &a.teamUI
	return teamNavigationOrigin{nav: a.nav, group: u.groupOpen, capability: u.capabilityBot, automation: u.automationBot,
		chat: a.chat, secondary: a.chats[1], split: a.split, routeDepth: u.routes.Len(), teamID: u.teamID,
		goal: u.goalOpen, handoff: u.handoffOpen, tab: u.tab, epoch: u.routes.Epoch(), runPage: u.runPage, goalArchive: u.goalArchive}
}

func (o teamNavigationOrigin) current(a *App) bool {
	return o == a.teamNavigationOrigin()
}

// A directory read publishes its destination roster before success runs.
// That expected team change must not look like unrelated user navigation.
func (o teamNavigationOrigin) currentAfterTeamRead(a *App, destination string) bool {
	current := a.teamNavigationOrigin()
	if current.teamID == destination {
		current.teamID = o.teamID
	}
	return o == current
}

// Collect once per surface, not once per row, so large rosters do not scan all
// open conversations repeatedly. Prompts may belong to any Bot context.
func (a *App) teamBotSignals() map[teamBotKey]teamBotSignals {
	var signals map[teamBotKey]teamBotSignals
	prefer := func(ch, old *chat.Chat) bool {
		return old == nil || ch == a.chat || (old != a.chat && ch.SessionID() < old.SessionID())
	}
	for ch := range a.rangeOpenChats {
		if ch == nil {
			continue
		}
		_, live := ch.LiveAvatarActivity()
		waiting := ch.AwaitingUser()
		unresolved := ch.AwaitingRunReconciliation()
		if !live && !waiting && !unresolved {
			continue
		}
		teamID, botID := ch.TeamIdentity()
		if teamID != "" && botID != "" {
			if signals == nil {
				signals = make(map[teamBotKey]teamBotSignals)
			}
			key := teamBotKey{teamID, botID}
			value := signals[key]
			if waiting && prefer(ch, value.pending) {
				value.pending = ch
			}
			if unresolved && prefer(ch, value.unresolved) {
				value.unresolved = ch
			}
			if live && prefer(ch, value.active) {
				value.active = ch
			}
			signals[key] = value
		}
	}
	return signals
}

// Live permission/question prompts take precedence over persisted run status.
func teamBotActivity(b team.Bot, signals map[teamBotKey]teamBotSignals) (whale.State, string) {
	signal := signals[teamBotKey{b.Team, b.ID}]
	if signal.pending != nil {
		return whale.Alert, "等待处理"
	}
	if signal.unresolved != nil {
		return whale.Waiting, "结果待确认"
	}
	// Keep an unresolved run from another context visible, but let a newer
	// live run in the same context supersede a stale roster snapshot.
	unresolvedElsewhere := (b.RunState == "interrupted" || b.RunState == "needs_attention") &&
		(b.RunContext == "" || signal.active == nil || signal.active.TeamContextID() != b.RunContext)
	if !unresolvedElsewhere && signal.active != nil {
		if state, ok := signal.active.LiveAvatarActivity(); ok {
			labels := map[whale.State]string{whale.Thinking: "正在思考", whale.Searching: "正在查找", whale.Working: "运行中", whale.Sending: "正在协作", whale.Waiting: "等待运行"}
			if label, found := labels[state]; found {
				return state, label
			}
		}
	}
	return teamWhaleState(b), botState(b)
}

// Resolve the target at activation time: a prompt may have disappeared since
// the row or search result was rendered.
func (a *App) openTeamBotFromDirectory(b team.Bot) {
	if a.teamUI.busy || a.sessionManager == nil {
		return
	}
	signal := a.teamBotSignals()[teamBotKey{b.Team, b.ID}]
	target := signal.pending
	if target == nil {
		target = signal.unresolved
	}
	if target != nil {
		a.showExistingOrManagedSession(target)
		return
	}
	// Search results can outlive a roster refresh; use the current status at
	// activation time, then verify it again when loading the context.
	for _, current := range a.teamUI.bots {
		if current.Team == b.Team && current.ID == b.ID {
			b = current
			break
		}
	}
	if (b.RunState == "interrupted" || b.RunState == "needs_attention") && b.RunContext != "" && a.teamUI.actor != "" && a.teamUI.teamID == b.Team {
		a.openUnresolvedBotContext(b)
		return
	}
	a.openTeamBot(b)
}

// A persisted warning can refer to a context that has not been opened since
// startup. Resolve it through Main's existing read permissions before routing.
func (a *App) openUnresolvedBotContext(b team.Bot) {
	actor := a.teamUI.actor
	origin := a.teamNavigationOrigin()
	var current team.Bot
	var binding team.Context
	var run team.Run
	a.teamReadJob(b.Team, func(ctx context.Context, s *team.Store) error {
		var err error
		current, err = s.Bot(ctx, b.Team, b.ID)
		if err != nil || (current.RunState != "interrupted" && current.RunState != "needs_attention") || current.RunContext == "" {
			return err
		}
		binding, err = s.ContextBinding(ctx, b.Team, actor, current.RunContext)
		if err == nil {
			run, err = s.LatestContextRun(ctx, b.Team, actor, current.RunContext)
		}
		return err
	}, func() {
		if !origin.current(a) {
			return
		}
		live := a.teamBotSignals()[teamBotKey{b.Team, b.ID}]
		if live.pending != nil || live.unresolved != nil {
			a.openTeamBotFromDirectory(current)
			return
		}
		if binding.ID == "" || (run.State != "interrupted" && run.State != "needs_attention") {
			a.openTeamBot(current)
			return
		}
		conversationActor := actor
		if binding.Kind == "direct" && binding.AutomationTask == "" {
			conversationActor = binding.Bot
		}
		ch, err := a.sessionManager.OpenTeam(binding, conversationActor, run)
		if err != nil {
			a.teamUI.err = err.Error()
			return
		}
		if binding.Kind == "direct" {
			a.attachBotSessionSettings(ch, binding.Team, binding.Bot)
		}
		ch.SetTeamMainActor(binding.Team, actor)
		a.showExistingOrManagedSession(ch)
	})
}

// Real Bot identities remain reachable in the collapsed sidebar. State matrix:
// default clear; hover/press shared feedback; native focus; selected Press plus
// checkmark/Checked; busy disabled. Run state is also spoken and in the tooltip.
func (a *App) teamIdentityRail(c *ui.Context) {
	if len(a.teamUI.bots) == 0 {
		return
	}
	teamID, botID := "", ""
	if a.chat != nil {
		teamID, botID = a.chat.TeamIdentity()
	}
	pending := a.teamBotSignals()
	ui.Scroll(c.Key("team-identity-rail")).FillWidth().MaxHeight(theme.SidebarSearchHeight / 2).Shrink(0).Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Gap(theme.Space1).Children(func() {
			for _, b := range a.teamUI.bots {
				state, status := teamBotActivity(b, pending)
				selected := a.chat != nil && a.nav == "chat" && teamID == b.Team && botID == b.ID && a.chat.IsPersonalBotConversation()
				label := "Bot " + b.Name + "，" + status
				if b.Role == "main" {
					label += "，Main"
				}
				row := ui.ButtonBase(c.Key("team-rail-"+b.ID)).Size(theme.SidebarRailRow, theme.SidebarRailRow).
					Radius(theme.RadiusControl).Center().Shrink(0).Label(label).Tooltip(label).Checked(selected).Disabled(a.teamUI.busy)
				listRowFeedback(c, row, a.pal, selected)
				row.Children(func() {
					whale.View(c, whale.Options{Look: teamLook(b), Size: theme.SidebarRailAvatar, State: state, Motion: a.botMotion, Live: true, Pet: !a.teamUI.busy, ID: b.Team + "\x00" + b.ID})
					if selected {
						ui.Box(c).Absolute().Right(0).Bottom(0).Size(theme.IconSmall, theme.IconSmall).
							Radius(theme.RadiusPill).Background(a.pal.Sidebar).Center().Children(func() {
							ui.Icon(c, iconBotSelected).Size(theme.IconSmall, theme.IconSmall).TextColor(a.pal.Text)
						})
					}
				})
				if row.Clicked() {
					a.openTeamBot(b)
				}
			}
		})
	})
}

// Both popovers edit a retained form draft; Escape/outside closes the picker,
// Cancel discards the form, Save alone persists through revision/ACL checks.
func teamPickerHeight(c *ui.Context, anchor ui.Element) float32 {
	_, height := c.Size()
	r := anchor.Bounds()
	// Attachment flips above when needed; content must fit on that side.
	return max(theme.ControlHeightRow, max(r.Y, height-r.Y-r.H)-theme.Space3*2)
}

func (a *App) teamAvatarPicker(c *ui.Context) { a.teamAvatarPickerFor(c, &a.teamUI) }

func (a *App) teamAvatarPickerFor(c *ui.Context, u *teamUIState) {
	state := a.teamDraftAvatarState(u)
	a.teamAvatarPickerPresentation(c, u, false, state)
}

// A form's configuration stays frozen as an editable draft, while its status
// follows the freshly loaded roster. Copies and new identities have not run.
func (a *App) teamDraftAvatarState(u *teamUIState) whale.State {
	if u.mode != "edit" {
		return whale.Idle
	}
	bot := u.draft
	if u.loaded {
		found := false
		for _, current := range u.bots {
			if current.Team == bot.Team && current.ID == bot.ID {
				bot, found = current, true
				break
			}
		}
		if !found {
			return whale.Idle
		}
	}
	state, _ := teamBotActivity(bot, a.teamBotSignals())
	return state
}

// The session editor uses a larger identity header while sharing the same
// picker and state matrix as the team form.
func (a *App) teamAvatarPickerPresentation(c *ui.Context, u *teamUIState, identity bool, state whale.State) {
	look := teamLook(u.draft)
	anchor := ui.ButtonBase(c.Key("team-avatar")).PaddingX(theme.Space3).
		Gap(theme.Space2).Radius(theme.RadiusInput).AlignItems(ui.Center).Label("编辑 Bot 形象").Disabled(u.busy)
	if identity {
		anchor.FillWidth().MinHeight(theme.DetailAvatarSize + theme.Space2*2)
	} else {
		anchor.Height(theme.ControlHeightPill)
	}
	listRowFeedback(c, anchor, a.pal, u.avatarOpen)
	anchor.Children(func() {
		if identity {
			whale.View(c, whale.Options{Size: theme.DetailAvatarSize, Look: look, State: state, Motion: a.botMotion, Live: true, Pet: !u.busy, ID: u.draft.Team + "\x00" + u.draft.ID})
			ui.Column(c).Grow(1).MinWidth(0).Gap(theme.Space1).Children(func() {
				ui.Text(c, u.draft.Name).FontSize(theme.FontTitle).FontWeight(theme.WeightMedium).TextColor(a.pal.Text).SingleLine().Ellipsis("…")
				role := "普通 Bot · 编辑形象"
				if u.role == 1 {
					role = "Main · 编辑形象"
				}
				ui.Text(c, role).FontSize(theme.FontCaption).TextColor(a.pal.Muted).SingleLine().Ellipsis("…")
			})
		} else {
			whale.View(c, whale.Options{Size: theme.BotAvatarSize, Look: look, State: state, Motion: a.botMotion, Live: true, Pet: !u.busy, ID: u.draft.Team + "\x00" + u.draft.ID})
			ui.Text(c, "编辑形象").FontSize(theme.FontBody).TextColor(a.pal.Text)
		}
	})
	if anchor.Clicked() {
		u.avatarOpen, u.modelOpen = !u.avatarOpen, false
	}
	ui.PopoverBase(c.Key("team-avatar-picker"), anchor, &u.avatarOpen, func(panel ui.Element) {
		height := teamPickerHeight(c, anchor)
		popoverSurface(c, panel, -theme.Space1).Width(theme.CharacterPickerWidth).MaxHeight(height).Padding(theme.Space3).Label("Bot 形象选择器")
		ui.Scroll(c.Key("team-avatar-scroll")).FillWidth().MaxHeight(height - theme.Space3*2).Children(func() {
			a.characterPicker(c, look, func(next whale.Look) { u.draft.AvatarShape, u.draft.AvatarColor = next.Shape, next.Color })
		})
	})
}

type teamModelChoice struct{ id, name, display, provider string }

func (a *App) teamProviderDisplayName(id string) string {
	for _, p := range a.channelProviders {
		if p.ID == id && strings.TrimSpace(p.Name) != "" {
			return p.Name
		}
	}
	for _, p := range a.channelPresets {
		if p.ID == id && strings.TrimSpace(p.Name) != "" {
			return p.Name
		}
	}
	if id == "" {
		return "其他"
	}
	return id
}

// Keep provider order stable, even when the catalog interleaves providers.
// The default choice is real (an empty model ID), not a fabricated model.
func (a *App) teamModelChoices(models []protocol.ModelInfo, query string) []teamModelChoice {
	query = strings.ToLower(strings.TrimSpace(query))
	filter := business.NewModelQuery(query)
	var out []teamModelChoice
	if query == "" || query == "default" || strings.Contains("默认模型", query) {
		out = append(out, teamModelChoice{name: "默认模型", display: "默认模型"})
	}
	groups := map[string][]teamModelChoice{}
	var order []string
	for _, m := range models {
		if strings.TrimSpace(m.ID) == "" {
			continue
		}
		if !filter.Matches(m.ID, m.Name, m.Provider, a.teamProviderDisplayName(m.Provider)) {
			continue
		}
		provider := strings.TrimSpace(m.Provider)
		if provider == "" {
			provider = "其他"
		}
		if _, ok := groups[provider]; !ok {
			order = append(order, provider)
		}
		name := m.Name
		if name == "" {
			name = m.ID
		}
		groups[provider] = append(groups[provider], teamModelChoice{id: m.ID, name: name + " · " + m.ID, display: name, provider: provider})
	}
	for _, provider := range order {
		out = append(out, groups[provider]...)
	}
	return out
}

// Each opening starts at the current model's provider, or the first provider
// if the model is unset or no longer in the catalog. Search exposes all hits.
func teamModelDefaultGroup(u *teamUIState, choices []teamModelChoice) string {
	first, current := "", ""
	for _, choice := range choices {
		if choice.provider == "" {
			continue
		}
		if first == "" {
			first = choice.provider
		}
		if choice.id == u.draft.Model {
			current = choice.provider
		}
	}
	if current == "" {
		current = first
	}
	return current
}

func teamModelGroupOpen(u *teamUIState, defaultGroup, provider, query string) bool {
	if strings.TrimSpace(query) != "" {
		return true
	}
	if open, ok := u.modelGroups[provider]; ok {
		return open
	}
	return provider == defaultGroup
}

func (a *App) teamModelVisibleChoices(u *teamUIState, query string) []teamModelChoice {
	choices := a.teamModelChoices(a.channelModels, query)
	defaultGroup := teamModelDefaultGroup(u, choices)
	visible := make([]teamModelChoice, 0, len(choices))
	for _, choice := range choices {
		if choice.provider == "" || teamModelGroupOpen(u, defaultGroup, choice.provider, query) {
			visible = append(visible, choice)
		}
	}
	return visible
}

// The search keeps keyboard focus while arrows move an accessible highlight.
// Enter chooses only a visible result; no-result Enter cannot leak to chat.
func (a *App) teamModelSearchKey(u *teamUIState, k ui.TextKey) bool {
	if k.Mods != 0 || (k.Key != ui.KeyUp && k.Key != ui.KeyDown && k.Key != ui.KeyEnter) {
		return false
	}
	choices := a.teamModelVisibleChoices(u, k.Text())
	if a.channelLoading || u.busy || len(choices) == 0 {
		return true
	}
	index := -1
	if u.modelHighlighted {
		for i, item := range choices {
			if item.id == u.modelHighlight {
				index = i
				break
			}
		}
	}
	switch k.Key {
	case ui.KeyDown:
		index = (index + 1) % len(choices)
	case ui.KeyUp:
		if index <= 0 {
			index = len(choices) - 1
		} else {
			index--
		}
	case ui.KeyEnter:
		if u.modelHighlighted && index < 0 {
			// The catalog may have changed since the user moved the highlight.
			// Never retarget Enter to an unrelated remaining model.
			return true
		}
		if index < 0 && strings.TrimSpace(k.Text()) == "" {
			// An untouched search should not silently switch to the default.
			for i, item := range choices {
				if item.id == u.draft.Model {
					index = i
					break
				}
			}
			if index < 0 {
				return true
			}
		}
		u.modelChosen, u.modelChoicePending = choices[max(index, 0)].id, true
		return true
	}
	u.modelHighlight, u.modelHighlighted, u.modelReveal = choices[index].id, true, true
	return true
}

// Models come from the existing authenticated sidecar catalog. Missing saved
// IDs stay visible and are never silently replaced. No prompt is sent here.
// Rows: hover/press kit, native focus, selected Checked/check, loading disabled.
func (a *App) teamModelPicker(c *ui.Context) { a.teamModelPickerFor(c, &a.teamUI) }

func (a *App) teamModelPickerFor(c *ui.Context, u *teamUIState) {
	a.teamModelPickerPresentation(c, u, false, "", nil, nil)
}

// The detail variant shares the same model catalog and picker as the editor.
// Its caller owns opening and committing so it can revalidate the Bot revision.
func (a *App) teamModelPickerPresentation(c *ui.Context, u *teamUIState, detail bool, currentModel string, open func(), selectModel func(string)) ui.Element {
	model := u.draft.Model
	if detail {
		model = currentModel
	}
	label, title, subtitle := "默认模型", "默认模型", "跟随默认配置"
	found := model == ""
	for _, m := range a.channelModels {
		if model != "" && m.ID == model {
			name := m.Name
			if strings.TrimSpace(name) == "" {
				name = m.ID
			}
			label, title, subtitle, found = name+" · "+m.ID, name, a.teamProviderDisplayName(m.Provider), true
		}
	}
	if !found {
		label, title, subtitle = model+"（当前目录中不可用）", model, "当前目录中不可用"
	}
	key, accessible := "team-model", "选择 Bot 模型"
	if detail {
		key, accessible = "detail-bot-model-picker", "编辑 Bot 模型配置"
	}
	anchor := ui.ButtonBase(c.Key(key)).FillWidth().PaddingX(theme.Space3).
		Gap(theme.Space2).AlignItems(ui.Center).Radius(theme.RadiusInput).Label(accessible).Tooltip(label).Disabled(u.busy).
		Role(ui.RolePopUpButton).Expanded(u.modelOpen)
	if detail {
		anchor.MinHeight(theme.DetailModelHeight).Border(theme.BorderHairline, a.pal.Hairline)
		a.settingsControlFeedback(c, anchor, a.pal.Card, u.modelOpen, u.busy)
	} else {
		anchor.Height(theme.ControlHeightRow)
		listRowFeedback(c, anchor, a.pal, u.modelOpen)
	}
	anchor.Children(func() {
		if detail {
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(theme.SpaceHalf).Children(func() {
				ui.Text(c, title).FontSize(theme.FontBody).TextColor(a.pal.Text).SingleLine().Ellipsis("…")
				ui.Text(c, subtitle).FontSize(theme.FontCaption).TextColor(a.pal.Muted).SingleLine().Ellipsis("…")
			})
		} else {
			ui.Text(c, label).FontSize(theme.FontBody).TextColor(a.pal.Text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
		}
		arrow := ui.Icon(c, icons.ChevronDown).Size(theme.IconSmall, theme.IconSmall).Shrink(0).TextColor(a.pal.Muted)
		angle := float32(0)
		if u.modelOpen {
			angle = 180
		}
		arrow.Rotate(components.Rotation(c, arrow, "angle", angle))
	})
	if u.modelRefocus && !u.busy {
		anchor.Focus()
		u.modelRefocus = false
	}
	if anchor.Clicked() {
		if open != nil {
			open()
		} else {
			if !u.modelOpen {
				u.modelHighlighted, u.modelChoicePending, u.modelQuery, u.modelGroups = false, false, "", nil
			}
			u.modelOpen, u.avatarOpen = !u.modelOpen, false
		}
	}
	commit := func(id string) {
		u.modelOpen, u.modelRefocus, u.modelHighlighted = false, true, false
		if selectModel != nil {
			selectModel(id)
		} else {
			u.draft.Model = id
		}
	}
	ui.PopoverBase(c.Key("team-model-picker"), anchor, &u.modelOpen, func(panel ui.Element) {
		width, _ := c.Size()
		height := teamPickerHeight(c, anchor)
		menuWidth := min(theme.SettingsDefaultModelMenuWidth, width-theme.Space6*2)
		if detail && anchor.Bounds().W > 0 {
			menuWidth = min(menuWidth, anchor.Bounds().W)
		}
		a.settingsMenuSurface(c, panel)
		panel.Width(menuWidth).MaxHeight(height).
			Padding(theme.Space3).Gap(theme.Space2).Label("Bot 模型选择器")
		search := ui.TextInput(c, &u.modelQuery).Label("搜索 Bot 模型").Placeholder("搜索模型或厂商").FillWidth().AutoFocus()
		search.OnTextKey(func(k ui.TextKey) bool { return a.teamModelSearchKey(u, k) })
		if search.Changed() {
			u.modelHighlighted, u.modelReveal = false, false
		}
		if a.channelModelsError != "" {
			a.settingsNote(c, a.channelModelsError, a.pal.Danger)
		}
		if a.settingsAction(c, "team-model-refresh", "刷新模型目录", settingsNeutral, a.channelLoading).
			Label("刷新 Bot 模型目录").KeepFocus().Clicked() {
			a.refreshModels()
		}
		if a.channelLoading {
			a.settingsNote(c, "正在加载模型…", a.pal.Muted)
		}
		choices := a.teamModelChoices(a.channelModels, u.modelQuery)
		defaultGroup := teamModelDefaultGroup(u, choices)
		ui.Scroll(c.Key("team-model-list")).FillWidth().Grow(1).MinHeight(0).MaxHeight(min(theme.SidebarSearchHeight, height/2)).Children(func() {
			provider := ""
			groupOpen := true
			for _, item := range choices {
				if item.provider != "" && item.provider != provider {
					provider = item.provider
					groupOpen = teamModelGroupOpen(u, defaultGroup, provider, u.modelQuery)
					name := a.teamProviderDisplayName(provider)
					if strings.TrimSpace(u.modelQuery) != "" {
						ui.Text(c, name).FontSize(theme.FontCaption).FontWeight(theme.WeightLabel).TextColor(a.pal.Muted).
							Padding(theme.Space1, theme.Space2).FillWidth().SingleLine().Ellipsis("…")
					} else {
						heading := ui.ButtonBase(c.Key("team-model-provider-"+provider)).FillWidth().MinHeight(theme.ControlHeightRow).
							Padding(theme.Space1, theme.Space2).Gap(theme.Space2).AlignItems(ui.Center).Radius(theme.RadiusInput).
							Label("模型厂商 " + name + " · " + provider).Expanded(groupOpen).Disabled(a.channelLoading || u.busy).KeepFocus()
						listRowFeedback(c, heading, a.pal, false)
						heading.Children(func() {
							angle := float32(-90)
							if groupOpen {
								angle = 0
							}
							arrow := ui.Icon(c, icons.ChevronDown).Size(theme.IconSmall, theme.IconSmall).Shrink(0).TextColor(a.pal.Muted)
							arrow.Rotate(components.Rotation(c, arrow, "angle", angle))
							ui.Text(c, name).FontSize(theme.FontCaption).FontWeight(theme.WeightLabel).TextColor(a.pal.Muted).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
						})
						if heading.Clicked() {
							if u.modelGroups == nil {
								u.modelGroups = make(map[string]bool)
							}
							u.modelGroups[provider] = !groupOpen
							u.modelHighlighted, u.modelReveal = false, false
						}
					}
				}
				if item.provider != "" && !groupOpen {
					continue
				}
				selected := u.draft.Model == item.id
				highlighted := u.modelHighlighted && u.modelHighlight == item.id
				row := ui.ButtonBase(c.Key("team-model-" + item.id)).FillWidth().MinHeight(theme.ControlHeightRow).Padding(theme.Space2).
					Gap(theme.Space2).AlignItems(ui.Center).Radius(theme.RadiusInput).Label("使用模型 " + item.name).Tooltip(item.id).
					Checked(selected).Disabled(a.channelLoading || u.busy).KeepFocus()
				listRowFeedback(c, row, a.pal, selected || highlighted)
				if highlighted {
					search.ActiveDescendant(row)
					if u.modelReveal {
						row.ScrollIntoView()
						u.modelReveal = false
					}
				}
				row.Children(func() {
					ui.Text(c, item.display).FontSize(theme.FontBody).TextColor(a.pal.Text).Grow(1).Basis(0).MinWidth(0).SingleLine().Ellipsis("…")
					if selected {
						ui.Icon(c, iconCheck).Label("当前模型").Size(theme.IconSmall, theme.IconSmall).Shrink(0).TextColor(a.pal.Text)
					}
				})
				if row.Clicked() {
					commit(item.id)
				}
			}
			if len(choices) == 0 && !a.channelLoading {
				a.settingsNote(c, "没有匹配的可用模型；可刷新目录或在设置中配置渠道。", a.pal.Muted)
			}
		})
		if panel.OverlayShortcut(0, ui.KeyEscape) {
			u.modelOpen, u.modelRefocus, u.modelChoicePending, u.modelHighlighted = false, true, false, false
			anchor.Focus()
		}
	})
	if u.modelChoicePending {
		id := u.modelChosen
		u.modelChoicePending = false
		commit(id)
	}
	return anchor
}
