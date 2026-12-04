package app

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/protocol"
	"sable/internal/theme"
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
				button := ui.ButtonBase(c.Key("provider-summary-" + p.ID)).Label("查看服务商 " + p.ID).Expanded(a.providerOverview == p.ID).
					Disabled(a.channelSaving || a.subscription.busy).FillWidth().MinHeight(theme.SettingsControlHeight).Gap(theme.Space3).AlignItems(ui.Center).Justify(ui.Start).Radius(theme.RadiusInput)
				a.settingsControlFeedback(c, button, ui.Transparent, a.providerOverview == p.ID, a.channelSaving || a.subscription.busy)
				if a.providerSummaryFocus == p.ID {
					button.Focus().ScrollIntoView()
					a.providerSummaryFocus = ""
				}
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
					chevron := ui.Icon(c, icons.ChevronDown).Size(theme.IconSmall, theme.IconSmall).TextColor(a.pal.Muted).Shrink(0)
					if a.providerOverview == p.ID {
						chevron.Rotate(180)
					}
				})
				if button.Clicked() {
					if a.providerOverview == p.ID {
						a.providerOverview = ""
					} else {
						a.providerOverview = p.ID
					}
				}
				if a.providerOverview == p.ID {
					a.providerOverviewDetail(c, p)
				}
			})
		}
		if len(providers) == 0 && !a.providerFormOpen {
			a.settingsGroupedRow(c, func() { a.settingsNote(c, "尚未配置模型服务商", a.pal.Muted) })
		}
	})
	if a.providerFormOpen {
		var selected *protocol.ModelProviderInfo
		for i := range providers {
			if providers[i].ID == a.providerEditing {
				selected = &providers[i]
				break
			}
		}
		a.providerEditorDrawer(c, selected)
	}
}

// Read-only provider details use saved catalog data; configuration stays in the drawer.
func (a *App) providerOverviewDetail(c *ui.Context, p protocol.ModelProviderInfo) {
	root := ui.Column(c.Key("provider-overview-"+p.ID)).FillWidth().Padding(theme.Space2, theme.Space3).Gap(theme.Space2)
	root.Children(func() {
		if p.API != "oauth" {
			endpoint := p.BaseURL
			if endpoint == "" {
				endpoint = "尚未配置"
			}
			ui.Text(c, "服务地址 · "+endpoint).FontSize(theme.FontCaption).TextColor(a.pal.Muted).Wrap()
		}
		var names []string
		for _, m := range p.Models {
			if m.Enabled {
				names = append(names, m.ID)
			}
		}
		models := "尚未启用模型"
		if len(names) > 0 {
			models = strings.Join(names, "、")
		}
		ui.Text(c, "模型 · "+models).FontSize(theme.FontSecondary).TextColor(a.pal.Text).Wrap()
		ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).Children(func() {
			edit := a.settingsAction(c, "编辑厂商 "+p.ID, "编辑配置", settingsNeutral, a.channelSaving || a.subscription.busy)
			if a.providerOverviewFocus == p.ID {
				edit.Focus().ScrollIntoView()
				a.providerOverviewFocus = ""
			}
			if edit.Clicked() {
				a.providerEditorFromAdd = false
				a.providerEditorFocus = true
				a.providerDrafts = nil
				a.providerDraft, a.modelDraft, a.customAPIKey = providerFormDraft{}, customModelDraft{}, ""
				a.providerFormOpen, a.providerEditing = true, p.ID
				if p.API == "oauth" {
					a.selectModelProvider(c, p.ID)
				} else {
					a.cancelSelectedSubscription()
					a.editProvider(p)
				}
			}
			if p.API != "oauth" {
				anchor := a.settingsAction(c, "移除服务商 "+p.ID, "移除", settingsQuiet, a.channelSaving)
				if anchor.Clicked() {
					a.providerDeleteID = p.ID
					a.channelSaveError = ""
				}
				open := a.providerDeleteID == p.ID
				components.Popover(c, anchor, &open, components.PopoverOptions{Key: "remove-provider-overview", Width: theme.ComposerMenuWidth, Label: "移除服务商确认"}, func(panel ui.Element) {
					panel.AttachTo(anchor, ui.AnchorBottomStart, ui.AnchorTopStart).Gap(theme.Space2)
					ui.Text(c, "移除厂商配置？").FontSize(theme.FontSecondary).FontWeight(theme.WeightLabel).TextColor(a.pal.Text)
					a.settingsNote(c, "将删除此厂商的本机配置和密钥。已开始的会话不会被终止。", a.pal.Muted)
					if a.channelSaveError != "" {
						a.settingsNote(c, a.channelSaveError, a.pal.Danger)
					}
					ui.Row(c).FillWidth().Gap(theme.Space2).Justify(ui.End).Children(func() {
						if a.settingsAction(c, "取消移除服务商", "取消", settingsNeutral, a.channelSaving).Clicked() {
							open = false
							anchor.Focus()
						}
						if a.settingsAction(c, "确认移除服务商", "移除", settingsDanger, a.channelSaving).Clicked() {
							a.changeProvider(protocol.SetModelsConfigRequest{Action: "delete-provider", ProviderID: p.ID})
						}
					})
				})
				if !open && a.providerDeleteID == p.ID {
					a.providerDeleteID = ""
				}
			}
		})
	})
	if !a.providerFormOpen && a.providerDeleteID == "" && root.FocusWithin() && root.OverlayShortcut(0, ui.KeyEscape) {
		a.providerOverview, a.providerSummaryFocus = "", p.ID
	}
}

