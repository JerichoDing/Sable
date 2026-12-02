package app

import (
	"context"
	"crypto/rand"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/services/settings"
	"sable/internal/team"
	"sable/internal/theme"
	"sable/internal/whale"
)

type presetFormState struct {
	deleteID     string
	open         bool
	editingID    string
	name         string
	roleTitle    string
	model        string
	instructions string
	err          string
}

func (a *App) teamWakeAlerts(c *ui.Context) {
	u := &a.teamUI
	for _, alert := range u.wakeAlerts {
		a.settingsNote(c, fmt.Sprintf("任务 %s 的 Bot 唤醒已到上限：已到第 %d 跳，累计 %d 次。请检查结果，或发起新的用户任务。", alert.Root, alert.Depth, alert.Total), a.pal.Muted).Wrap()
		if a.settingsAction(c, "wake-alert-"+alert.Root, "知道了", settingsNeutral, u.busy).Label("确认任务唤醒提示 " + alert.Root).Clicked() {
			tid := u.teamID
			a.teamJob(tid, func(ctx context.Context, s *team.Store) error { return s.AcknowledgeWakeAlert(ctx, tid, alert.Root) }, nil)
		}
	}
}

func (a *App) settingsRouteActionButton(c *ui.Context, key, label, destination string, settingsDest bool) {
	action := a.settingsAction(c, key, label, settingsNeutral, false).Label(label)
	if a.settingsRefocus == key {
		if a.settingsRefocusReady {
			action.Focus().ScrollIntoView()
			a.settingsRefocus = ""
		} else {
			a.settingsRefocusReady = true
			a.invalidate()
		}
	}
	if action.Clicked() {
		if settingsDest {
			a.settingsQuery = ""
			a.settingsTab = destination
			a.ensureSettingsTabLoaded(destination)
			return
		}
		a.openSettingsDestination(destination, key)
	}
}

// ---------------------------------------------------------------------------
// Bot 设置页（内嵌团队 Bot 列表、一键初始化 Chief、私密目录释放）
// ---------------------------------------------------------------------------

func (a *App) teamSettingsReady(c *ui.Context) bool {
	u := &a.teamUI
	if u.err != "" {
		a.settingsError(c, "团队设置错误", u.err)
		if a.settingsAction(c, "team-settings-retry", "重新读取团队", settingsNeutral, u.busy).Clicked() {
			a.refreshTeam()
		}
		return u.loaded
	}
	if a.teamRuntime == nil {
		a.settingsNote(c, "团队存储尚未就绪", a.pal.Muted)
		return false
	}
	if !u.loaded {
		a.settingsNote(c, "正在读取团队…", a.pal.Muted)
		a.listRowsSkeleton(c, 2)
		return false
	}
	return true
}

