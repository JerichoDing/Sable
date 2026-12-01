package app

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"

	"sable/internal/business"
	bizcomponents "sable/internal/business/components"
	"sable/internal/protocol"
	"sable/internal/services/connectors"
	"sable/internal/theme"
)

// Still shared by the channel, connector and capability views, but never by
// different Apps. Workers carry immutable requests back to this owner.
type capabilityController struct {
	channelController
	connectorController
	skillController
	cliIntegrations   []protocol.CLIIntegrationStatus
	cliLoaded         bool
	cliBusy           bool
	cliRefreshPending bool
	cliErr            string
	cliEpoch          uint64
	capabilityWork    func(func()) // deterministic worker scheduling in tests
}

func (a *App) runCapabilityWork(work func()) {
	if a.capabilityWork != nil {
		a.capabilityWork(work)
		return
	}
	go work()
}

// Writes and dialogs belong to the submitting connection/workspace, even when
// the global catalogs themselves remain usable on the same managed sidecar.
func (a *App) invalidateCapabilityRequests() {
	a.modelLoadEpoch++
	a.modelResource.Invalidate()
	a.modelWrite.Invalidate()
	a.channelSaving, a.channelRefreshPending = false, false
	a.channelSaveError = ""
	a.setModelsStatus(false, "")
	a.resetProviderInspection()
	a.invalidateSubscription()
	a.mcpRead.Invalidate()
	a.mcpWrite.Invalidate()
	a.mcpBusy, a.mcpErr, a.connectorUI.connecting = false, "", ""
	a.cliEpoch++
	a.cliLoaded, a.cliBusy, a.cliRefreshPending, a.cliErr, a.cliIntegrations = false, false, false, "", nil
}

func (a *App) invalidateConnectionCapabilities() {
	a.delegation = nil // a reconnect can reuse the same session and delegation IDs
	a.invalidateCapabilityRequests()
	a.invalidateSkillRequests()
}

func (a *App) invalidateProjectCapabilities() {
	// A managed App keeps its installation-wide catalogs across projects. If
	// navigation interrupted a listing/write, reconcile on the shared client.
	modelsPending := a.channelLoading || a.channelSaving
	mcpPending := a.mcpRead.Busy() || a.mcpBusy
	a.invalidateCapabilityRequests()
	a.connectorImport = connectorImportState{epoch: a.connectorImport.epoch + 1}
	a.invalidateProjectSkills()
	if a.sessionManager != nil && a.piClient() != nil {
		if modelsPending {
			a.refreshModels()
		}
		if mcpPending {
			a.loadMCP()
		}
	}
}

// Capability drafts are independent of the connector page's unsaved form.
// Switching type/transport retains fields. Editing freezes identity/type;
// save errors retain the form; a shared MCP write lock prevents double submits.
type capabilityMCPDraft struct {
	transport, command, args, env, url, headers string
	original                                    *protocol.McpServerConfig
}

func (a *App) beginCapability() {
	a.beginSkill("new")
	a.skillUI.kind = "MCP 服务"
	a.mcpErr = ""
}
func (a *App) capabilityLabel(c *ui.Context, title string) ui.Element {
	return ui.Text(c, title).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).
		FixedLineHeight(theme.MenuLineHeight).TextColor(a.pal.Text)
}
func (a *App) capabilitySelectRow(c *ui.Context, title string, control func()) {
	a.settingsGroupedRow(c, func() {
		ui.Row(c).FillWidth().Gap(theme.Space3).AlignItems(ui.Center).Children(func() {
			a.capabilityLabel(c, title).Grow(1).Basis(0).MinWidth(0)
			control()
		})
	})
}
func (a *App) capabilityTextArea(c *ui.Context, key, title, placeholder string, value *string, disabled bool) {
	a.settingsGroupedRow(c, func() {
		ui.Column(c).FillWidth().Gap(theme.Space2).Children(func() {
			a.capabilityLabel(c, title)
			// Native editing/selection/IME remain intact. Busy is read-only so the
			// draft remains selectable; focus is visible and hover never scales it.
			input := ui.TextAreaBase(c.Key(key), value).Label(key).Placeholder(placeholder).
				FillWidth().Height(theme.CapabilityEditorHeight).FontSize(theme.FontSecondary).
				FixedLineHeight(theme.MenuLineHeight).TextColor(a.pal.Text).
				Padding(theme.Space2, theme.Space2+theme.SpaceHalf).Radius(theme.RadiusInput).
				Border(theme.BorderHairline, a.pal.Hairline).FocusRing(true).ReadOnly(disabled)
			protectIMEEscape(input)
			a.settingsInputFeedback(c, input, disabled)
		})
	})
}
func (a *App) capabilityMCPFields(c *ui.Context, busy bool) {
	d := &a.skillUI.mcp
	a.capabilitySelectRow(c, "连接方式", func() {
		choices := []string{"本地命令", "HTTP 服务"}
		a.settingsSelect(c.Key("capability-transport"), "能力连接方式", &d.transport, choices, theme.CapabilitySelectWidth, theme.SettingsSegmentHeight, busy)
	})
	if d.transport == "本地命令" {
		a.skillFormField(c, "capability-command", "命令", "", &d.command, busy)
		a.capabilityTextArea(c, "capability-args", "参数（每行一个）", "", &d.args, busy)
		a.capabilityTextArea(c, "capability-env", "环境变量（JSON）", "{}", &d.env, busy)
	} else {
		a.skillFormField(c, "capability-url", "URL", "https://…", &d.url, busy)
		a.capabilityTextArea(c, "capability-headers", "请求头（JSON）", "{}", &d.headers, busy)
	}
	if a.mcpErr != "" {
		a.settingsGroupedRow(c, func() { a.settingsNote(c, a.mcpErr, a.pal.Danger).Label("能力连接错误") })
	}
}

