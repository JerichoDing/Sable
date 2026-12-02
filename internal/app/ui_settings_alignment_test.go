package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"sable/internal/protocol"
	"sable/internal/theme"
)

func TestSettingsContentTopAnchoredAndClose(t *testing.T) {
	for _, size := range [][2]int{{880, 580}, {1180, 780}} {
		a := newDialogTestApp()
		a.settingsOpen = true
		tt := ui.NewTester(a.view, size[0], size[1])
		tt.Frame()
		panel, ok := tt.Find("设置面板")
		if !ok {
			t.Fatal("missing modal")
		}
		title, _ := tt.Find("设置页标题")
		first, _ := tt.Find("默认模型")
		if panel.X < theme.Space6 || first.Y > title.Y+theme.Space6*4 || first.Y < title.Y {
			t.Fatalf("size=%v modal=%+v title=%+v content=%+v", size, panel, title, first)
		}
		if err := tt.Click("模型"); err != nil {
			t.Fatal(err)
		}
		if a.settingsTab != "models" {
			t.Fatal("navigation failed")
		}
		if err := tt.Click("关闭设置"); err != nil {
			t.Fatal(err)
		}
		if a.settingsOpen {
			t.Fatal("close did not dismiss")
		}
	}
}

func TestProviderSelectionUsesPresetsAndClearsOtherKey(t *testing.T) {
	a := modelTestApp(t)
	a.channelPresets = []protocol.ProviderPreset{
		{ID: "first", Name: "First vendor", BaseURL: "https://first.test", Models: []protocol.PresetModel{{ID: "one", Name: "One"}}},
		{ID: "second", Name: "Second vendor", BaseURL: "https://second.test", Models: []protocol.PresetModel{{ID: "two", Name: "Two"}}},
	}
	a.channelProviders = []protocol.ModelProviderInfo{{ID: "second", BaseURL: "https://custom.test", HasAPIKey: true}}
	a.providerDraft.selection = ""
	a.settingsOpen = true
	a.settingsTab = "models"
	tt := ui.NewTester(a.view, 880, 580)
	tt.Frame()
	if err := tt.Click("添加服务商"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("选择模型厂商"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("First vendor"); err != nil {
		t.Fatal(err)
	}
	if a.providerDraft.baseURL != "https://first.test" {
		t.Fatal("default URL not populated")
	}
	if err := tt.Click("厂商 API Key"); err != nil {
		t.Fatal(err)
	}
	tt.Type("test-secret")
	if err := tt.Click("选择模型厂商"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Second vendor"); err != nil {
		t.Fatal(err)
	}
	if a.providerDraft.baseURL != "https://custom.test" || a.providerDraft.apiKey != "" {
		t.Fatal("vendor change leaked key or lost saved URL")
	}
	if err := tt.Click("服务商高级设置"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("保存模型厂商"); err != nil {
		t.Fatal(err)
	}
	if a.channelSaveError == "" || a.providerDraft.baseURL != "https://custom.test" {
		t.Fatal("failed save must retain draft")
	}
	for _, label := range []string{"厂商 URL", "厂商 API Key", "保存模型厂商"} {
		r, ok := tt.Find(label)
		if !ok || r.X+r.W > 880 || r.Y+r.H > 580 || r.W < 32 {
			t.Fatalf("clipped control %s: %+v", label, r)
		}
	}
}

func TestConfiguredProviderActionsPreserveStateUntilSaved(t *testing.T) {
	a := modelTestApp(t)
	a.settingsOpen = true
	a.settingsTab = "models"
	a.syncModelConfig(protocol.ListModelsResponse{
		Models:  []protocol.ModelInfo{{ID: "vendor/one", Provider: "vendor", Name: "One"}},
		Presets: []protocol.ProviderPreset{{ID: "vendor", Name: "Vendor", BaseURL: "https://default.test", Models: []protocol.PresetModel{{ID: "one", Name: "One"}}}},
		Providers: []protocol.ModelProviderInfo{{ID: "vendor", Name: "Vendor", BaseURL: "https://saved.test", PresetID: "vendor", HasAPIKey: true,
			Models: []protocol.ConfiguredModel{{ID: "one", Name: "One", Enabled: true}, {ID: "two", Name: "Two"}}}},
	})
	tt := ui.NewTester(a.view, 1180, 900)
	tt.Frame()
	if err := tt.Click("查看服务商 vendor"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("编辑厂商 vendor"); err != nil {
		t.Fatal(err)
	}
	if a.providerDraft.baseURL != "https://saved.test" || a.providerDraft.apiKey != "" {
		t.Fatal("edit did not use redacted saved configuration")
	}
	if err := tt.Click("管理厂商模型 vendor"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("启用模型 vendor/one"); err != nil {
		t.Fatal(err)
	}
	if a.channelSaveError == "" || !a.channelProviders[0].Models[0].Enabled {
		t.Fatal("failed selection mutated saved state")
	}
	if err := tt.Click("移除厂商 vendor"); err != nil {
		t.Fatal(err)
	}
	if a.providerDeleteID != "vendor" {
		t.Fatal("remove did not request confirmation")
	}
	if err := tt.Click("取消移除厂商"); err != nil {
		t.Fatal(err)
	}
	if a.providerDeleteID != "" || len(a.channelProviders) != 1 {
		t.Fatal("cancel removed provider")
	}
	if err := tt.Click("移除厂商 vendor"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEscape)
	if a.providerDeleteID != "" || len(a.channelProviders) != 1 {
		t.Fatal("Escape removed provider")
	}
}

func TestProviderSelectionPreservesUnavailableDefaultAndSearchFilters(t *testing.T) {
	a := modelTestApp(t)
	a.syncModelConfig(protocol.ListModelsResponse{Models: []protocol.ModelInfo{{ID: "alpha/one", Name: "One"}, {ID: "beta/two", Name: "Two"}}})
	a.setDefaultModel("alpha/one")
	a.syncModelConfig(protocol.ListModelsResponse{Models: []protocol.ModelInfo{{ID: "beta/two", Name: "Two"}}})
	if a.model != "alpha/one" {
		t.Fatal("refresh lost unavailable selection")
	}
	a.settingsOpen, a.settingsTab, a.modelDefaultsOpen = true, "general", false
	tt := ui.NewTester(a.view, 1180, 900)
	tt.Frame()
	tt.Scroll(1100, 740, 0, 200)
	if err := tt.Click("选择模型"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("搜索默认模型"); err != nil {
		t.Fatal(err)
	}
	tt.Type("missing")
	if _, ok := tt.Find("默认模型 beta/two"); ok {
		t.Fatal("search did not filter model")
	}
	tt.Key(ui.Super, ui.KeyA)
	tt.Type("beta")
	if _, ok := tt.Find("默认模型 beta/two"); !ok {
		t.Fatal("search by provider did not restore model")
	}
}