func (a *App) botsSettingsContent(c *ui.Context) {
	u := &a.teamUI
	if !u.loaded && !u.busy && u.err == "" && a.teamRuntime != nil {
		a.refreshTeam()
	}
	a.settingsSectionWithAction(c, "Bot 团队管理", func() {
		a.settingsRouteActionButton(c, "settings-open-bots", "打开 Bot 管理", "team", false)
	}, func() {
		a.settingsNote(c, "使用真实团队数据管理 Bot 身份、模型、角色说明、专属会话与私密目录。私密保护由应用检查文件路径；存在受保护目录时禁用其他会话的 Shell。", a.pal.Muted).Wrap()
		a.teamWakeAlerts(c)
		if a.teamRuntime == nil {
			a.settingsNote(c, "团队存储尚未初始化（启动完整应用后可用）。", a.pal.Muted)
			return
		}
		if !a.teamSettingsReady(c) {
			return
		}
		if len(u.teams) == 0 {
			ui.Row(c).FillWidth().Gap(theme.Space2).AlignItems(ui.Center).Wrap().Children(func() {
				ui.Text(c, "尚未创建团队").FontSize(theme.FontSecondary).TextColor(a.pal.Muted).Grow(1)
				if a.settingsAction(c, "settings-bootstrap-chief", "一键初始化 Chief 团队", settingsPrimary, u.busy).Clicked() {
					a.bootstrapChiefTeam()
					a.settingsOpen = false
				}
			})
			return
		}
		signals := a.teamBotSignals()
		for _, b := range u.bots {
			b := b
			state, status := teamBotActivity(b, signals)
			ui.Row(c.Key("s-bot-"+b.ID)).FillWidth().Padding(theme.Space2, 0).Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
				whale.View(c, whale.Options{Look: teamLook(b), Size: 28, State: state, Motion: a.botMotion, Live: true, ID: b.Team + "\x00" + b.ID})
				ui.Column(c).Grow(1).MinWidth(0).Gap(theme.SpaceHalf).Children(func() {
					title := b.Name
					if b.Role == "main" {
						title += " · Main"
					} else if b.RoleTitle != "" {
						title += " · " + b.RoleTitle
					}
					if b.Private {
						title += " · 私密隔离"
					}
					if b.Hidden {
						title += " · 已隐藏"
					}
					sub := status + " · " + b.ProjectRoot
					ui.Text(c, title).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(a.pal.Text).SingleLine().Ellipsis("…").Tooltip(title)
					ui.Text(c, sub).FontSize(theme.FontCaption).TextColor(a.pal.Muted).SingleLine().Ellipsis("…").Tooltip(sub)
				})
				pinLabel := "置顶"
				if b.Pinned {
					pinLabel = "已置顶"
				}
				if a.settingsSoftAction(c, "s-bot-pin-"+b.ID, pinLabel, settingsNeutral, u.busy || u.actor == "").Clicked() {
					a.toggleBotPin(b)
				}
				if b.Hidden && a.settingsSoftAction(c, "s-bot-unhide-"+b.ID, "显示", settingsNeutral, u.busy || u.actor == "").Clicked() {
					a.toggleBotHidden(b)
				}
				if a.settingsSoftAction(c, "s-bot-chat-"+b.ID, "对话", settingsPrimary, u.busy).Clicked() {
					a.settingsOpen = false
					a.openTeamBotFromDirectory(b)
				}
			})
		}
	})
	if len(u.privateArchives) > 0 {
		a.settingsSection(c, "保留的私密归档目录", func() {
			a.settingsNote(c, "已删除的私密 Bot 默认保留目录隔离保护；释放后允许其他会话正常访问该文件夹。", a.pal.Muted).Wrap()
			for _, arch := range u.privateArchives {
				arch := arch
				a.settingsRow(c, arch.Name, arch.Root, func() {
					release := a.settingsAction(c, "release-archive-"+arch.BotID, "释放隔离保护", settingsDanger, u.busy).Label("释放隔离保护 " + arch.Name)
					if release.Clicked() {
						u.privateReleaseID, u.err = arch.BotID, ""
					}
					open := u.privateReleaseID == arch.BotID
					components.Popover(c, release, &open, components.PopoverOptions{Key: "release-private-" + arch.BotID, Width: theme.ComposerMenuWidth, Label: "释放隔离保护确认"}, func(panel ui.Element) {
						panel.AttachTo(release, ui.AnchorBottomEnd, ui.AnchorTopEnd).Gap(theme.Space2)
						a.settingsNote(c, "释放后，其他会话可访问此目录。确认释放？", a.pal.Muted)
						if u.err != "" {
							a.settingsError(c, "释放隔离保护错误", u.err)
						}
						ui.Row(c).FillWidth().Gap(theme.Space2).Justify(ui.End).Children(func() {
							if a.settingsAction(c, "release-private-cancel", "取消", settingsNeutral, u.busy).Label("取消释放隔离保护").Clicked() {
								open = false
								release.Focus()
							}
							if a.settingsAction(c, "release-private-confirm", "确认释放", settingsDanger, u.busy).Label("确认释放隔离保护").Clicked() {
								a.teamJob(arch.Team, func(ctx context.Context, s *team.Store) error {
									return s.ReleasePrivateArchive(ctx, arch.Team, arch.BotID)
								}, func() { u.privateReleaseID = "" })
							}
						})
					})
					if !open && !u.busy && u.privateReleaseID == arch.BotID {
						u.privateReleaseID = ""
					}
				})
			}
		})
	}
}

