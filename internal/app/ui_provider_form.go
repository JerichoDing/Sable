package app

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"sable/internal/business"
	"sable/internal/protocol"
	"sable/internal/theme"
)

type providerFormDraft struct {
	presetID, selection, baseURL, apiKey, message string
}

// Unsaved values belong to one provider and one open editor session.
type providerSessionDraft struct {
	provider   providerFormDraft
	custom     customModelDraft
	customKey  string
	inspection providerInspectionState
	err        string
}

func (a *App) providerDraftKey() string {
	if a.providerDraft.selection == "自定义模型" {
		return customProviderChoice
	}
	return a.providerDraft.presetID
}

func (a *App) rememberProviderDraft() {
	key := a.providerDraftKey()
	if !a.providerFormOpen || key == "" {
		return
	}
	a.syncProviderInspection()
	inspection := a.providerInspection
	inspection.models = slices.Clone(inspection.models)
	inspection.busy = false
	if a.providerDrafts == nil {
		a.providerDrafts = make(map[string]providerSessionDraft)
	}
	a.providerDrafts[key] = providerSessionDraft{provider: a.providerDraft, custom: a.modelDraft,
		customKey: a.customAPIKey, inspection: inspection, err: a.channelSaveError}
}

func (a *App) restoreProviderDraft(id string) bool {
	draft, ok := a.providerDrafts[id]
	if !ok {
		return false
	}
	epoch := a.providerInspection.epoch
	a.providerDraft, a.modelDraft, a.customAPIKey = draft.provider, draft.custom, draft.customKey
	a.channelSaveError = draft.err
	a.providerInspection = draft.inspection
	a.providerInspection.epoch = epoch
	a.providerInspection.models = slices.Clone(draft.inspection.models)
	return true
}

func (a *App) syncModelConfig(res protocol.ListModelsResponse) { a.publishModelConfig(res, true) }

// A successful write carries a fresh authoritative list, superseding any read
// that was started before the write. Publish it through the same resource.
func (a *App) publishModelConfig(res protocol.ListModelsResponse, reconcileEditor bool) {
	a.modelResource.Invalidate()
	ticket, _ := a.modelResource.StartLoad(a.modelScope())
	a.modelResource.FinishSuccess(ticket, res)
	a.applyModelConfig(a.modelResource.Current().Data, reconcileEditor)
	a.projectModelStatus()
}
func (a *App) applyModelConfig(res protocol.ListModelsResponse, reconcileEditor bool) {
	a.channelPresets, a.channelProviders = res.Presets, res.Providers
	a.subscriptions = res.Subscriptions
	if a.providerOverview != "" {
		found := false
		for _, p := range res.Providers {
			found = found || p.ID == a.providerOverview
		}
		for _, p := range res.Subscriptions {
			found = found || (p.ID == a.providerOverview && p.LoggedIn)
		}
		if !found {
			a.providerOverview, a.providerOverviewFocus = "", ""
		}
	}
	if reconcileEditor && a.providerEditing != "" {
		found := false
		for _, p := range res.Providers {
			if p.ID == a.providerEditing {
				found = true
			}
		}
		for _, p := range res.Subscriptions {
			if p.ID == a.providerEditing && p.LoggedIn {
				found = true
			}
		}
		if !found {
			a.providerEditing = ""
		}
	}
	a.syncChatModels(business.AvailableModels(res))
	if a.model != "" {
		valid := false
		for _, m := range a.channelModels {
			if m.ID == a.model {
				valid = true
				break
			}
		}
		if !valid {
			a.setDefaultModel("")
		}
	}
	if id := a.subscription.defaultProvider; id != "" && !a.channelRefreshPending {
		a.subscription.defaultProvider = ""
		// A same-ID saved API provider may still be usable after subscription
		// logout, but a stale login completion must not auto-select it.
		if !slices.ContainsFunc(res.Subscriptions, func(s protocol.SubscriptionInfo) bool { return s.ID == id && !s.LoggedIn }) {
			a.useFirstProviderModel(id)
		}
	}
}

func (a *App) useFirstProviderModel(id string) {
	if a.model != "" || a.channelRefreshPending {
		return
	}
	for _, m := range a.channelModels {
		if m.Provider == id {
			a.setDefaultModel(m.ID)
			return
		}
	}
}

func (a *App) selectProvider(p protocol.ProviderPreset) {
	a.providerDraft.presetID, a.providerDraft.selection = p.ID, p.Name
	a.providerDraft.baseURL, a.providerDraft.apiKey, a.providerDraft.message = p.BaseURL, "", ""
	for _, saved := range a.channelProviders {
		if saved.ID == p.ID {
			a.providerDraft.baseURL = saved.BaseURL
			break
		}
	}
	a.channelSaveError = ""
	a.customAPIKey = ""
}

