package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"sable/internal/chat"
	"sable/internal/components"
	"sable/internal/protocol"
	"sable/internal/team"
	"sable/internal/theme"
)

type capabilityParameter struct{ key, value string }
type capabilityDraft struct {
	input        team.CapabilityInput
	kind         int
	mcp          mcpFormDraft
	base         protocol.McpServerConfig
	legacySSE    bool
	cwd          string
	env, headers []capabilityParameter
	picked       map[string]bool
}
type capabilityAssignment struct {
	revision int64
	picked   map[string]bool
}
type capabilityPage struct {
	items                  []team.CapabilitySummary
	query, archiveID, mode string
	archived, editor       bool
	draft                  *capabilityDraft
	assignments            map[string]*capabilityAssignment
	returnFocus            string
}

func (a *App) capabilityPage(id string) *capabilityPage {
	if a.teamUI.capabilityPages == nil {
		a.teamUI.capabilityPages = map[string]*capabilityPage{}
	}
	p := a.teamUI.capabilityPages[id]
	if p == nil {
		p = &capabilityPage{assignments: map[string]*capabilityAssignment{}}
		a.teamUI.capabilityPages[id] = p
	}
	return p
}
func capabilityKind(kind string) string {
	switch kind {
	case "mcp":
		return "MCP"
	case "skill":
		return "Skill"
	default:
		return "Pack"
	}
}
func capabilityStatus(c team.CapabilitySummary) string {
	if c.Archived {
		return "已归档"
	}
	if c.Kind == "mcp" && !c.Approved {
		return "待 Main 批准"
	}
	return "可分配"
}
func newCapabilityDraft(c team.Capability) *capabilityDraft {
	d := &capabilityDraft{input: team.CapabilityInput{Team: c.Team, Name: c.Name, Kind: c.Kind, Description: c.Description, Revision: c.Revision, Spec: c.Spec}, picked: map[string]bool{}}
	switch c.Kind {
	case "mcp":
		d.kind = 1
	case "pack":
		d.kind = 2
	}
	for _, name := range c.Spec.Items {
		d.picked[name] = true
	}
	if c.Spec.MCP != nil {
		d.base = *c.Spec.MCP
		d.mcp = mcpFormDraft{name: c.Name, command: d.base.Command, url: d.base.URL}
		d.cwd = d.base.Cwd
		switch d.base.Type {
		case "http":
			d.mcp.transport = 1
		case "sse":
			d.mcp.transport = 1
			d.legacySSE = true
		}
		if len(d.base.Args) > 0 {
			raw, _ := json.Marshal(d.base.Args)
			d.mcp.args = string(raw)
		}
		d.env = capabilityParameters(d.base.Env)
		d.headers = capabilityParameters(d.base.Headers)
	}
	return d
}
func capabilityParameters(values map[string]string) []capabilityParameter {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	result := []capabilityParameter{}
	for _, key := range keys {
		result = append(result, capabilityParameter{key, values[key]})
	}
	return result
}
func capabilityParameterMap(rows []capabilityParameter) (map[string]string, error) {
	values := map[string]string{}
	for _, row := range rows {
		key := strings.TrimSpace(row.key)
		if key == "" {
			return nil, fmt.Errorf("参数名称不能为空")
		}
		if _, ok := values[key]; ok {
			return nil, fmt.Errorf("参数名称不能重复")
		}
		values[key] = row.value
	}
	return values, nil
}
func (d *capabilityDraft) configuration() (team.CapabilityInput, error) {
	in := d.input
	in.Name = strings.TrimSpace(in.Name)
	if d.kind < 0 || d.kind > 2 {
		return in, team.ErrCapabilityConfig
	}
	in.Kind = []string{"skill", "mcp", "pack"}[d.kind]
	in.Spec = team.CapabilitySpec{}
	switch in.Kind {
	case "skill":
		in.Spec.Skill = d.input.Spec.Skill
	case "pack":
		for name, picked := range d.picked {
			if picked {
				in.Spec.Items = append(in.Spec.Items, name)
			}
		}
		slices.Sort(in.Spec.Items)
	case "mcp":
		sc := d.base
		sc.Name = in.Name
		sc.Disabled = false
		if d.mcp.transport < 0 || d.mcp.transport > 1 {
			return in, team.ErrCapabilityConfig
		}
		sc.Type = []string{"stdio", "http"}[d.mcp.transport]
		sc.Command, sc.URL, sc.Cwd = "", "", ""
		sc.Args = nil
		sc.Env = nil
		sc.Headers = nil
		var err error
		if sc.Type == "stdio" {
			sc.Command = strings.TrimSpace(d.mcp.command)
			sc.Cwd = strings.TrimSpace(d.cwd)
			sc.OAuth = nil
			sc.Args, err = parseMCPArgs(d.mcp.args)
			if err != nil {
				return in, err
			}
			sc.Env, err = capabilityParameterMap(d.env)
		} else {
			sc.URL = strings.TrimSpace(d.mcp.url)
			if !validMCPURL(sc.URL) {
				return in, fmt.Errorf("请填写有效的 HTTP 或 HTTPS 地址")
			}
			sc.Headers, err = capabilityParameterMap(d.headers)
			if len(sc.Headers) > 0 && len(d.base.Headers) > 0 {
				old, _ := url.Parse(d.base.URL)
				next, _ := url.Parse(sc.URL)
				if old == nil || next == nil || old.Scheme != next.Scheme || old.Host != next.Host {
					return in, fmt.Errorf("更换服务地址前请移除已保存的请求头，或新建能力")
				}
			}
		}
		if err != nil {
			return in, err
		}
		in.Spec.MCP = &sc
	}
	return in, nil
}