// ---------------------------------------------------------------------------
// 群聊设置页（内嵌群聊列表、回复模式与公告概览）
// ---------------------------------------------------------------------------

func (a *App) groupChatsSettingsContent(c *ui.Context) {
	u := &a.teamUI
	if !u.loaded && !u.busy && u.err == "" && a.teamRuntime != nil {
		a.refreshTeam()
	}
	a.settingsSectionWithAction(c, "群聊协作", func() {
		a.settingsRouteActionButton(c, "settings-open-groups", "打开群聊管理", "team", false)
	}, func() {
		a.settingsNote(c, "创建群聊并管理成员、Admin、未点名回复模式（Admin 统筹 / 全员依次发言）与群公告。", a.pal.Muted).Wrap()
		if !a.teamSettingsReady(c) {
			return
		}
		if len(u.groups) == 0 {
			a.settingsNote(c, "当前团队暂无群聊；至少有 2 位非私密 Bot 时可新建群聊。", a.pal.Muted)
			return
		}
		for _, g := range u.groups {
			g := g
			modeText := "Admin 统筹"
			if g.Mode == "everyone" {
				modeText = "全员发言"
			}
			desc := fmt.Sprintf("%d 位成员 · %s", len(g.Members), modeText)
			if strings.TrimSpace(g.Notice) != "" {
				desc += " · 公告：" + g.Notice
			}
			a.settingsRow(c, g.Name, desc, func() {
				if a.settingsSoftAction(c, "s-grp-open-"+g.ID, "进入群聊", settingsPrimary, u.busy).Clicked() {
					a.settingsOpen = false
					a.openTeamGroup(g)
				}
			})
		}
	})
}

// ---------------------------------------------------------------------------
// 密钥管理页（完整 CRUD + 环境变量脱敏说明 + 待处理请求队列）
// ---------------------------------------------------------------------------

func normalizeSecretPreview(raw string) string {
	return team.NormalizeSecretName(raw)
}