func (a *App) requestProviderClose() {
	if a.providerDirty {
		a.providerDiscard = true
		return
	}
	a.closeProviderEditor()
}

func (a *App) closeProviderEditor() {
	a.providerDirty, a.providerDiscard = false, false
	r := a.subscription.response
	if r.Status == "pending" {
		a.runSubscription(protocol.SubscriptionAuthRequest{Action: "cancel", ProviderID: r.ProviderID, FlowID: r.FlowID})
	}
	if a.providerEditorFromAdd {
		a.providerAddFocus = true
	} else if a.providerOverview == a.providerEditing && a.providerEditing != "" {
		a.providerOverviewFocus = a.providerEditing
	}
	a.providerEditorFromAdd = false
	a.providerEditorFocus = false
	a.providerSelectorFocus = false
	a.providerFormOpen, a.providerEditing, a.providerDrafts = false, "", nil
	a.providerDraft, a.customAPIKey = providerFormDraft{}, ""
	a.modelDraft = customModelDraft{}
	a.resetProviderInspection()
}

// Reveal the saved configuration only when it is present in the authoritative
// response. Otherwise keep the normal return focus from the editor.
func (a *App) finishProviderSave(id string) {
	a.closeProviderEditor()
	for _, provider := range a.channelProviders {
		if provider.ID == id {
			a.providerOverview, a.providerSummaryFocus = id, id
			a.providerOverviewFocus, a.providerAddFocus = "", false
			return
		}
	}
}

func (a *App) focusProviderEditor(field ui.Element, pending *bool) {
	if a.channelSaving || a.subscription.busy {
		return
	}
	if field.Focused() {
		*pending = false
		return
	}
	field.Focus()
	a.invalidate()
}

// Provider configuration has several editable fields, so it uses the same
// right-side drawer throughout settings and the channel management page.
func (a *App) providerEditorDrawer(c *ui.Context, provider *protocol.ModelProviderInfo) {
	open, wasDiscard := true, a.providerDiscard
	width, height := c.Size()
	right, top := float32(0), float32(0)
	drawerWidth := min(theme.ProviderConfirmWidth, width-theme.Space4)
	if a.renderingSettingsDialog {
		pw, ph := settingsDimensions(width, height)
		top, right = (height-ph)/2, (width-pw)/2
		height = ph
		drawerWidth = min(theme.ProviderConfirmWidth, pw)
		if width <= theme.SettingsNarrowBreakpoint {
			drawerWidth = pw
		}
	}
	ui.DialogBase(c.Key("provider-drawer"), &open, func(backdrop, panel ui.Element) {
		backdrop.Background(a.pal.SettingsScrim).AlignItems(ui.End).Justify(ui.Start).Padding(top, right, 0, 0)
		panel.Width(drawerWidth).Height(height).Radius(theme.RadiusCard).
			Padding(theme.Space3, theme.Space4, theme.Space4, theme.Space4).
			Background(a.pal.Bg).BorderWidth(0, 0, 0, theme.BorderHairline).BorderColor(a.pal.Hairline).
			Label("模型服务商配置")
		ui.Column(c).Fill().Gap(theme.Space3).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				title := "添加模型服务商"
				if provider != nil {
					title = provider.Name
				}
				ui.Text(c, title).FontSize(theme.FontTitle).FontWeight(theme.WeightBold).TextColor(a.pal.Text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
				if a.iconButton(c.Key("provider-close"), icons.Close, theme.IconMenu, a.pal.Muted, "关闭模型服务商配置").Disabled(a.channelSaving || a.subscription.busy).Clicked() {
					a.requestProviderClose()
				}
			})
			ui.Scroll(c.Key("provider-drawer-body")).Scrollbars(false).TrackScroll(a.settingsScroll("provider-drawer")).Grow(1).MinHeight(0).FillWidth().Children(func() {
				a.providerEditor(c, provider)
			})
			ui.Row(c).FillWidth().Shrink(0).Gap(theme.Space2).Justify(ui.End).Children(func() {
				if a.settingsAction(c, "取消服务商编辑", "取消", settingsNeutral, a.channelSaving || a.subscription.busy).Clicked() {
					a.requestProviderClose()
				}
				a.providerSubmitAction(c, provider)
			})
		})
		if a.providerDiscard {
			components.ConfirmDialog(c, &a.providerDiscard, components.ConfirmDialogOptions{Key: "discard-provider", Title: "放弃模型配置？", Summary: "本次修改的服务地址、凭据和模型选择将被清除。", Danger: true, ConfirmLabel: "放弃", CancelLabel: "继续编辑", OnCancel: func() { a.providerEditorFocus = true; a.providerSelectorFocus = true }, OnConfirm: a.closeProviderEditor})
		}
	})
	if !open && !wasDiscard && !a.channelSaving && !a.subscription.busy {
		a.requestProviderClose()
	}
}

