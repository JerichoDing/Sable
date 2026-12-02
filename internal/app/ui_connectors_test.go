package app

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"sable/internal/protocol"
	"sable/internal/services/connectors"
	"sable/internal/theme"
)

func connectorTestApp(t *testing.T) *App {
	t.Helper()
	return newDialogTestApp()
}
func connectorClick(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
}
func connectorFixtures(a *App) {
	a.mcpConfig = []protocol.McpServerConfig{{Name: "Work files", Command: "node", Args: []string{"/a path/server.js", ""}, Env: map[string]string{"LOCAL_OPTION": "keep"}}, {Name: "Remote", Type: "http", URL: "https://example.test/mcp", Disabled: true}}
	a.mcpServers = []protocol.McpServerInfo{{Name: "Work files", Status: "ok", Config: &protocol.McpServerConfigData{Command: "node"}}, {Name: "Remote", Status: "disabled", Config: &protocol.McpServerConfigData{Type: "http", URL: "https://example.test/mcp", Disabled: true}}}
}
func TestConnectorCustomDraftAndAdvancedDisclosure(t *testing.T) {
	a := connectorTestApp(t)
	tt := foundationTester(a, 720, 760, a.mcpSection)
	tt.Frame()
	if _, ok := tt.Find("连接器名称"); ok {
		t.Fatal("form is always expanded")
	}
	connectorClick(t, tt, "自定义连接器")
	connectorClick(t, tt, "添加自定义连接器")
	if a.mcpDraft.transport != 1 || !a.mcpDraft.oauthEnabled {
		t.Fatal("new address does not use automatic OAuth discovery")
	}
	connectorClick(t, tt, "连接器名称")
	tt.Type("My service")
	connectorClick(t, tt, "mcp-url")
	tt.Type("invalid address")
	connectorClick(t, tt, "mcp-add")
	if a.mcpErr == "" || a.mcpDraft.name != "My service" || !a.connectorUI.creating {
		t.Fatal("invalid URL lost draft or was accepted")
	}
	connectorClick(t, tt, "取消编辑连接器")
	connectorClick(t, tt, "继续编辑")
	if a.mcpDraft.name != "My service" {
		t.Fatal("cancel lost draft")
	}
	if _, ok := tt.Find("mcp-client-id"); ok {
		t.Fatal("advanced metadata expanded by default")
	}
	connectorClick(t, tt, "mcp-advanced")
	if _, ok := tt.Find("mcp-client-id"); !ok {
		t.Fatal("advanced fields not reachable")
	}
	connectorClick(t, tt, "mcp-advanced")
	connectorClick(t, tt, "命令")
	if _, ok := tt.Find("mcp-command"); !ok {
		t.Fatal("command mode missing command")
	}
	if _, ok := tt.Find("mcp-url"); ok {
		t.Fatal("URL stayed visible in command mode")
	}
	connectorClick(t, tt, "mcp-command")
	tt.Type("node")
	connectorClick(t, tt, "mcp-args")
	tt.Type(`"/a path/server.js" --label "two words"`)
	sc, err := a.connectorDraftConfig()
	if err != nil || !reflect.DeepEqual(sc.Args, []string{"/a path/server.js", "--label", "two words"}) {
		t.Fatalf("quoted arguments corrupted: %+v %v", sc, err)
	}
	connectorClick(t, tt, "mcp-add") // No connected sidecar: error stays actionable.
	if a.mcpErr == "" || a.mcpDraft.command != "node" || !a.connectorUI.creating {
		t.Fatal("offline write lost form")
	}
}