// States: shared hover/press/focus controls; selected checkboxes; busy disables
// reads, edits and navigation. Errors retain drafts, archive requires a second
// click, and approval always reviews a frozen persisted revision.
func (a *App) teamCapabilities(c *ui.Context) {
	u := &a.teamUI
	p := a.capabilityPage(u.teamID)
	ui.Column(c).FillWidth().Gap(theme.Space3).Disabled(u.busy).Children(func() {
		if p.editor {
			a.capabilityEditor(c, p)
			a.capabilityEditorActions(c, p, false)
			return
		}
		ui.Row(c).FillWidth().Gap(theme.Space2).Children(func() {
			ui.TextInput(c, &p.query).Label("搜索能力库").Placeholder("名称或说明").Grow(1)
			label := "新建能力"
			if p.draft != nil {
				label = "继续编辑能力"
			}
			create := a.settingsAction(c, "capability-new", label, settingsPrimary, u.actor == "")
			a.teamRecordRefocus("capability-new", create)
			a.teamAsyncRefocus("capability-new", create)
			if create.Clicked() {
				if p.draft == nil {
					p.draft = newCapabilityDraft(team.Capability{CapabilitySummary: team.CapabilitySummary{Team: u.teamID, Kind: "skill"}})
				}
				p.editor, p.mode, u.err = true, "edit", ""
				p.returnFocus = "capability-new"
				a.requestTeamAsyncFocus("capability-editor-entry")
			}
		})
		ui.Checkbox(c, &p.archived, "显示已归档能力").Label("显示已归档能力")
		if p.draft != nil && a.settingsAction(c, "capability-discard", "放弃未保存草稿", settingsNeutral, false).Clicked() {
			p.draft = nil
			u.err = ""
			u.recordFocus = "capability-new"
		}
		a.settingsNote(c, "能力由 Main 分配给 Bot。MCP 保存后需单独批准；普通会话的全局资源不会自动加入此库。", a.pal.Muted)
		count := 0
		for _, item := range p.items {
			if item.Archived && !p.archived {
				continue
			}
			if q := strings.ToLower(strings.TrimSpace(p.query)); q != "" && !strings.Contains(strings.ToLower(item.Name+" "+item.Description), q) {
				continue
			}
			count++
			a.settingsListSection(c, item.Name+" · "+capabilityKind(item.Kind), func() {
				ui.Column(c.Key(item.Name)).FillWidth().Padding(theme.Space3).Gap(theme.Space2).Children(func() {
					a.settingsNote(c, fmt.Sprintf("%s · 修订 %d", capabilityStatus(item), item.Revision), a.pal.Muted)
					if item.Description != "" {
						a.settingsNote(c, item.Description, a.pal.Text)
					}
					ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).Children(func() {
						label := "编辑"
						mode := "edit"
						if item.Archived {
							label = "查看"
							mode = "view"
						}
						edit := a.settingsAction(c, "capability-edit-"+item.Name, label, settingsNeutral, p.draft != nil)
						a.teamRecordRefocus("capability-edit-"+item.Name, edit)
						a.teamAsyncRefocus("capability-edit-"+item.Name, edit)
						if edit.Clicked() {
							a.openCapability(item, mode)
						}
						if item.Kind == "mcp" && !item.Approved && !item.Archived {
							review := a.settingsAction(c, "capability-review-"+item.Name, "核对并批准", settingsPrimary, p.draft != nil || u.actor == "")
							a.teamRecordRefocus("capability-review-"+item.Name, review)
							a.teamAsyncRefocus("capability-review-"+item.Name, review)
							if review.Clicked() {
								a.openCapability(item, "approve")
							}
						}
						if !item.Archived {
							archive := a.settingsAction(c, "capability-archive-"+item.Name, "归档", settingsNeutral, p.draft != nil || u.actor == "")
							a.teamRecordRefocus("capability-archive-"+item.Name, archive)
							if archive.Clicked() {
								p.archiveID = item.Name
								u.err = ""
							}
							open := p.archiveID == item.Name
							components.Popover(c, archive, &open, components.PopoverOptions{Key: "capability-archive-" + item.Name, Width: theme.ComposerMenuWidth, Label: "归档能力确认"}, func(panel ui.Element) {
								panel.AttachTo(archive, ui.AnchorBottomEnd, ui.AnchorTopEnd).Gap(theme.Space2)
								a.settingsNote(c, "归档保留历史且不可重新启用。请先解除 Bot 分配和 Pack 引用。", a.pal.Muted)
								if u.err != "" {
									a.settingsError(c, "能力归档错误", u.err)
								}
								ui.Row(c).FillWidth().Gap(theme.Space2).Justify(ui.End).Children(func() {
									if a.settingsAction(c, "capability-archive-cancel", "保留能力", settingsNeutral, u.busy).Clicked() {
										open = false
										archive.Focus()
									}
									if a.teamAsyncAction(c, "capability-archive-confirm", "确认归档", settingsPrimary, u.busy).Clicked() {
										actor := u.actor
										a.teamJob(item.Team, func(ctx context.Context, s *team.Store) error {
											return s.ArchiveCapability(ctx, item.Team, actor, item.Name, item.Revision)
										}, func() {
											p.archiveID = ""
											key := "capability-new"
											if p.archived {
												key = "capability-edit-" + item.Name
											}
											a.finishTeamAsyncFocus(key)
										})
									}
								})
							})
							if !open && !u.busy && p.archiveID == item.Name {
								p.archiveID = ""
							}
						}
					})
				})
			})
		}
		if count == 0 {
			a.settingsNote(c, "没有匹配的能力。", a.pal.Muted)
		}
	})
}
func (a *App) openCapability(item team.CapabilitySummary, mode string) {
	origin := a.teamNavigationOrigin()
	key := "capability-edit-" + item.Name
	if mode == "approve" {
		key = "capability-review-" + item.Name
	}
	a.requestTeamAsyncFocus(key)
	p := a.capabilityPage(item.Team)
	actor := a.teamUI.actor
	var definition team.Capability
	a.teamReadJob(item.Team, func(ctx context.Context, s *team.Store) error {
		var err error
		definition, err = s.CapabilityDefinition(ctx, item.Team, actor, item.Name, 0)
		return err
	}, func() {
		if !origin.current(a) {
			return
		}
		p.draft = newCapabilityDraft(definition)
		p.mode = mode
		p.editor = true
		a.finishTeamAsyncFocus("capability-editor-entry")
		p.archiveID = ""
		p.returnFocus = "capability-edit-" + item.Name
		if mode == "approve" {
			p.returnFocus = "capability-review-" + item.Name
		}
	})
}
func (a *App) capabilityEditor(c *ui.Context, p *capabilityPage) {
	d := p.draft
	if d == nil {
		p.editor = false
		return
	}
	readOnly := p.mode != "edit"
	title := "能力配置"
	if p.mode == "approve" {
		title = "核对已保存的 MCP 配置"
	}
	a.settingsListSection(c, title, func() {
		ui.Column(c).FillWidth().Padding(theme.Space3).Gap(theme.Space3).Children(func() {
			ui.Column(c).FillWidth().Gap(theme.Space3).Children(func() {
				if readOnly {
					a.capabilityDefinitionView(c, d)
					return
				}
				ui.Box(c).FillWidth().Disabled(d.input.Revision > 0).Children(func() {
					a.teamField(c, "能力名称", &d.input.Name, "小写字母、数字及单连字符")
					segmented(c, &d.kind, "Skill", "MCP", "Pack")
				})
				a.teamField(c, "能力说明", &d.input.Description, "说明用途与适用任务")
				switch d.kind {
				case 0:
					ui.TextArea(c, &d.input.Spec.Skill).Label("Skill 正文").Placeholder("填写 Markdown 指令").FillWidth().Height(theme.SettingsHeaderHeight * 2)
				case 1:
					segmented(c, &d.mcp.transport, "命令", "HTTP")
					if d.legacySSE {
						a.settingsNote(c, "不再支持已废弃的 SSE 传输协议，请改用 Streamable HTTP（http）后保存。", a.pal.Danger)
					}
					a.mcpConnectionInputs(c, &d.mcp, "capability-mcp", false)
					if d.mcp.transport == 0 {
						a.teamField(c, "MCP 工作目录", &d.cwd, "可选；绝对路径")
						a.capabilityParameterFields(c, "环境变量", &d.env, readOnly)
					} else {
						a.capabilityParameterFields(c, "请求头", &d.headers, readOnly)
					}
					if d.base.OAuth != nil {
						a.settingsNote(c, "此定义使用 OAuth；显式授权设置入口尚未接入，保存不会发起登录。", a.pal.Muted)
					}
					a.settingsNote(c, "保存只更新能力库。批准和分配后，会话才会连接；工具调用仍受权限控制。", a.pal.Muted)
				case 2:
					a.settingsNote(c, "组合已有 Skill 或 MCP，不支持嵌套 Pack。未批准的 MCP 会阻止整个 Pack 分配。", a.pal.Muted)
					for _, item := range p.items {
						if item.Kind == "pack" || item.Archived {
							continue
						}
						picked := d.picked[item.Name]
						a.namedCheckbox(c, &picked, item.Name+" · "+capabilityStatus(item)).Label("Pack 成员 " + item.Name).FillWidth()
						d.picked[item.Name] = picked
					}
				}
			})
		})
	})
}

