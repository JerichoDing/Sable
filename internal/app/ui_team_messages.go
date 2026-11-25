package app

import (
	"context"
	"crypto/rand"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo/ui"

	"sable/internal/chat"
	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/team"
	"sable/internal/theme"
	"sable/internal/whale"
)

type groupComposer struct {
	text, request, attempted                                               string
	goalTitle, goalObjective, goalReason, goalID, goalRequest, goalAttempt string
	goalCancel                                                             bool
	handoffCancelID, handoffReason                                         string
	mentionDismissed                                                       string
	mentionHighlight                                                       int
	mentionCaret                                                           int
	mentionSetCaret                                                        bool
}

func (a *App) groupComposer() *groupComposer {
	u := &a.teamUI
	if u.groupComposers == nil {
		u.groupComposers = map[string]*groupComposer{}
	}
	key := u.teamID + "/" + u.groupOpen
	if u.groupComposers[key] == nil {
		u.groupComposers[key] = &groupComposer{}
	}
	return u.groupComposers[key]
}

func groupMentionToken(text string, caret int) (int, string, bool) {
	runes := []rune(text)
	caret = min(max(caret, 0), len(runes))
	for i := caret - 1; i >= 0; i-- {
		if runes[i] == '\n' {
			break
		}
		if runes[i] == '@' {
			if i > 0 && !unicode.IsSpace(runes[i-1]) && !strings.ContainsRune("（([,，", runes[i-1]) {
				return 0, "", false
			}
			q := string(runes[i+1 : caret])
			if strings.ContainsAny(q, " \t") && len(q) > 20 {
				return 0, "", false
			}
			return i, q, true
		}
	}
	return 0, "", false
}