func TestConnectorSearchEditAndRemoveConfirmation(t *testing.T) {
	a := connectorTestApp(t)
	connectorFixtures(a)
	tt := foundationTester(a, 720, 760, a.mcpSection)
	connectorClick(t, tt, "搜索连接器")
	tt.Type("WORK")
	if _, ok := tt.Find("连接器管理 Remote"); ok {
		t.Fatal("unmatched connector remains visible")
	}
	connectorClick(t, tt, "连接器管理 Work files")
	connectorClick(t, tt, "mcp-edit-Work files")
	if a.connectorUI.editing != "Work files" {
		t.Fatal("editing wrong server")
	}
	sc, err := a.connectorDraftConfig()
	if err != nil || !reflect.DeepEqual(sc, a.mcpConfig[0]) { // explicit stdio normalization is expected.
		want := a.mcpConfig[0]
		want.Type = "stdio"
		if err != nil || !reflect.DeepEqual(sc, want) {
			t.Fatalf("edit roundtrip lost configuration: %+v %v", sc, err)
		}
	}
	connectorClick(t, tt, "连接器名称")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Remote")
	connectorClick(t, tt, "mcp-add")
	if a.mcpErr == "" || a.mcpConfig[0].Name != "Work files" {
		t.Fatal("duplicate renamed an existing server")
	}
	connectorClick(t, tt, "取消编辑连接器")
	connectorClick(t, tt, "放弃")
	connectorClick(t, tt, "mcp-delete-Work files")
	if a.connectorUI.deleting != "Work files" || len(a.mcpConfig) != 2 {
		t.Fatal("first remove click modified config")
	}
	connectorClick(t, tt, "mcp-delete-cancel-Work files")
	if a.connectorUI.deleting != "" || !tt.Focused("mcp-delete-Work files") {
		t.Fatal("cancel did not disarm removal and restore focus")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.connectorUI.expanded != "" || !tt.Focused("连接器管理 Work files") {
		t.Fatal("Escape did not collapse details and restore the row")
	}
	connectorClick(t, tt, "连接器管理 Work files")
	connectorClick(t, tt, "mcp-delete-Work files")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.connectorUI.deleting != "" || !tt.Focused("mcp-delete-Work files") || len(a.mcpConfig) != 2 {
		t.Fatal("Escape did not cancel removal at its entry")
	}
	connectorClick(t, tt, "mcp-delete-Work files")
	connectorClick(t, tt, "mcp-delete-confirm-Work files") // Offline failure must leave both entries.
	if len(a.mcpConfig) != 2 || a.mcpErr == "" {
		t.Fatal("failed removal changed config or hid error")
	}
}

func TestConnectorArgumentParsing(t *testing.T) {
	cases := []struct {
		input string
		want  []string
	}{
		{`--path "/a b/c" ''`, []string{"--path", "/a b/c", ""}},
		{`["/a b","","\\path"]`, []string{"/a b", "", `\path`}},
		{`C:\tools\server.js --label=a\ b`, []string{`C:\tools\server.js`, `--label=a b`}},
		{`'$(do-not-run)' "${HOME}"`, []string{"$(do-not-run)", "${HOME}"}},
	}
	for _, tc := range cases {
		got, err := parseMCPArgs(tc.input)
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("parse %q = %#v, %v", tc.input, got, err)
		}
	}
	for _, input := range []string{`"unfinished`, `[1]`, `["unfinished"`} {
		if _, err := parseMCPArgs(input); err == nil {
			t.Fatalf("accepted invalid arguments %q", input)
		}
	}
}

func TestConnectorLayoutAndBusyForm(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := connectorTestApp(t)
		connectorFixtures(a)
		a.settingsOpen, a.settingsTab = true, "connectors"
		tt := ui.NewTester(a.view, 880, 580)
		tt.SetDark(dark)
		tt.Frame()
		connectorClick(t, tt, "连接器管理 Work files")
		for _, label := range []string{"自定义连接器", "编辑", "停用", "移除"} {
			foundationInside(t, foundationRect(t, tt, label), 880, 580)
		}
		if dir := os.Getenv("CONNECTOR_AUDIT_DIR"); dir != "" {
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			writeBotIdentityPNG(t, filepath.Join(dir, fmt.Sprintf("connectors-%v.png", dark)), tt.Image())
		}
		connectorClick(t, tt, "自定义连接器")
		connectorClick(t, tt, "添加自定义连接器")
		if dir := os.Getenv("CONNECTOR_AUDIT_DIR"); dir != "" {
			writeBotIdentityPNG(t, filepath.Join(dir, fmt.Sprintf("connector-form-%v.png", dark)), tt.Image())
		}
		a.mcpDraft.name = "pending"
		a.mcpBusy = true
		tt.Frame()
		connectorClick(t, tt, "连接器名称")
		tt.Type("MUTATION")
		connectorClick(t, tt, "取消编辑连接器")
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		if !a.settingsOpen {
			t.Fatal("busy form Escape closed parent settings")
		}
		if a.mcpDraft.name != "pending" || !a.connectorUI.creating {
			t.Fatal("busy form accepted edits or cancellation")
		}
	}
}