func (a *App) secretsSettingsContent(c *ui.Context) {
	u := &a.teamUI
	if !u.loaded && !u.busy && u.err == "" && a.teamRuntime != nil {
		a.refreshTeam()
	}
	f := &a.secretForm
	a.settingsSectionWithAction(c, "团队密钥库（Secrets Vault）", func() {
		ui.Row(c).Gap(theme.Space2).Children(func() {
			a.settingsRouteActionButton(c, "settings-open-models", "前往模型设置", "models", true)
			if u.teamID != "" && !f.open && a.settingsAction(c, "secret-add-btn", "新建密钥", settingsPrimary, u.busy).Clicked() {
				*f = secretFormState{open: true, allowAll: true}
			}
		})
	}, func() {
		a.settingsNote(c, "模型 API Key 已可在本机模型配置中保存且不会回显；团队业务密钥保存在系统凭据库中，团队备份仅保留名称和授权范围，恢复后需重新录入，以 $PILOT_SECRET_<NAME> 注入受权 Bot 终端环境并自动对输出脱敏。", a.pal.Muted).Wrap()
		if !a.teamSettingsReady(c) {
			return
		}
		if u.teamID == "" {
			a.settingsNote(c, "请先创建或初始化团队后再添加团队共享密钥。", a.pal.Muted)
			return
		}
		if len(u.secrets) == 0 && !f.open {
			a.settingsNote(c, "暂无已保存的团队密钥。", a.pal.Muted)
		}
		for _, sec := range u.secrets {
			sec := sec
			scopeDesc := "全部团队 Bot"
			if !sec.ScopeAll {
				scopeDesc = fmt.Sprintf("指定 %d 个 Bot", len(sec.BotIDs))
			}
			metaLine := "$PILOT_SECRET_" + sec.Name + " · " + scopeDesc
			if sec.Purpose != "" {
				metaLine += " · " + sec.Purpose
			}
			if sec.NeedsEntry {
				metaLine += " · 需重新录入"
			}
			if sec.LastUsedAt > 0 {
				metaLine += " · 最近加载 " + time.UnixMilli(sec.LastUsedAt).Format("01-02 15:04")
			}
			a.settingsRow(c, sec.Name, metaLine, func() {
				edit := a.settingsSoftAction(c, "secret-edit-"+sec.Name, "更新值", settingsNeutral, u.busy).Label("更新密钥 " + sec.Name)
				if edit.Clicked() {
					*f = secretFormState{
						open:        true,
						editingName: sec.Name,
						name:        sec.Name,
						description: sec.Purpose,
						allowAll:    sec.ScopeAll,
						botIDs:      slices.Clone(sec.BotIDs),
					}
				}
				a.secretEditPopover(c, edit, sec.Name)
				remove := a.settingsSoftAction(c, "secret-del-"+sec.Name, "删除", settingsDanger, u.busy).Label("删除密钥 " + sec.Name)
				if remove.Clicked() {
					f.deleteName = sec.Name
				}
				open := f.deleteName == sec.Name
				components.Popover(c, remove, &open, components.PopoverOptions{Key: "secret-delete-" + sec.Name, Width: theme.ComposerMenuWidth, Label: "删除密钥确认"}, func(panel ui.Element) {
					panel.AttachTo(remove, ui.AnchorBottomEnd, ui.AnchorTopEnd).Gap(theme.Space2)
					a.settingsNote(c, "删除此密钥？受权 Bot 将无法继续使用它。", a.pal.Muted)
					if u.err != "" {
						a.settingsError(c, "删除密钥错误", u.err)
					}
					ui.Row(c).FillWidth().Gap(theme.Space2).Justify(ui.End).Children(func() {
						if a.settingsAction(c, "secret-del-cancel-"+sec.Name, "取消", settingsNeutral, u.busy).Label("取消删除密钥 " + sec.Name).Clicked() {
							open = false
							remove.Focus()
						}
						if a.settingsAction(c, "secret-del-confirm-"+sec.Name, "确认删除", settingsDanger, u.busy).Label("确认删除密钥 " + sec.Name).Clicked() {
							tid := u.teamID
							a.teamJob(tid, func(ctx context.Context, s *team.Store) error { return s.DeleteSecret(ctx, tid, sec.Name) }, func() {
								f.deleteName = ""
								a.refreshBotSessionsAfterSecretChange(tid, "")
							})
						}
					})
				})
				if !open && !u.busy && f.deleteName == sec.Name {
					f.deleteName = ""
				}
			})
		}
	})
	if f.open && f.editingName == "" {
		a.secretCreateDrawer(c)
	}
}