type capabilityListItem struct {
	key, name, detail, path, toggle string
	coreProtected                   bool
	edit, change                    func()
}

func (a *App) capabilityList(c *ui.Context) {
	items := make([]capabilityListItem, 0, len(a.agentSkills)+len(a.mcpConfig))
	for _, sk := range a.agentSkills {
		skCopy := sk
		scopeLabel := "全局技能"
		switch skCopy.Source {
		case "project":
			scopeLabel = "项目技能"
		case "default":
			scopeLabel = "内置技能"
		}
		detail := scopeLabel
		protected := skCopy.IsCore || skCopy.Source == "default"
		if protected {
			detail += " · 核心受保护"
		} else if !skillEnabled(skCopy) {
			detail += " · 已禁用"
		}
		if skCopy.Description != "" {
			detail += " · " + skCopy.Description
		}
		toggleLabel := map[bool]string{true: "禁用", false: "启用"}[skillEnabled(skCopy)]
		if protected {
			toggleLabel = "受保护"
		}
		items = append(items, capabilityListItem{
			key:           skillActionKey(skCopy),
			name:          skCopy.Name,
			detail:        detail,
			path:          skCopy.Path,
			toggle:        toggleLabel,
			coreProtected: protected,
			edit:          func() { a.openSkill(skCopy) },
			change: func() {
				if protected {
					return
				}
				a.toggleSkill(skCopy, !skillEnabled(skCopy))
			},
		})
	}
	for _, sc := range a.mcpConfig {
		scCopy := sc
		detail := "HTTP 服务"
		if scCopy.Type == "" || scCopy.Type == "stdio" {
			detail = "本地命令"
		} else if scCopy.Type == "sse" {
			detail = "SSE（不再支持，请改用 HTTP）"
		}
		if scCopy.Description != "" {
			detail = scCopy.Description
		}
		if scCopy.Disabled {
			detail += " · 未启用"
		}
		toggle := "禁用"
		if scCopy.Disabled {
			toggle = "启用"
			if scCopy.Type == "" || scCopy.Type == "stdio" {
				toggle = "允许"
			}
		}
		items = append(items, capabilityListItem{key: "mcp-" + scCopy.Name, name: scCopy.Name, detail: detail, toggle: toggle,
			edit: func() { a.openCapabilityMCP(scCopy.Name) }, change: func() { a.toggleMCPServer(scCopy.Name) }})
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].name == items[j].name {
			return items[i].key < items[j].key
		}
		return items[i].name < items[j].name
	})
	if a.skillUI.mode == "" && a.mcpErr != "" {
		a.settingsNote(c, a.mcpErr, a.pal.Danger).Label("能力连接错误")
	}
	a.settingsCardRows(c, func() {
		if len(items) == 0 {
			a.settingsGroupedRow(c, func() { a.settingsNote(c, "还没有保存能力", a.pal.Muted) })
		}
		for _, item := range items {
			a.settingsGroupedRow(c.Key(item.key), func() {
				ui.Row(c).FillWidth().Gap(theme.Space3).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(theme.Space1).Children(func() {
						ui.Text(c, item.name).FontSize(theme.FontSecondary).TextColor(a.pal.Text).SingleLine().Ellipsis("…").Tooltip(item.path)
						a.settingsNote(c, item.detail, a.pal.Muted)
					})
					disabled := a.skillDraft.busy || a.mcpBusy || a.skillUI.mode != ""
					if a.settingsSoftAction(c, "skill-edit-"+item.key, "编辑", settingsNeutral, disabled).Clicked() {
						item.edit()
					}
					if a.settingsSoftAction(c, "skill-toggle-"+item.key, item.toggle, settingsNeutral, disabled || item.coreProtected).Clicked() {
						item.change()
					}
				})
			})
		}
	})
}

