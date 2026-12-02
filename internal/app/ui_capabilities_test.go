package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"sable/internal/chat"
	"sable/internal/protocol"
	"sable/internal/theme"
)

func capabilitiesTestApp(t *testing.T) *App {
	t.Helper()
	return skillsTestApp(t)
}
func TestCapabilityTypeAndTransportPreserveDrafts(t *testing.T) {
	a := capabilitiesTestApp(t)
	a.mcpDraft = mcpFormDraft{name: "connector draft", command: "keep"}
	tt := foundationTester(a, 740, 1100, a.skillsSettings)
	connectorClick(t, tt, "skill-add")
	if a.skillUI.kind != "MCP 服务" {
		t.Fatal("default type differs from reference")
	}
	connectorClick(t, tt, "skill-name")
	tt.Type("shared")
	connectorClick(t, tt, "capability-command")
	tt.Type("node")
	connectorClick(t, tt, "capability-args")
	tt.Type("a path.js\n--option\nvalue with spaces")
	connectorClick(t, tt, "能力类型")
	connectorClick(t, tt, "技能")
	connectorClick(t, tt, "skill-content")
	tt.Type("skill body")
	connectorClick(t, tt, "能力类型")
	connectorClick(t, tt, "MCP 服务")
	if a.skillUI.name != "shared" || a.skillUI.mcp.command != "node" || a.skillUI.content != "skill body" {
		t.Fatal("switching type discarded draft")
	}
	connectorClick(t, tt, "能力连接方式")
	connectorClick(t, tt, "HTTP 服务")
	connectorClick(t, tt, "capability-url")
	tt.Type("https://example.test/mcp")
	connectorClick(t, tt, "能力连接方式")
	connectorClick(t, tt, "本地命令")
	sc, err := a.capabilityMCPConfig()
	if err != nil || !reflect.DeepEqual(sc.Args, []string{"a path.js", "--option", "value with spaces"}) || !sc.Disabled {
		t.Fatalf("local argument or approval state: %+v %v", sc, err)
	}
	if a.skillUI.mcp.url != "https://example.test/mcp" || a.mcpDraft.name != "connector draft" {
		t.Fatal("other transport or connector draft was overwritten")
	}
	connectorClick(t, tt, "skill-save")
	if a.mcpErr != "sidecar 未连接" || a.skillUI.mode != "new" || a.skillUI.mcp.command != "node" {
		t.Fatal("failed save lost form")
	}
	a.mcpBusy = true
	tt.Frame()
	connectorClick(t, tt, "capability-command")
	tt.Type("MUTATE")
	connectorClick(t, tt, "skill-cancel")
	if a.skillUI.mcp.command != "node" || a.skillUI.mode != "new" {
		t.Fatal("in-flight controls were active")
	}
}
func TestCapabilityEditPreservesMetadataAndRejectsStaleConfig(t *testing.T) {
	a := capabilitiesTestApp(t)
	local := protocol.McpServerConfig{Name: "local", Description: "old", Command: "node", Args: []string{"", "a path"}, Cwd: "/fixture", Env: map[string]string{"TOKEN": "fixture"}}
	remote := protocol.McpServerConfig{Name: "remote", Type: "http", URL: "https://example.test/mcp", Headers: map[string]string{"Authorization": "Bearer fixture"}, OAuth: &protocol.OAuthMeta{ClientID: "client"}, Disabled: true}
	legacySSE := protocol.McpServerConfig{Name: "legacy-sse", Type: "sse", URL: "https://example.test/sse", Disabled: true}
	a.mcpConfig = []protocol.McpServerConfig{local, remote, legacySSE}
	a.agentSkills = []protocol.SkillInfo{{ID: "local", Name: "local", Source: "global"}}
	tt := foundationTester(a, 740, 1100, a.skillsSettings)
	connectorClick(t, tt, "skill-edit-mcp-local")
	connectorClick(t, tt, "skill-name")
	tt.Type("MUTATE")
	connectorClick(t, tt, "能力类型")
	if a.skillUI.name != "local" || a.skillUI.kind != "MCP 服务" {
		t.Fatal("edit changed identity")
	}
	a.skillUI.description = "changed"
	sc, err := a.capabilityMCPConfig()
	if err != nil || sc.Disabled || sc.Cwd != local.Cwd || !reflect.DeepEqual(sc.Args, local.Args) || !reflect.DeepEqual(sc.Env, local.Env) || sc.Description != "changed" {
		t.Fatalf("editing description lost metadata/approval: %+v %v", sc, err)
	}
	a.skillUI.mcp.command = "bun"
	sc, err = a.capabilityMCPConfig()
	if err != nil || !sc.Disabled {
		t.Fatal("changed executable did not need Allow")
	}
	a.mcpConfig[0].Description = "external"
	if _, err = a.capabilityMCPConfig(); err == nil {
		t.Fatal("external edit overwritten")
	}
	a.closeSkill()
	a.openCapabilityMCP("remote")
	sc, err = a.capabilityMCPConfig()
	if err != nil || sc.Type != "http" || !reflect.DeepEqual(sc.Headers, remote.Headers) || !reflect.DeepEqual(sc.OAuth, remote.OAuth) || !sc.Disabled {
		t.Fatal("remote metadata lost")
	}
	a.skillUI.mcp.url = "https://another.test/mcp"
	if _, err = a.capabilityMCPConfig(); err == nil {
		t.Fatal("saved authentication moved to another origin")
	}
	a.closeSkill()
	a.openCapabilityMCP("legacy-sse")
	if a.skillUI.mcp.transport != "HTTP 服务" || !strings.Contains(a.mcpErr, "不再支持") || !strings.Contains(a.mcpErr, "SSE") {
		t.Fatalf("legacy SSE capability did not surface unsupported notice: transport=%q err=%q", a.skillUI.mcp.transport, a.mcpErr)
	}
}
func TestCapabilityMapsRejectMalformedAndAmbiguousInput(t *testing.T) {
	for _, raw := range []string{"", `null`, `[]`, `{"a":null}`, `{"a":42}`, `{"a":true}`, `{"a":"first","a":"second"}`, `{"a":"ok"} {}`} {
		if _, err := parseCapabilityMap(raw, "请求头"); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
	got, err := parseCapabilityMap(`{"X-Token":"literal $NAME", "Quoted":"a\\b"}`, "请求头")
	if err != nil || got["X-Token"] != "literal $NAME" || got["Quoted"] != "a\\b" {
		t.Fatal("map values expanded or changed")
	}
}

type capabilityStoreFake struct {
	current protocol.ListMCPServersResponse
	readErr error
	written []protocol.McpServerConfig
}

func (f *capabilityStoreFake) ListMCPServers(context.Context) (protocol.ListMCPServersResponse, error) {
	return f.current, f.readErr
}
func (f *capabilityStoreFake) SetMCPConfig(_ context.Context, sc []protocol.McpServerConfig) (protocol.ListMCPServersResponse, error) {
	f.written = sc
	return protocol.ListMCPServersResponse{}, nil
}
func TestCapabilityWriteReadsBeforeUpdatingConfiguration(t *testing.T) {
	f := &capabilityStoreFake{current: protocol.ListMCPServersResponse{Servers: []protocol.McpServerInfo{{Name: "existing", Config: &protocol.McpServerConfigData{Command: "keep"}}}}}
	next := []protocol.McpServerConfig{{Name: "new", Command: "node", Disabled: true}}
	result, _, err := persistMCPChanges(context.Background(), f, nil, next)
	if err != nil || len(result) != 2 || f.written[0].Name != "existing" {
		t.Fatal("empty UI cache replaced existing servers")
	}
	f.written = nil
	f.readErr = errors.New("cannot read")
	if _, _, err = persistMCPChanges(context.Background(), f, nil, next); err == nil || f.written != nil {
		t.Fatal("read failure still wrote configuration")
	}
	f.readErr = nil
	f.current.Servers[0].Config = nil
	if _, _, err = persistMCPChanges(context.Background(), f, nil, next); err == nil || f.written != nil {
		t.Fatal("incomplete snapshot allowed destructive overwrite")
	}
}
func TestCapabilityMCPFormScrollAndPreview(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := capabilitiesTestApp(t)
		a.beginCapability()
		a.skillUI.name, a.skillUI.description = "docs-server", "读取团队文档"
		a.skillUI.mcp.command, a.skillUI.mcp.args = "node", "/fixture/docs-server.js"
		a.settingsOpen, a.settingsTab = true, "capabilities"
		tt := ui.NewTester(a.view, 880, 580)
		tt.SetDark(dark)
		tt.Advance(2 * theme.MotionSlow) // Geometry is checked after the dialog entrance settles.
		tt.Frame()
		if _, ok := tt.Find("capability-env"); !ok {
			t.Fatal("missing MCP environment field")
		}
		tt.Scroll(750, 460, 0, 1800)
		tt.Frame()
		auditRect(t, tt, "添加能力", 48, 28)
		connectorClick(t, tt, "取消")
		if a.skillUI.mode != "" {
			t.Fatal("bottom cancel inaccessible")
		}
		if dir := os.Getenv("CAPABILITY_AUDIT_DIR"); dir != "" {
			a.beginCapability()
			a.skillUI.mcp.transport = "HTTP 服务"
			a.skillUI.name, a.skillUI.description, a.skillUI.mcp.url = "docs-server", "读取团队文档", "https://example.test/mcp"
			wide := ui.NewTester(a.view, 1320, 860)
			wide.SetDark(dark)
			wide.Frame()
			wide.Advance(theme.ColorFade)
			writeBotIdentityPNG(t, filepath.Join(dir, fmt.Sprintf("capability-http-%v.png", dark)), wide.Image())
		}
	}
}