func (a *App) secretEditorFields(c *ui.Context, f *secretFormState) {
	u := &a.teamUI
	if f.editingName == "" {
		name := a.settingsInput(c, &f.name, "secret-form-name", "名称（例如 GITHUB_TOKEN）", u.busy).Label("密钥名称")
		protectIMEEscape(name)
		if norm := normalizeSecretPreview(f.name); norm != "" {
			a.settingsNote(c, "环境变量名：$PILOT_SECRET_"+norm, a.pal.AccentInk)
		}
	}
	value := a.settingsInput(c, &f.value, "secret-form-value", "密钥明文（保存后永不回显）", u.busy).Label("密钥值").Password()
	protectIMEEscape(value)
	if f.editingName != "" {
		value.AutoFocus()
	}
	desc := a.settingsInput(c, &f.description, "secret-form-desc", "用途说明（不含明文）", u.busy).Label("密钥用途")
	protectIMEEscape(desc)
	scope := 0
	if !f.allowAll {
		scope = 1
	}
	if segmented(c.Key("secret-form-scope"), &scope, "授权全部团队 Bot", "仅指定 Bot") {
		f.allowAll = scope == 0
	}
	if !f.allowAll {
		ui.Column(c).FillWidth().Gap(theme.Space1).Children(func() {
			for _, b := range u.bots {
				checked := slices.Contains(f.botIDs, b.ID)
				if a.namedCheckbox(c.Key("sec-bot-"+b.ID), &checked, b.Name).Disabled(u.busy).Changed() {
					if checked {
						f.botIDs = append(f.botIDs, b.ID)
					} else {
						f.botIDs = slices.DeleteFunc(f.botIDs, func(id string) bool { return id == b.ID })
					}
				}
			}
		})
	}
	if f.err != "" {
		a.settingsNote(c, f.err, a.pal.Danger)
	}
	if u.err != "" {
		a.settingsNote(c, u.err, a.pal.Danger)
	}
}

func (a *App) secretEditorActions(c *ui.Context, anchor ui.Element) {
	u, f := &a.teamUI, &a.secretForm
	ui.Row(c).FillWidth().Gap(theme.Space2).Justify(ui.End).Children(func() {
		if a.settingsAction(c, "secret-form-cancel", "取消", settingsNeutral, u.busy).Label("取消密钥编辑").Clicked() {
			*f = secretFormState{}
			if anchor.Valid() {
				anchor.Focus()
			}
		}
		if a.settingsAction(c, "secret-form-save", "保存密钥", settingsPrimary, u.busy).Clicked() {
			a.saveSecretFromSettings()
		}
	})
}

func (a *App) secretEditPopover(c *ui.Context, anchor ui.Element, name string) {
	f, u := &a.secretForm, &a.teamUI
	if !f.open || f.editingName != name {
		return
	}
	open := true
	_, h := c.Size()
	components.Popover(c, anchor, &open, components.PopoverOptions{Key: "secret-edit-" + name, Width: theme.QuickCaptureWidth, Label: "更新密钥"}, func(panel ui.Element) {
		panel.AttachTo(anchor, ui.AnchorBottomEnd, ui.AnchorTopEnd).Gap(theme.Space2)
		ui.Text(c, "更新密钥 · "+name).FontSize(theme.FontSecondary).FontWeight(theme.WeightLabel).TextColor(a.pal.Text)
		ui.Scroll(c.Key("secret-edit-fields")).Scrollbars(false).FillWidth().MaxHeight(h / 2).Children(func() {
			ui.Column(c).FillWidth().Gap(theme.Space2).Disabled(u.busy).Children(func() { a.secretEditorFields(c, f) })
		})
		a.secretEditorActions(c, anchor)
	})
	if !open && !u.busy {
		*f = secretFormState{}
	}
}