type cliIntegrationsClient interface {
	ListCLIIntegrations(context.Context, protocol.ListCLIIntegrationsRequest) (protocol.ListCLIIntegrationsResponse, error)
	SetCLIIntegrationEnabled(context.Context, protocol.SetCLIIntegrationEnabledRequest) error
}

func (a *App) loadCLIIntegrations() {
	if a.cliBusy {
		return
	}
	client, ok := any(a.piClient()).(cliIntegrationsClient)
	if !ok || client == nil {
		return
	}
	a.cliBusy = true
	a.cliErr = ""
	root, epoch := a.projectRoot, a.cliEpoch
	a.runCapabilityWork(func() {
		res, err := client.ListCLIIntegrations(context.Background(), protocol.ListCLIIntegrationsRequest{ProjectRoot: root})
		a.onMain(func() {
			if epoch != a.cliEpoch || root != a.projectRoot {
				return
			}
			a.cliBusy = false
			a.cliLoaded = true
			if err != nil {
				a.cliErr = err.Error()
			} else {
				a.cliIntegrations = res.Items
			}
			if a.cliRefreshPending {
				a.cliRefreshPending = false
				a.loadCLIIntegrations()
			}
			a.invalidate()
		})
	})
}

func (a *App) toggleCLIIntegration(id string, enabled bool) {
	if a.cliBusy {
		return
	}
	client, ok := any(a.piClient()).(cliIntegrationsClient)
	if !ok || client == nil {
		a.cliErr = "sidecar 未连接"
		a.invalidate()
		return
	}
	a.cliBusy = true
	a.cliErr = ""
	root, epoch := a.projectRoot, a.cliEpoch
	a.runCapabilityWork(func() {
		err := client.SetCLIIntegrationEnabled(context.Background(), protocol.SetCLIIntegrationEnabledRequest{
			ProjectRoot: root,
			ID:          id,
			Enabled:     enabled,
		})
		a.onMain(func() {
			if epoch != a.cliEpoch || root != a.projectRoot {
				if err != nil {
					a.showActionError(fmt.Errorf("更新工作区 CLI 集成失败：%w", err))
				}
				if root == a.projectRoot && a.piClient() != nil {
					if a.cliBusy {
						a.cliRefreshPending = true
					} else {
						a.loadCLIIntegrations()
					}
				}
				return
			}
			a.cliBusy = false
			if err != nil {
				a.cliErr = err.Error()
			} else {
				for i := range a.cliIntegrations {
					if a.cliIntegrations[i].ID == id {
						a.cliIntegrations[i].Enabled = enabled
					}
				}
			}
			if a.cliRefreshPending {
				a.cliRefreshPending = false
				a.loadCLIIntegrations()
			}
			a.invalidate()
		})
	})
}

func (a *App) cliSection(c *ui.Context) {
	if !a.cliLoaded && !a.cliBusy && a.piClient() != nil {
		a.loadCLIIntegrations()
	}
	if a.cliErr != "" {
		a.settingsError(c, "CLI 探测提示", a.cliErr)
	}
	if len(a.cliIntegrations) == 0 {
		message := "未检测到可用的本地 CLI 集成（点击上方刷新重新探测）。"
		switch {
		case a.cliBusy:
			message = "正在检测本地 CLI 集成…"
		case a.cliErr != "":
			message = "CLI 集成状态读取失败，请刷新重试。"
		case a.piClient() == nil:
			message = "sidecar 未连接，无法检测本地 CLI 集成。"
		}
		a.settingsNote(c, message, a.pal.Muted)
		return
	}
	ui.Column(c.Key("cli-capability-cards")).FillWidth().Gap(theme.Space2).Children(func() {
		for _, item := range a.cliIntegrations {
			a.cliIntegrationCard(c, item)
		}
	})
}

