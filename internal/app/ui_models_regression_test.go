package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"sable/internal/protocol"
	"sable/internal/theme"
)

func modelsRegressionApp(t *testing.T) *App {
	a := modelTestApp(t)
	a.settingsOpen, a.settingsTab = true, "models"
	a.syncModelConfig(protocol.ListModelsResponse{
		Presets: []protocol.ProviderPreset{
			{ID: "anthropic", Name: "Anthropic", BaseURL: "https://api.anthropic.com", Models: []protocol.PresetModel{{ID: "claude-sonnet-4.5", Name: "Claude Sonnet 4.5"}}},
			{ID: "openai", Name: "OpenAI", BaseURL: "https://api.openai.com/v1"},
			{ID: "deepseek", Name: "DeepSeek", BaseURL: "https://api.deepseek.com/anthropic"},
			{ID: "google", Name: "Google Gemini", BaseURL: "https://generativelanguage.googleapis.com"},
		},
		Providers: []protocol.ModelProviderInfo{
			{ID: "anthropic", PresetID: "anthropic", Name: "Anthropic", BaseURL: "https://api.anthropic.com", HasAPIKey: true, Models: []protocol.ConfiguredModel{
				{ID: "claude-sonnet-4.5", Name: "Claude Sonnet 4.5", Enabled: true},
				{ID: "claude-opus-4.1", Name: "Claude Opus 4.1", Enabled: false},
			}},
			{ID: "openai", PresetID: "openai", Name: "OpenAI", BaseURL: "https://api.openai.com/v1", HasAPIKey: true, Models: []protocol.ConfiguredModel{
				{ID: "gpt-5.1", Name: "GPT-5.1", Enabled: true},
			}},
		},
		Models: []protocol.ModelInfo{
			{ID: "anthropic/claude-sonnet-4.5", Provider: "anthropic", Name: "Claude Sonnet 4.5"},
			{ID: "openai/gpt-5.1", Provider: "openai", Name: "GPT-5.1"},
		},
	})
	a.setDefaultModel("anthropic/claude-sonnet-4.5")
	return a
}

func TestProviderDrawerRetainsIsolatedDraftsAcrossVendorSwitches(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprint(dark), func(t *testing.T) {
			a := modelsRegressionApp(t)
			tt := ui.NewTester(a.view, 1180, 900)
			tt.SetDark(dark)
			tt.Frame()
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
			choose := func(label string) { click("选择模型厂商"); click(label) }
			typeField := func(label, value string) {
				t.Helper()
				field, ok := tt.AccessByRole(ui.RoleTextField, label)
				if !ok {
					t.Fatalf("missing field %q", label)
				}
				tt.ClickAt(field.Bounds.X+field.Bounds.W/2, field.Bounds.Y+field.Bounds.H/2)
				tt.Type(value)
				tt.Frame()
			}
			click("添加服务商")
			choose("Anthropic")
			click("服务商高级设置")
			click("厂商 URL")
			tt.Key(ui.Cmd, ui.KeyA)
			tt.Type("https://anthropic.example/v1")
			click("厂商 API Key")
			tt.Type("anthropic-draft-key")
			a.syncProviderInspection()
			a.finishProviderInspection(a.providerInspection.epoch, "fetch", nil, protocol.InspectProviderResponse{Models: []protocol.PresetModel{{ID: "first", Name: "First"}}}, nil)
			tt.Frame()
			click("选用拉取模型 first")
			oldEpoch := a.providerInspection.epoch
			a.providerInspection.busy = true
			choose("OpenAI")
			if req := a.currentProviderRequest(); req.ProviderID != "openai" || req.APIKey != "" || strings.Contains(req.BaseURL, "anthropic.example") {
				t.Fatal("previous vendor's credentials or URL leaked into the new request")
			}
			click("厂商 API Key")
			tt.Type("openai-draft-key")
			choose("Anthropic")
			if req := a.currentProviderRequest(); req.ProviderID != "anthropic" || req.BaseURL != "https://anthropic.example/v1" || req.APIKey != "anthropic-draft-key" {
				t.Fatal("returning to the vendor lost its isolated draft")
			}
			if a.providerInspection.busy || !a.providerInspection.fetched || len(a.providerInspection.models) != 1 || !a.providerInspection.models[0].Enabled {
				t.Fatal("returning to the vendor lost its model choice or retained a cancelled operation")
			}
			if models := a.selectedProviderModels(); models == nil || len(*models) != 1 || (*models)[0].ID != "first" || !(*models)[0].Enabled {
				t.Fatal("restored model choice would not be included in the save request")
			}
			a.finishProviderInspection(oldEpoch, "fetch", nil, protocol.InspectProviderResponse{Models: []protocol.PresetModel{{ID: "stale"}}}, nil)
			if len(a.providerInspection.models) != 1 || a.providerInspection.models[0].ID != "first" {
				t.Fatal("late inspection from an earlier selection replaced the restored draft")
			}
			choose("OpenAI")
			if req := a.currentProviderRequest(); req.ProviderID != "openai" || req.APIKey != "openai-draft-key" {
				t.Fatal("second vendor's draft was not restored")
			}
			choose("自定义模型")
			if a.providerDraft.selection != "自定义模型" {
				t.Fatalf("custom provider not selected: %+v; text=%v", a.providerDraft, tt.Texts())
			}
			typeField("厂商 ID", "custom-draft")
			typeField("URL", "https://custom.example/v1")
			typeField("自定义 API Key", "custom-draft-key")
			choose("Anthropic")
			if req := a.currentProviderRequest(); req.ProviderID != "anthropic" || req.APIKey != "anthropic-draft-key" || a.customAPIKey != "" {
				t.Fatal("custom credentials leaked into a preset provider")
			}
			choose("自定义模型")
			if req := a.currentProviderRequest(); req.ProviderID != "custom-draft" || req.BaseURL != "https://custom.example/v1" || req.APIKey != "custom-draft-key" {
				t.Fatalf("custom provider's draft was not restored: %+v", req)
			}
			click("取消服务商编辑")
			if !a.providerDiscard {
				t.Fatal("missing unsaved provider protection")
			}
			click("放弃")
			if a.providerDrafts != nil || a.providerDraft.apiKey != "" || a.customAPIKey != "" {
				t.Fatal("closing the editor retained unsaved credentials")
			}
			click("添加服务商")
			choose("Anthropic")
			if req := a.currentProviderRequest(); req.APIKey != "" || req.BaseURL == "https://anthropic.example/v1" {
				t.Fatal("a new editor session restored the cancelled draft")
			}
		})
	}
}