func (a *App) teamGroupConversation(c *ui.Context) {
	u, draft := &a.teamUI, a.groupComposer()
	bots := make(map[string]team.Bot, len(u.bots))
	for _, b := range u.bots {
		bots[b.ID] = b
	}
	views := a.groupRunViews()
	name := "群聊"
	var currentGroup team.Group
	for _, g := range u.groups {
		if g.ID == u.groupOpen {
			currentGroup = g
			name = g.Name
			break
		}
	}
	root := ui.Column(c.Key("group-conversation")).Fill().Padding(topBar(c)+theme.Space3, pagePad, theme.Space3, pagePad).Gap(theme.Space3)
	root.Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(theme.Space2).Wrap().Children(func() {
			back := "返回群列表"
			if u.goalOpen || u.handoffOpen {
				back = "返回消息"
			} else if parent, ok := u.routes.Peek(); ok {
				if parent.nav == "chat" {
					back = "返回会话"
				} else if parent.groupOpen != "" {
					back = "返回上个群聊"
				}
			}
			if a.settingsAction(c, "group-back", back, settingsNeutral, u.busy).Clicked() {
				a.backFromGroupPage()
			}
			ui.Text(c, name).FontSize(theme.FontTitle).FontWeight(theme.WeightLabel).TextColor(a.pal.Text).Grow(1).MinWidth(120).SingleLine().Ellipsis("…").Tooltip(name)
			modeText := "Admin 统筹"
			if currentGroup.Mode == "everyone" {
				modeText = "全员发言"
			}
			ui.Text(c, modeText).FontSize(theme.FontCaption).TextColor(a.pal.Muted)
			if a.settingsAction(c, "group-config-inline", "群设置", settingsNeutral, u.busy || currentGroup.ID == "").Clicked() {
				u.groupDraft = currentGroup
				u.groupDraft.Members = slices.Clone(currentGroup.Members)
				u.groupMode, u.groupOpen, u.tab, u.err = "edit", "", 1, ""
			}
			if a.settingsAction(c, "group-refresh", "刷新投递", settingsNeutral, u.busy).Clicked() {
				a.wakeGroupDeliveries()
				a.refreshTeam()
			}
		})
		if strings.TrimSpace(currentGroup.Notice) != "" {
			ui.Row(c.Key("group-notice-banner")).FillWidth().Padding(theme.Space2, theme.Space3).Gap(theme.Space2).
				Radius(theme.RadiusInput).Background(a.pal.Inset).Border(theme.BorderHairline, a.pal.Hairline).
				AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icons.Pin).Size(theme.IconSmall, theme.IconSmall).TextColor(a.pal.AccentInk).Shrink(0)
				ui.Text(c, "群公告："+currentGroup.Notice).FontSize(theme.FontCaption).TextColor(a.pal.Muted).Grow(1).MinWidth(0).Wrap()
			})
		}
		ui.Row(c).FillWidth().Gap(theme.Space2).Wrap().Children(func() {
			for _, tab := range []struct {
				key, title, page string
				selected         bool
			}{
				{"group-messages", "消息", "messages", !u.goalOpen && !u.handoffOpen},
				{"group-goal", "群目标", "goal", u.goalOpen},
				{"group-handoffs", "协作交接", "handoff", u.handoffOpen},
			} {
				button := components.Button(c, components.ButtonOptions{
					Key:         tab.key,
					Label:       tab.title,
					AriaLabel:   tab.key,
					Description: tab.title,
					Variant:     components.VariantNeutral,
					Size:        components.SizeCompact,
					Selected:    tab.selected,
					Disabled:    u.busy,
					Sound:       a.clickAudioService(),
				}).PaddingX(theme.Space3)
				a.groupRouteRefocus(tab.key, button)
				a.teamRecordRefocus(tab.key, button)
				if button.Clicked() {
					a.selectGroupPage(tab.page)
				}
			}
		})
		if u.err != "" {
			a.settingsNote(c, u.err, a.pal.Danger).Label("群消息错误")
		}
		if u.deliveryErr != "" {
			a.settingsNote(c, u.deliveryErr, a.pal.Danger).Label("群投递错误")
		}
		if u.goalOpen {
			ui.Row(c).FillWidth().Justify(ui.Start).Children(func() {
				button := a.settingsAction(c, "group-goal-history", "历史目标", settingsNeutral, u.busy)
				a.teamRecordRefocus("group-goal-history", button)
				if button.Clicked() {
					a.openTeamGoalArchive("", "group-goal-history")
				}
			})
			a.teamGoalPanel(c)
			return
		}
		if u.handoffOpen {
			a.teamHandoffPanel(c)
			return
		}
		ui.Scroll(c.Key("group-message-log-" + u.groupOpen)).TrackScroll(a.teamPageScroll("messages")).Label("群消息记录").FillWidth().Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().Gap(theme.Space3).Children(func() {
				if len(u.groupPosts) == 0 && !u.busy && u.err == "" {
					hint := "发送消息开始协作。未点名时交给 Admin；@all 点名全部当前成员。"
					if currentGroup.Mode == "everyone" {
						hint = "发送消息开始协作。当前为「全员发言」模式：未点名时按顺序交给全体成员。"
					}
					a.settingsNote(c, hint, a.pal.Muted)
				}
				if u.groupHasOlder && len(u.groupPosts) > 0 {
					ui.Row(c).FillWidth().Justify(ui.Center).Children(func() {
						button := a.settingsAction(c, "group-load-older", "加载更早消息", settingsNeutral, u.busy)
						if button.Clicked() {
							a.loadOlderGroupPosts()
						}
					})
				}
				if u.groupOlderErr != "" {
					a.settingsNote(c, u.groupOlderErr, a.pal.Danger).Label("更早消息错误")
				}
				for _, post := range u.groupPosts {
					postView := ui.Column(c.Key(post.ID)).FillWidth().Padding(theme.Space3).Gap(theme.Space2).Radius(theme.RadiusCard).Background(a.pal.Card).Border(theme.BorderHairline, a.pal.Hairline).Children(func() {
						label := "你"
						if post.AuthorName != "" {
							label = post.AuthorName
						}
						body := post.Text
						if post.Kind == "goal" {
							label = "目标任务"
							switch {
							case strings.HasPrefix(post.Text, "[目标草案]"):
								body = "已请 Admin 制定目标计划。"
							case strings.HasPrefix(post.Text, "[目标阶段任务]"):
								body = "已安排成员执行阶段任务。"
							default:
								body = "已请 Admin 核对阶段结果和验收证据。"
							}
							body += " 在群目标中查看计划、阶段和证据。"
						}
						if post.Kind == "handoff" {
							label = "协作交接"
							body = "已将任务交给群成员；可在协作交接中查看来源、任务和进展。"
						}
						if post.Kind == "result" {
							label = "协作回传"
							body = "本批交接已结算，已安排请求者读取结果并继续原任务。"
						}
						a.settingsNote(c, label, a.pal.Muted)
						ui.Text(c, body).FontSize(theme.FontBody).TextColor(a.pal.Text).Wrap()
						if post.Goal != "" {
							key := "group-post-goal-" + post.ID
							button := a.settingsAction(c, key, "查看关联目标", settingsNeutral, u.busy)
							a.teamRecordRefocus(key, button)
							if button.Clicked() {
								a.openTeamGoalArchive(post.Goal, key)
							}
						}
						for _, d := range post.Deliveries {
							state := groupDeliveryLabel(d, views)
							ui.Row(c.Key(d.ID)).FillWidth().Wrap().AlignItems(ui.Center).Gap(theme.Space2).Children(func() {
								bot := bots[d.Bot]
								whale.View(c, whale.Options{Look: teamLook(bot), Size: theme.SessionAvatarSize, State: groupDeliveryAvatarState(d, views), Motion: a.botMotion, Live: true, Pet: true, ID: d.Team + "\x00" + d.Bot})
								ui.Text(c, d.Name+" · "+state).FontSize(theme.FontSecondary).TextColor(a.pal.Text).Grow(1).MinWidth(140).Wrap()
								button := a.settingsAction(c, "group-result-"+d.ID, teamRunActionLabel(d.Outcome, "查看会话"), settingsNeutral, u.busy || d.Run == "" || a.sessionManager == nil)
								a.teamRecordRefocus("group-result-"+d.ID, button)
								if button.Clicked() {
									a.openGroupDelivery(d, "group-result-"+d.ID)
								}
							})
							if d.Reason != "" {
								a.settingsNote(c, d.Reason, a.pal.Muted)
							}
							if len(d.Messages) > 0 {
								a.settingsNote(c, fmt.Sprintf("已保存 %d 条会话记录引用", len(d.Messages)), a.pal.Muted)
							}
						}
					})
					if u.groupAnchor == post.ID && !u.busy {
						// Keep the post that was on top before paging back in view.
						postView.ScrollIntoView()
						u.groupAnchor = ""
					}
				}
			})
		})
		a.groupActivityDock(c)
		a.settingsNote(c, "@完整成员名称 点名（输入 @ 自动提示成员）；未点名按群模式投递。先显示最近 50 条，可在顶部加载更早消息。", a.pal.Muted)
		a.groupComposerBar(c, currentGroup, draft)
	})
	if !u.busy && root.OverlayShortcut(0, ui.KeyEscape) {
		a.escapeGroupPage()
	}
}

