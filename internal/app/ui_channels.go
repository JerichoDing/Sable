// 渠道管理页（R-M1.3）：可用模型列表、默认渠道切换（新会话生效）、
// 渠道定义展示。渠道文件的写入侧（新建/编辑 provider）在 R-M1.x 扩展，
// 当前渠道由 Pilot 注入（channel.ts 自动生成）。
package app

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"sable/internal/business"
	"sable/internal/protocol"
	"sable/internal/services/settings"
	"sable/internal/theme"
)

// channelController owns the window's model catalog, its projection into chats,
// and the provider editor. Only the UI thread changes this state.
type channelController struct {
	modelLibrary   settings.ModelLibrary
	modelResource  business.AsyncResource[protocol.ListModelsResponse]
	modelWrite     business.MutationGuard
	modelLoadEpoch uint64 // workspace/connection generation, not the refresh counter

	channelModels                                        []protocol.ModelInfo
	channelPresets                                       []protocol.ProviderPreset
	channelProviders                                     []protocol.ModelProviderInfo
	channelLoading, channelSaving, channelRefreshPending bool
	channelModelsError, channelSaveError, channelSearch  string

	modelDraft                                                    customModelDraft
	providerDraft                                                 providerFormDraft
	providerDrafts                                                map[string]providerSessionDraft
	customAPIKey, providerDeleteID, providerEditing               string
	providerEditEpoch                                             int
	providerExpanded                                              map[string]bool
	providerOverview, providerOverviewFocus, providerSummaryFocus string
	providerFormOpen, providerFormInline, providerAdvanced        bool
	providerEditorFromAdd, providerAddFocus, providerEditorFocus  bool
	providerSelectorFocus                                         bool
	modelDefaultsOpen                                             bool
	providerDirty, providerDiscard                                bool
	providerInspection                                            providerInspectionState

	subscription  subscriptionUIState
	subscriptions []protocol.SubscriptionInfo
}

// channelsView 画渠道页。
func (a *App) channelsView(c *ui.Context) {
	t := c.Theme()
	a.pal = theme.PaletteFor(t)
	// 顶部让位（chat 页 48px 头部同构）：红绿灯带下沿 topBar(c) 再留
	// Space2——macOS 实测 topBar=40、内容起于 48，与消息区表头对齐，
	// 副题不再叠进红绿灯带；底部维持页面原有 Space5。
	ui.Scroll(c.Key("channels-page-" + strconv.Itoa(a.providerEditEpoch))).Scrollbars(false).Fill().Children(func() {
		ui.Column(c).FillWidth().Shrink(0).Padding(topBar(c)+theme.Space2, theme.Space5, theme.Space5, theme.Space5).
			Gap(theme.Space4).Children(func() {
			ui.Text(c, "渠道").Label("渠道页面标题").Shrink(0).FontSize(theme.FontTitle).FontWeight(theme.WeightMedium).TextColor(a.pal.Text)
			a.modelSettingsContent(c)
		})
	})
}

func (a *App) modelSettingsContent(c *ui.Context) {
	a.providerManagement(c)
	if a.channelModelsError != "" {
		a.settingsNote(c, a.channelModelsError, a.pal.Danger)
	}
	ui.Row(c).FillWidth().Children(func() {
		if !a.providerFormOpen {
			add := a.settingsAction(c, "添加服务商", "添加服务商", settingsNeutral, a.channelLoading || a.channelSaving)
			if a.providerAddFocus {
				add.Focus().ScrollIntoView()
				a.providerAddFocus = false
			}
			if add.Clicked() {
				a.providerFormOpen = true
				a.providerEditorFromAdd = true
				a.providerEditorFocus = true
				a.providerEditEpoch++
				a.providerDrafts = nil
				a.providerAdvanced = false
				a.providerEditing = ""
				a.providerDraft = providerFormDraft{}
				a.modelDraft = customModelDraft{}
				a.customAPIKey = ""
				a.resetProviderInspection()
			}
		}
		ui.Box(c).Grow(1)
		a.modelRefreshAction(c)
	})
}

