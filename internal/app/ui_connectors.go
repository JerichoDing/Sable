package app

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/business"
	"mygo-pilot/internal/icons"
	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/services/connectors"
	"mygo-pilot/internal/theme"
)

type connectorController struct {
	mcpServers        []protocol.McpServerInfo
	mcpConfig         []protocol.McpServerConfig
	mcpDraft          mcpFormDraft
	mcpBusy           bool
	mcpErr            string
	mcpRead, mcpWrite business.MutationGuard
	mcpWriterOverride mcpConfigWriter
	connectorUI       connectorUIState
	connectorImport   connectorImportState
}

// States: directory/search, custom detail, collapsed/expanded server, edit,
// pending authorization, connecting/saving (native disabled), error preserving
// draft, and reversible delete confirmation.
type connectorUIState struct {
	formEpoch                           uint64
	custom, creating, advanced          bool
	query, expanded, editing, deleting  string
	category, catalogDetail, connecting string
	refocus                             string
}

func (a *App) restoreConnectorFocus(key string, el ui.Element) {
	if a.connectorUI.refocus == key {
		el.Focus()
		a.connectorUI.refocus = ""
	}
}

func (a *App) mcpSection(c *ui.Context) {
	root := ui.Column(c.Key("mcp-section")).FillWidth().Gap(theme.Space4)
	root.Children(func() {
		if a.mcpErr != "" {
			a.settingsError(c, "连接器错误", a.mcpErr)
		}
		if a.connectorUI.catalogDetail != "" && !a.connectorUI.custom {
			for _, preset := range connectorPresets {
				if preset.id == a.connectorUI.catalogDetail {
					a.connectorCatalogDetail(c, preset)
					return
				}
			}
		}
		if a.connectorUI.custom {
			ui.Row(c).FillWidth().Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
				back := a.iconButton(c, icons.ChevronLeft, theme.IconSmall, a.pal.Text, "返回连接器列表")
				if back.Clicked() {
					a.connectorUI.custom = false
					a.connectorUI.creating = false
					a.connectorUI.refocus = "自定义连接器"
				}
				ui.Text(c, "其他 MCP 服务器").FontSize(theme.FontBody).FontWeight(theme.WeightLabel).TextColor(a.pal.Text).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
			})
			if a.connectorUI.creating {
				a.mcpForm(c)
			} else {
				ui.Column(c).FillWidth().Padding(theme.Space3).Radius(theme.RadiusCard).Background(a.pal.Card).Border(theme.BorderHairline, a.pal.Hairline).Children(func() {
					a.connectorHeading(c, "其他 MCP 服务器", "填地址或命令，或从 Claude Desktop、Cursor、VS Code 导入", func() {
						addBtn := a.settingsAction(c, "mcp-custom-add", "添加", settingsNeutral, a.mcpBusy).Label("添加自定义连接器")
						a.restoreConnectorFocus("mcp-custom-add", addBtn)
						if addBtn.Clicked() {
							a.beginMCPCreate()
						}
					})
				})
				if len(a.mcpServers) == 0 {
					a.settingsNote(c, "尚未配置 MCP 服务器；点击上方「添加」配置地址、命令或从其他应用导入。", a.pal.Muted).Label("自定义连接器空态")
				}
			}
		} else {
			ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
				a.settingsInput(c, &a.connectorUI.query, "搜索连接器", "搜索连接器", false).Grow(1).Basis(0).MinWidth(theme.SettingsSliderWidth)
				customBtn := a.settingsAction(c, "自定义连接器", "＋ 自定义", settingsNeutral, false)
				a.restoreConnectorFocus("自定义连接器", customBtn)
				if customBtn.Clicked() {
					a.connectorUI.custom = true
				}
				if a.settingsAction(c, "mcp-refresh", "刷新", settingsQuiet, a.mcpBusy).Clicked() {
					a.updateMCPConnection("")
				}
			})
		}
		if a.connectorUI.creating && a.connectorUI.custom {
			return
		}
		query := strings.ToLower(strings.TrimSpace(a.connectorUI.query))
		for _, sv := range a.mcpServers {
			if !a.connectorUI.custom && query != "" && !strings.Contains(strings.ToLower(sv.Name+" "+mcpTransportLabel(sv)), query) {
				continue
			}
			a.connectorServer(c.Key("connector-"+sv.Name), sv)
		}
		if !a.connectorUI.custom {
			a.connectorCatalog(c)
		}

	})
	// Escape in a sub-page steps back one level and restores focus to its trigger.
	if root.FocusWithin() && (a.connectorUI.creating || a.connectorUI.custom || a.connectorUI.catalogDetail != "") && root.OverlayShortcut(0, ui.KeyEscape) {
		switch {
		case a.connectorUI.creating:
			a.connectorUI.creating = false
			a.mcpErr = ""
			a.connectorUI.refocus = "mcp-custom-add"
		case a.connectorUI.custom:
			a.connectorUI.custom = false
			a.connectorUI.refocus = "自定义连接器"
		case a.connectorUI.catalogDetail != "":
			id := a.connectorUI.catalogDetail
			a.connectorUI.catalogDetail = ""
			a.connectorUI.refocus = "catalog-open-" + id
		}
	}
}
func (a *App) connectorHeading(c *ui.Context, name, hint string, action func()) {
	ui.Row(c).FillWidth().Gap(theme.Space3).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Size(theme.ConnectorMarkSize, theme.ConnectorMarkSize).Shrink(0).Radius(theme.RadiusCard).Background(a.pal.Card).Border(theme.BorderHairline, a.pal.Hairline).Center().Children(func() {
			ui.Icon(c, icons.Plug).Size(theme.ConnectorGlyphSize, theme.ConnectorGlyphSize).TextColor(a.pal.Muted)
		})
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(theme.Space1).Children(func() {
			ui.Text(c, name).FontSize(theme.FontSecondary).FontWeight(theme.WeightLabel).TextColor(a.pal.Text).SingleLine().Ellipsis("…").Tooltip(name)
			if hint != "" {
				ui.Text(c, hint).FontSize(theme.FontCaption).TextColor(a.pal.Muted).Wrap()
			}
		})
		if action != nil {
			action()
		}
	})
}
func (a *App) connectorServer(c *ui.Context, sv protocol.McpServerInfo) {
	ui.Column(c).FillWidth().Padding(theme.Space3).Gap(theme.Space3).Background(a.pal.Card).Border(theme.BorderHairline, a.pal.Hairline).Radius(theme.RadiusCard).Children(func() {
		status := business.MCPServerStatus(sv)
		a.connectorHeading(c, sv.Name, status.Detail, func() {
			label := "管理"
			if a.connectorUI.expanded == sv.Name {
				label = "收起"
			}
			if a.settingsAction(c, "mcp-details-"+sv.Name, label, settingsNeutral, false).Label("连接器管理 " + sv.Name).Clicked() {
				if a.connectorUI.expanded == sv.Name {
					a.connectorUI.expanded = ""
				} else {
					a.connectorUI.expanded = sv.Name
				}
			}
		})
		if sv.Error != "" {
			a.settingsNote(c, sv.Error, a.pal.Danger)
		}
		if a.connectorUI.expanded != sv.Name {
			return
		}
		ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).Children(func() {
			if a.settingsAction(c, "mcp-edit-"+sv.Name, "编辑", settingsNeutral, a.mcpBusy || sv.Config == nil).Clicked() {
				a.editMCPServer(sv.Name)
			}
			disabled := sv.Config != nil && sv.Config.Disabled
			label := "停用"
			if disabled {
				label = "启用"
			}
			if a.settingsAction(c, "mcp-toggle-"+sv.Name, label, settingsNeutral, a.mcpBusy || sv.Config == nil).Clicked() {
				a.toggleMCPServer(sv.Name)
			}
			if status.Reconnect {
				label := "重新连接"
				if a.mcpBusy && a.connectorUI.connecting == sv.Name {
					label = "连接中…"
				}
				if a.settingsAction(c, "mcp-auth-"+sv.Name, label, settingsNeutral, a.mcpBusy).Clicked() {
					a.updateMCPConnection(sv.Name)
				}
			}
			removing := a.connectorUI.deleting == sv.Name
			label = "移除"
			if removing {
				label = "确认移除"
			}
			if a.settingsAction(c, "mcp-delete-"+sv.Name, label, settingsDanger, a.mcpBusy).Clicked() {
				if removing {
					a.deleteMCPServer(sv.Name)
				} else {
					a.connectorUI.deleting = sv.Name
				}
			}
			if removing && a.settingsAction(c, "mcp-delete-cancel-"+sv.Name, "取消", settingsNeutral, a.mcpBusy).Clicked() {
				a.connectorUI.deleting = ""
			}
		})
		if len(sv.Tools) > 0 {
			ui.Column(c).FillWidth().Gap(theme.Space2).Children(func() {
				for _, tool := range sv.Tools {
					ui.Column(c).FillWidth().Gap(theme.SpaceHalf).Children(func() {
						ui.Text(c, tool.Name).FontSize(theme.FontSecondary).TextColor(a.pal.Text).Wrap()
						if tool.Description != "" {
							ui.Text(c, tool.Description).FontSize(theme.FontCaption).TextColor(a.pal.Muted).Wrap()
						}
					})
				}
			})
		}
	})
}