func (a *App) groupComposerBar(c *ui.Context, g team.Group, draft *groupComposer) {
	u := &a.teamUI
	var memberNames []string
	for _, id := range g.Members {
		for _, b := range u.bots {
			if b.ID == id {
				memberNames = append(memberNames, b.Name)
				break
			}
		}
	}
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(theme.Space2).Children(func() {
		input := ui.TextInput(c, &draft.text).Label("群消息输入").Placeholder("输入消息，或 @成员名称 / @all…").Grow(1).Disabled(u.busy)
		protectIMEEscape(input)
		if draft.mentionSetCaret {
			input.SetTextSelection(draft.mentionCaret, draft.mentionCaret)
			input.Focus()
			draft.mentionSetCaret = false
		}
		if u.groupComposerRefocus && !u.busy {
			input.Focus()
			u.groupComposerRefocus = false
		}
		selStart, selEnd := input.TextSelection()
		startIdx, query, hasMention := groupMentionToken(draft.text, selEnd)
		var candidates []string
		if hasMention && selStart == selEnd {
			q := strings.ToLower(query)
			if q == "" || strings.Contains("all", q) || strings.Contains("全体", q) {
				candidates = append(candidates, "all")
			}
			for _, mName := range memberNames {
				if q == "" || strings.Contains(strings.ToLower(mName), q) {
					candidates = append(candidates, mName)
				}
			}
		}
		key := fmt.Sprintf("%s:%d", draft.text, selEnd)
		openMention := input.Focused() && len(candidates) > 0 && draft.mentionDismissed != key
		applyCandidate := func(cand string) {
			runes := []rune(draft.text)
			ins := "@" + cand + " "
			draft.text = string(runes[:startIdx]) + ins + string(runes[min(selEnd, len(runes)):])
			draft.mentionCaret = startIdx + len([]rune(ins))
			draft.mentionSetCaret = true
			draft.mentionHighlight = 0
		}
		mentionHandledEnter := false
		if input.Composing() {
			input.OnTextKey(nil)
		} else if openMention {
			input.OnTextKey(func(k ui.TextKey) bool {
				if k.Mods != 0 || len(candidates) == 0 {
					return false
				}
				switch k.Key {
				case ui.KeyDown:
					draft.mentionHighlight = (draft.mentionHighlight + 1) % len(candidates)
					return true
				case ui.KeyUp:
					draft.mentionHighlight = (draft.mentionHighlight - 1 + len(candidates)) % len(candidates)
					return true
				case ui.KeyEnter, ui.KeyTab:
					applyCandidate(candidates[draft.mentionHighlight%len(candidates)])
					mentionHandledEnter = true
					return true
				case ui.KeyEscape:
					draft.mentionDismissed = key
					return true
				}
				return false
			})
		} else {
			input.OnTextKey(nil)
		}
		ui.PopoverBase(c.Key("group-mentions"), input, &openMention, func(panel ui.Element) {
			panel.AttachTo(input, ui.AnchorTopStart, ui.AnchorBottomStart).Margin(0, 0, theme.Space1+theme.SpaceHalf, 0).MinWidth(220)
			popoverSurface(c, panel, theme.Space1).Label("群成员点名候选")
			ui.Scroll(c.Key("gm-list")).FillWidth().MaxHeight(theme.ProviderMenuMaxHeight).Children(func() {
				for i, cand := range candidates {
					cand := cand
					label := "@" + cand
					if cand == "all" {
						label = "@all · 全体群成员"
					}
					row := ui.ButtonBase(c.Key("gm-" + cand)).FillWidth().Height(theme.ControlHeightRow).PaddingX(theme.Space2).Radius(theme.RadiusChip).
						AlignItems(ui.Center).KeepFocus().FocusRing(false).Label(label)
					if row.Hovered() {
						draft.mentionHighlight = i
					}
					if row.Hovered() || i == draft.mentionHighlight%max(1, len(candidates)) {
						row.Background(a.pal.Press)
					}
					row.Children(func() {
						ui.Text(c, label).FontSize(theme.FontSecondary).TextColor(a.pal.Text).SingleLine().Ellipsis("…")
					})
					if row.Clicked() {
						applyCandidate(cand)
					}
				}
			})
			if panel.OverlayShortcut(0, ui.KeyEscape) {
				draft.mentionDismissed = key
			}
		})
		if !mentionHandledEnter && input.Submitted() && !u.busy && u.actor != "" && strings.TrimSpace(draft.text) != "" {
			a.sendGroupPost()
		}
		if a.settingsAction(c, "group-send", "发送", settingsPrimary, u.busy || u.actor == "" || strings.TrimSpace(draft.text) == "").Clicked() {
			a.sendGroupPost()
		}
	})
}