func (a *App) modelRefreshAction(c *ui.Context) {
	title := "刷新"
	if a.channelLoading {
		title = "刷新中…"
	}
	if a.settingsAction(c, "refresh-models", title, settingsQuiet, a.channelLoading || a.channelSaving).Clicked() {
		a.refreshModels()
	}
}

func (a *App) defaultModelsSection(c *ui.Context) {
	a.settingsSection(c.Key("model-list"), "默认模型", func() { a.defaultModelsContent(c) })
}

func (a *App) defaultModelsContent(c *ui.Context) {
	if a.channelModelsError != "" || a.channelLoading || len(a.channelModels) == 0 {
		text, color := "暂无可用模型，请前往“模型”设置添加服务商。", a.pal.Muted
		switch {
		case a.channelModelsError != "":
			text, color = "模型加载失败："+a.channelModelsError, a.pal.Danger
		case a.channelLoading:
			text = "正在加载模型列表…"
		case a.channelModels == nil:
			text = "模型列表尚未加载，请连接 sidecar 后刷新。"
		}
		ui.Row(c).FillWidth().Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
			a.settingsNote(c, text, color).Grow(1).Basis(0)
			if a.settingsAction(c, "retry-models", "重试", settingsNeutral, a.channelLoading || a.channelSaving).Clicked() {
				a.refreshModels()
			}
		})
	}
	if len(a.channelModels) > 0 {
		a.settingsInput(c, &a.channelSearch, "搜索默认模型", "搜索模型名称或厂商…", false)
	}
	matches := business.NewModelQuery(a.channelSearch).Filter(a.channelModels)
	ui.Column(c).FillWidth().Gap(theme.SpaceHalf).Children(func() {
		for _, m := range matches {
			active := a.model == m.ID
			row := ui.Row(c.Key("model-" + m.ID)).FillWidth().MinHeight(theme.ControlHeightPill).
				Padding(theme.Space2).Radius(theme.RadiusInput).Gap(theme.Space3).AlignItems(ui.Center).Label("模型 " + m.Name)
			if active {
				row.Background(a.pal.Press)
			}
			row.Children(func() {
				a.modelIdentity(c, m.ID, m.Provider, m.Name, m.ID)
				if active {
					ui.Row(c).Shrink(0).Gap(theme.Space1).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, iconCheck).Size(theme.IconSmall, theme.IconSmall).TextColor(a.pal.AccentInk)
						ui.Text(c, "当前默认").FontSize(theme.FontCaption).FontWeight(theme.WeightRegular).TextColor(a.pal.Muted)
					})
				} else if a.settingsAction(c, "默认模型 "+m.ID, "设为默认", settingsNeutral, a.channelSaving || a.channelLoading).Clicked() {
					a.setDefaultModel(m.ID)
					if a.model == m.ID {
						a.modelDefaultsOpen = false
					}
				}
			})
		}
	})
	if len(a.channelModels) > 0 && len(matches) == 0 {
		a.settingsNote(c, "未找到匹配模型", a.pal.Muted).Label("默认模型无匹配")
	}
}

// Start on the UI thread: both the client and its generation belong to this App.
func (a *App) refreshModels() { a.loadModels(a.piClient(), a.modelLoadEpoch) }

type customModelDraft struct {
	providerID, providerName, baseURL, api, apiKeyEnv, modelID, modelName string
}

