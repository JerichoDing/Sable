package app

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"

	"sable/internal/protocol"
	"sable/internal/theme"
)

func TestSubscriptionControlsKeepStateOnOfflineActions(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprint(dark), func(t *testing.T) {
			a := modelTestApp(t)
			a.subscriptions = []protocol.SubscriptionInfo{{ID: "openai-codex", Name: "ChatGPT 订阅 (Codex)", LoggedIn: true, Models: []protocol.ConfiguredModel{{ID: "fixture", Name: "Fixture", Enabled: true}}}}
			tt := foundationTester(a, 620, 720, func(c *ui.Context) {
				ui.Column(c).FillWidth().Padding(theme.Space4).Children(func() { a.subscriptionProviderForm(c, a.subscriptions[0]) })
			})
			tt.SetDark(dark)
			tt.Frame()
			if err := tt.Click("退出订阅 openai-codex"); err != nil {
				t.Fatal(err)
			}
			if a.subscription.logoutID != "openai-codex" {
				t.Fatal("missing confirmation")
			}
			if err := tt.Click("取消退出订阅 openai-codex"); err != nil {
				t.Fatal(err)
			}
			if a.subscription.logoutID != "" || !a.subscriptions[0].LoggedIn {
				t.Fatal("cancel changed credential status")
			}
			if err := tt.Click("管理订阅模型 openai-codex"); err != nil {
				t.Fatal(err)
			}
			if err := tt.Click("启用订阅模型 openai-codex/fixture"); err != nil {
				t.Fatal(err)
			}
			if !a.subscriptions[0].Models[0].Enabled || a.channelSaveError == "" {
				t.Fatal("offline toggle claimed save")
			}
			a.subscriptions[0].LoggedIn = false
			tt.Frame()
			if err := tt.Click("登录订阅 openai-codex"); err != nil {
				t.Fatal(err)
			}
			if a.subscription.err == "" || a.subscription.busy {
				t.Fatal("offline login has no recoverable error")
			}
		})
	}
}

func TestSubscriptionPendingPromptAndBusyControls(t *testing.T) {
	for _, size := range [][2]int{{520, 640}, {720, 780}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			a := modelTestApp(t)
			a.subscriptions = []protocol.SubscriptionInfo{{ID: "openai-codex", Name: "ChatGPT 订阅 (Codex)"}, {ID: "github-copilot", Name: "GitHub Copilot 订阅"}, {ID: "xai", Name: "xAI 订阅 (Grok)"}}
			a.subscription.response = protocol.SubscriptionAuthResponse{ProviderID: "openai-codex", FlowID: "fixture", Status: "pending", Message: "请在浏览器完成授权", URL: "https://auth.openai.com/codex/device", UserCode: "ABCD-EFGH", PromptID: "p1", PromptType: "manual_code", PromptMessage: "callback"}
			tt := foundationTester(a, size[0], size[1], func(c *ui.Context) {
				ui.Column(c).FillWidth().Padding(theme.Space4).Children(func() { a.subscriptionProviderForm(c, a.subscriptions[0]) })
			})
			tt.Frame()
			for _, label := range []string{"打开订阅授权页面", "订阅授权输入", "提交订阅授权", "取消订阅登录"} {
				foundationInside(t, foundationRect(t, tt, label), float32(size[0]), float32(size[1]))
			}
			if err := tt.Click("订阅授权输入"); err != nil {
				t.Fatal(err)
			}
			tt.Type("fixture-callback")
			a.subscription.busy = true
			tt.Frame()
			if err := tt.Click("取消订阅登录"); err != nil {
				t.Fatal(err)
			}
			if a.subscription.response.Status != "pending" || a.subscription.answer != "fixture-callback" {
				t.Fatal("busy cancel mutated flow")
			}
			a.subscription.busy = false
			tt.Frame()
			modelSettingsSnapshot(t, tt, fmt.Sprintf("subscription-pending-%d", size[0]))
		})
	}
}
func TestSubscriptionBrowserLinksRejectUnsafeSchemes(t *testing.T) {
	for _, raw := range []string{"file:///tmp/code", "javascript:alert(1)", "http://example.com", "https://name:secret@example.com", "https:///missing"} {
		if subscriptionLoginURL(raw) {
			t.Fatalf("accepted %s", raw)
		}
	}
	if !subscriptionLoginURL("https://github.com/login/device") {
		t.Fatal("rejected valid authorization URL")
	}
}

func TestSubscriptionLoginSelectsDefaultOnlyWhenNoneExists(t *testing.T) {
	a := modelTestApp(t)
	catalog := protocol.ListModelsResponse{Models: []protocol.ModelInfo{{ID: "openai-codex/one", Provider: "openai-codex", Name: "One"}, {ID: "other/two", Provider: "other", Name: "Two"}}}
	a.setDefaultModel("")
	a.subscription.defaultProvider = "openai-codex"
	a.syncModelConfig(catalog)
	if a.model != "openai-codex/one" || a.subscription.defaultProvider != "" {
		t.Fatal("first login did not select an enabled model")
	}
	a.setDefaultModel("other/two")
	a.subscription.defaultProvider = "openai-codex"
	a.syncModelConfig(catalog)
	if a.model != "other/two" {
		t.Fatal("login replaced user's existing default")
	}
}