func (a *App) beginMCPCreate() {
	a.connectorUI.formEpoch++
	if a.connectorUI.editing != "" {
		a.mcpDraft = mcpFormDraft{}
	}
	if a.mcpDraft.name == "" && a.mcpDraft.command == "" && a.mcpDraft.url == "" {
		a.mcpDraft.transport = 1
		a.mcpDraft.oauthEnabled = true
	}
	a.connectorUI.editing, a.connectorUI.deleting = "", ""
	a.connectorUI.custom, a.connectorUI.creating = true, true
	a.mcpErr = ""
}
func (a *App) editMCPServer(name string) {
	for _, sc := range a.mcpConfig {
		if sc.Name != name {
			continue
		}
		a.connectorUI.formEpoch++
		a.mcpDraft = mcpFormDraft{name: sc.Name, command: sc.Command, url: sc.URL}
		if len(sc.Args) > 0 {
			data, _ := json.Marshal(sc.Args)
			a.mcpDraft.args = string(data)
		}
		if sc.Type == "http" {
			a.mcpDraft.transport = 1
		} else if sc.Type == "sse" {
			a.mcpDraft.transport = 2
		}
		if sc.OAuth != nil {
			a.mcpDraft.oauthEnabled = true
			a.mcpDraft.clientID = sc.OAuth.ClientID
			a.mcpDraft.authorizeURL = sc.OAuth.AuthorizeURL
			a.mcpDraft.tokenURL = sc.OAuth.TokenURL
			a.mcpDraft.registerURL = sc.OAuth.RegisterURL
			a.mcpDraft.scopes = strings.Join(sc.OAuth.Scopes, " ")
			a.mcpDraft.clientSecretRequired = sc.OAuth.ClientSecretRequired
		}
		a.connectorUI.custom, a.connectorUI.creating = true, true
		a.connectorImport.active = false
		a.connectorUI.editing = name
		a.mcpErr = ""
		return
	}
}

