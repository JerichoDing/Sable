package app

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"

	"github.com/egoist/mygo/ui"
	"sable/internal/components"
	"sable/internal/team"
	"sable/internal/theme"
)

func botState(b team.Bot) string {
	switch b.RunState {
	case "accepted":
		return "等待运行"
	case "running":
		return "运行中"
	case "cancelling":
		return "正在停止"
	case "interrupted", "needs_attention":
		return "结果待确认"
	case "failed":
		return "上次运行失败"
	case "cancelled":
		return "已停止"
	case "abandoned":
		return "已人工结束"
	case "succeeded":
		return "已完成"
	default:
		return "尚未运行"
	}
}

func (a *App) editTeamBot(b team.Bot) {
	a.teamUI.formBaseline = nil
	a.teamPageScroll("team-bot-form").Y = 0
	a.teamUI.avatarOpen, a.teamUI.modelOpen, a.teamUI.modelQuery = false, false, ""
	a.teamUI.selected, a.teamUI.draft, a.teamUI.mode, a.teamUI.deleteID = b.ID, b, "edit", ""
	a.teamUI.role = 0
	if b.Role == "main" {
		a.teamUI.role = 1
	}
	a.teamUI.err = ""
}

func (a *App) newTeamBot(provision bool) {
	a.teamUI.formBaseline = nil
	a.teamPageScroll("team-bot-form").Y = 0
	u := &a.teamUI
	u.avatarOpen, u.modelOpen, u.modelQuery = false, false, ""
	u.draft = team.Bot{Team: u.teamID, ID: rand.Text(), Role: "member", ProjectRoot: a.projectRoot}
	u.mode, u.role, u.deleteID, u.err = "create", 0, "", ""
	if provision {
		u.mode = "provision"
		u.draft.Team = rand.Text()
		u.draft.Name = "Main"
		u.draft.Role = "main"
		u.role = 1
	}
}

func (a *App) saveTeamBot() {
	u := &a.teamUI
	b, actor, mode, name, originTeam := u.draft, u.actor, u.mode, u.teamName, u.teamID
	// Match the repository's stored name before applying the shared limit.
	b.Name = strings.TrimSpace(b.Name)
	b.Role = "member"
	if u.role == 1 {
		b.Role = "main"
	}
	if strings.TrimSpace(b.Name) == "" || strings.TrimSpace(b.ProjectRoot) == "" {
		u.err = "请填写 Bot 名称与绝对工作目录。"
		return
	}
	if message := botNameError(b.Name); message != "" {
		u.err = message
		return
	}
	if mode == "provision" && strings.TrimSpace(name) == "" {
		u.err = "请填写团队名称。"
		return
	}
	a.teamSavedJob(b.Team, func(ctx context.Context, s *team.Store) error {
		switch mode {
		case "provision":
			return s.Provision(ctx, name, b)
		case "create":
			return s.CreateBot(ctx, actor, b)
		case "edit":
			return s.UpdateBot(ctx, actor, b)
		default:
			return errors.New("没有可保存的 Bot 草稿")
		}
	}, func() {
		key := originTeam + "\x00bot"
		if draft := u.formDrafts[key]; draft != nil && draft.mode == mode && draft.bot.ID == b.ID {
			delete(u.formDrafts, key)
		}
		if u.mode != mode || u.draft.ID != b.ID || (u.teamID != originTeam && (mode != "provision" || u.teamID != b.Team)) {
			return
		}
		u.mode, u.deleteID, u.tab = "", "", 0
		u.selected = b.ID
		u.draft = team.Bot{}
		u.recordFocus = "team-bot-new"
		if teamBotMatches(b, u.query) {
			u.recordFocus = "team-edit-" + b.ID
		}
	})
}

