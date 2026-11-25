package app

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/components"
	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/theme"
)

func (a *App) toggleProviderExpanded(id string) bool {
	if a.providerExpanded == nil {
		a.providerExpanded = make(map[string]bool)
	}
	a.providerExpanded[id] = !a.providerExpanded[id]
	return a.providerExpanded[id]
}

// Saved providers and switches share the real chat catalog. Changes only apply
// after saving succeeds; error and busy states never erase the current choice.
func (a *App) providerManagement(c *ui.Context) {
	providers := append([]protocol.ModelProviderInfo{}, a.channelProviders...)
	for _, p := range a.subscriptions {
		if p.LoggedIn {
			providers = append(providers, protocol.ModelProviderInfo{ID: p.ID, Name: p.Name, API: "oauth", Models: p.Models})
		}
	}
	a.settingsListSection(c, fmt.Sprintf("模型服务商 · %d", len(providers)), func() {
		for _, p := range providers {
			a.settingsGroupedRow(c, func() {
				button := ui.ButtonBase(c.Key("provider-summary-" + p.ID)).Label("编辑厂商 " + p.ID).
					Disabled(a.channelSaving || a.subscription.busy).FillWidth().MinHeight(theme.SettingsControlHeight).Gap(theme.Space3).AlignItems(ui.Center).Justify(ui.Start).Radius(theme.RadiusInput)
				a.settingsControlFeedback(c, button, ui.Transparent, a.providerEditing == p.ID, a.channelSaving || a.subscription.busy)
				button.Children(func() {
					ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(theme.SpaceHalf).Children(func() {
						ui.Text(c, p.Name+"  "+p.ID).FontSize(theme.FontSecondary).FontWeight(theme.WeightRegular).TextColor(a.pal.Text).SingleLine().Ellipsis("…")
						enabled := 0
						for _, m := range p.Models {
							if m.Enabled {
								enabled++
							}
						}
						ui.Text(c, fmt.Sprintf("%d 个模型", enabled)).FontSize(theme.FontCaption).TextColor(a.pal.Muted)
					})
					status := "需要 API key"
					if p.HasAPIKey {
						status = "已设置 key"
					}
					if p.API == "oauth" {
						status = "已登录"
					}
					ui.Text(c, status).FontSize(theme.FontSecondary).FontWeight(theme.WeightRegular).TextColor(a.pal.Text).Shrink(0)
				})
				if button.Clicked() {
					if a.providerFormOpen && a.providerEditing == p.ID {
						a.cancelSelectedSubscription()
						a.providerFormOpen, a.providerEditing = false, ""
						a.providerDraft.apiKey, a.customAPIKey = "", ""
						a.resetProviderInspection()
						return
					}
					a.providerFormOpen = true
					a.providerEditing = p.ID
					if p.API == "oauth" {
						a.selectModelProvider(c, p.ID)
					} else {
						a.cancelSelectedSubscription()
						a.editProvider(p)
					}
				}
			})
			if a.providerFormOpen && a.providerEditing == p.ID {
				a.providerEditor(c, &p)
			}
		}
		if a.providerFormOpen && a.providerEditing == "" {
			a.providerEditor(c, nil)
		}
		if len(providers) == 0 && !a.providerFormOpen {
			a.settingsGroupedRow(c, func() { a.settingsNote(c, "尚未配置模型服务商", a.pal.Muted) })
		}
	})
}