func (a *App) secretCreateDrawer(c *ui.Context) {
	f, u := &a.secretForm, &a.teamUI
	open := true
	w, h := c.Size()
	ui.DialogBase(c.Key("secret-drawer"), &open, func(backdrop, panel ui.Element) {
		backdrop.Background(a.pal.SettingsScrim).AlignItems(ui.End).Justify(ui.Start)
		panel.Width(min(theme.ProviderConfirmWidth, w-theme.Space4)).Height(h).Padding(topBar(c)+theme.Space3, theme.Space4, theme.Space4, theme.Space4).
			Background(a.pal.Bg).BorderWidth(0, 0, 0, theme.BorderHairline).BorderColor(a.pal.Hairline).Label("新建密钥配置")
		ui.Column(c).Fill().MinHeight(0).Gap(theme.Space3).Children(func() {
			ui.Text(c, "新建密钥").FontSize(theme.FontTitle).FontWeight(theme.WeightBold).TextColor(a.pal.Text).Shrink(0)
			ui.Scroll(c.Key("secret-create-fields")).Scrollbars(false).FillWidth().Grow(1).MinHeight(0).Children(func() {
				ui.Column(c).FillWidth().Gap(theme.Space3).Disabled(u.busy).Children(func() { a.secretEditorFields(c, f) })
			})
			ui.Box(c).FillWidth().Shrink(0).Children(func() { a.secretEditorActions(c, ui.Element{}) })
		})
	})
	if !open && !u.busy {
		*f = secretFormState{}
	}
}

func (a *App) saveSecretFromSettings() {
	u := &a.teamUI
	f := &a.secretForm
	name := f.editingName
	if name == "" {
		name = f.name
	}
	norm := normalizeSecretPreview(name)
	if norm == "" {
		f.err = "请填写合法的密钥名称（字母、数字或下划线）"
		return
	}
	if strings.TrimSpace(f.value) == "" {
		f.err = "请输入新的密钥值"
		return
	}
	tid := u.teamID
	val, desc, allowAll, bots := f.value, f.description, f.allowAll, slices.Clone(f.botIDs)
	a.teamJob(tid, func(ctx context.Context, s *team.Store) error {
		return s.SaveSecret(ctx, tid, norm, val, desc, allowAll, bots)
	}, func() {
		*f = secretFormState{}
		a.refreshBotSessionsAfterSecretChange(tid, "")
	})
}

// ---------------------------------------------------------------------------
// Agent 预设页（完整持久化 CRUD + 一键派生 Bot）
// ---------------------------------------------------------------------------

func (a *App) agentPresetsSettingsContent(c *ui.Context) {
	pf := &a.presetForm
	a.settingsSectionWithAction(c, "可复用 Agent 预设", func() {
		ui.Row(c).Gap(theme.Space2).Children(func() {
			a.settingsRouteActionButton(c, "settings-open-local-agents", "前往本地 Agent", "local-agents", true)
			if !pf.open && a.settingsAction(c, "preset-new-btn", "新建预设", settingsPrimary, false).Label("新建预设").Clicked() {
				*pf = presetFormState{open: true}
			}
		})
	}, func() {
		a.settingsNote(c, "将常用的职责说明、头衔与偏好模型保存为预设模板，随时一键创建新的团队 Bot。", a.pal.Muted).Wrap()
		if len(a.agentPresets) == 0 && !pf.open {
			a.settingsNote(c, "暂无已保存的 Agent 预设。点击右上角「新建预设」创建第一个模板。", a.pal.Muted)
		}
		for _, p := range a.agentPresets {
			p := p
			sub := p.Purpose
			if p.Model != "" {
				if sub != "" {
					sub += " · "
				}
				sub += p.Model
			}
			if p.Instructions != "" {
				if sub != "" {
					sub += " · "
				}
				sub += p.Instructions
			}
			a.settingsRow(c, p.Name, sub, func() {
				if a.teamUI.actor != "" && a.settingsSoftAction(c, "preset-spawn-"+p.ID, "创建 Bot", settingsPrimary, a.teamUI.busy).Clicked() {
					a.navigate("team")
					a.newTeamBot(false)
					a.teamUI.draft.Name = p.Name
					a.teamUI.draft.RoleTitle = p.Purpose
					a.teamUI.draft.Model = p.Model
					a.teamUI.draft.Instructions = p.Instructions
					a.settingsOpen = false
				}
				if a.settingsSoftAction(c, "preset-edit-"+p.ID, "编辑", settingsNeutral, false).Clicked() {
					*pf = presetFormState{
						open:         true,
						editingID:    p.ID,
						name:         p.Name,
						roleTitle:    p.Purpose,
						model:        p.Model,
						instructions: p.Instructions,
					}
				}
				remove := a.settingsSoftAction(c, "preset-del-"+p.ID, "删除", settingsDanger, false).Label("删除预设 " + p.Name)
				if remove.Clicked() {
					pf.deleteID = p.ID
				}
				open := pf.deleteID == p.ID
				components.Popover(c, remove, &open, components.PopoverOptions{Key: "preset-delete-" + p.ID, Width: theme.ComposerMenuWidth, Label: "删除预设确认"}, func(panel ui.Element) {
					panel.AttachTo(remove, ui.AnchorBottomEnd, ui.AnchorTopEnd).Gap(theme.Space2)
					a.settingsNote(c, "删除此预设？已创建的 Bot 不受影响。", a.pal.Muted)
					ui.Row(c).FillWidth().Gap(theme.Space2).Justify(ui.End).Children(func() {
						if a.settingsAction(c, "preset-cancel-"+p.ID, "取消", settingsNeutral, false).Label("取消删除预设 " + p.Name).Clicked() {
							open = false
							remove.Focus()
						}
						if a.settingsAction(c, "preset-confirm-"+p.ID, "确认删除", settingsDanger, false).Label("确认删除预设 " + p.Name).Clicked() {
							pf.deleteID = ""
							a.deleteAgentPreset(p.ID)
						}
					})
				})
				if !open && pf.deleteID == p.ID {
					pf.deleteID = ""
				}
			})
		}
	})
	if pf.open {
		a.agentPresetDrawer(c, pf)
	}
}