// The active form owns one fixed primary action, even when its fields scroll.
func (a *App) providerSubmitAction(c *ui.Context, p *protocol.ModelProviderInfo) {
	busy := a.channelSaving || a.providerInspection.busy
	if p != nil && p.API != "oauth" && a.providerDraft.selection != "自定义模型" && !a.providerAdvanced {
		if a.settingsAction(c, "保存模型厂商", "保存", settingsPrimary, busy || strings.TrimSpace(a.providerDraft.apiKey) == "").Clicked() {
			a.saveProvider()
		}
		return
	}
	for _, s := range a.subscriptions {
		if s.ID == a.providerDraft.presetID {
			return
		}
	}
	switch {
	case a.providerDraft.selection == "自定义模型" || len(a.channelPresets) == 0 && len(a.subscriptions) == 0:
		if a.settingsAction(c, "add-model", a.customModelSubmitLabel(), settingsPrimary, busy).Clicked() {
			a.addModel()
		}
	case a.providerDraft.presetID != "":
		if a.settingsAction(c, "保存模型厂商", "保存厂商", settingsPrimary, busy).Clicked() {
			a.saveProvider()
		}
	}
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
				if provider != nil && provider.API != "oauth" {
					anchor := a.settingsAction(c, "移除厂商 "+provider.ID, "移除", settingsDanger, a.channelSaving)
					if anchor.Clicked() {
						a.providerDeleteID = provider.ID
					}
					open := a.providerDeleteID == provider.ID
					components.Popover(c, anchor, &open, components.PopoverOptions{Key: "remove-provider", Width: theme.ComposerMenuWidth, Label: "移除厂商面板"}, func(panel ui.Element) {
						panel.AttachTo(anchor, ui.AnchorTopEnd, ui.AnchorBottomEnd).Gap(theme.Space2)
						ui.Text(c, "移除厂商配置？").FontSize(theme.FontSecondary).FontWeight(theme.WeightLabel).TextColor(a.pal.Text)
						a.settingsNote(c, "将删除此厂商的本机配置和密钥。已开始的会话不会被终止。", a.pal.Muted)
						if a.channelSaveError != "" {
							a.settingsNote(c, a.channelSaveError, a.pal.Danger)
						}
						ui.Row(c).FillWidth().Gap(theme.Space2).Justify(ui.End).Children(func() {
							if a.settingsAction(c, "取消移除厂商", "取消", settingsNeutral, a.channelSaving).Clicked() {
								open = false
								anchor.Focus()
							}
							if a.settingsAction(c, "确认移除厂商", "移除", settingsDanger, a.channelSaving).Clicked() {
								a.changeProvider(protocol.SetModelsConfigRequest{Action: "delete-provider", ProviderID: provider.ID})
							}
						})
					})
					if !open && a.providerDeleteID == provider.ID {
						a.providerDeleteID = ""
					}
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
		key := a.settingsInput(c, &a.providerDraft.apiKey, "厂商 API Key", p.Name+" API key", a.channelSaving).Password().Grow(1).Basis(0)
		if key.Changed() {
			a.providerDirty = true
		}
		if key.Submitted() && !key.Composing() && !a.providerDiscard && !a.channelSaving {
			a.saveProvider()
		}
		if a.providerEditorFocus {
			a.focusProviderEditor(key, &a.providerEditorFocus)
		} else if a.providerSelectorFocus {
			a.focusProviderEditor(key, &a.providerSelectorFocus)
		}
		if !a.providerFormOpen && a.settingsAction(c, "保存模型厂商", "保存", settingsNeutral, a.channelSaving || strings.TrimSpace(a.providerDraft.apiKey) == "").Clicked() {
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
	a.providerDrafts = nil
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
			if a.providerOverview == req.ProviderID {
				a.providerOverview = ""
			}
			a.providerDeleteID = ""
			a.providerFormOpen, a.providerEditing, a.providerDrafts = false, "", nil
			a.providerDraft, a.modelDraft, a.customAPIKey = providerFormDraft{}, customModelDraft{}, ""
			a.resetProviderInspection()
		}
	})
}
