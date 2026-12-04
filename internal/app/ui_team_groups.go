package app

import (
	"context"
	"crypto/rand"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/team"
	"sable/internal/theme"
	"sable/internal/whale"
)

func (a *App) teamGroups(c *ui.Context) {
	u := &a.teamUI
	a.teamDraftActions(c, "group")
	ui.Row(c).FillWidth().Gap(theme.Space2).Children(func() {
		search := ui.TextInput(c, &u.groupQuery).Label("搜索群聊").Placeholder("搜索群名称").Grow(1)
		protectIMEEscape(search)
		create := a.iconButton(c.Key("team-group-new"), icons.Plus, theme.IconSmall, a.pal.Muted, "创建群聊").Disabled(u.busy || u.actor == "" || len(u.bots) < 2 || a.hasTeamDraft("group"))
		a.teamRecordRefocus("team-group-new", create)
		if create.Clicked() {
			a.newTeamGroup()
		}
	})
	if u.groupNotice != "" {
		a.settingsNote(c, u.groupNotice, a.pal.Muted).Label("群聊处置结果")
	}
	query := strings.ToLower(strings.TrimSpace(u.groupQuery))
	var groups []team.Group
	for _, group := range u.groups {
		if strings.Contains(strings.ToLower(group.Name+" "+group.Notice), query) {
			groups = append(groups, group)
		}
	}
	if len(groups) == 0 {
		message := "没有匹配的群聊。"
		if query == "" {
			message = "还没有群聊。创建群聊时先选择 Admin，再添加其他成员。"
		}
		a.settingsNote(c, message, a.pal.Muted)
		return
	}
	ui.Column(c.Key("team-group-list")).Label("群聊列表").FillWidth().Radius(theme.RadiusCard).Background(a.pal.Card).Border(theme.BorderHairline, a.pal.Hairline).Children(func() {
		for _, group := range groups {
			g := group
			selected := u.groupExpanded == g.ID
			row := ui.ButtonBase(c.Key("team-group-" + g.ID)).FillWidth().MinHeight(theme.ControlHeightAccount).
				Padding(theme.Space3).Gap(theme.Space3).Radius(theme.RadiusInput).AlignItems(ui.Center).
				Label("查看群聊 " + g.Name).Expanded(selected).Disabled(u.busy)
			a.teamRecordRefocus("team-group-card-"+g.ID, row)
			listRowFeedback(c, row, a.pal, selected)
			row.Children(func() {
				ui.Box(c).Size(theme.SidebarBotAvatar, theme.SidebarBotAvatar).Shrink(0).Radius(theme.RadiusSmall).Background(a.pal.AccentTint).Center().Children(func() {
					ui.Icon(c, icons.Users).Size(theme.IconSmall, theme.IconSmall).TextColor(a.pal.AccentInk)
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(theme.SpaceHalf).Children(func() {
					ui.Text(c, g.Name).FontSize(theme.FontBody).FontWeight(theme.WeightLabel).TextColor(a.pal.Text).SingleLine().Ellipsis("…")
					ui.Text(c, fmt.Sprintf("%d 位成员", len(g.Members))).FontSize(theme.FontCaption).TextColor(a.pal.Muted).SingleLine()
				})
				mode := "Admin 统筹"
				if g.Mode == "everyone" {
					mode = "全员发言"
				}
				if g.Hidden {
					mode = "已归档 · " + mode
				}
				ui.Text(c, mode).FontSize(theme.FontCaption).TextColor(a.pal.Muted).SingleLine().Shrink(0)
				ui.Icon(c, icons.ChevronRight).Size(theme.IconSmall, theme.IconSmall).TextColor(a.pal.Muted).Shrink(0)
			})
			if row.Clicked() {
				if selected {
					u.groupExpanded = ""
				} else {
					u.groupExpanded, u.teamDetailReveal = g.ID, true
					u.groupPreview.team = ""
				}
			}
		}
	})
	for _, group := range groups {
		if group.ID == u.groupExpanded {
			a.teamGroupDetails(c, group)
			break
		}
	}
}

func (a *App) teamGroupDetails(c *ui.Context, g team.Group) {
	u := &a.teamUI
	container := ui.Column(c.Key("team-group-detail-"+g.ID)).FillWidth().Padding(theme.Space4).Gap(theme.Space2).
		Radius(theme.RadiusCard).Background(a.pal.Card).Border(theme.BorderHairline, a.pal.Hairline).Label("群聊详情 " + g.Name)
	container.Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(theme.Space2).Children(func() {
			ui.Text(c, g.Name).FontSize(theme.FontBody).FontWeight(theme.WeightLabel).TextColor(a.pal.Text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
			if a.settingsAction(c, "team-group-detail-close", "收起", settingsQuiet, u.busy).Label("收起群聊详情").Clicked() {
				u.recordFocus, u.groupExpanded = "team-group-card-"+g.ID, ""
			}
		})
		admin := ""
		var names []string
		for _, b := range u.bots {
			if b.ID == g.Admin {
				admin = b.Name
			}
			if slices.Contains(g.Members, b.ID) {
				names = append(names, b.Name)
			}
		}
		a.settingsNote(c, fmt.Sprintf("Admin：%s · %d 位成员", admin, len(g.Members)), a.pal.Text)
		if len(names) > 0 {
			a.settingsNote(c, strings.Join(names, "、"), a.pal.Muted)
		}
		if strings.TrimSpace(g.Notice) != "" {
			a.settingsNote(c, "公告："+g.Notice, a.pal.Muted)
		}
		a.teamGroupInlinePreview(c, g)
		ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).Children(func() {
			edit := a.iconButton(c.Key("team-group-edit-"+g.ID), icons.Edit, theme.IconSmall, a.pal.Muted, "配置群 "+g.Name).Disabled(u.busy || a.hasTeamDraft("group"))
			a.teamRecordRefocus("team-group-edit-"+g.ID, edit)
			if edit.Clicked() {
				u.formBaseline = nil
				u.groupDraft = g
				u.groupDraft.Members = slices.Clone(g.Members)
				u.groupMode, u.err = "edit", ""
				a.teamPageScroll("team-group-form").Y = 0
			}
			if a.iconButton(c.Key("team-group-open-"+g.ID), iconChat, theme.IconSmall, a.pal.Muted, "打开群聊 "+g.Name).Disabled(u.busy).Clicked() {
				a.openTeamGroup(g)
			}
		})
	})
	if u.teamDetailReveal {
		container.ScrollIntoView()
		u.teamDetailReveal = false
	}
}