type groupRunKey struct{ team, context, run string }

func (a *App) groupRunViews() map[groupRunKey]*chat.Chat {
	views := make(map[groupRunKey]*chat.Chat)
	for _, ch := range a.openChats() {
		if ch == nil || ch.TeamContextID() == "" || ch.TeamRunID() == "" {
			continue
		}
		teamID, _ := ch.TeamIdentity()
		views[groupRunKey{teamID, ch.TeamContextID(), ch.TeamRunID()}] = ch
	}
	return views
}

func groupDeliveryAvatarState(d team.GroupDelivery, views map[groupRunKey]*chat.Chat) whale.State {
	if d.Run != "" {
		if ch := views[groupRunKey{d.Team, d.Context, d.Run}]; ch != nil {
			if ch.AwaitingUser() {
				return whale.Alert
			}
			if ch.AwaitingRunReconciliation() {
				return whale.Waiting
			}
			if state, live := ch.LiveAvatarActivity(); live {
				return state
			}
		}
	}
	state := d.State
	if state == "accepted" && d.Outcome != "" {
		state = d.Outcome
	}
	switch state {
	case "pending", "accepted", "interrupted", "needs_attention", "waiting_handoff":
		return whale.Waiting
	case "running", "cancelling":
		return whale.Working
	case "failed":
		return whale.Alert
	default:
		return whale.Idle
	}
}

func groupDeliveryLabel(d team.GroupDelivery, views map[groupRunKey]*chat.Chat) string {
	if d.Run != "" {
		if view := views[groupRunKey{d.Team, d.Context, d.Run}]; view != nil {
			if view.AwaitingUser() {
				return "等待处理"
			}
			if view.AwaitingRunReconciliation() {
				return "结果待确认"
			}
		}
	}
	switch d.State {
	case "pending":
		return "等待投递"
	case "cancelled":
		if strings.HasPrefix(d.Reason, "需要处理：") {
			return "需要处理"
		}
		return "投递已取消"
	case "accepted":
		if d.Outcome == "" {
			return "等待运行"
		}
		return teamRunLabel(d.Outcome)
	default:
		return teamRunLabel(d.State)
	}
}

