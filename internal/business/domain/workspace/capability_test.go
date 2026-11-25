package workspace

import (
	"reflect"
	"slices"
	"testing"

	"sable/internal/protocol"
)

func TestCapabilityModelAvailabilityAndSearch(t *testing.T) {
	catalog := protocol.ListModelsResponse{
		Models: []protocol.ModelInfo{
			{ID: "signed-out/one", Provider: "signed-out"}, {ID: "account/off", Provider: "account"},
			{ID: "api/off", Provider: "api"}, {ID: "account/on", Name: "First CHAT", Provider: "account"},
			{ID: "legacy/Chat", Provider: "legacy"}, {ID: "api/on", Provider: "api"},
		},
		Presets: []protocol.ProviderPreset{{ID: "preset-only", Models: []protocol.PresetModel{{ID: "suggested"}}}},
		Subscriptions: []protocol.SubscriptionInfo{
			{ID: "signed-out", Models: []protocol.ConfiguredModel{{ID: "one", Enabled: true}}},
			{ID: "account", LoggedIn: true, Models: []protocol.ConfiguredModel{{ID: "on", Enabled: true}, {ID: "off"}, {ID: "unlisted", Enabled: true}}},
		},
		Providers: []protocol.ModelProviderInfo{{ID: "api", Models: []protocol.ConfiguredModel{{ID: "on", Enabled: true}, {ID: "off"}}}},
	}
	available := AvailableModels(catalog)
	if !reflect.DeepEqual(available, catalog.Models[3:]) {
		t.Fatalf("directory metadata enabled or added a model: %+v", available)
	}
	if got := NewModelQuery("  cHAt  ").Filter(available); !reflect.DeepEqual(got, available[:2]) {
		t.Fatalf("display-name / ID search changed order: %+v", got)
	}
	if !NewModelQuery("示例").Matches("one", "vendor", "示例厂商") || len(NewModelQuery("missing").Filter(available)) != 0 {
		t.Fatal("provider label or no-match search result incorrect")
	}
}

func TestCapabilityMCPFormInputs(t *testing.T) {
	form := MCPForm{Name: " Work ", Command: " node ", Args: `"file path" '' $NAME`}
	cfg, err := form.Config("", nil)
	if err != nil || form.Incomplete() || cfg.Name != "Work" || cfg.Command != "node" || !slices.Equal(cfg.Args, []string{"file path", "", "$NAME"}) {
		t.Fatalf("local form did not preserve literal arguments: %+v, %v", cfg, err)
	}
	for _, bad := range []MCPForm{
		{Name: "Work", Command: "node", Args: `[null]`},
		{Name: "Work", Transport: 1, URL: "not a URL"},
		{Name: "Work", Transport: 2, URL: "https://example.test", OAuthEnabled: true, AuthorizeURL: "https://example.test/login"},
	} {
		if _, err := bad.Config("", nil); err == nil {
			t.Fatal("incomplete or malformed connection fields accepted")
		}
	}
	if _, err := form.Config("", []protocol.McpServerConfig{cfg}); err == nil {
		t.Fatal("new connection replaced an existing name")
	}
	form.Transport, form.URL, form.OAuthEnabled = 1, "https://example.test/mcp", true
	if remote, err := form.Config("Work", []protocol.McpServerConfig{cfg}); err != nil || remote.Command != "" || remote.Args != nil || remote.OAuth == nil {
		t.Fatalf("remote edit retained local fields or lost automatic discovery: %+v %v", remote, err)
	}
}

func TestCapabilitySharedMCPFormPreservesExplicitAllow(t *testing.T) {
	original := protocol.McpServerConfig{Name: "fixture", Command: "node", Args: []string{"", "a path"}, Cwd: "/work"}
	form := SharedMCPForm{Name: "fixture", Description: "new description", Transport: "本地命令", Command: "node", Args: "\na path", Env: "{}"}
	cfg, err := form.Config(&original, []protocol.McpServerConfig{original})
	if err != nil || cfg.Disabled || !slices.Equal(cfg.Args, original.Args) || cfg.Cwd != original.Cwd {
		t.Fatalf("description-only edit changed an existing definition: %+v, %v", cfg, err)
	}
	form.Args = "updated path\r\nsecond argument"
	cfg, err = form.Config(&original, nil)
	if err != nil || !cfg.Disabled || !slices.Equal(cfg.Args, []string{"updated path", "second argument"}) {
		t.Fatalf("changed launch arguments bypassed Allow: %+v, %v", cfg, err)
	}
	form.Env = `{"X":"a","X":"b"}`
	if _, err := form.Config(&original, nil); err == nil {
		t.Fatal("ambiguous environment accepted")
	}
}

func TestCapabilityMCPServerStatusPrecedence(t *testing.T) {
	s := protocol.McpServerInfo{Status: "error", NeedsAuth: true}
	if got := MCPServerStatus(s); !got.Reconnect || got.Detail != "待授权" || got.Action != "待授权" {
		t.Fatalf("authorization challenge looks like a generic failure: %+v", got)
	}
	s.Config = &protocol.McpServerConfigData{Disabled: true}
	if got := MCPServerStatus(s); got.Reconnect || got.Detail != "已停用" || got.Action != "管理" {
		t.Fatalf("stale challenge offers authorization on a disabled server: %+v", got)
	}
}

func TestCapabilitySkillFormCompleteness(t *testing.T) {
	req := protocol.SaveSkillRequest{Name: "review", Description: "review changes", Content: "  literal instructions\n"}
	if err := ValidateSkillForm(req); err != nil {
		t.Fatal(err)
	}
	for _, edit := range []func(*protocol.SaveSkillRequest){
		func(r *protocol.SaveSkillRequest) { r.Name = "\t" }, func(r *protocol.SaveSkillRequest) { r.Description = "" },
		func(r *protocol.SaveSkillRequest) { r.Content = "\n" }, func(r *protocol.SaveSkillRequest) { r.ID = "existing" },
	} {
		bad := req
		edit(&bad)
		if ValidateSkillForm(bad) == nil {
			t.Fatal("incomplete form or unread edit accepted")
		}
	}
	if _, err := SkillImportRequest("/work", " \t", false); err == nil {
		t.Fatal("blank source accepted")
	}
	importReq, err := SkillImportRequest("/work", "  /another folder/skill  ", true)
	if err != nil || importReq.ProjectRoot != "/work" || importReq.Scope != "project" || importReq.Source != "/another folder/skill" {
		t.Fatalf("unexpected import request: %+v, %v", importReq, err)
	}
}