// Two equal columns keep permanent labels visible; URL gets its own full row.
// The enclosing page scroll owns overflow, including the compact settings dialog.
func (a *App) customModelForm(c *ui.Context) {
	ui.Column(c.Key("custom-model-fields")).FillWidth().Gap(theme.Space3).Children(func() {
		pair := func(left, right func()) {
			ui.Row(c).FillWidth().Gap(theme.Space3).AlignItems(ui.Start).Children(func() {
				ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(left)
				ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(right)
			})
		}
		ui.Text(c, "服务商连接").FontWeight(theme.WeightLabel)
		pair(func() {
			field := a.settingsField(c, &a.modelDraft.providerID, "provider-id", "厂商 ID", "例如 my-provider", false)
			if a.providerFormOpen && a.providerEditorFocus {
				a.focusProviderEditor(field, &a.providerEditorFocus)
			}
		},
			func() {
				a.settingsField(c, &a.modelDraft.providerName, "provider-name", "厂商名称", "显示名称（选填）", false)
			})
		a.settingsField(c, &a.modelDraft.baseURL, "base-url", "URL", "https://…", false)
		a.providerURLHint(c)
		pair(func() {
			a.settingsField(c, &a.modelDraft.api, "model-api", "API 协议", "默认 anthropic-messages", false)
		},
			func() {
				hint := "输入此服务的密钥"
				for _, provider := range a.channelProviders {
					if provider.ID == strings.TrimSpace(a.modelDraft.providerID) && provider.HasAPIKey {
						hint = "留空保留现有密钥，输入新值替换"
						break
					}
				}
				a.settingsField(c, &a.customAPIKey, "自定义 API Key", "API Key", hint, true)
				a.providerKeyHint(c)
			})
		section := "首个模型"
		if a.hasCustomProvider() {
			section = "模型"
		}
		ui.Text(c, section).FontWeight(theme.WeightLabel)
		pair(func() {
			a.settingsField(c, &a.modelDraft.modelID, "model-id", "模型 ID", "服务提供的模型 ID", false)
		},
			func() {
				a.settingsField(c, &a.modelDraft.modelName, "model-name", "模型名称", "显示名称（选填）", false)
			})
		a.providerInspectionControls(c)
		ui.Row(c).FillWidth().Gap(theme.Space3).AlignItems(ui.Center).Children(func() {
			a.settingsNote(c, "配置和密钥仅保存在本机。", a.pal.Muted).Grow(1).Basis(0)
			if !a.providerFormOpen && a.settingsAction(c, "add-model", a.customModelSubmitLabel(), settingsPrimary, a.channelSaving || a.providerInspection.busy).Clicked() {
				a.addModel()
			}
		})
		if a.channelSaveError != "" {
			a.settingsNote(c, a.channelSaveError, a.pal.Danger)
		}
		if a.channelSaving {
			a.settingsNote(c, "正在保存模型配置…", a.pal.Muted)
		}
	})
}

func (a *App) addModel() {
	if a.channelSaving || a.providerInspection.busy {
		return
	}
	client := a.piClient()
	if client == nil {
		a.channelSaveError = "sidecar 未连接，草稿已保留。"
		a.invalidate()
		return
	}
	if a.modelDraft.providerID == "" || (a.modelDraft.modelID == "" && a.selectedProviderModels() == nil) || a.modelDraft.baseURL == "" {
		a.channelSaveError = "请填写 Provider ID、Model ID 和 Base URL。"
		a.invalidate()
		return
	}
	req := protocol.SetModelsConfigRequest{
		ProviderID: a.modelDraft.providerID, ProviderName: a.modelDraft.providerName,
		BaseURL: a.modelDraft.baseURL, API: a.modelDraft.api, APIKeyEnv: a.modelDraft.apiKeyEnv, APIKey: a.customAPIKey,
		ModelID: a.modelDraft.modelID, ModelName: a.modelDraft.modelName, Models: a.selectedProviderModels(),
	}
	if a.customAPIKey != "" {
		req.APIKeyEnv = ""
	}
	if req.Models != nil && strings.TrimSpace(a.modelDraft.modelID) != "" {
		found := false
		for _, m := range *req.Models {
			if m.ID == a.modelDraft.modelID {
				found = true
				break
			}
		}
		if !found {
			name := a.modelDraft.modelName
			if name == "" {
				name = a.modelDraft.modelID
			}
			entry := protocol.ConfiguredModel{ID: a.modelDraft.modelID, Name: name, Enabled: true, Source: "manual"}
			// An editor may be prefilled from a disabled saved model that no
			// longer appears in the fetched list. Adding its definition is not
			// consent to enable it. Only a model toggle changes that choice.
			for _, p := range a.channelProviders {
				if p.ID == req.ProviderID {
					for _, saved := range p.Models {
						if saved.ID == entry.ID {
							entry.Enabled = saved.Enabled
							break
						}
					}
					break
				}
			}
			*req.Models = append(*req.Models, entry)
		}
	}

	a.submitModelConfig(client, req, func() {
		if a.providerFormOpen {
			a.finishProviderSave(req.ProviderID)
		} else {
			a.customAPIKey = ""
			a.modelDraft = customModelDraft{}
			a.resetProviderInspection()
		}
		a.useFirstProviderModel(req.ProviderID)
	})
}