func mcpTransportLabel(sv protocol.McpServerInfo) string {
	if sv.Config == nil || sv.Config.Type == "" {
		return "stdio"
	}
	return sv.Config.Type
}

// Capture the reader and its ticket on the UI thread. A write or a new scope
// invalidates this read before either its status or its configuration can land.
func (a *App) loadMCP() {
	client := a.piClient()
	if client == nil || a.mcpBusy {
		return
	}
	a.mcpRead.Invalidate() // a resources-changed event supersedes an older listing
	ticket, _ := a.mcpRead.Start(a.projectRoot)
	a.runCapabilityWork(func() {
		res, err := client.ListMCPServers(context.Background())
		a.onMain(func() {
			if !a.mcpRead.Finish(ticket) {
				return
			}
			if err != nil {
				a.mcpErr = err.Error()
				return
			}
			a.mcpErr = ""
			a.mcpServers, a.mcpConfig = res.Servers, mcpConfigFromServers(res.Servers)
		})
	})
}

// mcpDraft 是 MCP server 表单草稿。
type mcpFormDraft struct {
	name, command, args, url                              string
	clientID, authorizeURL, tokenURL, registerURL, scopes string
	transport                                             int
	oauthEnabled                                          bool
	clientSecretRequired                                  bool
}

// Advanced fields are hidden until requested; automatic OAuth discovery is the
// default for new remote connections. All editing controls remain inert while saving.
func (a *App) mcpForm(c *ui.Context) {
	ui.Column(c).FillWidth().Disabled(a.mcpBusy).Padding(theme.Space3).Gap(theme.Space4).Background(a.pal.Card).Border(theme.BorderHairline, a.pal.Hairline).Radius(theme.RadiusCard).Children(func() {
		title := "其他 MCP 服务器"
		if a.connectorUI.editing != "" {
			title = "编辑连接器"
		}
		a.connectorHeading(c, title, "填地址或命令，或从 Claude Desktop、Cursor、VS Code 导入", nil)
		w, _ := c.Size()
		formInset := theme.ConnectorFormInset
		if w < theme.NarrowViewportWidth {
			formInset = 0
		}
		ui.Column(c).FillWidth().Padding(0, 0, 0, formInset).Gap(theme.Space2).Children(func() {
			mode := 0
			if a.mcpDraft.transport == 0 {
				mode = 1
			}
			if a.connectorImport.active {
				mode = 2
			}
			labels := []string{"地址", "命令", "从其他应用导入"}
			if a.connectorUI.editing != "" {
				labels = labels[:2]
			}
			if a.settingsSegmentSized(c, &mode, true, labels...) {
				a.mcpErr = ""
				a.connectorImport.active = mode == 2
				if mode == 2 {
					if !a.connectorImport.scanned {
						a.scanConnectorImports()
					}
				} else if mode == 1 {
					a.mcpDraft.transport = 0
				} else {
					a.mcpDraft.transport = 1
				}
			}
			if a.connectorImport.active {
				a.connectorImportForm(c)
				return
			}

			a.settingsInput(c, &a.mcpDraft.name, "mcp-name", "名字", a.mcpBusy).Label("连接器名称").FillWidth()
			a.mcpConnectionInputs(c, &a.mcpDraft, "mcp", a.mcpBusy)
			if a.mcpDraft.transport != 0 {
				title := "高级设置"
				if a.connectorUI.advanced {
					title = "收起高级设置"
				}
				if a.settingsAction(c, "mcp-advanced", title, settingsQuiet, a.mcpBusy).Clicked() {
					a.connectorUI.advanced = !a.connectorUI.advanced
				}
				if a.connectorUI.advanced {
					legacy := a.mcpDraft.transport == 2
					ui.Checkbox(c, &legacy, "使用旧版 SSE 传输").Label("mcp-legacy-sse")
					if legacy {
						a.mcpDraft.transport = 2
					} else {
						a.mcpDraft.transport = 1
					}
					ui.Checkbox(c, &a.mcpDraft.oauthEnabled, "需要时使用浏览器登录").Label("mcp-oauth-enabled")
					if a.mcpDraft.oauthEnabled {
						ui.Text(c, "通常会自动发现登录地址；仅在服务商要求时填写以下信息。").FontSize(theme.FontCaption).TextColor(a.pal.Muted).Wrap()
						a.settingsInput(c, &a.mcpDraft.clientID, "mcp-client-id", "Client ID（可选）", a.mcpBusy).FillWidth()
						a.settingsInput(c, &a.mcpDraft.scopes, "mcp-scopes", "Scopes（空格分隔，可选）", a.mcpBusy).FillWidth()
						a.settingsInput(c, &a.mcpDraft.authorizeURL, "mcp-authorize-url", "Authorize URL（可选）", a.mcpBusy).FillWidth()
						a.settingsInput(c, &a.mcpDraft.tokenURL, "mcp-token-url", "Token URL（可选）", a.mcpBusy).FillWidth()
						a.settingsInput(c, &a.mcpDraft.registerURL, "mcp-register-url", "Register URL（可选）", a.mcpBusy).FillWidth()
						ui.Checkbox(c, &a.mcpDraft.clientSecretRequired, "Token 需要 client secret").Label("mcp-client-secret-required")
					}
				}
			}
			ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).Justify(ui.End).Children(func() {
				if a.settingsAction(c, "mcp-cancel", "取消", settingsNeutral, a.mcpBusy).Label("取消编辑连接器").Clicked() {
					a.connectorUI.creating = false
					a.mcpErr = ""
					a.connectorUI.refocus = "mcp-custom-add"
				}
				title := "添加"
				if a.connectorUI.editing != "" {
					title = "保存"
				}
				if a.mcpBusy {
					title = "连接中…"
				}
				incomplete := a.mcpDraft.fields().Incomplete()
				if a.settingsAction(c, "mcp-add", title, settingsPrimary, a.mcpBusy || incomplete).Clicked() {
					a.addMCPServer()
				}
			})
		})
	})
}