func (a *App) openTeamGroup(g team.Group) {
	u := &a.teamUI
	if u.busy || g.Team != u.teamID {
		return
	}
	found := false
	for _, current := range u.groups {
		if current.ID == g.ID && current.Team == g.Team {
			found = true
			break
		}
	}
	if !found {
		return
	}
	u.groupExpanded = g.ID
	u.groupPreview.team = ""
	a.pushTeamRoute()
	a.showTeamGroup(g.ID)
	a.refreshTeam()
}

func (a *App) showTeamGroup(id string) {
	u := &a.teamUI
	u.runPage, u.goalArchive = nil, nil
	u.groupRouteFocus = ""
	u.automationBot, u.capabilityBot, u.groupOpen, u.err = "", "", id, ""
	u.groupPosts = nil
	u.groupFloor, u.groupHasOlder, u.groupOlderErr, u.groupAnchor = 0, false, "", ""
	u.groupUnresolved = nil
	u.groupUnresolvedOwner = ""
	u.goal, u.goalOpen = team.Goal{}, false
	u.handoffs, u.handoffOpen = nil, false
	u.goalDeliveries = nil
	a.nav = "team"
}

func (a *App) newTeamGroup() {
	u := &a.teamUI
	if u.busy || u.actor == "" || len(u.bots) < 2 || u.mode != "" || u.groupMode != "" {
		return
	}
	u.groupOpen = ""
	a.teamPageScroll("team-group-form").Y = 0
	u.formBaseline = nil
	u.groupDraft = team.Group{Team: u.teamID, ID: rand.Text(), Admin: u.actor, Members: []string{u.actor}, Mode: "admin"}
	u.groupMode, u.err = "create", ""
	a.nav = "team"
}