// A saved catalog is authoritative even if the user has opened a different
// form. Only clear the editor that actually submitted the successful request.
func (a *App) submitModelConfig(client piClientRef, req protocol.SetModelsConfigRequest, saved func()) {
	ticket, ok := a.modelWrite.Start(a.projectRoot)
	if !ok {
		return
	}
	if a.modelResource.Current().Busy {
		a.modelResource.Invalidate()
		a.setModelsStatus(false, "")
	}
	a.channelSaving, a.channelSaveError = true, ""
	provider, custom, key := a.providerDraft, a.modelDraft, a.customAPIKey
	open, editing, deleting := a.providerFormOpen, a.providerEditing, a.providerDeleteID
	epoch, models, editorEpoch := a.providerInspection.epoch, slices.Clone(a.providerInspection.models), a.providerEditEpoch
	a.invalidate()
	a.runCapabilityWork(func() {
		res, err := client.SetModelsConfig(context.Background(), req)
		a.onMain(func() {
			if !a.modelWrite.Finish(ticket) {
				return
			}
			a.channelSaving = false
			// Login/logout may finish while this write is in flight. Its catalog
			// must be read after this response, not coalesced with an older read.
			if a.channelRefreshPending {
				defer func() { a.channelRefreshPending = false; a.refreshModels() }()
			}
			same := open == a.providerFormOpen && editing == a.providerEditing && deleting == a.providerDeleteID &&
				provider == a.providerDraft && custom == a.modelDraft && key == a.customAPIKey &&
				epoch == a.providerInspection.epoch && editorEpoch == a.providerEditEpoch && slices.Equal(models, a.providerInspection.models)
			if err != nil {
				if same {
					a.channelSaveError = err.Error()
				}
				return
			}
			a.providerConfigurationChanged(req.ProviderID)
			a.publishModelConfig(res, same)
			if same && saved != nil {
				saved()
			}
		})
	})
}

func (a *App) modelScope() string {
	return a.projectRoot + "\x00" + strconv.FormatUint(a.modelLoadEpoch, 10)
}

func (a *App) loadModels(client piClientRef, epoch uint64) {
	if epoch != a.modelLoadEpoch || a.channelSaving {
		return
	}
	ticket, ok := a.modelResource.StartLoad(a.modelScope())
	if !ok {
		return
	}
	a.projectModelStatus()
	a.runCapabilityWork(func() {
		var res protocol.ListModelsResponse
		var err error
		if client == nil {
			err = errors.New("sidecar 未连接")
		} else {
			res, err = client.ListModels(context.Background())
		}
		a.onMain(func() {
			if epoch != a.modelLoadEpoch {
				return
			}
			if err != nil {
				if a.modelResource.FinishError(ticket, err.Error()) {
					a.projectModelStatus()
				}
				return
			}
			if a.modelResource.FinishSuccess(ticket, res) {
				a.applyModelConfig(a.modelResource.Current().Data, true)
				a.projectModelStatus()
			}
		})
	})
}

func (a *App) projectModelStatus() {
	s := a.modelResource.Current()
	a.setModelsStatus(s.Busy, s.Err)
}

// Project the load state and last confirmed catalog into every chat in this App.
func (a *App) setModelsStatus(loading bool, err string) {
	a.channelLoading, a.channelModelsError = loading, err
	if a.chat != nil {
		a.chat.SetModelsStatus(loading, err)
	}
	for _, ch := range a.openChats() {
		if ch != nil && ch != a.chat {
			ch.SetModelsStatus(loading, err)
		}
	}
	a.invalidate()
}