func (a *App) agentPresetDrawer(c *ui.Context, pf *presetFormState) {
	open := true
	w, h := c.Size()
	ui.DialogBase(c.Key("preset-drawer"), &open, func(backdrop, panel ui.Element) {
		backdrop.Background(a.pal.SettingsScrim).AlignItems(ui.End).Justify(ui.Start)
		panel.Width(min(theme.ProviderConfirmWidth, w-theme.Space4)).Height(h).
			Padding(topBar(c)+theme.Space3, theme.Space4, theme.Space4, theme.Space4).
			Background(a.pal.Bg).BorderWidth(0, 0, 0, theme.BorderHairline).BorderColor(a.pal.Hairline).Label("Agent 预设配置")
		ui.Column(c).Fill().MinHeight(0).Gap(theme.Space3).Children(func() {
			title := "新建 Agent 预设"
			if pf.editingID != "" {
				title = "编辑 Agent 预设"
			}
			ui.Text(c, title).FontSize(theme.FontTitle).FontWeight(theme.WeightBold).TextColor(a.pal.Text).Shrink(0)
			ui.Scroll(c.Key("preset-drawer-body")).Scrollbars(false).FillWidth().Grow(1).MinHeight(0).Children(func() {
				ui.Column(c).FillWidth().Gap(theme.Space3).Children(func() {
					protectIMEEscape(a.settingsInput(c, &pf.name, "preset-name", "预设名称（例如：代码审查专家）", false).Label("预设名称"))
					protectIMEEscape(a.settingsInput(c, &pf.roleTitle, "preset-role", "职责头衔（选填）", false).Label("预设职责头衔"))
					protectIMEEscape(a.settingsInput(c, &pf.model, "preset-model", "指定模型 ID（留空跟随默认模型）", false).Label("预设模型"))
					inst := ui.TextArea(c.Key("preset-instructions"), &pf.instructions).Label("预设角色说明").Placeholder("输入系统提示词与交付要求…").FillWidth().Height(theme.CapabilityEditorHeight)
					protectIMEEscape(inst)
					if pf.err != "" {
						a.settingsNote(c, pf.err, a.pal.Danger)
					}
				})
			})
			ui.Row(c).FillWidth().Shrink(0).Gap(theme.Space2).Justify(ui.End).Children(func() {
				if a.settingsAction(c, "preset-cancel", "取消", settingsNeutral, false).Clicked() {
					*pf = presetFormState{}
				}
				if a.settingsAction(c, "preset-save", "保存预设", settingsPrimary, false).Label("保存预设").Clicked() {
					a.saveAgentPreset()
				}
			})
		})
	})
	if !open {
		*pf = presetFormState{}
	}
}