func TestConnectorCatalogNavigationAndOfflineRetry(t *testing.T) {
	a := connectorTestApp(t)
	tt := foundationTester(a, 800, 900, a.mcpSection)
	tt.Frame()
	connectorClick(t, tt, "连接器分类：开发")
	if _, ok := tt.Find("连接器详情：Notion"); ok {
		t.Fatal("category left unrelated services visible")
	}
	connectorClick(t, tt, "连接器详情：Sentry")
	connectorClick(t, tt, "连接此服务")
	if a.mcpErr == "" || a.mcpBusy || a.connectorUI.connecting != "" || len(a.mcpConfig) != 0 {
		t.Fatal("offline connect did not restore actionable state")
	}
	connectorClick(t, tt, "返回连接器目录")
	if a.connectorUI.category != "开发" {
		t.Fatal("detail back lost category")
	}
	connectorClick(t, tt, "连接器分类：全部")
	connectorClick(t, tt, "搜索连接器")
	tt.Type("DEEPWIKI")
	if _, ok := tt.Find("连接器详情：Sentry"); ok {
		t.Fatal("search left unmatched service visible")
	}
	connectorClick(t, tt, "连接器详情：DeepWiki")
	connectorClick(t, tt, "返回连接器目录")
	if a.connectorUI.query != "DEEPWIKI" {
		t.Fatal("detail back lost search")
	}
	a.mcpBusy = true
	connectorClick(t, tt, "连接 DeepWiki")
	if a.connectorUI.connecting != "" || len(a.mcpConfig) != 0 {
		t.Fatal("busy click started another write")
	}
	a.mcpBusy = false
}

func TestConnectorCatalogDoesNotDuplicateRenamedOrUnrefreshedServer(t *testing.T) {
	a := connectorTestApp(t)
	p := connectorPresets[0]
	a.mcpConfig = []protocol.McpServerConfig{{Name: "My workspace", Type: "http", URL: p.url + "/", Disabled: true}}
	// Status cache is absent: a saved endpoint must still lead to management.
	tt := foundationTester(a, 800, 900, a.mcpSection)
	connectorClick(t, tt, "管理 Notion")
	if a.connectorUI.catalogDetail != p.id || a.mcpErr != "" || len(a.mcpConfig) != 1 {
		t.Fatal("saved endpoint was re-added")
	}
	connectorClick(t, tt, "连接器管理 My workspace")
	connectorClick(t, tt, "mcp-edit-My workspace")
	if a.mcpDraft.name != "My workspace" || a.mcpDraft.url != p.url+"/" {
		t.Fatal("management did not edit original config")
	}
}

func TestConnectorPendingAuthorizationOpensManagementBeforeRetry(t *testing.T) {
	a := connectorTestApp(t)
	p := connectorPresets[0]
	a.mcpServers = []protocol.McpServerInfo{{
		Name: "Work Notion", Status: "error", NeedsAuth: true,
		Config: &protocol.McpServerConfigData{Type: "http", URL: p.url, OAuth: &protocol.OAuthMeta{}},
	}}
	a.mcpConfig = mcpConfigFromServers(a.mcpServers)
	tt := foundationTester(a, 800, 900, a.mcpSection)
	connectorClick(t, tt, "待授权 "+p.name)
	if a.connectorUI.catalogDetail != p.id || a.connectorUI.expanded != "Work Notion" || a.mcpErr != "" {
		t.Fatal("opening a pending connector should reveal its actions without trying to connect")
	}
	connectorClick(t, tt, "mcp-auth-Work Notion")
	if a.mcpErr == "" || a.mcpBusy || !a.mcpServers[0].NeedsAuth {
		t.Fatal("an offline retry should report the failure and keep the connector available to retry")
	}
}