func (a *App) addMCPServer() {
	if a.mcpBusy {
		return
	}
	sc, err := a.connectorDraftConfig()
	if err != nil {
		a.mcpErr = err.Error()
		a.invalidate()
		return
	}
	next := make([]protocol.McpServerConfig, 0, len(a.mcpConfig)+1)
	for _, current := range a.mcpConfig {
		if current.Name != a.connectorUI.editing {
			next = append(next, current)
		}
	}
	next = append(next, sc)
	a.pushMCPConfig(next, func() {
		a.mcpDraft = mcpFormDraft{}
		a.connectorUI.creating, a.connectorUI.advanced = false, false
		a.connectorUI.editing, a.connectorUI.query = "", ""
		a.connectorUI.expanded = sc.Name
	})
}
func (d mcpFormDraft) fields() business.MCPForm {
	return business.MCPForm{Name: d.name, Command: d.command, Args: d.args, URL: d.url, Transport: d.transport,
		OAuthEnabled: d.oauthEnabled, ClientID: d.clientID, AuthorizeURL: d.authorizeURL, TokenURL: d.tokenURL,
		RegisterURL: d.registerURL, Scopes: d.scopes, ClientSecretRequired: d.clientSecretRequired}
}
func (a *App) connectorDraftConfig() (protocol.McpServerConfig, error) {
	return a.mcpDraft.fields().Config(a.connectorUI.editing, a.mcpConfig)
}

