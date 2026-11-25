package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/theme"
)

func inspectionTestForm(t *testing.T, custom bool) *App {
	a := modelTestApp(t)
	a.channelPresets = []protocol.ProviderPreset{{ID: "fixture", Name: "Fixture", BaseURL: "https://fixture.test", API: "openai-completions"}}
	a.selectProvider(a.channelPresets[0])
	if custom {
		a.providerDraft.selection = "自定义模型"
		a.modelDraft.providerID, a.modelDraft.baseURL, a.modelDraft.api = "custom", "https://custom.test/v1", "openai-completions"
	}
	return a
}

func TestProviderInspectionInputsAndDisabledActions(t *testing.T) {
	for _, custom := range []bool{false, true} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("custom=%v/dark=%v", custom, dark), func(t *testing.T) {
				a := inspectionTestForm(t, custom)
				tt := ui.NewTester(func(c *ui.Context) {
					a.pal = theme.PaletteFor(c.Theme())
					ui.Column(c).Fill().Padding(theme.Space4).Children(func() { a.modelForm(c) })
				}, 680, 780)
				tt.SetDark(dark)
				tt.Frame()
				if err := tt.Click("测试模型连通性"); err != nil {
					t.Fatal(err)
				}
				if a.providerInspection.message != "" {
					t.Fatal("missing key must disable requests")
				}
				keyLabel := "厂商 API Key"
				if custom {
					keyLabel = "自定义 API Key"
				}
				if err := tt.Click(keyLabel); err != nil {
					t.Fatal(err)
				}
				tt.Type("draft-key")
				if err := tt.Click("测试模型连通性"); err != nil {
					t.Fatal(err)
				}
				if !a.providerInspection.failed || a.currentProviderRequest().APIKey != "draft-key" {
					t.Fatal("disconnected test must retain draft and show error")
				}
				a.providerInspection.message = ""
				a.providerInspection.busy = true
				tt.Frame()
				if err := tt.Click("拉取可用模型"); err != nil {
					t.Fatal(err)
				}
				if a.providerInspection.message != "" {
					t.Fatal("busy action was not disabled")
				}
				a.providerInspection.busy = false
				tt.Frame()
				if err := tt.Click("拉取可用模型"); err != nil {
					t.Fatal(err)
				}
				if !a.providerInspection.failed {
					t.Fatal("fetch action did not report missing connection")
				}
			})
		}
	}
}

func TestProviderInspectionSelectionSearchAndSaveDraft(t *testing.T) {
	a := inspectionTestForm(t, false)
	a.providerDraft.apiKey = "draft-key"
	a.syncProviderInspection()
	previous := []protocol.ConfiguredModel{{ID: "kept", Name: "Kept", Enabled: true, Source: "fetched"}, {ID: "manual", Name: "Manual", Enabled: true, Source: "manual"}, {ID: "removed", Name: "Removed", Source: "fetched"}}
	a.finishProviderInspection(a.providerInspection.epoch, "fetch", previous, protocol.InspectProviderResponse{Models: []protocol.PresetModel{{ID: "kept", Name: "Kept"}, {ID: "new", Name: "New"}}}, nil)
	tt := ui.NewTester(func(c *ui.Context) {
		a.pal = theme.PaletteFor(c.Theme())
		ui.Column(c).Fill().Padding(theme.Space4).Children(func() { a.modelForm(c) })
	}, 680, 900)
	tt.Frame()
	if len(a.providerInspection.models) != 3 || !a.providerInspection.models[0].Enabled || a.providerInspection.models[1].Enabled {
		t.Fatal("fetch lost saved selection/manual model or enabled a new model")
	}
	if err := tt.Click("选用拉取模型 new"); err != nil {
		t.Fatal(err)
	}

	if dir := os.Getenv("PROVIDER_INSPECTION_SNAPSHOT_DIR"); dir != "" {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		writeBotIdentityPNG(t, filepath.Join(dir, "provider-inspection.png"), tt.Image())
	}
	models := a.selectedProviderModels()
	if models == nil || !(*models)[1].Enabled {
		t.Fatal("selected model did not enter save request")
	}
	(*models)[1].Enabled = false
	if !a.providerInspection.models[1].Enabled {
		t.Fatal("save request must snapshot selections")
	}
	if err := tt.Click("搜索拉取模型"); err != nil {
		t.Fatal(err)
	}
	tt.Type("manual")
	if _, ok := tt.Find("选用拉取模型 new"); ok {
		t.Fatal("search did not filter")
	}
	if _, ok := tt.Find("选用拉取模型 manual"); !ok {
		t.Fatal("manual model lost")
	}
	if err := tt.Click("保存模型厂商"); err != nil {
		t.Fatal(err)
	}
	if a.channelSaveError == "" || !a.providerInspection.models[1].Enabled {
		t.Fatal("failed save must retain selection")
	}
}

func TestProviderInspectionInvalidatesStaleResultsAndPreservesFailedRefresh(t *testing.T) {
	a := inspectionTestForm(t, false)
	a.providerDraft.apiKey = "key"
	a.syncProviderInspection()
	epoch := a.providerInspection.epoch
	res := protocol.InspectProviderResponse{Models: []protocol.PresetModel{{ID: "one", Name: "One"}}}
	a.finishProviderInspection(epoch, "fetch", nil, res, nil)
	a.finishProviderInspection(epoch, "fetch", nil, protocol.InspectProviderResponse{}, errors.New("failed"))
	if !a.providerInspection.fetched || len(a.providerInspection.models) != 1 {
		t.Fatal("failed refresh erased catalog")
	}
	a.providerDraft.apiKey = "different-key"
	a.finishProviderInspection(epoch, "fetch", nil, res, nil)
	if a.providerInspection.fetched || a.providerInspection.message != "" || a.selectedProviderModels() != nil {
		t.Fatal("old-key result applied to new draft")
	}
	epoch = a.providerInspection.epoch
	a.providerDraft.baseURL = "https://different.test"
	a.finishProviderInspection(epoch, "test", nil, protocol.InspectProviderResponse{Message: "old success"}, nil)
	if a.providerInspection.message != "" {
		t.Fatal("old URL reported success")
	}
	a.finishProviderInspection(a.providerInspection.epoch, "fetch", nil, protocol.InspectProviderResponse{Models: []protocol.PresetModel{}}, nil)
	models := a.selectedProviderModels()
	if models == nil || len(*models) != 0 {
		t.Fatal("empty authoritative list must differ from absent list")
	}
}
