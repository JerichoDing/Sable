package app

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"sable/internal/chat"
	"sable/internal/protocol"
	"sable/internal/services/settings"
	"sable/internal/term"
)

type savedCustomProviderClient struct {
	*capabilityFixtureClient
	catalog protocol.ListModelsResponse
}

func (c *savedCustomProviderClient) SetModelsConfig(_ context.Context, req protocol.SetModelsConfigRequest) (protocol.ListModelsResponse, error) {
	c.lastConfig = req
	return c.catalog, nil
}

func modelTestApp(t *testing.T) *App {
	t.Helper()
	a := &App{nav: "chat", model: "alpha/one", term: term.NewPage(t.TempDir())}
	a.capabilityWork = func(work func()) { work() }
	a.chat = a.newChat()
	return a
}

func assertChatHasModel(t *testing.T, ch *chat.Chat, trigger, id string) {
	t.Helper()
	tt := ui.NewTester(ch.View, 880, 580)
	if err := tt.Click("模型 " + trigger); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.Find("选择模型 " + id); !ok {
		t.Fatalf("model %q not synced to chat", id)
	}
	tt.Key(0, ui.KeyEscape)
}

func TestModelSelectorChannelsSyncToExistingAndNewChats(t *testing.T) {
	a := modelTestApp(t)
	a.chats[1] = a.newChat()
	models := []protocol.ModelInfo{{ID: "alpha/one", Name: "First model", Provider: "Alpha"}}
	a.syncChatModels(models)
	a.setDefaultModel("alpha/one")
	models[0].Name = "caller mutation"
	assertChatHasModel(t, a.chat, "First model", "alpha/one")
	assertChatHasModel(t, a.chats[1], "First model", "alpha/one")
	assertChatHasModel(t, a.newChat(), "First model", "alpha/one")

	// 渠道新增时，已经打开的主栏与并排栏都获得新模型与显示名。
	a.syncChatModels([]protocol.ModelInfo{
		{ID: "alpha/one", Name: "First model", Provider: "Alpha"},
		{ID: "beta/two", Name: "Second model", Provider: "Beta"},
	})
	assertChatHasModel(t, a.chat, "First model", "beta/two")
	assertChatHasModel(t, a.chats[1], "First model", "beta/two")
}