func modelSettingsSnapshot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	if dir := os.Getenv("PILOT_MODEL_REGRESSION_DIR"); dir != "" {
		if !filepath.IsAbs(dir) {
			t.Fatal("snapshot directory must be absolute")
		}
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		tt.Advance(theme.ColorFade * 2)
		writeBotIdentityPNG(t, filepath.Join(dir, name+".png"), tt.Image())
	}
}

func TestModelSettingsHoverReturnsSmoothly(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, kind := range []settingsActionKind{settingsNeutral, settingsPrimary} {
			t.Run(fmt.Sprintf("%v/%d", dark, kind), func(t *testing.T) {
				a := &App{}
				tt := foundationTester(a, 280, 100, func(c *ui.Context) {
					ui.Column(c).Padding(theme.Space4).Children(func() {
						a.settingsAction(c, "action", "操作", kind, false)
					})
				})
				tt.SetDark(dark)
				tt.Advance(theme.ColorFade)
				r := foundationRect(t, tt, "action")
				x, y := int(r.X+r.W/2), int(r.Y+4)
				idle := tt.Image().RGBAAt(x, y)
				tt.Move(r.X+r.W/2, r.Y+r.H/2)
				tt.Advance(theme.ColorFade)
				want := a.pal.Hover.Over(a.pal.Card)
				if kind == settingsPrimary {
					want = a.pal.AccentHover
				}
				if got := tt.Image().RGBAAt(x, y); got != botIdentityPixel(want) {
					t.Fatalf("hover surface=%v, want %v", got, botIdentityPixel(want))
				}
				tt.Move(279, 99)
				tt.Advance(theme.ColorFade / 2)
				if tt.Image().RGBAAt(x, y) == idle {
					t.Fatal("hover-out snapped to idle instead of animating")
				}
				tt.Advance(theme.ColorFade)
				if got := tt.Image().RGBAAt(x, y); got != idle {
					t.Fatalf("hover-out did not return to idle: %v != %v", got, idle)
				}
			})
		}
	}
}