func (a *App) capabilityEditorActions(c *ui.Context, p *capabilityPage, centered bool) {
	d := p.draft
	if d == nil {
		return
	}
	readOnly := p.mode != "edit"

	ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).Children(func() {
		if !centered && a.settingsAction(c, "capability-editor-back", "返回能力库", settingsNeutral, false).Clicked() {
			a.leaveCapabilityEditor(p)
		}
		if p.mode == "approve" {
			if a.teamFormAction(c, "capability-approve", "批准此修订", settingsPrimary, a.teamUI.actor == "") {
				actor := a.teamUI.actor
				in := d.input
				a.teamJob(in.Team, func(ctx context.Context, s *team.Store) error {
					return s.ApproveCapability(ctx, in.Team, actor, in.Name, in.Revision)
				}, func() { a.finishCapabilityForm(p, in) })
			}
		} else if !centered && !readOnly && a.teamFormAction(c, "capability-save", "保存能力", settingsPrimary, strings.TrimSpace(d.input.Name) == "" || a.teamUI.actor == "") {
			a.saveCapability(p)
		}
	})
}

// Approval reviews a frozen revision as readable content, not disabled inputs.
func (a *App) capabilityDefinitionView(c *ui.Context, d *capabilityDraft) {
	field := func(id, title, value string) {
		if value == "" {
			return
		}
		ui.Text(c.Key("capability-review-"+id), title+"："+value).Label(title + "：" + value).FontSize(theme.FontSecondary).TextColor(a.pal.Text).Wrap().FillWidth().MinWidth(0)
	}
	field("identity", "能力", fmt.Sprintf("%s · %s · 修订 %d", d.input.Name, capabilityKind(d.input.Kind), d.input.Revision))
	field("description", "说明", d.input.Description)
	switch d.kind {
	case 0:
		field("skill", "Skill 正文", d.input.Spec.Skill)
	case 1:
		transportLabel := []string{"命令", "HTTP"}[d.mcp.transport]
		if d.legacySSE {
			transportLabel = "SSE（不再支持，请改用 HTTP）"
		}
		field("transport", "连接方式", transportLabel)
		if d.mcp.transport == 0 {
			field("command", "命令", d.mcp.command)
			field("args", "参数", d.mcp.args)
			field("cwd", "工作目录", d.cwd)
		} else {
			field("url", "服务地址", d.mcp.url)
		}
		for _, group := range []struct {
			title string
			rows  []capabilityParameter
		}{{"环境变量", d.env}, {"请求头", d.headers}} {
			for i, row := range group.rows {
				field(group.title+strconv.Itoa(i), group.title, row.key+" = ••••")
			}
		}
		if d.base.OAuth != nil {
			field("oauth", "授权方式", "OAuth；显式授权设置入口尚未接入")
		}
		a.settingsNote(c, "批准仅适用于上面显示的已保存修订。分配后才会连接，工具调用仍受权限控制。", a.pal.Muted)
	case 2:
		field("items", "组合成员", strings.Join(d.input.Spec.Items, "、"))
	}
}

