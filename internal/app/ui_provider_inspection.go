package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"sable/internal/business"
	"sable/internal/protocol"
	"sable/internal/theme"
)

type providerInspectionState struct {
	draft                      protocol.InspectProviderRequest
	epoch                      uint64
	busy, fetched              bool
	message, search, operation string
	failed                     bool
	models                     []protocol.ConfiguredModel
}

func (a *App) currentProviderRequest() protocol.InspectProviderRequest {
	if a.providerDraft.selection == "自定义模型" || len(a.channelPresets) == 0 {
		return protocol.InspectProviderRequest{ProviderID: strings.TrimSpace(a.modelDraft.providerID),
			BaseURL: strings.TrimSpace(a.modelDraft.baseURL), API: strings.TrimSpace(a.modelDraft.api),
			APIKey: strings.TrimSpace(a.customAPIKey), APIKeyEnv: a.modelDraft.apiKeyEnv}
	}
	return protocol.InspectProviderRequest{ProviderID: a.providerDraft.presetID, PresetID: a.providerDraft.presetID,
		BaseURL: strings.TrimSpace(a.providerDraft.baseURL), APIKey: strings.TrimSpace(a.providerDraft.apiKey)}
}

func (a *App) resetProviderInspection() {
	a.providerInspection = providerInspectionState{draft: a.currentProviderRequest(), epoch: a.providerInspection.epoch + 1}
}

func (a *App) syncProviderInspection() {
	req := a.currentProviderRequest()
	if req != a.providerInspection.draft {
		a.resetProviderInspection()
	}
}

func (a *App) providerDraftModels() []protocol.ConfiguredModel {
	if a.providerInspection.fetched {
		return a.providerInspection.models
	}
	req := a.currentProviderRequest()
	for _, p := range a.channelProviders {
		if p.ID == req.ProviderID {
			return p.Models
		}
	}
	for _, p := range a.channelPresets {
		if p.ID == req.PresetID {
			var models []protocol.ConfiguredModel
			for _, m := range p.Models {
				models = append(models, protocol.ConfiguredModel{ID: m.ID, Name: m.Name, Source: "preset"})
			}
			return models
		}
	}
	return nil
}

// Native buttons/switches own hover, press, keyboard focus and disabled states.
// Requests: idle -> busy -> success/error; editing invalidates results and stale
// completions. Fetched rows are unchecked by default; saved choices are retained.
func (a *App) providerInspectionControls(c *ui.Context) {
	a.syncProviderInspection()
	state := &a.providerInspection
	hasKey := a.providerHasKey(state.draft)
	testLabel, fetchLabel := "测试连通性", "拉取可用模型"
	if state.busy {
		if state.operation == "test" {
			testLabel = "正在测试连接…"
		} else {
			fetchLabel = "正在拉取模型…"
		}
	}
	disabled := a.channelSaving || state.busy || state.draft.BaseURL == "" || !hasKey
	ui.Row(c).AlignItems(ui.Center).Gap(theme.Space2).Children(func() {
		if a.settingsAction(c, "测试模型连通性", testLabel, settingsNeutral, disabled).Clicked() {
			a.inspectProvider("test")
		}
		if a.settingsAction(c, "拉取可用模型", fetchLabel, settingsNeutral, disabled).Clicked() {
			a.inspectProvider("fetch")
		}

	})
	if state.message != "" {
		color := a.pal.Success
		if state.failed {
			color = a.pal.Danger
		}
		a.settingsNote(c, state.message, color)
	}
	if !state.fetched {
		return
	}
	selected := 0
	for _, m := range state.models {
		if m.Enabled {
			selected++
		}
	}
	a.settingsNote(c, fmt.Sprintf("接口模型清单 · 已选 %d / %d", selected, len(state.models)), a.pal.Muted)
	if len(state.models) == 0 {
		return
	}
	a.settingsInput(c, &state.search, "搜索拉取模型", "搜索模型名称或 ID…", false)
	filter := business.NewModelQuery(state.search)
	var matches []int
	for i, m := range state.models {
		if filter.Matches(m.ID, m.Name) {
			matches = append(matches, i)
		}
	}
	if len(matches) > 0 {
		ui.Row(c).Gap(theme.Space2).Wrap().Children(func() {
			for _, op := range []struct {
				label   string
				enabled bool
			}{{"全选", true}, {"取消选择", false}} {
				if a.settingsAction(c, "bulk-"+op.label, fmt.Sprintf("%s当前结果（%d）", op.label, len(matches)), settingsNeutral, a.channelSaving || state.busy).Clicked() {
					for _, i := range matches {
						state.models[i].Enabled = op.enabled
					}
					a.providerDirty = true
				}
			}
		})
	}
	ui.Scroll(c.Key("fetched-provider-models")).Scrollbars(false).FillWidth().MaxHeight(theme.ProviderMenuMaxHeight).Children(func() {
		ui.Column(c).Gap(theme.Space1).Children(func() {
			for _, i := range matches {
				m := &state.models[i]
				ui.Row(c.Key(m.ID)).FillWidth().AlignItems(ui.Center).Gap(theme.Space3).PaddingY(theme.Space2).Children(func() {
					a.modelIdentity(c, m.ID, state.draft.ProviderID, m.Name, m.ID)
					if a.settingsSwitch(c, &m.Enabled, "选用拉取模型 "+m.ID, a.channelSaving || state.busy).Changed() {
						a.providerDirty = true
					}
				})
			}
			if len(matches) == 0 {
				a.settingsNote(c, "没有匹配的模型。", a.pal.Muted).Label("拉取模型无匹配")
			}
		})
	})
}