// Each real App uses its own manager and reader. The worker queue lets tests
// deliver actual RPC completions in the opposite order without sleeps or IO.
type capabilityFixtureClient struct {
	chat.Client
	id         string
	lastConfig protocol.SetModelsConfigRequest
	installs   []protocol.InstallSkillRequest
}

func (*capabilityFixtureClient) Events() <-chan protocol.Event { return nil }
func (*capabilityFixtureClient) Close() error                  { return nil }
func (f *capabilityFixtureClient) ListModels(context.Context) (protocol.ListModelsResponse, error) {
	return protocol.ListModelsResponse{Models: []protocol.ModelInfo{{ID: f.id + "/model", Name: f.id, Provider: f.id}}, Presets: []protocol.ProviderPreset{{ID: f.id, Name: f.id, BaseURL: "https://example.test"}}}, nil
}
func (f *capabilityFixtureClient) SetModelsConfig(ctx context.Context, req protocol.SetModelsConfigRequest) (protocol.ListModelsResponse, error) {
	f.lastConfig = req
	return f.ListModels(ctx)
}
func (f *capabilityFixtureClient) ListSkills(context.Context, string) (protocol.ListSkillsResponse, error) {
	return protocol.ListSkillsResponse{Skills: []protocol.SkillInfo{{ID: f.id, Name: f.id, Source: "project"}}}, nil
}
func (f *capabilityFixtureClient) InstallSkill(_ context.Context, req protocol.InstallSkillRequest) (protocol.InstallSkillResponse, error) {
	f.installs = append(f.installs, req)
	return protocol.InstallSkillResponse{}, nil
}
func (f *capabilityFixtureClient) ListMCPServers(context.Context) (protocol.ListMCPServersResponse, error) {
	return protocol.ListMCPServersResponse{Servers: []protocol.McpServerInfo{{Name: f.id, Status: "ok", Config: &protocol.McpServerConfigData{Command: "fixture"}}}}, nil
}
func capabilityWindow(t *testing.T, id string) (*App, *capabilityFixtureClient) {
	t.Helper()
	a := modelTestApp(t)
	a.projectRoot = "/same-workspace"
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	client := &capabilityFixtureClient{id: id}
	a.sessionManager.UseClient(client)
	t.Cleanup(a.sessionManager.Close)
	return a, client
}
func queueCapabilityWork(a *App) *[]func() {
	var work []func()
	a.capabilityWork = func(f func()) { work = append(work, f) }
	return &work
}
func TestCapabilityWindowsIsolateCatalogsDraftsAndSubmissions(t *testing.T) {
	left, leftClient := capabilityWindow(t, "left")
	right, rightClient := capabilityWindow(t, "right")
	for _, a := range []*App{left, right} {
		a.refreshModels()
		a.loadMCP()
		a.loadSkills()
		a.setDefaultModel(a.channelModels[0].ID)
		a.selectProvider(a.channelPresets[0])
		a.editMCPServer(a.mcpConfig[0].Name)
	}
	assertChatHasModel(t, left.newChat(), "left", "left/model")
	assertChatHasModel(t, right.newChat(), "right", "right/model")
	left.toggleProviderExpanded("row")
	if left.channelModels[0].Provider != "left" || left.providerDraft.presetID != "left" || right.providerExpanded["row"] ||
		left.mcpServers[0].Name != "left" || right.mcpServers[0].Name != "right" || left.mcpDraft.name != "left" || right.mcpDraft.name != "right" ||
		left.agentSkills[0].ID != "left" || right.agentSkills[0].ID != "right" {
		t.Fatal("catalog or editor followed the other window")
	}
	lt := foundationTester(left, 740, 700, left.skillsSettings)
	rt := foundationTester(right, 740, 700, right.skillsSettings)
	connectorClick(t, lt, "skill-import")
	connectorClick(t, lt, "skill-source")
	lt.Type("/fixture/left")
	leftJobs := queueCapabilityWork(left)
	connectorClick(t, lt, "skill-install")
	connectorClick(t, lt, "skill-install")
	connectorClick(t, rt, "skill-import")
	connectorClick(t, rt, "skill-source")
	rt.Type("/fixture/right")
	connectorClick(t, rt, "skill-install")
	if len(*leftJobs) != 1 || !left.skillDraft.busy || left.skillDraft.source != "/fixture/left" ||
		len(rightClient.installs) != 1 || rightClient.installs[0].Source != "/fixture/right" || right.skillUI.mode != "" {
		t.Fatal("one window blocked or cleared the other window's install")
	}
	(*leftJobs)[0]()
	if left.skillDraft.busy || left.skillDraft.source != "" || len(leftClient.installs) != 1 || leftClient.installs[0].Source != "/fixture/left" {
		t.Fatal("duplicate or cross-window installation")
	}
}