func teamRunLabel(state string) string {
	labels := map[string]string{"accepted": "等待运行", "running": "运行中", "cancelling": "正在停止", "interrupted": "结果待确认", "needs_attention": "需要处理", "succeeded": "已完成", "failed": "运行失败", "cancelled": "已停止", "abandoned": "已人工结束"}
	labels["waiting_handoff"] = "等待协作回传"
	if label := labels[state]; label != "" {
		return label
	}
	return state
}

func (a *App) wakeGroupDeliveries() {
	if a.teamRuntime != nil {
		if _, h, _ := a.teamRuntime.Snapshot(); h != nil {
			h.WakeDeliveries()
		}
	}
}

func (a *App) sendGroupPost() {
	u, draft := &a.teamUI, a.groupComposer()
	if u.busy {
		return
	}
	if draft.request == "" || draft.attempted != draft.text {
		draft.request, draft.attempted = rand.Text(), draft.text
	}
	teamID, actor, group, id, text := u.teamID, u.actor, u.groupOpen, draft.request, draft.text
	a.teamJob(teamID, func(ctx context.Context, s *team.Store) error {
		_, err := s.PostGroup(ctx, teamID, actor, group, id, text)
		if err == nil {
			a.wakeGroupDeliveries()
		}
		return err
	}, func() { draft.text, draft.request, draft.attempted = "", "", "" })
}

func (a *App) openGroupDelivery(d team.GroupDelivery, focus string) {
	if a.teamUI.busy || a.sessionManager == nil {
		return
	}
	origin := a.teamNavigationOrigin()
	sourceGoal := a.teamRouteSnapshot().goalSource
	actor := a.teamUI.actor
	var b team.Context
	var r team.Run
	var selected team.Run
	a.teamReadJob(d.Team, func(ctx context.Context, s *team.Store) error {
		var err error
		b, err = s.ContextBinding(ctx, d.Team, actor, d.Context)
		if err == nil {
			r, err = s.LatestContextRun(ctx, d.Team, actor, d.Context)
		}
		if err == nil && d.Run != "" {
			selected, err = s.Run(ctx, d.Team, d.Run)
			if err == nil && selected.Context != b.ID {
				err = team.ErrForbidden
			}
		}
		return err
	}, func() {
		if !origin.current(a) {
			return
		}
		if sourceGoal != nil && sourceGoal.selected != a.teamUI.goal.ID {
			a.teamUI.goalArchive = sourceGoal
			a.loadTeamGoalArchive(sourceGoal, 0, nil)
		}
		if selected.ID != "" && (selected.ID != r.ID || recordedTeamRun(selected.State)) {
			a.openTeamRunRecord(b, selected, focus)
			return
		}
		ch, err := a.sessionManager.OpenTeam(b, actor, r)
		if err != nil {
			a.teamUI.err = err.Error()
			return
		}
		ch.SetTeamMainActor(b.Team, actor)
		a.showTeamRecordSession(ch, focus)
	})
}

// groupPostPageSize bounds both the newest page and each older page.
const groupPostPageSize = 50

// loadOlderGroupPosts prepends the page before the oldest loaded post. It
// shares the team busy flag with refresh so the window floor never changes
// under an in-flight refresh, and drops the response if the group or window
// moved meanwhile.
func (a *App) loadOlderGroupPosts() {
	u := &a.teamUI
	if u.busy || a.teamRuntime == nil || len(u.groupPosts) == 0 || !u.groupHasOlder {
		return
	}
	teamID, groupID, actor := u.teamID, u.groupOpen, u.actor
	before, anchor := u.groupPosts[0].Sequence, u.groupPosts[0].ID
	u.busy, u.groupOlderErr = true, ""
	job := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		var page []team.GroupPost
		hasOlder := false
		s, err := a.teamRuntime.Repository(ctx)
		if err == nil {
			page, hasOlder, err = s.GroupPostsPage(ctx, teamID, actor, groupID, team.GroupPostQuery{Before: before, Limit: groupPostPageSize})
		}
		a.onMain(func() {
			u.busy = false
			if u.teamID == teamID && u.groupOpen == groupID && len(u.groupPosts) > 0 && u.groupPosts[0].Sequence == before {
				if err != nil {
					u.groupOlderErr = "读取更早消息失败：" + teamMessage(err)
				} else {
					u.groupPosts = append(page, u.groupPosts...)
					u.groupHasOlder = hasOlder
					u.groupFloor = u.groupPosts[0].Sequence
					u.groupAnchor = anchor
				}
			}
			if u.refreshPending {
				u.refreshPending = false
				a.refreshTeamAfterRun()
			}
			a.invalidate()
		})
	}
	if u.work != nil {
		u.work(job)
	} else {
		go job()
	}
}