func (a *App) teamBotForm(c *ui.Context) {
	u := &a.teamUI
	title := map[string]string{"provision": "创建团队与 Main", "create": "创建 Bot", "edit": "Bot 详情"}[u.mode]
	// teamSubpage owns busy disabling; nested disabling compounds opacity.
	ui.Column(c).Role(ui.RoleForm).Label(title + "表单").FillWidth().Gap(theme.Space4).Children(func() {
		ui.Text(c, title).FontSize(theme.FontSection).FontWeight(theme.WeightLabel).TextColor(a.pal.Text)
		if u.mode == "provision" {
			a.settingsListSection(c, "团队", func() {
				a.settingsGroupedRow(c, func() { a.teamField(c, "团队名称", &u.teamName, "").AutoFocus() })
			})
		}
		if u.mode == "create" || u.mode == "provision" {
			a.settingsListSection(c, "Bot", func() {
				a.settingsGroupedRow(c, func() {
					name := a.teamField(c, "Bot 名称", &u.draft.Name, "例如：研究助手")
					if u.mode == "create" {
						name.AutoFocus()
					}
				})
				a.settingsGroupedRow(c, func() {
					ui.Column(c).FillWidth().Gap(theme.Space2).Children(func() {
						ui.Text(c, "职责").FontSize(theme.FontSecondary).TextColor(a.pal.Text)
						input := ui.TextArea(c, &u.draft.Instructions).Label("Bot 角色说明").Placeholder("描述 Bot 负责的工作、工作方式和预期结果").FillWidth().Height(theme.SettingsHeaderHeight * 2)
						protectIMEEscape(input)
					})
				})
			})
			return
		}
		a.settingsListSection(c, "资料", func() {
			a.settingsGroupedRow(c, func() { a.teamField(c, "Bot 名称", &u.draft.Name, "") })
			a.settingsGroupedRow(c, func() {
				ui.Row(c).FillWidth().Gap(theme.Space3).AlignItems(ui.End).Wrap().Children(func() {
					a.teamAvatarPicker(c)
					ui.Box(c).Grow(1).MinWidth(160).Children(func() {
						a.teamField(c, "职责头衔（选填）", &u.draft.RoleTitle, "例如：前端工程师")
					})
				})
			})
		})
		a.settingsListSection(c, "模型", func() {
			a.settingsGroupedRow(c, func() { a.teamModelPicker(c) })
		})
		a.settingsListSection(c, "工作文件夹", func() {
			a.settingsGroupedRow(c, func() {
				a.teamProjectRootField(c, &u.draft.ProjectRoot, u.mode == "edit" && u.draft.Contexts > 0)
			})
		})
		a.settingsListSection(c, "说明", func() {
			a.settingsGroupedRow(c, func() {
				ui.Column(c).FillWidth().Gap(theme.Space2).Children(func() {
					ui.Text(c, "角色说明").FontSize(theme.FontSecondary).TextColor(a.pal.Text)
					inst := ui.TextArea(c, &u.draft.Instructions).Label("Bot 角色说明").Placeholder("描述职责、工作方式和交付要求").FillWidth().Height(theme.SettingsHeaderHeight * 2)
					protectIMEEscape(inst)
				})
			})
		})
		if u.mode != "provision" {
			a.settingsListSection(c, "团队角色与隔离", func() {
				a.settingsGroupedRow(c, func() {
					ui.Row(c).FillWidth().Gap(theme.Space3).AlignItems(ui.Center).Wrap().Children(func() {
						if segmented(c, &u.role, "普通 Bot", "Main") && u.role == 1 {
							u.draft.Private = false
						}
						if u.role == 0 {
							a.namedCheckbox(c.Key("bot-private"), &u.draft.Private, "私密 Bot（目录隔离）")
						}
						a.namedCheckbox(c.Key("bot-pinned"), &u.draft.Pinned, "侧栏置顶")
					})
				})
			})
		}
	})
}

func (a *App) teamBotFormActions(c *ui.Context, centered bool) {
	u := &a.teamUI
	ui.Column(c).FillWidth().Gap(theme.Space2).Children(func() {
		if u.mode == "edit" {
			ui.Row(c).FillWidth().Gap(theme.Space2).Wrap().Children(func() {
				copy := a.settingsAction(c, "team-copy", "复制配置", settingsNeutral, u.actor == "")
				a.teamRecordRefocus("team-copy", copy)
				if copy.Clicked() {
					a.startBotCopy()
				}
				components.Popover(c, copy, &u.copyOpen, components.PopoverOptions{Key: "team-copy-popover", Width: theme.ComposerMenuWidth, Label: "复制 Bot 配置"}, func(panel ui.Element) {
					panel.AttachTo(copy, ui.AnchorBottomStart, ui.AnchorTopStart).Gap(theme.Space2)
					ui.Text(c, "复制 Bot 配置").FontSize(theme.FontSecondary).FontWeight(theme.WeightLabel).TextColor(a.pal.Text)
					if u.copyDraft != nil {
						input := a.teamField(c, "副本名称", &u.copyDraft.Name, "输入名称")
						input.AutoFocus()
					}
					a.settingsNote(c, "复制已保存的配置与能力引用，不复制历史、记忆或凭据。", a.pal.Muted)
					if u.err != "" {
						a.settingsNote(c, u.err, a.pal.Danger)
					}
					ui.Row(c).FillWidth().Gap(theme.Space2).Justify(ui.End).Children(func() {
						if a.settingsAction(c, "team-copy-cancel", "取消", settingsNeutral, u.busy).Clicked() {
							u.copyOpen = false
							copy.Focus()
						}
						if a.settingsAction(c, "team-copy-save", "复制", settingsPrimary, u.busy).Clicked() {
							a.saveBotCopy()
						}
					})
				})
				if !u.copyOpen && u.copyDraft != nil {
					u.copyDraft, u.err = nil, ""
				}
				remove := a.settingsAction(c, "team-delete", "删除 Bot", settingsDanger, u.actor == "")
				a.teamRecordRefocus("team-delete", remove)
				if remove.Clicked() {
					u.deleteID = u.draft.ID
				}
				open := u.deleteID != ""
				components.Popover(c, remove, &open, components.PopoverOptions{Key: "team-delete-confirmation", Width: theme.ComposerMenuWidth, Label: "删除 Bot 确认"}, func(panel ui.Element) {
					panel.AttachTo(remove, ui.AnchorBottomEnd, ui.AnchorTopEnd).Gap(theme.Space2)
					a.settingsNote(c, "仅可删除尚未建立专属会话的 Bot；不会删除工作目录文件。此操作不可撤销。", a.pal.Danger)
					ui.Row(c).Gap(theme.Space2).Children(func() {
						if a.settingsAction(c, "team-delete-cancel", "保留 Bot", settingsNeutral, false).Clicked() {
							u.deleteID = ""
							open = false
							remove.Focus()
						}
						if a.teamFormAction(c, "team-delete-confirm", "确认删除", settingsDanger, false) {
							a.deleteTeamBot()
						}
					})
				})
				if !open && u.deleteID != "" {
					u.deleteID = ""
				}
			})
		}
		if centered {
			return
		}
		ui.Row(c).FillWidth().Gap(theme.Space2).Justify(ui.End).Children(func() {
			if a.settingsAction(c, "team-form-cancel", "取消", settingsNeutral, false).Clicked() {
				a.leaveTeamForm(false)
			}
			if a.teamFormAction(c, "team-form-save", "保存", settingsPrimary, u.mode != "provision" && u.actor == "") {
				a.saveTeamBot()
			}
		})
	})
}