func (a *App) providerEditor(c *ui.Context, provider *protocol.ModelProviderInfo) {
	a.settingsGroupedRow(c, func() {
		ui.Column(c).FillWidth().Gap(theme.Space2).Children(func() {
			compact := provider != nil && provider.API != "oauth" && a.providerDraft.selection != "自定义模型" && !a.providerAdvanced
			if compact {
				a.savedProviderForm(c, *provider)
			} else {
				a.providerFormInline = true
				a.modelForm(c)
				a.providerFormInline = false
			}
			if provider != nil && a.providerEditing != provider.ID {
				return
			}
			if provider != nil && provider.API != "oauth" {
				if compact {
					ui.Text(c, "模型").FontSize(theme.FontSecondary).FontWeight(theme.WeightLabel).TextColor(a.pal.Muted)
					ui.Row(c).Wrap().Gap(theme.Space1).Children(func() {
						for _, model := range provider.Models {
							if model.Enabled {
								name := model.Name
								if name == "" {
									name = model.ID
								}
								ui.Text(c, name).FontSize(theme.FontCaption).TextColor(a.pal.Muted).Background(a.pal.Field).Radius(theme.RadiusSmall).PaddingX(theme.Space1).SingleLine().Ellipsis("…").MaxWidth(theme.ProviderConfirmWidth)
							}
						}
					})
				}
				a.providerModelsEditor(c, *provider)
			}
			ui.Row(c).FillWidth().Gap(theme.Space2).Justify(ui.End).Children(func() {
				if provider != nil && provider.API != "oauth" && a.providerDraft.selection != "自定义模型" {
					title := "高级设置"
					if a.providerAdvanced {
						title = "收起高级设置"
					}
					if a.settingsAction(c, "服务商高级设置", title, settingsQuiet, a.channelSaving).Clicked() {
						a.providerAdvanced = !a.providerAdvanced
					}
				}
				ui.Box(c).Grow(1)
				if provider != nil && provider.API != "oauth" && a.settingsAction(c, "移除厂商 "+provider.ID, "移除", settingsDanger, a.channelSaving).Clicked() {
					a.providerDeleteID = provider.ID
				}
				if a.settingsAction(c, "取消服务商编辑", "取消", settingsNeutral, a.channelSaving || a.subscription.busy).Clicked() {
					r := a.subscription.response
					if r.Status == "pending" {
						a.runSubscription(protocol.SubscriptionAuthRequest{Action: "cancel", ProviderID: r.ProviderID, FlowID: r.FlowID})
					}
					a.providerFormOpen, a.providerEditing = false, ""
					a.providerDraft.apiKey, a.customAPIKey = "", ""
					a.resetProviderInspection()
				}
			})
		})
	})
}

// Saved providers show the common key edit first. Endpoint and catalog
// inspection remain in the advanced form; saving still uses the same RPC.
func (a *App) savedProviderForm(c *ui.Context, p protocol.ModelProviderInfo) {
	ui.Text(c, "更换 API key").FontSize(theme.FontSecondary).FontWeight(theme.WeightLabel).TextColor(a.pal.Muted)
	ui.Row(c).FillWidth().Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
		a.settingsInput(c, &a.providerDraft.apiKey, "厂商 API Key", p.Name+" API key", a.channelSaving).Password().Grow(1).Basis(0)
		if a.settingsAction(c, "保存模型厂商", "保存", settingsNeutral, a.channelSaving || strings.TrimSpace(a.providerDraft.apiKey) == "").Clicked() {
			a.saveProvider()
		}
	})
	if a.channelSaveError != "" {
		a.settingsNote(c, a.channelSaveError, a.pal.Danger)
	}
}

func (a *App) providerModelsEditor(c *ui.Context, p protocol.ModelProviderInfo) {
	open := a.providerExpanded[p.ID]
	if a.settingsAction(c, "管理厂商模型 "+p.ID, "管理模型", settingsQuiet, a.channelSaving).Clicked() {
		open = a.toggleProviderExpanded(p.ID)
	}
	if !open {
		return
	}
	for _, model := range p.Models {
		ui.Row(c.Key(model.ID)).FillWidth().Gap(theme.Space3).AlignItems(ui.Center).Children(func() {
			a.modelIdentity(c, model.ID, p.ID, model.Name, model.ID)
			enabled := model.Enabled
			if a.settingsSwitch(c, &enabled, "启用模型 "+p.ID+"/"+model.ID, a.channelSaving).Changed() {
				ids := []string{}
				for _, m := range p.Models {
					if (m.ID == model.ID && enabled) || (m.ID != model.ID && m.Enabled) {
						ids = append(ids, m.ID)
					}
				}
				a.changeProvider(protocol.SetModelsConfigRequest{Action: "select-models", ProviderID: p.ID, EnabledModelIDs: &ids})
			}
		})
	}
}