func (a *App) teamGroupForm(c *ui.Context) {
	u := &a.teamUI
	pending := a.teamBotSignals()
	title := "群配置"
	if u.groupMode == "create" {
		title = "创建群聊"
	}
	a.settingsListSection(c, title, func() {
		ui.Column(c).Role(ui.RoleForm).Label(title + "表单").FillWidth().Padding(theme.Space3).Gap(theme.Space3).Children(func() {
			a.teamField(c, "群名称", &u.groupDraft.Name, "")
			a.settingsNote(c, "Admin 可管理本群并点名成员；团队 Main 可以管理全部群。私密 Bot 独占单聊，不参与群聊。", a.pal.Muted)
			ui.Scroll(c.Key("group-member-choices")).Scrollbars(false).Label("群成员列表").FillWidth().MaxHeight(theme.SidebarSearchHeight).Children(func() {
				for _, b := range u.bots {
					if b.Private {
						continue
					}
					state, _ := teamBotActivity(b, pending)
					member := slices.Contains(u.groupDraft.Members, b.ID)
					admin := u.groupDraft.Admin == b.ID
					ui.Row(c.Key("group-member-" + b.ID)).FillWidth().AlignItems(ui.Center).Gap(theme.Space2).Padding(theme.Space2).Wrap().Children(func() {
						ui.Row(c).Grow(1).Basis(theme.MemberIdentityMinWidth).MinWidth(0).Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
							whale.View(c, whale.Options{Look: teamLook(b), Size: theme.BotAvatarSize, State: state, Motion: a.botMotion, Live: true, Pet: !u.busy, ID: b.Team + "\x00" + b.ID})
							if a.namedCheckbox(c, &member, b.Name).Label("群成员 " + b.Name).Grow(1).Basis(0).Disabled(admin).Changed() {
								if member {
									u.groupDraft.Members = append(u.groupDraft.Members, b.ID)
								} else {
									u.groupDraft.Members = slices.DeleteFunc(u.groupDraft.Members, func(id string) bool { return id == b.ID })
								}
							}
						})
						label := "设为 Admin"
						if admin {
							label = "Admin"
						}
						button := a.settingsAction(c, "group-admin-"+b.ID, label, settingsNeutral, admin).Label("群 Admin " + b.Name).Checked(admin)
						if button.Clicked() {
							u.groupDraft.Admin = b.ID
							if !slices.Contains(u.groupDraft.Members, b.ID) {
								u.groupDraft.Members = append(u.groupDraft.Members, b.ID)
							}
						}
					})
				}
			})
			ui.Row(c).FillWidth().Gap(theme.Space2).AlignItems(ui.Center).Wrap().Children(func() {
				modeIdx := 0
				if u.groupDraft.Mode == "everyone" {
					modeIdx = 1
				}
				if segmented(c.Key("group-reply-mode"), &modeIdx, "Admin 统筹", "全员发言") {
					if modeIdx == 1 {
						u.groupDraft.Mode = "everyone"
					} else {
						u.groupDraft.Mode = "admin"
					}
				}
				a.namedCheckbox(c.Key("group-pinned"), &u.groupDraft.Pinned, "侧栏置顶")
			})
			notice := ui.TextArea(c.Key("group-notice"), &u.groupDraft.Notice).Label("编辑群公告").
				Placeholder("群公告（选填：协作规范与共享背景，自动注入成员上下文）").FillWidth().Height(56)
			protectIMEEscape(notice)
			a.settingsNote(c, "成员移除后无法继续访问本群；已产生的历史保留。请先处理群内未决任务再修改配置。", a.pal.Muted)

		})
	})
}