// The team and shared capability forms use the same literal field parsers.
func validMCPURL(value string) bool               { return business.ValidMCPURL(value) }
func parseMCPArgs(value string) ([]string, error) { return business.ParseMCPArgs(value) }

func (a *App) toggleMCPServer(name string) {
	next := make([]protocol.McpServerConfig, 0, len(a.mcpConfig))
	for _, sc := range a.mcpConfig {
		if sc.Name == name {
			sc.Disabled = !sc.Disabled
		}
		next = append(next, sc)
	}
	a.pushMCPConfig(next, nil)
}

func (a *App) deleteMCPServer(name string) {
	next := make([]protocol.McpServerConfig, 0, len(a.mcpConfig))
	for _, sc := range a.mcpConfig {
		if sc.Name != name {
			next = append(next, sc)
		}
	}
	a.pushMCPConfig(next, func() {
		a.connectorUI.deleting = ""
		if a.connectorUI.expanded == name {
			a.connectorUI.expanded = ""
		}
	})
}

// mcpConfigDraft 以缓存为底（首次为空则空表；setMCPConfig 前先拉全量
// 避免覆盖丢项——listMCP 不含 disabled 项，配置文件才是真相：改由
// sidecar setMCPConfig 返回全量并同步缓存）。
func (a *App) mcpConfigDraft() []protocol.McpServerConfig {
	return a.mcpConfig
}

// Config writes and OAuth handshakes can take seconds; never wait on the UI
// thread. The form remains disabled until completion and is cleared on success.
type mcpConfigWriter interface {
	SetMCPConfig(context.Context, []protocol.McpServerConfig) (protocol.ListMCPServersResponse, error)
}

func (a *App) pushMCPConfig(next []protocol.McpServerConfig, success func()) {
	client := a.mcpWriterOverride
	if client == nil {
		client = a.piClient()
	}
	a.pushMCPConfigWith(client, next, success)
}

// Narrow writer boundary allows deterministic tests without a live sidecar.
func (a *App) pushMCPConfigWith(client mcpConfigWriter, next []protocol.McpServerConfig, success func()) {
	if a.mcpBusy {
		return
	}
	if client == nil {
		a.connectorUI.connecting = ""
		a.mcpErr = "sidecar 未连接"
		a.invalidate()
		return
	}
	ticket, ok := a.beginMCPWrite()
	if !ok {
		return
	}
	base := append([]protocol.McpServerConfig(nil), a.mcpConfig...)
	// Replacing the catalog is independent of closing/clearing a form. Both
	// connector editors (and the import selection) can be replaced while away.
	ui, draft, shared := a.connectorUI, a.mcpDraft, a.skillUI
	scan, picked := a.connectorImport.epoch, maps.Clone(a.connectorImport.picked)
	a.runCapabilityWork(func() {
		next, res, err := persistMCPChanges(context.Background(), client, base, next)
		a.onMain(func() {
			if !a.mcpWrite.Finish(ticket) {
				return
			}
			same := a.connectorUI == ui && a.mcpDraft == draft && a.skillUI == shared &&
				scan == a.connectorImport.epoch && maps.Equal(picked, a.connectorImport.picked)
			a.mcpBusy, a.connectorUI.connecting = false, ""
			if err != nil {
				if same {
					a.mcpErr = err.Error()
				}
				return
			}
			a.mcpConfig, a.mcpServers = next, res.Servers
			if same && success != nil {
				success()
			}
		})
	})
}