func (a *App) editProvider(provider protocol.ModelProviderInfo) {
	a.providerFormOpen, a.providerEditing, a.providerAdvanced = true, provider.ID, false
	defer a.resetProviderInspection()
	for _, p := range a.channelPresets {
		if p.ID == provider.PresetID || (provider.PresetID == "" && p.ID == provider.ID) {
			a.selectProvider(p)
			a.providerDraft.baseURL = provider.BaseURL
			a.providerEditEpoch++
			return
		}
	}
	a.providerDraft = providerFormDraft{selection: "自定义模型"}
	a.providerDraft.apiKey = ""
	a.customAPIKey = ""
	a.modelDraft.providerID, a.modelDraft.providerName = provider.ID, provider.Name
	a.modelDraft.baseURL, a.modelDraft.api, a.modelDraft.apiKeyEnv = provider.BaseURL, provider.API, ""
	a.modelDraft.modelID, a.modelDraft.modelName = "", ""
	if len(provider.Models) > 0 {
		a.modelDraft.modelID, a.modelDraft.modelName = provider.Models[0].ID, provider.Models[0].Name
	}
	a.providerEditEpoch++
}

func (a *App) changeProvider(req protocol.SetModelsConfigRequest) {
	if a.channelSaving {
		return
	}
	client := a.piClient()
	if client == nil {
		a.channelSaveError = "sidecar 未连接，配置未更改。"
		a.invalidate()
		return
	}
	a.submitModelConfig(client, req, func() {
		if req.Action == "delete-provider" {
			a.providerDeleteID = ""
			a.providerFormOpen, a.providerEditing = false, ""
			if a.providerDraft.presetID == req.ProviderID {
				a.providerDraft.apiKey, a.providerDraft.message = "", ""
			}
		}
	})
}

func (a *App) providerDeleteDialog(c *ui.Context) {
	if a.providerDeleteID == "" {
		return
	}
	open := true
	w, h := c.Size()
	ui.DialogBase(c.Key("remove-provider"), &open, func(backdrop, panel ui.Element) {
		backdrop.Background(a.pal.CardShade)
		components.DialogEntrance(c, panel, theme.Space3)
		panel.Width(min(theme.ProviderConfirmWidth, w-2*theme.Space6)).MaxHeight(h-2*theme.Space6).
			Padding(theme.Space5).Gap(theme.Space4).Radius(theme.RadiusCard).Background(a.pal.Bg).
			Label("移除厂商面板").Border(theme.BorderHairline, a.pal.Hairline)
		ui.Text(c, "移除厂商配置？").FontSize(theme.FontTitle).FontWeight(theme.WeightMedium).TextColor(a.pal.Text)
		ui.Scroll(c.Key("provider-delete-message")).FillWidth().MaxHeight(h / 2).Children(func() {
			ui.Column(c).FillWidth().Gap(theme.Space2).Children(func() {
				ui.Text(c, "将删除此厂商的本机配置和密钥。已开始的会话不会被终止。").FontSize(theme.FontSecondary).
					FontWeight(theme.WeightRegular).FixedLineHeight(theme.MenuLineHeight).TextColor(a.pal.Muted).Wrap()
				if a.channelSaveError != "" {
					a.settingsNote(c, a.channelSaveError, a.pal.Danger)
				}
			})
		})
		ui.Row(c).Gap(theme.Space2).Justify(ui.End).Children(func() {
			if a.settingsAction(c, "取消移除厂商", "取消", settingsNeutral, a.channelSaving).Clicked() {
				open = false
			}
			if a.settingsAction(c, "确认移除厂商", "移除", settingsDanger, a.channelSaving).Clicked() {
				a.changeProvider(protocol.SetModelsConfigRequest{Action: "delete-provider", ProviderID: a.providerDeleteID})
			}
		})
	})
	if !open {
		a.providerDeleteID = ""
	}
}