func TestModelSettingsFetchedListLongNamesAndEmptySearch(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprint(dark), func(t *testing.T) {
			a := modelsRegressionApp(t)
			a.selectProvider(a.channelPresets[0])
			a.syncProviderInspection()
			a.finishProviderInspection(a.providerInspection.epoch, "fetch", nil, protocol.InspectProviderResponse{
				Models: []protocol.PresetModel{{ID: "claude-sonnet-4.5", Name: strings.Repeat("很长的模型名称", 20)}, {ID: "claude-opus-4.1"}},
			}, nil)
			tt := foundationTester(a, 420, 480, func(c *ui.Context) {
				ui.Column(c).Fill().Padding(theme.Space4).Gap(theme.Space3).Children(func() { a.providerInspectionControls(c) })
			})
			tt.SetDark(dark)
			tt.Frame()
			foundationInside(t, foundationRect(t, tt, "选用拉取模型 claude-sonnet-4.5"), 420, 480)
			if err := tt.Click("选用拉取模型 claude-sonnet-4.5"); err != nil {
				t.Fatalf("%v; visible=%v", err, tt.Texts())
			}
			if !a.providerInspection.models[0].Enabled {
				t.Fatal("long name prevented selection")
			}
			modelSettingsSnapshot(t, tt, fmt.Sprintf("models-fetched-%v", dark))
			if err := tt.Click("搜索拉取模型"); err != nil {
				t.Fatal(err)
			}
			tt.Type("no-match")
			if _, ok := tt.Find("拉取模型无匹配"); !ok {
				t.Fatal("filtered catalog lacks empty feedback")
			}
			if _, ok := tt.Find("选用拉取模型 claude-sonnet-4.5"); ok {
				t.Fatal("filtered model remains actionable")
			}
		})
	}
}

func TestModelSettingsSaveDropdownAndRemovalAtWindowSizes(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, size := range [][2]int{{880, 580}, {1180, 780}} {
			t.Run(fmt.Sprintf("%v/%d", dark, size[0]), func(t *testing.T) {
				a := modelsRegressionApp(t)
				tt := ui.NewTester(a.view, size[0], size[1])
				tt.SetDark(dark)
				tt.Frame()
				if err := tt.Click("查看服务商 anthropic"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if err := tt.Click("编辑厂商 anthropic"); err != nil {
					t.Fatal(err)
				}
				if err := tt.Click("服务商高级设置"); err != nil {
					t.Fatal(err)
				}
				suffix := fmt.Sprintf("%v-%d", dark, size[0])
				modelSettingsSnapshot(t, tt, "models-form-"+suffix)
				for _, label := range []string{"厂商 URL", "厂商 API Key", "保存模型厂商"} {
					r := foundationRect(t, tt, label)
					foundationInside(t, r, float32(size[0]), float32(size[1]))
				}
				if err := tt.Click("厂商 API Key"); err != nil {
					t.Fatal(err)
				}
				tt.Type("test-draft")
				if err := tt.Click("保存模型厂商"); err != nil {
					t.Fatal(err)
				}
				if a.providerDraft.apiKey != "test-draft" || a.channelSaveError == "" {
					t.Fatal("failed save lost the draft or its error")
				}
				if err := tt.Click("选择模型厂商"); err != nil {
					t.Fatal(err)
				}
				modelSettingsSnapshot(t, tt, "models-dropdown-"+suffix)
				tt.Key(0, ui.KeyDown)
				tt.Key(0, ui.KeyEnter)
				if a.providerDraft.presetID != "openai" || a.providerDraft.apiKey != "" {
					t.Fatal("vendor switch leaked previous credentials")
				}
				if err := tt.Click("选择模型厂商"); err != nil {
					t.Fatal(err)
				}
				tt.Key(0, ui.KeyDown)
				tt.Key(0, ui.KeyEscape)
				if !a.settingsOpen || a.providerDraft.presetID != "openai" {
					t.Fatal("dropdown Escape dismissed its parent or changed draft")
				}
				// Scroll the real dialog body to reach actions, then cancel an
				// actual confirmation. The same layout is used by channelsView.
				x, y := float32(size[0]-90), float32(size[1]-110)
				tt.Scroll(x, y, 0, 250)
				if err := tt.Click("移除厂商 openai"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				modelSettingsSnapshot(t, tt, "models-remove-"+suffix)
				for _, label := range []string{"取消移除厂商", "确认移除厂商"} {
					foundationInside(t, foundationRect(t, tt, label), float32(size[0]), float32(size[1]))
				}
				tt.Key(0, ui.KeyEscape)
				if a.providerDeleteID != "" || len(a.channelProviders) != 2 || !a.settingsOpen {
					t.Fatal("cancel changed configuration or closed parent settings")
				}
			})
		}
	}
}

func TestModelSettingsSearchLongNamesAndBusy(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprint(dark), func(t *testing.T) {
			a := modelsRegressionApp(t)
			a.channelModels[1].Name = strings.Repeat("长模型名称 ", 30)
			tt := ui.NewTester(func(c *ui.Context) {
				a.pal = theme.PaletteFor(c.Theme())
				ui.Column(c).Fill().Padding(theme.Space5).Children(func() { a.defaultModelsSection(c) })
			}, 520, 400)
			tt.SetDark(dark)
			tt.Frame()
			action := foundationRect(t, tt, "默认模型 openai/gpt-5.1")
			foundationInside(t, action, 520, 400)
			a.channelSaving = true
			tt.Frame()
			if err := tt.Click("默认模型 openai/gpt-5.1"); err != nil {
				t.Fatal(err)
			}
			if a.model != "anthropic/claude-sonnet-4.5" {
				t.Fatal("busy configuration allowed default to change")
			}
			a.channelSaving = false
			tt.Frame()
			if err := tt.Click("搜索默认模型"); err != nil {
				t.Fatal(err)
			}
			tt.Type("no-match")
			if _, ok := tt.Find("默认模型 openai/gpt-5.1"); ok {
				t.Fatal("filtered model remains actionable")
			}
			if _, ok := tt.Find("默认模型无匹配"); !ok {
				t.Fatal("search has no empty feedback")
			}
			tt.Key(ui.Super, ui.KeyA)
			tt.Type("gpt")
			if err := tt.Click("默认模型 openai/gpt-5.1"); err != nil {
				t.Fatal(err)
			}
			if a.model != "openai/gpt-5.1" {
				t.Fatal("visible model could not become default")
			}
			modelSettingsSnapshot(t, tt, fmt.Sprintf("models-default-long-%v", dark))
		})
	}
}