func (a *App) capabilityParameterFields(c *ui.Context, label string, rows *[]capabilityParameter, readOnly bool) {
	ui.Column(c.Key(label)).FillWidth().Gap(theme.Space2).Children(func() {
		ui.Text(c, label).FontSize(theme.FontSecondary).TextColor(a.pal.Text)
		remove := -1
		for i := range *rows {
			row := &(*rows)[i]
			id := label + "-" + strconv.Itoa(i)
			ui.Row(c.Key(id)).FillWidth().Gap(theme.Space2).Children(func() {
				a.settingsInput(c, &row.key, id+"-name", "名称", false).Grow(1).Basis(0)
				a.settingsInput(c, &row.value, id+"-value", "值（隐藏）", false).Password().Grow(1).Basis(0)
				if !readOnly && a.settingsAction(c, id+"-remove", "移除", settingsNeutral, false).Clicked() {
					remove = i
				}
			})
		}
		if remove >= 0 {
			*rows = slices.Delete(*rows, remove, remove+1)
		}
		if !readOnly && a.settingsAction(c, "capability-add-"+label, "添加"+label, settingsNeutral, false).Clicked() {
			*rows = append(*rows, capabilityParameter{})
		}
	})
}
func (a *App) saveCapability(p *capabilityPage) {
	in, err := p.draft.configuration()
	if err != nil {
		a.teamUI.err = teamMessage(err)
		return
	}
	actor := a.teamUI.actor
	a.teamJob(in.Team, func(ctx context.Context, s *team.Store) error { _, err := s.SaveCapability(ctx, actor, in); return err }, func() { a.finishCapabilityForm(p, in) })
}