func (a *App) cliIntegrationCard(c *ui.Context, it protocol.CLIIntegrationStatus) {
	st := bizcomponents.CapabilityCardStatusDisabled
	msg := it.Detail
	if !it.Installed {
		st = bizcomponents.CapabilityCardStatusError
		if msg == "" {
			msg = "未安装 " + it.Command
		}
	} else if !it.Authenticated {
		st = bizcomponents.CapabilityCardStatusNeedsAuth
		if msg == "" {
			msg = "未登录认证"
		}
	} else if it.Enabled {
		st = bizcomponents.CapabilityCardStatusOK
		if msg == "" && it.Version != "" {
			msg = it.Version
		}
	}
	bizcomponents.CapabilityCard(c.Key("cli-card-"+it.ID), bizcomponents.CapabilityCardProps{
		Model: bizcomponents.CapabilityCardModel{ID: it.ID, Kind: bizcomponents.CapabilityCardKindCLI, Name: it.Name,
			Description: it.Command, ScopeLabel: "本机 CLI", Status: st, StatusMessage: msg,
			Enabled: it.Enabled, CanToggle: it.Installed, Busy: a.cliBusy},
		Sound:    a.clickAudioService(),
		OnToggle: func(id string, enabled bool) { a.toggleCLIIntegration(id, enabled) },
	})
}
func (a *App) openCapabilityMCP(name string) {
	if a.mcpBusy || a.skillDraft.busy {
		return
	}
	for _, sc := range a.mcpConfig {
		if sc.Name != name {
			continue
		}
		a.beginCapability()
		s := &a.skillUI
		s.mode, s.id, s.name, s.description = "edit", sc.Name, sc.Name, sc.Description
		// Serialize only known protocol fields to take a detached snapshot of maps
		// and OAuth metadata; later edits on the connector page must cause a conflict.
		data, _ := json.Marshal(sc)
		var original protocol.McpServerConfig
		_ = json.Unmarshal(data, &original)
		s.mcp.original = &original
		s.mcp.command, s.mcp.args, s.mcp.url = sc.Command, strings.Join(sc.Args, "\n"), sc.URL
		encode := func(v map[string]string) string {
			if len(v) == 0 {
				return "{}"
			}
			raw, _ := json.MarshalIndent(v, "", "  ")
			return string(raw)
		}
		s.mcp.env, s.mcp.headers = encode(sc.Env), encode(sc.Headers)
		if sc.Type == "http" {
			s.mcp.transport = "HTTP 服务"
		} else if sc.Type == "sse" {
			s.mcp.transport = "HTTP 服务"
			a.mcpErr = "不再支持已废弃的 SSE 传输协议，请改用 Streamable HTTP（http）后保存"
		}
		return
	}
}

func parseCapabilityMap(raw, title string) (map[string]string, error) {
	return business.ParseCapabilityMap(raw, title)
}
func (a *App) capabilityMCPConfig() (protocol.McpServerConfig, error) {
	s := &a.skillUI
	d := &s.mcp
	var sc protocol.McpServerConfig
	if d.original != nil {
		found := false
		for _, current := range a.mcpConfig {
			if current.Name == d.original.Name {
				found = true
				if !connectors.EqualConfig(current, *d.original) {
					return sc, fmt.Errorf("此能力已被修改，请重新打开；当前草稿已保留")
				}
			}
		}
		if !found {
			return sc, fmt.Errorf("此能力已移除，请返回列表重新添加")
		}
	}
	fields := business.SharedMCPForm{Name: s.name, Description: s.description, Transport: d.transport, Command: d.command, Args: d.args,
		Env: d.env, URL: d.url, Headers: d.headers}
	return fields.Config(d.original, a.mcpConfig)
}
func (a *App) saveCapabilityMCP() {
	if a.mcpBusy || a.skillDraft.busy {
		return
	}
	sc, err := a.capabilityMCPConfig()
	if err != nil {
		a.skillUI.err = err.Error()
		a.invalidate()
		return
	}
	a.skillUI.err = ""
	next := make([]protocol.McpServerConfig, 0, len(a.mcpConfig)+1)
	for _, current := range a.mcpConfig {
		if a.skillUI.mcp.original == nil || current.Name != a.skillUI.mcp.original.Name {
			next = append(next, current)
		}
	}
	next = append(next, sc)
	epoch := a.skillUI.epoch
	a.pushMCPConfig(next, func() {
		if a.skillUI.epoch == epoch {
			a.closeSkill()
		}
	})
}