func (a *App) inspectProvider(operation string) {
	a.syncProviderInspection()
	if a.channelSaving || a.providerInspection.busy {
		return
	}
	client := a.piClient()
	if client == nil {
		a.providerInspection.message, a.providerInspection.failed = "sidecar 未连接，草稿已保留。", true
		a.invalidate()
		return
	}
	req := a.providerInspection.draft
	req.Operation = operation
	models := append([]protocol.ConfiguredModel(nil), a.providerDraftModels()...)
	for _, m := range models {
		if m.Enabled {
			req.ModelID = m.ID
			break
		}
	}
	if req.ModelID == "" && req.PresetID == "" {
		req.ModelID = a.modelDraft.modelID
	}
	epoch := a.providerInspection.epoch
	a.providerInspection.operation = operation
	a.providerInspection.busy, a.providerInspection.message = true, ""
	a.invalidate()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		res, err := client.InspectProvider(ctx, req)
		a.onMain(func() {
			a.finishProviderInspection(epoch, operation, models, res, err)
			a.invalidate()
		})
	}()
}

func (a *App) finishProviderInspection(epoch uint64, operation string, previous []protocol.ConfiguredModel, res protocol.InspectProviderResponse, err error) {
	a.syncProviderInspection()
	state := &a.providerInspection
	if state.epoch != epoch {
		return
	}
	state.busy = false
	state.failed = err != nil
	if err != nil {
		state.message = err.Error()
		return
	}
	state.message = res.Message
	if operation != "fetch" {
		return
	}
	state.fetched, state.models = true, []protocol.ConfiguredModel{}
	seen := map[string]bool{}
	for _, m := range res.Models {
		entry := protocol.ConfiguredModel{ID: m.ID, Name: m.Name, Source: "fetched"}
		for _, old := range previous {
			if old.ID == m.ID {
				entry.Enabled = old.Enabled
				break
			}
		}
		state.models = append(state.models, entry)
		seen[m.ID] = true
	}
	for _, old := range previous {
		if old.Source == "manual" && !seen[old.ID] {
			state.models = append(state.models, old)
		}
	}
}

func (a *App) selectedProviderModels() *[]protocol.ConfiguredModel {
	a.syncProviderInspection()
	if !a.providerInspection.fetched {
		return nil
	}
	models := append([]protocol.ConfiguredModel{}, a.providerInspection.models...)
	return &models
}

func (a *App) providerHasKey(req protocol.InspectProviderRequest) bool {
	if req.APIKey != "" || req.APIKeyEnv != "" {
		return true
	}
	for _, p := range a.channelProviders {
		if p.ID == req.ProviderID {
			return p.HasAPIKey
		}
	}
	return false
}

func (a *App) providerURLHint(c *ui.Context) {
	if a.currentProviderRequest().BaseURL == "" {
		a.settingsNote(c, "填写服务地址以检查连接", a.pal.Muted)
	}
}

func (a *App) providerKeyHint(c *ui.Context) {
	if !a.providerHasKey(a.currentProviderRequest()) {
		a.settingsNote(c, "填写 API Key 以检查连接", a.pal.Muted)
	}
}