func (a *App) beginMCPWrite() (business.AsyncTicket, bool) {
	if a.mcpBusy {
		return business.AsyncTicket{}, false
	}
	t, ok := a.mcpWrite.Start(a.projectRoot)
	if ok {
		a.mcpRead.Invalidate()
		a.mcpBusy, a.mcpErr = true, ""
		a.invalidate()
	}
	return t, ok
}

func (a *App) updateMCPConnection(name string) {
	if a.mcpBusy {
		return
	}
	client := a.piClient()
	if client == nil {
		a.mcpErr = "sidecar 未连接"
		a.invalidate()
		return
	}
	t, ok := a.beginMCPWrite()
	if !ok {
		return
	}
	a.connectorUI.connecting = name
	a.runCapabilityWork(func() {
		var res protocol.ListMCPServersResponse
		var err error
		if name == "" {
			res, err = client.ReloadMCP(context.Background())
		} else {
			res, err = client.ConnectMCPServer(context.Background(), protocol.ConnectMCPServerRequest{Name: name})
		}
		a.onMain(func() {
			if !a.mcpWrite.Finish(t) {
				return
			}
			a.mcpBusy, a.connectorUI.connecting = false, ""
			if err != nil {
				a.mcpErr = err.Error()
				return
			}
			a.mcpServers, a.mcpConfig = res.Servers, mcpConfigFromServers(res.Servers)
		})
	})
}

func mcpConfigFromServers(servers []protocol.McpServerInfo) []protocol.McpServerConfig {
	cfg := make([]protocol.McpServerConfig, 0, len(servers))
	for _, sv := range servers {
		if sv.Config == nil {
			continue
		}
		cfg = append(cfg, protocol.McpServerConfig{
			Name: sv.Name, Description: sv.Config.Description, Type: sv.Config.Type, Command: sv.Config.Command,
			URL: sv.Config.URL, Args: sv.Config.Args, Env: sv.Config.Env, Headers: sv.Config.Headers, Cwd: sv.Config.Cwd,
			OAuth: sv.Config.OAuth, Disabled: sv.Config.Disabled,
		})
	}
	return cfg
}

func splitArgs(s string) []string {
	var out []string
	for _, f := range strings.Fields(s) {
		if f != "" {
			out = append(out, f)
		}
	}
	return out
}

// Read failures abort writes. The production client always implements the
// reader; a writer-only fake remains useful for deterministic UI scheduling.
func persistMCPChanges(ctx context.Context, client mcpConfigWriter, base, next []protocol.McpServerConfig) ([]protocol.McpServerConfig, protocol.ListMCPServersResponse, error) {
	var res protocol.ListMCPServersResponse
	var err error
	if reader, ok := client.(interface {
		ListMCPServers(context.Context) (protocol.ListMCPServersResponse, error)
	}); ok {
		var current protocol.ListMCPServersResponse
		current, err = reader.ListMCPServers(ctx)
		if err != nil {
			return nil, res, err
		}
		for _, server := range current.Servers {
			if server.Config == nil {
				return nil, res, fmt.Errorf("无法读取完整 MCP 配置，未覆盖原文件")
			}
		}
		next, err = connectors.MergeEdits(base, next, mcpConfigFromServers(current.Servers))
		if err != nil {
			return nil, res, err
		}
	}
	res, err = client.SetMCPConfig(ctx, next)
	return next, res, err
}

// Shared connection fields; ownership, save destination and OAuth lifecycle are
// supplied by the global connector or team capability page.
func (a *App) mcpConnectionInputs(c *ui.Context, d *mcpFormDraft, prefix string, busy bool) {
	if d.transport == 0 {
		a.settingsInput(c, &d.command, prefix+"-command", "命令（如 bunx）", busy).FillWidth()
		a.settingsInput(c, &d.args, prefix+"-args", "参数，可使用引号或 JSON 数组", busy).FillWidth()
	} else {
		a.settingsInput(c, &d.url, prefix+"-url", "https://…", busy).FillWidth()
	}
}