func (a *App) finishCapabilityForm(p *capabilityPage, in team.CapabilityInput) {
	p.editor, p.draft = false, nil
	a.teamUI.recordFocus = "capability-new"
	if strings.Contains(strings.ToLower(in.Name+" "+in.Description), strings.ToLower(strings.TrimSpace(p.query))) {
		a.teamUI.recordFocus = "capability-edit-" + in.Name
	}
}
func (a *App) openBotCapabilities(bot team.Bot, reload bool) {
	if a.teamUI.busy {
		return
	}
	a.teamUI.selected = bot.ID
	if !reload {
		a.pushTeamRoute()
		a.teamUI.capabilityReturnChat = nil
		a.teamUI.capabilitySaved = nil
		a.teamUI.capabilityReturnFocus = nil
		a.teamUI.capabilityTarget = team.Bot{}
	}
	p := a.capabilityPage(bot.Team)
	a.teamUI.runPage, a.teamUI.goalArchive = nil, nil
	a.teamUI.automationBot, a.teamUI.groupOpen = "", ""
	a.teamUI.capabilityBot, a.teamUI.capabilityTarget, a.nav = bot.ID, bot, "team"
	if !reload && p.assignments[bot.ID] != nil {
		a.teamUI.err = ""
		a.requestTeamAsyncFocus("bot-capability-back")
		return
	}
	a.requestTeamAsyncFocus("bot-capability-reload")
	actor := a.teamUI.actor
	var snapshot team.CapabilitySnapshot
	a.teamReadJob(bot.Team, func(ctx context.Context, s *team.Store) error {
		var err error
		snapshot, err = s.BotCapabilitySnapshot(ctx, bot.Team, actor, bot.ID, bot.Revision)
		return err
	}, func() {
		picked := map[string]bool{}
		for _, ref := range snapshot.Selected {
			picked[ref.Name] = true
		}
		p.assignments[bot.ID] = &capabilityAssignment{revision: snapshot.BotRevision, picked: picked}
	})
}