// Native SelectBase/TextInput/Button own interaction states. Password
// hides the secret in paint and AX. Save failures keep drafts; vendor changes
// clear the old vendor's key so it cannot be accidentally sent to another host.
func (a *App) modelForm(c *ui.Context) {
	if len(a.channelPresets) == 0 && len(a.subscriptions) == 0 {
		if a.providerFormInline {
			a.customModelForm(c)
		} else {
			a.settingsSectionWithAction(c, "自定义模型", func() { a.modelRefreshAction(c) }, func() { a.customModelForm(c) })
		}
		return
	}
	if a.providerDraft.selection == "" {
		a.providerDraft.selection = "选择服务商"
	}
	content := func() {
		selected := a.providerDraft.presetID
		if a.providerDraft.selection == "自定义模型" {
			selected = customProviderChoice
		}
		selector := a.providerSelect(c, &selected)
		if a.providerFormOpen && a.providerEditorFocus {
			a.focusProviderEditor(selector, &a.providerEditorFocus)
		} else if a.providerFormOpen && a.providerSelectorFocus {
			a.focusProviderEditor(selector, &a.providerSelectorFocus)
		}
		if selector.Changed() {
			a.selectModelProvider(c, selected)
		}
		for _, subscription := range a.subscriptions {
			if subscription.ID == a.providerDraft.presetID {
				a.subscriptionProviderForm(c, subscription)
				return
			}
		}
		if a.providerDraft.selection == "自定义模型" {
			a.customModelForm(c)
			return
		}
		if a.providerDraft.presetID == "" {
			return
		}
		var preset protocol.ProviderPreset
		for _, p := range a.channelPresets {
			if p.ID == a.providerDraft.presetID {
				preset = p
				break
			}
		}
		a.settingsNote(c, fmt.Sprintf("预设目录含 %d 个模型；可拉取此 API Key 的模型清单后选择。", len(preset.Models)), a.pal.Muted)
		a.settingsField(c, &a.providerDraft.baseURL, "厂商 URL", "URL", "https://…", false)
		hint := "输入 API Key"
		if preset.ID == "zhipu-coding-team" {
			hint = "API Key 或含 apiKey / organization / project 的 JSON"
		}
		for _, p := range a.channelProviders {
			if p.ID == preset.ID && p.HasAPIKey {
				hint = "已保存密钥；留空保留，输入新值替换"
			}
		}
		a.settingsField(c, &a.providerDraft.apiKey, "厂商 API Key", "API Key", hint, true)
		a.providerInspectionControls(c)
		ui.Row(c).AlignItems(ui.Center).Gap(theme.Space3).Children(func() {
			a.settingsNote(c, "密钥仅保存在本机，保存后不回显。", a.pal.Muted).Grow(1).Basis(0)
			if a.settingsAction(c, "保存模型厂商", "保存厂商", settingsPrimary, a.channelSaving || a.providerInspection.busy).Clicked() {
				a.saveProvider()
			}
		})
		if a.channelSaveError != "" {
			a.settingsNote(c, a.channelSaveError, a.pal.Danger)
		}
		if a.channelSaving {
			a.settingsNote(c, "正在保存…", a.pal.Muted)
		}
		if a.providerDraft.message != "" {
			a.settingsNote(c, a.providerDraft.message, a.pal.Success)
		}
	}
	if a.providerFormInline {
		content()
	} else {
		a.settingsSectionWithAction(c.Key("provider-form"), "模型厂商", func() { a.modelRefreshAction(c) }, content)
	}
}

func (a *App) saveProvider() {
	if a.channelSaving || a.providerInspection.busy {
		return
	}
	client := a.piClient()
	if client == nil {
		a.channelSaveError = "sidecar 未连接，草稿已保留。"
		a.invalidate()
		return
	}
	if strings.TrimSpace(a.providerDraft.baseURL) == "" {
		a.channelSaveError = "请填写厂商 URL。"
		a.invalidate()
		return
	}
	req := protocol.SetModelsConfigRequest{ProviderID: a.providerDraft.presetID, PresetID: a.providerDraft.presetID,
		BaseURL: strings.TrimSpace(a.providerDraft.baseURL), APIKey: strings.TrimSpace(a.providerDraft.apiKey), Models: a.selectedProviderModels()}
	a.providerDraft.message = ""
	a.submitModelConfig(client, req, func() {
		if a.providerFormOpen {
			a.finishProviderSave(req.ProviderID)
		} else {
			a.providerDraft.apiKey = ""
			a.resetProviderInspection()
			a.providerDraft.message = "已保存；已启用的模型可用于新会话。"
		}
		a.useFirstProviderModel(req.ProviderID)
	})
}

// Selection is the action: account subscriptions start the default official
// browser flow, while API-key presets populate their existing configuration.
func (a *App) selectModelProvider(c *ui.Context, id string) {
	a.rememberProviderDraft()
	if a.providerFormOpen {
		a.providerSelectorFocus = true
		a.providerEditing = ""
		for _, p := range a.channelProviders {
			if p.ID == id {
				a.providerEditing = id
				break
			}
		}
		for _, p := range a.subscriptions {
			if p.ID == id && p.LoggedIn {
				a.providerEditing = id
				break
			}
		}
		a.providerEditEpoch++
	}
	a.resetProviderInspection()
	a.subscription.err, a.subscription.logoutID = "", ""
	a.providerDraft.apiKey, a.customAPIKey, a.channelSaveError = "", "", ""
	a.modelDraft = customModelDraft{}
	for _, p := range a.subscriptions {
		if p.ID == id {
			a.providerDraft.presetID, a.providerDraft.selection, a.providerDraft.baseURL = p.ID, p.Name, ""
			a.subscription.openURL = c.Services().OpenURL
			if p.LoggedIn {
				a.cancelSelectedSubscription()
			}
			if !p.LoggedIn {
				a.runSubscription(protocol.SubscriptionAuthRequest{Action: "start", ProviderID: id, LoginMethod: "browser"})
			}
			return
		}
	}
	a.cancelSelectedSubscription()
	if id == customProviderChoice {
		a.providerDraft = providerFormDraft{selection: "自定义模型"}
		a.modelDraft, a.customAPIKey = customModelDraft{}, ""
		a.restoreProviderDraft(id)
		return
	}
	for _, p := range a.channelPresets {
		if p.ID == id {
			a.selectProvider(p)
			a.restoreProviderDraft(id)
			return
		}
	}
}

func (a *App) cancelSelectedSubscription() {
	r := a.subscription.response
	if r.Status == "pending" {
		a.runSubscription(protocol.SubscriptionAuthRequest{Action: "cancel", ProviderID: r.ProviderID, FlowID: r.FlowID})
	}
}