func TestSubscriptionDropdownSelectStartsLoginAndRemovesKeyFields(t *testing.T) {
	a := modelTestApp(t)
	a.syncModelConfig(protocol.ListModelsResponse{Presets: []protocol.ProviderPreset{{ID: "anthropic", Name: "Anthropic", BaseURL: "https://api.anthropic.com"}}, Subscriptions: []protocol.SubscriptionInfo{{ID: "openai-codex", Name: "ChatGPT 订阅 (Codex)"}}})
	tt := foundationTester(a, 620, 680, func(c *ui.Context) {
		ui.Column(c).FillWidth().Padding(theme.Space4).Children(func() { a.modelForm(c) })
	})
	if err := tt.Click("选择模型厂商"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("ChatGPT 订阅 (Codex)"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.providerDraft.presetID != "openai-codex" || a.subscription.err == "" {
		t.Fatal("selection did not initiate login")
	}
	if _, ok := tt.Find("厂商 API Key"); ok {
		t.Fatal("subscription showed API key form")
	}
	if a.providerDraft.apiKey != "" {
		t.Fatal("subscription retained another provider key")
	}
}

func TestSubscriptionAuthorizationOpensBrowserOncePerFlow(t *testing.T) {
	a := &App{}
	opened := []string{}
	a.subscription.openURL = func(url string) { opened = append(opened, url) }
	a.subscription.autoOpen = true
	a.subscription.response = protocol.SubscriptionAuthResponse{Status: "pending", URL: "https://auth.example.test/login"}
	a.openSubscriptionAuthorization()
	a.openSubscriptionAuthorization()
	if len(opened) != 1 {
		t.Fatal("polling reopened authorization browser")
	}
	a.subscription.response.URL = "javascript:alert(1)"
	a.openSubscriptionAuthorization()
	if len(opened) != 1 {
		t.Fatal("opened unsafe scheme")
	}
	a.subscription.openedURL = ""
	a.subscription.response.URL = "https://auth.example.test/login"
	a.openSubscriptionAuthorization()
	if len(opened) != 2 {
		t.Fatal("new flow did not reopen browser")
	}
}

func TestSubscriptionOnlyCatalogStillOffersAccountSelection(t *testing.T) {
	a := modelTestApp(t)
	a.syncModelConfig(protocol.ListModelsResponse{Subscriptions: []protocol.SubscriptionInfo{{ID: "github-copilot", Name: "GitHub Copilot 订阅"}}})
	tt := foundationTester(a, 620, 680, func(c *ui.Context) {
		ui.Column(c).FillWidth().Padding(theme.Space4).Children(func() { a.modelForm(c) })
	})
	if err := tt.Click("选择模型厂商"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("GitHub Copilot 订阅"); err != nil {
		t.Fatal(err)
	}
	if a.providerDraft.presetID != "github-copilot" || a.subscription.err == "" {
		t.Fatal("account selection did not start login without API presets")
	}
	if _, ok := tt.Find("provider-id"); ok {
		t.Fatal("subscription incorrectly fell back to custom API form")
	}
}

func TestSubscriptionLogoutCatalogKeepsEditorReachable(t *testing.T) {
	a := modelTestApp(t)
	a.providerFormOpen, a.providerEditing = true, "openai-codex"
	a.providerDraft = providerFormDraft{presetID: "openai-codex", selection: "ChatGPT 订阅 (Codex)"}
	a.syncModelConfig(protocol.ListModelsResponse{Subscriptions: []protocol.SubscriptionInfo{{ID: "openai-codex", Name: "ChatGPT 订阅 (Codex)"}}})
	tt := foundationTester(a, 620, 680, func(c *ui.Context) { ui.Column(c).FillWidth().Children(func() { a.providerManagement(c) }) })
	if err := tt.Click("取消服务商编辑"); err != nil {
		t.Fatal(err)
	}
	if a.providerFormOpen || a.providerEditing != "" {
		t.Fatal("logout left an unreachable editor")
	}
}

func TestSubscriptionCompletionDoesNotDefaultToUnavailableModel(t *testing.T) {
	a := modelTestApp(t)
	a.model = ""
	catalog := protocol.ListModelsResponse{Models: []protocol.ModelInfo{{ID: "sub/off", Provider: "sub"}}, Subscriptions: []protocol.SubscriptionInfo{{ID: "sub", Models: []protocol.ConfiguredModel{{ID: "off", Enabled: true}}}}}
	for _, loggedIn := range []bool{false, true} {
		catalog.Subscriptions[0].LoggedIn = loggedIn
		catalog.Subscriptions[0].Models[0].Enabled = !loggedIn
		a.subscription.defaultProvider = "sub"
		a.syncModelConfig(catalog)
		if a.model != "" || len(a.channelModels) != 0 {
			t.Fatal("signed-out subscription or disabled model became a selectable default")
		}
	}
	// A legacy same-ID API provider may remain available, but cannot be
	// chosen automatically on behalf of a signed-out subscription.
	catalog.Subscriptions[0].LoggedIn = false
	catalog.Providers = []protocol.ModelProviderInfo{{ID: "sub", Models: []protocol.ConfiguredModel{{ID: "off", Enabled: true}}}}
	a.subscription.defaultProvider = "sub"
	a.syncModelConfig(catalog)
	if a.model != "" || len(a.channelModels) != 1 {
		t.Fatal("the login result shadowed a separately configured API provider")
	}
}