func TestModelSettingsCustomFieldsAndExpandedRows(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprint(dark), func(t *testing.T) {
			a := modelsRegressionApp(t)
			tt := ui.NewTester(func(c *ui.Context) {
				a.pal = theme.PaletteFor(c.Theme())
				ui.Scroll(c).Fill().Children(func() { ui.Column(c).FillWidth().Padding(theme.Space5).Children(func() { a.modelForm(c) }) })
			}, 520, 580)
			tt.SetDark(dark)
			tt.Frame()
			if err := tt.Click("选择模型厂商"); err != nil {
				t.Fatal(err)
			}
			tt.Key(0, ui.KeyEnd)
			tt.Key(0, ui.KeyEnter)
			if err := tt.Click("provider-id"); err != nil {
				t.Fatal(err)
			}
			tt.Type("my-provider")
			if err := tt.Click("自定义 API Key"); err != nil {
				t.Fatal(err)
			}
			tt.Type("test-secret")
			if tt.HasText("test-secret") {
				t.Fatal("password rendered as plain text")
			}
			if err := tt.Click("add-model"); err != nil {
				t.Fatal(err)
			}
			if a.channelSaveError == "" || a.modelDraft.providerID != "my-provider" || a.customAPIKey != "test-secret" {
				t.Fatal("failed custom save lost draft")
			}
			modelSettingsSnapshot(t, tt, fmt.Sprintf("models-custom-%v", dark))
			manage := ui.NewTester(func(c *ui.Context) {
				a.pal = theme.PaletteFor(c.Theme())
				ui.Column(c).Fill().Padding(theme.Space5).Gap(theme.Space5).Children(func() { a.providerManagement(c); a.defaultModelsSection(c) })
			}, 640, 720)
			manage.SetDark(dark)
			manage.Frame()
			if err := manage.Click("查看服务商 anthropic"); err != nil {
				t.Fatal(err)
			}
			manage.Frame()
			if err := manage.Click("编辑厂商 anthropic"); err != nil {
				t.Fatal(err)
			}
			if err := manage.Click("管理厂商模型 anthropic"); err != nil {
				t.Fatal(err)
			}
			if err := manage.Click("启用模型 anthropic/claude-opus-4.1"); err != nil {
				t.Fatal(err)
			}
			if a.channelProviders[0].Models[1].Enabled || a.channelSaveError == "" {
				t.Fatal("failed switch mutated saved state")
			}
			modelSettingsSnapshot(t, manage, fmt.Sprintf("models-management-%v", dark))
			if err := manage.Click("管理厂商模型 anthropic"); err != nil {
				t.Fatal(err)
			}
			if a.providerExpanded["anthropic"] {
				t.Fatal("model disclosure could not collapse")
			}
		})
	}
}