func (a *App) saveAgentPreset() {
	pf := &a.presetForm
	name := strings.TrimSpace(pf.name)
	if name == "" {
		pf.err = "请填写预设名称"
		return
	}
	id := pf.editingID
	if id == "" {
		id = "preset-" + strings.ToLower(rand.Text()[:10])
	}
	item := settings.AgentPreset{
		ID:           id,
		Name:         name,
		Purpose:      strings.TrimSpace(pf.roleTitle),
		Model:        strings.TrimSpace(pf.model),
		Instructions: strings.TrimSpace(pf.instructions),
	}
	next := slices.Clone(a.agentPresets)
	replaced := false
	for i := range next {
		if next[i].ID == id {
			next[i] = item
			replaced = true
			break
		}
	}
	if !replaced {
		next = append(next, item)
	}
	if err := a.persistSettings(func(s *settings.Settings) { s.AgentPresets = next }); err != nil {
		pf.err = err.Error()
		return
	}
	a.agentPresets = next
	*pf = presetFormState{}
}

func (a *App) deleteAgentPreset(id string) {
	next := slices.DeleteFunc(slices.Clone(a.agentPresets), func(p settings.AgentPreset) bool { return p.ID == id })
	if err := a.persistSettings(func(s *settings.Settings) { s.AgentPresets = next }); err != nil {
		a.appearanceError = err.Error()
		return
	}
	a.agentPresets = next
}

// ---------------------------------------------------------------------------
// 电脑操控设置页（内嵌权限状态与工作台跳转）
// ---------------------------------------------------------------------------

func (a *App) computerSettingsContent(c *ui.Context) {
	st := a.computerRead()
	a.settingsSectionWithAction(c, "电脑操控权限与目标", func() {
		ui.Row(c).Gap(theme.Space2).Children(func() {
			if a.settingsAction(c, "settings-computer-refresh", "刷新权限", settingsNeutral, st.busy).Clicked() {
				a.refreshComputer()
			}
			a.settingsRouteActionButton(c, "settings-open-computer", "打开电脑操控", "computer", false)
		})
	}, func() {
		a.settingsNote(c, "选择屏幕或窗口、查看系统权限并向当前会话授权；授权状态只在本次应用运行期间有效。", a.pal.Muted).Wrap()
		if st.loaded {
			sableScreen, _ := permBadgeVariant(st.permissions.Sable.ScreenRecording)
			driverAX, _ := permBadgeVariant(st.permissions.Driver.Accessibility)
			driverScreen, _ := permBadgeVariant(st.permissions.Driver.ScreenRecording)
			a.settingsRow(c, "Sable 屏幕录制（预览）", sableScreen, nil)
			a.settingsRow(c, "CuaDriver 辅助功能（键鼠）", driverAX, nil)
			a.settingsRow(c, "CuaDriver 屏幕录制（抓图/OCR）", driverScreen, nil)
			driverStatus := string(st.driver.Status)
			if driverStatus == "" {
				driverStatus = "未检查"
			}
			a.settingsRow(c, "Cua Driver 状态", driverStatus, nil)
		} else {
			ui.Row(c).Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icons.Monitor).Size(theme.IconBody, theme.IconBody).TextColor(a.pal.Muted)
				ui.Text(c, "点击「刷新权限」或「打开电脑操控」读取实时系统权限与窗口列表。").FontSize(theme.FontCaption).TextColor(a.pal.Muted)
			})
		}
	})
}
