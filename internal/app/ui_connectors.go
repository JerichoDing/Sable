package app

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"

	"github.com/egoist/mygo/ui"

	"sable/internal/business"
	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/protocol"
	"sable/internal/services/connectors"
	"sable/internal/theme"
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
	baseline                            mcpFormDraft
	discard                             bool
	formEpoch                           uint64
	formFocus                           bool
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
		if a.mcpErr != "" && !a.connectorUI.creating {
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
			ui.Column(c).FillWidth().Padding(theme.Space3).Radius(theme.RadiusCard).Background(a.pal.Card).Border(theme.BorderHairline, a.pal.Hairline).Children(func() {
				a.connectorHeading(c, "其他 MCP 服务器", "填地址或命令，或从 Claude Desktop、Cursor、VS Code 导入", func() {
					addBtn := a.settingsAction(c, "mcp-custom-add", "添加", settingsNeutral, a.mcpBusy).Label("添加自定义连接器")
					a.restoreConnectorFocus("mcp-custom-add", addBtn)
					if addBtn.Clicked() {
						a.beginMCPCreate()
					}
					if a.connectorUI.creating && a.connectorUI.editing == "" {
						a.mcpFormOverlay(c, addBtn)
					}
				})
			})
			if len(a.mcpServers) == 0 && !a.connectorUI.creating {
				a.settingsNote(c, "尚未配置 MCP 服务器；点击上方「添加」配置地址、命令或从其他应用导入。", a.pal.Muted).Label("自定义连接器空态")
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
	if root.FocusWithin() && !a.connectorUI.creating && (a.connectorUI.custom || a.connectorUI.catalogDetail != "") && root.OverlayShortcut(0, ui.KeyEscape) {
		switch {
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
	root := ui.Column(c).FillWidth().Padding(theme.Space3).Gap(theme.Space3).Background(a.pal.Card).Border(theme.BorderHairline, a.pal.Hairline).Radius(theme.RadiusCard)
	root.Children(func() {
		status := business.MCPServerStatus(sv)
		expanded := a.connectorUI.expanded == sv.Name
		heading := ui.ButtonBase(c.Key("mcp-details-" + sv.Name)).Label("连接器管理 " + sv.Name).Expanded(expanded).
			FillWidth().MinHeight(theme.SettingsControlHeight).Radius(theme.RadiusInput).Gap(theme.Space3).AlignItems(ui.Center).Disabled(a.mcpBusy)
		a.settingsControlFeedback(c, heading, ui.Transparent, expanded, a.mcpBusy)
		a.restoreConnectorFocus("mcp-details-"+sv.Name, heading)
		heading.Children(func() {
			ui.Box(c).Size(theme.ConnectorMarkSize, theme.ConnectorMarkSize).Shrink(0).Radius(theme.RadiusCard).Background(a.pal.Card).Border(theme.BorderHairline, a.pal.Hairline).Center().Children(func() {
				ui.Icon(c, icons.Plug).Size(theme.ConnectorGlyphSize, theme.ConnectorGlyphSize).TextColor(a.pal.Muted)
			})
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(theme.Space1).Children(func() {
				ui.Text(c, sv.Name).FontSize(theme.FontSecondary).FontWeight(theme.WeightLabel).TextColor(a.pal.Text).SingleLine().Ellipsis("…").Tooltip(sv.Name)
				ui.Text(c, status.Detail).FontSize(theme.FontCaption).TextColor(a.pal.Muted).Wrap()
			})
			chevron := ui.Icon(c, icons.ChevronDown).Size(theme.IconSmall, theme.IconSmall).TextColor(a.pal.Muted).Shrink(0)
			if expanded {
				chevron.Rotate(180)
			}
		})
		if heading.Clicked() {
			a.connectorUI.deleting = ""
			if expanded {
				a.connectorUI.expanded = ""
			} else {
				a.connectorUI.expanded = sv.Name
			}
		}
		if sv.Error != "" {
			a.settingsNote(c, sv.Error, a.pal.Danger)
		}
		if a.connectorUI.expanded != sv.Name {
			return
		}
		ui.Text(c, "连接方式 · "+mcpTransportLabel(sv)).FontSize(theme.FontCaption).TextColor(a.pal.Muted).Wrap()
		ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).Children(func() {
			edit := a.settingsAction(c, "mcp-edit-"+sv.Name, "编辑", settingsNeutral, a.mcpBusy || sv.Config == nil)
			a.restoreConnectorFocus("mcp-edit-"+sv.Name, edit)
			if edit.Clicked() {
				a.editMCPServer(sv.Name)
			}
			if a.connectorUI.creating && a.connectorUI.editing == sv.Name {
				a.mcpFormOverlay(c, edit)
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
			anchor := a.settingsAction(c, "mcp-delete-"+sv.Name, "移除", settingsDanger, a.mcpBusy).Role(ui.RolePopUpButton).Expanded(a.connectorUI.deleting == sv.Name)
			a.restoreConnectorFocus("mcp-delete-"+sv.Name, anchor)
			if anchor.Clicked() {
				a.connectorUI.deleting, a.mcpErr = sv.Name, ""
			}
			open := a.connectorUI.deleting == sv.Name
			components.Popover(c, anchor, &open, components.PopoverOptions{Key: "mcp-delete-confirm", Width: theme.ComposerMenuWidth, Label: "移除连接器确认"}, func(panel ui.Element) {
				panel.AttachTo(anchor, ui.AnchorBottomEnd, ui.AnchorTopEnd).Gap(theme.Space2)
				ui.Text(c, "移除连接器？").FontSize(theme.FontSecondary).FontWeight(theme.WeightLabel).TextColor(a.pal.Text)
				a.settingsNote(c, "将移除本地连接配置。", a.pal.Muted)
				if a.mcpErr != "" {
					a.settingsNote(c, a.mcpErr, a.pal.Danger)
				}
				ui.Row(c).FillWidth().Gap(theme.Space2).Justify(ui.End).Children(func() {
					if a.settingsAction(c, "mcp-delete-cancel-"+sv.Name, "取消", settingsNeutral, a.mcpBusy).Clicked() {
						open = false
						anchor.Focus()
					}
					if a.settingsAction(c, "mcp-delete-confirm-"+sv.Name, "移除", settingsDanger, a.mcpBusy).Clicked() {
						a.deleteMCPServer(sv.Name)
					}
				})
			})
			if !open && a.connectorUI.deleting == sv.Name && !a.mcpBusy {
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
	if a.connectorUI.expanded == sv.Name && a.connectorUI.deleting == "" && !a.connectorUI.creating && root.FocusWithin() && root.OverlayShortcut(0, ui.KeyEscape) {
		a.connectorUI.expanded = ""
		a.connectorUI.refocus = "mcp-details-" + sv.Name
	}
}

func (a *App) beginMCPCreate() {
	a.connectorUI.formEpoch++
	a.connectorUI.formFocus = true
	if a.connectorUI.editing != "" {
		a.mcpDraft = mcpFormDraft{}
	}
	if a.mcpDraft.name == "" && a.mcpDraft.command == "" && a.mcpDraft.url == "" {
		a.mcpDraft.transport = 1
		a.mcpDraft.oauthEnabled = true
	}
	a.connectorUI.editing, a.connectorUI.deleting = "", ""
	a.connectorUI.custom, a.connectorUI.creating = true, true
	a.connectorUI.baseline, a.connectorUI.discard = a.mcpDraft, false
	a.mcpErr = ""
}
func (a *App) editMCPServer(name string) {
	for _, sc := range a.mcpConfig {
		if sc.Name != name {
			continue
		}
		a.connectorUI.formEpoch++
		a.connectorUI.formFocus = true
		a.mcpDraft = mcpFormDraft{name: sc.Name, command: sc.Command, url: sc.URL}
		if len(sc.Args) > 0 {
			data, _ := json.Marshal(sc.Args)
			a.mcpDraft.args = string(data)
		}
		legacySSE := sc.Type == "sse"
		if sc.Type == "http" || legacySSE {
			a.mcpDraft.transport = 1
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
		a.connectorUI.creating = true
		a.connectorUI.baseline, a.connectorUI.discard = a.mcpDraft, false
		a.connectorImport.active = false
		a.connectorUI.editing = name
		if legacySSE {
			a.mcpErr = "不再支持已废弃的 SSE 传输协议，请改用 Streamable HTTP（http）后保存"
		} else {
			a.mcpErr = ""
		}
		return
	}
}

func mcpTransportLabel(sv protocol.McpServerInfo) string {
	if sv.Config == nil {
		return "未知"
	}
	if sv.Config.Type == "" {
		return "stdio"
	}
	if sv.Config.Type == "sse" {
		return "sse（不再支持）"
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

// Simple address configuration is anchored at its action; command mode uses
// a drawer, and the expanded OAuth fields use a centered dialog.
func (a *App) mcpFormOverlay(c *ui.Context, anchor ui.Element) {
	if !a.connectorUI.creating {
		return
	}
	width, height := c.Size()
	dialog := a.mcpDraft.transport != 0 && a.connectorUI.advanced && a.mcpDraft.oauthEnabled && !a.connectorImport.active
	drawer := a.connectorImport.active || a.mcpDraft.transport == 0 || (a.connectorUI.advanced && !dialog)
	open := true
	if !drawer && !dialog && !a.renderingSettingsDialog {
		components.Popover(c, anchor, &open, components.PopoverOptions{Key: "mcp-form-popover", Width: theme.QuickCaptureWidth, Label: "连接器配置表单"}, func(panel ui.Element) {
			panel.AttachTo(anchor, ui.AnchorBottomEnd, ui.AnchorTopEnd)
			ui.Scroll(c.Key("mcp-form-scroll")).Scrollbars(false).FillWidth().MaxHeight(height - topBar(c) - theme.Space5).Children(func() { a.mcpForm(c, false, false) })
		})
	} else {
		ui.DialogBase(c.Key("mcp-form-dialog"), &open, func(backdrop, panel ui.Element) {
			backdrop.Background(a.pal.SettingsScrim)
			if drawer {
				backdrop.AlignItems(ui.End).Justify(ui.Start)
				panel.Width(min(theme.ProviderConfirmWidth, width-theme.Space4)).Height(height).Padding(topBar(c)+theme.Space3, theme.Space4, theme.Space4, theme.Space4)
			} else if !dialog {
				panel.Width(min(theme.QuickCaptureWidth, width-2*theme.Space3)).MaxHeight(height - 2*theme.Space3).Padding(theme.Space3).Radius(theme.RadiusPopover)
			} else {
				backdrop.Padding(topBar(c)+theme.Space3, theme.Space4, theme.Space4, theme.Space4)
				panel.Width(min(theme.FormModalWidth, width-2*theme.Space4)).Height(min(theme.FormModalHeight, height-topBar(c)-theme.Space3-theme.Space4)).Padding(theme.Space4).Radius(theme.RadiusPopover)
			}
			panel.Background(a.pal.Bg).Border(theme.BorderHairline, a.pal.Hairline).Label("连接器配置表单")
			ui.Column(c).FillWidth().MaxHeight(height - 2*theme.Space3).MinHeight(0).Children(func() {
				if dialog {
					ui.Row(c).FillWidth().Justify(ui.End).Children(func() {
						components.ModalActions(c, components.ModalActionsOptions{OnSave: a.addMCPServer, SaveLabel: "保存连接器", SaveDisabled: a.mcpDraft.fields().Incomplete(), Disabled: a.mcpBusy, OnClose: a.closeMCPForm, Sound: a.clickAudioService()})
					})
				}
				ui.Scroll(c.Key("mcp-form-scroll")).Scrollbars(false).FillWidth().MaxHeight(height - 2*theme.Space6).MinHeight(0).Children(func() { a.mcpForm(c, true, dialog) })
			})
		})
	}
	if !open && !a.mcpBusy && a.connectorUI.creating {
		a.closeMCPForm()
	}
	if a.connectorUI.discard {
		components.ConfirmDialog(c, &a.connectorUI.discard, components.ConfirmDialogOptions{Key: "discard-connector", Title: "放弃连接器配置？", Summary: "本次修改尚未保存。", ConfirmLabel: "放弃", CancelLabel: "继续编辑", Danger: true, OnCancel: func() { a.connectorUI.formFocus = true }, OnConfirm: func() {
			a.mcpDraft = a.connectorUI.baseline
			a.closeMCPForm()
		}})
	}
}

func (a *App) closeMCPForm() {
	if a.mcpDraft != a.connectorUI.baseline && !a.mcpBusy {
		a.connectorUI.discard = true
		return
	}
	if a.mcpBusy {
		return
	}
	a.connectorUI.creating, a.connectorUI.discard = false, false
	a.mcpErr = ""
	if a.connectorUI.editing != "" {
		a.connectorUI.refocus = "mcp-edit-" + a.connectorUI.editing
	} else {
		a.connectorUI.refocus = "mcp-custom-add"
	}
}

// Advanced fields are hidden until requested; automatic OAuth discovery is the
// default for new remote connections. All editing controls remain inert while saving.
func (a *App) mcpForm(c *ui.Context, card, centered bool) {
	form := ui.Column(c).FillWidth().Disabled(a.mcpBusy).Padding(theme.Space3).Gap(theme.Space4)
	if card {
		form.Background(a.pal.Card).Border(theme.BorderHairline, a.pal.Hairline).Radius(theme.RadiusCard)
	}
	form.Children(func() {
		title := "其他 MCP 服务器"
		if a.connectorUI.editing != "" {
			title = "编辑连接器"
		}
		a.connectorHeading(c, title, "填地址或命令，或从 Claude Desktop、Cursor、VS Code 导入", nil)
		formInset := float32(0)
		if a.mcpErr != "" {
			a.settingsError(c, "连接器表单错误", a.mcpErr)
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
			modeChanged := a.settingsSegmentSized(c, &mode, true, labels...)
			if modeChanged {
				a.connectorUI.formFocus = true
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

			name := a.settingsInput(c, &a.mcpDraft.name, "mcp-name", "名字", a.mcpBusy).Label("连接器名称").FillWidth()
			if a.connectorUI.formFocus && !modeChanged && !a.mcpBusy {
				name.Focus()
				a.connectorUI.formFocus = false
			}
			a.mcpConnectionInputs(c, &a.mcpDraft, "mcp", a.mcpBusy)
			if a.mcpDraft.transport != 0 {
				title := "高级设置"
				if a.connectorUI.advanced {
					title = "收起高级设置"
				}
				if a.settingsAction(c, "mcp-advanced", title, settingsQuiet, a.mcpBusy).Clicked() {
					a.connectorUI.advanced = !a.connectorUI.advanced
					a.connectorUI.formFocus = true
				}
				if a.connectorUI.advanced {
					if ui.Checkbox(c, &a.mcpDraft.oauthEnabled, "需要时使用浏览器登录").Label("mcp-oauth-enabled").Changed() {
						a.connectorUI.formFocus = true
					}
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
			if centered {
				return
			}
			ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).Justify(ui.End).Children(func() {
				if a.settingsAction(c, "mcp-cancel", "取消", settingsNeutral, a.mcpBusy).Label("取消编辑连接器").Clicked() {
					a.closeMCPForm()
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
		a.connectorUI.refocus = "mcp-details-" + sc.Name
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
		if a.mcpCreds != nil {
			_ = a.mcpCreds.DeleteServer("global", name)
		}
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