func TestConnectorCatalogConfigurationPreservesCustomEntries(t *testing.T) {
	a := connectorTestApp(t)
	connectorFixtures(a)
	a.mcpConfig[0].Name = "notion"
	a.mcpConfig[1].Name = "notion-2"
	before := append([]protocol.McpServerConfig(nil), a.mcpConfig...)
	a.mcpDraft = mcpFormDraft{name: "Unsaved custom", command: "node", args: "draft.js"}
	for _, p := range connectorPresets {
		next, name := a.connectorPresetConfig(p)
		sc := next[len(next)-1]
		if !reflect.DeepEqual(next[:len(next)-1], before) || !reflect.DeepEqual(a.mcpConfig, before) {
			t.Fatal("catalog overwrote custom config")
		}
		if p.id == "notion" && name != "notion-3" {
			t.Fatal("catalog reused an existing name")
		}
		if sc.URL != p.url || sc.Type != "http" || (sc.OAuth != nil) != p.oauth {
			t.Fatalf("wrong auth/transport for %s", p.id)
		}
		if a.mcpDraft.name != "Unsaved custom" {
			t.Fatal("catalog destroyed custom draft")
		}
	}
}

func TestConnectorCatalogLayout(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := connectorTestApp(t)
		a.settingsOpen, a.settingsTab = true, "connectors"
		tt := ui.NewTester(a.view, 1320, 860)
		tt.SetDark(dark)
		tt.Frame()
		connectorClick(t, tt, "连接器分类：文档与文件")
		for _, label := range []string{"连接器详情：Notion", "连接器详情：DeepWiki", "连接 Context7", "连接 Microsoft Learn"} {
			foundationInside(t, foundationRect(t, tt, label), 1320, 860)
		}
		if dir := os.Getenv("CONNECTOR_AUDIT_DIR"); dir != "" {
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			tt.Move(0, 0)
			tt.Advance(theme.ColorFade * 2)
			writeBotIdentityPNG(t, filepath.Join(dir, fmt.Sprintf("connector-catalog-%v.png", dark)), tt.Image())
		}
	}
}

func TestConnectorImportSelectionCancellationAndFailure(t *testing.T) {
	a := connectorTestApp(t)
	a.connectorImport.scanned = true
	a.connectorImport.picked = map[string]bool{}
	a.connectorImport.result.Items = []connectors.Candidate{
		{ID: "cursor:one", Source: "Cursor", Name: "One", Summary: "node", Config: protocol.McpServerConfig{Name: "one", Type: "stdio", Command: "node", Args: []string{"a path.js"}}},
		{ID: "vscode:bad", Source: "VS Code", Name: "Needs input", Problem: "含应用变量"},
	}
	tt := foundationTester(a, 740, 780, a.mcpSection)
	connectorClick(t, tt, "自定义连接器")
	connectorClick(t, tt, "添加自定义连接器")
	connectorClick(t, tt, "连接器名称")
	tt.Type("Address draft")
	connectorClick(t, tt, "从其他应用导入")
	if _, ok := tt.Find("连接器名称"); ok {
		t.Fatal("import still shows address fields")
	}
	connectorClick(t, tt, "导入连接器：vscode:bad")
	if a.connectorImport.picked["vscode:bad"] {
		t.Fatal("unsupported entry can be selected")
	}
	connectorClick(t, tt, "导入连接器：cursor:one")
	if !a.connectorImport.picked["cursor:one"] {
		t.Fatal("selection did not update")
	}
	connectorClick(t, tt, "mcp-import-cancel")
	connectorClick(t, tt, "继续编辑")
	if !a.connectorImport.picked["cursor:one"] {
		t.Fatal("cancel lost import selection")
	}
	connectorClick(t, tt, "mcp-import-confirm")
	if a.mcpErr == "" || len(a.mcpConfig) != 0 || !a.connectorUI.creating || !a.connectorImport.picked["cursor:one"] {
		t.Fatal("offline import discarded selection or changed saved config")
	}
	connectorClick(t, tt, "地址")
	if a.mcpDraft.name != "Address draft" {
		t.Fatal("mode switch lost address draft")
	}
	connectorClick(t, tt, "mcp-advanced")
	if _, ok := tt.Find("mcp-legacy-sse"); ok {
		t.Fatal("deprecated legacy SSE option must be removed")
	}
	a.mcpConfig = []protocol.McpServerConfig{{Name: "old-sse", Type: "sse", URL: "https://example.test/sse"}}
	a.editMCPServer("old-sse")
	if a.mcpDraft.transport != 1 || !strings.Contains(a.mcpErr, "不再支持") || !strings.Contains(a.mcpErr, "SSE") {
		t.Fatalf("editing legacy SSE connector did not prompt unsupported notice: transport=%d err=%q", a.mcpDraft.transport, a.mcpErr)
	}
	a.mcpConfig = nil
	a.connectorUI.editing = ""
	a.mcpErr = ""
	tt.Frame()
	connectorClick(t, tt, "从其他应用导入")
	a.mcpBusy = true
	tt.Frame()
	connectorClick(t, tt, "导入连接器：cursor:one")
	connectorClick(t, tt, "mcp-import-cancel")
	if !a.connectorImport.picked["cursor:one"] || !a.connectorUI.creating {
		t.Fatal("in-flight import editable")
	}
	a.mcpBusy = false
}