func (a *App) teamField(c *ui.Context, label string, value *string, placeholder string) ui.Element {
	var input ui.Element
	ui.Column(c).FillWidth().Gap(theme.Space1).Children(func() {
		ui.Text(c, label).FontSize(theme.FontSecondary).TextColor(a.pal.Text)
		input = ui.TextInput(c, value).Label("编辑" + label).Placeholder(placeholder).FillWidth()
		protectIMEEscape(input)
		if a.teamUI.formRefocus && (label == "Bot 名称" || label == "群名称" || label == "团队名称") {
			input.Focus()
			a.teamUI.formRefocus = false
		}
		if input.Submitted() && !input.Composing() && !a.teamUI.formDiscard && !a.teamUI.busy {
			if a.teamUI.groupMode != "" {
				a.saveTeamGroup()
			} else if a.teamUI.mode != "" && !a.teamUI.copyOpen {
				a.saveTeamBot()
			}
		}
	})
	return input
}

// The repository fixes a Bot's working directory once a context exists.
// Expose that constraint before editing instead of rejecting it only on save.
func (a *App) teamProjectRootField(c *ui.Context, value *string, locked bool) {
	ui.Column(c).FillWidth().Gap(theme.Space1).Children(func() {
		ui.Text(c, "Bot 工作目录").FontSize(theme.FontSecondary).TextColor(a.pal.Text)
		input := ui.TextInput(c, value).Label("编辑Bot 工作目录").Placeholder("绝对路径；创建专属会话后固定").FillWidth().Disabled(locked)
		protectIMEEscape(input)
		if locked {
			a.settingsNote(c, "已有专属会话，工作目录不可修改。", a.pal.Muted).Label("Bot 工作目录已固定")
		}
	})
}

func (a *App) startBotCopy() {
	u := &a.teamUI
	// Copy the saved revision, never the unsaved parent form.
	for _, b := range u.bots {
		if b.ID == u.draft.ID {
			b.Name = suggestedBotName(b.Name, " 副本")
			u.copyDraft, u.copyOpen, u.copyID = &b, true, rand.Text()
			u.deleteID, u.err = "", ""
			return
		}
	}
}

func (a *App) saveBotCopy() {
	u := &a.teamUI
	if u.copyDraft == nil || u.busy {
		return
	}
	b, actor, id := *u.copyDraft, u.actor, u.copyID
	b.Name = strings.TrimSpace(b.Name)
	if b.Name == "" {
		u.err = "请填写 Bot 名称。"
		return
	}
	if message := botNameError(b.Name); message != "" {
		u.err = message
		return
	}
	a.teamSavedJob(b.Team, func(ctx context.Context, s *team.Store) error {
		return s.CopyBot(ctx, b.Team, actor, b.ID, b.Revision, id, b.Name)
	}, func() {
		if u.teamID != b.Team || u.copyID != id || u.copyDraft == nil {
			return
		}
		u.copyOpen, u.copyDraft = false, nil
		u.recordFocus = "team-copy"
	})
}

func (a *App) deleteTeamBot() {
	u := &a.teamUI
	b, actor, originTeam := u.draft, u.actor, u.teamID
	a.teamSavedJob(b.Team, func(ctx context.Context, s *team.Store) error {
		return s.DeleteBot(ctx, b.Team, actor, b.ID, b.Revision)
	}, func() {
		key := originTeam + "\x00bot"
		if draft := u.formDrafts[key]; draft != nil && draft.mode == "edit" && draft.bot.ID == b.ID {
			delete(u.formDrafts, key)
		}
		if u.teamID != originTeam || u.mode != "edit" || u.draft.ID != b.ID {
			return
		}
		u.mode, u.deleteID, u.selected = "", "", ""
		u.draft = team.Bot{}
		u.recordFocus = "team-bot-new"
	})
}