func (a *App) teamGroupFormActions(c *ui.Context) {
	u := &a.teamUI
	ui.Row(c).FillWidth().Gap(theme.Space2).Children(func() {
		ui.Box(c).Grow(1)
		if u.groupMode == "edit" && !u.groupDraft.Hidden {
			anchor := a.settingsAction(c, "team-group-archive", "归档群聊", settingsNeutral, u.busy || u.actor == "")
			if anchor.Clicked() {
				u.groupArchiveConfirm = true
			}
			components.Popover(c, anchor, &u.groupArchiveConfirm, components.PopoverOptions{Key: "group-archive-confirm", Width: theme.ComposerMenuWidth, Label: "归档群聊确认"}, func(panel ui.Element) {
				panel.AttachTo(anchor, ui.AnchorTopEnd, ui.AnchorBottomEnd).Gap(theme.Space2)
				ui.Text(c, "归档群聊？").FontSize(theme.FontSecondary).FontWeight(theme.WeightLabel).TextColor(a.pal.Text)
				ui.Text(c, "归档后保留消息与历史，可在已归档列表恢复。").FontSize(theme.FontCaption).TextColor(a.pal.Muted).Wrap()
				ui.Row(c).FillWidth().Gap(theme.Space2).Justify(ui.End).Children(func() {
					if a.settingsAction(c, "group-archive-cancel", "取消", settingsNeutral, u.busy).Label("取消归档群聊").Clicked() {
						u.groupArchiveConfirm = false
						anchor.Focus()
					}
					if a.settingsAction(c, "group-archive-confirm", "归档", settingsPrimary, u.busy).Label("确认归档群聊").AutoFocus().Clicked() {
						u.groupArchiveConfirm = false
						a.archiveTeamGroup()
					}
				})
			})
		}
		if a.settingsAction(c, "team-group-cancel", "取消", settingsNeutral, false).Clicked() {
			a.leaveTeamForm(false)
		}
		if a.teamFormAction(c, "team-group-save", "保存群配置", settingsPrimary, u.actor == "" || strings.TrimSpace(u.groupDraft.Name) == "" || len(u.groupDraft.Members) < 2) {
			a.saveTeamGroup()
		}
	})
}

// archiveTeamGroup hides the edited group and keeps its posts and member
// contexts; the archived list restores it. Unresolved work blocks it and
// the form stays open with the Store's reason.
func (a *App) archiveTeamGroup() {
	u := &a.teamUI
	g, actor, originTeam := u.groupDraft, u.actor, u.teamID
	a.teamSavedJob(g.Team, func(ctx context.Context, s *team.Store) error {
		return s.ArchiveGroup(ctx, g.Team, actor, g.ID)
	}, func() {
		key := originTeam + "\x00group"
		if draft := u.formDrafts[key]; draft != nil && draft.groupMode == "edit" && draft.group.ID == g.ID {
			delete(u.formDrafts, key)
		}
		if u.teamID != originTeam || u.groupMode != "edit" || u.groupDraft.ID != g.ID {
			return
		}
		u.groupMode, u.tab, u.recordFocus = "", 1, "team-group-new"
		u.groupExpanded = ""
		u.groupNotice = fmt.Sprintf("已归档「%s」，历史消息已保留，可在已归档列表恢复。", g.Name)
	})
}

func (a *App) saveTeamGroup() {
	u := &a.teamUI
	g, actor, mode, originTeam := u.groupDraft, u.actor, u.groupMode, u.teamID
	if g.Mode != "everyone" {
		g.Mode = "admin"
	}
	g.Members = slices.Clone(g.Members)
	a.teamSavedJob(g.Team, func(ctx context.Context, s *team.Store) error {
		if mode == "create" {
			return s.CreateGroup(ctx, actor, g)
		}
		return s.UpdateGroup(ctx, actor, g)
	}, func() {
		key := originTeam + "\x00group"
		if draft := u.formDrafts[key]; draft != nil && draft.groupMode == mode && draft.group.ID == g.ID {
			delete(u.formDrafts, key)
		}
		if u.teamID != originTeam || u.groupMode != mode || u.groupDraft.ID != g.ID {
			return
		}
		u.groupMode, u.tab, u.recordFocus = "", 1, "team-group-new"
		u.groupExpanded = g.ID
		u.groupPreview.team = ""
		if strings.Contains(strings.ToLower(g.Name), strings.ToLower(strings.TrimSpace(u.groupQuery))) {
			u.recordFocus = "team-group-edit-" + g.ID
		}
	})
}