func TestConnectorImportRefreshInvalidatesRemovedSelection(t *testing.T) {
	a := connectorTestApp(t)
	a.connectorImport = connectorImportState{loading: true, epoch: 2, picked: map[string]bool{"keep": true, "gone": true}}
	a.finishConnectorImportScan(1, connectors.ScanResult{})
	if !a.connectorImport.loading {
		t.Fatal("stale scan replaced pending refresh")
	}
	a.finishConnectorImportScan(2, connectors.ScanResult{Items: []connectors.Candidate{{ID: "keep", Name: "Keep"}}})
	if a.connectorImport.loading || !a.connectorImport.scanned || a.connectorImport.picked["gone"] || !a.connectorImport.picked["keep"] {
		t.Fatal("scan did not reconcile selection")
	}
}

func TestConnectorEditPreservesImportedMetadataAndRejectsCredentialMove(t *testing.T) {
	a := connectorTestApp(t)
	a.mcpConfig = []protocol.McpServerConfig{
		{Name: "remote", Type: "http", URL: "https://example.test/mcp", Headers: map[string]string{"Authorization": "Bearer fixture"}},
		{Name: "local", Type: "stdio", Command: "node", Cwd: "/fixture folder", Env: map[string]string{"FIXTURE": "keep"}},
	}
	for _, want := range a.mcpConfig {
		a.editMCPServer(want.Name)
		got, err := a.connectorDraftConfig()
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("edit lost metadata: %v", err)
		}
	}
	a.editMCPServer("remote")
	a.mcpDraft.url = "https://another.test/mcp"
	if _, err := a.connectorDraftConfig(); err == nil {
		t.Fatal("saved authorization header moved to another service")
	}
}

func TestConnectorImportLayout(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := connectorTestApp(t)
		a.settingsOpen, a.settingsTab = true, "connectors"
		a.connectorUI.custom, a.connectorUI.creating = true, true
		a.connectorImport = connectorImportState{active: true, scanned: true, picked: map[string]bool{}, result: connectors.ScanResult{Items: []connectors.Candidate{
			{ID: "claude:local", Source: "Claude Desktop", Name: "Local files", Summary: "node"},
			{ID: "cursor:remote", Source: "Cursor", Name: "Remote service", Summary: "https://example.test"},
		}}}
		tt := ui.NewTester(a.view, 880, 580)
		tt.SetDark(dark)
		tt.Frame()
		connectorClick(t, tt, "导入连接器：claude:local")
		for _, label := range []string{"导入 1 个", "取消", "导入连接器：cursor:remote"} {
			foundationInside(t, foundationRect(t, tt, label), 880, 580)
		}
		if dir := os.Getenv("CONNECTOR_AUDIT_DIR"); dir != "" {
			tt.Move(0, 0)
			tt.Advance(theme.ColorFade * 2)
			writeBotIdentityPNG(t, filepath.Join(dir, fmt.Sprintf("connector-import-%v.png", dark)), tt.Image())
		}
	}
}

