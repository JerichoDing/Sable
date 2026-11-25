package app

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/theme"
)

func TestProviderLogoSelectKeyboardAndDisabled(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprint(dark), func(t *testing.T) {
			a := modelTestApp(t)
			a.channelPresets = []protocol.ProviderPreset{
				{ID: "anthropic", Name: "Anthropic", BaseURL: "https://api.anthropic.com"},
				{ID: "deepseek", Name: "DeepSeek", BaseURL: "https://api.deepseek.com"},
				{ID: "google", Name: "Google Gemini", BaseURL: "https://generativelanguage.googleapis.com"},
			}
			// Enough providers to exercise scroll-to-highlight at the final item.
			for i := range 12 {
				a.channelPresets = append(a.channelPresets, protocol.ProviderPreset{ID: fmt.Sprintf("custom-%d", i), Name: fmt.Sprintf("其他厂商 %d", i)})
			}
			a.selectProvider(a.channelPresets[0])
			a.providerDraft.apiKey = "old-provider-key"
			tt := ui.NewTester(func(c *ui.Context) {
				a.pal = theme.PaletteFor(c.Theme())
				ui.Column(c).Fill().Padding(theme.Space4).Children(func() { a.modelForm(c) })
			}, 520, 580)
			tt.SetDark(dark)
			tt.Frame()
			if err := tt.Click("选择模型厂商"); err != nil {
				t.Fatal(err)
			}
			if dir := os.Getenv("PILOT_PROVIDER_SNAPSHOT_DIR"); dir != "" {
				if err := os.MkdirAll(dir, 0755); err != nil {
					t.Fatal(err)
				}
				writeBotIdentityPNG(t, filepath.Join(dir, fmt.Sprintf("provider-logos-%v.png", dark)), tt.Image())
			}
			tt.Key(0, ui.KeyDown)
			tt.Key(0, ui.KeyEnter)
			if a.providerDraft.presetID != "deepseek" || a.providerDraft.baseURL != "https://api.deepseek.com" || a.providerDraft.apiKey != "" {
				t.Fatal("keyboard selection failed to switch vendor and clear its old key")
			}
			if !tt.Focused("选择模型厂商") {
				t.Fatal("selection lost trigger focus")
			}
			a.providerDraft.apiKey = "keep-on-cancel"
			tt.Key(0, ui.KeyDown)
			tt.Key(0, ui.KeyHome)
			tt.Key(0, ui.KeyEscape)
			if a.providerDraft.presetID != "deepseek" || a.providerDraft.apiKey != "keep-on-cancel" {
				t.Fatal("cancel mutated the draft")
			}
			tt.Key(0, ui.KeyDown)
			tt.Key(0, ui.KeyEnd)
			tt.Frame()
			row, ok := tt.Find("自定义模型")
			if !ok || row.Y < 0 || row.Y+row.H > 580 {
				t.Fatalf("last option clipped: %+v", row)
			}
			tt.Key(0, ui.KeyEnter)
			if a.providerDraft.selection != "自定义模型" || a.providerDraft.apiKey != "" {
				t.Fatal("custom choice was not applied safely")
			}
			a.channelSaving = true
			tt.Frame()
			tt.Key(0, ui.KeyDown)
			if _, ok := tt.Find("Anthropic"); ok {
				t.Fatal("disabled provider select opened")
			}
		})
	}
}