func TestModelProviderAddCancelAndBusySelection(t *testing.T) {
	a := modelsRegressionApp(t)
	tt := ui.NewTester(a.view, 1180, 780)
	tt.Frame()
	if _, ok := tt.Find("厂商 API Key"); ok {
		t.Fatal("closed model page exposed an editor")
	}
	if err := tt.Click("添加服务商"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.Focused("选择模型厂商") {
		t.Fatal("provider selection did not receive focus when adding")
	}
	if a.providerDraft.presetID != "" {
		t.Fatal("add preselected a saved provider")
	}
	if err := tt.Click("选择模型厂商"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Anthropic"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.Focused("厂商 API Key") {
		t.Fatal("saved provider key did not receive focus after selection")
	}
	if err := tt.Click("厂商 API Key"); err != nil {
		t.Fatal(err)
	}
	tt.Type("unsaved-secret")
	a.subscription.busy = true
	tt.Frame()
	_ = tt.Click("编辑厂商 openai") // The open drawer blocks interaction with the page behind it.
	if a.providerEditing != "anthropic" {
		t.Fatal("busy login allowed another provider editor")
	}
	a.subscription.busy = false
	tt.Frame()
	if err := tt.Click("取消服务商编辑"); err != nil {
		t.Fatal(err)
	}
	if !a.providerDiscard || a.providerDraft.apiKey != "unsaved-secret" {
		t.Fatal("cancel did not protect the changed key")
	}
	scheduleClick(t, tt, "放弃")
	if a.providerDraft.apiKey != "" || a.providerFormOpen || len(a.channelProviders) != 2 {
		t.Fatal("cancel retained a key or modified saved providers")
	}
	tt.Frame()
	if !tt.Focused("添加服务商") {
		t.Fatal("cancel did not return focus to add provider")
	}
}

func TestProviderDrawerKeepsIMECompositionAndDiscardsKeyOnCancel(t *testing.T) {
	for _, field := range []string{"厂商 URL", "厂商 API Key"} {
		t.Run(field, func(t *testing.T) {
			a := modelsRegressionApp(t)
			tt := ui.NewTester(a.view, 1180, 780)
			tt.Frame()
			for _, label := range []string{"添加服务商", "选择模型厂商", "Anthropic", "厂商 API Key"} {
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
			tt.Type("unsaved-secret")
			if field == "厂商 URL" {
				if err := tt.Click("服务商高级设置"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
			if !tt.Focused(field) {
				if err := tt.Click(field); err != nil {
					t.Fatal(err)
				}
			}
			if a.providerDraft.apiKey != "unsaved-secret" {
				t.Fatalf("key changed before composition: %q", a.providerDraft.apiKey)
			}
			tt.Compose("zhongwen", 8)
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if !a.providerFormOpen || !tt.Focused(field) {
				t.Fatal("composition Escape closed the provider drawer or lost focus")
			}
			tt.Compose("", 0)
			if a.providerDraft.apiKey != "unsaved-secret" {
				t.Fatal("composition changed the committed provider key")
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if !a.providerDiscard || a.providerDraft.apiKey != "unsaved-secret" {
				t.Fatal("Escape discarded modified credentials without confirmation")
			}
			scheduleClick(t, tt, "继续编辑")
			if !a.providerFormOpen || a.providerDraft.apiKey != "unsaved-secret" {
				t.Fatal("continue editing lost the credential")
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			scheduleClick(t, tt, "放弃")
			if a.providerFormOpen || a.providerDraft.apiKey != "" || !tt.Focused("添加服务商") {
				t.Fatal("Escape after composition did not discard the key and return to its entry")
			}
		})
	}
}

func TestProviderOverviewExpandsAndConfirmsRemovalAtEntry(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := modelsRegressionApp(t)
		tt := ui.NewTester(a.view, 1180, 900)
		tt.SetDark(dark)
		tt.Frame()
		if err := tt.Click("查看服务商 anthropic"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.providerFormOpen || !tt.HasText("服务地址 · https://api.anthropic.com") || !tt.HasText("模型 · claude-sonnet-4.5") {
			t.Fatal("provider overview did not show saved configuration")
		}
		modelSettingsSnapshot(t, tt, fmt.Sprintf("provider-overview-%v", dark))
		if err := tt.Click("移除服务商 anthropic"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if err := tt.Click("取消移除服务商"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.providerDeleteID != "" || len(a.channelProviders) != 2 || !tt.Focused("移除服务商 anthropic") {
			t.Fatal("cancel changed provider state or lost focus")
		}
		if err := tt.Click("编辑厂商 anthropic"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !a.providerFormOpen || a.providerEditing != "anthropic" {
			t.Fatal("edit did not open provider drawer")
		}
		if !tt.Focused("厂商 API Key") {
			t.Fatal("provider key did not receive focus when editing")
		}
		if err := tt.Click("取消服务商编辑"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !tt.Focused("编辑厂商 anthropic") || a.providerOverview != "anthropic" {
			t.Fatal("drawer did not return to provider overview")
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		if a.providerOverview != "" || !tt.Focused("查看服务商 anthropic") {
			t.Fatal("Escape did not close the overview and return focus")
		}
	}
}