func TestConnectorFormPresentationFollowsVisibleFields(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := connectorTestApp(t)
		tt := foundationTester(a, 740, 780, a.mcpSection)
		tt.SetDark(dark)
		connectorClick(t, tt, "自定义连接器")
		connectorClick(t, tt, "添加自定义连接器")
		anchor := foundationRect(t, tt, "添加自定义连接器")
		popover := foundationRect(t, tt, "连接器配置表单")
		if popover.W > theme.QuickCaptureWidth+theme.Space2 || popover.Y < anchor.Y {
			t.Fatalf("address form is not anchored: %+v %+v", anchor, popover)
		}
		if !tt.Focused("连接器名称") {
			t.Fatal("new form did not focus name")
		}
		if dir := os.Getenv("CONNECTOR_AUDIT_DIR"); dir != "" {
			tt.Advance(theme.ColorFade * 4)
			writeBotIdentityPNG(t, filepath.Join(dir, fmt.Sprintf("connector-popover-%v.png", dark)), tt.Image())
		}
		tt.Type("retained")
		connectorClick(t, tt, "命令")
		if !tt.Focused("连接器名称") {
			t.Fatal("switching to drawer lost keyboard focus")
		}
		drawer := foundationRect(t, tt, "连接器配置表单")
		if drawer.X+drawer.W < 730 || drawer.X < 150 {
			t.Fatalf("command form is not a right drawer: %+v", drawer)
		}
		connectorClick(t, tt, "地址")
		connectorClick(t, tt, "mcp-advanced")
		if !tt.Focused("连接器名称") {
			t.Fatal("switching to dialog lost keyboard focus")
		}
		dialog := foundationRect(t, tt, "连接器配置表单")
		if dialog.X <= 0 || dialog.X+dialog.W >= 740 {
			t.Fatalf("advanced OAuth form is not centered: %+v", dialog)
		}
		if a.mcpDraft.name != "retained" {
			t.Fatal("changing form presentation discarded draft")
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		connectorClick(t, tt, "放弃")
		if a.connectorUI.creating || !tt.Focused("添加自定义连接器") {
			t.Fatal("Escape did not close form and return to its entry")
		}
	}
}

func TestConnectorEditorKeepsIMECompositionInEachPresentation(t *testing.T) {
	for _, tc := range []struct {
		mode, field string
	}{
		{"地址", "连接器名称"},
		{"地址", "mcp-url"},
		{"命令", "mcp-command"},
		{"命令", "mcp-args"},
		{"高级", "mcp-client-id"},
	} {
		t.Run(tc.mode+"/"+tc.field, func(t *testing.T) {
			a := connectorTestApp(t)
			tt := foundationTester(a, 740, 780, a.mcpSection)
			connectorClick(t, tt, "自定义连接器")
			connectorClick(t, tt, "添加自定义连接器")
			connectorClick(t, tt, "连接器名称")
			tt.Type("保留名称")
			if tc.mode == "命令" {
				connectorClick(t, tt, "命令")
			} else if tc.mode == "高级" {
				connectorClick(t, tt, "mcp-advanced")
			}
			if !tt.Focused(tc.field) {
				connectorClick(t, tt, tc.field)
			}
			if a.mcpDraft.name != "保留名称" {
				t.Fatalf("name before composition: %q", a.mcpDraft.name)
			}
			tt.Compose("zhongwen", 8)
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if !a.connectorUI.creating || !tt.Focused(tc.field) {
				t.Fatal("composition Escape closed the connector form or lost focus")
			}
			tt.Compose("", 0)
			if a.mcpDraft.name != "保留名称" {
				t.Fatalf("composition changed the committed name: %q", a.mcpDraft.name)
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			connectorClick(t, tt, "放弃")
			if a.connectorUI.creating || !tt.Focused("添加自定义连接器") || a.mcpDraft.name != "" {
				t.Fatal("Escape after composition did not return to the entry with the draft intact")
			}
		})
	}
}