func (a *App) providerConfigurationChanged(id string) {
	if a.chat != nil {
		a.chat.ProviderConfigurationChanged(id)
	}
	for _, ch := range a.openChats() {
		if ch != nil && ch != a.chat {
			ch.ProviderConfigurationChanged(id)
		}
	}
}

func (a *App) syncChatModels(models []protocol.ModelInfo) {
	a.channelModelsError = ""
	a.channelModels = make([]protocol.ModelInfo, len(models))
	copy(a.channelModels, models)
	if a.chat != nil {
		a.chat.SetModels(a.channelModels)
	}
	for _, ch := range a.openChats() {
		if ch != nil && ch != a.chat {
			ch.SetModels(a.channelModels)
		}
	}
}

// setDefaultModel 切默认模型并持久化（新会话生效）。
func (a *App) setDefaultModel(id string) {
	if !a.saveAppearance(func(s *settings.Settings) { s.DefaultModel = id }) {
		return
	}
	a.model = id
	a.invalidate()
}

// The default model is selected in an anchored popup, without pushing the
// remaining General sections down. The popup owns scrolling and Escape.
func (a *App) defaultModelRow(c *ui.Context) {
	var anchor ui.Element
	a.settingsRow(c, "默认模型", "", func() {
		title := "选择模型"
		for _, m := range a.channelModels {
			if m.ID == a.model {
				title = m.Name
				if title == "" {
					title = m.ID
				}
				break
			}
		}
		anchor = ui.ButtonBase(c.Key("default-model-trigger")).Label("选择模型").Tooltip(title).
			Role(ui.RolePopUpButton).Expanded(a.modelDefaultsOpen).
			Height(theme.SettingsControlHeight).MaxWidth(theme.SettingsDefaultModelWidth).PaddingX(theme.Space2).Gap(theme.Space2).
			Radius(theme.RadiusInput).Border(theme.BorderHairline, a.pal.Hairline).AlignItems(ui.Center)
		a.settingsControlFeedback(c, anchor, a.pal.Card, a.modelDefaultsOpen, false)
		anchor.Children(func() {
			ui.Text(c, title).FontSize(theme.FontSecondary).TextColor(a.pal.Text).SingleLine().Ellipsis("…").MinWidth(0).Shrink(1)
			chev := ui.Icon(c, iconProviderChevron).Size(theme.IconBody, theme.IconBody).TextColor(a.pal.Muted).Shrink(0)
			angle := float32(0)
			if a.modelDefaultsOpen {
				angle = 180
			}
			chev.Rotate(angle)
		})
		if anchor.Clicked() {
			a.modelDefaultsOpen = !a.modelDefaultsOpen
			a.channelSearch = ""
		}
	})
	ui.PopoverBase(c.Key("default-model-popup"), anchor, &a.modelDefaultsOpen, func(panel ui.Element) {
		a.settingsMenuSurface(c, panel)
		w, h := c.Size()
		panel.Width(min(theme.SettingsDefaultModelMenuWidth, w-theme.Space6*2)).Padding(theme.Space2)
		ui.Scroll(c.Key("default-model-popup-scroll")).Scrollbars(false).FillWidth().MaxHeight(min(theme.ProviderMenuMaxHeight, h/2)).Children(func() {
			ui.Column(c).FillWidth().Gap(theme.Space2).Children(func() { a.defaultModelsContent(c) })
		})
		if panel.OverlayShortcut(0, ui.KeyEscape) {
			a.modelDefaultsOpen = false
			anchor.Focus()
		}
		if !a.modelDefaultsOpen && panel.FocusWithin() {
			anchor.Focus()
		}
	})
}

func (a *App) hasCustomProvider() bool {
	for _, provider := range a.channelProviders {
		if provider.ID == strings.TrimSpace(a.modelDraft.providerID) {
			return true
		}
	}
	return false
}

func (a *App) customModelSubmitLabel() string {
	if a.hasCustomProvider() {
		return "保存服务商与模型"
	}
	return "创建服务商与模型"
}