// Enter from the owning conversation, keeping both configuration drafts in
// their existing owners. Read the current Bot revision and Main authority.
func (a *App) openBotCapabilitiesFromChat(ch *chat.Chat, bot team.Bot, saved func(int64, team.Bot)) {
	a.loadBotCapabilitiesFromChat(ch, bot, saved, false)
}

func (a *App) loadBotCapabilitiesFromChat(ch *chat.Chat, bot team.Bot, saved func(int64, team.Bot), reload bool) {
	origin := a.teamRouteSnapshot()
	teamID, botID := ch.TeamIdentity()
	if teamID != bot.Team || botID != bot.ID || !a.beginTeamContextRoute(team.Context{Team: teamID, SessionID: ch.SessionID()}) {
		return
	}
	u := &a.teamUI
	if !reload {
		a.pushTeamRouteFrame(origin)
	}
	u.capabilityReturnChat = ch
	u.runPage, u.goalArchive = nil, nil
	u.capabilitySaved = saved
	if !reload {
		u.capabilityReturnFocus = nil
	}
	u.capabilityTarget = bot
	u.capabilityBot, u.automationBot, u.groupOpen, a.nav = botID, "", "", "team"
	a.embedTeamDetail(ch)
	p := a.capabilityPage(teamID)
	var snapshot team.CapabilitySnapshot
	needSnapshot := reload || p.assignments[botID] == nil
	a.requestTeamAsyncFocus("bot-capability-reload")
	a.teamReadJob(teamID, func(ctx context.Context, s *team.Store) error {
		if !needSnapshot {
			return nil
		}
		bots, err := s.Bots(ctx, teamID)
		if err != nil {
			return err
		}
		actor := ""
		for _, b := range bots {
			if b.Role == "main" && actor == "" {
				actor = b.ID
			}
			if b.ID == botID {
				bot = b
			}
		}
		snapshot, err = s.BotCapabilitySnapshot(ctx, teamID, actor, botID, bot.Revision)
		return err
	}, func() {
		if needSnapshot {
			picked := map[string]bool{}
			for _, ref := range snapshot.Selected {
				picked[ref.Name] = true
			}
			p.assignments[botID] = &capabilityAssignment{revision: snapshot.BotRevision, picked: picked}
		}
	})
}

func (a *App) returnFromBotCapabilities() {
	u := &a.teamUI
	focus := u.capabilityReturnFocus
	botID := u.capabilityBot
	if a.popTeamRoute() {
		if focus != nil {
			focus()
		} else if a.nav == "team" && u.capabilityBot == "" {
			u.recordFocus = "team-capabilities-" + botID
		}
		return
	}
	u.capabilityBot, u.err = "", ""
	u.capabilitySaved = nil
	u.capabilityTarget = team.Bot{}
	if focus := u.capabilityReturnFocus; focus != nil {
		u.capabilityReturnFocus = nil
		focus()
	}
	if target := u.capabilityReturnChat; target != nil {
		u.capabilityReturnChat = nil
		if target == a.chat || (a.split && target == a.chats[1]) {
			a.nav = "chat"
		} else {
			a.showManagedSession(nil, target)
		}
	}
}