func TestModelSelectorChannelsEntryNavigates(t *testing.T) {
	a := modelTestApp(t)
	a.syncChatModels(nil)
	a.settingsOpen = true
	tt := ui.NewTester(a.chat.View, 880, 580)
	if err := tt.Click("模型 one"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("管理模型渠道"); err != nil {
		t.Fatal(err)
	}
	if a.nav != "chat" || !a.settingsOpen || a.settingsTab != "models" {
		t.Fatal("model configuration action did not open the channel page")
	}
}

// Both columns must remain useful at the minimum application window, not only
// when Chat is rendered in a full-width isolated tester.
func TestUIAuditChatSplitResponsive(t *testing.T) {
	for _, size := range [][2]int{{880, 580}, {1180, 780}} {
		for _, dark := range []bool{false, true} {
			a := modelTestApp(t)
			a.split = true
			a.chats[1] = a.newChat()
			a.syncChatModels([]protocol.ModelInfo{{ID: "alpha/one", Name: "Primary model"}, {ID: "beta/two", Name: "Secondary model"}})
			a.chats[1].SetDefaultModel("beta/two")
			a.chat.SetWorkbench("/tmp/a-very-long-project-name/workbench/primary-session")
			a.chats[1].SetWorkbench("/tmp/a-very-long-project-name/workbench/secondary-session")
			tt := ui.NewTester(a.view, size[0], size[1])
			tt.SetDark(dark)
			tt.Frame()
			for _, label := range []string{"模型 Primary model", "模型 Secondary model", "消息输入", "会话工具", "changes-toggle"} {
				r, ok := tt.Find(label)
				if !ok || r.W < 20 || r.H < 16 || r.X < 0 || r.Y < 0 || r.X+r.W > float32(size[0])+1 || r.Y+r.H > float32(size[1])+1 {
					t.Fatalf("size=%v dark=%v %s clipped: %+v found=%v", size, dark, label, r, ok)
				}
			}
			left, _ := tt.Find("模型 Primary model")
			right, _ := tt.Find("模型 Secondary model")
			if left.X+left.W >= right.X {
				t.Fatalf("two chats overlap: %+v %+v", left, right)
			}
			if err := tt.Click("模型 Secondary model"); err != nil {
				t.Fatal(err)
			}
			r, ok := tt.Find("搜索模型")
			if !ok || r.X+r.W > float32(size[0]) {
				t.Fatalf("right dropdown out of window: %+v", r)
			}
			tt.Type("Primary")
			tt.Key(0, ui.KeyEnter)
			if _, ok := tt.Find("打开会话目录"); ok {
				t.Fatal("session header retained a duplicate directory action")
			}
			if err := tt.Click("收起侧栏"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !a.frame.rail {
				t.Fatal("session header did not collapse the shell sidebar")
			}
			if _, ok := tt.Find("展开侧栏"); !ok {
				t.Fatal("collapsed shell did not expose a restore action")
			}
			if err := tt.Click("会话工具"); err != nil {
				t.Fatal(err)
			}
			if _, ok := tt.Find("workbench-open"); !ok {
				t.Fatal("compact mode lost workbench action")
			}
		}
	}
}

func TestUIAuditChannelsLongRowsAndFailurePreserveDraft(t *testing.T) {
	a := modelTestApp(t)
	a.nav = "channels"
	long := strings.Repeat("long-model-", 30)
	a.syncChatModels([]protocol.ModelInfo{{ID: "alpha/one", Name: "First"}, {ID: "beta/two", Name: long}})
	tt := ui.NewTester(a.view, 880, 580)
	tt.Frame()
	if err := tt.Click("添加服务商"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.Focused("provider-id") {
		t.Fatal("custom provider ID did not receive focus when presets are unavailable")
	}
	for _, label := range []string{"provider-id", "model-id", "base-url", "add-model"} {
		r, ok := tt.Find(label)
		if !ok || r.W < 32 || r.H < 20 || r.X+r.W > 880 || r.Y+r.H > 580 {
			t.Fatalf("form control clipped: %s %+v", label, r)
		}
	}
	if err := tt.Click("provider-id"); err != nil {
		t.Fatal(err)
	}
	tt.Type("keep-draft")
	if err := tt.Click("add-model"); err != nil {
		t.Fatal(err)
	}
	if a.channelSaveError == "" || a.modelDraft.providerID != "keep-draft" {
		t.Fatal("disconnected save silently drops draft/error")
	}
	a.settingsOpen, a.settingsTab, a.modelDefaultsOpen = true, "general", false
	tt.Frame()
	if err := tt.Click("选择模型"); err != nil {
		t.Fatal(err)
	}
	r, ok := tt.Find("默认模型 beta/two")
	if !ok || r.W < 60 || r.X+r.W > 880 || r.Y+r.H > 580 {
		t.Fatalf("long model name squeezes action: %+v", r)
	}
	if err := tt.Click("默认模型 beta/two"); err != nil {
		t.Fatal(err)
	}
	assertChatHasModel(t, a.newChat(), long, "beta/two")
}

func TestUIAuditModelStatusSyncToBothChats(t *testing.T) {
	a := modelTestApp(t)
	a.chats[1] = a.newChat()
	a.setModelsStatus(true, "")
	tt := ui.NewTester(a.chat.View, 880, 580)
	if err := tt.Click("模型 one"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("模型列表尚未就绪，正在等待连接或加载。") {
		t.Fatal("pending list incorrectly displayed as empty")
	}
	a.setModelsStatus(false, "test connection error")
	tt.Frame()
	if !tt.HasText("模型加载失败：test connection error") {
		t.Fatal("fetch error hidden")
	}
	right := ui.NewTester(a.chats[1].View, 880, 580)
	if err := right.Click("模型 one"); err != nil {
		t.Fatal(err)
	}
	if !right.HasText("模型加载失败：test connection error") {
		t.Fatal("split chat did not receive fetch error")
	}
	a.syncChatModels(nil)
	tt.Frame()
	if !tt.HasText("暂无可用模型，请在渠道页配置或刷新。") {
		t.Fatal("loaded-empty list did not clear stale error")
	}
}

func TestUIAuditGhostDisabledAndKeyboard(t *testing.T) {
	a := &App{}
	busy := true
	calls := 0
	tt := foundationTester(a, 400, 200, func(c *ui.Context) {
		ui.Column(c).Children(func() {
			ui.Button(c, "before")
			a.ghostButton(c, "audit-ghost", "操作", busy, func() { calls++ })
		})
	})
	if err := tt.Click("before"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyTab)
	if tt.Focused("操作") {
		t.Fatal("busy ghost remains keyboard focusable")
	}
	if err := tt.Click("操作"); err != nil {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatal("busy action executed")
	}
	busy = false
	tt.Frame()
	if err := tt.Click("before"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyTab)
	tt.Key(0, ui.KeyEnter)
	if calls != 1 {
		t.Fatalf("enabled ghost did not accept keyboard: %d", calls)
	}
}

func TestChannelsAndMCPRejectWorkspaceABACompletions(t *testing.T) {
	a := modelTestApp(t)
	first, second := t.TempDir(), t.TempDir()
	a.projectRoot = first
	jobs := queueCapabilityWork(a)
	a.mcpWriterOverride = &capabilityStoreFake{}
	submit := func(id string) {
		a.loadModels(&reconnectModelClient{result: protocol.ListModelsResponse{Models: []protocol.ModelInfo{{ID: id}}}}, a.modelLoadEpoch)
		a.beginMCPCreate()
		a.mcpDraft = mcpFormDraft{name: id, command: "not executed"}
		a.addMCPServer()
	}
	submit("old")
	if err := a.switchWorkspace(second); err != nil {
		t.Fatal(err)
	}
	if err := a.switchWorkspace(first); err != nil {
		t.Fatal(err)
	}
	submit("new")
	if len(*jobs) != 4 {
		t.Fatalf("want two independent load/write pairs, got %d workers", len(*jobs))
	}
	(*jobs)[0]()
	(*jobs)[1]()
	if !a.channelLoading || !a.mcpBusy || len(a.channelModels) != 0 || len(a.mcpConfig) != 0 || a.mcpDraft.name != "new" {
		t.Fatal("returning to a workspace accepted an earlier generation")
	}
	(*jobs)[3]()
	(*jobs)[2]()
	if a.channelLoading || a.mcpBusy || len(a.channelModels) != 1 || a.channelModels[0].ID != "new" || len(a.mcpConfig) != 1 || a.mcpConfig[0].Name != "new" {
		t.Fatal("current workspace could not publish its own completions")
	}
}
func TestProviderSaveDoesNotClearReopenedDraft(t *testing.T) {
	a, _ := capabilityWindow(t, "vendor")
	a.refreshModels()
	a.providerFormOpen = true
	a.selectProvider(a.channelPresets[0])
	a.providerDraft.apiKey = "submitted"
	jobs := queueCapabilityWork(a)
	a.saveProvider()
	a.saveProvider()
	// Same identity, new editor generation. A successful save should refresh
	// the installation's catalog, not dismiss the replacement editor.
	a.editProvider(protocol.ModelProviderInfo{ID: "vendor", BaseURL: "https://example.test"})
	a.providerDraft.apiKey = "replacement"
	if len(*jobs) != 1 {
		t.Fatal("second provider save was queued")
	}
	(*jobs)[0]()
	if a.channelSaving || !a.providerFormOpen || a.providerDraft.apiKey != "replacement" || a.providerEditing != "vendor" || len(a.channelModels) != 1 {
		t.Fatal("old provider completion changed the new editor")
	}
}

func TestProviderSaveDoesNotDismissIdenticalNewEditor(t *testing.T) {
	a, _ := capabilityWindow(t, "vendor")
	a.refreshModels()
	a.providerFormOpen = true
	a.selectProvider(a.channelPresets[0])
	a.providerDraft.apiKey = "same-key"
	jobs := queueCapabilityWork(a)
	a.saveProvider()
	// Even an editor containing exactly the same values is a new session.
	a.providerEditEpoch++
	(*jobs)[0]()
	if !a.providerFormOpen || a.providerDraft.apiKey != "same-key" || len(a.channelModels) != 1 {
		t.Fatal("earlier save dismissed an identical replacement editor")
	}
}

func TestCustomProviderSaveClosesEditorAndClearsDrafts(t *testing.T) {
	a, client := capabilityWindow(t, "vendor")
	a.providerFormOpen, a.providerEditorFromAdd = true, true
	a.providerDraft = providerFormDraft{selection: "自定义模型"}
	a.modelDraft = customModelDraft{providerID: "custom", baseURL: "https://example.test", modelID: "model"}
	a.customAPIKey = "secret"
	a.providerDrafts = map[string]providerSessionDraft{"vendor": {provider: providerFormDraft{apiKey: "other-secret"}}}
	a.addModel()
	if client.lastConfig.ProviderID != "custom" || client.lastConfig.APIKey != "secret" {
		t.Fatal("custom provider was not submitted")
	}
	if a.providerFormOpen || !a.providerAddFocus || len(a.providerDrafts) != 0 || a.customAPIKey != "" || a.modelDraft.providerID != "" {
		t.Fatal("successful custom provider save did not close and clear the editor")
	}
}

func TestCustomProviderSaveSelectsFirstModelOnlyWhenNeeded(t *testing.T) {
	for _, initial := range []string{"", "existing/model"} {
		t.Run(initial, func(t *testing.T) {
			a, fixture := capabilityWindow(t, "vendor")
			a.settingsStore = settings.NewStore(filepath.Join(t.TempDir(), "settings.json"))
			client := &savedCustomProviderClient{capabilityFixtureClient: fixture, catalog: protocol.ListModelsResponse{
				Providers: []protocol.ModelProviderInfo{{ID: "custom", Name: "Custom", Models: []protocol.ConfiguredModel{{ID: "model", Name: "Model", Enabled: true}}}},
				Models:    []protocol.ModelInfo{{ID: "custom/model", Provider: "custom", Name: "Model"}, {ID: "existing/model", Provider: "existing", Name: "Existing"}},
			}}
			a.sessionManager.UseClient(client)
			a.model = initial
			a.providerFormOpen, a.providerEditorFromAdd = true, true
			a.providerDraft = providerFormDraft{selection: "自定义模型"}
			a.modelDraft = customModelDraft{providerID: "custom", baseURL: "https://example.test", modelID: "model"}
			a.addModel()
			want := initial
			if want == "" {
				want = "custom/model"
			}
			if a.model != want || a.providerFormOpen || a.providerOverview != "custom" || a.providerSummaryFocus != "custom" {
				t.Fatalf("model=%q, open=%v, overview=%q, focus=%q", a.model, a.providerFormOpen, a.providerOverview, a.providerSummaryFocus)
			}
			saved, err := a.settingsStore.Load()
			if err != nil || (initial == "" && saved.DefaultModel != want) {
				t.Fatalf("default model not persisted: %+v, %v", saved, err)
			}
		})
	}
}

func TestDeletingProviderClosesEditorAndClearsOtherUnsavedKeys(t *testing.T) {
	a, client := capabilityWindow(t, "vendor")
	a.refreshModels()
	a.providerFormOpen, a.providerEditing = true, "vendor"
	a.selectProvider(a.channelPresets[0])
	a.providerDraft.apiKey = "current-draft"
	a.customAPIKey = "custom-draft"
	a.providerDrafts = map[string]providerSessionDraft{
		"other": {provider: providerFormDraft{presetID: "other", apiKey: "other-draft"}},
	}
	a.changeProvider(protocol.SetModelsConfigRequest{Action: "delete-provider", ProviderID: "vendor"})
	if client.lastConfig.Action != "delete-provider" || a.providerFormOpen || len(a.providerDrafts) != 0 || a.providerDraft.apiKey != "" || a.customAPIKey != "" || a.providerInspection.draft.APIKey != "" {
		t.Fatal("deleting a provider left an open editor or unsaved credentials")
	}
}
func TestProviderCustomSaveKeepsMissingDisabledModelOff(t *testing.T) {
	a, client := capabilityWindow(t, "vendor")
	a.channelProviders = []protocol.ModelProviderInfo{{ID: "vendor", Models: []protocol.ConfiguredModel{{ID: "off", Name: "Off", Enabled: false}}}}
	a.editProvider(a.channelProviders[0])
	a.modelDraft.baseURL = "https://example.test"
	a.syncProviderInspection()
	a.providerInspection.fetched = true // fetched directory no longer contains the prefilled model
	a.addModel()
	models := client.lastConfig.Models
	if models == nil || len(*models) != 1 || (*models)[0].ID != "off" || (*models)[0].Enabled {
		t.Fatal("editing the provider silently enabled a disabled saved model")
	}
}