// A save may finish after the user has navigated elsewhere. Clear its route
// without taking focus or changing the conversation they chose meanwhile.
func (a *App) dismissBotCapabilities() {
	u := &a.teamUI
	a.discardTeamRoute()
	u.capabilityBot, u.capabilityReturnChat, u.capabilitySaved = "", nil, nil
	u.capabilityReturnFocus, u.capabilityTarget = nil, team.Bot{}
}

func (a *App) botCapabilityView(c *ui.Context) {
	u := &a.teamUI
	p := a.capabilityPage(u.teamID)
	d := p.assignments[u.capabilityBot]
	var bot team.Bot
	found := false
	for _, b := range u.bots {
		if b.ID == u.capabilityBot {
			bot = b
			found = true
		}
	}
	if !found && u.capabilityTarget.Team == u.teamID && u.capabilityTarget.ID == u.capabilityBot {
		bot = u.capabilityTarget
	}
	a.teamSubpage(c, "bot-capability-page", "Bot 能力页面", func() {
		a.teamSubpageHeader(c, bot, "能力", func() {
			back := "返回团队"
			if u.capabilityReturnChat != nil {
				back = "返回会话"
			}
			if a.teamDetailVisible() {
				back = "返回 Bot 详情"
			}
			backButton := a.settingsAction(c, "bot-capability-back", back, settingsNeutral, u.busy).Label(back)
			a.teamAsyncRefocus("bot-capability-back", backButton)
			if backButton.Clicked() {
				a.returnFromBotCapabilities()
			}
			if a.teamAsyncAction(c, "bot-capability-reload", "放弃草稿并重新加载", settingsNeutral, u.busy || bot.ID == "").Clicked() {
				if u.capabilityReturnChat != nil {
					a.loadBotCapabilitiesFromChat(u.capabilityReturnChat, bot, u.capabilitySaved, true)
				} else {
					a.openBotCapabilities(bot, true)
				}
			}
		})
		a.teamAsyncStatus(c)
		if u.err != "" {
			a.settingsError(c, "能力分配错误", u.err)
		}
	}, func() {
		if d == nil || !found {
			message := "无法读取 Bot 能力，请重新加载或返回。"
			if u.busy {
				message = "正在读取 Bot 能力…"
			}
			a.settingsNote(c, message, a.pal.Muted)
			return
		}
		a.settingsNote(c, fmt.Sprintf("选择基于 Bot 修订 %d。保存影响后续会话；运行中或结果待确认时不能更改。", d.revision), a.pal.Muted)
		for _, item := range p.items {
			if item.Archived {
				continue
			}
			picked := d.picked[item.Name]
			a.namedCheckbox(c, &picked, item.Name+" · "+capabilityKind(item.Kind)+" · "+capabilityStatus(item)).Label("分配能力 " + item.Name).FillWidth().Disabled(item.Kind == "mcp" && !item.Approved)
			d.picked[item.Name] = picked
		}
		if len(p.items) == 0 {
			a.settingsNote(c, "能力库为空，可在团队的能力库中创建。", a.pal.Muted)
		}
		if a.teamAsyncAction(c, "bot-capability-save", "保存分配", settingsPrimary, u.actor == "").Clicked() {
			names := []string{}
			for name, picked := range d.picked {
				if picked {
					names = append(names, name)
				}
			}
			actor, revision, saved := u.actor, d.revision, u.capabilitySaved
			a.teamJob(bot.Team, func(ctx context.Context, s *team.Store) error {
				return s.AssignBotCapabilities(ctx, bot.Team, actor, bot.ID, revision, names)
			}, func() {
				if saved != nil {
					for _, updated := range u.bots {
						if updated.Team == bot.Team && updated.ID == bot.ID {
							saved(revision, updated)
							break
						}
					}
				}
				delete(p.assignments, bot.ID)
				if u.teamID == bot.Team && u.capabilityBot == bot.ID {
					if a.nav == "team" || a.teamDetailVisible() {
						a.returnFromBotCapabilities()
					} else {
						a.dismissBotCapabilities()
					}
				}
			})
		}
	}, a.returnFromBotCapabilities)
}
